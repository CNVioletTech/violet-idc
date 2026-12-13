<script lang="ts" setup>
import type { SslCertificate, SslOrder } from '#/api/instance';

import { computed, onDeactivated, onMounted, ref } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import {
  downloadSslZip,
  getSslCertificate,
  getSslChallenge,
  getSslOrder,
  verifySsl,
} from '#/api/instance';
import { t } from '#/console/i18n';

import { fmtDate } from './shared';

/**
 * 证书：看签发状态；待验证时给出域名验证要做的事，做完点「立即校验」；
 * 签发后可以查看证书内容或下载证书包。
 */
const props = defineProps<{ id: number; name: string }>();
const emit = defineEmits<{ changed: [] }>();

const order = ref<null | SslOrder>(null);
const challenge = ref<null | Record<string, unknown>>(null);
const loading = ref(true);
const busy = ref('');
const cert = ref<null | SslCertificate>(null);
const certOpen = ref(false);

const STATUS: Record<string, { kind: string; text: string }> = {
  cancelled: { kind: 'sc-hint--plain', text: '已取消' },
  failed: { kind: 'sc-hint--expired', text: '签发失败' },
  issued: { kind: 'sc-hint--auto', text: '已签发' },
  pending: { kind: 'sc-hint--soon', text: '待验证' },
  unknown: { kind: 'sc-hint--plain', text: '未知' },
};
const status = computed(
  () => STATUS[order.value?.status ?? ''] ?? STATUS.unknown!,
);
const VALIDATE: Record<string, string> = {
  dns: 'DNS 解析验证',
  email: '邮箱验证',
  file: '文件验证',
};

/** 验证信息的结构各渠道不一样，拍平成「项目 / 值」逐行显示 */
function flatten(
  obj: unknown,
  prefix = '',
  out: Array<{ key: string; value: string }> = [],
) {
  if (obj === null || obj === undefined) return out;
  if (Array.isArray(obj)) {
    obj.forEach((v, i) =>
      flatten(v, prefix ? `${prefix}[${i + 1}]` : `#${i + 1}`, out),
    );
  } else if (typeof obj === 'object') {
    for (const [k, v] of Object.entries(obj))
      flatten(v, prefix ? `${prefix}.${k}` : k, out);
  } else {
    const v = String(obj).trim();
    if (v) out.push({ key: prefix, value: v });
  }
  return out;
}
const rows = computed(() => flatten(challenge.value));

const blocks = computed(() => {
  const c = cert.value;
  if (!c) return [];
  const list = [
    { label: '证书（PEM）', value: c.certificate },
    { label: '私钥（PEM）', value: c.private_key },
    { label: '证书链', value: c.chain },
  ].filter((b) => b.value);
  // 字段对不上时把原始数据给出来，不让客户空手而归
  return list.length > 0 || !c.raw
    ? list
    : [{ label: '原始数据', value: JSON.stringify(c.raw, null, 2) }];
});

async function load() {
  loading.value = true;
  try {
    order.value = await getSslOrder(props.id);
    challenge.value =
      order.value.status === 'pending'
        ? await getSslChallenge(props.id).catch(() => null)
        : null;
  } catch {
    order.value = null;
  } finally {
    loading.value = false;
  }
}

async function verify() {
  busy.value = 'verify';
  try {
    const o = await verifySsl(props.id);
    if (o?.status) order.value = o;
    if (order.value?.status === 'issued') {
      ElMessage.success(t('验证通过，证书已签发'));
      challenge.value = null;
      emit('changed');
    } else {
      ElMessage.info(
        t('还没有验证通过。DNS 记录生效通常要几分钟到一小时，稍后再试'),
      );
    }
  } catch {
    /* 已提示 */
  } finally {
    busy.value = '';
  }
}

async function showCert() {
  busy.value = 'cert';
  try {
    cert.value = await getSslCertificate(props.id);
    certOpen.value = true;
  } catch {
    /* 已提示 */
  } finally {
    busy.value = '';
  }
}

async function download() {
  busy.value = 'zip';
  try {
    const blob = await downloadSslZip(props.id);
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `${order.value?.domains?.[0] || props.name || 'certificate'}.zip`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
  } catch (error: any) {
    ElMessage.error(error?.message || t('下载失败，请稍后再试'));
  } finally {
    busy.value = '';
  }
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    ElMessage.success(t('已复制'));
  } catch {
    ElMessage.warning(t('复制失败，请手动选中复制'));
  }
}

onMounted(load);
// 详情页开着页签缓存：弹窗挂在 body 上（里面还有私钥），页面被切到后台时收起来
onDeactivated(() => {
  certOpen.value = false;
});
</script>

<template>
  <div v-loading="loading">
    <div class="tb-blk">
      <h3>
        {{ t('证书') }}
        <span>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="loading"
            type="button"
            @click="load"
          >
            {{ t('刷新') }}
          </button>
        </span>
      </h3>
      <dl v-if="order" class="ss-info">
        <div>
          <dt>{{ t('状态') }}</dt>
          <dd>
            <span class="sc-hint" :class="status.kind">{{
              t(status.text)
            }}</span>
            <span v-if="order.raw_status" class="sc-muted sc-small">{{
              t('（{text}）', { text: order.raw_status })
            }}</span>
          </dd>
        </div>
        <div>
          <dt>{{ t('域名') }}</dt>
          <dd class="sc-mono">
            {{ (order.domains ?? []).join(t('，')) || t('未填写') }}
          </dd>
        </div>
        <div>
          <dt>{{ t('验证方式') }}</dt>
          <dd>
            {{
              VALIDATE[order.validate]
                ? t(VALIDATE[order.validate]!)
                : order.validate || t('未指定')
            }}
          </dd>
        </div>
        <div>
          <dt>{{ t('到期时间') }}</dt>
          <dd>
            {{ order.expires_at ? fmtDate(order.expires_at) : t('签发后显示') }}
          </dd>
        </div>
        <div>
          <dt>{{ t('渠道单号') }}</dt>
          <dd class="sc-mono">{{ order.order_id || t('暂无') }}</dd>
        </div>
      </dl>
      <p v-else-if="!loading" class="tb-none">
        {{ t('暂时取不到证书订单，请稍后点「刷新」。') }}
      </p>

      <div v-if="order?.status === 'issued'" class="ss-acts">
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy !== ''"
          type="button"
          @click="download"
        >
          {{ busy === 'zip' ? t('正在准备…') : t('下载证书包') }}
        </button>
        <button
          class="sc-btn"
          :disabled="busy !== ''"
          type="button"
          @click="showCert"
        >
          {{ t('查看证书内容') }}
        </button>
      </div>
    </div>

    <div v-if="order?.status === 'pending'" class="tb-blk">
      <h3>
        {{ t('域名验证') }}
        <span>
          <button
            class="sc-btn sc-btn--sm sc-btn--pri"
            :disabled="busy !== ''"
            type="button"
            @click="verify"
          >
            {{ busy === 'verify' ? t('正在校验…') : t('我已完成，立即校验') }}
          </button>
        </span>
      </h3>
      <p class="ss-tip sc-muted">
        {{
          t(
            '按下面的信息添加 DNS 解析记录或上传验证文件，生效后点「立即校验」。DNS 记录通常要几分钟到一小时才生效。',
          )
        }}
      </p>
      <div v-if="rows.length > 0" class="tb-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('项目') }}</th>
              <th>{{ t('值') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rows" :key="r.key">
              <td class="c-main">{{ r.key }}</td>
              <td class="sc-mono ss-val">{{ r.value }}</td>
              <td class="c-ops">
                <div class="tb-acts">
                  <button class="sc-link" type="button" @click="copy(r.value)">
                    {{ t('复制') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="tb-none">
        {{ t('验证信息还没有生成，请稍后点「刷新」。') }}
      </p>
    </div>

    <ElDialog
      v-model="certOpen"
      append-to-body
      :title="t('证书内容')"
      width="720px"
    >
      <div v-for="b in blocks" :key="b.label" class="ss-pem">
        <div>
          <b>{{ t(b.label) }}</b>
          <button class="sc-link" type="button" @click="copy(b.value)">
            {{ t('复制') }}
          </button>
        </div>
        <textarea
          :aria-label="t(b.label)"
          readonly
          rows="6"
          :value="b.value"
        ></textarea>
      </div>
      <p class="sc-muted sc-small">
        {{
          t('私钥等同于证书的密码，不要发给别人，也不要放进公开的代码仓库。')
        }}
      </p>
    </ElDialog>
  </div>
</template>

<style scoped>
.ss-info {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 12px 24px;
  padding: 16px;
}

.ss-info dt {
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.ss-info dd {
  margin-top: 2px;
  overflow-wrap: anywhere;
}

.ss-acts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 0 16px 16px;
}

.ss-tip {
  padding: 12px 16px 4px;
  font-size: 14px;
}

.ss-val {
  overflow-wrap: anywhere;
  white-space: normal;
}

.ss-pem {
  margin-bottom: 14px;
}

.ss-pem > div {
  display: flex;
  justify-content: space-between;
  margin-bottom: 4px;
}

.ss-pem textarea {
  display: block;
  width: 100%;
  padding: 8px 10px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  line-height: 1.5;
  resize: vertical;
  background: var(--sc-fill);
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
}

@media (width <= 640px) {
  .ss-info {
    grid-template-columns: 1fr;
  }

  .tb-blk > h3 {
    flex-wrap: wrap;
  }
}
</style>

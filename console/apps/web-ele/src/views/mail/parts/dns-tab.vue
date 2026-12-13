<script lang="ts" setup>
import type { DnsApplyResult, Mailbox, MailDns } from '#/api/mail';

import { computed, onMounted, ref, watch } from 'vue';

import { ElMessage } from 'element-plus';

import { applyMailDns, getMailDns } from '#/api/mail';
import { t } from '#/console/i18n';
import { iconUrl, lineOn } from '#/console/lines';

import { copyText } from './shared';

/**
 * 邮箱要用的解析记录：MX、SPF、网页登录的 CNAME 等。
 * 域名在本平台、注册商支持解析、用的是注册商默认 DNS 时可以「一键添加」缺的记录；
 * 否则只列出记录表和原因，让客户到自己的域名服务商那里加。
 * 一键添加不会动已有的记录：主机记录被别的记录占着时标成冲突，请客户先删掉原来的。
 */
const props = defineProps<{ box: Mailbox }>();

const loading = ref(true);
const failed = ref(false);
const dns = ref<MailDns | null>(null);
const applying = ref(false);
/** 上一次一键添加的结果 */
const applied = ref<DnsApplyResult[]>([]);

const STATUS: Record<string, { cls: string; text: string }> = {
  conflict: { cls: 'dm-badge--warn', text: '主机记录被占' },
  missing: { cls: 'dm-badge--no', text: '还没添加' },
  ok: { cls: 'dm-badge--ok', text: '已添加' },
  unknown: { cls: 'dm-badge--no', text: '查不了' },
};

const records = computed(() => dns.value?.records ?? []);
const count = (s: string) => records.value.filter((r) => r.status === s).length;
/** 必须加的记录里还缺几条（可选的不算） */
const missingMust = computed(
  () => records.value.filter((r) => !r.optional && r.status !== 'ok').length,
);
/** 平台查不到现状（域名的解析不在本平台）：只能把记录表给客户 */
const blind = computed(
  () => records.value.length > 0 && count('unknown') === records.value.length,
);
/** 后端给的原因可能不带句号（「…请按下表添加」），接后面那句之前补上 */
const blindReason = computed(() => {
  const r = (
    dns.value?.reason || t('这个域名的解析不在本平台，平台查不到现状。')
  ).trim();
  return /[。！？.!?]$/.test(r) ? r : `${r}。`;
});

const tone = computed(() =>
  blind.value ? 'info' : missingMust.value === 0 ? 'ok' : 'todo',
);
const canApply = computed(() => !!dns.value?.one_click && count('missing') > 0);
/** 域名在本平台：给一个去域名解析页的入口 */
const domainRecords = computed(() =>
  dns.value?.on_platform && dns.value.domain_id && lineOn('domain')
    ? `/domain/list/${dns.value.domain_id}?tab=records`
    : '',
);

async function load() {
  loading.value = true;
  try {
    dns.value = await getMailDns(props.box.id);
    failed.value = false;
  } catch {
    dns.value = null;
    failed.value = true;
  } finally {
    loading.value = false;
  }
}

async function apply() {
  applying.value = true;
  try {
    applied.value = await applyMailDns(props.box.id);
    const added = applied.value.filter((r) => r.ok && !r.skipped).length;
    const bad = applied.value.filter((r) => !r.ok).length;
    ElMessage[bad > 0 ? 'warning' : 'success'](
      bad > 0
        ? t('添加了 {added} 条，{bad} 条没加上，原因见下面', { added, bad })
        : t('添加了 {added} 条记录，各地生效要等一会儿', { added }),
    );
    await load();
  } catch {
    /* 不能一键添加的原因已由请求层提示 */
  } finally {
    applying.value = false;
  }
}

async function copy(text: string) {
  if (await copyText(text)) ElMessage.success(t('已复制记录值'));
  else ElMessage.warning(t('复制失败，请手动选择复制'));
}

onMounted(load);
// 换绑成功后域名变了，记录要重新取
watch(
  () => props.box.domain,
  () => {
    applied.value = [];
    load();
  },
);
</script>

<template>
  <div v-loading="loading" class="mdn">
    <template v-if="dns">
      <!-- 能不能一键添加，一句话说清楚 -->
      <div class="mdn-top" :class="`mdn-top--${tone}`">
        <img
          alt=""
          :src="iconUrl(dns.one_click ? 'icons-product-4' : 'icons-feature-2')"
        />
        <div>
          <template v-if="blind">
            <b>{{
              t('把下面的记录加到 {domain}', {
                domain: dns.unicode_domain || dns.domain,
              })
            }}</b>
            <p class="sc-muted sc-small">
              {{ blindReason }}{{ t('加好以后才能正常收发信。') }}
            </p>
          </template>
          <template v-else-if="missingMust === 0">
            <b>{{ t('收发信需要的记录都已经添加') }}</b>
            <p class="sc-muted sc-small">
              {{ t('刚加的记录各地生效要等一会儿，一般几分钟到几小时。') }}
            </p>
          </template>
          <template v-else>
            <b>{{ t('还有 {n} 条必须的记录没加好', { n: missingMust }) }}</b>
            <p class="sc-muted sc-small">
              <template v-if="dns.one_click">
                {{
                  t('域名在本平台，可以一键添加缺的记录；已有的记录不会改动。')
                }}
              </template>
              <template v-else>
                {{ dns.reason || t('现在不能一键添加。') }}
                {{ t('照下面的表手工添加。') }}
              </template>
            </p>
          </template>
        </div>
        <div class="mdn-ops">
          <button
            v-if="dns.one_click"
            class="sc-btn sc-btn--pri"
            :disabled="applying || !canApply"
            type="button"
            @click="apply"
          >
            {{ applying ? t('正在添加') : t('一键添加') }}
          </button>
          <RouterLink v-if="domainRecords" class="sc-btn" :to="domainRecords">
            {{ t('去域名解析') }}
          </RouterLink>
          <button class="sc-btn" type="button" @click="load">
            {{ t('重新检查') }}
          </button>
        </div>
      </div>

      <div class="tb-blk mdn-blk">
        <h3>
          {{ t('解析记录') }}
          <span>
            {{ t('共 {n} 条', { n: records.length })
            }}<template v-if="count('ok') > 0">{{
              t('，已添加 {n} 条', { n: count('ok') })
            }}</template
            ><template v-if="count('conflict') > 0">{{
              t('，{n} 条主机记录被占', { n: count('conflict') })
            }}</template>
          </span>
        </h3>
        <div class="tb-scroll">
          <table class="sc-table sc-cards mdn-table">
            <thead>
              <tr>
                <th>{{ t('用途') }}</th>
                <th>{{ t('主机记录') }}</th>
                <th>{{ t('类型') }}</th>
                <th>{{ t('记录值') }}</th>
                <th>{{ t('优先级') }}</th>
                <th>TTL</th>
                <th>{{ t('状态') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(r, i) in records" :key="i">
                <td class="c-main">
                  {{ r.purpose_label || r.purpose }}
                  <div v-if="r.optional" class="sc-muted sc-small">
                    {{ t('可选，不加也能收发信') }}
                  </div>
                </td>
                <td class="sc-mono" :data-label="t('主机记录')">
                  {{ r.host }}
                </td>
                <td :data-label="t('类型')">{{ r.type }}</td>
                <td :data-label="t('记录值')">
                  <span class="mb-copy">
                    <code>{{ r.value }}</code>
                    <button
                      class="sc-link sc-small"
                      type="button"
                      @click="copy(r.value)"
                    >
                      {{ t('复制') }}
                    </button>
                  </span>
                  <div v-if="r.status === 'conflict'" class="mdn-conflict">
                    {{
                      t('现在是 {what}，要先删掉它', {
                        what: r.current || t('别的记录'),
                      })
                    }}
                  </div>
                </td>
                <td :data-label="t('优先级')">
                  {{ r.type === 'MX' ? (r.priority ?? '—') : '—' }}
                </td>
                <td data-label="TTL">{{ r.ttl || t('默认') }}</td>
                <td class="c-state">
                  <span class="dm-badge" :class="STATUS[r.status]?.cls">
                    {{ t(STATUS[r.status]?.text ?? r.status) }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 一键添加的结果：哪条加上了、哪条没加上 -->
      <div v-if="applied.some((r) => !r.ok)" class="dm-note dm-note--warn">
        <div v-for="(r, i) in applied.filter((x) => !x.ok)" :key="i">
          {{ r.host }} {{ r.type }}{{ t('：') }}{{ r.message || t('没有加上') }}
        </div>
      </div>
      <p class="dm-hint">
        {{
          t(
            '主机记录「@」表示域名本身。记录值照原样填，不要加引号或多余的空格；MX 记录要填优先级。',
          )
        }}
      </p>
    </template>

    <div v-else-if="!loading && failed" class="tb-none">
      {{ t('解析记录没有取到。') }}
      <button class="sc-link" type="button" @click="load">
        {{ t('再试一次') }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.mdn {
  min-height: 120px;
}

.mdn-top {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 12px 16px;
  margin-bottom: 12px;
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius);
}

.mdn-top--ok {
  background: var(--sc-ok-bg);
  border-color: var(--sc-ok-bd);
}

.mdn-top--info {
  background: hsl(var(--primary) / 6%);
  border-color: hsl(var(--primary) / 30%);
}

.mdn-top > img {
  flex: none;
  width: 40px;
  height: 40px;
  object-fit: contain;
}

.mdn-top > div:nth-child(2) {
  flex: 1;
  min-width: 0;
}

.mdn-top b {
  font-weight: 600;
}

.mdn-ops {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
}

.mdn-blk {
  margin-bottom: 0;
}

.mdn-table {
  min-width: 760px;
}

.mdn-conflict {
  font-size: 12px;
  color: var(--sc-warn);
}

@media (width <= 700px) {
  .mdn-top {
    flex-wrap: wrap;
  }

  .mdn-top > div:nth-child(2) {
    flex-basis: calc(100% - 60px);
  }

  .mdn-ops {
    justify-content: flex-start;
    width: 100%;
  }
}
</style>

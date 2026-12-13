<script lang="ts" setup>
import type { DomainCheck, Mailbox } from '#/api/mail';

import { computed, ref, watch } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import { listDomains } from '#/api/domain';
import {
  bindDomain,
  checkBindDomain,
  domainLooksOk,
  tidyDomain,
} from '#/api/mail';
import { ApiError } from '#/api/request';
import { t } from '#/console/i18n';
import { lineOn } from '#/console/lines';

import { boxName } from './shared';

/**
 * 绑定 / 换绑域名。
 *  - 待绑定的邮箱：绑上就向服务商开通，到期时间从开通那天算；开通后不退款，所以先检查、再确认。
 *    服务商最后说域名不能用时邮箱退回待绑定，钱不退，换一个域名再绑。
 *  - 已开通的邮箱：换绑，不收费；成功后要给新域名重新加解析。
 * 两步走：先检查域名能不能用（顺便知道以后能不能一键加解析），再提交。都是异步的，进度在操作记录里。
 */
const props = defineProps<{ box: Mailbox; notice?: string }>();
const emit = defineEmits<{ done: [box: Mailbox] }>();
const open = defineModel<boolean>({ default: false });

const input = ref('');
const result = ref<DomainCheck | null>(null);
/** result 是给哪个域名查的 */
const checkedFor = ref('');
const checking = ref(false);
const busy = ref(false);
const error = ref('');
/** 本平台上自己的域名，给输入框做候选 */
const mine = ref<string[]>([]);

/** 还没开通：这次是「绑定并开通」，否则是「换绑」 */
const first = computed(() => props.box.status === 'pending_domain');
const wanted = computed(() => tidyDomain(input.value));
const ready = computed(
  () => !!result.value?.available && checkedFor.value === wanted.value,
);

async function check() {
  if (checking.value) return;
  error.value = '';
  result.value = null;
  if (!wanted.value) {
    error.value = t('先填要绑定的域名');
    return;
  }
  if (!domainLooksOk(wanted.value)) {
    error.value = t('域名格式不对，要写成 example.com 这样');
    return;
  }
  if (wanted.value === props.box.domain) {
    error.value = t('现在绑定的就是这个域名');
    return;
  }
  checking.value = true;
  const asked = wanted.value;
  try {
    const r = await checkBindDomain(props.box.id, asked);
    result.value = r;
    checkedFor.value = asked;
  } catch (error_) {
    error.value =
      error_ instanceof ApiError && error_.message
        ? error_.message
        : t('没有查到结果，请稍后再试');
  } finally {
    checking.value = false;
  }
}

function onBlur() {
  if (wanted.value && wanted.value !== checkedFor.value) check();
}

async function submit() {
  busy.value = true;
  try {
    const r = await bindDomain(props.box.id, wanted.value);
    ElMessage.success(
      r.action === 'create'
        ? t('已提交开通，一般几分钟内完成，进度在操作记录里')
        : t('换绑已提交，结果看操作记录'),
    );
    open.value = false;
    emit('done', r.mailbox);
  } catch {
    // 域名被占、服务商说不能开通等原因已由请求层提示；结果可能变了，要重新检查
    result.value = null;
    checkedFor.value = '';
  } finally {
    busy.value = false;
  }
}

watch(open, (v) => {
  if (!v) return;
  input.value = '';
  result.value = null;
  checkedFor.value = '';
  error.value = '';
  if (lineOn('domain') && mine.value.length === 0) {
    listDomains(1, 100, { status: 'active' })
      .then((d) => (mine.value = d.list.map((x) => x.unicode_name || x.name)))
      .catch(() => {});
  }
});
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    :title="first ? t('绑定域名并开通') : t('换绑域名')"
    width="520px"
  >
    <div class="mbd">
      <p v-if="first && box.fail_reason" class="dm-note dm-note--bad mbd-top">
        {{
          t('上一次没有开通成功：{reason}。换一个域名再绑定。', {
            reason: box.fail_reason,
          })
        }}
      </p>
      <div v-if="!first" class="mb-list mbd-top">
        <div class="mb-list-row">
          <span>
            <b>{{ boxName(box) }}</b>
            <span class="sc-muted sc-small">{{ t('现在绑定的域名') }}</span>
          </span>
        </div>
      </div>

      <label class="dm-label" for="mbd-domain">
        {{ first ? t('邮箱域名') : t('新的域名') }}
      </label>
      <div class="mbd-row">
        <input
          id="mbd-domain"
          v-model="input"
          autocomplete="off"
          class="fm-input"
          list="mbd-mine"
          placeholder="example.com"
          spellcheck="false"
          @blur="onBlur"
          @keyup.enter="check"
        />
        <button
          class="sc-btn"
          :disabled="checking || !wanted"
          type="button"
          @click="check"
        >
          {{ checking ? t('检查中') : t('检查') }}
        </button>
        <datalist id="mbd-mine">
          <option v-for="d in mine" :key="d" :value="d"></option>
        </datalist>
      </div>
      <p class="dm-hint">
        {{
          t(
            '邮箱地址会是「名字@这个域名」，一般填主域名（example.com），不用带 www。',
          )
        }}<template v-if="mine.length > 0">{{
          t('在本平台的域名可以直接从候选里选。')
        }}</template>
      </p>

      <p v-if="error" class="fm-err">{{ error }}</p>
      <template v-else-if="result && checkedFor === wanted">
        <p v-if="!result.available" class="dm-note dm-note--bad mbd-res">
          {{
            t('{domain} 不能绑定：{reason}', {
              domain: result.unicode_domain || result.domain,
              reason: result.reason || t('服务商不接受这个域名'),
            })
          }}
        </p>
        <div v-else class="mbd-res mbd-ok">
          <span class="dm-badge dm-badge--ok">{{ t('可以绑定') }}</span>
          <b>{{ result.unicode_domain || result.domain }}</b>
          <p class="sc-muted sc-small">
            <template v-if="result.one_click_dns">
              {{ t('这个域名在本平台，开通后可以一键添加解析记录。') }}
            </template>
            <template v-else-if="result.on_platform">
              {{
                t(
                  '这个域名在本平台，但现在不能一键添加解析；开通后页面上有记录表，照着手工添加。',
                )
              }}
            </template>
            <template v-else>
              {{
                t(
                  '这个域名不在本平台。开通后页面上有记录表，到你的域名服务商那里照着添加解析。',
                )
              }}
            </template>
          </p>
        </div>
      </template>

      <template v-if="first">
        <p class="dm-note dm-note--info mbd-note">
          {{
            t(
              '绑定后马上向服务商开通，到期时间从开通那天算（{n} 年）。如果服务商最后不接受这个域名，邮箱会退回「待绑定域名」，可以换一个再绑。',
              { n: box.years },
            )
          }}
        </p>
        <p v-if="notice" class="dm-note dm-note--warn mbd-note">{{ notice }}</p>
      </template>
      <p v-else class="dm-note dm-note--info mbd-note">
        {{
          t(
            '换绑不收费，由服务商处理。成功后要给新域名重新添加解析记录，登录地址也会跟着更新。',
          )
        }}
      </p>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || checking || !ready"
          type="button"
          @click="submit"
        >
          {{ first ? t('绑定并开通') : t('提交换绑') }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.mbd {
  font-size: 14px;
}

.mbd-top {
  margin-bottom: 14px;
}

.mbd label.dm-label {
  display: block;
}

.mbd-row {
  display: flex;
  gap: 8px;
}

.mbd-row .fm-input {
  flex: 1;
  min-width: 0;
}

.mbd-res {
  margin-top: 10px;
}

.mbd-ok b {
  margin-left: 8px;
  font-weight: 600;
  word-break: break-all;
}

.mbd-ok p {
  margin-top: 4px;
}

.mbd-note {
  margin-top: 12px;
}
</style>

<script lang="ts" setup>
import type { BalanceAlert } from '#/api/console';

import { computed, nextTick, ref, watch } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import { MEMBER_FORBIDDEN, setBalanceAlert } from '#/api/console';
import { ApiError } from '#/api/request';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';

/**
 * 余额预警：可用余额低于多少时提醒。自己填一个金额，或者用平台默认值。
 * 费用总览和控制台总览两处共用；保存成功后把后端回的新设置交给页面显示。
 *
 * 后端把 0 当作「没单独设置」，所以「用平台默认值」存的就是 0，
 * 平台以后改了默认值，这边跟着变。余额跌破预警线时提醒一次，充值回到线上以后再重新算；名下没有在用的机器时不提醒。
 * 用「消息接收设置」里开着的方式发。
 * 子账号能不能改由后端判（只读子账号会被拒），前端不预先拦，被拒时在弹窗里说明。
 */
const props = defineProps<{ alert: BalanceAlert | null }>();
const emit = defineEmits<{ saved: [BalanceAlert] }>();
const open = defineModel<boolean>({ default: false });

/** 后端字段是 numeric(12,2)：整数部分最多 10 位 */
const MAX_INT_DIGITS = 10;

const mode = ref<'own' | 'platform'>('own');
const amount = ref('');
const busy = ref(false);
/** 点过保存以后，空着也要提示 */
const tried = ref(false);
/** 后端拒绝的原因 */
const failed = ref('');
const input = ref<HTMLInputElement>();

const platform = computed(() => Number(props.alert?.platform_default) || 0);
const platformText = computed(() =>
  platform.value > 0
    ? t('低于 ¥{amount} 时提醒', { amount: money(platform.value) })
    : t('不提醒'),
);

const current = computed(() => {
  const a = props.alert;
  if (!a || Number(a.effective) <= 0) return t('不提醒');
  const amount = money(a.effective);
  return a.custom
    ? t('低于 ¥{amount} 时提醒', { amount })
    : t('低于 ¥{amount} 时提醒（平台默认）', { amount });
});

/** 金额的问题；没问题返回空串 */
function amountProblem(raw: string) {
  const s = raw.trim();
  if (!s) return t('请填金额');
  if (!/^\d+(?:\.\d{1,2})?$/.test(s)) {
    return t('金额要是不小于 0 的数，最多两位小数');
  }
  if (s.split('.')[0]!.replace(/^0+/, '').length > MAX_INT_DIGITS) {
    return t('金额不能超过 9,999,999,999.99');
  }
  return '';
}

/** 规范成两位小数：「007.5」→「7.50」。不经过浮点数，免得大金额丢精度 */
function normalize(s: string) {
  const [int = '0', dec = ''] = s.trim().split('.');
  return `${int.replace(/^0+(?=\d)/, '')}.${dec.padEnd(2, '0')}`;
}

const problem = computed(() => {
  if (mode.value !== 'own') return '';
  const p = amountProblem(amount.value);
  // 还没点保存时，空着不算错；填了不对的立刻提示
  return p && (tried.value || amount.value.trim()) ? p : '';
});

/** 填 0 等于不单独设置，后端会回到平台默认值 */
const isZero = computed(
  () =>
    mode.value === 'own' &&
    !amountProblem(amount.value) &&
    Number(amount.value) === 0,
);

watch(open, (v) => {
  if (!v) return;
  const a = props.alert;
  mode.value = a?.custom ? 'own' : 'platform';
  amount.value = a?.custom ? normalize(a.threshold) : '';
  tried.value = false;
  failed.value = '';
  busy.value = false;
});

watch([mode, amount], () => (failed.value = ''));

async function pick(m: 'own' | 'platform') {
  mode.value = m;
  if (m === 'own') {
    await nextTick();
    input.value?.focus();
  }
}

async function submit() {
  if (busy.value) return;
  tried.value = true;
  if (problem.value) return;
  busy.value = true;
  try {
    const value = mode.value === 'own' ? normalize(amount.value) : '0';
    const saved = await setBalanceAlert(value);
    emit('saved', saved);
    ElMessage.success(t('余额预警已保存'));
    open.value = false;
  } catch (error) {
    // 网络错误、服务器出错已由请求层弹出提示
    if (error instanceof ApiError) {
      failed.value =
        error.code === MEMBER_FORBIDDEN
          ? t('你的子账号角色不能修改余额预警，请联系主账号或管理员修改。')
          : error.message || t('保存没成功，请稍后再试');
    }
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <!-- 手机上不超出屏幕：宽度最多到屏幕宽减两边各 16px -->
  <ElDialog
    v-model="open"
    append-to-body
    :title="t('余额预警')"
    width="min(460px, calc(100vw - 32px))"
  >
    <form class="ba" @submit.prevent="submit">
      <div class="ba-now">
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <div>
          <span class="sc-muted sc-small">{{ t('现在的设置') }}</span>
          <b>{{ current }}</b>
        </div>
      </div>

      <div class="ba-label">{{ t('提醒金额') }}</div>
      <div class="fm-seg ba-seg">
        <button
          :class="{ on: mode === 'own' }"
          type="button"
          @click="pick('own')"
        >
          {{ t('自己设金额') }}
        </button>
        <button
          :class="{ on: mode === 'platform' }"
          type="button"
          @click="pick('platform')"
        >
          {{ t('用平台默认值') }}
        </button>
      </div>

      <template v-if="mode === 'own'">
        <label class="ba-label" for="ba-amount">
          {{ t('可用余额低于多少元时提醒') }}
        </label>
        <div class="ba-amount">
          <span>¥</span>
          <input
            id="ba-amount"
            ref="input"
            v-model="amount"
            autocomplete="off"
            class="fm-input"
            inputmode="decimal"
            maxlength="16"
            :placeholder="t('比如 100')"
          />
        </div>
        <p v-if="problem" class="fm-err">{{ problem }}</p>
        <p v-else-if="isZero" class="fm-hint">
          {{
            t('填 0 等于不单独设置，会用平台默认值：{text}。', {
              text: platformText,
            })
          }}
        </p>
        <p v-else class="fm-hint">
          {{
            t('不小于 0，最多两位小数。平台默认：{text}。', {
              text: platformText,
            })
          }}
        </p>
      </template>

      <div v-else class="ba-box">
        <span class="sc-muted sc-small">{{ t('平台默认') }}</span>
        <b>{{ platformText }}</b>
        <p class="fm-hint">{{ t('平台调整默认值后，这里跟着变。') }}</p>
      </div>

      <p v-if="failed" class="fm-err">{{ failed }}</p>

      <p class="fm-hint ba-note">
        {{
          t(
            '余额跌破预警线时提醒一次，充值回到预警线以上以后再重新算；名下没有在用的机器时不提醒。提醒用「',
          )
        }}<RouterLink to="/account/notify" @click="open = false">{{
          t('消息接收设置')
        }}</RouterLink
        >{{ t('」里开着的方式发；不想收，可在那里关掉「余额不足提醒」。') }}
      </p>

      <div class="fm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
          {{ t('保存') }}
        </button>
      </div>
    </form>
  </ElDialog>
</template>

<style scoped>
.ba {
  font-size: 14px;
}

.ba-now {
  display: flex;
  gap: 12px;
  align-items: center;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--sc-split, #f0f0f0);
}

.ba-now img {
  flex: none;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.ba-now div,
.ba-box {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ba-now b,
.ba-box b {
  font-size: 16px;
  font-weight: 600;
}

.ba-label {
  display: block;
  margin: 16px 0 8px;
  font-size: 14px;
  color: var(--sc-text, inherit);
}

.ba-seg button {
  flex: 1;
}

.ba-amount {
  display: flex;
  gap: 8px;
  align-items: center;
}

.ba-amount span {
  font-size: 16px;
  font-weight: 600;
}

.ba-amount .fm-input {
  flex: 1;
  min-width: 0;
}

.ba-box {
  padding: 12px 16px;
  margin-top: 16px;
  background: var(--sc-fill, #fafafa);
  border-radius: var(--sc-radius, 2px);
}

.ba-box .fm-hint {
  margin-top: 2px;
}

.ba-note {
  padding-top: 12px;
  margin-top: 14px;
  border-top: 1px solid var(--sc-split, #f0f0f0);
}

.ba-note a {
  color: hsl(var(--primary));
}
</style>

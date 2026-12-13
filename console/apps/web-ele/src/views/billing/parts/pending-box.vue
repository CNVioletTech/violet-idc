<script lang="ts" setup>
import type { ScanResult } from '#/console/pay-action';

import { onMounted } from 'vue';

import { ElMessage } from 'element-plus';

import { t } from '#/console/i18n';
import { usePayPoll } from '#/console/pay-poll';

/**
 * 充值页上「正在确认刚才那笔充值有没有到账」的那一条（需求表 #4）。
 * 整页跳去付款（支付宝网页支付、微信 H5、易支付）以后跳回充值页时出现：跳回来不代表付了，
 * 到账以后端收到的回调为准，回调比跳回来晚的话页面取到的还是旧余额，所以回来以后接着查这一笔。
 *
 * 一出来马上查一次，之后每 3 秒查一次（查的规则见 console/pay-poll.ts，和扫码框共用），最多约 2 分钟。
 * 到点还没到账就停下来，写明回调可能稍晚、请稍后刷新——也可能是客户在支付页面退了回来、其实没付，
 * 所以两种情况都写上，并且一直有「不用查了」可以收起。到账、支付单关了由页面处理（check 的结果）。
 */
const props = withDefaults(
  defineProps<{
    /** 充了多少（已经带好货币符号的） */
    amount: string;
    /** 查一次结果 */
    check: () => Promise<ScanResult>;
    /** 隔多久自动查一次（毫秒） */
    interval?: number;
    /** 最多自动查几次；默认 40 次（3 秒一次约 2 分钟） */
    maxPolls?: number;
    /** 支付单号 */
    paymentNo: string;
  }>(),
  { interval: 3000, maxPolls: 40 },
);
const emit = defineEmits<{ closed: []; dismiss: []; done: [] }>();

const { checking, query, state } = usePayPoll({
  check: () => props.check(),
  interval: () => props.interval,
  maxPolls: () => props.maxPolls,
  onClosed: () => emit('closed'),
  onDone: () => emit('done'),
  onPending: () =>
    ElMessage.info({
      grouping: true,
      message: t('还没有查到到账。付款成功后一般几秒钟就到，请稍等再查。'),
    }),
});

// 一回来就查一次，不等 3 秒：多半这时候已经到账了
onMounted(() => query(false));
</script>

<template>
  <section class="sc-card pd" role="status">
    <div class="pd-text">
      <p v-if="state === 'stale'" class="pd-main warn">
        {{
          t(
            '还没有查到这笔充值到账。已经付了的话，回调可能稍晚，请稍后刷新；没有付款的话不用管它。',
          )
        }}
      </p>
      <p v-else class="pd-main">
        {{ t('正在确认刚才那笔充值有没有到账，到账后本页会自动更新余额。') }}
      </p>
      <p class="sc-muted sc-small">
        {{ t('充值 {amount}，支付单号', { amount }) }}
        <span class="sc-mono">{{ paymentNo }}</span>
      </p>
    </div>
    <div class="pd-row">
      <button
        v-if="state === 'stale'"
        class="sc-btn sc-btn--pri"
        :disabled="checking"
        type="button"
        @click="query(true)"
      >
        {{ t('再查一次') }}
      </button>
      <button class="sc-btn" type="button" @click="emit('dismiss')">
        {{ t('不用查了') }}
      </button>
    </div>
  </section>
</template>

<style scoped>
/* 蓝色提示条的样子（Ant Design 的 Alert），右边带按钮 */
.pd {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 16px;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  background: hsl(var(--primary) / 6%);
  border: 1px solid hsl(var(--primary) / 30%);
}

.pd-text {
  flex: 1;
  min-width: 220px;
}

.pd-main {
  font-weight: 600;
  line-height: 1.6;
}

.pd-main.warn {
  color: var(--sc-warn, #d46b08);
}

.pd-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>

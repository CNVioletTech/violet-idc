<script lang="ts" setup>
import type { ScanResult } from '#/console/pay-action';

import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';

import { ElMessage } from 'element-plus';

import { t } from '#/console/i18n';
import { usePayPoll } from '#/console/pay-poll';
import { wechatPay } from '#/utils/wechat-bridge';

/**
 * 微信收银台框（需求表 #4，微信 JSAPI 支付）：在微信里打开的页面，把后端给的调起参数交给微信，
 * 微信弹出自己的收银台；这里写现在到哪一步了，并且隔几秒问一次「到账了没有」。
 *
 * 到账只认查到的结果（check，和扫码框一样由页面给）。微信收银台回「成功」只说明可能付了
 * （微信自己写明不保证可靠），这时只写「支付结果确认中」并马上查一次，不当成已经到账；
 * 微信一直不回话、但查到已经到账的，照样算付完。
 * 客户取消、收银台报失败都写明，可以「重新支付」：再调起的还是这一笔（同一份调起参数），不重新下单。
 * 多久查一次见 console/pay-poll.ts（和扫码框共用）。
 *
 * 英文：下面几个默认文案留着中文原文，显示时再过一遍 t()；页面传进来的字过 t() 不会变。
 */
const props = withDefaults(
  defineProps<{
    /** 查一次结果 */
    check: () => Promise<ScanResult>;
    /** 这笔已经关了的时候写的话 */
    closedText?: string;
    /** 隔多久自动查一次（毫秒） */
    interval?: number;
    /** 最多自动查几次，超过就停下来等客户自己点；默认 200 次（3 秒一次约 10 分钟） */
    maxPolls?: number;
    /** 调起参数：付款接口应答里的 jsapi_params，原样交给微信 */
    params: Record<string, string>;
    /** 客户点了按钮但还没查到结果时提示的话 */
    pendingText?: string;
    /** 等到账的时候写在下面的一句 */
    waitingText?: string;
  }>(),
  {
    closedText: '这笔支付已经关闭，请重新发起。',
    interval: 3000,
    maxPolls: 200,
    pendingText: '还没有收到付款结果。付款成功后一般几秒钟就到，请稍等再查。',
    waitingText: '到账后本页会自动更新，不用手动刷新。',
  },
);
const emit = defineEmits<{ closed: []; done: [] }>();

/**
 * 收银台到哪一步了：opening 正在调起、收银台开着；confirming 微信说付完了，等到账；
 * cancelled 客户取消了；failed 收银台报失败；unavailable 没调起来（不在微信里）
 */
const phase = ref<
  'cancelled' | 'confirming' | 'failed' | 'opening' | 'unavailable'
>('opening');
/** 收银台报失败时微信的原话 */
const failure = ref('');
let alive = true;

const { checking, query, restart, state } = usePayPoll({
  check: () => props.check(),
  interval: () => props.interval,
  maxPolls: () => props.maxPolls,
  onClosed: () => emit('closed'),
  onDone: () => emit('done'),
  onPending: () =>
    ElMessage.info({ grouping: true, message: t(props.pendingText) }),
});

/** 收银台没开着、这笔也没关：可以再调起一次 */
const canRetry = computed(
  () =>
    state.value !== 'closed' &&
    ['cancelled', 'failed', 'unavailable'].includes(phase.value),
);

/** 调起微信收银台，等它关掉 */
async function openCashier() {
  phase.value = 'opening';
  failure.value = '';
  const r = await wechatPay(props.params);
  if (!alive) return;
  switch (r.kind) {
    case 'cancel': {
      phase.value = 'cancelled';
      break;
    }
    case 'fail': {
      phase.value = 'failed';
      failure.value = r.message;
      break;
    }
    case 'ok': {
      // 只说明可能付了：写「确认中」，马上查一次到账没有，查到了才算
      phase.value = 'confirming';
      query(false);
      break;
    }
    default: {
      phase.value = 'unavailable';
    }
  }
}

watch(
  () => props.params,
  () => {
    // 换了一笔（重新发起）：重新调起、重新开始等
    restart();
    openCashier();
  },
);

onMounted(openCashier);

onBeforeUnmount(() => {
  alive = false;
});
</script>

<template>
  <div class="wb">
    <h2 class="wb-title">{{ t('微信支付') }}</h2>

    <p v-if="state === 'closed'" class="wb-main warn">
      {{ t(closedText) }}
    </p>
    <template v-else>
      <p v-if="phase === 'opening'" class="wb-main">
        {{ t('正在打开微信收银台，请在弹出的窗口里完成付款。') }}
      </p>
      <p v-else-if="phase === 'confirming'" class="wb-main">
        {{ t('支付结果确认中…') }}
      </p>
      <p v-else-if="phase === 'cancelled'" class="wb-main warn">
        {{ t('已取消支付，可以重新支付。') }}
      </p>
      <p v-else-if="phase === 'failed'" class="wb-main warn">
        {{ t('微信收银台没有付成，可以重新支付，或者换一种支付方式。') }}
      </p>
      <p v-else class="wb-main warn">
        {{
          t(
            '没有打开微信收银台。请确认是在手机微信里打开的本页，然后重新支付；也可以换一种支付方式。',
          )
        }}
      </p>

      <p v-if="phase === 'failed' && failure" class="wb-why sc-small">
        {{ t('微信的提示：{text}', { text: failure }) }}
      </p>
      <p v-if="phase === 'confirming'" class="wb-line">
        {{ t('微信提示已经付款，正在等到账结果，以到账为准。') }}
      </p>
      <p v-if="state === 'stale'" class="wb-state sc-small warn">
        {{
          t(
            '等了很久还没有收到结果，已经不再自动查询。付完了请点下面的按钮再查一次。',
          )
        }}
      </p>
      <p v-else-if="!canRetry" class="wb-state sc-small">
        {{ t(waitingText) }}
      </p>
    </template>

    <div class="wb-row">
      <button
        v-if="canRetry"
        class="sc-btn sc-btn--pri"
        type="button"
        @click="openCashier"
      >
        {{ t('重新支付') }}
      </button>
      <button
        v-if="state !== 'closed'"
        class="sc-btn"
        :class="{ 'sc-btn--pri': !canRetry }"
        :disabled="checking"
        type="button"
        @click="query(true)"
      >
        {{ t('我已完成付款') }}
      </button>
      <slot></slot>
    </div>
  </div>
</template>

<style scoped>
.wb {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  text-align: center;
}

.wb-title {
  font-size: 16px;
  font-weight: 600;
}

.wb-main {
  max-width: 420px;
  margin-top: 6px;
  font-size: 16px;
  font-weight: 600;
  line-height: 1.6;
}

.wb-main.warn {
  color: var(--sc-warn, #d46b08);
}

.wb-line {
  max-width: 420px;
  line-height: 1.6;
}

/* 微信的原话可能是一长串地址，让它能折行 */
.wb-why {
  max-width: 420px;
  color: hsl(var(--muted-foreground));
  overflow-wrap: anywhere;
}

.wb-state {
  max-width: 420px;
  color: hsl(var(--muted-foreground));
}

.wb-state.warn {
  color: var(--sc-warn, #d46b08);
}

.wb-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: center;
  margin-top: 8px;
}
</style>

<script lang="ts" setup>
import type { ScanResult } from '#/console/pay-action';

import { onBeforeUnmount, onMounted, ref, watch } from 'vue';

import { ElMessage } from 'element-plus';

import { t } from '#/console/i18n';
import { usePayPoll } from '#/console/pay-poll';
import { qrImage } from '#/utils/qr-image';

/**
 * 扫码框：把一段内容在本地画成二维码，下面写怎么扫，然后每隔几秒问一次「办完了没有」。
 * 微信支付用它（微信给的 weixin://wxpay/… 只能画成码让微信扫，不能当网址打开）。
 *
 * 怎么算办完由用它的页面给（check）：办完了发 done，页面自己跳走或刷新；这笔已经关了就停下来写明。
 * 多久查一次、查不到怎么办、页面切到后台怎么办，见 console/pay-poll.ts（和微信收银台框共用）。
 *
 * 英文：下面几个默认文案留着中文原文，显示时再过一遍 t()；页面传进来的字（已经是当前语言的）过 t() 不会变。
 */
const props = withDefaults(
  defineProps<{
    /** 查一次结果 */
    check: () => Promise<ScanResult>;
    /** 这笔已经关了的时候写的话 */
    closedText?: string;
    /** 「我已经办完了」按钮上的字 */
    confirmText?: string;
    /** 二维码里的内容 */
    content: string;
    /** 隔多久自动查一次（毫秒） */
    interval?: number;
    /** 码下面的说明，一句一行 */
    lines: string[];
    /** 最多自动查几次，超过就停下来等客户自己点；默认 200 次（3 秒一次约 10 分钟） */
    maxPolls?: number;
    /** 客户点了按钮但还没查到结果时提示的话 */
    pendingText?: string;
    title: string;
    /** 等结果的时候写在说明下面的一句 */
    waitingText?: string;
  }>(),
  {
    closedText: '这笔支付已经关闭，请重新发起。',
    confirmText: '我已完成付款',
    interval: 3000,
    maxPolls: 200,
    pendingText: '还没有收到付款结果。付款成功后一般几秒钟就到，请稍等再查。',
    waitingText: '付款后本页会自动更新，不用手动刷新。',
  },
);
const emit = defineEmits<{ closed: []; done: [] }>();

const img = ref('');
/** 码没画出来（内容太长之类） */
const broken = ref(false);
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

async function draw() {
  broken.value = false;
  try {
    const url = await qrImage(props.content);
    if (alive) img.value = url;
  } catch {
    img.value = '';
    broken.value = true;
  }
}

watch(
  () => props.content,
  () => {
    // 换了一个码（重新发起）：重新画、重新开始等
    draw();
    restart();
  },
);

onMounted(draw);

onBeforeUnmount(() => {
  alive = false;
});
</script>

<template>
  <div class="sb">
    <h2 class="sb-title">{{ t(title) }}</h2>
    <div class="sb-code" :class="{ big: content.length > 200 }">
      <img v-if="img" :alt="t('二维码')" class="sb-img" :src="img" />
      <p v-else-if="broken" class="sb-broken">
        {{ t('二维码没有生成出来，请返回重试，或者换一种方式。') }}
      </p>
      <span v-else class="sc-muted sc-small">{{ t('正在生成二维码…') }}</span>
    </div>
    <p v-for="(line, i) in lines" :key="i" class="sb-line">{{ t(line) }}</p>
    <!-- 除了扫码以外的办法（手机上「打开支付宝付款」），由页面放进来 -->
    <slot name="extra"></slot>
    <p class="sb-state sc-small" :class="{ warn: state !== 'waiting' }">
      <template v-if="state === 'waiting'">{{ t(waitingText) }}</template>
      <template v-else-if="state === 'stale'">
        {{
          t(
            '等了很久还没有收到结果，已经不再自动查询。办完了请点下面的按钮再查一次。',
          )
        }}
      </template>
      <template v-else>{{ t(closedText) }}</template>
    </p>
    <div class="sb-row">
      <button
        v-if="state !== 'closed'"
        class="sc-btn sc-btn--pri"
        :disabled="checking"
        type="button"
        @click="query(true)"
      >
        {{ t(confirmText) }}
      </button>
      <slot></slot>
    </div>
  </div>
</template>

<style scoped>
.sb {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  text-align: center;
}

.sb-title {
  font-size: 16px;
  font-weight: 600;
}

/* 二维码底下垫一块白：暗色主题里码也要是白底黑块，扫码才认得出 */
.sb-code {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 240px;
  max-width: 100%;
  min-height: 240px;
  padding: 6px;
  background: #fff;
  border: 1px solid var(--sc-line, #d9d9d9);
  border-radius: var(--sc-radius, 2px);
}

/* 内容长的码（带签名的地址）格子密，放大一号才好扫 */
.sb-code.big {
  width: 320px;
  min-height: 320px;
}

.sb-img {
  display: block;
  width: 100%;
  height: auto;
}

.sb-broken {
  padding: 0 12px;
  font-size: 13px;
  color: var(--sc-err, #cf1322);
}

.sb-line {
  max-width: 420px;
  line-height: 1.6;
}

.sb-state {
  max-width: 420px;
  color: hsl(var(--muted-foreground));
}

.sb-state.warn {
  color: var(--sc-warn, #d46b08);
}

.sb-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: center;
  margin-top: 8px;
}
</style>

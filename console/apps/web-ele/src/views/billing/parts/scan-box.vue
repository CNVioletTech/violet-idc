<script lang="ts" setup>
import type { ScanResult } from '#/console/pay-action';

import { onBeforeUnmount, onMounted, ref, watch } from 'vue';

import { ElMessage } from 'element-plus';

import { qrImage } from '#/utils/qr-image';

/**
 * 扫码框：把一段内容在本地画成二维码，下面写怎么扫，然后每隔几秒问一次「办完了没有」。
 * 微信支付用它（微信给的 weixin://wxpay/… 只能画成码让微信扫，不能当网址打开）。
 *
 * 怎么算办完由用它的页面给（check）：办完了发 done，页面自己跳走或刷新；这笔已经关了就停下来写明。
 * 查不到（网络断了、接口出错）当成还没办完，接着等。
 *
 * 多久查一次照和后端的约定（reports/pay-bugs-2026-12/后端报告.md「前端要配合的」第 3 条）：每 3 秒一次，
 * 最多约 10 分钟，到点就不再自动查，留着按钮让客户自己再查一次；页面切到后台（别的标签页、别的应用）时不查，
 * 切回来马上查一次再接着查——在手机上付完款切回来的人不用等。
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
/** waiting 自动查询中；stale 等太久停了；closed 这笔已经关了 */
const state = ref<'closed' | 'stale' | 'waiting'>('waiting');
const checking = ref(false);
let polls = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
let alive = true;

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

const hidden = () => document.visibilityState === 'hidden';

function schedule() {
  clearTimeout(timer);
  if (!alive || state.value === 'closed') return;
  if (polls >= props.maxPolls) {
    state.value = 'stale';
    return;
  }
  // 页面在后台时不排下一次：切回来由 onVisible 马上查一次，再接着排
  if (hidden()) return;
  timer = setTimeout(() => {
    polls++;
    query(false);
  }, props.interval);
}

/** 查一次；byHand 是客户自己点的按钮，没查到要回一句话 */
async function query(byHand: boolean) {
  if (!alive || checking.value) return;
  clearTimeout(timer);
  checking.value = true;
  let r: ScanResult = 'pending';
  try {
    r = await props.check();
  } catch {
    /* 查不到就当还没办完 */
  }
  checking.value = false;
  if (!alive) return;
  if (r === 'done') {
    emit('done');
    return;
  }
  if (r === 'closed') {
    state.value = 'closed';
    emit('closed');
    return;
  }
  if (byHand) ElMessage.info({ grouping: true, message: props.pendingText });
  schedule();
}

/** 切到后台：停下不查。从别的应用、别的标签页切回来：马上查一次 */
function onVisible() {
  if (hidden()) clearTimeout(timer);
  else if (state.value !== 'closed') query(false);
}

watch(
  () => props.content,
  () => {
    // 换了一个码（重新发起）：重新画、重新开始等
    polls = 0;
    state.value = 'waiting';
    draw();
    schedule();
  },
);

onMounted(() => {
  draw();
  schedule();
  document.addEventListener('visibilitychange', onVisible);
});

onBeforeUnmount(() => {
  alive = false;
  clearTimeout(timer);
  document.removeEventListener('visibilitychange', onVisible);
});
</script>

<template>
  <div class="sb">
    <h2 class="sb-title">{{ title }}</h2>
    <div class="sb-code" :class="{ big: content.length > 200 }">
      <img v-if="img" alt="二维码" class="sb-img" :src="img" />
      <p v-else-if="broken" class="sb-broken">
        二维码没有生成出来，请返回重试，或者换一种方式。
      </p>
      <span v-else class="sc-muted sc-small">正在生成二维码…</span>
    </div>
    <p v-for="(line, i) in lines" :key="i" class="sb-line">{{ line }}</p>
    <p class="sb-state sc-small" :class="{ warn: state !== 'waiting' }">
      <template v-if="state === 'waiting'">{{ waitingText }}</template>
      <template v-else-if="state === 'stale'">
        等了很久还没有收到结果，已经不再自动查询。办完了请点下面的按钮再查一次。
      </template>
      <template v-else>{{ closedText }}</template>
    </p>
    <div class="sb-row">
      <button
        v-if="state !== 'closed'"
        class="sc-btn sc-btn--pri"
        :disabled="checking"
        type="button"
        @click="query(true)"
      >
        {{ confirmText }}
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
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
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
  color: #c62f2f;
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
  color: #b4540a;
}

.sb-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: center;
  margin-top: 8px;
}
</style>

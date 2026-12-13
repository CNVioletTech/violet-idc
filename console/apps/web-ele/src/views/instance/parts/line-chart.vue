<script lang="ts" setup>
import { computed, ref } from 'vue';

import { t } from '#/console/i18n';

/**
 * 一条折线加浅色面积。不带坐标轴；数值的峰值、当前值由调用方用文字写在旁边。
 *
 * 给了 values2 时再画第二条线（不带面积，换个颜色），两条共用一个纵轴：
 * 监控页的硬盘读 / 写、网卡出 / 入（#110 A6 / A7）。图例由调用方写，颜色见 .lc-line2。
 *
 * 悬浮看数值（2026-12 第 2 步第 4 批补回，资源洞察的趋势图也用）：鼠标移到图上（手机上点按 / 按住滑）时，
 * 在离得最近的那个点上画一条竖线、一个小圆点，旁边一个小提示框写这个点的数值；两条线时两个值都写。
 * 给了 labels（每个点的时间，和 values 一一对应）就在提示框第一行写时间；unit 是数值后面的单位；
 * name / name2 是两条线各叫什么（只有一条线可以不给）。这几项都可不给，老的用法不用改。
 * hover 设成 false 关掉悬浮（概览里的小图太矮，不需要）。
 */
const props = withDefaults(
  defineProps<{
    /** 提示框里数值保留几位小数 */
    digits?: number;
    /** 要不要悬浮提示 */
    hover?: boolean;
    /** 每个点的时间（或别的说明），和 values 一一对应 */
    labels?: string[];
    /** 纵轴上限；不给就取数据最大值的 1.15 倍 */
    max?: number;
    /** 第一条线叫什么 */
    name?: string;
    /** 第二条线叫什么 */
    name2?: string;
    /** 数值后面的单位，如 %、GB、Mbps */
    unit?: string;
    values: number[];
    /** 第二条线，可不给 */
    values2?: number[];
  }>(),
  {
    digits: 1,
    hover: true,
    labels: () => [],
    max: 0,
    name: '',
    name2: '',
    unit: '',
    values2: () => [],
  },
);

const W = 300;
const H = 100;

const top = computed(() =>
  props.max > 0
    ? props.max
    : Math.max(...props.values, ...props.values2, 1e-9) * 1.15,
);

/** 一个值在图上的纵坐标（0–H，和折线用同一个算法） */
const yOf = (y: number) =>
  H - (Math.max(0, Math.min(y, top.value)) / top.value) * (H - 6) - 3;

function toLine(v: number[]) {
  if (v.length < 2) return '';
  const pts = v.map((y, i) => {
    const px = (i / (v.length - 1)) * W;
    return `${px.toFixed(1)} ${yOf(y).toFixed(1)}`;
  });
  return `M${pts.join(' L')}`;
}

const path = computed(() => {
  const v = props.values;
  if (v.length < 2) return null;
  const line = toLine(v);
  return {
    area: `${line} L${W} ${H} L0 ${H} Z`,
    line,
    line2: toLine(props.values2),
  };
});

/* ---------- 悬浮 ---------- */
/** 现在指着第几个点；没指着是 -1 */
const at = ref(-1);

function locate(e: PointerEvent) {
  if (!props.hover) return;
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
  const n = props.values.length;
  if (n < 2 || box.width <= 0) return;
  const ratio = Math.max(0, Math.min(1, (e.clientX - box.left) / box.width));
  at.value = Math.round(ratio * (n - 1));
}

function leave() {
  at.value = -1;
}

const fmt = (v: number | undefined) =>
  `${Number.isFinite(v) ? Number(v).toFixed(props.digits) : '—'}${
    props.unit ? ` ${props.unit}`.replace(' %', '%') : ''
  }`;

const tip = computed(() => {
  const i = at.value;
  const n = props.values.length;
  if (i < 0 || i >= n || n < 2) return null;
  const x = (i / (n - 1)) * 100;
  const rows = [
    {
      key: 'a',
      name: props.name,
      text: fmt(props.values[i]),
      y: (yOf(props.values[i] ?? 0) / H) * 100,
    },
  ];
  if (props.values2.length > i)
    rows.push({
      key: 'b',
      name: props.name2,
      text: fmt(props.values2[i]),
      y: (yOf(props.values2[i] ?? 0) / H) * 100,
    });
  return { label: props.labels[i] ?? '', rows, x };
});
</script>

<template>
  <div
    v-if="path"
    class="lc"
    :class="{ 'is-hover': hover }"
    @pointerdown="locate"
    @pointerleave="leave"
    @pointermove="locate"
  >
    <svg
      aria-hidden="true"
      class="lc-svg"
      preserveAspectRatio="none"
      :viewBox="`0 0 ${W} ${H}`"
    >
      <path
        v-for="i in 3"
        :key="i"
        class="lc-grid"
        :d="`M0 ${(H / 4) * i} H${W}`"
        vector-effect="non-scaling-stroke"
      />
      <path class="lc-area" :d="path.area" />
      <path class="lc-line" :d="path.line" vector-effect="non-scaling-stroke" />
      <path
        v-if="path.line2"
        class="lc-line2"
        :d="path.line2"
        vector-effect="non-scaling-stroke"
      />
    </svg>
    <template v-if="tip">
      <i class="lc-cursor" :style="{ left: `${tip.x}%` }"></i>
      <i
        v-for="r in tip.rows"
        :key="r.key"
        class="lc-dot"
        :class="`lc-dot--${r.key}`"
        :style="{ left: `${tip.x}%`, top: `${r.y}%` }"
      ></i>
      <div
        class="lc-tip"
        :class="{ 'is-left': tip.x > 55 }"
        role="status"
        :style="
          tip.x > 55 ? { right: `${100 - tip.x}%` } : { left: `${tip.x}%` }
        "
      >
        <div v-if="tip.label" class="lc-tip__time">{{ tip.label }}</div>
        <div v-for="r in tip.rows" :key="r.key" class="lc-tip__row">
          <i
            v-if="tip.rows.length > 1 || r.name"
            :class="`lc-sw lc-sw--${r.key}`"
          ></i>
          <span v-if="r.name">{{ r.name }}</span>
          <b>{{ r.text }}</b>
        </div>
      </div>
    </template>
  </div>
  <div v-else class="lc lc-empty">{{ t('暂时没有数据') }}</div>
</template>

<style scoped>
.lc {
  position: relative;
  display: block;
  width: 100%;
  height: 100%;
}

/* 手机上按住左右滑是看数值，上下滑照常滚页面 */
.lc.is-hover {
  touch-action: pan-y;
  cursor: crosshair;
}

.lc-svg {
  display: block;
  width: 100%;
  height: 100%;
}

.lc-grid {
  fill: none;
  stroke: hsl(var(--border));
  stroke-width: 1;
}

.lc-area {
  fill: hsl(var(--primary) / 9%);
}

.lc-line {
  fill: none;
  stroke: hsl(var(--primary));
  stroke-width: 1.6;
}

/* 第二条线的颜色：调用方的图例用同一个色值（detail.vue .id-legend） */
.lc-line2 {
  fill: none;
  stroke: #d6336c;
  stroke-width: 1.6;
}

/* 悬浮：竖线、圆点、提示框都不接鼠标事件，免得挡住下面的图 */
.lc-cursor,
.lc-dot,
.lc-tip {
  position: absolute;
  pointer-events: none;
}

.lc-cursor {
  top: 0;
  bottom: 0;
  width: 0;
  border-left: 1px dashed rgb(0 0 0 / 25%);
}

.lc-dot {
  box-sizing: border-box;
  width: 8px;
  height: 8px;
  margin: -4px 0 0 -4px;
  background: #fff;
  border: 2px solid hsl(var(--primary));
  border-radius: 50%;
}

.lc-dot--b {
  border-color: #d6336c;
}

.lc-tip {
  top: 4px;
  z-index: 5;
  padding: 6px 8px;
  margin: 0 8px;
  font-size: 12px;
  line-height: 18px;
  color: rgb(0 0 0 / 88%);
  white-space: nowrap;
  background: #fff;
  border-radius: 2px;
  box-shadow:
    0 6px 16px 0 rgb(0 0 0 / 8%),
    0 3px 6px -4px rgb(0 0 0 / 12%),
    0 9px 28px 8px rgb(0 0 0 / 5%);
}

.lc-tip__time {
  color: rgb(0 0 0 / 45%);
}

.lc-tip__row {
  display: flex;
  gap: 6px;
  align-items: center;
}

.lc-tip__row b {
  margin-left: auto;
  font-weight: 600;
}

.lc-sw {
  width: 8px;
  height: 2px;
  background: hsl(var(--primary));
}

.lc-sw--b {
  background: #d6336c;
}

.lc-empty {
  display: grid;
  place-items: center;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}
</style>

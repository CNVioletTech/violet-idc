<script lang="ts" setup>
import { computed } from 'vue';

import { niceTicks } from './shared';

/**
 * 简单的柱状图（#110 B5 监控页的每日流量）：一根柱一天，左边纵轴刻度，下面日期。
 * 用 HTML 画（不是拉伸的 SVG），字不变形。柱上的小字（tag）和淡色（dim，如今天还没过完）由调用方给。
 */
export interface Bar {
  /** 柱上方的小字，可不给 */
  tag?: string;
  /** 淡色显示（还没过完的今天） */
  dim?: boolean;
  label: string;
  /** 鼠标停上去的说明 */
  title?: string;
  value: number;
}

const props = withDefaults(defineProps<{ items: Bar[]; unit?: string }>(), {
  unit: '',
});

const ticks = computed(() =>
  niceTicks(Math.max(0, ...props.items.map((b) => b.value))),
);
const top = computed(() => ticks.value.at(-1) || 1);
const pct = (v: number) =>
  `${Math.max(0, Math.min(100, (Math.max(0, v) / top.value) * 100))}%`;
/** 天数多时隔几个写一个日期，最后一个总写 */
const every = computed(() => Math.max(1, Math.ceil(props.items.length / 12)));
const showLabel = (i: number) =>
  i % every.value === 0 || i === props.items.length - 1;
</script>

<template>
  <div v-if="items.length > 0" class="bc">
    <div class="bc-y" aria-hidden="true">
      <div class="bc-y-in">
        <span v-for="t in ticks" :key="t" :style="{ bottom: pct(t) }">
          {{ t }}<template v-if="t === top && unit"> {{ unit }}</template>
        </span>
      </div>
    </div>
    <div class="bc-main">
      <div class="bc-plot">
        <div class="bc-area">
          <i
            v-for="t in ticks"
            :key="`g${t}`"
            aria-hidden="true"
            class="bc-grid"
            :style="{ bottom: pct(t) }"
          ></i>
          <div
            v-for="(b, i) in items"
            :key="i"
            class="bc-col"
            :title="b.title || undefined"
          >
            <div
              class="bc-bar"
              :class="{ 'is-dim': b.dim }"
              :style="{ height: pct(b.value) }"
            >
              <span v-if="b.tag" class="bc-tag">{{ b.tag }}</span>
            </div>
          </div>
        </div>
      </div>
      <div class="bc-x">
        <span v-for="(b, i) in items" :key="i">{{
          showLabel(i) ? b.label : ''
        }}</span>
      </div>
    </div>
  </div>
  <div v-else class="bc-empty">暂时没有数据</div>
</template>

<style scoped>
.bc {
  display: flex;
  gap: 8px;
  height: 100%;
  font-size: 11px;
  color: hsl(var(--muted-foreground));
}

/* 纵轴刻度和画图区上下对齐：上面留出柱顶小字的 18px，下面是日期那一行的 20px（加底线 1px） */
.bc-y {
  padding: 18px 0 21px;
  white-space: nowrap;
}

.bc-y-in {
  position: relative;
  height: 100%;
}

/* 占位：撑出纵轴宽度（刻度是绝对定位的） */
.bc-y-in::before {
  display: block;
  visibility: hidden;
  height: 0;
  content: '0000 GB';
}

.bc-y span {
  position: absolute;
  right: 0;
  line-height: 1;
  transform: translateY(50%);
}

.bc-main {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.bc-plot {
  flex: 1;
  min-height: 0;
  padding-top: 18px;
  border-bottom: 1px solid hsl(var(--border));
}

.bc-area {
  position: relative;
  display: flex;
  gap: 6px;
  align-items: flex-end;
  height: 100%;
}

.bc-grid {
  position: absolute;
  right: 0;
  left: 0;
  height: 1px;
  background: hsl(var(--border) / 70%);
}

.bc-col {
  display: flex;
  flex: 1;
  align-items: flex-end;
  justify-content: center;
  min-width: 0;
  height: 100%;
}

.bc-bar {
  position: relative;
  z-index: 1;
  width: 70%;
  max-width: 48px;
  min-height: 1px;
  background: hsl(var(--primary));
  border-radius: 3px 3px 0 0;
}

.bc-bar.is-dim {
  background: hsl(var(--primary) / 40%);
}

.bc-tag {
  position: absolute;
  bottom: 100%;
  left: 50%;
  padding-bottom: 2px;
  font-weight: 600;
  color: hsl(var(--foreground));
  white-space: nowrap;
  transform: translateX(-50%);
}

.bc-x {
  display: flex;
  gap: 6px;
  height: 20px;
  padding-top: 4px;
}

.bc-x span {
  flex: 1;
  min-width: 0;
  overflow: visible;
  text-align: center;
  white-space: nowrap;
}

.bc-empty {
  display: grid;
  place-items: center;
  height: 100%;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}
</style>

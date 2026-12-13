<script lang="ts" setup>
import { computed, ref, watch } from 'vue';

import { t } from '#/console/i18n';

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
/**
 * 点（手机上是按）一根柱子，把它的说明（title）写在图的上沿；再点一下或点别的柱子换掉 / 收起。
 * 鼠标停上去的浏览器提示手机上出不来，原来手机上只看得到最高那天和今天的数。
 */
const picked = ref(-1);
function pick(i: number) {
  if (!props.items[i]?.title) return;
  picked.value = picked.value === i ? -1 : i;
}
watch(
  () => props.items,
  () => {
    picked.value = -1;
  },
);

/**
 * 天数多时隔几个写一个日期，最后一个总写。最后一个带着「今天」比别的长、往左伸（见样式），
 * 所以隔着写的时候紧挨在它前面的那一个不写，免得两个日期叠在一起（手机上会）。
 */
const every = computed(() => Math.max(1, Math.ceil(props.items.length / 12)));
function showLabel(i: number) {
  const last = props.items.length - 1;
  if (i === last) return true;
  if (i % every.value !== 0) return false;
  return every.value === 1 || last - i > every.value * 1.5;
}
</script>

<template>
  <div v-if="items.length > 0" class="bc">
    <div class="bc-y" aria-hidden="true">
      <div class="bc-y-in">
        <span v-for="v in ticks" :key="v" :style="{ bottom: pct(v) }">
          {{ v }}<template v-if="v === top && unit"> {{ unit }}</template>
        </span>
      </div>
    </div>
    <div class="bc-main">
      <div class="bc-plot">
        <div v-if="items[picked]?.title" class="bc-pick">
          {{ items[picked]!.title }}
        </div>
        <div class="bc-area">
          <i
            v-for="v in ticks"
            :key="`g${v}`"
            aria-hidden="true"
            class="bc-grid"
            :style="{ bottom: pct(v) }"
          ></i>
          <div
            v-for="(b, i) in items"
            :key="i"
            class="bc-col"
            :class="{ 'is-picked': picked === i }"
            :title="b.title || undefined"
            @click="pick(i)"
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
        <span v-for="(b, i) in items" :key="i"
          ><em>{{ showLabel(i) ? b.label : '' }}</em></span
        >
      </div>
    </div>
  </div>
  <div v-else class="bc-empty">{{ t('暂时没有数据') }}</div>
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
  position: relative;
  flex: 1;
  min-height: 0;
  padding-top: 18px;
  border-bottom: 1px solid #f0f0f0;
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
  background: #f0f0f0;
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
  border-radius: 2px 2px 0 0;
}

.bc-col.is-picked .bc-bar {
  outline: 2px solid hsl(var(--primary) / 35%);
  outline-offset: 1px;
}

/* 点中的那一天的说明：盖在图的上沿（柱顶小字那一行），一行放不下就折行 */
.bc-pick {
  position: absolute;
  top: 0;
  right: 0;
  left: 0;
  z-index: 2;
  padding: 2px 6px;
  font-size: 12px;
  line-height: 16px;
  color: hsl(var(--foreground));
  text-align: center;
  background: hsl(var(--background) / 92%);
  border: 1px solid #f0f0f0;
  border-radius: 2px;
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

.bc-x em {
  font-style: normal;
}

/*
 * 最后一个日期（「12-13 今天」）比一根柱子宽时往左边伸，不伸出卡片右边（手机上会被切掉）；
 * 放得下时照旧居中（两边 auto 的外边距在放不下时归零，这时按靠右排）。
 */
.bc-x span:last-child {
  display: flex;
  justify-content: flex-end;
}

.bc-x span:last-child em {
  flex: none;
  margin: 0 auto;
}

.bc-empty {
  display: grid;
  place-items: center;
  height: 100%;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}
</style>

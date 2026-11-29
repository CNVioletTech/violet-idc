<script lang="ts" setup>
import { computed } from 'vue';

/**
 * 一条折线加浅色面积。只画趋势，不带坐标轴和悬浮提示；
 * 数值的峰值、当前值由调用方用文字写在旁边。
 */
const props = withDefaults(
  defineProps<{
    /** 纵轴上限；不给就取数据最大值的 1.15 倍 */
    max?: number;
    values: number[];
  }>(),
  { max: 0 },
);

const W = 300;
const H = 100;

const path = computed(() => {
  const v = props.values;
  if (v.length < 2) return null;
  const top = props.max > 0 ? props.max : Math.max(...v, 1e-9) * 1.15;
  const pts = v.map((y, i) => {
    const px = (i / (v.length - 1)) * W;
    const py = H - (Math.max(0, Math.min(y, top)) / top) * (H - 6) - 3;
    return `${px.toFixed(1)} ${py.toFixed(1)}`;
  });
  const line = `M${pts.join(' L')}`;
  return { area: `${line} L${W} ${H} L0 ${H} Z`, line };
});
</script>

<template>
  <svg
    v-if="path"
    aria-hidden="true"
    class="lc"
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
  </svg>
  <div v-else class="lc lc-empty">暂时没有数据</div>
</template>

<style scoped>
.lc {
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

.lc-empty {
  display: grid;
  place-items: center;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}
</style>

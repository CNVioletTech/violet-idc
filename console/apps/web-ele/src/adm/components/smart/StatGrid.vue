<!--
  统计卡栅格（管理端/用户端通用）

  用 CSS auto-fit 网格而不是 el-row + el-col：
  el-col 要求各列 span 手算合计为 24，写错就右侧留白（ops/insight 曾是 4+5+5+5=19），
  且各卡高度随内容长短不齐。网格版本不需要算 span、天然等高、天然撑满。
-->
<template>
  <div class="sg" :style="{ '--sg-min': minWidth }" v-loading="loading">
    <div
      v-for="(it, i) in items"
      :key="`${it.label}-${i}`"
      class="sg-card"
      :class="[`sg-${it.tone || 'primary'}`, { 'sg-clickable': !!it.to }]"
      @click="go(it)"
    >
      <!-- 配图：给了 art 用 3D 图标，否则用线条图标垫一块浅色底 -->
      <img v-if="it.art" class="sg-art" :src="art(it.art)" alt="" />
      <div v-else-if="it.icon" class="sg-medal">
        <el-icon :size="20"><component :is="it.icon" /></el-icon>
      </div>

      <div class="sg-main">
        <div class="sg-value" :class="{ 'sg-em': it.emphasis }">
          <span class="sg-num">{{ it.value }}</span>
          <span v-if="it.unit" class="sg-unit">{{ it.unit }}</span>
        </div>
        <div class="sg-label">
          {{ it.label }}
          <span
            v-if="it.trend != null"
            class="sg-trend"
            :class="it.trend >= 0 ? 'sg-up' : 'sg-down'"
          >
            {{ it.trend >= 0 ? '↑' : '↓' }}{{ Math.abs(it.trend).toFixed(1) }}%
          </span>
        </div>
        <div v-if="it.sub" class="sg-sub">{{ it.sub }}</div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
  import type { Component } from 'vue';
  import { useRouter } from 'vue-router';
  import { art } from '#/admin/kit';

  export interface StatItem {
    label: string;
    value: string | number;
    /** 值后缀，如 /月、个、% */
    unit?: string;
    /** 底部补充说明 */
    sub?: string;
    /** 语义色：决定图标底色，emphasis 时也决定数值颜色 */
    tone?:
      | 'primary'
      | 'success'
      | 'warning'
      | 'danger'
      | 'info'
      | 'purple'
      | 'cyan';
    /** @element-plus/icons-vue 的图标组件 */
    icon?: Component;
    /** 3D 图标的名字（src/assets/line 下，不带扩展名）；给了就不显示 icon */
    art?: string;
    /** 同比/环比百分比，正负自动配色 */
    trend?: number;
    /** 数值本身用 tone 着色（用于"要钱的数"和告警数） */
    emphasis?: boolean;
    /** 传了就可点击跳转，卡片同时获得可交互的视觉反馈 */
    to?: string;
  }

  defineOptions({ name: 'SmartStatGrid' });

  withDefaults(
    defineProps<{
      items: StatItem[];
      loading?: boolean;
      /** 单卡最小宽度，决定一行放几张；窄内容可调小 */
      minWidth?: string;
    }>(),
    { loading: false, minWidth: '190px' }
  );

  const router = useRouter();
  const go = (it: StatItem) => {
    if (it.to) router.push(it.to);
  };
</script>

<style lang="scss" scoped>
  // 版式照客户端总览页的待办卡：左边图标，右边大数字、名称、补充说明。
  // 尺寸是量原型得来的：内距 14px 16px、图标 52px、数字 26px/600、说明 12px。
  .sg {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(var(--sg-min, 190px), 1fr));
    gap: 12px;
    margin-bottom: 12px;
  }

  .sg-card {
    --sg-c: var(--el-color-primary);
    --sg-bg: var(--el-color-primary-light-9);

    box-sizing: border-box;
    display: flex;
    gap: 14px;
    align-items: center;
    min-width: 0;
    min-height: 82px;
    padding: 14px 16px;
    background: hsl(var(--card));
    border: 1px solid hsl(var(--border));
    border-radius: 8px;
  }

  .sg-clickable {
    cursor: pointer;

    &:hover {
      border-color: var(--el-color-primary);
    }
  }

  .sg-art {
    flex: none;
    width: 52px;
    height: 52px;
    object-fit: contain;
  }

  // 线条图标垫一块浅色底；颜色只在这一处出现，整张卡不花
  .sg-medal {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 44px;
    height: 44px;
    color: var(--sg-c);
    background: var(--sg-bg);
    border-radius: 10px;
  }

  .sg-main {
    flex: 1;
    min-width: 0;
  }

  .sg-value {
    font-size: 26px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    line-height: 1.1;
    color: hsl(var(--foreground));
    white-space: nowrap;
  }

  .sg-em {
    color: var(--sg-c);
  }

  .sg-unit {
    margin-left: 2px;
    font-size: 13px;
    font-weight: 400;
    color: #6a7181;
  }

  .sg-label {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    margin-top: 2px;
    font-size: 12px;
    line-height: 1.6;
    color: #6a7181;
  }

  .sg-sub {
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 12px;
    line-height: 1.6;
    color: #6a7181;
    white-space: nowrap;
  }

  .sg-trend {
    padding: 0 6px;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
    border-radius: 3px;

    &.sg-up {
      color: var(--el-color-success);
      background: var(--el-color-success-light-9);
    }

    &.sg-down {
      color: var(--el-color-danger);
      background: var(--el-color-danger-light-9);
    }
  }

  .sg-primary {
    --sg-c: var(--el-color-primary);
    --sg-bg: hsl(var(--primary) / 9%);
  }

  .sg-success {
    --sg-c: var(--el-color-success);
    --sg-bg: var(--el-color-success-light-9);
  }

  .sg-warning {
    --sg-c: var(--el-color-warning);
    --sg-bg: var(--el-color-warning-light-9);
  }

  .sg-danger {
    --sg-c: var(--el-color-danger);
    --sg-bg: var(--el-color-danger-light-9);
  }

  .sg-info {
    --sg-c: var(--el-color-info);
    --sg-bg: var(--el-color-info-light-9);
  }

  // 紫、青两档并回主色：这一版只用一套主色，不再另起颜色
  .sg-purple,
  .sg-cyan {
    --sg-c: var(--el-color-primary);
    --sg-bg: hsl(var(--primary) / 9%);
  }
</style>

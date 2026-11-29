<!-- 个人中心「一行一项」：图标 + 标题 + 状态 + 说明 + 右侧操作 -->
<template>
  <div class="pf-row">
    <div class="pf-row-icon"
      ><el-icon><component :is="icon" /></el-icon
    ></div>
    <div class="pf-row-main">
      <div class="pf-row-title">
        <span>{{ title }}</span>
        <el-tag
          v-if="status"
          :type="status.type"
          effect="light"
          size="small"
          disable-transitions
        >
          {{ status.text }}
        </el-tag>
      </div>
      <div class="pf-row-desc"
        ><slot name="desc">{{ desc }}</slot></div
      >
    </div>
    <div class="pf-row-action"><slot></slot></div>
  </div>
</template>

<script lang="ts" setup>
  import type { Component } from 'vue';

  defineProps<{
    icon: Component;
    title: string;
    desc?: string;
    status?: {
      text: string;
      type: 'primary' | 'success' | 'warning' | 'info' | 'danger';
    } | null;
  }>();
</script>

<style lang="scss" scoped>
  .pf-row {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 16px 20px;

    & + & {
      border-top: 1px solid var(--el-border-color-lighter);
    }
  }

  .pf-row-icon {
    width: 40px;
    height: 40px;
    flex: none;
    display: grid;
    place-items: center;
    border-radius: 10px;
    font-size: 19px;
    color: var(--el-color-primary);
    background: var(--el-color-primary-light-9);
  }

  .pf-row-main {
    flex: 1;
    min-width: 0;
  }

  .pf-row-title {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    font-weight: 500;
    color: var(--el-text-color-primary);
  }

  .pf-row-desc {
    margin-top: 4px;
    font-size: 13px;
    line-height: 1.6;
    color: var(--el-text-color-secondary);
    word-break: break-all;
  }

  .pf-row-action {
    flex: none;
    display: flex;
    gap: 8px;
  }

  @media screen and (max-width: 560px) {
    .pf-row {
      align-items: flex-start;
      gap: 12px;
      padding: 14px 16px;
    }

    .pf-row-icon {
      width: 34px;
      height: 34px;
    }
  }

  /* 暗色下深色品牌色做图标会看不清，提亮一些 */
  html.dark .pf-row-icon {
    color: color-mix(in srgb, var(--el-color-primary) 65%, #fff);
  }
</style>

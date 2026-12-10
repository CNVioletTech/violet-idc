<script lang="ts" setup>
import { onBeforeUnmount, onMounted } from 'vue';
import { useRouter } from 'vue-router';

import { useRefresh } from '@vben/hooks';
import { ListIndentDecrease, ListIndentIncrease, RotateCw } from '@vben/icons';
import { preferences } from '@vben/preferences';

import { t } from '#/admin/kit/i18n';

import { toggleCollapsed } from './look';
import { installTopNav } from './top-nav';

/**
 * 经典版样式顶栏的左边：收起 / 展开侧栏、刷新当前页（后面跟着 Vben 的面包屑）。
 * Vben 自带的顶栏按钮是把整个侧栏藏起来，经典版是收成一列图标，所以自己画一个。
 */
const { refresh } = useRefresh();

// 混合菜单里点顶栏上的菜单组直接进页面（top-nav.ts）。这个组件只在管理后台的外壳里挂
const router = useRouter();
let uninstall: (() => void) | undefined;
onMounted(() => (uninstall = installTopNav(router)));
onBeforeUnmount(() => uninstall?.());
</script>

<template>
  <div class="as-hl">
    <button
      v-if="preferences.app.layout !== 'header-nav'"
      class="as-tool"
      :title="preferences.sidebar.collapsed ? t('展开菜单') : t('收起菜单')"
      type="button"
      @click="toggleCollapsed"
    >
      <ListIndentIncrease v-if="preferences.sidebar.collapsed" class="size-4" />
      <ListIndentDecrease v-else class="size-4" />
    </button>
    <button class="as-tool" :title="t('刷新')" type="button" @click="refresh">
      <RotateCw class="size-4" />
    </button>
  </div>
</template>

<script lang="ts" setup>
/**
 * 合并页：几个原来各自成菜单的页面并成一个入口（客户列表、日志中心、运行状态、公告与站内信），
 * 上面一排页签，下面是当前页签对应的原页面，原页面本身不改。
 *
 * 页签写在菜单表（admin/menu.ts）里，每个页签带原来那一页的权限点和功能键：
 * 管理员只看得到自己有权限、这一版也有的页签（这一版没有的页签 router/guard.ts 已经从 meta.tabs 里去掉了）。
 * 当前页签记在地址的 ?tab= 上，改造前的地址跳过来时带着它（router/routes/modules/admin.ts）。
 */
import type { AdminTab } from '#/admin/menu';
import type { TabMeta } from '#/router/routes/modules/admin';

import { computed, defineAsyncComponent, markRaw } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { hasPermission, t } from '#/admin/kit';
import { eachAdminPage } from '#/admin/menu';
import { componentOf } from '#/admin/pages';
import { activeTab, visibleTabs } from '#/admin/tabbed';

defineOptions({ name: 'AdminTabbedPage' });

const route = useRoute();
const router = useRouter();

/** 这一页在菜单表里的定义（页签对应哪个页面文件） */
const page = computed(
  () => eachAdminPage().find(({ page: p }) => p.path === route.path)?.page,
);

const tabs = computed(() =>
  visibleTabs(
    page.value?.tabs,
    route.meta.tabs as TabMeta[] | undefined,
    hasPermission,
  ),
);

const active = computed(() => activeTab(tabs.value, route.query.tab));

/** 页签的页面组件：建一次、记下来，切回来不重新取 */
const loaded = new Map<string, any>();
function viewOf(tab: AdminTab) {
  if (!loaded.has(tab.key)) {
    loaded.set(
      tab.key,
      markRaw(defineAsyncComponent(componentOf(tab) as () => Promise<any>)),
    );
  }
  return loaded.get(tab.key);
}

const current = computed(() => {
  const tab = tabs.value.find((x) => x.key === active.value);
  return tab ? viewOf(tab) : null;
});

/** 换页签：只留 ?tab=，上一个页签自己的筛选参数不带过去 */
function select(key: number | string) {
  if (key === active.value) return;
  router.replace({ path: route.path, query: { tab: String(key) } });
}
</script>

<template>
  <div class="adm-tabbed">
    <div class="adm-tabbed__bar">
      <el-tabs :model-value="active" @tab-change="select">
        <el-tab-pane
          v-for="x in tabs"
          :key="x.key"
          :label="t(x.title)"
          :name="x.key"
        />
      </el-tabs>
    </div>
    <component :is="current" v-if="current" :key="active" />
    <el-empty v-else :description="t('没有可以查看的内容')" />
  </div>
</template>

<style scoped>
.adm-tabbed__bar {
  padding: 4px 16px 0;
  margin: 16px 16px 0;
  background: var(--el-bg-color);
  border-radius: 6px;
}

.adm-tabbed__bar :deep(.el-tabs__header) {
  margin: 0;
}

.adm-tabbed__bar :deep(.el-tabs__nav-wrap::after) {
  display: none;
}

/* 下面的原页面自己有一圈留白，顶上和页签栏之间收一点 */
.adm-tabbed > :deep(.kit-page) {
  padding-top: 12px;
}
</style>

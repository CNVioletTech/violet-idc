<script lang="ts" setup>
/**
 * 设置总览（系统管理 › 设置总览）：只查不改。搜一项配置、看它现在的值、点「去修改」到能改它的那一页。
 *
 * 2.6.0.0 这一页叫「设置中心」，把分散的设置聚在一页里直接改——同一项配置两个地方能改。
 * 2.6.0.1 起（需求表 #22）各项配置回到原来各自的页面改，这一页不再有输入框和保存按钮，
 * 也不调任何保存接口：只读系统配置、站点配置、插件、币种、可用区这几个原来就有的列表接口。
 * 清单怎么排、每一项去哪改，见 admin/settings-overview.ts。
 *
 * 每一类按原来那一页的权限点显示：没有「系统配置-查看」的看不到系统配置那几行；
 * 「去修改」只在这个管理员进得去那一页时是链接，进不去的写明没有权限。
 * 搜的词记在地址的 ?q= 上，刷新、发给别人都还在。搜索栏固定在顶上（需求表 #21）。
 */
import type {
  OverviewData,
  OverviewGroup,
  OverviewRow,
} from '#/admin/settings-overview';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { preferences } from '@vben/preferences';

import { ElButton, ElInput, ElTag } from 'element-plus';

import { hasPermission, KitMessage, KitPage, t } from '#/admin/kit';
import { adminGroups } from '#/admin/menu';
import { canVisit } from '#/admin/page-link';
import { usePinUnderHeader } from '#/admin/pin-under-header';
import { buildOverview, searchOverview } from '#/admin/settings-overview';
import { listZones } from '#/api/admin-delivery';
import {
  getBaseCurrency,
  listPluginBriefs,
  listSiteConfigs,
  listSysConfigs,
} from '#/api/admin-settings';
import { editionHas } from '#/console/edition';

defineOptions({ name: 'AdminSettingsOverview' });

const route = useRoute();
const router = useRouter();
const loading = ref(true);
const data = ref<OverviewData>({});

const can = (authority: string) => hasPermission(authority);

/** 搜的词：记在 ?q= 上 */
const keyword = ref(String(route.query.q ?? ''));
watch(keyword, (q) => {
  const next = q.trim();
  if (next === String(route.query.q ?? '')) return;
  router.replace({
    query: { ...route.query, q: next || undefined },
  });
});
watch(
  () => route.query.q,
  (q) => {
    const next = String(q ?? '');
    if (next !== keyword.value.trim()) keyword.value = next;
  },
);

const groups = computed(() =>
  buildOverview(data.value, { can, edition: (f) => editionHas(f) }),
);

/** 一页在菜单上的位置：「系统管理 › 系统配置」（审批流程这类不占菜单的页面，写它从哪一页进） */
function placeOf(row: OverviewRow): string {
  for (const g of adminGroups) {
    const page = g.pages.find((p) => p.path === row.page);
    if (!page) continue;
    const via = page.hide
      ? g.pages.find((p) => p.path === page.active)
      : undefined;
    return [
      g.title,
      ...(via ? [via.title] : []),
      page.title,
      ...(row.tail ?? []),
    ]
      .map((x) => t(x))
      .join(' › ');
  }
  return '';
}

/** 一行里能搜的文字：名称、说明、位置（中文原文和当前语言的都算）、配置键 */
function textOf(row: OverviewRow, group: OverviewGroup): string[] {
  const words = [row.label, row.sub ?? '', group.title, ...(row.tail ?? [])];
  return [
    ...words,
    ...words.map((w) => t(w)),
    placeOf(row),
    row.key ?? '',
    row.value.kind === 'env' ? row.value.env.join(' ') : '',
  ];
}

const shown = computed(() =>
  searchOverview(groups.value, keyword.value, textOf),
);
const total = computed(() =>
  shown.value.reduce((n, g) => n + g.rows.length, 0),
);

/** 「去修改」的地址；进不去那一页（没有权限、这一版没有）返回空 */
function editTo(row: OverviewRow) {
  if (!row.page || !canVisit(router, row.page)) return '';
  return router.resolve({ path: row.page, query: row.query }).fullPath;
}

/** 可用区单独设置的情况：去可用区页，只看单独设置了这一项的 */
function zonesTo(row: OverviewRow) {
  if (!row.zones || !canVisit(router, '/deliver/zones')) return '';
  return router.resolve({
    path: '/deliver/zones',
    query: { policy: row.zones.kind },
  }).fullPath;
}

function zonesText(row: OverviewRow) {
  const z = row.zones!;
  return z.total > 0
    ? t('{v1} 个可用区单独设置了（开 {v2} / 关 {v3}）›', {
        v1: z.total,
        v2: z.on,
        v3: z.off,
      })
    : t('没有可用区单独设置 ›');
}

async function load() {
  loading.value = true;
  const next: OverviewData = {};
  const jobs: Promise<unknown>[] = [];
  if (can('admin:config:list:get')) {
    jobs.push(listSysConfigs().then((list) => (next.sys = list)));
  }
  if (can('admin:site:configs:get')) {
    jobs.push(listSiteConfigs().then((list) => (next.site = list)));
  }
  if (can('admin:plugins:get')) {
    jobs.push(listPluginBriefs().then((list) => (next.plugins = list)));
  }
  if (can('admin:currencies:get')) {
    jobs.push(getBaseCurrency().then((base) => (next.baseCurrency = base)));
  }
  if (can('admin:zones:get')) {
    jobs.push(listZones().then((d) => (next.zones = d.list)));
  }
  const results = await Promise.allSettled(jobs);
  const failed = results.find((r) => r.status === 'rejected') as
    | PromiseRejectedResult
    | undefined;
  if (failed) KitMessage.error(failed.reason?.message || t('加载失败'));
  data.value = next;
  loading.value = false;
}

/** 搜索栏固定在顶栏（和页签栏）下面；顶栏设成不固定（跟着页面滚走）时贴着窗口顶上 */
const underHeader = computed(() => preferences.header.mode === 'fixed');
usePinUnderHeader();

onMounted(load);
</script>

<template>
  <KitPage>
    <div v-loading="loading" class="so">
      <div class="so-bar" :class="{ 'is-under-header': underHeader }">
        <ElInput
          v-model="keyword"
          class="so-search"
          clearable
          :placeholder="t('搜配置项，比如：实名、滞纳金、汇率、模板')"
        />
        <span class="so-hint">
          {{
            t(
              '这一页只告诉你每项配置在哪里改、现在是什么值，点「去修改」过去；这里不改配置。',
            )
          }}
        </span>
        <span class="sp"></span>
        <span v-if="keyword.trim()" class="so-count">
          {{ t('搜到 {v1} 项', { v1: total }) }}
        </span>
        <ElButton :loading="loading" @click="load">{{ t('刷新') }}</ElButton>
      </div>

      <section v-for="g in shown" :key="g.key" class="so-group kit-card">
        <h3 class="so-title">{{ t(g.title) }}</h3>
        <div v-for="(r, i) in g.rows" :key="`${g.key}-${i}`" class="so-row">
          <div class="so-name">
            <div>{{ t(r.label) }}</div>
            <div v-if="r.sub" class="so-sub">{{ t(r.sub) }}</div>
            <div v-if="r.key" class="so-key">{{ r.key }}</div>
          </div>

          <!-- 现在的值：只读 -->
          <div class="so-value">
            <template v-if="r.value.kind === 'switch'">
              <ElTag
                effect="plain"
                size="small"
                :type="r.value.on ? 'success' : 'info'"
              >
                {{ r.value.on ? t('开') : t('关') }}
              </ElTag>
            </template>
            <template v-else-if="r.value.kind === 'text'">
              <b class="so-text">
                {{ r.value.translate ? t(r.value.text) : r.value.text }}
              </b>
              <span v-if="r.value.unit">{{ t(r.value.unit) }}</span>
            </template>
            <span v-else-if="r.value.kind === 'empty'" class="so-muted">
              {{
                r.value.why === 'default' ? t('留空（用默认值）') : t('还没填')
              }}
            </span>
            <span v-else-if="r.value.kind === 'image'" class="so-muted">
              {{ r.value.set ? t('已上传') : t('没有上传') }}
            </span>
            <span v-else-if="r.value.kind === 'secret'" class="so-muted">
              {{ t('不在这里显示') }}
            </span>
            <template v-else-if="r.value.kind === 'plugins'">
              <ElTag
                v-for="name in r.value.names"
                :key="name"
                effect="plain"
                size="small"
                type="success"
              >
                {{ name }}
              </ElTag>
              <span v-if="r.value.names.length === 0" class="so-muted">
                {{ t('还没有启用的插件') }}
              </span>
            </template>
            <template v-else-if="r.value.kind === 'fixed'">
              <span>{{ t(r.value.text) }}</span>
              <ElTag effect="plain" size="small" type="info">
                {{ t('写死在程序里，暂不能改') }}
              </ElTag>
            </template>
            <template v-else-if="r.value.kind === 'env'">
              <ElTag effect="plain" size="small" type="warning">
                {{ t('暂不能在界面修改') }}
              </ElTag>
              <span class="so-env">
                {{ t('改环境变量后重启服务') }}：
                <code v-for="e in r.value.env" :key="e">{{ e }}</code>
              </span>
            </template>
            <!-- 可用区单独设置的情况：点了去可用区页，只看单独设置了这一项的 -->
            <template v-if="r.zones">
              <RouterLink
                v-if="zonesTo(r)"
                class="so-zones so-link"
                :to="zonesTo(r)"
              >
                {{ zonesText(r) }}
              </RouterLink>
              <span v-else class="so-zones">{{ zonesText(r) }}</span>
            </template>
          </div>

          <!-- 去哪改 -->
          <div class="so-where">
            <template v-if="r.page">
              <span class="so-place">{{ placeOf(r) }}</span>
              <RouterLink
                v-if="editTo(r)"
                class="so-link so-go"
                :to="editTo(r)"
              >
                {{ t('去修改') }} ›
              </RouterLink>
              <span v-else class="so-muted">
                {{ t('你的角色进不去这一页') }}
              </span>
            </template>
          </div>
        </div>
      </section>

      <p v-if="!loading && shown.length === 0" class="so-empty">
        {{
          keyword.trim() ? t('没有搜到，换个词试试') : t('没有可以查看的设置')
        }}
      </p>
    </div>
  </KitPage>
</template>

<style scoped>
/*
 * 搜索栏滚动时固定住（需求表 #21）。光写 sticky 不够，还要 usePinUnderHeader()（见 admin/pin-under-header.ts）。
 * 顶栏是固定定位的，贴着窗口顶上会被它盖住，所以要让出顶栏加页签栏的高度（外壳把它写在 --vben-header-height 上）
 */
.so-bar {
  position: sticky;
  top: 0;
  z-index: 5;
  display: flex;
  flex-wrap: wrap;
  gap: 10px 12px;
  align-items: center;
  padding: 12px 16px;
  margin-bottom: 12px;
  background: var(--el-bg-color);
  border-radius: 6px;
  box-shadow: 0 1px 2px rgb(0 0 0 / 6%);
}

.so-bar.is-under-header {
  top: var(--vben-header-height, 0);
}

.so-search {
  width: 360px;
  max-width: 100%;
}

.so-hint,
.so-count {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.sp {
  flex: 1;
}

.so-group {
  padding: 4px 20px 8px;
  margin-bottom: 12px;
}

.so-title {
  padding: 12px 0;
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.so-row {
  display: grid;
  grid-template-columns: minmax(220px, 5fr) minmax(160px, 4fr) minmax(
      220px,
      4fr
    );
  gap: 16px;
  align-items: center;
  padding: 10px 0;
  border-bottom: 1px dashed var(--el-border-color-lighter);
}

.so-row:last-child {
  border-bottom: 0;
}

.so-name {
  min-width: 0;
  font-size: 14px;
  color: var(--el-text-color-primary);
}

.so-sub {
  margin-top: 2px;
  font-size: 12px;
  line-height: 18px;
  color: var(--el-text-color-secondary);
}

.so-key {
  margin-top: 2px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 11px;
  color: var(--el-text-color-placeholder);
  overflow-wrap: anywhere;
}

.so-value {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 8px;
  align-items: center;
  min-width: 0;
  font-size: 14px;
}

.so-text {
  font-weight: 600;
  overflow-wrap: anywhere;
}

.so-muted {
  font-size: 13px;
  color: var(--el-text-color-placeholder);
}

.so-env {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.so-env code {
  padding: 1px 4px;
  margin-right: 4px;
  font-size: 11px;
  background: var(--el-fill-color-light);
  border-radius: 3px;
}

.so-zones {
  flex-basis: 100%;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.so-where {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: center;
  justify-content: space-between;
  min-width: 0;
  font-size: 13px;
}

.so-place {
  color: var(--el-text-color-secondary);
}

.so-link {
  color: var(--el-color-primary);
}

.so-go {
  flex: none;
  font-weight: 500;
}

.so-empty {
  padding: 40px 0;
  font-size: 13px;
  color: var(--el-text-color-placeholder);
  text-align: center;
}

@media (width <= 1100px) {
  .so-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }

  .so-where {
    justify-content: flex-start;
  }
}
</style>

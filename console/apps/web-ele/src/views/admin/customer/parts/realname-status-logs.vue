<script lang="ts" setup>
import type { RealNameStatusLog } from '#/api/admin-realname';

import { ref, watch } from 'vue';

import { ElPagination, ElTable, ElTableColumn, ElTag } from 'element-plus';

import { t } from '#/admin/kit';
import { realNameStatusTag, realNameStatusText } from '#/admin/realname-status';
import { listRealNameStatusLogs } from '#/api/admin-realname';

/**
 * 某个租户的实名状态变更记录（2.6.0.0 需求表 #12 第 1 条，两个版本都有）：后台每手工设置一次记一条——
 * 谁、什么时候、从什么改成什么、原因。租户详情的「实名」页签里用。能看租户详情就能看，不另设权限点。
 */
defineOptions({ name: 'RealnameStatusLogs' });

const props = defineProps<{
  /** 变一次重新取一次（刚设完状态） */
  seq?: number;
  tenantId: number;
}>();

const PAGE_SIZE = 20;
const rows = ref<RealNameStatusLog[]>([]);
const total = ref(0);
const page = ref(1);
const loading = ref(false);
const failed = ref('');

/** 同时发出的几次取数只认最后一次 */
let ticket = 0;
async function load(p = 1) {
  if (!props.tenantId) return;
  const mine = ++ticket;
  loading.value = true;
  failed.value = '';
  try {
    const d = await listRealNameStatusLogs(props.tenantId, {
      limit: PAGE_SIZE,
      page: p,
    });
    if (mine !== ticket) return;
    rows.value = d?.list ?? [];
    total.value = Number(d?.count ?? 0);
    page.value = p;
  } catch (error: any) {
    if (mine !== ticket) return;
    rows.value = [];
    total.value = 0;
    failed.value = error?.message || t('加载失败');
  } finally {
    if (mine === ticket) loading.value = false;
  }
}

watch(
  () => [props.tenantId, props.seq],
  () => load(1),
  { immediate: true },
);
</script>

<template>
  <div class="rsl">
    <ElTable
      v-loading="loading"
      :data="rows"
      :empty-text="failed || t('还没有手工设置过实名状态')"
      size="small"
    >
      <ElTableColumn :label="t('时间')" prop="created_at" width="165" />
      <ElTableColumn :label="t('变更')" width="190">
        <template #default="{ row }: { row: RealNameStatusLog }">
          <ElTag
            disable-transitions
            effect="plain"
            size="small"
            :type="realNameStatusTag(row.from_status)"
          >
            {{ t(realNameStatusText(row.from_status)) }}
          </ElTag>
          <span class="rsl-arrow">→</span>
          <ElTag
            disable-transitions
            effect="plain"
            size="small"
            :type="realNameStatusTag(row.to_status)"
          >
            {{ t(realNameStatusText(row.to_status)) }}
          </ElTag>
        </template>
      </ElTableColumn>
      <ElTableColumn :label="t('原因')" min-width="170">
        <template #default="{ row }: { row: RealNameStatusLog }">
          <span class="rsl-reason">{{ row.reason || '-' }}</span>
        </template>
      </ElTableColumn>
      <!-- 操作人和他当时的 IP 放一格：租户详情和「全部记录」的抽屉里都放得下 -->
      <ElTableColumn :label="t('操作人')" width="140">
        <template #default="{ row }: { row: RealNameStatusLog }">
          {{ row.admin_name || `#${row.admin_id}` }}
          <div v-if="row.ip" class="rsl-ip">{{ row.ip }}</div>
        </template>
      </ElTableColumn>
    </ElTable>
    <ElPagination
      v-if="total > PAGE_SIZE"
      class="rsl-pager"
      :current-page="page"
      layout="total, prev, pager, next"
      :page-size="PAGE_SIZE"
      small
      :total="total"
      @current-change="load"
    />
  </div>
</template>

<style scoped>
.rsl-arrow {
  margin: 0 6px;
  color: var(--el-text-color-placeholder);
}

.rsl-ip {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.rsl-reason {
  word-break: break-all;
  white-space: pre-wrap;
}

.rsl-pager {
  justify-content: flex-end;
  margin-top: 10px;
}
</style>

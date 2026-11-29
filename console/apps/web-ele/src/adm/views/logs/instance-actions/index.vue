<!-- 实例操作日志：全局视角，谁在哪台实例上做了什么（实例详情页签是按单台看） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['reload', 'size']"
        :row-class-name="rowClass"
        cache-key="LogInstanceActions"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.result"
            :numeric="false"
            :options="RESULT_TABS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.actor_type"
              :placeholder="$t('操作人类型')"
              clearable
              style="width: 120px"
              @change="reload"
            >
              <el-option :label="$t('管理员')" value="admin" />
              <el-option :label="$t('用户')" value="user" />
              <el-option :label="$t('系统')" value="system" />
            </el-select>
            <el-select
              v-model="where.action"
              :placeholder="$t('动作')"
              clearable
              filterable
              style="width: 180px"
              @change="reload"
            >
              <el-option
                v-for="(v, k) in ACTION_TEXT"
                :key="k"
                :label="$t(v)"
                :value="k"
              />
            </el-select>
            <el-input
              v-model="where.keyword"
              clearable
              :placeholder="$t('实例 / 标识 / 操作人 / IP / 租户')"
              style="width: 240px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
          </el-space>
        </template>
        <template #instance="{ row }">
          <el-link
            v-if="row.service_instance_id"
            type="primary"
            :underline="false"
            @click="$router.push(`/res/instances/${row.service_instance_id}`)"
          >
            {{
              row.instance_name ||
              row.identifier ||
              '#' + row.service_instance_id
            }}
          </el-link>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #tenant="{ row }">
          <el-link
            v-if="row.tenant_id"
            type="primary"
            :underline="false"
            @click="$router.push(`/customer/tenants/${row.tenant_id}`)"
          >
            {{ row.tenant_name || '#' + row.tenant_id }}
          </el-link>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #actor="{ row }">
          <el-tag
            size="small"
            effect="plain"
            :type="(ACTOR_TAG[row.actor_type] as any) || 'info'"
          >
            {{ actorTypeText(row.actor_type) }}
          </el-tag>
          <span style="margin-left: 6px">{{
            row.actor_name || (row.actor_id ? '#' + row.actor_id : '')
          }}</span>
        </template>
        <template #action="{ row }">
          <el-tooltip :content="row.action" placement="top">
            <el-tag size="small" :type="actionTagType(row.action)">{{
              actionText(row.action)
            }}</el-tag>
          </el-tooltip>
        </template>
        <template #result="{ row }">
          <el-tooltip
            v-if="row.result === 'fail'"
            :content="row.error || $t('失败')"
            placement="top"
          >
            <el-tag size="small" type="danger">{{ $t('失败') }}</el-tag>
          </el-tooltip>
          <el-tag v-else size="small" type="success">{{ $t('成功') }}</el-tag>
        </template>
        <template #error="{ row }">
          <span v-if="row.error" class="ia-err">{{ row.error }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, reactive, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listInstanceActionLogs } from '@/api/smart/admin-system';
  import {
    ACTION_TEXT,
    actionText,
    actionTagType
  } from '@/components/smart/instance/action-text';

  defineOptions({ name: 'LogInstanceActions' });

  const { t: tr } = useI18n();
  const tableRef = ref<any>(null);
  const where = reactive<{
    actor_type?: string;
    result?: string;
    action?: string;
    keyword?: string;
  }>({});
  // 结果页签：值和接口的 result 参数一致
  const RESULT_TABS = { ok: '成功', fail: '失败' };
  const ACTOR_TAG: Record<string, string> = {
    admin: 'warning',
    user: 'primary',
    system: 'info'
  };
  const actorTypeText = (v: string) =>
    ({ admin: tr('管理员'), user: tr('用户'), system: tr('系统') })[v] ||
    v ||
    '-';
  const rowClass = ({ row }: any) =>
    row?.result === 'fail' ? 'ia-failed' : '';

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 80, align: 'center' },
    { prop: 'created_at', label: tr('时间'), width: 160 },
    {
      columnKey: 'instance',
      label: tr('实例'),
      slot: 'instance',
      minWidth: 170
    },
    { columnKey: 'tenant', label: tr('租户'), slot: 'tenant', width: 140 },
    { columnKey: 'actor', label: tr('操作人'), slot: 'actor', width: 170 },
    { columnKey: 'action', label: tr('动作'), slot: 'action', width: 160 },
    {
      columnKey: 'result',
      label: tr('结果'),
      slot: 'result',
      width: 80,
      align: 'center'
    },
    { columnKey: 'error', label: tr('说明'), slot: 'error', minWidth: 220 },
    { prop: 'duration_ms', label: tr('耗时(ms)'), width: 90, align: 'right' },
    { prop: 'ip', label: 'IP', width: 140 }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listInstanceActionLogs({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.actor_type = undefined;
    where.result = undefined;
    where.action = undefined;
    where.keyword = undefined;
    reload();
  };
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) tableRef.value?.reload?.();
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  .ia-err {
    color: var(--el-color-danger);
  }
  // 失败的整行浅红。选择器要比 Element 表格的悬停底色长，否则盖不过
  :deep(.el-table__body tr.el-table__row.ia-failed > td.el-table__cell) {
    background: var(--el-color-danger-light-9);
  }
  :deep(.el-table__body tr.el-table__row.ia-failed:hover > td.el-table__cell) {
    background: var(--el-color-danger-light-8);
  }
</style>

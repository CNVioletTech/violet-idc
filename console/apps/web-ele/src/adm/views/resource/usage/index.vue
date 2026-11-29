<!-- 用量记录（按登录身份切换管理端/用户端接口） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="UsageRecords"
      >
        <template #toolbar>
          <el-input
            v-model="where.metric_code"
            :placeholder="$t('指标编码')"
            clearable
            style="width: 180px"
            @keyup.enter="reload"
            @clear="reload"
          />
          <el-button type="primary" style="margin-left: 8px" @click="reload"
            >{{ $t('查询') }}</el-button
          >
        </template>
        <template #billing="{ row }">
          <el-tag
            size="small"
            :type="row.billing_status === 2 ? 'success' : 'warning'"
          >
            {{ row.billing_status === 2 ? t('已计费') : t('未计费') }}
          </el-tag>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>
<script setup lang="ts">
  import { getLoginMode } from '@/utils/login-mode';
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListUsageRecords,
    listMyUsageRecords,
    fmtTime
  } from '@/api/smart/finance';
  defineOptions({ name: 'UsageRecords' });

  const { t } = useI18n();
  const isAdmin = getLoginMode() !== 'user';
  const tableRef = ref<any>(null);
  const where = reactive<{ metric_code?: string }>({});
  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    ...(isAdmin
      ? [
          {
            prop: 'tenant_name',
            label: t('租户'),
            width: 110,
            formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
          }
        ]
      : []),
    {
      prop: 'service_instance_name',
      label: t('服务实例'),
      minWidth: 180,
      formatter: (r: any) =>
        r.service_instance_name || `#${r.service_instance_id}`
    },
    {
      prop: 'metric_name',
      label: t('指标'),
      width: 120,
      formatter: (r: any) => r.metric_name || r.metric_code
    },
    {
      prop: 'usage_value',
      label: t('用量'),
      width: 110,
      align: 'right',
      className: 'num-cell'
    },
    {
      prop: 'unit',
      label: t('单位'),
      width: 70,
      align: 'center',
      formatter: (r: any) => r.unit || '-'
    },
    {
      columnKey: 'billing',
      label: t('计费状态'),
      slot: 'billing',
      width: 90,
      align: 'center'
    },
    {
      prop: 'usage_start',
      label: t('开始'),
      width: 165,
      formatter: (r: any) => fmtTime(r.usage_start)
    },
    {
      prop: 'usage_end',
      label: t('结束'),
      width: 165,
      formatter: (r: any) => fmtTime(r.usage_end)
    }
  ]);
  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await (isAdmin ? adminListUsageRecords : listMyUsageRecords)({
        page,
        limit,
        ...where
      });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
</script>

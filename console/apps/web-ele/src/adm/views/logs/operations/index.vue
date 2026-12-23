<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="t"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="OperationLogs"
      />
    </kit-card>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { operationParamsText } from '#/admin/operation-params';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listOperationRecords } from '@/api/smart/admin-system';
  import { fmtTime } from '@/api/smart/finance';
  defineOptions({ name: 'OperationLogs' });

  const { t: tr } = useI18n();
  const t = ref<any>(null);
  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    {
      prop: 'nickname',
      label: tr('操作人'),
      width: 110,
      formatter: (r: any) => r.nickname || r.username || `#${r.userId}`
    },
    {
      prop: 'module',
      label: tr('模块'),
      width: 110,
      formatter: (r: any) => r.module || '-'
    },
    { prop: 'description', label: tr('操作'), minWidth: 160 },
    {
      prop: 'params',
      label: tr('请求内容'),
      minWidth: 200,
      formatter: (r: any) => operationParamsText(r.params)
    },
    { prop: 'requestMethod', label: tr('方法'), width: 80, align: 'center' },
    { prop: 'ip', label: 'IP', width: 130 },
    { prop: 'spendTime', label: tr('耗时(ms)'), width: 90, align: 'right' },
    {
      prop: 'createTime',
      label: tr('时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.createTime)
    }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listOperationRecords({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
</script>

<!-- 电子合同（管理端）：查看客户合同与签署留痕 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'columns']"
        cache-key="AdminContractsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="CONTRACT_STATUS"
            @change="reload"
          />
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(CONTRACT_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ CONTRACT_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openDetail(row)"
            >{{ $t('查看') }}</el-link
          >
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal v-model="detailVisible" :title="current?.title" width="680px">
      <div
        style="
          white-space: pre-wrap;
          line-height: 1.8;
          max-height: 55vh;
          overflow-y: auto;
          border: 1px solid var(--el-border-color-lighter);
          border-radius: 6px;
          padding: 16px 20px;
        "
      >
        {{ current?.content }}
      </div>
      <kit-text
        v-if="current?.status === 1"
        type="placeholder"
        size="xs"
        style="display: block; margin-top: 10px"
      >
        签署于 {{ fmtTime(current?.signed_at) }} · IP {{ current?.sign_ip }} ·
        UA {{ current?.sign_ua }}
      </kit-text>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listAdminContracts, CONTRACT_STATUS } from '@/api/smart/compliance';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'AdminContracts' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ status?: number }>({});
  const detailVisible = ref(false);
  const current = ref<any>(null);

  const columns = computed<Columns>(() => [
    { prop: 'contract_no', label: t('合同编号'), minWidth: 170 },
    {
      prop: 'tenant_id',
      label: t('租户'),
      width: 100,
      align: 'center',
      formatter: (r: any) => `#${r.tenant_id}`
    },
    { prop: 'title', label: t('标题'), minWidth: 200 },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'signed_at',
      label: t('签署时间'),
      width: 165,
      formatter: (r: any) => (r.signed_at ? fmtTime(r.signed_at) : '-')
    },
    {
      prop: 'created_at',
      label: t('生成时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 80,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminContracts({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const openDetail = (row: any) => {
    current.value = row;
    detailVisible.value = true;
  };
</script>

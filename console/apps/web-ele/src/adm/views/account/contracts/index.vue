<!-- 我的合同：订单支付成功后自动生成，在线点击签署（留痕 IP/UA/时间） -->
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
        cache-key="AccountContractsTable"
      >
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(CONTRACT_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ CONTRACT_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openDetail(row)">
            {{ row.status === 0 ? t('查看并签署') : t('查看') }}
          </el-link>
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
        已于 {{ fmtTime(current?.signed_at) }} 签署（IP {{ current?.sign_ip }}）
      </kit-text>
      <template #footer>
        <el-button @click="detailVisible = false">{{ $t('关闭') }}</el-button>
        <el-button
          v-if="current?.status === 0"
          type="primary"
          :loading="signing"
          @click="doSign"
          >{{ $t('同意并签署') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listMyContracts,
    getMyContract,
    signContract,
    CONTRACT_STATUS
  } from '@/api/smart/compliance';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'AccountContracts' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const detailVisible = ref(false);
  const signing = ref(false);
  const current = ref<any>(null);

  const columns = computed<Columns>(() => [
    { prop: 'contract_no', label: t('合同编号'), minWidth: 170 },
    { prop: 'title', label: t('标题'), minWidth: 220 },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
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
      width: 110,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listMyContracts({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openDetail = (row: any) => {
    getMyContract(row.id)
      .then((d) => {
        current.value = d;
        detailVisible.value = true;
      })
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')));
  };

  const doSign = () => {
    if (!current.value) return;
    signing.value = true;
    signContract(current.value.id)
      .then(() => {
        KitMessage.success(t('合同已签署'));
        detailVisible.value = false;
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('签署失败')))
      .finally(() => (signing.value = false));
  };
</script>

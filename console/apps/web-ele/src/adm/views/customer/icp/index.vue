<!-- 备案审核（管理端）：已提交 → 审核中 → 已备案/驳回 -->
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
        cache-key="AdminIcpTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="FILING_STATUS"
            @change="reload"
          />
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(FILING_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ FILING_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-link
            v-if="row.status === 1 || row.status === 2"
            v-permission="'admin:icp-filings::review:post'"
            type="primary"
            :underline="false"
            @click="openReview(row)"
            >{{ $t('审核') }}</el-link
          >
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal
      v-model="reviewVisible"
      :title="t('审核备案 {v1}', { v1: current?.domain || '' })"
      width="480px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('流转到')">
          <el-radio-group v-model="reviewForm.status">
            <el-radio :value="2">{{ $t('审核中') }}</el-radio>
            <el-radio :value="3">{{ $t('已备案') }}</el-radio>
            <el-radio :value="4">{{ $t('驳回') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="reviewForm.status === 3" :label="$t('备案号')">
          <el-input
            v-model="reviewForm.filingNo"
            :placeholder="$t('如 京ICP备2026xxxx号')"
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="reviewForm.remark"
            type="textarea"
            :rows="2"
            :placeholder="
              reviewForm.status === 4 ? t('驳回原因（建议填写）') : t('选填')
            "
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="reviewVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="reviewing" @click="submitReview"
          >{{ $t('确认') }}</el-button
        >
      </template>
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
  import {
    listAdminFilings,
    reviewFiling,
    FILING_STATUS
  } from '@/api/smart/compliance';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'AdminIcp' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ status?: number }>({});
  const reviewVisible = ref(false);
  const reviewing = ref(false);
  const current = ref<any>(null);
  const reviewForm = reactive({ status: 2, filingNo: '', remark: '' });

  const columns = computed<Columns>(() => [
    { prop: 'domain', label: t('域名'), minWidth: 150 },
    {
      prop: 'tenant_id',
      label: t('租户'),
      width: 90,
      align: 'center',
      formatter: (r: any) => `#${r.tenant_id}`
    },
    {
      prop: 'org_name',
      label: t('主体'),
      minWidth: 140,
      formatter: (r: any) =>
        t('{v1}（{v2}）', { v1: r.org_name, v2: r.org_type === 2 ? t('企业') : t('个人') })
    },
    {
      prop: 'contact_name',
      label: t('联系方式'),
      minWidth: 140,
      formatter: (r: any) =>
        [r.contact_name, r.contact_phone].filter(Boolean).join(' / ') || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'filing_no',
      label: t('备案号'),
      minWidth: 120,
      formatter: (r: any) => r.filing_no || '-'
    },
    {
      prop: 'updated_at',
      label: t('更新时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.updated_at)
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
      return await listAdminFilings({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openReview = (row: any) => {
    current.value = row;
    Object.assign(reviewForm, { status: 2, filingNo: '', remark: '' });
    reviewVisible.value = true;
  };

  const submitReview = () => {
    if (!current.value) return;
    reviewing.value = true;
    reviewFiling(
      current.value.id,
      reviewForm.status,
      reviewForm.filingNo.trim() || undefined,
      reviewForm.remark.trim() || undefined
    )
      .then(() => {
        KitMessage.success(t('已更新'));
        reviewVisible.value = false;
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (reviewing.value = false));
  };
</script>

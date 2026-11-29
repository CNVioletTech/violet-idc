<!-- 提现审批（smart 计费后端）：申请时余额已扣入冻结，放款=确认线下已打款并解冻，驳回=解冻退回余额 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'columns', 'maximized']"
        cache-key="FinanceWithdrawalsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="WITHDRAWAL_STATUS"
            @change="reload"
          />
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(WITHDRAWAL_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ WITHDRAWAL_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <template v-if="row.status === 0">
            <el-link
              v-permission="'admin:withdrawals::approve:post'"
              type="primary"
              :underline="false"
              @click="openReview(row, true)"
              >{{ $t('放款') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              v-permission="'admin:withdrawals::reject:post'"
              type="danger"
              :underline="false"
              @click="openReview(row, false)"
              >{{ $t('驳回') }}</el-link
            >
          </template>
          <span v-else style="color: var(--el-text-color-placeholder)">
            {{ row.review_note || row.payout_ref || '-' }}
          </span>
        </template>
      </kit-pro-table>
    </kit-card>
    <!-- 审批弹窗 -->
    <kit-modal
      v-model="reviewVisible"
      :title="reviewPass ? t('确认放款') : t('驳回提现')"
      width="440px"
    >
      <div style="margin-bottom: 12px">
        {{ $t('提现单') }} <b>{{ currentRow?.withdraw_no }}</b
        >{{ $t('，金额') }}
        <b style="color: var(--el-color-danger)"
          >{{ curSymbol }}{{ fmtMoney(currentRow?.amount) }}</b
        >
        <div style="margin-top: 4px">
          收款：{{ methodText(currentRow?.method) }}
          {{ currentRow?.account_holder || '' }}
          {{ currentRow?.account_no || '' }}
        </div>
      </div>
      <template v-if="reviewPass">
        <div style="margin-bottom: 6px">{{
          $t('放款回执号（银行/渠道流水，选填）')
        }}</div>
        <el-input
          v-model="payoutRef"
          :placeholder="$t('便于对账追溯，可留空')"
          style="margin-bottom: 10px"
        />
        <kit-text type="placeholder" size="xs" style="display: block">
          {{
            $t(
              '确认前请先在银行/支付渠道完成实际打款；确认后仅解冻冻结金额，余额不再变动。'
            )
          }}
        </kit-text>
      </template>
      <div v-if="!reviewPass" style="margin-bottom: 6px">
        <span style="color: var(--el-color-danger)">*</span>
        {{ $t('驳回原因') }}
      </div>
      <el-input
        v-model="reviewNote"
        type="textarea"
        :rows="3"
        :placeholder="
          reviewPass
            ? t('审批备注（可选）')
            : t('请填写驳回原因（必填），驳回后金额退回客户余额')
        "
        style="margin-top: 6px"
      />
      <template #footer>
        <el-button @click="reviewVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          :type="reviewPass ? 'primary' : 'danger'"
          :loading="reviewing"
          @click="submitReview"
        >
          确认{{ reviewPass ? t('放款') : t('驳回') }}
        </el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listAdminWithdrawals,
    approveAdminWithdrawal,
    rejectAdminWithdrawal,
    WITHDRAWAL_STATUS
  } from '@/api/smart/admin-ops';
  import { fmtMoney, fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'FinanceWithdrawals' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ status?: number }>({});

  const reviewVisible = ref(false);
  const reviewPass = ref(true);
  const payoutRef = ref('');
  const reviewNote = ref('');
  const reviewing = ref(false);
  const currentRow = ref<any>(null);

  const METHOD_TEXT: Record<string, string> = {
    bank: '银行卡',
    alipay: '支付宝',
    wechat: '微信'
  };
  const methodText = (m?: string) => (m ? METHOD_TEXT[m] || m : '-');

  const columns = computed<Columns>(() => [
    { prop: 'withdraw_no', label: t('提现单号'), minWidth: 190 },
    {
      prop: 'tenant_id',
      label: t('租户'),
      minWidth: 110,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    {
      prop: 'amount',
      label: t('提现金额(元)'),
      width: 120,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtMoney(r.amount)
    },
    {
      prop: 'method',
      label: t('提现方式'),
      width: 100,
      align: 'center',
      formatter: (r: any) => methodText(r.method)
    },
    {
      prop: 'account_no',
      label: t('收款账号'),
      minWidth: 150,
      formatter: (r: any) =>
        [r.account_holder, r.account_no].filter(Boolean).join(' / ') || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 100,
      align: 'center'
    },
    {
      prop: 'remark',
      label: t('用户备注'),
      minWidth: 120,
      formatter: (r: any) => r.remark || '-'
    },
    {
      prop: 'created_at',
      label: t('申请时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 150,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminWithdrawals({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.status = undefined;
    reload();
  };

  const openReview = (row: any, pass: boolean) => {
    currentRow.value = row;
    reviewPass.value = pass;
    payoutRef.value = '';
    reviewNote.value = '';
    reviewVisible.value = true;
  };

  const submitReview = () => {
    if (!currentRow.value) return;
    if (!reviewPass.value && !reviewNote.value.trim()) {
      KitMessage.warning(t('请填写驳回原因'));
      return;
    }
    reviewing.value = true;
    const p = reviewPass.value
      ? approveAdminWithdrawal(
          currentRow.value.id,
          payoutRef.value.trim() || undefined,
          reviewNote.value.trim() || undefined
        )
      : rejectAdminWithdrawal(currentRow.value.id, reviewNote.value.trim());
    p.then(() => {
      KitMessage.success(
        reviewPass.value ? t('已确认放款') : t('已驳回，金额退回客户余额')
      );
      reviewVisible.value = false;
      reload();
    })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (reviewing.value = false));
  };
</script>

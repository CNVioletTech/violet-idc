<!-- 退款审批（smart 计费后端） -->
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
        cache-key="FinanceRefundsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="REFUND_STATUS"
            @change="reload"
          />
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(REFUND_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ REFUND_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <template v-if="[0, 1, 2].includes(row.status)">
            <el-link
              v-permission="'admin:refunds::approve:post'"
              type="primary"
              :underline="false"
              @click="openApprove(row, true)"
              >{{ $t('通过') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              v-permission="'admin:refunds::reject:post'"
              type="danger"
              :underline="false"
              @click="openApprove(row, false)"
              >{{ $t('拒绝') }}</el-link
            >
          </template>
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
      </kit-pro-table>
    </kit-card>
    <!-- 审批弹窗 -->
    <kit-modal
      v-model="approveVisible"
      :title="approvePass ? t('通过退款') : t('拒绝退款')"
      width="420px"
    >
      <div style="margin-bottom: 12px">
        {{ $t('退款单') }} <b>{{ currentRow?.refund_no }}</b
        >{{ $t('，金额') }}
        <b style="color: var(--el-color-danger)"
          >{{ curSymbol }}{{ fmtMoney(currentRow?.refund_amount) }}</b
        >
        <template v-if="approvePass">{{
          $t('，将调用原支付渠道退款。')
        }}</template>
      </div>
      <!-- 通过是不可逆操作：新购单整张都退完，随单开通的实例一并终止 -->
      <kit-alert
        v-if="approvePass"
        type="error"
        :closable="false"
        show-icon
        :title="t(REFUND_APPROVE_NOTE)"
        style="margin-bottom: 12px"
      />
      <div v-if="!approvePass" style="margin-bottom: 6px">
        <span style="color: var(--el-color-danger)">*</span>
        {{ $t('拒绝原因') }}
      </div>
      <el-input
        v-model="approveRemark"
        type="textarea"
        :rows="3"
        :placeholder="
          approvePass ? t('审批备注（可选）') : t('请填写拒绝原因（必填）')
        "
      />
      <kit-text
        v-if="approvePass"
        type="placeholder"
        size="xs"
        style="display: block; margin-top: 6px"
      >
        {{ $t('如需改为退到客户账户余额，请在备注中包含 balance') }}
      </kit-text>
      <template #footer>
        <el-button @click="approveVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          :type="approvePass ? 'primary' : 'danger'"
          :loading="approving"
          @click="submitApprove"
        >
          确认{{ approvePass ? t('通过') : t('拒绝') }}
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
  import { REFUND_APPROVE_NOTE } from '#/admin/refund-notices';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listAdminRefunds,
    approveAdminRefund,
    rejectAdminRefund,
    fmtMoney,
    fmtTime,
    REFUND_STATUS
  } from '@/api/smart/finance';

  defineOptions({ name: 'FinanceRefunds' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ status?: number }>({});

  const approveVisible = ref(false);
  const approvePass = ref(true);
  const approveRemark = ref('');
  const approving = ref(false);
  const currentRow = ref<any>(null);

  const columns = computed<Columns>(() => [
    { prop: 'refund_no', label: t('退款单号'), minWidth: 190 },
    {
      prop: 'tenant_id',
      label: t('租户'),
      minWidth: 110,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    {
      prop: 'payment_id',
      label: t('原支付单'),
      width: 100,
      align: 'center',
      formatter: (r: any) => `#${r.payment_id}`
    },
    {
      // 接口返回的是 refund_amount，不是 amount：读错名字会让金额恒显示 0.00
      prop: 'refund_amount',
      label: t('退款金额(元)'),
      width: 120,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtMoney(r.refund_amount)
    },
    {
      prop: 'reason',
      label: t('退款原因'),
      minWidth: 150,
      formatter: (r: any) => r.reason || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 100,
      align: 'center'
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
      width: 120,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminRefunds({ page, limit, ...where });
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

  const openApprove = (row: any, pass: boolean) => {
    currentRow.value = row;
    approvePass.value = pass;
    approveRemark.value = '';
    approveVisible.value = true;
  };

  const submitApprove = () => {
    if (!currentRow.value) return;
    // 后端 reject_reason 是必填，空值会被绑定校验挡下来，前端先拦一道给出明确提示
    if (!approvePass.value && !approveRemark.value.trim()) {
      KitMessage.warning(t('请填写拒绝原因'));
      return;
    }
    approving.value = true;
    const p = approvePass.value
      ? approveAdminRefund(
          currentRow.value.id,
          approveRemark.value || undefined
        )
      : rejectAdminRefund(currentRow.value.id, approveRemark.value.trim());
    p.then((msg) => {
      KitMessage.success(
        approvePass.value ? msg || t('退款已通过') : t('已拒绝')
      );
      approveVisible.value = false;
      reload();
    })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (approving.value = false));
  };
</script>

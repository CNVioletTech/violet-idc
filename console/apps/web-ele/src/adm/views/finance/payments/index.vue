<!-- 支付记录（smart 计费后端） -->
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
        cache-key="FinancePaymentsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="PAYMENT_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.payment_no"
              :placeholder="$t('支付单号')"
              clearable
              style="width: 200px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
          </el-space>
        </template>
        <template #ref="{ row }">
          <span v-if="row.order_no">{{ $t('单据:订单') }} {{ row.order_no }}</span>
          <span v-else-if="row.invoice_no"
            >{{ $t('账单') }} {{ row.invoice_no }}</span
          >
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(PAYMENT_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ PAYMENT_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <template v-if="row.status === 0 && isManual(row)">
            <el-link
              v-if="voucherOf(row)"
              type="primary"
              :underline="false"
              :href="voucherOf(row)"
              target="_blank"
              rel="noopener noreferrer"
              >{{ $t('凭证') }}</el-link
            >
            <el-divider v-if="voucherOf(row)" direction="vertical" />
            <el-link
              type="success"
              :underline="false"
              @click="openConfirm(row)"
              >{{ $t('确认收款') }}</el-link
            >
          </template>
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 线下收款确认（对公转账 / USDT） -->
    <kit-modal v-model="confirmVisible" :title="$t('确认收款')" width="440px">
      <el-alert
        type="warning"
        :closable="false"
        style="margin-bottom: 12px"
        :title="
          $t(
            '确认后立即视为已支付：订单将标记已付并触发自动开通，请先核对银行流水/链上交易'
          )
        "
      />
      <div style="margin-bottom: 10px">
        {{ $t('支付单') }} <b>{{ current?.payment_no }}</b
        >{{ $t('，金额') }}
        <b style="color: var(--el-color-danger)"
          >{{ curSymbol }}{{ fmtMoney(current?.amount) }}</b
        >
      </div>
      <el-form label-width="90px">
        <el-form-item :label="$t('交易号')"
          ><el-input
            v-model="confirmForm.trade_no"
            :placeholder="$t('银行流水号 / 链上哈希')"
        /></el-form-item>
        <el-form-item :label="$t('备注')"
          ><el-input
            v-model="confirmForm.remark"
            :placeholder="$t('如已核对某某流水')"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="confirmVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="confirming" @click="doConfirm">{{
          $t('确认已到账')
        }}</el-button>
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
  import { showApprovalHint } from '#/admin/approval-hint';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listAdminPayments,
    fmtMoney,
    fmtTime,
    PAYMENT_STATUS
  } from '@/api/smart/finance';
  import request from '@/utils/request';
  import { safeUrl } from '@/utils/markdown';
  import type { ApiResult } from '@/api';

  defineOptions({ name: 'FinancePayments' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ payment_no?: string; status?: number }>({});

  const PAY_METHOD: Record<string, string> = {
    balance: '余额',
    alipay: '支付宝',
    wechat: '微信',
    offline: '对公转账',
    usdt: 'USDT',
    bank: '银行转账'
  };

  /** 线下渠道：无网关回调，需财务人工确认到账 */
  const MANUAL_METHODS = ['offline', 'usdt', 'bank'];
  /** 支付单/订单两个来源分别用 pay_method、payment_method 返回渠道 */
  const methodKey = (row: any): string =>
    row.pay_method || row.payment_method || '';
  const methodOf = (row: any) =>
    t(PAY_METHOD[methodKey(row)] || '') || methodKey(row) || '-';
  const isManual = (row: any) => MANUAL_METHODS.includes(methodKey(row));
  /**
   * 用户上传的付款凭证。凭证在库里确实存放于 callback_data.voucher_url，
   * 但接口不返回 callback_data，后端已把它摊平成顶层 voucher_url 一并返回。
   */
  // 凭证地址是客户自己填的自由文本：渲染成链接前必须过协议白名单，
  // 否则一个 javascript: 地址就能在财务的会话里执行脚本（后端也已拒收非 http(s)）。
  const voucherOf = (row: any): string => {
    const u = String(row.voucher_url || '');
    if (!u) return '';
    const safe = safeUrl(u);
    return /^https?:\/\//i.test(safe) ? safe : '';
  };

  const confirmVisible = ref(false);
  const confirming = ref(false);
  const current = ref<any>(null);
  const confirmForm = reactive({ trade_no: '', remark: '' });

  const openConfirm = (row: any) => {
    current.value = row;
    confirmForm.trade_no = '';
    confirmForm.remark = '';
    confirmVisible.value = true;
  };
  const doConfirm = async () => {
    if (!current.value) return;
    confirming.value = true;
    try {
      const r = await request.post<ApiResult<unknown>>(
        `/v1/admin/payments/${current.value.id}/confirm`,
        { ...confirmForm }
      );
      if (r.data.code !== 0) throw Object.assign(new Error(r.data.message), { code: r.data.code });
      KitMessage.success(t('已确认到账'));
      confirmVisible.value = false;
      tableRef.value?.reload?.();
    } catch (e: any) {
      // 配成多步审核时：说明要先在审批中心审完前面的步骤，并给入口
      // 带上支付单 ID：提示里的按钮直达这张单据的审批详情
      if (showApprovalHint(e, 'offline_payment', current.value?.id)) {
        confirmVisible.value = false;
        tableRef.value?.reload?.();
      }
      else KitMessage.error(e.message);
    } finally {
      confirming.value = false;
    }
  };

  const columns = computed<Columns>(() => [
    { prop: 'payment_no', label: t('支付单号'), minWidth: 190 },
    {
      prop: 'tenant_name',
      label: t('租户'),
      minWidth: 110,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    { columnKey: 'ref', label: t('关联单据'), slot: 'ref', minWidth: 190 },
    {
      prop: 'amount',
      label: t('金额(元)'),
      width: 110,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtMoney(r.amount)
    },
    {
      prop: 'pay_method',
      label: t('方式'),
      width: 90,
      align: 'center',
      formatter: (r: any) => methodOf(r)
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'paid_at',
      label: t('支付时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.paid_at)
    },
    {
      prop: 'created_at',
      label: t('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 130,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminPayments({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.payment_no = undefined;
    where.status = undefined;
    reload();
  };
</script>

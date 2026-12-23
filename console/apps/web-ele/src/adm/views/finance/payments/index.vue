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
          <!-- 两个标签放不下时折到下一行，不出省略号（英文「没算进订单」很长，标签里也能折行） -->
          <span class="pay-status">
            <el-tag
              size="small"
              :type="(PAYMENT_STATUS[row.status]?.type as any) || 'info'"
            >
              {{ PAYMENT_STATUS[row.status]?.text || row.status }}
            </el-tag>
            <!-- 2.6.3.1：钱收到了但没算进订单、要退给客户（admin/unapplied-payment.ts）；停上去看后端写的备注 -->
            <el-tag
              v-if="isUnappliedPayment(row)"
              class="pay-unapplied"
              size="small"
              type="danger"
              effect="plain"
              :title="row.remark || ''"
            >
              {{ $t(UNAPPLIED_TAG) }}
            </el-tag>
          </span>
        </template>
        <template #action="{ row }">
          <template v-if="canConfirm(row)">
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
          <!-- 2.6.3.1：收到了、没算进订单的钱，管理员代客户发起退款（admin/duplicate-refund.ts）。
               显不显示看后端算好的 duplicate_refundable；权限是「退款审批 › 通过」加「支付记录 › 查看」 -->
          <el-link
            v-else-if="row.duplicate_refundable === true && canDupRefund"
            type="danger"
            :underline="false"
            @click="openDupRefund(row)"
            >{{ $t(DUPLICATE_REFUND_TITLE) }}</el-link
          >
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 退回多收的钱：退可退余额（后端算，列表里拿不到已退多少），金额不让填；提交后到「审批中心」审，不自动审批 -->
    <kit-modal
      v-model="dupVisible"
      :title="$t(DUPLICATE_REFUND_TITLE)"
      width="480px"
    >
      <div class="dup-refund">
        <el-alert
          type="warning"
          :closable="false"
          show-icon
          style="margin-bottom: 12px"
          :title="$t(DUPLICATE_REFUND_NOTE)"
        />
        <el-form label-width="96px" @submit.prevent>
          <el-form-item :label="$t('支付单号')">
            <span>{{ dupRow?.payment_no }}</span>
          </el-form-item>
          <el-form-item :label="$t('支付单金额')">
            <span>{{ curSymbol }}{{ fmtMoney(dupRow?.amount) }}</span>
          </el-form-item>
          <el-form-item :label="$t('退款金额')">
            <div>
              <b style="color: var(--el-color-danger)">{{ $t(DUPLICATE_REFUND_AMOUNT_TEXT) }}</b>
              <div style="font-size: 12px; line-height: 1.6; color: var(--el-text-color-secondary)">
                {{ $t('没退过的退整张单，客户先退过一部分的只退剩下的') }}
              </div>
            </div>
          </el-form-item>
          <el-form-item v-if="dupRow?.remark" :label="$t('支付单备注')">
            <span style="word-break: break-all">{{ dupRow.remark }}</span>
          </el-form-item>
          <el-form-item :label="$t('退款方式')">
            <div>
              <el-radio-group v-model="dupForm.refund_method">
                <el-radio v-if="!dupBalanceOnly" value="original">{{ $t('原路退回') }}</el-radio>
                <el-radio value="balance">{{ $t('退到客户余额') }}</el-radio>
              </el-radio-group>
              <div v-if="dupBalanceOnly" style="font-size: 12px; line-height: 1.6; color: var(--el-text-color-secondary)">
                {{ $t(DUPLICATE_REFUND_FOREIGN_NOTE) }}
              </div>
              <!-- 对公、USDT 这些渠道系统退不了钱：选了原路退回，要管理员自己打款 -->
              <div
                v-else-if="dupForm.refund_method === 'original' && originalNeedsPayout(dupRow)"
                class="dup-manual"
              >
                {{ $t(DUPLICATE_REFUND_MANUAL_NOTE) }}
              </div>
            </div>
          </el-form-item>
          <el-form-item :label="$t('退款原因')">
            <el-input
              v-model="dupForm.reason"
              type="textarea"
              :rows="2"
              maxlength="200"
              :placeholder="$t('选填，客户在自己的退款记录里看得到')"
            />
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="dupVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="dupSubmitting" @click="submitDupRefund">{{
          $t('提交退款申请')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 人工确认收款：待支付的线下单（对公转账 / USDT），已关闭的订单支付单（不论渠道） -->
    <kit-modal v-model="confirmVisible" :title="$t('确认收款')" width="440px">
      <el-alert
        type="warning"
        :closable="false"
        style="margin-bottom: 12px"
        :title="
          current?.status === PAY_CLOSED
            ? $t(
                '这张支付单已关闭。确认后按收到这笔钱处理：订单还差这么多就算进订单并自动开通，否则记成「没算进订单」，需要退给客户。请先核对支付渠道后台或银行流水，确认钱确实到了。'
              )
            : $t(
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
        <!-- 网关渠道（支付宝、微信……）的单没有银行流水 / 链上哈希，填的是渠道那边的交易号 -->
        <el-form-item :label="current && !isManual(current) ? $t('渠道交易号') : $t('交易号')"
          ><el-input
            v-model="confirmForm.trade_no"
            :placeholder="
              current && !isManual(current)
                ? $t('支付渠道后台里对应的交易号')
                : $t('银行流水号 / 链上哈希')
            "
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
  import { ref, reactive, computed, unref } from 'vue';
  import { hasPermission, useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { showApprovalHint } from '#/admin/approval-hint';
  import { isUnappliedPayment, UNAPPLIED_TAG } from '#/admin/unapplied-payment';
  import {
    DUPLICATE_REFUND_AMOUNT_TEXT,
    DUPLICATE_REFUND_FOREIGN_NOTE,
    DUPLICATE_REFUND_MANUAL_NOTE,
    DUPLICATE_REFUND_NOTE,
    DUPLICATE_REFUND_TITLE,
    defaultRefundMethod,
    duplicateRefundFailure,
    originalNeedsPayout,
    showDuplicateRefundDone
  } from '#/admin/duplicate-refund';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminRefundDuplicatePayment,
    listAdminPayments,
    fmtMoney,
    fmtTime,
    PAYMENT_STATUS,
    type DuplicateRefundMethod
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
  /** 支付单状态：0 待支付、3 已关闭（PAYMENT_STATUS） */
  const PAY_PENDING = 0;
  const PAY_CLOSED = 3;
  /**
   * 能不能点「确认收款」，跟后端 ConfirmPaymentReceived（POST /v1/admin/payments/:id/confirm）走：
   *  - 待支付的线下单（对公转账 / USDT / 银行转账）：和原来一样。待支付的网关单后端也收，但页面不放开
   *    （客户可能正在付，有网关回调）；
   *  - 已关闭的订单支付单，不论渠道（2.6.3.1）：客户转了账又换了别的渠道、超时取消……单子关了钱却到了，
   *    后端好几条提醒都叫管理员到这里对这张单点「确认收款」。算不算进订单由后端定（订单还差这么多就入账，
   *    否则记成没算进订单、提醒退款）。
   *    关联订单（payments.related_type = 'order'）看列表里的 order_id：后端只在 related_type 是 order 时
   *    填它（refund_mapper.go fillPaymentRelatedOne），充值、账单的支付单是 0。
   */
  const canConfirm = (row: any) =>
    (row.status === PAY_PENDING && isManual(row)) ||
    (row.status === PAY_CLOSED && Number(row.order_id) > 0);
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

  // ==================== 退回多收的钱 ====================
  /** 「退款审批 › 通过」之外还得能看支付记录（只勾前一个的角色调支付记录接口都是 30004） */
  const canDupRefund = hasPermission(['admin:refunds::approve:post', 'admin:payments:get']);
  const dupVisible = ref(false);
  const dupSubmitting = ref(false);
  const dupRow = ref<any>(null);
  /** 外币收款：原路退回会少退，后端只认退到余额（列表上的标记，或提交时后端回了 60846） */
  const dupBalanceOnly = ref(false);
  const dupForm = reactive<{ reason: string; refund_method: DuplicateRefundMethod }>({
    reason: '',
    refund_method: 'original'
  });
  const openDupRefund = (row: any) => {
    dupRow.value = row;
    dupForm.reason = '';
    dupBalanceOnly.value = row.duplicate_refund_balance_only === true;
    dupForm.refund_method = defaultRefundMethod(row);
    dupVisible.value = true;
  };
  const submitDupRefund = async () => {
    if (!dupRow.value || dupSubmitting.value) return;
    dupSubmitting.value = true;
    try {
      const r = await adminRefundDuplicatePayment(dupRow.value.id, { ...dupForm });
      dupVisible.value = false;
      // 客户先退过一部分的只退剩下的：实际退多少以回包为准
      showDuplicateRefundDone(r, r.amount ? `${unref(curSymbol)}${fmtMoney(r.amount)}` : '');
      tableRef.value?.reload?.();
    } catch (e: unknown) {
      // 还有在审的 / 已经退完 / 不是多收的钱 / 单子不在了：这一行的按钮过时了，关掉弹窗、刷新
      const f = duplicateRefundFailure(e);
      if (f.type === 'warning') KitMessage.warning(f.text);
      else KitMessage.error(f.text);
      // 外币收款选了原路退回：弹窗不关，改成只能退到余额
      if (f.balanceOnly) {
        dupBalanceOnly.value = true;
        dupForm.refund_method = 'balance';
      }
      if (f.reload) {
        dupVisible.value = false;
        tableRef.value?.reload?.();
      }
    } finally {
      dupSubmitting.value = false;
    }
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
      // 「没算进订单」的标签排在状态后面：最小宽度留够「成功」加这个标签放一行（1440 宽的窗口里各列都只有
      // 最小宽度，表格横着滚）；放不下（英文）时折行，不出省略号，不然只看得到「成功 …」
      minWidth: 170,
      showOverflowTooltip: false,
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
      width: 140,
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

<style scoped>
  /* 状态那一格：「成功」和「没算进订单」并排，放不下就折到下一行 */
  .pay-status {
    display: inline-flex;
    flex-wrap: wrap;
    gap: 4px;
    align-items: center;
    justify-content: center;
    max-width: 100%;
  }

  /* 渠道不会自动退钱：选了原路退回时的说明 */
  .dup-manual {
    font-size: 12px;
    line-height: 1.6;
    color: var(--el-color-warning);
  }

  /* 英文「Not counted toward the order」比一列宽：标签里折行，整句都看得到 */
  .pay-unapplied {
    height: auto;
    min-height: 20px;
    line-height: 1.4;
    white-space: normal;
  }
</style>

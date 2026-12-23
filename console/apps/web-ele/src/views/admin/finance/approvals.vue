<script lang="ts" setup>
/**
 * 审批中心（交易与账务 › 审批中心）：退款、提现、线下入款、开票四类待办在一页里审。
 * 换掉原来的「退款审批」「提现审批」两个菜单，旧地址带 ?type= 跳到这里。
 *
 * 审批中心不另写业务动作：最后一步「通过」执行的就是原来的退款 / 放款 / 确认收款 / 开票，任一步「驳回」就是原来的驳回。
 * 多步审核（可配）：前面的步骤通过只流转到下一步，钱和单据都不动。
 * 能不能通过、能不能驳回按接口给每张单据返回的 can_approve / can_reject / reject_supported 出按钮，不按类型写死：
 * 线下入款里只有对公转账、USDT 的单子能驳回，支付宝、微信等网关渠道的只能通过（reject_supported=false）。
 * 驳回原因会写进原单据给客户看（线下入款在充值页、开票在发票页），驳回对话框里提醒审批人。
 * 接口见 smart 仓库 docs/finance-frontend-api.md 第 1、2 节。
 */
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type {
  ApprovalDetail,
  ApprovalItem,
  ApprovalRecord,
  ApprovalType,
  ApprovalTypeCount,
  FlowStep,
  StepMismatch,
} from '#/api/admin-finance';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElDatePicker,
  ElDialog,
  ElDrawer,
  ElForm,
  ElFormItem,
  ElImage,
  ElInput,
  ElOption,
  ElRadioButton,
  ElRadioGroup,
  ElSelect,
  ElSpace,
  ElTable,
  ElTableColumn,
  ElTag,
  ElTooltip,
} from 'element-plus';

import {
  showApprove as canShowApprove,
  showReject as canShowReject,
} from '#/admin/approval-buttons';
import {
  APPROVAL_ACTION_AUTHORITIES,
  approvalDetailAuthorities,
  approvalKindEnabled,
  FINAL_ACTION,
} from '#/admin/finance-edition';
import {
  hasPermission,
  KitCard,
  KitMessage,
  KitPage,
  KitProTable,
  t,
} from '#/admin/kit';
import { latestOnly } from '#/admin/latest';
import { refreshApprovalBadge, setApprovalBadge } from '#/admin/menu-badges';
import { PageLink } from '#/admin/page-link';
import {
  isManualPayout,
  REFUND_APPROVE_NOTE,
  refundNotices,
  RefundNotices,
  showRefundApproved,
} from '#/admin/refund-notices';
import {
  isUnappliedPayment,
  UNAPPLIED_REFUND_NOTE,
} from '#/admin/unapplied-payment';
import {
  approveApproval,
  FinanceError,
  findAdminPayment,
  getApproval,
  getRefundMethod,
  listApprovals,
  rejectApproval,
} from '#/api/admin-finance';

defineOptions({ name: 'AdminApprovals' });

const route = useRoute();
const router = useRouter();

const can = {
  // 审批中心自己的通过 / 驳回，或任一类原来的通过 / 驳回（后端的替代权限点）；一个都没有的只能看
  approve: APPROVAL_ACTION_AUTHORITIES.approve.some((a) => hasPermission(a)),
  // 只勾了老查看权限（比如只有退款查看）的角色也能看详情：后端登记了替代权限点
  detail: approvalDetailAuthorities().some((a) => hasPermission(a)),
  flows: hasPermission('admin:approval-flows:get'),
  reject: APPROVAL_ACTION_AUTHORITIES.reject.some((a) => hasPermission(a)),
};

const STATUS: Record<
  string,
  { text: string; type: 'danger' | 'info' | 'success' | 'warning' }
> = {
  approved: { text: '已通过', type: 'success' },
  closed: { text: '已结束', type: 'info' },
  pending: { text: '待审核', type: 'warning' },
  rejected: { text: '已驳回', type: 'danger' },
};
/** 状态筛选的先后：待审核排最前。用数组拼是为了不让代码检查按字母把顺序排掉 */
const STATUS_OPTIONS = [
  ['pending', '待审核'],
  ['approved', '已通过'],
  ['rejected', '已驳回'],
  ['closed', '已结束'],
] as const;

const BLOCKED: Record<string, string> = {
  // 这一步配了这个角色，但它既没勾审批中心的「通过」「驳回」，也没有这一类原来的通过 / 驳回权限点
  center_permission:
    '这一步配了你的角色，但你的角色既没勾审批中心的「通过」「驳回」，也没有这一类原来的审批权限：请管理员到「系统管理 › 角色管理」里给这个角色勾上「审批中心-通过」和「审批中心-驳回」。',
  role: '你的角色不能审批这一步',
  same_approver: '你审过这张单据前面的步骤，这张单据配置为不能连审',
};

const types = ref<ApprovalTypeCount[]>([]);
const loaded = ref(false);
/** 页签：这个管理员看得到的类型（接口返回的，只留菜单表里认识的那几类） */
const tabs = computed(() =>
  types.value.filter((x) => approvalKindEnabled(x.type)),
);
const pendingTotal = computed(() =>
  tabs.value.reduce((n, x) => n + x.pending, 0),
);

const tableRef = ref<InstanceType<typeof KitProTable>>();
/** 地址上带的类型：不认识的当成「全部」 */
function knownType(v: unknown) {
  const s = v === undefined || v === null ? '' : String(v);
  return approvalKindEnabled(s) ? s : '';
}
const where = reactive({
  // 日期框点 × 清空时 Element Plus 给的是 null，不是空数组
  dates: [] as null | string[],
  keyword: '',
  mine: route.query.mine === '1',
  status: (route.query.status as string) ?? 'pending',
  tenant_id: String(route.query.tenant_id ?? ''),
  type: knownType(route.query.type),
});

const columns = computed<Columns>(() => [
  ...(where.type ? [] : [{ label: t('类型'), slot: 'type', width: 90 }]),
  { label: t('单号'), minWidth: 210, slot: 'no' },
  { label: t('客户'), minWidth: 120, slot: 'tenant' },
  { align: 'right', label: t('金额(元)'), slot: 'amount', width: 100 },
  { label: t('摘要'), minWidth: 150, slot: 'summary' },
  { label: t('状态 / 进度'), minWidth: 150, slot: 'status' },
  { label: t('申请时间'), slot: 'created', width: 110 },
  {
    align: 'right',
    fixed: 'right',
    label: t('操作'),
    slot: 'action',
    width: 170,
  },
]);

const datasource: DatasourceFunction = async ({ limit, page }) => {
  const dates = where.dates ?? [];
  try {
    const d = await listApprovals({
      end_time: dates[1],
      keyword: where.keyword.trim(),
      limit,
      mine: where.mine ? 1 : undefined,
      page,
      start_time: dates[0],
      status: where.mine ? undefined : where.status,
      tenant_id: Number(where.tenant_id) || undefined,
      type: where.type || undefined,
    });
    types.value = d.types ?? [];
    loaded.value = true;
    // 地址上带的类型这个管理员看不到（没有这一类的权限）：回到「全部」
    if (where.type && !tabs.value.some((x) => x.type === where.type)) {
      setTimeout(() => pickType(''));
      return { count: 0, list: [] };
    }
    // 「待我审批」的数顺手更新侧栏
    if (
      where.mine &&
      !where.type &&
      !where.keyword &&
      !where.tenant_id &&
      dates.length === 0
    ) {
      setApprovalBadge(d.count);
    }
    return { count: d.count, list: d.list };
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
    return { count: 0, list: [] };
  }
};
const reload = () => tableRef.value?.reload?.({ page: 1 });
const refresh = () => {
  tableRef.value?.reload?.();
  refreshApprovalBadge();
};

/**
 * 这一页开着时又从别处带着条件进来（旧地址跳转、旧页面的「去审批中心」）：多页签栏里这一页只有一个页签，
 * 组件不会重建，地址上哪个条件变了就跟着换哪个，再查一遍。没变的条件（比如手动勾的「待我审批」）不动。
 */
watch(
  () => ({ ...route.query }),
  (q, old) => {
    if (route.path !== '/finance/approvals') return;
    const str = (v: unknown) =>
      v === undefined || v === null ? '' : String(v);
    let changed = false;
    if (q.type !== old.type && knownType(q.type) !== where.type) {
      where.type = knownType(q.type);
      changed = true;
    }
    if (q.mine !== old.mine && (q.mine === '1') !== where.mine) {
      where.mine = q.mine === '1';
      changed = true;
    }
    if (q.status !== old.status) {
      where.status = q.status === undefined ? 'pending' : str(q.status);
      changed = true;
    }
    if (q.tenant_id !== old.tenant_id && str(q.tenant_id) !== where.tenant_id) {
      where.tenant_id = str(q.tenant_id);
      changed = true;
    }
    if (changed) reload();
    // 带了单据 ID（支付记录页「确认收款」遇到多步时的直达链接）：打开这张单据的详情
    if (q.id && q.id !== old.id) openFromRoute();
  },
);

/**
 * 地址上带了 ?type=…&id=…：直接打开这张单据的审批详情。
 * 线下入款里支付宝、微信等渠道的单子开始审之前不在列表里，只能这样进来审第 1 步（对接说明第 1 节）。
 */
async function openFromRoute() {
  const id = Number(route.query.id);
  const type = knownType(route.query.type) as '' | ApprovalType;
  if (!id || !type || route.path !== '/finance/approvals') return;
  const current = detailLatest.begin();
  // 上一张看过的单据不留在抽屉里：回包之前抽屉是空的，不会让人把上一张当成这一张
  detail.value = null;
  refundMethod.value = null;
  detailOpen.value = true;
  detailLoading.value = true;
  try {
    const d = await getApproval(type, id);
    if (!current()) return;
    detail.value = d;
    applyRefundMethod(d, current);
  } catch (error: any) {
    if (!current()) return;
    detailOpen.value = false;
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    if (current()) detailLoading.value = false;
  }
}
onMounted(openFromRoute);

/**
 * 线下入款里的网关渠道（支付宝、微信、易支付……）：人工确认收款，客户并没有通过这个渠道付成功。
 * 列表接口不单给渠道，渠道写在摘要「线下充值 · 支付宝」的后半截；详情里看 biz.payment_method。
 */
const MANUAL_CONFIRM_NOTE =
  '这是人工确认收款：客户并没有通过这个渠道付成功（渠道没有回调到账），请核对确实收到钱后再通过。';
function gatewayChannel(x: ApprovalItem): string {
  if (x.type !== 'offline_payment') return '';
  const ch = (x.summary ?? '').split(' · ').pop() ?? '';
  return !ch || ch === '对公转账' || ch === 'USDT' ? '' : ch;
}
const detailGateway = computed(() => {
  const d = detail.value;
  if (d?.type !== 'offline_payment') return '';
  const m = String(d.biz?.payment_method ?? '');
  if (!m || m === 'offline' || m === 'usdt') return '';
  return bizValue('payment_method', m);
});

function pickType(v: boolean | number | string | undefined) {
  where.type = String(v ?? '');
  router.replace({ query: { ...route.query, type: where.type || undefined } });
  reload();
}

/* ---------- 流程说明 ---------- */
const rolesText = (s?: FlowStep) => {
  if (!s) return '';
  if (s.anyone_with_permission) return t('有该类审批权限的人');
  return s.roles
    .map((r) => (r.deleted ? `${r.name}（${t('已删除')}）` : r.name))
    .join('、');
};

/** 这一步通过以后会怎样：多步时写下一步谁审，最后一步写会立即执行什么 */
function afterApprove(item: ApprovalItem, d?: ApprovalDetail | null) {
  if (item.final_step) {
    return t(
      '这是最后一步：通过后会立即{v1}（执行原来的{v1}逻辑，和原来的审批页一样）。',
      {
        v1: t(FINAL_ACTION[item.type]),
      },
    );
  }
  const next = d?.flow.steps.find((s) => s.step === item.current_step + 1);
  return next
    ? t('这一步通过后还要第 {v1} 步「{v2}」审（{v3}），钱和单据都还不动。', {
        v1: next.step,
        v2: next.name,
        v3: rolesText(next),
      })
    : t('这一步通过后还要下一步审，钱和单据都还不动。');
}

/* ---------- 详情 ---------- */
const detailOpen = ref(false);
const detailLoading = ref(false);
const detail = ref<ApprovalDetail | null>(null);

/**
 * 详情的请求只认最后一次（admin/latest.ts）：关掉一张单据马上点开另一张时，前一张的详情、退款方式可能后回来，
 * 不能显示到后一张上。关掉抽屉时在途的也一起作废。
 */
const detailLatest = latestOnly();

/** 退款详情里的退款方式；取不到就不显示这一行 */
const refundMethod = ref<null | string>(null);
/** 退到余额叫「退到客户余额」：和「退回多收的钱」确认框、后端提醒（定稿 D3、D12）一个叫法 */
const REFUND_METHOD: Record<string, string> = {
  balance: '退到客户余额',
  original: '原路退回',
};
/** 审批详情里没带退款方式（老后端）时另外从原退款接口取，见 getRefundMethod */
async function loadRefundMethod(item: ApprovalItem, current: () => boolean) {
  const via = hasPermission('admin:refunds::get')
    ? 'detail'
    : hasPermission('admin:refunds:get')
      ? 'list'
      : null;
  if (!via) return;
  try {
    const m = await getRefundMethod(item.id, item.no, via);
    if (current()) refundMethod.value = m;
  } catch {
    /* 取不到就不显示 */
  }
}
/**
 * 退款方式：审批详情的 biz.refund_method 直接给（后端 2.6.0.0 起，对接说明 2.2；老单是空串，显示「—」）。
 * biz 里没有这个键的才去原退款接口取。current 是这次详情请求的「还是不是最后一次」
 */
function applyRefundMethod(d: ApprovalDetail, current: () => boolean) {
  refundMethod.value = null;
  if (d.type !== 'refund') return;
  const given = d.biz?.refund_method;
  if (typeof given === 'string') refundMethod.value = given;
  else loadRefundMethod(d, current);
  loadUnapplied(d, current, detailUnapplied);
}

/**
 * 退的是不是「没算进订单的收款」（2.6.3.1，admin/unapplied-payment.ts）：审批详情不带原支付单的备注，
 * 按原支付单号去支付记录里查一次（要「支付记录-查看」权限，没有就不查、照旧显示）。
 * 是的话详情里多一行「收款去向」，通过对话框里不再写「订单置为已退款、终止实例」（退这种单只退钱）。
 */
const detailUnapplied = ref(false);
const targetUnapplied = ref(false);
async function loadUnapplied(
  d: ApprovalDetail,
  current: () => boolean,
  into: { value: boolean },
) {
  into.value = false;
  const no = String(d.biz?.payment_no ?? '');
  if (d.type !== 'refund' || !no || !hasPermission('admin:payments:get'))
    return;
  try {
    const p = await findAdminPayment(no);
    if (current()) into.value = isUnappliedPayment(p);
  } catch {
    /* 查不到就照普通退款显示 */
  }
}

async function loadDetail(item: ApprovalItem) {
  const current = detailLatest.begin();
  detailLoading.value = true;
  refundMethod.value = null;
  try {
    const d = await getApproval(item.type, item.id);
    if (!current()) return;
    detail.value = d;
    applyRefundMethod(d, current);
  } catch (error: any) {
    if (current()) KitMessage.error(error?.message || t('加载失败'));
  } finally {
    if (current()) detailLoading.value = false;
  }
}

async function openDetail(item: ApprovalItem) {
  // 先把在途的作废：没有详情权限时下面不发请求，上一张的回包也不能再进来
  detailLatest.cancel();
  detailLoading.value = false;
  refundMethod.value = null;
  detail.value = {
    ...item,
    biz: {},
    flow: {
      allow_same_approver: true,
      current_step: item.current_step,
      started: false,
      steps: [],
      total_steps: item.total_steps,
    },
    records: [],
  };
  detailOpen.value = true;
  if (can.detail) await loadDetail(item);
}

/**
 * 关掉详情：在途的请求作废；地址上带着的单据 ID（?id=，从支付记录页、开票页直达进来的）抹掉。
 * 不抹的话，切回这个页签、（混合菜单时）点顶栏上的「交易与账务」、刷新页面时又会弹出这一张。
 */
function onDetailClose() {
  detailLatest.cancel();
  detailLoading.value = false;
  if (route.path === '/finance/approvals' && route.query.id) {
    const { id: _id, ...query } = route.query;
    router.replace({ query });
  }
}

const STEP_STATE: Record<
  string,
  { text: string; type: 'danger' | 'info' | 'primary' | 'success' }
> = {
  approved: { text: '已通过', type: 'success' },
  current: { text: '当前', type: 'primary' },
  rejected: { text: '已驳回', type: 'danger' },
  waiting: { text: '未轮到', type: 'info' },
};

/** 单据原来的字段：按类型列，值为空的不显示 */
const BIZ_FIELDS: Record<ApprovalType, [string, string][]> = {
  fapiao: [
    ['request_no', '申请单号'],
    ['invoice_no', '账单号'],
    ['fapiao_type', '票种'],
    ['amount', '金额'],
    ['title_snapshot', '抬头'],
    ['remark', '备注'],
    ['file_url', '发票文件'],
    ['express_company', '快递公司'],
    ['express_no', '快递单号'],
    ['reject_reason', '驳回原因'],
    ['issued_at', '开具时间'],
    ['created_at', '申请时间'],
  ],
  offline_payment: [
    ['payment_no', '支付单号'],
    ['type', '用途'],
    ['payment_method', '渠道'],
    ['amount', '金额'],
    ['currency', '币种'],
    ['foreign_amount', '外币金额'],
    ['order_no', '订单号'],
    ['remark', '备注'],
    ['gateway_transaction_id', '流水号'],
    ['paid_at', '到账时间'],
    ['created_at', '创建时间'],
  ],
  refund: [
    ['refund_no', '退款单号'],
    ['amount', '退款金额'],
    ['reason', '申请原因'],
    ['payment_no', '原支付单'],
    ['payment_method', '原支付方式'],
    ['payment_amount', '原支付金额'],
    ['order_id', '订单 ID'],
    ['remark', '备注'],
    ['gateway_refund_id', '渠道退款号'],
    ['approved_at', '审批时间'],
    ['completed_at', '完成时间'],
    ['created_at', '申请时间'],
  ],
  withdrawal: [
    ['withdraw_no', '提现单号'],
    ['amount', '提现金额'],
    ['account_name', '资产账户'],
    ['method', '提现方式'],
    ['account_holder', '户名'],
    ['account_no', '收款账号'],
    ['remark', '用户备注'],
    ['review_note', '审核说明'],
    ['payout_ref', '放款回执号'],
    ['approved_at', '放款时间'],
    ['created_at', '申请时间'],
  ],
};

function bizValue(key: string, v: any): string {
  if (v === undefined || v === null || v === '' || v === 0) return '';
  if (key === 'fapiao_type')
    return Number(v) === 1 ? t('电子普票') : t('纸质发票');
  if (key === 'type')
    return v === 'recharge'
      ? t('充值')
      : v === 'pay'
        ? t('订单付款')
        : String(v);
  if (key === 'payment_method')
    return (
      {
        alipay: t('支付宝'),
        balance: t('余额'),
        epay: t('易支付'),
        offline: t('对公转账'),
        usdt: 'USDT',
        wechat: t('微信'),
      }[String(v)] ?? String(v)
    );
  if (key === 'method')
    return (
      { alipay: t('支付宝'), bank: t('银行卡'), wechat: t('微信') }[
        String(v)
      ] ?? String(v)
    );
  if (key === 'title_snapshot' && typeof v === 'object') {
    return [v.title, v.tax_no].filter(Boolean).join(' · ');
  }
  return typeof v === 'object' ? JSON.stringify(v) : String(v);
}

/**
 * 审批通过时填的意见：后端复查修复后只进审批记录，不再写进单据备注（退款备注、提现审核说明、支付单备注、开票备注），
 * 所以「审批意见」从审批记录里取（每一步各一行）；单据上的备注只剩驳回原因和原审批页自己写的备注。
 */
const approveComments = computed(() =>
  (detail.value?.records ?? [])
    .filter((r) => r.action === 'approve' && r.comment)
    .map((r) =>
      r.total_steps > 1
        ? `${t('第 {v1} 步', { v1: r.step })}${r.step_name ? `「${r.step_name}」` : ''}：${r.comment}`
        : r.comment,
    ),
);

/** 详情里的一行：tag 是值后面的小标签（比如「这张是你自己发起的」） */
interface BizRow {
  k: string;
  label: string;
  tag?: string;
  v: string;
}

const bizRows = computed(() => {
  const d = detail.value;
  if (!d?.biz) return [];
  const rejected = d.status === 'rejected';
  const rows: BizRow[] = (BIZ_FIELDS[d.type] ?? [])
    // 退款单还没处理时 remark 里存的是客户选的退款方式（original / balance），另有「退款方式」一行，不重复显示
    .filter(
      ([k]) =>
        !(
          d.type === 'refund' &&
          k === 'remark' &&
          ['balance', 'original'].includes(String(d.biz.remark ?? ''))
        ),
    )
    .map(([k, label]) => ({
      k,
      // 驳回的单据：退款的备注、提现的审核说明就是驳回原因
      label:
        rejected &&
        ((d.type === 'refund' && k === 'remark') ||
          (d.type === 'withdrawal' && k === 'review_note'))
          ? '驳回原因'
          : label,
      v: bizValue(k, d.biz[k]),
    }))
    .filter((x) => x.v);
  // 退款：管理员在支付记录里点「退回多收的钱」代客户发起的（biz.initiated_by_admin 非 0，2.6.3.1），
  // 写在最前面，带上发起的管理员（用户名没了写 #ID）。客户自己申请的是 0，老后端没有这个键。
  // 发起人就是正在看的我（biz.initiated_by_me，复核4）：旁边提示一句；允许自己批，不拦
  const byAdmin = Number(d.biz.initiated_by_admin ?? 0);
  if (d.type === 'refund' && byAdmin > 0) {
    const name = String(d.biz.initiated_by_admin_name ?? '').trim();
    rows.unshift({
      k: 'initiated_by_admin',
      label: '发起人',
      tag: d.biz.initiated_by_me === true ? t('这张是你自己发起的') : '',
      v: t('管理员代客户发起：{v1}', { v1: name || `#${byAdmin}` }),
    });
  }
  // 退款：原支付单是「没算进订单的收款」的，紧跟在原支付单后面写明只退钱
  if (d.type === 'refund' && detailUnapplied.value) {
    const at = rows.findIndex((x) => x.k === 'payment_no');
    rows.splice(at === -1 ? rows.length : at + 1, 0, {
      k: 'payment_unapplied',
      label: '收款去向',
      v: t(UNAPPLIED_REFUND_NOTE),
    });
  }
  // 退款：退款方式排在申请原因后面（审批详情直接给，老后端另外取；取不到不显示，老单为空显示「—」）
  if (d.type === 'refund' && refundMethod.value !== null) {
    const m = refundMethod.value;
    const at = rows.findIndex((x) => x.k === 'reason');
    // 充值单的退款一律原路退回（后端 refundToBalance：再往余额里加就是凭空生钱），客户选了「退到余额」也一样
    const recharge = d.biz.payment_type === 'recharge' && m === 'balance';
    // 渠道不会自动退钱：原路退回也得管理员自己打款，不能只写「原路退回」
    const manual = m !== 'balance' && isManualPayout(detailNotices.value);
    rows.splice(at === -1 ? rows.length : at + 1, 0, {
      k: 'refund_method',
      label: '退款方式',
      v: m
        ? t(REFUND_METHOD[m] ?? m) +
          (recharge ? t('（客户申请时选的；充值单的退款一律原路退回）') : '') +
          (manual ? ` · ${t('需要自己打款')}` : '')
        : '—',
    });
  }
  // 审批意见：从审批记录里取
  if (approveComments.value.length > 0) {
    rows.push({
      k: 'approve_comments',
      label: '审批意见',
      v: approveComments.value.join('\n'),
    });
  }
  return rows;
});

/** 退款：通过以后系统不会替管理员做的事。没审的是「现在通过会怎样」，审过的是通过时记下的 */
const detailNotices = computed(() =>
  detail.value?.type === 'refund'
    ? refundNotices(detail.value.biz?.notices)
    : [],
);
const targetNotices = computed(() =>
  targetDetail.value?.type === 'refund'
    ? refundNotices(targetDetail.value.biz?.notices)
    : [],
);

/** 客户上传的水单：只认 http(s) 外链，新窗口打开 */
const voucherUrl = computed(() => {
  const u = String(detail.value?.biz?.voucher_url ?? '').trim();
  return /^https?:\/\//i.test(u) ? u : '';
});
/**
 * 水单是图片、并且存在本站（客户控制台上传水单走的是本站的上传接口）时直接显示缩略图，点开看大图。
 * 别的地址是客户自己填的，只给链接，不在财务的浏览器里自动去拉外站的图。
 */
const voucherImage = computed(() => {
  const u = voucherUrl.value;
  if (!u) return '';
  try {
    const url = new URL(u);
    const sameSite = url.origin === window.location.origin;
    return sameSite && /\.(?:gif|jpe?g|png|webp)$/i.test(url.pathname) ? u : '';
  } catch {
    return '';
  }
});

const SOURCE: Record<string, string> = {
  center: '审批中心',
  legacy: '原审批页',
};

/* ---------- 通过 ---------- */
const approveOpen = ref(false);
const approving = ref(false);
const target = ref<ApprovalItem | null>(null);
const targetDetail = ref<ApprovalDetail | null>(null);
const approveForm = reactive({
  comment: '',
  express_company: '',
  express_no: '',
  file_url: '',
  payout_ref: '',
  trade_no: '',
});

const FINAL_FIELD_LABEL: Record<string, string> = {
  express_company: '快递公司',
  express_no: '快递单号',
  file_url: '发票文件地址',
  payout_ref: '放款回执号',
  trade_no: '银行流水号 / 链上哈希',
};
const FINAL_FIELD_HINT: Record<string, string> = {
  file_url: '电子普票必填，以 http:// 或 https:// 开头',
  express_company: '纸质发票必填',
  express_no: '纸质发票必填',
  trade_no: '不填按 manual-支付单号 记',
  payout_ref: '银行或渠道的回执号，选填',
};

/**
 * 对话框必须按单据「现在」的状态写（复查必须先修 1）：列表可能是几分钟前的，别人可能已经审过前一步，
 * 这时「这一步通过后钱和单据都还不动」就是错的，实际提交的会是最后一步。所以：
 *  - 打开对话框时重新取一次详情，用最新的步骤写标题、说明、退款的不可逆提醒、最后一步要填的字段；
 *    取回来之前「通过 / 驳回」按钮不能点；
 *  - 和列表那一行不一样时醒目提示「这张单据刚被别人审过，现在是第 N 步」，并刷新列表；
 *    已经不是待审、或者现在轮不到我了，就关掉对话框说明原因；
 *  - 提交时带上对话框里展示的步骤和总步数（step / total_steps），后端对不上回 73015（什么都不做），
 *    这时用回包里的真实步骤刷新对话框，让审批人重新确认（不是失败）。
 */
const fresh = ref(false);
const staleNotice = ref('');
const actionDialog = ref<'' | 'approve' | 'reject'>('');

function stepText(x: {
  current_step: number;
  final_step: boolean;
  total_steps: number;
}) {
  return x.final_step
    ? t('现在已经是最后一步（第 {v1} / {v2} 步），通过后会立即执行。', {
        v1: x.current_step,
        v2: x.total_steps,
      })
    : t('现在是第 {v1} / {v2} 步。', {
        v1: x.current_step,
        v2: x.total_steps,
      });
}

function closeAction() {
  approveOpen.value = false;
  rejectOpen.value = false;
  actionDialog.value = '';
}

/** 取这张单据的最新状态；变了就提示，已经办不了就关掉对话框。返回 false 表示不能接着审 */
/** 对话框还开着、还是这一张单据（类型和 id 都对得上） */
const sameTarget = (item: ApprovalItem, kind: 'approve' | 'reject') =>
  actionDialog.value === kind &&
  target.value?.type === item.type &&
  target.value?.id === item.id;

async function refreshTarget(item: ApprovalItem, kind: 'approve' | 'reject') {
  if (!can.detail) {
    // 没有详情权限：取不到最新状态，只能靠提交时后端核对步骤（73015）
    fresh.value = true;
    return true;
  }
  fresh.value = false;
  try {
    const d = await getApproval(item.type, item.id);
    // 对话框已经关了、或者换了另一张单据（不同类型的单据 id 可能相同，类型也要比）：不管这次的回包
    if (!sameTarget(item, kind)) return false;
    targetDetail.value = d;
    loadUnapplied(d, () => sameTarget(item, kind), targetUnapplied);
    if (d.status !== 'pending') {
      closeAction();
      KitMessage.warning(t('这张单据刚被别人处理了，已经不是待审核了。'));
      refresh();
      return false;
    }
    const allowed = kind === 'approve' ? d.can_approve : d.can_reject;
    if (!allowed) {
      closeAction();
      KitMessage.warning(
        `${t('这张单据刚被别人审过，现在轮不到你审了。')}${d.blocked_reason ? ` ${t(BLOCKED[d.blocked_reason] ?? '')}` : ''}`,
      );
      refresh();
      return false;
    }
    if (
      d.current_step !== item.current_step ||
      d.total_steps !== item.total_steps
    ) {
      staleNotice.value = `${t('这张单据刚被别人审过。')}${stepText(d)}${t('请看清下面的说明再确认。')}`;
      refresh();
    }
    target.value = d;
    fresh.value = true;
    return true;
  } catch (error: any) {
    // 取不到最新状态：照样让提交，后端会核对步骤
    if (!sameTarget(item, kind)) return false;
    fresh.value = true;
    if (error instanceof FinanceError && error.code === 73_003) {
      closeAction();
      KitMessage.warning(t('这张单据刚被别人处理了，已经不是待审核了。'));
      refresh();
      return false;
    }
    return true;
  }
}

async function openApprove(item: ApprovalItem) {
  target.value = item;
  targetDetail.value = null;
  targetUnapplied.value = false;
  staleNotice.value = '';
  Object.assign(approveForm, {
    comment: '',
    express_company: '',
    express_no: '',
    file_url: '',
    payout_ref: '',
    trade_no: '',
  });
  actionDialog.value = 'approve';
  approveOpen.value = true;
  await refreshTarget(item, 'approve');
}

/**
 * 提交时后端发现步骤对不上（73015）：什么都没做。用回包里的真实步骤刷新对话框，让审批人重新确认；
 * 已经不是待审就关掉。返回 true 表示处理过了
 */
async function onStepMismatch(error: any, kind: 'approve' | 'reject') {
  if (!(error instanceof FinanceError) || error.code !== 73_015) return false;
  const now = (error.data ?? {}) as Partial<StepMismatch>;
  const item = target.value;
  refresh();
  if (!item || now.status !== 'pending') {
    closeAction();
    KitMessage.warning(t('这张单据刚被别人处理了，已经不是待审核了。'));
    return true;
  }
  target.value = {
    ...item,
    current_step: now.current_step ?? item.current_step,
    current_step_name: now.current_step_name ?? item.current_step_name,
    final_step: now.final_step ?? item.final_step,
    total_steps: now.total_steps ?? item.total_steps,
  };
  staleNotice.value = `${t('这张单据刚被别人审过，刚才没有提交成功，什么都没做。')}${stepText(target.value)}${t('请看清下面的说明再确认。')}`;
  KitMessage.warning(t('这张单据刚被别人审过，请重新确认'));
  // 再取一次完整的详情（下一步是谁、能不能审、最后一步要填的字段）
  await refreshTarget(target.value, kind);
  return true;
}

/** 最后一步要填的字段：开票按票种只出一组 */
const finalFields = computed(() => {
  const item = target.value;
  if (!item?.final_step) return [];
  // 刚从「不是最后一步」变成最后一步时，列表那一行没有最后一步的字段，用详情里的
  if (!item.final_fields?.length && targetDetail.value?.final_fields?.length)
    return targetDetail.value.final_fields;
  const list = item.final_fields ?? [];
  if (item.type !== 'fapiao' || !targetDetail.value) return list;
  const electronic = Number(targetDetail.value.biz?.fapiao_type) === 1;
  return list.filter((f) => (electronic ? f === 'file_url' : f !== 'file_url'));
});

function actionError(error: any) {
  const code = error instanceof FinanceError ? error.code : 0;
  // 73014：同一张单据有人正在执行最后一步（等了 15 秒还没完），不是失败，稍后刷新再看
  if (code === 73_014) {
    KitMessage.info(t('这张单据正在处理中，请稍后刷新'));
    closeAction();
    refresh();
    return;
  }
  KitMessage.error(error?.message || t('操作失败'));
  // 别人先处理了、或者这一步已经轮不到我：刷新列表
  if ([73_003, 73_004, 73_005].includes(code)) refresh();
}

/**
 * 开票文件地址只认 http(s) 开头：客户发票页只把这样的地址当下载链接，后端也校验。
 * 填了别的（比如 javascript:、ftp:、没写协议）就在框下提示、不提交。
 */
const fileUrlBad = computed(() => {
  const v = approveForm.file_url.trim();
  return !!v && !/^https?:\/\//i.test(v);
});

async function doApprove() {
  const item = target.value;
  if (!item) return;
  if (finalFields.value.includes('file_url') && fileUrlBad.value) {
    KitMessage.warning(t('发票文件地址要以 http:// 或 https:// 开头'));
    return;
  }
  approving.value = true;
  try {
    const body = Object.fromEntries(
      Object.entries(approveForm)
        .map(([k, v]) => [k, v.trim()])
        .filter(([, v]) => v),
    );
    // 带上对话框里展示的步骤：后端对不上回 73015、什么都不做
    const r = await approveApproval(item.type, item.id, {
      ...body,
      step: item.current_step,
      total_steps: item.total_steps,
    });
    // 退款通过了还有话要说（要自己打款、续费单退了机器不停……）：弹框列出来，手动关
    const told =
      item.type === 'refund' && r.finished && showRefundApproved(r.notices);
    if (!told)
      KitMessage.success(
        r.finished
          ? t('已通过，已{v1}', { v1: t(FINAL_ACTION[item.type]) })
          : t('第 {v1} 步已通过，交给第 {v2} 步「{v3}」', {
              v1: r.step,
              v2: r.next_step,
              v3: r.next_step_name,
            }),
      );
    closeAction();
    refresh();
    if (
      detailOpen.value &&
      detail.value?.id === item.id &&
      detail.value.type === item.type
    )
      await loadDetail(item);
  } catch (error: any) {
    if (!(await onStepMismatch(error, 'approve'))) actionError(error);
  } finally {
    approving.value = false;
  }
}

/* ---------- 驳回 ---------- */
/** 驳回原因写到哪、客户在哪看到（对接说明 2.4；客户控制台：充值页的线下付款记录、发票页） */
const REJECT_VISIBLE: Record<ApprovalType, string> = {
  fapiao:
    '原因会写进开票申请，客户在发票页能看到。请写给客户看的话，内部情况别写在这里。',
  offline_payment:
    '原因会显示在客户充值页的线下付款记录里（「已驳回」+ 原因）。请写给客户看的话，比如「银行流水里没有这笔转账」，内部情况别写在这里。',
  refund:
    '原因会写进退款单的拒绝原因，客户查退款记录时能看到。请写给客户看的话，内部情况别写在这里。',
  withdrawal:
    '原因会写进提现单的审核说明，客户能看到。请写给客户看的话，内部情况别写在这里。',
};
const rejectOpen = ref(false);
const rejecting = ref(false);
const rejectReason = ref('');

async function openReject(item: ApprovalItem) {
  target.value = item;
  targetDetail.value = null;
  staleNotice.value = '';
  rejectReason.value = '';
  actionDialog.value = 'reject';
  rejectOpen.value = true;
  await refreshTarget(item, 'reject');
}

async function doReject() {
  const item = target.value;
  if (!item) return;
  const reason = rejectReason.value.trim();
  if (!reason) {
    KitMessage.warning(t('请填写驳回原因'));
    return;
  }
  rejecting.value = true;
  try {
    await rejectApproval(item.type, item.id, reason, {
      step: item.current_step,
      total_steps: item.total_steps,
    });
    KitMessage.success(t('已驳回'));
    closeAction();
    refresh();
    if (
      detailOpen.value &&
      detail.value?.id === item.id &&
      detail.value.type === item.type
    )
      await loadDetail(item);
  } catch (error: any) {
    if (!(await onStepMismatch(error, 'reject'))) actionError(error);
  } finally {
    rejecting.value = false;
  }
}

/** 按钮：待审核、有对应权限点才出；这一步我审不了的置灰并说明原因（规则见 admin/approval-buttons.ts） */
const showApprove = (x: ApprovalItem) => canShowApprove(x, can);
const showReject = (x: ApprovalItem) => canShowReject(x, can);
const approveText = (x: ApprovalItem) =>
  x.final_step
    ? x.total_steps > 1
      ? t('通过并{v1}', { v1: t(FINAL_ACTION[x.type]) })
      : t('通过')
    : t('通过第 {v1} 步', { v1: x.current_step });
</script>

<template>
  <KitPage flex-table>
    <KitCard :body-style="{ paddingTop: '8px' }" flex-table>
      <KitProTable
        ref="tableRef"
        cache-key="AdminApprovals"
        :columns="columns"
        :datasource="datasource"
        row-key="no"
      >
        <template #toolbar>
          <div class="ap-bar">
            <ElRadioGroup
              v-if="tabs.length > 0"
              class="ap-types"
              :model-value="where.type"
              @update:model-value="pickType"
            >
              <ElRadioButton value="">
                {{ t('全部') }}
                <b v-if="pendingTotal > 0" class="ap-count">{{
                  pendingTotal
                }}</b>
              </ElRadioButton>
              <ElRadioButton v-for="x in tabs" :key="x.type" :value="x.type">
                {{ t(x.title) }}
                <b v-if="x.pending > 0" class="ap-count">{{ x.pending }}</b>
              </ElRadioButton>
            </ElRadioGroup>
            <span v-else-if="loaded" class="ap-empty">{{
              t('没有可审批的类型')
            }}</span>
            <ElSpace wrap>
              <ElCheckbox v-model="where.mine" @change="reload">
                {{ t('待我审批') }}
              </ElCheckbox>
              <ElSelect
                v-model="where.status"
                clearable
                :disabled="where.mine"
                :placeholder="t('全部状态')"
                style="width: 110px"
                @change="reload"
              >
                <ElOption
                  v-for="[v, txt] in STATUS_OPTIONS"
                  :key="v"
                  :label="t(txt)"
                  :value="v"
                />
              </ElSelect>
              <ElInput
                v-model="where.keyword"
                clearable
                :placeholder="t('单号 / 客户名称')"
                style="width: 170px"
                @clear="reload"
                @keyup.enter="reload"
              />
              <ElInput
                v-model="where.tenant_id"
                clearable
                :placeholder="t('客户 ID')"
                style="width: 100px"
                @clear="reload"
                @keyup.enter="reload"
              />
              <ElDatePicker
                v-model="where.dates"
                :end-placeholder="t('结束日期')"
                :start-placeholder="t('申请日期')"
                style="width: 240px"
                type="daterange"
                value-format="YYYY-MM-DD"
                @change="reload"
              />
              <ElButton type="primary" @click="reload">{{
                t('查询')
              }}</ElButton>
              <!-- 审批流程：放在筛选条后面，不进页面右上角 -->
              <ElButton
                v-if="can.flows"
                @click="router.push('/finance/approval-flows')"
              >
                {{ t('审批流程') }}
              </ElButton>
            </ElSpace>
          </div>
        </template>

        <template #type="{ row }: { row: ApprovalItem }">
          {{ t(row.type_title) }}
          <div v-if="gatewayChannel(row)" class="ap-sub">
            {{ t('人工确认收款') }}
          </div>
        </template>
        <template #no="{ row }: { row: ApprovalItem }">
          <a
            class="ap-link ap-mono"
            href="#"
            @click.prevent="openDetail(row)"
            >{{ row.no }}</a
          >
        </template>
        <template #tenant="{ row }: { row: ApprovalItem }">
          <!-- 没有「租户-查看」的角色进不去客户详情：只显示名字 -->
          <PageLink
            v-if="row.tenant_id"
            class="ap-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </PageLink>
          <div v-if="row.username" class="ap-sub">{{ row.username }}</div>
        </template>
        <template #amount="{ row }: { row: ApprovalItem }">
          {{ row.amount }}
        </template>
        <template #summary="{ row }: { row: ApprovalItem }">
          <span class="ap-clip" :title="row.summary">{{
            row.summary || '—'
          }}</span>
          <ElTooltip
            v-if="gatewayChannel(row)"
            :content="t(MANUAL_CONFIRM_NOTE)"
            placement="top"
          >
            <ElTag
              class="ap-manual"
              disable-transitions
              size="small"
              type="warning"
            >
              {{ t('{v1}渠道 · 人工确认', { v1: gatewayChannel(row) }) }}
            </ElTag>
          </ElTooltip>
        </template>
        <template #created="{ row }: { row: ApprovalItem }">
          <div>{{ row.created_at?.slice(0, 10) }}</div>
          <div class="ap-sub">{{ row.created_at?.slice(11, 19) }}</div>
        </template>
        <template #status="{ row }: { row: ApprovalItem }">
          <ElTag
            disable-transitions
            size="small"
            :type="STATUS[row.status]?.type ?? 'info'"
          >
            {{ t(STATUS[row.status]?.text ?? row.status) }}
          </ElTag>
          <div
            v-if="row.status === 'pending' && row.total_steps > 1"
            class="ap-sub"
          >
            {{
              t('第 {v1} / {v2} 步 · {v3}', {
                v1: row.current_step,
                v2: row.total_steps,
                v3: row.current_step_name,
              })
            }}
          </div>
        </template>
        <template #action="{ row }: { row: ApprovalItem }">
          <ElButton link type="primary" @click="openDetail(row)">{{
            t('详情')
          }}</ElButton>
          <ElTooltip
            v-if="showApprove(row)"
            :content="t(BLOCKED[row.blocked_reason ?? ''] ?? '')"
            :disabled="row.can_approve"
          >
            <span class="ap-btn">
              <ElButton
                :disabled="!row.can_approve"
                link
                type="primary"
                @click="openApprove(row)"
              >
                {{ t('通过') }}
              </ElButton>
            </span>
          </ElTooltip>
          <ElTooltip
            v-if="showReject(row)"
            :content="t(BLOCKED[row.blocked_reason ?? ''] ?? '')"
            :disabled="row.can_reject"
          >
            <span class="ap-btn">
              <ElButton
                :disabled="!row.can_reject"
                link
                type="danger"
                @click="openReject(row)"
              >
                {{ t('驳回') }}
              </ElButton>
            </span>
          </ElTooltip>
        </template>
      </KitProTable>
    </KitCard>

    <!-- 详情 -->
    <ElDrawer
      v-model="detailOpen"
      append-to-body
      size="min(680px, 94vw)"
      :title="detail ? `${t(detail.type_title)} · ${detail.no}` : ''"
      @close="onDetailClose"
    >
      <div v-if="detail" v-loading="detailLoading" class="ap-detail">
        <div class="kit-facts">
          <div class="kit-fact">
            <div class="kit-fact__k">{{ t('状态') }}</div>
            <div class="kit-fact__v">
              <ElTag
                disable-transitions
                :type="STATUS[detail.status]?.type ?? 'info'"
              >
                {{ t(STATUS[detail.status]?.text ?? detail.status) }}
              </ElTag>
            </div>
            <div v-if="detail.status === 'pending'" class="kit-fact__s">
              {{
                t('第 {v1} / {v2} 步 · {v3}', {
                  v1: detail.current_step,
                  v2: detail.total_steps,
                  v3: detail.current_step_name,
                })
              }}
            </div>
          </div>
          <div class="kit-fact">
            <div class="kit-fact__k">{{ t('金额(元)') }}</div>
            <div class="kit-fact__v">{{ detail.amount }}</div>
          </div>
          <div class="kit-fact">
            <div class="kit-fact__k">{{ t('客户') }}</div>
            <div class="kit-fact__v ap-fact-text">
              {{ detail.tenant_name || `#${detail.tenant_id}` }}
            </div>
            <div class="kit-fact__s">{{ detail.username }}</div>
          </div>
        </div>

        <h4>{{ t('审批流程') }}</h4>
        <p v-if="detail.flow.steps.length > 0" class="ap-sub">
          {{
            detail.flow.allow_same_approver
              ? t('共 {v1} 步，同一个人可以审多步。', {
                  v1: detail.flow.total_steps,
                })
              : t('共 {v1} 步，同一个人不能审同一张单据的两步。', {
                  v1: detail.flow.total_steps,
                })
          }}
          <template v-if="detail.flow.started">{{
            t('已经开始审，按开始时的配置走完，之后改配置不影响它。')
          }}</template>
        </p>
        <ol class="ap-steps">
          <li
            v-for="s in detail.flow.steps"
            :key="s.step"
            :class="`is-${s.state || 'none'}`"
          >
            <div class="ap-step-head">
              <b>{{ t('第 {v1} 步', { v1: s.step }) }} · {{ s.name }}</b>
              <ElTag
                v-if="s.state && STEP_STATE[s.state]"
                disable-transitions
                size="small"
                :type="STEP_STATE[s.state]!.type"
              >
                {{ t(STEP_STATE[s.state]!.text) }}
              </ElTag>
            </div>
            <div class="ap-sub">{{ t('谁能审') }}：{{ rolesText(s) }}</div>
            <div v-if="s.record" class="ap-rec">
              {{ s.record.admin_name
              }}<template v-if="s.record.role_name"
                >（{{ s.record.role_name }}）</template
              >
              · {{ s.record.action === 'approve' ? t('通过') : t('驳回') }} ·
              {{ s.record.created_at }}
              <div v-if="s.record.comment" class="ap-sub">
                {{ t('意见') }}：{{ s.record.comment }}
              </div>
            </div>
          </li>
        </ol>
        <p
          v-if="detail.flow.steps.length === 0 && !detailLoading"
          class="ap-sub"
        >
          {{ t('改造前就处理完的单据没有审批流程记录。') }}
        </p>

        <h4>{{ t('单据') }}</h4>
        <!-- 网关渠道的待支付单：人工确认收款，客户并没有通过这个渠道付成功 -->
        <ElAlert
          v-if="detailGateway"
          class="ap-alert"
          :closable="false"
          show-icon
          :title="t('渠道：{v1}（人工确认收款）', { v1: detailGateway })"
          :description="t(MANUAL_CONFIRM_NOTE)"
          type="warning"
        />
        <!-- 退款：通过以后系统不会替管理员做的事，一条一条列出来 -->
        <RefundNotices :list="detailNotices" />
        <div class="kit-kvs is-one">
          <div v-for="r in bizRows" :key="r.k" class="kit-kv">
            <span>{{ t(r.label) }}</span>
            <span class="ap-pre"
              >{{ r.v
              }}<ElTag
                v-if="r.tag"
                class="ap-row-tag"
                size="small"
                type="warning"
                >{{ r.tag }}</ElTag
              ></span
            >
          </div>
          <template v-if="detail.type === 'offline_payment'">
            <div class="kit-kv">
              <span>{{ t('客户上传的水单') }}</span>
              <span>
                <ElImage
                  v-if="voucherImage"
                  class="ap-voucher"
                  fit="contain"
                  :preview-src-list="[voucherImage]"
                  preview-teleported
                  :src="voucherImage"
                />
                <a
                  v-if="voucherUrl"
                  class="ap-link"
                  :href="voucherUrl"
                  rel="noopener noreferrer"
                  target="_blank"
                >
                  {{ t('打开水单') }} ↗
                </a>
                <span v-else class="ap-sub">{{ t('客户还没有上传水单') }}</span>
                <div v-if="detail.biz?.voucher_note" class="ap-sub">
                  {{ t('客户留言') }}：{{ detail.biz.voucher_note }}
                </div>
              </span>
            </div>
          </template>
        </div>

        <h4>{{ t('审批记录') }}</h4>
        <ElTable
          v-if="detail.records.length > 0"
          :data="detail.records"
          size="small"
        >
          <ElTableColumn :label="t('时间')" prop="created_at" width="150" />
          <ElTableColumn :label="t('步骤')" width="100">
            <template #default="{ row }: { row: ApprovalRecord }">
              {{ row.step }}/{{ row.total_steps }} {{ row.step_name }}
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('动作')" width="64">
            <template #default="{ row }: { row: ApprovalRecord }">
              <ElTag
                disable-transitions
                size="small"
                :type="row.action === 'approve' ? 'success' : 'danger'"
              >
                {{ row.action === 'approve' ? t('通过') : t('驳回') }}
              </ElTag>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('审批人')" min-width="100">
            <template #default="{ row }: { row: ApprovalRecord }">
              {{ row.admin_name }}
              <div v-if="row.role_name" class="ap-sub">{{ row.role_name }}</div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('意见')" min-width="110" prop="comment" />
          <ElTableColumn :label="t('来源')" width="84">
            <template #default="{ row }: { row: ApprovalRecord }">
              {{ t(SOURCE[row.source] ?? row.source) }}
            </template>
          </ElTableColumn>
        </ElTable>
        <p v-else class="ap-sub">{{ t('还没有审批记录') }}</p>

        <div v-if="detail.status === 'pending'" class="ap-foot">
          <ElTooltip
            v-if="showReject(detail)"
            :content="t(BLOCKED[detail.blocked_reason ?? ''] ?? '')"
            :disabled="detail.can_reject"
          >
            <span class="ap-btn">
              <ElButton
                :disabled="!detail.can_reject"
                plain
                type="danger"
                @click="openReject(detail)"
                >{{ t('驳回') }}</ElButton
              >
            </span>
          </ElTooltip>
          <ElTooltip
            v-if="showApprove(detail)"
            :content="t(BLOCKED[detail.blocked_reason ?? ''] ?? '')"
            :disabled="detail.can_approve"
          >
            <span class="ap-btn">
              <ElButton
                :disabled="!detail.can_approve"
                type="primary"
                @click="openApprove(detail)"
              >
                {{ approveText(detail) }}
              </ElButton>
            </span>
          </ElTooltip>
        </div>
      </div>
      <!-- 带着单据 ID 直达进来、详情还没回来：先转圈，不留上一张看过的单据 -->
      <div v-else-if="detailLoading" v-loading="true" class="ap-wait"></div>
    </ElDrawer>

    <!-- 通过 -->
    <ElDialog
      v-model="approveOpen"
      append-to-body
      :title="target ? `${t(target.type_title)} · ${approveText(target)}` : ''"
      width="560px"
      @closed="actionDialog = ''"
    >
      <template v-if="target">
        <!-- 单据刚被别人审过：用最新的步骤重写了下面的说明，醒目提示 -->
        <ElAlert
          v-if="staleNotice"
          class="ap-alert"
          :closable="false"
          show-icon
          :title="staleNotice"
          type="error"
        />
        <div v-loading="!fresh" class="kit-kvs is-one ap-target">
          <div class="kit-kv">
            <span>{{ t('单号') }}</span>
            <span class="ap-mono">{{ target.no }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('客户 / 金额') }}</span>
            <span>{{ target.tenant_name }} · ¥{{ target.amount }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('这一步') }}</span>
            <span>
              {{
                t('第 {v1} / {v2} 步 · {v3}', {
                  v1: target.current_step,
                  v2: target.total_steps,
                  v3: target.current_step_name,
                })
              }}
            </span>
          </div>
        </div>
        <ElAlert
          class="ap-alert"
          :closable="false"
          show-icon
          :title="afterApprove(target, targetDetail)"
          :type="target.final_step ? 'warning' : 'info'"
        />
        <!-- 和原退款审批页一样的提醒：通过不可逆。退「没算进订单的收款」只退钱，换成那句说明 -->
        <ElAlert
          v-if="
            target.final_step && target.type === 'refund' && targetUnapplied
          "
          class="ap-alert"
          :closable="false"
          show-icon
          :title="t(UNAPPLIED_REFUND_NOTE)"
          type="info"
        />
        <ElAlert
          v-else-if="target.final_step && target.type === 'refund'"
          class="ap-alert"
          :closable="false"
          show-icon
          :title="t(REFUND_APPROVE_NOTE)"
          type="error"
        />
        <RefundNotices :list="targetNotices" />
        <ElForm label-width="150px">
          <ElFormItem
            v-for="f in finalFields"
            :key="f"
            :label="t(FINAL_FIELD_LABEL[f] ?? f)"
            :error="
              f === 'file_url' && fileUrlBad
                ? t('发票文件地址要以 http:// 或 https:// 开头')
                : ''
            "
            :required="f === 'file_url' || f.startsWith('express')"
          >
            <ElInput v-model="(approveForm as Record<string, string>)[f]" />
            <div class="ap-sub">{{ t(FINAL_FIELD_HINT[f] ?? '') }}</div>
          </ElFormItem>
          <ElFormItem :label="t('意见')">
            <ElInput
              v-model="approveForm.comment"
              maxlength="500"
              :placeholder="t('选填，写进审批记录')"
              :rows="3"
              show-word-limit
              type="textarea"
            />
          </ElFormItem>
        </ElForm>
      </template>
      <template #footer>
        <ElButton @click="approveOpen = false">{{ t('取消') }}</ElButton>
        <!-- 最新状态取回来之前不能点：免得按旧的步骤确认 -->
        <ElButton
          :disabled="!fresh"
          :loading="approving"
          type="primary"
          @click="doApprove"
        >
          {{ target ? approveText(target) : t('通过') }}
        </ElButton>
      </template>
    </ElDialog>

    <!-- 驳回 -->
    <ElDialog
      v-model="rejectOpen"
      append-to-body
      :title="target ? `${t(target.type_title)} · ${t('驳回')}` : ''"
      width="500px"
      @closed="actionDialog = ''"
    >
      <ElAlert
        v-if="staleNotice"
        class="ap-alert"
        :closable="false"
        show-icon
        :title="staleNotice"
        type="error"
      />
      <p v-if="target" v-loading="!fresh" class="ap-sub ap-reject-note">
        {{
          t(
            '驳回即结束，执行原来的驳回，原因会写进原单据。单号 {v1}，第 {v2} / {v3} 步。',
            {
              v1: target.no,
              v2: target.current_step,
              v3: target.total_steps,
            },
          )
        }}
      </p>
      <!-- 线下入款的驳回 = 关闭这张待支付单（对接说明 2.4） -->
      <ElAlert
        v-if="target?.type === 'offline_payment'"
        class="ap-alert"
        :closable="false"
        show-icon
        :title="
          t(
            '驳回会关闭这张待支付单：钱没到账，余额不动；客户要付款得重新发起。订单的付款单只关支付单，订单仍是待支付。',
          )
        "
        type="warning"
      />
      <!-- 驳回原因写进原单据，客户看得到；通过时的意见只进审批记录，两者别混（前端复查建议 3） -->
      <ElAlert
        v-if="target"
        class="ap-alert"
        :closable="false"
        show-icon
        :title="t('驳回原因客户看得到')"
        :description="t(REJECT_VISIBLE[target.type])"
        type="warning"
      />
      <ElInput
        v-model="rejectReason"
        maxlength="500"
        :placeholder="
          target?.type === 'withdrawal'
            ? t('请填写驳回原因（必填，客户看得到），驳回后金额退回客户余额')
            : t('驳回原因（必填，客户看得到）')
        "
        :rows="4"
        show-word-limit
        type="textarea"
      />
      <template #footer>
        <ElButton @click="rejectOpen = false">{{ t('取消') }}</ElButton>
        <ElButton
          :disabled="!rejectReason.trim() || !fresh"
          :loading="rejecting"
          type="danger"
          @click="doReject"
        >
          {{ t('确认驳回') }}
        </ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.ap-bar {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ap-count {
  display: inline-block;
  min-width: 18px;
  padding: 0 5px;
  margin-left: 4px;
  font-size: 12px;
  font-weight: 500;
  line-height: 18px;
  color: #fff;
  text-align: center;
  background: var(--el-color-danger);
  border-radius: 9px;
}

.ap-empty,
.ap-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.ap-link {
  color: hsl(var(--primary));
}

.ap-wait {
  min-height: 160px;
}

.ap-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
}

.ap-clip {
  display: -webkit-box;
  overflow: hidden;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}

.ap-btn {
  display: inline-flex;
  margin-left: 12px;
}

.ap-detail h4 {
  margin: 18px 0 6px;
  font-size: 14px;
}

.ap-fact-text {
  font-size: 15px;
}

.ap-steps {
  padding: 0;
  margin: 0;
  list-style: none;
}

.ap-steps li {
  padding: 8px 12px;
  margin-bottom: 6px;
  background: var(--el-fill-color-lighter);
  border-left: 3px solid var(--el-border-color);
  border-radius: 4px;
}

.ap-steps li.is-approved {
  border-left-color: var(--el-color-success);
}

.ap-steps li.is-current {
  border-left-color: var(--el-color-primary);
}

.ap-steps li.is-rejected {
  border-left-color: var(--el-color-danger);
}

.ap-step-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.ap-rec {
  margin-top: 4px;
  font-size: 13px;
}

.ap-manual {
  margin-top: 2px;
}

.ap-voucher {
  display: block;
  width: 220px;
  height: 140px;
  margin-bottom: 4px;
  background: var(--el-fill-color-light);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
}

.ap-pre {
  word-break: break-all;
  white-space: pre-wrap;
}

.ap-row-tag {
  margin-left: 8px;
  vertical-align: middle;
}

.ap-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  padding-top: 16px;
}

.ap-foot .ap-btn {
  margin-left: 0;
}

.ap-target {
  margin-bottom: 12px;
}

.ap-alert {
  margin-bottom: 14px;
}

.ap-reject-note {
  margin: 0 0 10px;
}
</style>

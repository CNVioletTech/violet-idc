<script lang="ts" setup>
import type {
  ActionLog,
  ActionSpec,
  Capabilities,
  HostInfo,
  Instance,
  MetricPoint,
  PowerAction,
  Timeframe,
  TrafficUsage,
} from '#/api/instance';

import {
  computed,
  nextTick,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  watch,
} from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { useTabbarStore } from '@vben/stores';

import { ElMessage, ElMessageBox } from 'element-plus';

import { previewRenew } from '#/api/billing';
import {
  getCapabilities,
  getConsoleUrl,
  getCredentials,
  getHost,
  getInstance,
  getMetrics,
  getRemoteStatus,
  getTraffic,
  listActions,
  listLogs,
  NO_CAPS,
  powerInstance,
  resetPassword,
  runAction,
  setAutoRenew,
  setCustomerNote,
  terminateInstance,
} from '#/api/instance';
import { t } from '#/console/i18n';
import { groupIconUrl, iconUrl, useLine } from '#/console/lines';
import { clientGroups } from '#/console/menu-custom';
import { placeText } from '#/console/route-text';
import { useSecretAccess } from '#/console/secret-access';
import { featureOn } from '#/console/site';
import { useTabPage } from '#/console/tab-cache';
import ChangeDialog from '#/views/billing/parts/change-dialog.vue';
import RenewDialog from '#/views/billing/parts/renew-dialog.vue';

import { actorOf } from './activity-text';
import ActionRunner from './parts/action-runner.vue';
import BarChart from './parts/bar-chart.vue';
import BillTab from './parts/bill-tab.vue';
import LineChart from './parts/line-chart.vue';
import NetTab from './parts/net-tab.vue';
import OsIcon from './parts/os-icon.vue';
import { menuActions, panelAction, safeUrl } from './parts/plugin-actions';
import RegionFlag from './parts/region-flag.vue';
import {
  actionText,
  BILLING_TYPE,
  CUSTOMER_NOTE_MAX,
  customerNote,
  CYCLE,
  fmtDate,
  fmtGB,
  hostSpec,
  noteLength,
  remainHint,
  remotePower,
  renewPriceText,
  RESCUE_TIP,
  specDetail,
  specExtras,
  specExtrasItems,
  specSummary,
  STATE_TEXT,
  suspendReason,
  syncPending,
  trafficView,
  viewState,
} from './parts/shared';
import SnapTab from './parts/snap-tab.vue';
import SslTab from './parts/ssl-tab.vue';
import SystemTab from './parts/system-tab.vue';
import TransferDialog from './parts/transfer-dialog.vue';

/**
 * 实例详情。对应 2026-11 实例页原型的第二屏。
 *
 * 已接通：概览、监控、快照与备份、网络与防火墙、系统（重装 / 光驱 / 救援）、操作记录，
 * 以及开关机、重启、硬关机、硬重启、远程登录、在线连接、插件自定义动作、查看 / 重置密码、自动续费开关。
 * 还没迁：加购附加 IP。
 * 没迁的页签先放一句说明，按钮先不摆，免得点了没反应。
 *
 * 按钮和页签都按驱动能力显示：驱动不支持的（比如证书类没有电源）不出现。
 *
 * 文案走 t('中文原文')（console/i18n.ts，英文词条在 console/lang/en-instance.ts）：
 * 常量表（页签名、时间段、POWER_TEXT、STATE_TEXT、RESCUE_TIP）留着中文原文，显示的地方再包一层 t()；
 * parts/shared.ts 里拼句子的函数（剩余天数、规格、同步中、操作名……）把 t 传进去，拿回来的就是当前语言的整句。
 */
type Tab =
  | 'bill'
  | 'logs'
  | 'monitor'
  | 'net'
  | 'overview'
  | 'snap'
  | 'ssl'
  | 'system';

const route = useRoute();
const router = useRouter();
/**
 * 这一页是哪台实例：页面打开时地址上的那个，之后不跟着地址变。
 * 页签按路径分，一个页面实例一辈子对应一台；页签缓存着这一页时（客户在看别的页签）全局地址会变成别的页面的，
 * 跟着变的话定时刷新、切回来的刷新都会取错实例。
 */
const ownId = Number(route.params.id);
const ownPath = route.path;
const id = computed(() => ownId);

const loading = ref(true);
const missing = ref(false);
const inst = ref<Instance | null>(null);
const host = ref<HostInfo | null>(null);
const caps = ref<Capabilities>({ ...NO_CAPS });
/** 远端实时电源态；取不到时退回主机表里的 */
const remote = ref<null | string>(null);
const tab = ref<Tab>('overview');
const acting = ref('');
const menuOpen = ref(false);
const renewOpen = ref(false);
const changeOpen = ref(false);
const transferOpen = ref(false);
function openTransfer() {
  menuOpen.value = false;
  transferOpen.value = true;
}
const changeMode = ref<'downgrade' | 'upgrade'>('upgrade');
function openChange(mode: 'downgrade' | 'upgrade') {
  menuOpen.value = false;
  changeMode.value = mode;
  changeOpen.value = true;
}

const power = computed(() => remote.value ?? host.value?.power_status);
const state = computed(() =>
  inst.value ? viewState(inst.value, power.value) : 'running',
);
/**
 * 救援中（#110 B2，远端 / 主机的电源态是 rescue）：开关机、重启、硬关机、硬重启、重装都停用并写原因；
 * 远程登录和「系统」页签里的退出救援照常
 */
const rescuing = computed(() => state.value === 'rescue');
const usable = computed(() => inst.value?.status === 1);
/** 已暂停时后端给的原因（写给客户看的话）；没有就是空串，见 suspendReason */
const whySuspended = computed(() => suspendReason(inst.value));
/** 本地已恢复 / 已变配、上游还没同步好时的「同步中」；没有是 null，见 syncPending */
const syncing = computed(() => syncPending(inst.value, t));
/** 到期卡上常显的剩余天数（#110 A5） */
const hint = computed(() => (inst.value ? remainHint(inst.value, t) : null));
/**
 * 规格：实例规格里认得出就用它；认不出（#110 G2，老魔方财务的规格键是上游配置项 id）用主机信息里渠道回报的
 * cpu / memory_mb / disk_gb；都没有，大字退回商品名、「规格」写「见商品」
 */
const fromHost = computed(() => hostSpec(host.value?.raw, t));
const spec = computed(
  () => specSummary(inst.value?.specs ?? null, t) || fromHost.value.summary,
);
const specMore = computed(
  () => specDetail(inst.value?.specs ?? null, t) || fromHost.value.detail,
);
/**
 * 规格补全（#110 A4）：快照 / 备份额度、IP 数、网络类型、流量额度，有就显示。
 * 快照 / 备份额度只在驱动的快照 / 备份能力开着时显示（能力关了页签都没有）
 */
const extras = computed(() =>
  specExtras(inst.value?.specs, host.value?.raw?.specs, caps.value, t),
);
const extrasItems = computed(() => specExtrasItems(extras.value));
/** 计费方式那一句：「包年包月 按月」，两段各自过词表 */
const billingText = (unknown = '') => {
  const it = inst.value;
  if (!it) return '';
  const type = BILLING_TYPE[it.billing_type];
  const cycle = it.billing_type === 1 ? CYCLE[it.billing_cycle] : '';
  return [type ? t(type) : unknown, cycle ? t(cycle) : '']
    .filter(Boolean)
    .join(' ');
};

/**
 * 多页签开着时，把这一页的页签标题换成实例名（不然开几台都叫「实例详情」分不清）。
 * 页签栏关着时仓库里没有这一页的页签，setTabTitle 找不到就什么都不做；
 * 没有名字不设；取仓库出错（比如单测里没装 pinia）也不影响页面。
 */
function nameTab(name?: string) {
  // 地址已经是别的页面的了（这一页被页签缓存着）：不设，不然会把别的页签改了名
  if (!name || route.path !== ownPath) return;
  try {
    const tabs = useTabbarStore();
    tabs.setUpdateTime();
    void tabs.setTabTitle(route, name);
  } catch {
    /* 页签标题只是锦上添花 */
  }
}

const TABS = computed(() => {
  const c = caps.value;
  const list: Array<{ key: Tab; text: string }> = [
    { key: 'overview', text: '概览' },
  ];
  if (c.ssl) list.push({ key: 'ssl', text: '证书' });
  if (c.metrics_history) list.push({ key: 'monitor', text: '监控' });
  if (c.snapshot || c.backup) list.push({ key: 'snap', text: '快照与备份' });
  if (c.ip || c.rdns || c.firewall)
    list.push({ key: 'net', text: '网络与防火墙' });
  if (c.reinstall || c.rescue || c.iso)
    list.push({ key: 'system', text: '系统' });
  list.push({ key: 'logs', text: '操作记录' }, { key: 'bill', text: '费用' });
  return list;
});

const PENDING: Partial<Record<Tab, string>> = {};

/** 详情页挂在哪条产品线下面（地址第一段是产品线的 key），回列表和面包屑都用它 */
const { base, group: line } = useLine();
const listPath = computed(() => `${base.value}/instances`);
/** 这条线的实例列表在菜单里叫什么（实例 / 我的证书） */
const listTitle = computed(
  () => line.value?.items.find((i) => i.page === 'instances')?.title ?? '实例',
);
const heroIcon = computed(() =>
  line.value ? groupIconUrl(line.value) : iconUrl('icons-product-1'),
);

/** 点过的页签才加载内容：快照、防火墙这些每个都要向上游取数据，没必要一进详情全拉一遍 */
const visited = ref<Set<Tab>>(new Set(['overview']));
watch(tab, (k) => {
  if (!visited.value.has(k)) visited.value = new Set(visited.value).add(k);
  if (k === 'monitor') loadDaily();
});

/** 页签里做了操作（建快照、重装等）之后，刷新操作记录和电源状态 */
function onTabChanged() {
  loadLogs();
  clearTimeout(remoteTimer);
  remoteTimer = setTimeout(loadRemote, 4000);
}

/* ---------- 登录信息 ---------- */
/** 只读、财务子账号看不了密码、不能远程登录：按钮置灰 */
const canSecret = useSecretAccess();
const password = ref('');
const pwdLoading = ref(false);
/**
 * 从开通结果页点「查看登录信息」进来（地址带 ?login=1）：滚到登录信息那一块，闪一下提示在这里。
 * 密码不自动显示，还是要客户自己点「显示」。
 */
const loginBlk = ref<HTMLElement>();
const loginHl = ref(false);
async function focusLogin() {
  // 只认自己地址上的 ?login=1：这一页被页签缓存着、在后台重新取数时，地址是别的页面的
  if (route.path !== ownPath || route.query.login !== '1') return;
  await nextTick();
  if (!loginBlk.value) return;
  loginBlk.value.scrollIntoView({ behavior: 'smooth', block: 'center' });
  loginHl.value = true;
  setTimeout(() => (loginHl.value = false), 2400);
}
const sshCmd = computed(() => {
  const h = host.value;
  if (!h?.main_ip || /win/i.test(h.os_name || '')) return '';
  const port = h.port && h.port !== 22 ? ` -p ${h.port}` : '';
  return `ssh ${h.username || 'root'}@${h.main_ip}${port}`;
});

async function togglePassword() {
  if (password.value) {
    password.value = '';
    return;
  }
  pwdLoading.value = true;
  try {
    const p = await getCredentials(id.value);
    if (p) password.value = p;
    else ElMessage.info(t('上游没有提供密码，可以用「重置密码」生成一个'));
  } catch {
    /* 已提示 */
  } finally {
    pwdLoading.value = false;
  }
}

/** done：复制成功后提示的整句（已经过了词表的） */
function copy(text: string, done: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success(done))
    .catch(() => ElMessage.warning(t('复制失败，请手动选择复制')));
}

async function copyPassword() {
  let p = password.value;
  if (!p) {
    try {
      p = await getCredentials(id.value);
    } catch {
      return;
    }
  }
  if (p) copy(p, t('已复制密码'));
  else ElMessage.info(t('上游没有提供密码，可以用「重置密码」生成一个'));
}

/* ---------- 监控 ---------- */
const frame = ref<Timeframe>('hour');
const FRAMES: Array<{ key: Timeframe; text: string }> = [
  { key: 'hour', text: '1 小时' },
  { key: 'day', text: '24 小时' },
  { key: 'week', text: '7 天' },
  { key: 'month', text: '30 天' },
];
const points = ref<MetricPoint[]>([]);
/** 概览里的小图固定看最近 1 小时，和监控页签各取各的 */
const hourPoints = ref<MetricPoint[]>([]);

const MB = 1024 * 1024;
const mbps = (bytesPerSec: number) => (bytesPerSec * 8) / 1e6;
function last<T>(a: T[]) {
  return a.at(-1);
}
const fix = (n: number, d = 1) => (Number.isFinite(n) ? n.toFixed(d) : '0');

/** 监控点的时间（秒级时间戳；个别渠道给毫秒）→「12-12 14:05」，悬浮提示框里用 */
const stamp = (v: number) =>
  v
    ? fmtDate(new Date(v > 1e12 ? v : v * 1000).toISOString(), true).slice(5)
    : '';

function series(list: MetricPoint[]) {
  return {
    cpu: list.map((p) => p.cpu),
    times: list.map((p) => stamp(p.time)),
    /** 硬盘读 / 写，MB/s（#110 A6）；老后端没这两个字段按 0 */
    diskRead: list.map((p) => (p.disk_read ?? 0) / MB),
    diskWrite: list.map((p) => (p.disk_write ?? 0) / MB),
    mem: list.map((p) => p.mem_used / MB / 1024),
    memTotal: (last(list)?.mem_total ?? 0) / MB / 1024,
    netIn: list.map((p) => mbps(p.net_in)),
    netOut: list.map((p) => mbps(p.net_out)),
  };
}
const hour = computed(() => series(hourPoints.value));
const mon = computed(() => series(points.value));
const peak = (a: number[]) => (a.length > 0 ? Math.max(...a) : 0);

async function loadMetrics() {
  if (!caps.value.metrics_history) return;
  try {
    points.value = await getMetrics(id.value, frame.value);
  } catch {
    points.value = [];
  }
}
watch(frame, loadMetrics);

/* ---------- 流量用量（#110 B5） ---------- */
/**
 * 概览的「流量」块：已用 / 剩余 + 进度条，≥ 90% 提示；只有额度（拿不到已用量）时只写额度。
 * 监控页底部的每日流量柱状图：线路有按天数据才画，第一次点开监控页时才取（要多问一次上游）。
 * 都只在驱动能出流量（caps.traffic）、实例正常时取；取不到就不显示。
 */
const traffic = ref<null | TrafficUsage>(null);
const tv = computed(() => trafficView(traffic.value));
const daily = ref<null | TrafficUsage>(null);
let dailyAsked = false;
const canTraffic = () => caps.value.traffic && inst.value?.status === 1;

/** quiet：切回页签时悄悄重取，先不清空（取不到就留着原来的），免得流量块闪一下 */
async function loadTraffic(quiet = false) {
  if (!quiet) traffic.value = null;
  if (!canTraffic()) {
    traffic.value = null;
    return;
  }
  try {
    traffic.value = await getTraffic(id.value, false);
  } catch {
    /* 不显示（悄悄重取时留着原来的） */
  }
}

/** again：已经取过的再取一次（切回页签时用），取不到留着原来的 */
async function loadDaily(again = false) {
  if (again ? !dailyAsked : dailyAsked) return;
  if (!canTraffic()) return;
  dailyAsked = true;
  try {
    daily.value = await getTraffic(id.value, true);
  } catch {
    if (!again) daily.value = null;
  }
}

/**
 * 流量快用完时的「提工单」：客户菜单里有「我的工单」（没被后台的菜单定制藏掉）才做成链接，
 * 直接打开新建工单的弹窗、标题先填好；没有就只写字。
 */
const TICKETS = '/support/tickets';
const ticketsOn = computed(() =>
  clientGroups.value.some((g) => g.items.some((i) => i.path === TICKETS)),
);
const ticketTo = computed(() => ({
  path: TICKETS,
  query: {
    new: '1',
    title: t('加流量：{name}', {
      name: inst.value?.name || inst.value?.instance_no || '',
    }),
  },
}));

const today = () => fmtDate(new Date().toISOString());
/** 每日流量的柱：进 + 出；今天还没过完，淡色；最高那天和今天在柱上写数 */
const dailyBars = computed(() => {
  const u = daily.value;
  if (!u?.daily_supported || !u.daily?.length) return [];
  const now = today();
  const vals = u.daily.map(
    (d) => (Number(d.in_gb) || 0) + (Number(d.out_gb) || 0),
  );
  const max = Math.max(...vals);
  return u.daily.map((d, i) => {
    const v = vals[i]!;
    const isToday = d.date === now;
    const day = d.date.slice(5);
    return {
      dim: isToday,
      label: isToday ? t('{date} 今天', { date: day }) : day,
      tag: (v === max && v > 0) || isToday ? fmtGB(v) : '',
      title: t('{date}：进 {in}，出 {out}', {
        date: d.date,
        in: fmtGB(Number(d.in_gb) || 0),
        out: fmtGB(Number(d.out_gb) || 0),
      }),
      value: v,
    };
  });
});
const dailySum = computed(() =>
  dailyBars.value.reduce((n, b) => n + b.value, 0),
);
const dailyRange = computed(() => {
  const d = daily.value?.daily ?? [];
  return d.length > 0
    ? t('{from} 至 {to}', {
        from: d[0]!.date.slice(5),
        to: d.at(-1)!.date.slice(5),
      })
    : '';
});

/* ---------- 操作记录 ---------- */
const logs = ref<ActionLog[]>([]);
const logTotal = ref(0);

async function loadLogs() {
  try {
    const d = await listLogs(id.value, 1, 20);
    logs.value = d.list;
    logTotal.value = d.count;
  } catch {
    logs.value = [];
  }
}

/* ---------- 操作 ---------- */
const POWER_TEXT: Record<PowerAction, string> = {
  hard_reboot: '硬重启',
  hard_stop: '硬关机',
  reboot: '重启',
  start: '开机',
  stop: '关机',
};

let remoteTimer: ReturnType<typeof setTimeout> | undefined;
async function loadRemote() {
  const r = await getRemoteStatus(id.value);
  remote.value = remotePower(r);
}

async function doPower(action: PowerAction) {
  const name = inst.value?.name ?? '';
  const warn: Partial<Record<PowerAction, string>> = {
    hard_reboot: t(
      '「{name}」会立即硬重启：不等系统响应、直接断电重启，未保存的数据会丢失。只在系统卡死、普通重启没反应时使用。',
      { name },
    ),
    hard_stop: t(
      '相当于直接断电，未保存的数据会丢失。只在系统没有响应时使用。',
    ),
    reboot: t('「{name}」重启期间服务会中断，一般一分钟内恢复。', { name }),
    stop: t('「{name}」关机后服务会中断，计费不会停止。', { name }),
  };
  if (warn[action]) {
    try {
      await ElMessageBox.confirm(warn[action]!, t(POWER_TEXT[action]), {
        cancelButtonText: t('取消'),
        confirmButtonText: t(POWER_TEXT[action]),
        type: 'warning',
      });
    } catch {
      return;
    }
  }
  acting.value = action;
  try {
    await powerInstance(id.value, action);
    ElMessage.success(
      t('已发送{action}指令', { action: t(POWER_TEXT[action]) }),
    );
    // 指令是异步执行的：先按预期显示，几秒后再向上游确认一次
    if (action === 'start') remote.value = 'running';
    else if (action === 'stop' || action === 'hard_stop')
      remote.value = 'stopped';
    clearTimeout(remoteTimer);
    remoteTimer = setTimeout(() => {
      loadRemote();
      loadLogs();
    }, 4000);
  } catch {
    /* 已提示 */
  } finally {
    acting.value = '';
  }
}

async function openConsole() {
  // 先同步开窗口再填地址，否则会被浏览器当成弹窗拦掉
  const win = window.open('', '_blank');
  try {
    const url = await getConsoleUrl(id.value);
    if (url && win) win.location.href = url;
    else win?.close();
    if (!url) ElMessage.warning(t('这台实例暂时不能远程登录'));
  } catch {
    win?.close();
  }
}

async function doResetPassword() {
  menuOpen.value = false;
  try {
    await ElMessageBox.confirm(
      t('会生成一个新的系统登录密码，旧密码立即失效。'),
      t('重置密码'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('重置'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    const p = await resetPassword(id.value);
    password.value = '';
    await ElMessageBox.alert(p, t('新密码（只显示这一次，请立即保存）'), {
      confirmButtonText: t('复制并关闭'),
    }).then(() => copy(p, t('已复制新密码')));
    loadLogs();
  } catch {
    /* 取消或已提示 */
  }
}

function hardStop() {
  menuOpen.value = false;
  if (!rescuing.value) doPower('hard_stop');
}

/** 硬重启（#110 A1）：不等系统响应、直接断电重启，确认框里写明 */
function hardReboot() {
  menuOpen.value = false;
  if (!rescuing.value) doPower('hard_reboot');
}

/** 退订：立即终止、不能恢复，要输入实例名称确认。后端只终止机器、不动钱，确认框里写明不会自动退款 */
async function doTerminate() {
  menuOpen.value = false;
  const name = inst.value?.name ?? '';
  try {
    await ElMessageBox.prompt(
      t(
        '退订后「{name}」立即终止，上面的数据全部删除，不能恢复。退订不会自动退款；需要退款请先联系客服，不要先退订。确认的话，请输入实例名称 {name}',
        { name },
      ),
      t('退订实例'),
      {
        cancelButtonText: t('不退订'),
        confirmButtonText: t('退订并删除数据'),
        inputErrorMessage: t('名称不一致'),
        inputPlaceholder: name,
        inputValidator: (v) => v === name,
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await terminateInstance(id.value);
    ElMessage.success(t('已退订'));
    router.push(listPath.value);
  } catch {
    /* 已提示 */
  }
}

const autoBusy = ref(false);
async function toggleAuto() {
  if (!inst.value || autoBusy.value) return;
  const on = !inst.value.auto_renew;
  autoBusy.value = true;
  try {
    await setAutoRenew(id.value, on);
    inst.value = { ...inst.value, auto_renew: on ? 1 : 0 };
    ElMessage.success(on ? t('已开启自动续费') : t('已关闭自动续费'));
  } catch {
    /* 已提示 */
  } finally {
    autoBusy.value = false;
  }
}

/* ---------- 客户备注（#110 A2） ---------- */
/** 客户自己写的备注：最多 100 个字，留空 = 清空；不同步上游，每次改都记操作记录 */
const note = computed(() => customerNote(inst.value));
const noteBusy = ref(false);
async function editNote() {
  if (!inst.value || noteBusy.value) return;
  let value: string;
  try {
    const r = await ElMessageBox.prompt(
      t('给这台实例写个备注，方便认出它。最多 {n} 个字，留空就是清空备注。', {
        n: CUSTOMER_NOTE_MAX,
      }),
      t('编辑备注'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('保存'),
        inputPlaceholder: t('例如：生产库，别乱重启'),
        inputValidator: (v) =>
          noteLength(v ?? '') <= CUSTOMER_NOTE_MAX ||
          t('最多 {n} 个字', { n: CUSTOMER_NOTE_MAX }),
        inputValue: note.value,
      },
    );
    value = String(r.value ?? '').trim();
  } catch {
    return;
  }
  noteBusy.value = true;
  try {
    const saved = await setCustomerNote(id.value, value);
    if (inst.value) inst.value = { ...inst.value, customer_note: saved };
    ElMessage.success(saved ? t('备注已保存') : t('备注已清空'));
    loadLogs();
  } catch {
    /* 已提示 */
  } finally {
    noteBusy.value = false;
  }
}

/* ---------- 插件自定义动作（#110 A12） ---------- */
/**
 * 插件声明的、客户能用的动作（魔方云的流量包、NAT 转发……），放在「更多」菜单里。
 * 只在实例正常（status 1）时取：别的状态客户端本来也做不了。取不到就是没有。
 */
const actions = ref<ActionSpec[]>([]);
const menuActs = computed(() => menuActions(actions.value));
/** 动作键 → 名字：操作记录里插件动作（actions.<key>）按它写（#110 G1） */
const actionLabels = computed(() =>
  Object.fromEntries(actions.value.map((a) => [a.key, a.label])),
);
const runner = ref<InstanceType<typeof ActionRunner>>();
async function loadActions() {
  if (inst.value?.status !== 1) {
    actions.value = [];
    return;
  }
  try {
    actions.value = await listActions(id.value);
  } catch {
    actions.value = [];
  }
}
function runPluginAction(a: ActionSpec) {
  menuOpen.value = false;
  runner.value?.start(a);
}
/** 动作做完：刷新操作记录；动作能不能用可能变了，再取一次 */
function onActionDone() {
  loadLogs();
  loadActions();
}

/* ---------- 在线连接（#110 A9） ---------- */
/**
 * 新窗口打开上游的面板 / Web SSH（照后端接口约定 A9）：主机信息里有上游给的面板地址 panel_url 就直接开；
 * 没有再用插件的「登录面板」动作（魔方云、PVE Cloud）换一次性的免密地址（不缓存）。两样都没有不显示按钮。只开 http(s)。
 */
const panelAct = computed(() => panelAction(actions.value));
const panelUrl = computed(() => safeUrl(host.value?.panel_url));
const canPanel = computed(() => Boolean(panelAct.value || panelUrl.value));
const panelBusy = ref(false);
const BLOCKED = '浏览器拦下了新窗口，请允许本站弹出窗口后再试';
async function openPanel() {
  if (panelBusy.value) return;
  if (panelUrl.value) {
    const w = window.open(panelUrl.value, '_blank');
    if (w) w.opener = null;
    else ElMessage.warning(t(BLOCKED));
    return;
  }
  const act = panelAct.value;
  if (!act) return;
  // 先同步开窗口再填地址，否则会被浏览器当成弹窗拦掉
  const win = window.open('', '_blank');
  if (win) win.opener = null;
  panelBusy.value = true;
  let url = '';
  let failed = false;
  try {
    const r = await runAction(id.value, act.key, {});
    url = safeUrl(r.open_url);
  } catch {
    failed = true; // 请求层已经提示过了
  } finally {
    panelBusy.value = false;
  }
  loadLogs();
  if (url && win) {
    win.location.href = url;
    return;
  }
  win?.close();
  if (url) ElMessage.warning(t(BLOCKED));
  else if (!failed) ElMessage.warning(t('暂时打不开面板，请稍后再试'));
}

/* ---------- 续费价（#110 A5） ---------- */
/**
 * 包年包月的实例常显续 1 个周期的价格，用续费弹窗同一个试算接口（不弹错）。
 * 算不出来（线路停了续费、商品下架……）就不显示。
 */
const renewPrice = ref('');
let renewSeq = 0;
/** quiet：切回页签时悄悄重算，先不清空（算不出来就留着原来的） */
async function loadRenewPrice(quiet = false) {
  const mine = ++renewSeq;
  if (!quiet) renewPrice.value = '';
  const it = inst.value;
  if (!it || it.billing_type !== 1 || it.status === 0 || it.status === 4) {
    renewPrice.value = '';
    return;
  }
  try {
    const p = await previewRenew(it.id, 1);
    if (mine === renewSeq)
      renewPrice.value = renewPriceText(p, it.billing_cycle, t);
  } catch {
    /* 不显示（悄悄重算时留着原来的） */
  }
}

/* ---------- 手动刷新状态（#110 A3） ---------- */
/**
 * 状态旁边的刷新按钮：重新取实例、主机和远端电源状态（主机信息是取不到远端状态时的电源兜底）。
 * 取的过程中、以及点下去 1 秒内按钮不可点，防连点。开通中的实例刷出来已经开好：和自动轮询一样整页重新取。
 */
const refreshing = ref(false);
const REFRESH_GAP = 1000;
async function refreshState() {
  if (refreshing.value || !inst.value) return;
  refreshing.value = true;
  const started = Date.now();
  const wasPending = inst.value.status === 0;
  try {
    const [i, h, r] = await Promise.allSettled([
      getInstance(id.value),
      getHost(id.value),
      getRemoteStatus(id.value),
    ]);
    if (i.status === 'fulfilled' && i.value) {
      if (wasPending && i.value.status !== 0) {
        load();
        return;
      }
      inst.value = i.value;
    }
    if (h.status === 'fulfilled' && h.value) host.value = h.value;
    if (r.status === 'fulfilled') remote.value = remotePower(r.value);
  } finally {
    const wait = Math.max(0, REFRESH_GAP - (Date.now() - started));
    setTimeout(() => (refreshing.value = false), wait);
  }
}

/* ---------- 开通中：等它开好 ---------- */
/**
 * 刚付款的实例（status 0）上游还在开：每 10 秒看一次，最多看 3 分钟，开好了整页重新取一遍
 * （IP、系统、能做的操作这时才有）。超过 3 分钟就不再自动看，客户刷新页面即可。
 */
let pendingTimer: ReturnType<typeof setTimeout> | undefined;
let pendingTries = 0;
const PENDING_TRIES = 18;
function watchPending() {
  clearTimeout(pendingTimer);
  if (inst.value?.status !== 0 || pendingTries >= PENDING_TRIES) return;
  pendingTimer = setTimeout(async () => {
    pendingTries += 1;
    try {
      const fresh = await requestInstanceStatus();
      if (fresh !== null && fresh !== 0) {
        load();
        return;
      }
    } catch {
      /* 下一轮再看 */
    }
    watchPending();
  }, 10_000);
}
async function requestInstanceStatus() {
  const it = await getInstance(id.value);
  return it ? it.status : null;
}

/* ---------- 加载 ---------- */
async function load() {
  clearTimeout(pendingTimer);
  pendingTries = 0;
  loading.value = true;
  missing.value = false;
  tab.value = 'overview';
  visited.value = new Set(['overview']);
  password.value = '';
  remote.value = null;
  actions.value = [];
  traffic.value = null;
  daily.value = null;
  dailyAsked = false;
  try {
    inst.value = await getInstance(id.value);
  } catch {
    inst.value = null;
    missing.value = true;
    loading.value = false;
    return;
  }
  // 取回来的还是地址上这一台（没在等的时候切走）才改页签标题
  if (inst.value?.id === id.value) nameTab(inst.value.name);
  // 其余几项互不依赖，哪个失败都不影响别的
  const [h, c] = await Promise.allSettled([
    getHost(id.value),
    getCapabilities(id.value),
  ]);
  host.value = h.status === 'fulfilled' ? h.value : null;
  caps.value = c.status === 'fulfilled' ? c.value : { ...NO_CAPS };
  loading.value = false;
  watchPending();
  focusLogin();
  loadRemote();
  loadLogs();
  loadRenewPrice();
  loadActions();
  loadTraffic();
  if (caps.value.metrics_history) {
    getMetrics(id.value, 'hour')
      .then((l) => {
        hourPoints.value = l;
        points.value = l;
      })
      .catch(() => {});
  }
}

/**
 * 切回这个页签时悄悄刷新：只换实例的状态、主机信息、能力、最近操作，以及 2.6.1 加的那几样
 * （续费价、插件动作、流量；监控页签点开过的话连监控曲线和每日流量一起），
 * 页内页签、监控时间段、填了一半的东西、滚动位置都不动；取不到就留着原来的。
 */
async function refresh() {
  if (!inst.value || missing.value) return;
  try {
    const [it, h, c] = await Promise.all([
      getInstance(id.value),
      getHost(id.value).catch(() => host.value),
      getCapabilities(id.value).catch(() => caps.value),
    ]);
    if (!it) return;
    inst.value = it;
    host.value = h;
    caps.value = c;
    nameTab(it.name);
    watchPending();
    loadRemote();
    loadLogs();
    loadRenewPrice(true);
    loadActions();
    loadTraffic(true);
    loadDaily(true);
    refreshMetrics();
  } catch {
    /* 下次切回来再取 */
  }
}
/** 悄悄重取监控曲线：概览的小图（最近 1 小时）总取；监控页签点开过才取它选着的时间段 */
async function refreshMetrics() {
  if (!caps.value.metrics_history) return;
  try {
    const hourList = await getMetrics(id.value, 'hour');
    hourPoints.value = hourList;
    if (frame.value === 'hour') points.value = hourList;
    else if (visited.value.has('monitor'))
      points.value = await getMetrics(id.value, frame.value);
  } catch {
    /* 留着原来的 */
  }
}
useTabPage(refresh);
/**
 * 这一页被页签缓存到后台时（切到别的页签、按了浏览器后退）：「更多」菜单、续费 / 变配 / 过户 / 插件动作的弹窗、
 * 确认框都挂在 body 上，不收起来会盖在别的页面上
 */
onDeactivated(() => {
  menuOpen.value = false;
  renewOpen.value = false;
  changeOpen.value = false;
  transferOpen.value = false;
  runner.value?.close();
  ElMessageBox.close();
});

function closeMenu(e: MouseEvent) {
  if (!(e.target as HTMLElement).closest?.('.id-more')) menuOpen.value = false;
}

onMounted(() => {
  document.addEventListener('click', closeMenu);
  load();
});
onBeforeUnmount(() => {
  document.removeEventListener('click', closeMenu);
  clearTimeout(remoteTimer);
  clearTimeout(pendingTimer);
});
watch(id, (v, old) => {
  if (v && v !== old) load();
});
</script>

<template>
  <div v-loading="loading" class="id">
    <nav class="id-crumb">
      <RouterLink :to="listPath">{{ t(listTitle) }}</RouterLink>
      <template v-if="inst"> / {{ inst.name }}</template>
    </nav>

    <div v-if="missing" class="sc-card id-missing">
      <p>{{ t('没有找到这台实例') }}</p>
      <p class="sc-small sc-muted">
        {{ t('它可能已经退订，或者不属于当前账号。') }}
      </p>
      <RouterLink class="sc-btn" :to="listPath">
        {{ t('回到实例列表') }}
      </RouterLink>
    </div>

    <template v-else-if="inst">
      <section class="sc-card id-hero">
        <img :src="heroIcon" alt="" />
        <div class="id-title">
          <h1>
            {{ inst.name || `#${inst.id}` }}
            <span class="sc-tag" :class="`sc-tag--${state}`">{{
              t(STATE_TEXT[state])
            }}</span>
            <button
              :aria-label="t('刷新状态')"
              class="id-refresh"
              :class="{ 'is-spinning': refreshing }"
              :disabled="refreshing"
              :title="t('刷新状态')"
              type="button"
              @click="refreshState"
            >
              <svg aria-hidden="true" viewBox="0 0 24 24">
                <path d="M20 12a8 8 0 1 1-2.34-5.66" />
                <path d="M20 4v5h-5" />
              </svg>
            </button>
            <!-- 上游还没同步好（2.6.0.0）：状态旁边标「同步中」，下面的提示条写全 -->
            <span
              v-if="syncing"
              class="sc-tag sc-tag--syncing"
              :title="syncing.tip"
            >
              {{ syncing.text }}
            </span>
          </h1>
          <!-- 客户备注（#110 A2）：客户自己写，和管理员内部备注分开 -->
          <div class="id-cnote">
            <span class="sc-muted">{{ t('备注：') }}</span>
            <span
              class="id-cnote__text"
              :class="{ 'sc-muted': !note }"
              :title="note || undefined"
              >{{ note || '—' }}</span
            >
            <button
              v-if="inst.status !== 4"
              class="sc-link id-cnote__edit"
              :disabled="noteBusy"
              type="button"
              @click="editNote"
            >
              <svg aria-hidden="true" viewBox="0 0 24 24">
                <path d="M4 20h4L19 9l-4-4L4 16z" />
                <path d="m13.5 6.5 4 4" />
              </svg>
              {{ t('编辑') }}
            </button>
          </div>
          <div class="id-meta">
            <span class="sc-mono">{{ inst.instance_no }}</span>
            <OsIcon :name="host?.os_name" />
            <!-- 买的是哪条线路（第三步一期）：地域 › 可用区 › 线路；没归线路的和原来一样只写地域 -->
            <span v-if="inst.route_name">
              <RegionFlag :code="inst.region_country_code" />{{
                placeText(inst)
              }}
            </span>
            <span v-else-if="inst.domain_name">
              <RegionFlag :code="inst.region_country_code" />{{
                inst.domain_name
              }}
            </span>
          </div>
        </div>
        <span class="id-sp"></span>
        <div class="id-ops">
          <button
            v-if="caps.console"
            class="sc-btn sc-btn--pri"
            :disabled="
              !canSecret || !usable || (state !== 'running' && !rescuing)
            "
            :title="
              canSecret ? undefined : t('当前角色不能远程登录，请联系主账号')
            "
            type="button"
            @click="openConsole"
          >
            {{ t('远程登录') }}
          </button>
          <button
            v-if="canPanel"
            class="sc-btn"
            :disabled="!usable || panelBusy"
            :title="t('新窗口打开上游面板 / Web SSH')"
            type="button"
            @click="openPanel"
          >
            {{ t('在线连接') }}
            <svg aria-hidden="true" class="id-ext" viewBox="0 0 24 24">
              <path d="M14 4h6v6" />
              <path d="m20 4-9 9" />
              <path
                d="M19 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5"
              />
            </svg>
          </button>
          <template v-if="caps.power">
            <button
              class="sc-btn"
              :disabled="!usable || state !== 'off' || acting !== ''"
              :title="rescuing ? t(RESCUE_TIP) : undefined"
              type="button"
              @click="doPower('start')"
            >
              {{ t('开机') }}
            </button>
            <button
              class="sc-btn"
              :disabled="!usable || state !== 'running' || acting !== ''"
              :title="rescuing ? t(RESCUE_TIP) : undefined"
              type="button"
              @click="doPower('stop')"
            >
              {{ t('关机') }}
            </button>
            <button
              class="sc-btn"
              :disabled="!usable || state !== 'running' || acting !== ''"
              :title="rescuing ? t(RESCUE_TIP) : undefined"
              type="button"
              @click="doPower('reboot')"
            >
              {{ t('重启') }}
            </button>
          </template>
          <button
            v-if="inst.billing_type === 1 && inst.status !== 0"
            class="sc-btn"
            type="button"
            @click="renewOpen = true"
          >
            {{ t('续费') }}
          </button>
          <span class="id-more">
            <button
              aria-haspopup="true"
              :aria-expanded="menuOpen"
              class="sc-btn"
              type="button"
              @click="menuOpen = !menuOpen"
            >
              {{ t('更多') }}
            </button>
            <div v-show="menuOpen" class="id-menu" role="menu">
              <template v-if="usable && inst.billing_type === 1">
                <button
                  role="menuitem"
                  type="button"
                  @click="openChange('upgrade')"
                >
                  {{ t('升级配置') }}
                </button>
                <button
                  role="menuitem"
                  type="button"
                  @click="openChange('downgrade')"
                >
                  {{ t('降低配置') }}
                </button>
              </template>
              <button
                v-if="caps.reset_password && usable"
                role="menuitem"
                type="button"
                @click="doResetPassword"
              >
                {{ t('重置密码') }}
              </button>
              <button
                v-if="
                  featureOn('instance_transfer') &&
                  inst.status !== 4 &&
                  inst.status !== 0
                "
                role="menuitem"
                type="button"
                @click="openTransfer"
              >
                {{ t('过户') }}
              </button>
              <!-- 插件自定义动作（#110 A12）：只有接口回的、客户能用的；当前不能用的置灰、写原因 -->
              <template v-if="usable && menuActs.length > 0">
                <div class="id-menu-sep" role="separator"></div>
                <button
                  v-for="a in menuActs"
                  :key="a.key"
                  :class="{ danger: a.danger }"
                  :disabled="!a.enabled"
                  role="menuitem"
                  :title="a.hint || undefined"
                  type="button"
                  @click="runPluginAction(a)"
                >
                  {{ a.label }}
                  <small v-if="!a.enabled && a.hint">{{ a.hint }}</small>
                </button>
                <div class="id-menu-sep" role="separator"></div>
              </template>
              <button
                v-if="caps.power_hard && usable"
                class="danger"
                :disabled="rescuing"
                role="menuitem"
                type="button"
                @click="hardStop"
              >
                {{ t('硬关机') }}
                <small v-if="rescuing">{{ t(RESCUE_TIP) }}</small>
              </button>
              <button
                v-if="caps.power_hard && usable"
                class="danger"
                :disabled="rescuing"
                role="menuitem"
                type="button"
                @click="hardReboot"
              >
                {{ t('硬重启') }}
                <small>{{
                  rescuing ? t(RESCUE_TIP) : t('不等系统响应，直接断电重启')
                }}</small>
              </button>
              <button
                v-if="inst.status !== 4 && inst.status !== 0"
                class="danger"
                role="menuitem"
                type="button"
                @click="doTerminate"
              >
                {{ t('退订') }}
              </button>
            </div>
          </span>
        </div>
      </section>

      <RenewDialog v-model="renewOpen" :instance="inst" />
      <ActionRunner :id="id" ref="runner" @done="onActionDone" />
      <TransferDialog v-model="transferOpen" :instance="inst" />
      <ChangeDialog
        v-model="changeOpen"
        :instance="inst"
        :mode="changeMode"
        @done="load"
        @renew="renewOpen = true"
      />

      <p v-if="inst.status === 0" class="id-note id-note--pending">
        {{
          t(
            '这台实例还在开通，开好以后才能开关机、远程登录。一般几分钟内开好，这个页面会自己刷新。',
          )
        }}
      </p>
      <!-- 已暂停且后端给了原因（#100）：写明原因。管理员暂停、流量超额的续费也恢复不了，所以不再说「续费后才能…」 -->
      <p v-else-if="whySuspended" class="id-note">
        <b>{{ t('已暂停：') }}</b
        ><span class="id-note__reason">{{ whySuspended }}</span>
        <span class="id-note__more">{{
          t('暂停期间不能开关机和远程登录。')
        }}</span>
      </p>
      <p v-else-if="!usable" class="id-note">
        {{
          t('这台实例{state}，续费后才能开关机和远程登录。', {
            state: t(STATE_TEXT[state]).toLowerCase(),
          })
        }}
      </p>
      <!-- 救援中（#110 B2）：写明为什么开关机、重装都不能点，退出救援在「系统」页签 -->
      <p v-if="rescuing" class="id-note id-note--rescue">
        <b>{{ t(RESCUE_TIP) }}{{ t('：') }}</b
        >{{
          t(
            '实例正在救援系统里，开机、关机、重启、硬关机、硬重启、重装系统都先停用；远程登录照常。',
          )
        }}
        <button
          v-if="caps.rescue"
          class="sc-link"
          type="button"
          @click="tab = 'system'"
        >
          {{ t('去「系统」退出救援') }}
        </button>
      </p>
      <!-- 同步中：本地已经恢复 / 已按新配置计费，上游还在同步。和上面几条不互斥（变配可能发生在任何状态） -->
      <p v-if="syncing" class="id-note id-note--pending id-note--sync">
        {{ syncing.tip }}{{ t('。') }}
        <span v-if="syncing.since" class="id-note__since">
          {{ t('（{time} 开始同步）', { time: syncing.since }) }}
        </span>
      </p>

      <section class="id-facts">
        <div class="sc-card id-fact">
          <div class="k">{{ t('公网 IP') }}</div>
          <div class="v">
            <template v-if="host?.main_ip">
              <span class="sc-mono id-ip">{{ host.main_ip }}</span>
              <button
                class="sc-link sc-small"
                type="button"
                @click="copy(host.main_ip, t('已复制 IP'))"
              >
                {{ t('复制') }}
              </button>
            </template>
            <span v-else class="sc-muted">{{ t('未分配') }}</span>
          </div>
          <div class="s">
            {{
              host?.extra_ips?.length
                ? t('另有 {n} 个附加 IP', { n: host.extra_ips.length })
                : t('没有附加 IP')
            }}
          </div>
        </div>
        <div class="sc-card id-fact">
          <div class="k">{{ t('配置') }}</div>
          <div class="v">{{ spec || inst.product_name }}</div>
          <div class="s">{{ specMore || (spec ? inst.product_name : '') }}</div>
          <!-- 一项一段：段里不折开（「附加 IP 2 个」不会拆成两行），只在段与段之间换行 -->
          <div v-if="extrasItems.length > 0" class="s id-extras">
            <span v-for="x in extrasItems" :key="x">{{ x }}</span>
          </div>
        </div>
        <div class="sc-card id-fact">
          <div class="k">{{ t('到期') }}</div>
          <div class="v">
            {{ fmtDate(inst.expire_at) || t('长期有效') }}
            <span v-if="hint" class="sc-hint" :class="`sc-hint--${hint.kind}`">
              {{ hint.text }}
            </span>
          </div>
          <div v-if="inst.expire_at" class="s id-auto">
            {{ t('自动续费') }}
            <button
              :aria-label="t('自动续费')"
              :aria-checked="Boolean(inst.auto_renew)"
              class="id-switch"
              :class="{ on: inst.auto_renew }"
              :disabled="autoBusy"
              role="switch"
              type="button"
              @click="toggleAuto"
            ></button>
            {{ inst.auto_renew ? t('到期前从余额扣款') : t('未开启') }}
          </div>
          <div v-if="renewPrice" class="s id-renew-price">
            {{ t('续费价 {price}', { price: renewPrice }) }}
          </div>
        </div>
        <div class="sc-card id-fact">
          <div class="k">{{ t('开通时间') }}</div>
          <div class="v">{{ fmtDate(inst.start_at || inst.created_at) }}</div>
          <div class="s">{{ billingText() }}</div>
        </div>
      </section>

      <section class="sc-card">
        <div class="id-tabs" role="tablist">
          <button
            v-for="tb in TABS"
            :key="tb.key"
            :aria-selected="tab === tb.key"
            :class="{ on: tab === tb.key }"
            role="tab"
            type="button"
            @click="tab = tb.key"
          >
            {{ t(tb.text) }}
          </button>
        </div>

        <!-- 概览 -->
        <div v-show="tab === 'overview'" class="id-pane">
          <div class="id-cols">
            <div>
              <div
                v-if="host && (host.main_ip || host.username)"
                ref="loginBlk"
                class="id-blk"
                :class="{ 'id-blk--hl': loginHl }"
              >
                <h3>{{ t('登录信息') }}</h3>
                <div class="id-kvs">
                  <div class="id-kv">
                    <span>{{ t('用户名') }}</span>
                    <span class="sc-mono">{{ host.username || 'root' }}</span>
                  </div>
                  <div class="id-kv">
                    <span>{{ t('端口') }}</span
                    ><span class="sc-mono">{{ host.port || 22 }}</span>
                  </div>
                  <div class="id-kv">
                    <span>{{ t('密码') }}</span>
                    <span
                      v-if="host.has_password && !canSecret"
                      class="sc-muted"
                    >
                      {{ t('当前角色不能查看密码，请联系主账号') }}
                    </span>
                    <span v-else-if="host.has_password || password">
                      <span class="sc-mono">{{
                        password || '••••••••••'
                      }}</span>
                      <button
                        class="sc-link sc-small"
                        :disabled="pwdLoading"
                        type="button"
                        @click="togglePassword"
                      >
                        {{ password ? t('隐藏') : t('显示') }}
                      </button>
                      <button
                        class="sc-link sc-small"
                        type="button"
                        @click="copyPassword"
                      >
                        {{ t('复制') }}
                      </button>
                    </span>
                    <span v-else class="sc-muted">
                      {{ t('上游没有提供')
                      }}<template v-if="caps.reset_password">{{
                        t('，可在「更多」里重置')
                      }}</template>
                    </span>
                  </div>
                  <div v-if="sshCmd" class="id-kv">
                    <span>{{ t('连接命令') }}</span>
                    <span>
                      <span class="sc-mono">{{ sshCmd }}</span>
                      <button
                        class="sc-link sc-small"
                        type="button"
                        @click="copy(sshCmd, t('已复制连接命令'))"
                      >
                        {{ t('复制') }}
                      </button>
                    </span>
                  </div>
                </div>
              </div>

              <div class="id-blk">
                <h3>{{ t('配置与计费') }}</h3>
                <div class="id-kvs">
                  <div class="id-kv">
                    <span>{{ t('商品') }}</span
                    ><span>{{ inst.product_name || '—' }}</span>
                  </div>
                  <div class="id-kv">
                    <span>{{ t('计费方式') }}</span>
                    <span>{{ billingText(t('未知')) }}</span>
                  </div>
                  <!-- 有地域就写（#110 S1，没归线路的也写）；有线路时另起一行写线路 -->
                  <template v-if="inst.route_name || inst.region_name">
                    <div class="id-kv">
                      <span>{{ t('地域') }}</span>
                      <span>
                        <RegionFlag :code="inst.region_country_code" />{{
                          placeText({
                            domain_name: inst.domain_name,
                            region_name: inst.region_name,
                          }) || '—'
                        }}
                      </span>
                    </div>
                    <div v-if="inst.route_name" class="id-kv">
                      <span>{{ t('线路') }}</span
                      ><span>{{ inst.route_name }}</span>
                    </div>
                  </template>
                  <div class="id-kv">
                    <span>{{ t('规格') }}</span
                    ><span>{{ spec || t('见商品') }}</span>
                  </div>
                  <div class="id-kv">
                    <span>{{ t('系统') }}</span>
                    <span>
                      <OsIcon :name="host?.os_name" />
                      <template v-if="!host?.os_name">{{ t('未知') }}</template>
                    </span>
                  </div>
                  <div class="id-kv">
                    <span>{{ t('开通时间') }}</span>
                    <span>{{
                      fmtDate(inst.start_at || inst.created_at, true)
                    }}</span>
                  </div>
                  <div class="id-kv">
                    <span>{{ t('到期时间') }}</span>
                    <span>{{
                      fmtDate(inst.expire_at, true) || t('长期有效')
                    }}</span>
                  </div>
                  <div v-for="e in extras" :key="e.key" class="id-kv">
                    <span>{{ e.label }}</span
                    ><span>{{ e.text }}</span>
                  </div>
                  <div v-if="renewPrice" class="id-kv">
                    <span>{{ t('续费价格') }}</span
                    ><span>{{ renewPrice }}</span>
                  </div>
                </div>
              </div>
            </div>

            <div>
              <div v-if="caps.metrics_history" class="id-blk">
                <h3>
                  {{ t('当前负载') }}
                  <span>
                    {{ t('最近 1 小时，')
                    }}<button
                      class="sc-link"
                      type="button"
                      @click="tab = 'monitor'"
                    >
                      {{ t('看监控') }}
                    </button>
                  </span>
                </h3>
                <div class="id-meter">
                  <div class="t">
                    <span>CPU</span><b>{{ fix(last(hour.cpu) ?? 0, 0) }}%</b>
                  </div>
                  <div class="c">
                    <LineChart
                      :digits="0"
                      :labels="hour.times"
                      :max="100"
                      unit="%"
                      :values="hour.cpu"
                    />
                  </div>
                </div>
                <div class="id-meter">
                  <div class="t">
                    <span>{{ t('内存') }}</span>
                    <b
                      >{{ fix(last(hour.mem) ?? 0) }} /
                      {{ fix(hour.memTotal) }} GB</b
                    >
                  </div>
                  <div class="c">
                    <LineChart
                      :labels="hour.times"
                      :max="hour.memTotal"
                      unit="GB"
                      :values="hour.mem"
                    />
                  </div>
                </div>
                <div class="id-meter">
                  <div class="t">
                    <span>{{ t('出网带宽') }}</span
                    ><b>{{ fix(last(hour.netOut) ?? 0) }} Mbps</b>
                  </div>
                  <div class="c">
                    <LineChart
                      :labels="hour.times"
                      unit="Mbps"
                      :values="hour.netOut"
                    />
                  </div>
                </div>
              </div>

              <!-- 流量（#110 B5）：已用 / 剩余 + 进度条；只有额度时只写额度 -->
              <div v-if="tv" class="id-blk id-traffic">
                <h3>
                  {{ t('流量') }}
                  <span v-if="tv.used !== null && tv.quota > 0">
                    {{ t('本周期额度 {v}', { v: fmtGB(tv.quota) }) }}
                  </span>
                </h3>
                <div class="id-traffic__body">
                  <div class="id-traffic__nums">
                    <div v-if="tv.used !== null">
                      <span>{{ t('已用') }}</span
                      ><b>{{ fmtGB(tv.used) }}</b>
                    </div>
                    <div v-if="tv.remaining !== null">
                      <span>{{ t('剩余') }}</span
                      ><b>{{ fmtGB(tv.remaining) }}</b>
                    </div>
                    <div v-if="tv.used === null">
                      <span>{{ t('本周期额度') }}</span
                      ><b>{{ fmtGB(tv.quota) }}</b>
                    </div>
                  </div>
                  <template v-if="tv.percent !== null">
                    <div
                      :aria-valuenow="Math.round(tv.percent)"
                      :aria-label="t('流量已用')"
                      aria-valuemax="100"
                      aria-valuemin="0"
                      class="id-traffic__bar"
                      role="progressbar"
                    >
                      <i
                        :class="{ warn: tv.warn }"
                        :style="{ width: `${Math.min(100, tv.percent)}%` }"
                      ></i>
                    </div>
                    <div class="id-traffic__meta">
                      {{ t('已用 {v}%', { v: Number(fix(tv.percent)) }) }}
                      <template
                        v-if="traffic?.daily_supported && caps.metrics_history"
                      >
                        · {{ `${t('按天明细见')} `
                        }}<button
                          class="sc-link"
                          type="button"
                          @click="tab = 'monitor'"
                        >
                          {{ t('「监控」') }}
                        </button>
                      </template>
                    </div>
                    <!-- 一句话拆成「前半句 + 提工单」：有「我的工单」菜单时后半截是链接 -->
                    <p v-if="tv.warn" class="id-traffic__warn">
                      {{ t('流量快用完了，需要加流量请')
                      }}<RouterLink
                        v-if="ticketsOn"
                        class="sc-link"
                        :to="ticketTo"
                        >{{ t('提工单') }}</RouterLink
                      ><template v-else>{{ t('提工单') }}</template>
                    </p>
                  </template>
                </div>
              </div>

              <div class="id-blk">
                <h3>
                  {{ t('最近操作') }}
                  <span>
                    <button class="sc-link" type="button" @click="tab = 'logs'">
                      {{ t('全部') }}
                    </button>
                  </span>
                </h3>
                <ul v-if="logs.length > 0" class="id-feed">
                  <li v-for="l in logs.slice(0, 4)" :key="l.id">
                    <time>{{ fmtDate(l.created_at, true).slice(5) }}</time>
                    <span>{{
                      actionText(l.action, actionLabels, l.params, t)
                    }}</span>
                    <span :class="l.result === 'ok' ? 'ok' : 'fail'">
                      {{ l.result === 'ok' ? t('成功') : t('失败') }}
                    </span>
                  </li>
                </ul>
                <p v-else class="id-none">{{ t('还没有操作记录。') }}</p>
              </div>
            </div>
          </div>
        </div>

        <!-- 监控 -->
        <div v-show="tab === 'monitor'" class="id-pane">
          <div class="id-range">
            <button
              v-for="f in FRAMES"
              :key="f.key"
              :class="{ on: frame === f.key }"
              type="button"
              @click="frame = f.key"
            >
              {{ t(f.text) }}
            </button>
          </div>
          <div class="id-charts">
            <div class="id-chart">
              <h3>
                {{ t('CPU 使用率') }}
                <span>{{
                  t('峰值 {v}', { v: `${fix(peak(mon.cpu), 0)}%` })
                }}</span>
              </h3>
              <div class="c">
                <LineChart
                  :digits="0"
                  :labels="mon.times"
                  :max="100"
                  unit="%"
                  :values="mon.cpu"
                />
              </div>
            </div>
            <div class="id-chart">
              <h3>
                {{ t('内存使用') }}
                <span>{{
                  t('峰值 {v}', { v: `${fix(peak(mon.mem))} GB` })
                }}</span>
              </h3>
              <div class="c">
                <LineChart
                  :labels="mon.times"
                  :max="mon.memTotal"
                  unit="GB"
                  :values="mon.mem"
                />
              </div>
            </div>
            <!-- 硬盘 IO 读 / 写（#110 A6）、网卡出 / 入两条线（#110 A7）：两两并排四张图 -->
            <div class="id-chart">
              <h3>
                {{ t('硬盘 IO') }}
                <span>
                  {{
                    t('读峰值 {read} MB/s，写峰值 {write} MB/s', {
                      read: fix(peak(mon.diskRead)),
                      write: fix(peak(mon.diskWrite)),
                    })
                  }}
                </span>
              </h3>
              <div class="id-legend">
                <span><i></i>{{ t('读') }}</span
                ><span><i class="b"></i>{{ t('写') }}</span>
              </div>
              <div class="c">
                <LineChart
                  :labels="mon.times"
                  :name="t('读')"
                  :name2="t('写')"
                  unit="MB/s"
                  :values="mon.diskRead"
                  :values2="mon.diskWrite"
                />
              </div>
            </div>
            <div class="id-chart">
              <h3>
                {{ t('网卡带宽') }}
                <span>
                  {{
                    t('出峰值 {out} Mbps，进峰值 {in} Mbps', {
                      in: fix(peak(mon.netIn)),
                      out: fix(peak(mon.netOut)),
                    })
                  }}
                </span>
              </h3>
              <div class="id-legend">
                <span><i></i>{{ t('出网') }}</span
                ><span><i class="b"></i>{{ t('入网') }}</span>
              </div>
              <div class="c">
                <LineChart
                  :labels="mon.times"
                  :name="t('出网')"
                  :name2="t('入网')"
                  unit="Mbps"
                  :values="mon.netOut"
                  :values2="mon.netIn"
                />
              </div>
            </div>
            <!-- 每日流量（#110 B5）：线路有按天数据才画 -->
            <div v-if="dailyBars.length > 0" class="id-chart id-chart--wide">
              <h3>
                {{ t('每日流量') }}
                <span>
                  {{
                    (daily?.quota_gb ?? 0) > 0
                      ? t('{range}，合计 {sum} / 额度 {quota}', {
                          quota: fmtGB(daily!.quota_gb),
                          range: dailyRange,
                          sum: fmtGB(dailySum),
                        })
                      : t('{range}，合计 {sum}', {
                          range: dailyRange,
                          sum: fmtGB(dailySum),
                        })
                  }}
                </span>
              </h3>
              <div class="c c--bars">
                <BarChart :items="dailyBars" unit="GB" />
              </div>
            </div>
          </div>
        </div>

        <!-- 操作记录 -->
        <div v-show="tab === 'logs'" class="id-pane id-pane--flush">
          <div v-if="logs.length > 0" class="id-scroll">
            <table class="sc-table sc-cards">
              <thead>
                <tr>
                  <th>{{ t('时间') }}</th>
                  <th>{{ t('操作') }}</th>
                  <th>{{ t('结果') }}</th>
                  <th>{{ t('操作人') }}</th>
                  <th>{{ t('来源 IP') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="l in logs" :key="l.id">
                  <td :data-label="t('时间')">
                    <span>{{ fmtDate(l.created_at, true) }}</span>
                  </td>
                  <td class="c-main">
                    {{ actionText(l.action, actionLabels, l.params, t) }}
                    <div
                      v-if="l.result !== 'ok' && l.error"
                      class="sc-small sc-muted"
                    >
                      {{ l.error }}
                    </div>
                  </td>
                  <td class="c-state">
                    <span
                      class="sc-hint"
                      :class="
                        l.result === 'ok' ? 'sc-hint--auto' : 'sc-hint--expired'
                      "
                    >
                      {{ l.result === 'ok' ? t('成功') : t('失败') }}
                    </span>
                  </td>
                  <td :data-label="t('操作人')">
                    <!--
                      和产品线操作记录页同一套写法：客户自己做的、没记名字的写「本账号」，不写「系统」。
                      不传用户 ID：跨实例那个接口不给 ID，那边写的是「本账号」，这里传了就成「用户 #1」，两页又不一样
                    -->
                    <span>{{
                      actorOf({ name: l.actor_name, type: l.actor_type })
                    }}</span>
                  </td>
                  <td class="sc-mono" :data-label="t('来源 IP')">
                    <span>{{ l.ip || '—' }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="id-none">{{ t('还没有操作记录。') }}</p>
          <p v-if="logTotal > logs.length" class="id-none sc-small">
            {{
              t('只显示最近 {n} 条，共 {total} 条。', {
                n: logs.length,
                total: logTotal,
              })
            }}
            <RouterLink
              class="sc-link"
              :to="`${base}/activities?instance=${inst.id}`"
            >
              {{ t('查看全部') }}
            </RouterLink>
          </p>
        </div>

        <div v-if="visited.has('snap')" v-show="tab === 'snap'" class="id-pane">
          <SnapTab
            :id="id"
            :caps="caps"
            :name="inst.name"
            @changed="onTabChanged"
          />
        </div>
        <div v-if="visited.has('ssl')" v-show="tab === 'ssl'" class="id-pane">
          <SslTab :id="id" :name="inst.name" @changed="onTabChanged" />
        </div>
        <div v-if="visited.has('net')" v-show="tab === 'net'" class="id-pane">
          <NetTab :id="id" :caps="caps" @changed="onTabChanged" />
        </div>
        <div
          v-if="visited.has('system')"
          v-show="tab === 'system'"
          class="id-pane"
        >
          <SystemTab
            :id="id"
            :caps="caps"
            :name="inst.name"
            :os-name="host?.os_name"
            :rescuing="rescuing"
            @changed="onTabChanged"
          />
        </div>

        <div
          v-if="visited.has('bill')"
          v-show="tab === 'bill'"
          class="id-pane id-pane--flush"
        >
          <BillTab :id="id" />
        </div>

        <!-- 还没迁过来的页签 -->
        <div v-if="PENDING[tab]" class="id-pane id-pending">
          <p>{{ t('这个页签还在迁移') }}</p>
          <p class="sc-small sc-muted">
            {{
              t('{what}，暂时还不能在这里操作。', {
                what: t(PENDING[tab] ?? ''),
              })
            }}
          </p>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
/*
 * 2026-12 样稿：照小诺（Ant Design）的详情页——面包屑、白卡片无边框、要点放在浅灰统计块里、
 * 线条页签、带边框的描述列表（左边浅灰标签格）、提示条是 Ant Design 的 Alert。
 */
.id {
  min-height: 240px;
  padding: 12px;
  font-size: 14px;
}

.id-crumb {
  padding: 0 4px;
  margin-bottom: 12px;
  font-size: 14px;
  line-height: 22px;
  color: rgb(0 0 0 / 88%);
}

.id-crumb a {
  color: rgb(0 0 0 / 45%);
  transition: color 0.2s;
}

.id-crumb a:hover {
  color: rgb(0 0 0 / 88%);
}

.id-missing {
  padding: 48px 16px;
  text-align: center;
}

.id-missing .sc-btn {
  margin-top: 14px;
}

/* 头部 */
.id-hero {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 24px;
  margin-bottom: 12px;
}

.id-hero > img {
  flex: none;
  width: 56px;
  height: 56px;
  padding: 6px;
  object-fit: contain;
  background: #e6f4ff;
  border-radius: 2px;
}

.id-title {
  min-width: 0;
}

.id-title h1 {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  font-size: 20px;
  font-weight: 600;
  line-height: 1.4;
  overflow-wrap: break-word;
}

/* 状态旁的刷新按钮（#110 A3） */
.id-refresh {
  display: inline-grid;
  place-items: center;
  width: 26px;
  height: 26px;
  padding: 0;
  color: rgb(0 0 0 / 45%);
  cursor: pointer;
  background: #fff;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
  transition:
    color 0.2s,
    border-color 0.2s;
}

.id-refresh:hover {
  color: hsl(var(--primary) / 80%);
  border-color: hsl(var(--primary) / 80%);
}

.id-refresh:disabled {
  cursor: wait;
}

.id-refresh svg {
  width: 14px;
  height: 14px;
  fill: none;
  stroke: currentcolor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.id-refresh.is-spinning svg {
  animation: id-spin 0.8s linear infinite;
}

@keyframes id-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (prefers-reduced-motion: reduce) {
  .id-refresh.is-spinning svg {
    animation: none;
  }
}

/* 客户备注（#110 A2）：长的截断成一行，鼠标停上去看全文 */
.id-cnote {
  display: flex;
  gap: 4px;
  align-items: center;
  min-width: 0;
  margin-top: 2px;
  font-size: 13px;
}

.id-cnote__text {
  max-width: 420px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.id-cnote__edit {
  display: inline-flex;
  gap: 3px;
  align-items: center;
  margin-left: 6px;
  font-size: 13px;
}

.id-cnote__edit svg {
  width: 13px;
  height: 13px;
  fill: none;
  stroke: currentcolor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.id-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  margin-top: 4px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.id-sp {
  flex: 1;
}

.id-ops {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
}

/* 「在线连接」后面的外链小图标（#110 A9） */
.id-ext {
  width: 13px;
  height: 13px;
  fill: none;
  stroke: currentcolor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.id-more {
  position: relative;
}

/* 「更多」下拉：Ant Design 的下拉菜单（无边框、柔和阴影） */
.id-menu {
  position: absolute;
  top: 36px;
  right: 0;
  z-index: 20;
  min-width: 150px;
  padding: 4px;
  background: #fff;
  border-radius: 4px;
  box-shadow:
    0 6px 16px 0 rgb(0 0 0 / 8%),
    0 3px 6px -4px rgb(0 0 0 / 12%),
    0 9px 28px 8px rgb(0 0 0 / 5%);
}

.id-menu button {
  display: block;
  width: 100%;
  padding: 5px 12px;
  line-height: 22px;
  color: rgb(0 0 0 / 88%);
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 2px;
}

.id-menu button:hover {
  background: rgb(0 0 0 / 4%);
}

.id-menu button.danger {
  color: #ff4d4f;
}

.id-menu button.danger:hover {
  color: #fff;
  background: #ff4d4f;
}

/* 当前不能用的（救援中的硬关机、插件说不可用的动作）：置灰，鼠标移上去不变色 */
.id-menu button:disabled {
  color: rgb(0 0 0 / 25%);
  cursor: not-allowed;
}

.id-menu button:disabled:hover,
.id-menu button.danger:disabled:hover {
  color: rgb(0 0 0 / 25%);
  background: none;
}

/* 插件动作上下的分隔线（Ant Design 下拉菜单的分隔线） */
.id-menu-sep {
  height: 1px;
  margin: 4px 0;
  background: #f0f0f0;
}

.id-menu-sep:first-child {
  display: none;
}

/* 菜单项下面的小字说明（硬重启是干什么的、为什么现在不能点） */
.id-menu button small {
  display: block;
  font-size: 12px;
  line-height: 18px;
  color: rgb(0 0 0 / 45%);
}

.id-menu button.danger:not(:disabled):hover small {
  color: rgb(255 255 255 / 85%);
}

.id-menu button:disabled small {
  color: rgb(0 0 0 / 25%);
}

/* 提示条：Ant Design 的警告 Alert（浅黄底、黄边、深色字） */
.id-note {
  padding: 8px 15px;
  margin-bottom: 12px;
  font-size: 14px;
  line-height: 22px;
  color: rgb(0 0 0 / 88%);
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: 2px;
}

/* 暂停原因：管理员填的说明可能分了行，照原样分行 */
.id-note__reason {
  white-space: pre-line;
}

.id-note__more {
  display: block;
  margin-top: 2px;
  opacity: 0.85;
}

.id-blk--hl {
  border-radius: 2px;
  box-shadow: 0 0 0 2px hsl(var(--primary) / 45%);
  transition: box-shadow 0.3s;
}

/* 救援中：紫色的 Alert（和「救援中」状态标签一个色），同样是浅底 + 细边 + 深色字 */
.id-note--rescue {
  background: #f9f0ff;
  border-color: #d3adf7;
}

.id-note--rescue b {
  color: #531dab;
}

.id-note--rescue .sc-link {
  margin-left: 6px;
}

/* 开通中 / 同步中：信息 Alert（浅主色底、主色边） */
.id-note--pending {
  color: rgb(0 0 0 / 88%);
  background: hsl(var(--primary) / 6%);
  border-color: hsl(var(--primary) / 30%);
}

.id-note__since {
  opacity: 0.8;
}

/* 四个要点：一张白卡片里排四个浅灰统计块（和总览的待办一个样子） */
.id-facts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  padding: 24px;
  margin-bottom: 12px;
  background: #fff;
  border-radius: 2px;
}

/* 四个要点块不带底色，直接坐在白卡片上（主人第二轮意见：跟总览的统计块一致） */
.id-facts .id-fact {
  padding: 8px 12px;
  background: transparent;
}

.id-fact .k {
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.id-fact .s {
  min-height: 20px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.id-fact .v {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin: 2px 0;
  font-size: 20px;
  font-weight: 600;
  line-height: 1.5;
}

.id-fact .v .sc-hint,
.id-fact .v .sc-link {
  font-weight: 400;
}

/* 配置卡副行（#110 A4 / S3）：一项一段，段里不折开；段与段之间用「 · 」隔开 */
.id-extras {
  display: flex;
  flex-wrap: wrap;
  column-gap: 0.35em;
}

.id-extras span {
  white-space: nowrap;
}

.id-extras span:not(:last-child)::after {
  margin-left: 0.35em;
  content: '·';
}

/* 剩余天数离到期还早时（#110 A5）：主色的带边框小标签，和另外三种（红 / 绿 / 橙）一个做法 */
.id .sc-hint.sc-hint--left {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 6%);
  border-color: hsl(var(--primary) / 30%);
}

.id-ip {
  font-size: 16px;
}

.id-auto {
  display: flex;
  gap: 8px;
  align-items: center;
}

/* 开关：Ant Design 的小号开关（28×16） */
.id-switch {
  position: relative;
  flex: none;
  width: 28px;
  height: 16px;
  padding: 0;
  cursor: pointer;
  background: rgb(0 0 0 / 25%);
  border: 0;
  border-radius: 8px;
  transition: background 0.2s;
}

.id-switch::after {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 12px;
  height: 12px;
  content: '';
  background: #fff;
  border-radius: 50%;
  box-shadow: 0 2px 4px 0 rgb(0 35 11 / 20%);
  transition: left 0.2s;
}

.id-switch.on {
  background: hsl(var(--primary));
}

.id-switch.on::after {
  left: 14px;
}

.id-switch:disabled {
  cursor: wait;
  opacity: 0.6;
}

/* 页签：Ant Design 的线条页签（字不加粗、间距 32px、下面 2px 主色条） */
.id-tabs {
  display: flex;
  gap: 32px;
  padding: 0 24px;
  overflow: auto hidden;
  border-bottom: 1px solid #f0f0f0;
}

.id-tabs button {
  padding: 12px 0;
  margin-bottom: -1px;
  color: rgb(0 0 0 / 88%);
  white-space: nowrap;
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
  transition: color 0.2s;
}

.id-tabs button:hover {
  color: hsl(var(--primary) / 80%);
}

.id-tabs button.on {
  color: hsl(var(--primary));
  text-shadow: 0 0 0.25px currentcolor;
  border-bottom-color: hsl(var(--primary));
}

.id-pane {
  padding: 24px;
}

.id-pane--flush {
  padding: 0;
}

.id-cols {
  display: grid;
  grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr);
  gap: 24px;
}

/* 页签里的小块：标题行在上（16px 加粗），下面是内容 */
.id-blk {
  margin-bottom: 24px;
}

.id-blk:last-child {
  margin-bottom: 0;
}

.id-blk > h3 {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.id-blk > h3 span {
  font-size: 14px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

/* 描述列表：Ant Design 带边框的样子，左边浅灰标签格，两组并排 */
.id-kvs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  overflow: hidden;
  border: 1px solid #f0f0f0;
  border-radius: 2px;
}

.id-kv {
  display: grid;
  grid-template-columns: 112px 1fr;
  align-items: stretch;
  margin: 0 -1px -1px 0;
  font-size: 14px;
  border-right: 1px solid #f0f0f0;
  border-bottom: 1px solid #f0f0f0;
}

.id-kv > span:first-child {
  display: flex;
  align-items: center;
  padding: 12px 16px;
  color: rgb(0 0 0 / 88%);
  background: #fafafa;
  border-right: 1px solid #f0f0f0;
}

.id-kv > span:last-child {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  min-width: 0;
  padding: 12px 16px;
  overflow-wrap: anywhere;
}

/* 负载、最近操作：带边框的小卡片 */
.id-meter {
  padding: 12px 16px;
  border: 1px solid #f0f0f0;
  border-bottom: 0;
}

.id-meter:first-of-type {
  border-radius: 2px 2px 0 0;
}

.id-meter:last-child {
  border-bottom: 1px solid #f0f0f0;
  border-radius: 0 0 2px 2px;
}

.id-meter .t {
  display: flex;
  justify-content: space-between;
  font-size: 14px;
}

.id-meter .t b {
  font-weight: 600;
}

.id-meter .c {
  height: 44px;
  margin-top: 6px;
}

/* 最近操作：时间线（空心圆点加竖线），成功绿点、失败红点 */
.id-feed {
  padding: 4px 0 0;
  margin: 0;
  list-style: none;
}

.id-feed li {
  position: relative;
  display: flex;
  gap: 12px;
  padding: 0 0 16px 24px;
  font-size: 14px;
  line-height: 22px;
}

.id-feed li::before {
  position: absolute;
  top: 6px;
  left: 0;
  box-sizing: border-box;
  width: 10px;
  height: 10px;
  content: '';
  background: #fff;
  border: 2px solid #52c41a;
  border-radius: 50%;
}

.id-feed li:has(.fail)::before {
  border-color: #ff4d4f;
}

.id-feed li::after {
  position: absolute;
  top: 18px;
  bottom: 2px;
  left: 4px;
  content: '';
  border-left: 2px solid #f0f0f0;
}

.id-feed li:last-child::after {
  display: none;
}

.id-feed time {
  min-width: 82px;
  font-size: 14px;
  line-height: 22px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.id-feed .ok,
.id-feed .fail {
  margin-left: auto;
}

.id-feed .ok {
  color: #389e0d;
}

.id-feed .fail {
  color: #cf1322;
}

.id-none {
  padding: 20px 24px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.id-blk .id-none {
  padding: 8px 0;
}

/* 监控：时间段是一组连在一起的按钮（Ant Design 的单选按钮组） */
.id-range {
  display: flex;
  margin-bottom: 16px;
}

.id-range button {
  position: relative;
  height: 32px;
  padding: 0 15px;
  margin-left: -1px;
  font-size: 14px;
  cursor: pointer;
  background: #fff;
  border: 1px solid #d9d9d9;
  border-radius: 0;
}

.id-range button:first-child {
  margin-left: 0;
  border-radius: 2px 0 0 2px;
}

.id-range button:last-child {
  border-radius: 0 2px 2px 0;
}

.id-range button:hover {
  color: hsl(var(--primary));
}

.id-range button.on {
  z-index: 1;
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.id-charts {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.id-chart {
  padding: 16px;
  border: 1px solid #f0f0f0;
  border-radius: 2px;
}

.id-chart h3 {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  justify-content: space-between;
  font-size: 14px;
  font-weight: 600;
}

.id-chart h3 span {
  font-size: 13px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.id-chart .c {
  height: 150px;
  margin-top: 8px;
}

/* 每日流量（#110 B5）：占满一行 */
.id-chart--wide {
  grid-column: 1 / -1;
}

.id-chart .c--bars {
  height: 220px;
}

/* 概览的流量块（#110 B5） */
.id-traffic__body {
  padding: 12px 16px 14px;
  border: 1px solid #f0f0f0;
  border-radius: 2px;
}

.id-traffic__nums {
  display: flex;
  gap: 32px;
}

.id-traffic__nums span {
  display: block;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.id-traffic__nums b {
  font-size: 20px;
  font-weight: 600;
}

.id-traffic__bar {
  height: 8px;
  margin-top: 12px;
  overflow: hidden;
  background: rgb(0 0 0 / 6%);
  border-radius: 100px;
}

.id-traffic__bar i {
  display: block;
  height: 100%;
  background: hsl(var(--primary));
  border-radius: 100px;
}

.id-traffic__bar i.warn {
  background: #faad14;
}

.id-traffic__meta {
  margin-top: 8px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.id-traffic__meta .sc-link {
  font-size: 13px;
}

/* 流量快用完：Ant Design 的警告 Alert */
.id-traffic__warn {
  padding: 8px 12px;
  margin-top: 10px;
  font-size: 14px;
  line-height: 22px;
  color: rgb(0 0 0 / 88%);
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: 2px;
}

/* 两条线的图例：颜色和 line-chart.vue 的 .lc-line / .lc-line2 一致 */
.id-legend {
  display: flex;
  gap: 14px;
  margin-top: 4px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.id-legend span {
  display: inline-flex;
  gap: 5px;
  align-items: center;
}

.id-legend i {
  width: 12px;
  height: 2px;
  background: hsl(var(--primary));
}

.id-legend i.b {
  background: #d6336c;
}

.id-scroll {
  overflow-x: auto;
}

.id-pending {
  padding: 48px 16px;
  text-align: center;
}

/* 英文标签比中文长（Extra IP quota、Renewal price）：标签格放宽 */
:global(html[lang^='en']) .id-kv {
  grid-template-columns: 152px 1fr;
}

@media (width <= 1100px) {
  .id-facts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  /* minmax(0, 1fr) 而不是 1fr：1fr 的下限是内容宽，柱状图会把这一列撑得比屏幕宽，右边被切 */
  .id-cols,
  .id-charts,
  .id-kvs {
    grid-template-columns: minmax(0, 1fr);
  }

  .id-hero {
    flex-wrap: wrap;
  }

  .id-ops {
    justify-content: flex-start;
    width: 100%;
  }
}

@media (width <= 640px) {
  .id {
    padding: 8px;
  }

  /* 操作记录在手机上拆成一条一张卡（公共的 sc-cards），外面这层不再左右滑 */
  .id-scroll:has(> .sc-cards) {
    overflow-x: visible;
  }

  .id-cnote__text {
    max-width: 46vw;
  }

  .id-traffic__nums {
    gap: 24px;
  }

  .id-chart {
    padding: 12px;
  }

  .id-hero {
    gap: 12px;
    padding: 16px;
  }

  .id-hero > img {
    width: 48px;
    height: 48px;
  }

  .id-title {
    flex: 1;
  }

  /* 名称和右边按钮之间的弹性空白：手机上按钮已经折到下一行，空白不要再和名称分宽度 */
  .id-sp {
    display: none;
  }

  .id-title h1 {
    font-size: 18px;
  }

  /* 手机上要点两个一排（小诺手机版统计块的样子） */
  .id-facts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
    padding: 12px;
  }

  .id-facts .id-fact {
    padding: 12px;
  }

  .id-fact .v {
    font-size: 16px;
  }

  .id-ip {
    font-size: 14px;
  }

  .id-tabs {
    gap: 24px;
    padding: 0 16px;
  }

  .id-pane {
    padding: 16px;
  }

  .id-kv {
    grid-template-columns: 112px 1fr;
  }

  :global(html[lang^='en']) .id-kv {
    grid-template-columns: 128px 1fr;
  }

  .id-kv > span:first-child,
  .id-kv > span:last-child {
    padding: 10px 12px;
  }
}
</style>

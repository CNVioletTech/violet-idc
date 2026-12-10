<script lang="ts" setup>
import type {
  ActionLog,
  Capabilities,
  HostInfo,
  Instance,
  MetricPoint,
  PowerAction,
  Timeframe,
} from '#/api/instance';

import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  getCapabilities,
  getConsoleUrl,
  getCredentials,
  getHost,
  getInstance,
  getMetrics,
  getRemoteStatus,
  listLogs,
  NO_CAPS,
  powerInstance,
  resetPassword,
  setAutoRenew,
  terminateInstance,
} from '#/api/instance';
import { groupIconUrl, iconUrl, useLine } from '#/console/lines';
import { placeText } from '#/console/route-text';
import { featureOn } from '#/console/site';
import ChangeDialog from '#/views/billing/parts/change-dialog.vue';
import RenewDialog from '#/views/billing/parts/renew-dialog.vue';

import BillTab from './parts/bill-tab.vue';
import LineChart from './parts/line-chart.vue';
import NetTab from './parts/net-tab.vue';
import OsIcon from './parts/os-icon.vue';
import {
  actionText,
  BILLING_TYPE,
  CYCLE,
  expireHint,
  fmtDate,
  specDetail,
  specSummary,
  STATE_TEXT,
  suspendReason,
  syncPending,
  viewState,
} from './parts/shared';
import SnapTab from './parts/snap-tab.vue';
import SslTab from './parts/ssl-tab.vue';
import SystemTab from './parts/system-tab.vue';
import TransferDialog from './parts/transfer-dialog.vue';

/**
 * 实例详情。对应原型 reports/console-instance-2026-11.prototype.html 第二屏。
 *
 * 已接通：概览、监控、快照与备份、网络与防火墙、系统（重装 / 救援）、操作记录，
 * 以及开关机、重启、硬关机、远程登录、查看 / 重置密码、自动续费开关。
 * 还没迁：加购附加 IP，挂载 ISO。
 * 没迁的页签先放一句说明，按钮先不摆，免得点了没反应。
 *
 * 按钮和页签都按驱动能力显示：驱动不支持的（比如证书类没有电源）不出现。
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
const id = computed(() => Number(route.params.id));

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
const usable = computed(() => inst.value?.status === 1);
/** 已暂停时后端给的原因（写给客户看的话）；没有就是空串，见 suspendReason */
const whySuspended = computed(() => suspendReason(inst.value));
/** 本地已恢复 / 已变配、上游还没同步好时的「同步中」；没有是 null，见 syncPending */
const syncing = computed(() => syncPending(inst.value));
const hint = computed(() => (inst.value ? expireHint(inst.value) : null));
const spec = computed(() => specSummary(inst.value?.specs ?? null));
const specMore = computed(() => specDetail(inst.value?.specs ?? null));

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
watch(tab, (t) => {
  if (!visited.value.has(t)) visited.value = new Set(visited.value).add(t);
});

/** 页签里做了操作（建快照、重装等）之后，刷新操作记录和电源状态 */
function onTabChanged() {
  loadLogs();
  clearTimeout(remoteTimer);
  remoteTimer = setTimeout(loadRemote, 4000);
}

/* ---------- 登录信息 ---------- */
const password = ref('');
const pwdLoading = ref(false);
/**
 * 从开通结果页点「查看登录信息」进来（地址带 ?login=1）：滚到登录信息那一块，闪一下提示在这里。
 * 密码不自动显示，还是要客户自己点「显示」。
 */
const loginBlk = ref<HTMLElement>();
const loginHl = ref(false);
async function focusLogin() {
  if (route.query.login !== '1') return;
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
    else ElMessage.info('上游没有提供密码，可以用「重置密码」生成一个');
  } catch {
    /* 已提示 */
  } finally {
    pwdLoading.value = false;
  }
}

function copy(text: string, what: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success(`已复制${what}`))
    .catch(() => ElMessage.warning('复制失败，请手动选择复制'));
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
  if (p) copy(p, '密码');
  else ElMessage.info('上游没有提供密码，可以用「重置密码」生成一个');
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

function series(list: MetricPoint[]) {
  return {
    cpu: list.map((p) => p.cpu),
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
  remote.value = r?.status ?? null;
}

async function doPower(action: PowerAction) {
  const name = inst.value?.name ?? '';
  const warn: Partial<Record<PowerAction, string>> = {
    hard_reboot:
      '相当于直接断电再开机，未保存的数据会丢失。只在系统没有响应时使用。',
    hard_stop: '相当于直接断电，未保存的数据会丢失。只在系统没有响应时使用。',
    reboot: `「${name}」重启期间服务会中断，一般一分钟内恢复。`,
    stop: `「${name}」关机后服务会中断，计费不会停止。`,
  };
  if (warn[action]) {
    try {
      await ElMessageBox.confirm(warn[action]!, POWER_TEXT[action], {
        cancelButtonText: '取消',
        confirmButtonText: POWER_TEXT[action],
        type: 'warning',
      });
    } catch {
      return;
    }
  }
  acting.value = action;
  try {
    await powerInstance(id.value, action);
    ElMessage.success(`已发送${POWER_TEXT[action]}指令`);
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
    if (!url) ElMessage.warning('这台实例暂时不能远程登录');
  } catch {
    win?.close();
  }
}

async function doResetPassword() {
  menuOpen.value = false;
  try {
    await ElMessageBox.confirm(
      '会生成一个新的系统登录密码，旧密码立即失效。',
      '重置密码',
      { cancelButtonText: '取消', confirmButtonText: '重置', type: 'warning' },
    );
  } catch {
    return;
  }
  try {
    const p = await resetPassword(id.value);
    password.value = '';
    await ElMessageBox.alert(p, '新密码（只显示这一次，请立即保存）', {
      confirmButtonText: '复制并关闭',
    }).then(() => copy(p, '新密码'));
    loadLogs();
  } catch {
    /* 取消或已提示 */
  }
}

function hardStop() {
  menuOpen.value = false;
  doPower('hard_stop');
}

/** 退订：立即终止、不能恢复，要输入实例名称确认 */
async function doTerminate() {
  menuOpen.value = false;
  const name = inst.value?.name ?? '';
  try {
    await ElMessageBox.prompt(
      `退订后「${name}」立即终止，上面的数据全部删除，不能恢复。退款按商品的退款规则计算。确认的话，请输入实例名称 ${name}`,
      '退订实例',
      {
        cancelButtonText: '不退订',
        confirmButtonText: '退订并删除数据',
        inputErrorMessage: '名称不一致',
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
    ElMessage.success('已退订');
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
    ElMessage.success(on ? '已开启自动续费' : '已关闭自动续费');
  } catch {
    /* 已提示 */
  } finally {
    autoBusy.value = false;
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
  try {
    inst.value = await getInstance(id.value);
  } catch {
    inst.value = null;
    missing.value = true;
    loading.value = false;
    return;
  }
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
  if (caps.value.metrics_history) {
    getMetrics(id.value, 'hour')
      .then((l) => {
        hourPoints.value = l;
        points.value = l;
      })
      .catch(() => {});
  }
}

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
      <RouterLink :to="listPath">{{ listTitle }}</RouterLink>
      <template v-if="inst"> / {{ inst.name }}</template>
    </nav>

    <div v-if="missing" class="sc-card id-missing">
      <p>没有找到这台实例</p>
      <p class="sc-small sc-muted">它可能已经退订，或者不属于当前账号。</p>
      <RouterLink class="sc-btn" :to="listPath">回到实例列表</RouterLink>
    </div>

    <template v-else-if="inst">
      <section class="sc-card id-hero">
        <img :src="heroIcon" alt="" />
        <div class="id-title">
          <h1>
            {{ inst.name || `#${inst.id}` }}
            <span class="sc-tag" :class="`sc-tag--${state}`">{{
              STATE_TEXT[state]
            }}</span>
            <!-- 上游还没同步好（2.6.0.0）：状态旁边标「同步中」，下面的提示条写全 -->
            <span
              v-if="syncing"
              class="sc-tag sc-tag--syncing"
              :title="syncing.tip"
            >
              {{ syncing.text }}
            </span>
          </h1>
          <div class="id-meta">
            <span class="sc-mono">{{ inst.instance_no }}</span>
            <OsIcon :name="host?.os_name" />
            <!-- 买的是哪条线路（第三步一期）：地域 › 可用区 › 线路；没归线路的和原来一样只写地域 -->
            <span v-if="inst.route_name">{{ placeText(inst) }}</span>
            <span v-else-if="inst.domain_name">{{ inst.domain_name }}</span>
          </div>
        </div>
        <span class="id-sp"></span>
        <div class="id-ops">
          <button
            v-if="caps.console"
            class="sc-btn sc-btn--pri"
            :disabled="!usable || state !== 'running'"
            type="button"
            @click="openConsole"
          >
            远程登录
          </button>
          <template v-if="caps.power">
            <button
              class="sc-btn"
              :disabled="!usable || state !== 'off' || acting !== ''"
              type="button"
              @click="doPower('start')"
            >
              开机
            </button>
            <button
              class="sc-btn"
              :disabled="!usable || state !== 'running' || acting !== ''"
              type="button"
              @click="doPower('stop')"
            >
              关机
            </button>
            <button
              class="sc-btn"
              :disabled="!usable || state !== 'running' || acting !== ''"
              type="button"
              @click="doPower('reboot')"
            >
              重启
            </button>
          </template>
          <button
            v-if="inst.billing_type === 1 && inst.status !== 0"
            class="sc-btn"
            type="button"
            @click="renewOpen = true"
          >
            续费
          </button>
          <span class="id-more">
            <button
              aria-haspopup="true"
              :aria-expanded="menuOpen"
              class="sc-btn"
              type="button"
              @click="menuOpen = !menuOpen"
            >
              更多
            </button>
            <div v-show="menuOpen" class="id-menu" role="menu">
              <template v-if="usable && inst.billing_type === 1">
                <button
                  role="menuitem"
                  type="button"
                  @click="openChange('upgrade')"
                >
                  升级配置
                </button>
                <button
                  role="menuitem"
                  type="button"
                  @click="openChange('downgrade')"
                >
                  降低配置
                </button>
              </template>
              <button
                v-if="caps.reset_password && usable"
                role="menuitem"
                type="button"
                @click="doResetPassword"
              >
                重置密码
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
                过户
              </button>
              <button
                v-if="caps.power_hard && usable"
                class="danger"
                role="menuitem"
                type="button"
                @click="hardStop"
              >
                硬关机
              </button>
              <button
                v-if="inst.status !== 4 && inst.status !== 0"
                class="danger"
                role="menuitem"
                type="button"
                @click="doTerminate"
              >
                退订
              </button>
            </div>
          </span>
        </div>
      </section>

      <RenewDialog v-model="renewOpen" :instance="inst" />
      <TransferDialog v-model="transferOpen" :instance="inst" />
      <ChangeDialog
        v-model="changeOpen"
        :instance="inst"
        :mode="changeMode"
        @done="load"
      />

      <p v-if="inst.status === 0" class="id-note id-note--pending">
        这台实例还在开通，开好以后才能开关机、远程登录。一般几分钟内开好，这个页面会自己刷新。
      </p>
      <!-- 已暂停且后端给了原因（#100）：写明原因。管理员暂停、流量超额的续费也恢复不了，所以不再说「续费后才能…」 -->
      <p v-else-if="whySuspended" class="id-note">
        <b>已暂停：</b><span class="id-note__reason">{{ whySuspended }}</span>
        <span class="id-note__more">暂停期间不能开关机和远程登录。</span>
      </p>
      <p v-else-if="!usable" class="id-note">
        这台实例{{ STATE_TEXT[state] }}，续费后才能开关机和远程登录。
      </p>
      <!-- 同步中：本地已经恢复 / 已按新配置计费，上游还在同步。和上面几条不互斥（变配可能发生在任何状态） -->
      <p v-if="syncing" class="id-note id-note--pending id-note--sync">
        {{ syncing.tip }}。
        <span v-if="syncing.since" class="id-note__since">
          （{{ syncing.since }} 开始同步）
        </span>
      </p>

      <section class="id-facts">
        <div class="sc-card id-fact">
          <div class="k">公网 IP</div>
          <div class="v">
            <template v-if="host?.main_ip">
              <span class="sc-mono id-ip">{{ host.main_ip }}</span>
              <button
                class="sc-link sc-small"
                type="button"
                @click="copy(host.main_ip, ' IP')"
              >
                复制
              </button>
            </template>
            <span v-else class="sc-muted">未分配</span>
          </div>
          <div class="s">
            {{
              host?.extra_ips?.length
                ? `另有 ${host.extra_ips.length} 个附加 IP`
                : '没有附加 IP'
            }}
          </div>
        </div>
        <div class="sc-card id-fact">
          <div class="k">配置</div>
          <div class="v">{{ spec || inst.product_name }}</div>
          <div class="s">{{ specMore || (spec ? inst.product_name : '') }}</div>
        </div>
        <div class="sc-card id-fact">
          <div class="k">到期</div>
          <div class="v">
            {{ fmtDate(inst.expire_at) || '长期有效' }}
            <span v-if="hint" class="sc-hint" :class="`sc-hint--${hint.kind}`">
              {{ hint.text }}
            </span>
          </div>
          <div v-if="inst.expire_at" class="s id-auto">
            自动续费
            <button
              aria-label="自动续费"
              :aria-checked="Boolean(inst.auto_renew)"
              class="id-switch"
              :class="{ on: inst.auto_renew }"
              :disabled="autoBusy"
              role="switch"
              type="button"
              @click="toggleAuto"
            ></button>
            {{ inst.auto_renew ? '到期前从余额扣款' : '未开启' }}
          </div>
        </div>
        <div class="sc-card id-fact">
          <div class="k">开通时间</div>
          <div class="v">{{ fmtDate(inst.start_at || inst.created_at) }}</div>
          <div class="s">
            {{ BILLING_TYPE[inst.billing_type] ?? '' }}
            {{
              inst.billing_type === 1 ? (CYCLE[inst.billing_cycle] ?? '') : ''
            }}
          </div>
        </div>
      </section>

      <section class="sc-card">
        <div class="id-tabs" role="tablist">
          <button
            v-for="t in TABS"
            :key="t.key"
            :aria-selected="tab === t.key"
            :class="{ on: tab === t.key }"
            role="tab"
            type="button"
            @click="tab = t.key"
          >
            {{ t.text }}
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
                <h3>登录信息</h3>
                <div class="id-kvs">
                  <div class="id-kv">
                    <span>用户名</span>
                    <span class="sc-mono">{{ host.username || 'root' }}</span>
                  </div>
                  <div class="id-kv">
                    <span>端口</span
                    ><span class="sc-mono">{{ host.port || 22 }}</span>
                  </div>
                  <div class="id-kv">
                    <span>密码</span>
                    <span v-if="host.has_password || password">
                      <span class="sc-mono">{{
                        password || '••••••••••'
                      }}</span>
                      <button
                        class="sc-link sc-small"
                        :disabled="pwdLoading"
                        type="button"
                        @click="togglePassword"
                      >
                        {{ password ? '隐藏' : '显示' }}
                      </button>
                      <button
                        class="sc-link sc-small"
                        type="button"
                        @click="copyPassword"
                      >
                        复制
                      </button>
                    </span>
                    <span v-else class="sc-muted">
                      上游没有提供<template v-if="caps.reset_password"
                        >，可在「更多」里重置</template
                      >
                    </span>
                  </div>
                  <div v-if="sshCmd" class="id-kv">
                    <span>连接命令</span>
                    <span>
                      <span class="sc-mono">{{ sshCmd }}</span>
                      <button
                        class="sc-link sc-small"
                        type="button"
                        @click="copy(sshCmd, '连接命令')"
                      >
                        复制
                      </button>
                    </span>
                  </div>
                </div>
              </div>

              <div class="id-blk">
                <h3>配置与计费</h3>
                <div class="id-kvs">
                  <div class="id-kv">
                    <span>商品</span><span>{{ inst.product_name || '—' }}</span>
                  </div>
                  <div class="id-kv">
                    <span>计费方式</span>
                    <span>
                      {{ BILLING_TYPE[inst.billing_type] ?? '未知' }}
                      {{
                        inst.billing_type === 1
                          ? (CYCLE[inst.billing_cycle] ?? '')
                          : ''
                      }}
                    </span>
                  </div>
                  <template v-if="inst.route_name">
                    <div class="id-kv">
                      <span>地域</span>
                      <span>{{
                        placeText({
                          domain_name: inst.domain_name,
                          region_name: inst.region_name,
                        }) || '—'
                      }}</span>
                    </div>
                    <div class="id-kv">
                      <span>线路</span><span>{{ inst.route_name }}</span>
                    </div>
                  </template>
                  <div class="id-kv">
                    <span>规格</span><span>{{ spec || '见商品' }}</span>
                  </div>
                  <div class="id-kv">
                    <span>系统</span>
                    <span>
                      <OsIcon :name="host?.os_name" />
                      <template v-if="!host?.os_name">未知</template>
                    </span>
                  </div>
                  <div class="id-kv">
                    <span>开通时间</span>
                    <span>{{
                      fmtDate(inst.start_at || inst.created_at, true)
                    }}</span>
                  </div>
                  <div class="id-kv">
                    <span>到期时间</span>
                    <span>{{
                      fmtDate(inst.expire_at, true) || '长期有效'
                    }}</span>
                  </div>
                </div>
              </div>
            </div>

            <div>
              <div v-if="caps.metrics_history" class="id-blk">
                <h3>
                  当前负载
                  <span>
                    最近 1 小时，<button
                      class="sc-link"
                      type="button"
                      @click="tab = 'monitor'"
                    >
                      看监控
                    </button>
                  </span>
                </h3>
                <div class="id-meter">
                  <div class="t">
                    <span>CPU</span><b>{{ fix(last(hour.cpu) ?? 0, 0) }}%</b>
                  </div>
                  <div class="c">
                    <LineChart :max="100" :values="hour.cpu" />
                  </div>
                </div>
                <div class="id-meter">
                  <div class="t">
                    <span>内存</span>
                    <b
                      >{{ fix(last(hour.mem) ?? 0) }} /
                      {{ fix(hour.memTotal) }} GB</b
                    >
                  </div>
                  <div class="c">
                    <LineChart :max="hour.memTotal" :values="hour.mem" />
                  </div>
                </div>
                <div class="id-meter">
                  <div class="t">
                    <span>出网带宽</span
                    ><b>{{ fix(last(hour.netOut) ?? 0) }} Mbps</b>
                  </div>
                  <div class="c"><LineChart :values="hour.netOut" /></div>
                </div>
              </div>

              <div class="id-blk">
                <h3>
                  最近操作
                  <span>
                    <button class="sc-link" type="button" @click="tab = 'logs'">
                      全部
                    </button>
                  </span>
                </h3>
                <ul v-if="logs.length > 0" class="id-feed">
                  <li v-for="l in logs.slice(0, 4)" :key="l.id">
                    <time>{{ fmtDate(l.created_at, true).slice(5) }}</time>
                    <span>{{ actionText(l.action) }}</span>
                    <span :class="l.result === 'ok' ? 'ok' : 'fail'">
                      {{ l.result === 'ok' ? '成功' : '失败' }}
                    </span>
                  </li>
                </ul>
                <p v-else class="id-none">还没有操作记录。</p>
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
              {{ f.text }}
            </button>
          </div>
          <div class="id-charts">
            <div class="id-chart">
              <h3>
                CPU 使用率 <span>峰值 {{ fix(peak(mon.cpu), 0) }}%</span>
              </h3>
              <div class="c"><LineChart :max="100" :values="mon.cpu" /></div>
            </div>
            <div class="id-chart">
              <h3>
                内存使用 <span>峰值 {{ fix(peak(mon.mem)) }} GB</span>
              </h3>
              <div class="c">
                <LineChart :max="mon.memTotal" :values="mon.mem" />
              </div>
            </div>
            <div class="id-chart">
              <h3>
                出网带宽
                <span>
                  峰值 {{ fix(peak(mon.netOut)) }} Mbps，入网峰值
                  {{ fix(peak(mon.netIn)) }} Mbps
                </span>
              </h3>
              <div class="c"><LineChart :values="mon.netOut" /></div>
            </div>
          </div>
        </div>

        <!-- 操作记录 -->
        <div v-show="tab === 'logs'" class="id-pane id-pane--flush">
          <div v-if="logs.length > 0" class="id-scroll">
            <table class="sc-table">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>操作</th>
                  <th>结果</th>
                  <th>操作人</th>
                  <th>来源 IP</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="l in logs" :key="l.id">
                  <td>{{ fmtDate(l.created_at, true) }}</td>
                  <td>
                    {{ actionText(l.action) }}
                    <div
                      v-if="l.result !== 'ok' && l.error"
                      class="sc-small sc-muted"
                    >
                      {{ l.error }}
                    </div>
                  </td>
                  <td>
                    <span
                      class="sc-hint"
                      :class="
                        l.result === 'ok' ? 'sc-hint--auto' : 'sc-hint--expired'
                      "
                    >
                      {{ l.result === 'ok' ? '成功' : '失败' }}
                    </span>
                  </td>
                  <td>{{ l.actor_name || '系统' }}</td>
                  <td class="sc-mono">{{ l.ip }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="id-none">还没有操作记录。</p>
          <p v-if="logTotal > logs.length" class="id-none sc-small">
            只显示最近 {{ logs.length }} 条，共 {{ logTotal }} 条。
            <RouterLink
              class="sc-link"
              :to="`${base}/activities?instance=${inst.id}`"
            >
              查看全部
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
          <p>这个页签还在迁移</p>
          <p class="sc-small sc-muted">
            {{ PENDING[tab] }}，暂时请到旧版控制台操作。
          </p>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.id {
  min-height: 240px;
  padding: 16px;
  font-size: 14px;
}

.id-crumb {
  margin-bottom: 10px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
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
  padding: 18px 20px;
  margin-bottom: 12px;
  background: linear-gradient(
    100deg,
    hsl(var(--card)) 0 55%,
    hsl(var(--primary) / 9%) 100%
  );
}

.id-hero > img {
  flex: none;
  width: 64px;
  height: 64px;
  object-fit: contain;
}

.id-title {
  min-width: 0;
}

.id-title h1 {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  font-size: 20px;
  font-weight: 600;
  line-height: 1.4;
}

.id-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  margin-top: 2px;
  font-size: 13px;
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

.id-more {
  position: relative;
}

.id-menu {
  position: absolute;
  top: 36px;
  right: 0;
  z-index: 20;
  min-width: 150px;
  padding: 4px;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
  box-shadow: 0 8px 24px rgb(23 26 33 / 12%);
}

.id-menu button {
  display: block;
  width: 100%;
  padding: 7px 10px;
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.id-menu button:hover {
  background: hsl(var(--muted));
}

.id-menu button.danger {
  color: #c62f2f;
}

.id-note {
  padding: 10px 12px;
  margin-bottom: 12px;
  font-size: 13px;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 6px;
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
  border-radius: 8px;
  box-shadow: 0 0 0 2px hsl(var(--primary) / 45%);
  transition: box-shadow 0.3s;
}

.id-note--pending {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 8%);
}

.id-note__since {
  opacity: 0.8;
}

/* 四个要点 */
.id-facts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.id-fact {
  padding: 12px 16px;
}

.id-fact .k,
.id-fact .s {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.id-fact .s {
  min-height: 19px;
}

.id-fact .v {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  font-size: 18px;
  font-weight: 600;
  line-height: 1.5;
}

.id-fact .v .sc-hint,
.id-fact .v .sc-link {
  font-weight: 400;
}

.id-ip {
  font-size: 16px;
}

.id-auto {
  display: flex;
  gap: 8px;
  align-items: center;
}

.id-switch {
  position: relative;
  flex: none;
  width: 34px;
  height: 20px;
  padding: 0;
  cursor: pointer;
  background: #c9ced8;
  border: 0;
  border-radius: 10px;
}

.id-switch::after {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 16px;
  height: 16px;
  content: '';
  background: #fff;
  border-radius: 50%;
  transition: left 0.15s;
}

.id-switch.on {
  background: hsl(var(--primary));
}

.id-switch.on::after {
  left: 16px;
}

.id-switch:disabled {
  cursor: wait;
  opacity: 0.6;
}

/* 页签 */
.id-tabs {
  display: flex;
  gap: 4px;
  padding: 0 12px;
  overflow: auto hidden;
  border-bottom: 1px solid hsl(var(--border));
}

.id-tabs button {
  padding: 11px 12px;
  margin-bottom: -1px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
}

.id-tabs button.on {
  font-weight: 600;
  color: hsl(var(--primary));
  border-bottom-color: hsl(var(--primary));
}

.id-pane {
  padding: 16px;
}

.id-pane--flush {
  padding: 0;
}

.id-cols {
  display: grid;
  grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr);
  gap: 16px;
}

.id-blk {
  margin-bottom: 12px;
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.id-blk:last-child {
  margin-bottom: 0;
}

.id-blk > h3 {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  font-size: 14px;
  font-weight: 600;
  border-bottom: 1px solid hsl(var(--border) / 60%);
}

.id-blk > h3 span {
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.id-kvs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 24px;
  padding: 6px 16px 10px;
}

.id-kv {
  display: grid;
  grid-template-columns: 76px 1fr;
  gap: 8px;
  align-items: center;
  padding: 8px 0;
  font-size: 13px;
  border-bottom: 1px solid hsl(var(--border) / 60%);
}

.id-kv > span:first-child {
  color: hsl(var(--muted-foreground));
}

.id-kv > span:last-child {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  min-width: 0;
  overflow-wrap: anywhere;
}

.id-meter {
  padding: 12px 16px;
  border-bottom: 1px solid hsl(var(--border) / 60%);
}

.id-meter:last-child {
  border-bottom: 0;
}

.id-meter .t {
  display: flex;
  justify-content: space-between;
  font-size: 13px;
}

.id-meter .t b {
  font-weight: 600;
}

.id-meter .c {
  height: 44px;
  margin-top: 6px;
}

.id-feed {
  padding: 4px 16px 10px;
  margin: 0;
  list-style: none;
}

.id-feed li {
  display: flex;
  gap: 10px;
  padding: 8px 0;
  font-size: 13px;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.id-feed li:first-child {
  border-top: 0;
}

.id-feed time {
  min-width: 82px;
  font-size: 12px;
  line-height: 20px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.id-feed .ok,
.id-feed .fail {
  margin-left: auto;
}

.id-feed .ok {
  color: #18794e;
}

.id-feed .fail {
  color: #c62f2f;
}

.id-none {
  padding: 18px 16px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

/* 监控 */
.id-range {
  display: flex;
  gap: 4px;
  margin-bottom: 12px;
}

.id-range button {
  padding: 3px 12px;
  font-size: 13px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.id-range button.on {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
}

.id-charts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.id-chart {
  padding: 12px 16px;
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.id-chart h3 {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  justify-content: space-between;
  font-size: 13px;
  font-weight: 600;
}

.id-chart h3 span {
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.id-chart .c {
  height: 150px;
  margin-top: 8px;
}

.id-scroll {
  overflow-x: auto;
}

.id-pending {
  padding: 48px 16px;
  text-align: center;
}

@media (width <= 1100px) {
  .id-facts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .id-cols,
  .id-charts,
  .id-kvs {
    grid-template-columns: 1fr;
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
  .id-facts {
    grid-template-columns: 1fr;
  }
}
</style>

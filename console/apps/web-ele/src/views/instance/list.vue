<script lang="ts" setup>
import type { BriefMap, ViewState } from './parts/shared';

import type { Instance, PowerAction } from '#/api/instance';

import { computed, onMounted, ref, watch } from 'vue';

import {
  ElDropdown,
  ElDropdownItem,
  ElDropdownMenu,
  ElMessage,
  ElMessageBox,
} from 'element-plus';

import {
  getConsoleUrl,
  LINE_MAX,
  listLineInstances,
  powerInstance,
} from '#/api/instance';
import { t } from '#/console/i18n';
import { groupIconUrl, iconUrl, isMachineKind, useLine } from '#/console/lines';
import { useSecretAccess } from '#/console/secret-access';
import { featureOn } from '#/console/site';
import { useTabPage } from '#/console/tab-cache';
import RenewDialog from '#/views/billing/parts/renew-dialog.vue';

import OsIcon from './parts/os-icon.vue';
import RegionFlag from './parts/region-flag.vue';
import {
  customerNote,
  daysLeft,
  expireHint,
  fmtDate,
  hostSpec,
  RESCUE_TIP,
  specDetail,
  specSummary,
  STATE_TEXT,
  suspendReason,
  syncPending,
  viewState,
} from './parts/shared';
import TransferDialog from './parts/transfer-dialog.vue';

/**
 * 实例列表。对应 2026-11 实例页原型的第一屏。
 *
 * 一次把这条业务线下进行中的实例全取回来（上限见 LINE_MAX），筛选和搜索在前端做——
 * 页签上的数量要同时算出来，分页取就算不了。
 *
 * 各条实例类业务线共用这一页：按业务线筛是后端做的（api/instance.ts 的 listLineInstances），
 * 一条线下的各个开通渠道合在一起列。页面挂在哪条线下面，链接就回到哪条线。页面样式决定显示哪些列：
 * 云主机、物理机、裸金属有 IP、系统和电源操作；证书和通用类没有主机，这几样不显示。
 * 刚付款还没开好的（开通中）只能看，开关机、续费、过户都不给。
 *
 * 文案走 t('中文原文')（console/i18n.ts，英文词条在 console/lang/en-instance.ts）：
 * 下面的常量表（FILTERS、POWER_TEXT）和 parts/shared.ts 给的标签都留着中文原文，显示的地方再包一层 t()。
 */
type Filter = 'all' | 'soon' | ViewState;

/** 这一页挂在哪条业务线下面：地址第一段是业务线的 key（vm、cl-3） */
const { base, group, key: lineKey } = useLine();
/** 这一页自己的产品线（页面打开时地址上的那条；页签缓存着时 lineKey 会跟着全局地址变，取数不用它） */
let ownLine = lineKey.value;
const lineTitle = computed(() => group.value?.title ?? '');
const unit = computed(() => group.value?.unit ?? '台');
/** 菜单里这一页叫什么（实例 / 我的证书） */
const pageTitle = computed(
  () => group.value?.items.find((i) => i.page === 'instances')?.title ?? '实例',
);
/** 有主机的业务线（云主机、物理机、裸金属）才有 IP、系统、电源这些 */
const machine = computed(() => isMachineKind(group.value?.kind));
const lineIconSrc = computed(() =>
  group.value ? groupIconUrl(group.value) : iconUrl('icons-product-1'),
);
const canTransfer = computed(() => featureOn('instance_transfer'));

const loading = ref(true);
/** 这条线下的总数（后端给的）；超过 LINE_MAX 时列表不全 */
const count = ref(0);
const all = ref<Instance[]>([]);
const briefs = ref<BriefMap>(new Map());
const filter = ref<Filter>('all');
const keyword = ref('');
const selected = ref<Set<number>>(new Set());
/** 正在执行电源操作的实例，按钮转圈、防重复点 */
const busy = ref<Set<number>>(new Set());

const power = (id: number) => briefs.value.get(id)?.power_status;
const stateOf = (it: Instance) => viewState(it, power(it.id));
/**
 * 规格一句话：实例规格认得出就用它；认不出（#110 G2，老魔方财务）用主机简要信息里渠道回报的
 * cpu / memory_mb（和详情页同一个拼法 hostSpec）；都没有是空串，那一列写商品名
 */
const specOf = (it: Instance) =>
  specSummary(it.specs, t) || hostSpec(briefs.value.get(it.id), t).summary;
/** 没有主机的产品线没有「运行」一说，正常状态叫「服务中」 */
const stateText = (it: Instance) =>
  t(
    !machine.value && stateOf(it) === 'running'
      ? '服务中'
      : STATE_TEXT[stateOf(it)],
  );

/** 到期那一栏小标签上的字：parts/shared.ts 的 expireHint 按当前语言写好的 */
const hintText = (it: Instance) => expireHint(it, t)?.text ?? '';

/** 「同步中」的标签和鼠标停上去的说明（parts/shared.ts 按当前语言写好的；后端另给动作名的那种按原文） */
const syncOf = (it: Instance) => syncPending(it, t);
const isSoon = (it: Instance) => {
  const d = daysLeft(it.expire_at);
  return it.status === 1 && d !== null && d >= 0 && d <= 7;
};

const FILTERS: Array<{
  key: Filter;
  test: (it: Instance) => boolean;
  text: string;
}> = [
  { key: 'all', test: () => true, text: '全部' },
  // 「开通中」只在有刚买的实例时出现，见模板里的 filters
  {
    key: 'provisioning',
    test: (it) => stateOf(it) === 'provisioning',
    text: '开通中',
  },
  { key: 'running', test: (it) => stateOf(it) === 'running', text: '运行中' },
  // 「已关机」只对有主机的产品线有意义，见模板里的 filters
  { key: 'off', test: (it) => stateOf(it) === 'off', text: '已关机' },
  {
    key: 'suspended',
    test: (it) => stateOf(it) === 'suspended',
    text: '已暂停',
  },
  { key: 'expired', test: (it) => stateOf(it) === 'expired', text: '已过期' },
  { key: 'soon', test: isSoon, text: '7 天内到期' },
];

const filters = computed(() =>
  FILTERS.filter(
    (f) =>
      (machine.value || f.key !== 'off') &&
      (f.key !== 'provisioning' || counts.value.provisioning! > 0),
  ).map((f) =>
    f.key === 'running' && !machine.value ? { ...f, text: '服务中' } : f,
  ),
);

const counts = computed(() =>
  Object.fromEntries(
    FILTERS.map((f) => [f.key, all.value.filter((i) => f.test(i)).length]),
  ),
);

const rows = computed(() => {
  const f = FILTERS.find((x) => x.key === filter.value)!;
  const q = keyword.value.trim().toLowerCase();
  return all.value.filter((it) => {
    if (!f.test(it)) return false;
    if (!q) return true;
    const b = briefs.value.get(it.id);
    return [it.name, it.instance_no, b?.main_ip, it.product_name]
      .join(' ')
      .toLowerCase()
      .includes(q);
  });
});

/** 列出来的行里有没有写着暂停原因的：有的话表格放宽，见样式里的 .il-table.has-why */
const hasWhy = computed(() =>
  rows.value.some((it) => suspendReason(it) !== ''),
);

const allChecked = computed(
  () =>
    rows.value.length > 0 &&
    rows.value.every((it) => selected.value.has(it.id)),
);
/** 当前看得见又勾着的机器：工具条计数和批量电源操作都只认这一份（webc1-03） */
const visibleSelected = computed(() =>
  rows.value.filter((it) => selected.value.has(it.id)),
);

function toggle(id: number, on: boolean) {
  const next = new Set(selected.value);
  if (on) next.add(id);
  else next.delete(id);
  selected.value = next;
}
function toggleAll(on: boolean) {
  const next = new Set(selected.value);
  for (const it of rows.value) {
    if (on) next.add(it.id);
    else next.delete(it.id);
  }
  selected.value = next;
}
function setFilter(k: Filter) {
  filter.value = k;
  selected.value = new Set();
}

/** quiet：切回页签时的悄悄刷新——不转圈，取不到就留着原来的 */
async function load(quiet = false) {
  if (!quiet) loading.value = true;
  // 这一页是哪条线的在开始取的时候就定下（页签缓存着时全局地址会变）
  const line = ownLine;
  try {
    // 这条产品线下的实例和它们的主机信息（IP、系统、电源态）
    const d = await listLineInstances(line);
    briefs.value = d.briefs;
    all.value = d.list;
    count.value = d.count;
  } catch {
    if (quiet) return;
    all.value = [];
    count.value = 0;
  } finally {
    loading.value = false;
  }
}

/** 电源操作成功后先把本地状态改掉，不用等下一次同步 */
function applyPower(id: number, action: PowerAction) {
  const b = briefs.value.get(id);
  if (!b || action === 'reboot' || action === 'hard_reboot') return;
  const next = new Map(briefs.value);
  next.set(id, {
    ...b,
    power_status: action === 'start' ? 'running' : 'stopped',
  });
  briefs.value = next;
}

const POWER_TEXT: Record<string, string> = {
  reboot: '重启',
  start: '开机',
  stop: '关机',
};
/** 嵌在句子中间的操作名：英文小写（中文不受影响） */
const actionWord = (action: string) => t(POWER_TEXT[action]!).toLowerCase();

async function rowPower(it: Instance) {
  const action: PowerAction = stateOf(it) === 'off' ? 'start' : 'stop';
  if (action === 'stop') {
    try {
      await ElMessageBox.confirm(
        t('「{name}」关机后服务会中断，计费不会停止。', { name: it.name }),
        t('关机'),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: t('关机'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  busy.value = new Set(busy.value).add(it.id);
  try {
    await powerInstance(it.id, action);
    applyPower(it.id, action);
    ElMessage.success(
      t('{name} 已{action}', { action: actionWord(action), name: it.name }),
    );
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    const next = new Set(busy.value);
    next.delete(it.id);
    busy.value = next;
  }
}

/** 批量电源操作：只对看得见又勾着的机器逐台执行，确认框列出机器名（超过 5 台列前 5 台加「等 N 台」） */
async function batchPower(action: 'reboot' | 'start' | 'stop') {
  const picked = visibleSelected.value;
  const fits = (it: Instance) => {
    const s = stateOf(it);
    return action === 'start' ? s === 'off' : s === 'running';
  };
  const todo = picked.filter((i) => fits(i));
  const skipped = picked.length - todo.length;
  if (todo.length === 0) {
    ElMessage.info(
      t('选中的 {n} 台都不能{action}（状态不符）', {
        action: actionWord(action),
        n: picked.length,
      }),
    );
    return;
  }
  const names = todo
    .slice(0, 5)
    .map((it) => it.name || `#${it.id}`)
    .join(t('、'));
  const ask =
    todo.length > 5
      ? t('对 {names} 等 {n} 台实例执行「{action}」？', {
          action: t(POWER_TEXT[action]!),
          n: todo.length,
          names,
        })
      : t('对 {n} 台实例（{names}）执行「{action}」？', {
          action: t(POWER_TEXT[action]!),
          n: todo.length,
          names,
        });
  try {
    await ElMessageBox.confirm(
      ask +
        (skipped > 0 ? t('另有 {n} 台状态不符，会跳过。', { n: skipped }) : ''),
      t('批量{action}', { action: actionWord(action) }),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t(POWER_TEXT[action]!),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  let ok = 0;
  const failed: string[] = [];
  for (const it of todo) {
    try {
      await powerInstance(it.id, action, true);
      applyPower(it.id, action);
      ok += 1;
    } catch {
      failed.push(it.name);
    }
  }
  selected.value = new Set();
  const parts = [t('{n} 台已{action}', { action: actionWord(action), n: ok })];
  if (skipped > 0) parts.push(t('{n} 台跳过', { n: skipped }));
  if (failed.length > 0)
    parts.push(
      t('{n} 台失败：{names}', {
        n: failed.length,
        names: failed.join(t('、')),
      }),
    );
  ElMessage[failed.length > 0 ? 'warning' : 'success'](parts.join(t('，')));
}

/** 只读、财务子账号不能远程登录：按钮置灰 */
const canSecret = useSecretAccess();
async function openConsole(it: Instance) {
  // 先同步开一个空窗口再填地址：等接口返回后再 window.open 会被浏览器当成弹窗拦掉
  const win = window.open('', '_blank');
  try {
    const url = await getConsoleUrl(it.id);
    if (url && win) win.location.href = url;
    else win?.close();
    if (!url) ElMessage.warning(t('这台实例暂时不能远程登录'));
  } catch {
    win?.close();
  }
}

const renewTarget = ref<Instance | null>(null);
const renewOpen = ref(false);
function openRenew(it: Instance) {
  renewTarget.value = it;
  renewOpen.value = true;
}

const transferTarget = ref<Instance | null>(null);
const transferOpen = ref(false);
function openTransfer(it: Instance) {
  transferTarget.value = it;
  transferOpen.value = true;
}

function copy(text: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success(t('已复制 {text}', { text })))
    .catch(() => ElMessage.warning(t('复制失败，请手动选择复制')));
}

onMounted(load);
// 页签缓存着这一页时（客户在看别的页签）它还活着：切回来悄悄重新取一次，筛选、勾选、滚动位置不动
const { isMine } = useTabPage(() => load(true));
// 各条产品线共用这个组件：从一条线直接点到另一条线时组件不会重建，要自己重新取
watch(lineKey, () => {
  // 地址已经不是这一页的了（客户切到了别的页签）：不是换线，别清筛选、别拿别的页面的地址去取数
  if (!isMine()) return;
  // 从别的中心（费用、账号……）切回这一页时，地址上的线变回自己这条：不是换线，筛选和搜索词要留着
  // （上面切回页签时已经悄悄重取过了）
  if (lineKey.value === ownLine) return;
  ownLine = lineKey.value;
  filter.value = 'all';
  keyword.value = '';
  selected.value = new Set();
  load();
});
</script>

<template>
  <div class="il">
    <header class="il-head">
      <h1>{{ t(pageTitle) }}</h1>
      <span class="sc-muted sc-small">{{ t(lineTitle) }}</span>
      <span class="il-sp"></span>
      <button class="sc-btn" type="button" @click="load()">
        {{ t('刷新') }}
      </button>
      <RouterLink class="sc-btn sc-btn--pri" to="/buy">
        {{ t('选购产品') }}
      </RouterLink>
    </header>

    <section v-loading="loading" class="sc-card">
      <div class="il-filters" role="tablist">
        <button
          v-for="f in filters"
          :key="f.key"
          :aria-selected="filter === f.key"
          :class="{ on: filter === f.key }"
          role="tab"
          type="button"
          @click="setFilter(f.key)"
        >
          {{ t(f.text) }}<b>{{ counts[f.key] }}</b>
        </button>
      </div>

      <div class="il-bar">
        <input
          v-model="keyword"
          :aria-label="t('搜索实例')"
          class="il-search"
          :placeholder="
            machine ? t('按名称、编号或 IP 搜索') : t('按名称或编号搜索')
          "
        />
        <span class="il-sp"></span>
        <template v-if="machine">
          <span v-if="visibleSelected.length > 0" class="sc-muted sc-small">
            {{
              t('已选 {n} {unit}', {
                n: visibleSelected.length,
                unit: t(unit),
              })
            }}
          </span>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="visibleSelected.length === 0"
            type="button"
            @click="batchPower('start')"
          >
            {{ t('开机') }}
          </button>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="visibleSelected.length === 0"
            type="button"
            @click="batchPower('stop')"
          >
            {{ t('关机') }}
          </button>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="visibleSelected.length === 0"
            type="button"
            @click="batchPower('reboot')"
          >
            {{ t('重启') }}
          </button>
        </template>
      </div>

      <div v-if="rows.length > 0" class="il-scroll">
        <table
          class="sc-table il-table"
          :class="{ 'is-plain': !machine, 'has-why': hasWhy }"
        >
          <thead>
            <tr>
              <th v-if="machine" class="il-check">
                <input
                  :aria-label="t('全选')"
                  :checked="allChecked"
                  type="checkbox"
                  @change="
                    toggleAll(($event.target as HTMLInputElement).checked)
                  "
                />
              </th>
              <th>{{ t('名称 / 编号') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ machine ? t('配置') : t('商品') }}</th>
              <!-- 公网 IP 和系统并成一列、上下两行：1440 宽、第二列菜单展开时一屏放下（系统名长的会把表格撑出横向滚动条） -->
              <th v-if="machine">{{ t('公网 IP / 系统') }}</th>
              <th v-if="machine">{{ t('地域') }}</th>
              <th>{{ t('到期') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="it in rows"
              :key="it.id"
              :class="{ 'is-selected': selected.has(it.id) }"
            >
              <td v-if="machine" class="il-check">
                <input
                  :aria-label="t('选择 {name}', { name: it.name })"
                  :checked="selected.has(it.id)"
                  type="checkbox"
                  @change="
                    toggle(it.id, ($event.target as HTMLInputElement).checked)
                  "
                />
              </td>
              <td class="il-main">
                <RouterLink class="il-name" :to="`${base}/instances/${it.id}`">
                  {{ it.name || `#${it.id}` }}
                </RouterLink>
                <div class="sc-mono sc-muted sc-small">
                  {{ it.instance_no }}
                </div>
                <!-- 客户自己写的备注（#110 A2）：一行，长的截断，鼠标停上去看全文 -->
                <div
                  v-if="customerNote(it)"
                  class="sc-small il-note"
                  :title="customerNote(it)"
                >
                  {{ t('备注：{text}', { text: customerNote(it) }) }}
                </div>
              </td>
              <td class="il-state">
                <span
                  class="sc-tag"
                  :class="`sc-tag--${stateOf(it)}`"
                  :title="suspendReason(it) || undefined"
                >
                  {{ stateText(it) }}
                </span>
                <!-- 已暂停的写明原因（#100）：小字，最多三行，再长的截断，鼠标停上去或点进详情看全文 -->
                <div
                  v-if="suspendReason(it)"
                  class="sc-muted sc-small il-why"
                  :title="suspendReason(it)"
                >
                  {{ suspendReason(it) }}
                </div>
                <!-- 本地已恢复 / 已变配、上游还没同步好（2.6.0.0）：另起一行标「同步中」，鼠标停上去看说明，详情页写全 -->
                <div v-if="syncPending(it)" class="il-sync">
                  <span class="sc-tag sc-tag--syncing" :title="syncOf(it)!.tip">
                    {{ syncOf(it)!.text }}
                  </span>
                </div>
              </td>
              <td class="il-spec" :data-label="machine ? t('配置') : t('商品')">
                <!-- 「4 核 8 GB」不从中间折开（#110 S4）；认不出规格时是商品名，照常换行 -->
                <span v-if="specOf(it)" class="il-nowrap">{{
                  specOf(it)
                }}</span>
                <template v-else>{{ it.product_name }}</template>
                <!-- 下面那行小字（商品名 / 规格明细）长的截断，鼠标停上去看全文：不让它把这一列撑宽 -->
                <div
                  class="sc-muted sc-small il-sub"
                  :title="
                    specOf(it) ? it.product_name : specDetail(it.specs, t)
                  "
                >
                  {{ specOf(it) ? it.product_name : specDetail(it.specs, t) }}
                </div>
              </td>
              <td v-if="machine" class="il-ip" :data-label="t('公网 IP')">
                <template v-if="briefs.get(it.id)?.main_ip">
                  <span class="sc-mono">{{ briefs.get(it.id)!.main_ip }}</span>
                  <button
                    class="sc-link sc-small il-copy"
                    type="button"
                    @click="copy(briefs.get(it.id)!.main_ip)"
                  >
                    {{ t('复制') }}
                  </button>
                </template>
                <span v-else class="sc-muted">{{ t('未分配') }}</span>
                <!-- 电脑上系统写在 IP 下面一行；手机卡片里还是单独一行（下面那一格），这一行不显示 -->
                <div
                  v-if="briefs.get(it.id)?.os_name"
                  class="sc-small il-os-line"
                  :title="briefs.get(it.id)!.os_name"
                >
                  <OsIcon :name="briefs.get(it.id)!.os_name" :size="14" />
                </div>
              </td>
              <td v-if="machine" class="il-os" :data-label="t('系统')">
                <OsIcon :name="briefs.get(it.id)?.os_name" />
                <span v-if="!briefs.get(it.id)?.os_name" class="sc-muted">{{
                  t('未知')
                }}</span>
              </td>
              <td v-if="machine" class="il-region" :data-label="t('地域')">
                <!-- 地域前的国旗（#110 A11）：后端给了国家代码才画；国旗和名字不折开（#110 S4） -->
                <span class="il-nowrap"
                  ><RegionFlag :code="it.region_country_code" />{{
                    it.domain_name || t('默认')
                  }}</span
                >
                <!-- 买的是哪条线路（第三步一期）；没归线路的和原来一样 -->
                <div v-if="it.route_name" class="sc-muted sc-small">
                  {{ it.route_name }}
                </div>
              </td>
              <td class="il-expire" :data-label="t('到期')">
                <span class="il-nowrap">{{
                  fmtDate(it.expire_at) || t('长期')
                }}</span>
                <div v-if="expireHint(it)">
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${expireHint(it)!.kind}`"
                  >
                    {{ hintText(it) }}
                  </span>
                </div>
              </td>
              <td class="il-ops">
                <div class="il-acts">
                  <button
                    v-if="machine"
                    class="sc-link"
                    :disabled="
                      !canSecret ||
                      (stateOf(it) !== 'running' && stateOf(it) !== 'rescue')
                    "
                    :title="
                      canSecret
                        ? undefined
                        : t('当前角色不能远程登录，请联系主账号')
                    "
                    type="button"
                    @click="openConsole(it)"
                  >
                    {{ t('远程登录') }}
                  </button>
                  <button
                    class="sc-link"
                    :disabled="it.billing_type !== 1 || it.status === 0"
                    type="button"
                    @click="openRenew(it)"
                  >
                    {{ t('续费') }}
                  </button>
                  <button
                    v-if="machine"
                    class="sc-link"
                    :disabled="
                      busy.has(it.id) ||
                      (stateOf(it) !== 'running' && stateOf(it) !== 'off')
                    "
                    :title="stateOf(it) === 'rescue' ? RESCUE_TIP : undefined"
                    type="button"
                    @click="rowPower(it)"
                  >
                    {{ stateOf(it) === 'off' ? t('开机') : t('关机') }}
                  </button>
                  <RouterLink
                    class="sc-link"
                    :to="`${base}/instances/${it.id}`"
                  >
                    {{ t('管理') }}
                  </RouterLink>
                  <!-- 不常用的操作收进「更多」：一行摆五个链接会把名称、地域挤得换行 -->
                  <ElDropdown
                    v-if="canTransfer && it.status !== 0"
                    trigger="click"
                    @command="openTransfer(it)"
                  >
                    <button
                      :aria-label="t('{name} 的更多操作', { name: it.name })"
                      class="sc-link il-more"
                      type="button"
                    >
                      {{ t('更多') }}
                    </button>
                    <template #dropdown>
                      <ElDropdownMenu>
                        <ElDropdownItem command="transfer">
                          {{ t('过户') }}
                        </ElDropdownItem>
                      </ElDropdownMenu>
                    </template>
                  </ElDropdown>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="il-empty">
        <template v-if="all.length === 0">
          <img :src="lineIconSrc" alt="" />
          <p>{{ t('还没有{what}', { what: t(lineTitle || '实例') }) }}</p>
          <p class="sc-small">
            {{ t('选购产品并付款后，几分钟内开通，会出现在这里。') }}
          </p>
          <RouterLink class="sc-btn sc-btn--pri" to="/buy">
            {{ t('选购产品') }}
          </RouterLink>
        </template>
        <template v-else-if="keyword.trim()">
          {{
            t('没有找到「{q}」。换个词，或者清空搜索。', { q: keyword.trim() })
          }}
        </template>
        <template v-else>{{ t('这个筛选下没有实例。') }}</template>
      </div>

      <footer class="il-foot">
        <span>{{ t('共 {n} {unit}', { n: rows.length, unit: t(unit) }) }}</span>
        <span v-if="count > all.length">
          {{
            t('这里共 {n} {unit}，这里只列出前 {max} {unit}', {
              max: LINE_MAX,
              n: count,
              unit: t(unit),
            })
          }}
        </span>
      </footer>
    </section>

    <RenewDialog v-model="renewOpen" :instance="renewTarget" />
    <TransferDialog
      v-model="transferOpen"
      :instance="transferTarget"
      @done="load()"
    />
  </div>
</template>

<style scoped>
/*
 * 2026-12 样稿：照小诺（Ant Design）的列表页——白卡片无边框、线条页签、
 * 表头浅灰加粗、操作列是主色文字链接；手机上每台实例排成一张卡片，不左右滑。
 */
.il {
  padding: 12px;
  font-size: 14px;
}

.il-head {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 4px 4px 12px;
}

.il-head h1 {
  font-size: 16px;
  font-weight: 600;
}

.il-sp {
  flex: 1;
}

/* 筛选页签：线条页签，字不加粗，间距 32px，数量跟在后面 */
.il-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 0 32px;
  padding: 0 24px;
  overflow: hidden;
  border-bottom: 1px solid #f0f0f0;
}

.il-filters button {
  padding: 12px 0;
  margin-bottom: -1px;
  color: rgb(0 0 0 / 88%);
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
  transition: color 0.2s;
}

.il-filters button:hover {
  color: hsl(var(--primary) / 80%);
}

.il-filters button b {
  margin-left: 4px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.il-filters button.on {
  color: hsl(var(--primary));
  text-shadow: 0 0 0.25px currentcolor;
  border-bottom-color: hsl(var(--primary));
}

.il-filters button.on b {
  color: inherit;
}

.il-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 16px 24px;
}

.il-search {
  width: 280px;
  max-width: 100%;
  height: 32px;
  padding: 4px 11px;
  color: inherit;
  outline: 0;
  background: #fff;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
  transition:
    border-color 0.2s,
    box-shadow 0.2s;
}

.il-search:hover {
  border-color: hsl(var(--primary) / 80%);
}

.il-search:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.il-search::placeholder {
  color: rgb(0 0 0 / 25%);
}

.il-scroll {
  overflow-x: auto;
}

.il .il-table {
  min-width: 1040px;
}

/* 没有主机的产品线（证书、通用类）列少，不用撑那么宽 */
.il .il-table.is-plain {
  min-width: 720px;
}

/*
 * 列出来的行里有暂停原因时，「状态」一列要多占 100 多像素（见 .il-why）。表格的最小宽度是按没有它算的，
 * 内容区比最小宽度窄时（常见的 1280、1366 宽的屏幕就是）不放宽的话，原因只剩六七个字宽、别的列也被挤窄。
 */
.il .il-table.has-why {
  min-width: 1140px;
}

/* 有暂停原因时名称列再让一点：1440 宽、第二列菜单展开时（内容区 1144）整张表刚好放下 */
.il .il-table.has-why .il-main {
  min-width: 170px;
}

.il .il-table.is-plain.has-why {
  min-width: 830px;
}

/* 中等密度的表格（上下 12、左右 8），首尾两列和卡片边缘留 24px（Ant Design 卡片里的表格） */
.il .il-table th,
.il .il-table td {
  padding-right: 8px;
  padding-left: 8px;
}

.il .il-table th:first-child,
.il .il-table td:first-child {
  padding-left: 24px;
}

.il .il-table th:last-child,
.il .il-table td:last-child {
  padding-right: 24px;
}

.il-check {
  width: 48px;
}

/* 名称可以折行，配置、IP、系统、到期这几列不折：「2 核 2 GB」被拆成三行很难看 */
.il-main {
  min-width: 190px;
}

/* 长名称（云服务器 ECS-Demo-C1795…）在连字符处折行，编号一行放下 */
.il-main .il-name {
  overflow-wrap: anywhere;
}

.il-main .sc-mono {
  white-space: nowrap;
}

.il-spec,
.il-ip,
.il-os,
.il-expire {
  white-space: nowrap;
}

.il-region {
  min-width: 56px;
}

/* 配置下面那行小字：最多 13 个字宽，再长的截断（全文在 title 里） */
.il-sub {
  max-width: 13em;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 系统写在 IP 下面一行（电脑）；系统名长的截断。单独的「系统」那一格只给手机卡片用 */
.il-os-line {
  max-width: 160px;
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  color: hsl(var(--muted-foreground));
}

.il-os-line :deep(.os) {
  display: inline;
}

.il-os-line :deep(.os-ic) {
  display: inline-grid;
  margin-right: 6px;
  vertical-align: -2px;
}

.il .il-table td.il-os {
  display: none;
}

.il-name {
  color: hsl(var(--primary));
}

/* 配置、地域、到期日不从中间折开（#110 S4） */
.il-nowrap {
  white-space: nowrap;
}

/* 客户备注（#110 A2）：一行，长的截断；不比编号宽太多，免得把配置那一列挤窄（#110 S4） */
.il-note {
  max-width: 12em;
  overflow: hidden;
  text-overflow: ellipsis;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.il-name:hover {
  color: hsl(var(--primary) / 80%);
}

/* 暂停原因：固定 10 个字宽、最多三行（后端的几句固定说明都放得下），再长的截断 */
.il-why {
  display: -webkit-box;
  width: 10em;
  margin-top: 2px;
  overflow: hidden;
  -webkit-line-clamp: 3;
  white-space: normal;
  -webkit-box-orient: vertical;
}

.il-sync {
  margin-top: 4px;
}

.il-copy {
  margin-left: 6px;
  color: hsl(var(--muted-foreground));
}

.il-copy:hover {
  color: hsl(var(--primary));
}

.il-acts {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: flex-end;
  white-space: nowrap;
}

.il-more {
  font-size: 14px;
  line-height: inherit;
}

.il-empty {
  padding: 56px 16px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.il-empty img {
  display: block;
  width: 96px;
  height: 96px;
  margin: 0 auto 8px;
  object-fit: contain;
}

.il-empty p:first-of-type {
  font-size: 15px;
  color: hsl(var(--foreground));
}

.il-empty .sc-btn {
  margin-top: 14px;
}

.il-foot {
  display: flex;
  gap: 16px;
  justify-content: flex-end;
  padding: 16px 24px;
  font-size: 14px;
  color: rgb(0 0 0 / 88%);
}

/*
 * 手机：表格拆成一台一张卡片。表头藏起来，每格前面用 data-label 写上列名；
 * 勾选框放左上角，状态标签放右上角，操作链接排在卡片底部。
 */
@media (width <= 640px) {
  .il {
    padding: 8px;
  }

  .il-head {
    flex-wrap: wrap;
    padding: 4px 4px 8px;
  }

  .il-filters {
    gap: 0 20px;
    padding: 0 16px;
  }

  .il-bar {
    padding: 12px 16px;
  }

  .il-search {
    width: 100%;
  }

  .il-scroll {
    overflow-x: visible;
  }

  .il .il-table,
  .il .il-table.is-plain,
  .il .il-table.has-why,
  .il .il-table.is-plain.has-why {
    min-width: 0;
  }

  .il .il-table thead {
    display: none;
  }

  .il .il-table,
  .il .il-table tbody {
    display: block;
  }

  .il .il-table tr {
    position: relative;
    display: block;
    padding: 14px 16px 0;
    border-top: 1px solid #f0f0f0;
  }

  .il .il-table tr.is-selected {
    background: hsl(var(--primary) / 4%);
  }

  /* 卡片里不再要整行悬停底色 */
  .il .il-table tbody tr:hover td,
  .il .il-table tbody tr.is-selected td {
    background: none;
  }

  .il .il-table td,
  .il .il-table td:first-child,
  .il .il-table td:last-child {
    display: flex;
    gap: 2px 12px;
    align-items: baseline;
    max-width: none;
    padding: 3px 0;
    border: 0;
  }

  .il .il-table td[data-label]::before {
    flex: none;
    width: 4.5em;
    font-size: 13px;
    color: hsl(var(--muted-foreground));
    content: attr(data-label);
  }

  /* 每格右边的值：主值、小字说明叠成一列 */
  .il .il-table td[data-label] {
    flex-wrap: wrap;
  }

  .il .il-table td[data-label] > div {
    flex-basis: 100%;
    padding-left: calc(4.5em + 12px);
    margin-top: 0;
  }

  .il .il-table td.il-spec,
  .il .il-table td.il-ip,
  .il .il-table td.il-os,
  .il .il-table td.il-expire {
    white-space: normal;
  }

  /* 手机卡片：系统还是单独一行，IP 下面那行不要；配置的小字不截断 */
  .il .il-table td.il-os {
    display: flex;
  }

  .il .il-table td.il-ip > .il-os-line {
    display: none;
  }

  .il-sub {
    max-width: none;
    white-space: normal;
  }

  .il .il-table td.il-check {
    position: absolute;
    top: 16px;
    left: 16px;
    width: auto;
    padding: 0;
  }

  .il .il-table:not(.is-plain) td.il-main {
    padding-left: 28px;
  }

  .il .il-table td.il-main {
    display: block;
    min-width: 0;
    padding-right: 72px;
    margin-bottom: 6px;
  }

  .il .il-table td.il-state {
    position: absolute;
    top: 14px;
    right: 16px;
    display: block;
    max-width: 50%;
    padding: 0;
    text-align: right;
  }

  /* 有暂停原因、同步中提示的行：状态放回正文里，不浮在右上角挡住名称 */
  .il .il-table td.il-state:has(.il-why, .il-sync) {
    position: static;
    max-width: none;
    padding: 3px 0;
    text-align: left;
  }

  .il .il-table td.il-ops {
    display: block;
    padding: 10px 0 12px;
    margin-top: 10px;
    border-top: 1px dashed #f0f0f0;
  }

  .il-acts {
    flex-wrap: wrap;
    gap: 8px 20px;
    justify-content: flex-start;
  }

  .il-why {
    width: auto;
  }
}
</style>

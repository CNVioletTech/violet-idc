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
import { groupIconUrl, iconUrl, isMachineKind, useLine } from '#/console/lines';
import { featureOn } from '#/console/site';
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
 * 实例列表。对应原型 reports/console-instance-2026-11.prototype.html 第一屏。
 *
 * 一次把这条业务线下进行中的实例全取回来（上限见 LINE_MAX），筛选和搜索在前端做——
 * 页签上的数量要同时算出来，分页取就算不了。
 *
 * 各条实例类业务线共用这一页：按业务线筛是后端做的（api/instance.ts 的 listLineInstances），
 * 一条线下的各个开通渠道合在一起列。页面挂在哪条线下面，链接就回到哪条线。页面样式决定显示哪些列：
 * 云主机、物理机、裸金属有 IP、系统和电源操作；证书和通用类没有主机，这几样不显示。
 * 刚付款还没开好的（开通中）只能看，开关机、续费、过户都不给。
 */
type Filter = 'all' | 'soon' | ViewState;

/** 这一页挂在哪条业务线下面：地址第一段是业务线的 key（vm、cl-3） */
const { base, group, key: lineKey } = useLine();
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
  specSummary(it.specs) || hostSpec(briefs.value.get(it.id)).summary;
/** 没有主机的产品线没有「运行」一说，正常状态叫「服务中」 */
const stateText = (it: Instance) =>
  !machine.value && stateOf(it) === 'running'
    ? '服务中'
    : STATE_TEXT[stateOf(it)];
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

async function load() {
  loading.value = true;
  try {
    // 这条产品线下的实例和它们的主机信息（IP、系统、电源态）
    const d = await listLineInstances(lineKey.value);
    briefs.value = d.briefs;
    all.value = d.list;
    count.value = d.count;
  } catch {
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

async function rowPower(it: Instance) {
  const action: PowerAction = stateOf(it) === 'off' ? 'start' : 'stop';
  if (action === 'stop') {
    try {
      await ElMessageBox.confirm(
        `「${it.name}」关机后服务会中断，计费不会停止。`,
        '关机',
        {
          cancelButtonText: '取消',
          confirmButtonText: '关机',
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
    ElMessage.success(`${it.name} 已${POWER_TEXT[action]}`);
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    const next = new Set(busy.value);
    next.delete(it.id);
    busy.value = next;
  }
}

/** 批量电源操作：逐台执行，状态不符的跳过，最后汇总成功、跳过、失败各几台 */
async function batchPower(action: 'reboot' | 'start' | 'stop') {
  const picked = all.value.filter((it) => selected.value.has(it.id));
  const fits = (it: Instance) => {
    const s = stateOf(it);
    return action === 'start' ? s === 'off' : s === 'running';
  };
  const todo = picked.filter((i) => fits(i));
  const skipped = picked.length - todo.length;
  if (todo.length === 0) {
    ElMessage.info(
      `选中的 ${picked.length} 台都不能${POWER_TEXT[action]}（状态不符）`,
    );
    return;
  }
  try {
    await ElMessageBox.confirm(
      `对 ${todo.length} 台实例执行「${POWER_TEXT[action]}」？${
        skipped > 0 ? `另有 ${skipped} 台状态不符，会跳过。` : ''
      }`,
      `批量${POWER_TEXT[action]}`,
      {
        cancelButtonText: '取消',
        confirmButtonText: POWER_TEXT[action],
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
  const parts = [`${ok} 台已${POWER_TEXT[action]}`];
  if (skipped > 0) parts.push(`${skipped} 台跳过`);
  if (failed.length > 0)
    parts.push(`${failed.length} 台失败：${failed.join('、')}`);
  ElMessage[failed.length > 0 ? 'warning' : 'success'](parts.join('，'));
}

async function openConsole(it: Instance) {
  // 先同步开一个空窗口再填地址：等接口返回后再 window.open 会被浏览器当成弹窗拦掉
  const win = window.open('', '_blank');
  try {
    const url = await getConsoleUrl(it.id);
    if (url && win) win.location.href = url;
    else win?.close();
    if (!url) ElMessage.warning('这台实例暂时不能远程登录');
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
    .then(() => ElMessage.success(`已复制 ${text}`))
    .catch(() => ElMessage.warning('复制失败，请手动选择复制'));
}

onMounted(load);
// 各条产品线共用这个组件：从一条线直接点到另一条线时组件不会重建，要自己重新取
watch(lineKey, () => {
  filter.value = 'all';
  keyword.value = '';
  selected.value = new Set();
  load();
});
</script>

<template>
  <div class="il">
    <header class="il-head">
      <h1>{{ pageTitle }}</h1>
      <span class="sc-muted sc-small">{{ lineTitle }}</span>
      <span class="il-sp"></span>
      <button class="sc-btn" type="button" @click="load">刷新</button>
      <RouterLink class="sc-btn sc-btn--pri" to="/buy">选购产品</RouterLink>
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
          {{ f.text }}<b>{{ counts[f.key] }}</b>
        </button>
      </div>

      <div class="il-bar">
        <input
          v-model="keyword"
          aria-label="搜索实例"
          class="il-search"
          :placeholder="machine ? '按名称、编号或 IP 搜索' : '按名称或编号搜索'"
        />
        <span class="il-sp"></span>
        <template v-if="machine">
          <span v-if="selected.size > 0" class="sc-muted sc-small">
            已选 {{ selected.size }} {{ unit }}
          </span>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="selected.size === 0"
            type="button"
            @click="batchPower('start')"
          >
            开机
          </button>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="selected.size === 0"
            type="button"
            @click="batchPower('stop')"
          >
            关机
          </button>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="selected.size === 0"
            type="button"
            @click="batchPower('reboot')"
          >
            重启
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
                  aria-label="全选"
                  :checked="allChecked"
                  type="checkbox"
                  @change="
                    toggleAll(($event.target as HTMLInputElement).checked)
                  "
                />
              </th>
              <th>名称 / 编号</th>
              <th>状态</th>
              <th>{{ machine ? '配置' : '商品' }}</th>
              <th v-if="machine">公网 IP</th>
              <th v-if="machine">系统</th>
              <th v-if="machine">地域</th>
              <th>到期</th>
              <th class="is-right">操作</th>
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
                  :aria-label="`选择 ${it.name}`"
                  :checked="selected.has(it.id)"
                  type="checkbox"
                  @change="
                    toggle(it.id, ($event.target as HTMLInputElement).checked)
                  "
                />
              </td>
              <td>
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
                  备注：{{ customerNote(it) }}
                </div>
              </td>
              <td>
                <span
                  class="sc-tag"
                  :class="`sc-tag--${stateOf(it)}`"
                  :title="suspendReason(it) || undefined"
                >
                  {{ stateText(it) }}
                </span>
                <!-- 已暂停的写明原因（#100）：小字，最多两行，再长的截断，鼠标停上去或点进详情看全文 -->
                <div
                  v-if="suspendReason(it)"
                  class="sc-muted sc-small il-why"
                  :title="suspendReason(it)"
                >
                  {{ suspendReason(it) }}
                </div>
                <!-- 本地已恢复 / 已变配、上游还没同步好（2.6.0.0）：另起一行标「同步中」，鼠标停上去看说明，详情页写全 -->
                <div v-if="syncPending(it)" class="il-sync">
                  <span
                    class="sc-tag sc-tag--syncing"
                    :title="syncPending(it)!.tip"
                  >
                    {{ syncPending(it)!.text }}
                  </span>
                </div>
              </td>
              <td>
                <!-- 「4 核 8 GB」不从中间折开（#110 S4）；认不出规格时是商品名，照常换行 -->
                <span v-if="specOf(it)" class="il-nowrap">{{
                  specOf(it)
                }}</span>
                <template v-else>{{ it.product_name }}</template>
                <div class="sc-muted sc-small">
                  {{ specOf(it) ? it.product_name : specDetail(it.specs) }}
                </div>
              </td>
              <td v-if="machine">
                <template v-if="briefs.get(it.id)?.main_ip">
                  <span class="sc-mono">{{ briefs.get(it.id)!.main_ip }}</span>
                  <button
                    class="sc-link sc-small il-copy"
                    type="button"
                    @click="copy(briefs.get(it.id)!.main_ip)"
                  >
                    复制
                  </button>
                </template>
                <span v-else class="sc-muted">未分配</span>
              </td>
              <td v-if="machine">
                <OsIcon :name="briefs.get(it.id)?.os_name" />
                <span v-if="!briefs.get(it.id)?.os_name" class="sc-muted"
                  >未知</span
                >
              </td>
              <td v-if="machine">
                <!-- 地域前的国旗（#110 A11）：后端给了国家代码才画；国旗和名字不折开（#110 S4） -->
                <span class="il-nowrap"
                  ><RegionFlag :code="it.region_country_code" />{{
                    it.domain_name || '默认'
                  }}</span
                >
                <!-- 买的是哪条线路（第三步一期）；没归线路的和原来一样 -->
                <div v-if="it.route_name" class="sc-muted sc-small">
                  {{ it.route_name }}
                </div>
              </td>
              <td>
                <span class="il-nowrap">{{
                  fmtDate(it.expire_at) || '长期'
                }}</span>
                <div v-if="expireHint(it)">
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${expireHint(it)!.kind}`"
                  >
                    {{ expireHint(it)!.text }}
                  </span>
                </div>
              </td>
              <td>
                <div class="il-acts">
                  <button
                    v-if="machine"
                    class="sc-link"
                    :disabled="
                      stateOf(it) !== 'running' && stateOf(it) !== 'rescue'
                    "
                    type="button"
                    @click="openConsole(it)"
                  >
                    远程登录
                  </button>
                  <button
                    class="sc-link"
                    :disabled="it.billing_type !== 1 || it.status === 0"
                    type="button"
                    @click="openRenew(it)"
                  >
                    续费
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
                    {{ stateOf(it) === 'off' ? '开机' : '关机' }}
                  </button>
                  <RouterLink
                    class="sc-link"
                    :to="`${base}/instances/${it.id}`"
                  >
                    管理
                  </RouterLink>
                  <!-- 不常用的操作收进「更多」：一行摆五个链接会把名称、地域挤得换行 -->
                  <ElDropdown
                    v-if="canTransfer && it.status !== 0"
                    trigger="click"
                    @command="openTransfer(it)"
                  >
                    <button
                      :aria-label="`${it.name} 的更多操作`"
                      class="sc-link il-more"
                      type="button"
                    >
                      更多
                    </button>
                    <template #dropdown>
                      <ElDropdownMenu>
                        <ElDropdownItem command="transfer">过户</ElDropdownItem>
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
          <p>还没有{{ lineTitle || '实例' }}</p>
          <p class="sc-small">选购产品并付款后，几分钟内开通，会出现在这里。</p>
          <RouterLink class="sc-btn sc-btn--pri" to="/buy">选购产品</RouterLink>
        </template>
        <template v-else-if="keyword.trim()">
          没有找到「{{ keyword.trim() }}」。换个词，或者清空搜索。
        </template>
        <template v-else>这个筛选下没有实例。</template>
      </div>

      <footer class="il-foot">
        <span>共 {{ rows.length }} {{ unit }}</span>
        <span v-if="count > all.length">
          这里共 {{ count }} {{ unit }}，这里只列出前 {{ LINE_MAX }}
          {{ unit }}
        </span>
      </footer>
    </section>

    <RenewDialog v-model="renewOpen" :instance="renewTarget" />
    <TransferDialog
      v-model="transferOpen"
      :instance="transferTarget"
      @done="load"
    />
  </div>
</template>

<style scoped>
.il {
  padding: 16px;
  font-size: 14px;
}

.il-head {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 12px;
}

.il-head h1 {
  font-size: 18px;
  font-weight: 600;
}

.il-sp {
  flex: 1;
}

.il-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  padding: 10px 12px 0;
  overflow: hidden;
  border-bottom: 1px solid hsl(var(--border));
}

.il-filters button {
  padding: 8px 12px;
  margin-bottom: -1px;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
}

.il-filters button b {
  margin-left: 4px;
  font-weight: 400;
}

.il-filters button.on {
  font-weight: 600;
  color: hsl(var(--primary));
  border-bottom-color: hsl(var(--primary));
}

.il-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 12px;
}

.il-search {
  width: 260px;
  max-width: 100%;
  height: 32px;
  padding: 0 10px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.il-search:focus {
  border-color: hsl(var(--primary));
}

.il-scroll {
  overflow-x: auto;
}

.il-table {
  min-width: 1040px;
}

/* 没有主机的产品线（证书、通用类）列少，不用撑那么宽 */
.il-table.is-plain {
  min-width: 720px;
}

/*
 * 列出来的行里有暂停原因时，「状态」一列要多占 100 多像素（见 .il-why）。表格的最小宽度是按没有它算的，
 * 内容区比最小宽度窄时（常见的 1280、1366 宽的屏幕就是）不放宽的话，原因只剩六七个字宽、别的列也被挤窄。
 */
.il-table.has-why {
  min-width: 1150px;
}

.il-table.is-plain.has-why {
  min-width: 830px;
}

.il-check {
  width: 36px;
}

.il-check input {
  width: 14px;
  height: 14px;
  accent-color: hsl(var(--primary));
}

.il-name {
  font-weight: 600;
  color: hsl(var(--foreground));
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
  color: hsl(var(--primary));
}

/* 暂停原因：固定 14 个字宽、最多两行（后端的几句固定说明都放得下），再长的截断 */
.il-why {
  display: -webkit-box;
  width: 14em;
  margin-top: 2px;
  overflow: hidden;
  -webkit-line-clamp: 2;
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
  justify-content: space-between;
  padding: 10px 12px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  border-top: 1px solid hsl(var(--border));
}
</style>

<script lang="ts" setup>
import type { BriefMap, ViewState } from './parts/shared';

import type { Activity } from '#/api/activity';
import type { Instance } from '#/api/instance';

import { computed, onMounted, ref, watch } from 'vue';

import { listActivities } from '#/api/activity';
import { lineQuery, listLineInstances } from '#/api/instance';
import { t } from '#/console/i18n';
import {
  groupIconUrl,
  iconUrl,
  isMachineKind,
  lineGroups,
  useLine,
} from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import RenewDialog from '#/views/billing/parts/renew-dialog.vue';

import { activityAction, actorName, expireHintText } from './activity-text';
import OsIcon from './parts/os-icon.vue';
import {
  daysLeft,
  expireHint,
  fmtDate,
  specSummary,
  STATE_TEXT,
  viewState,
} from './parts/shared';

/**
 * 一条业务线的总览：有多少、各是什么状态、哪些快到期、最近开通了哪些、最近做过什么操作。
 * 各条实例类业务线共用这一页，挂在哪条线下面就看哪条线的（线下的各个开通渠道合在一起）。
 *
 * 数量是后端按业务线筛出来的总数；状态分布、到期、最近开通从实例列表（listLineInstances）算；
 * 最近操作取这条线的操作记录前几条。
 *
 * 文案走 t('中文原文')（console/i18n.ts）；状态名（parts/shared.ts 的 STATE_TEXT）留中文原文，显示时再包 t()。
 * 量词（台 / 张 / 个）英文里不说：带 {unit} 的句子英文不用这个占位符，单独显示量词的地方英文是空的。
 *
 * 页签缓存（console/tab-cache.ts）：页面被缓存着时全局地址在变，所以这一页是哪条线的认它自己打开时的地址（line），
 * 不跟着全局地址走；切回来悄悄重取一次。
 */
const { key: routeLine } = useLine();
/** 这一页自己的产品线：页面打开时地址上的那条 */
const line = ref(routeLine.value);
const base = computed(() => `/${line.value}`);
/** 这一页的路由只在产品线存在时才有；万一对不上（比如后台刚隐藏了这条线）给个不出错的空壳 */
const group = computed(
  () =>
    lineGroups.value.find((g) => g.key === line.value) ?? {
      icon: 'icons-product-5',
      items: [],
      key: line.value,
      short: '',
      title: '',
    },
);
/** 这条线的名字，按当前语言（内置的几条线词表里有，管理员自己起的名字按原样） */
const title = computed(() => t(group.value.title));
/** 量词：证书论「张」，机器论「台」 */
const unit = computed(() => t(group.value.unit ?? '台'));
/** 菜单里实例列表那一页叫什么（实例 / 我的证书） */
const listTitle = computed(() =>
  t(group.value.items.find((i) => i.page === 'instances')?.title ?? '实例'),
);
/** 有主机的业务线（云主机、物理机、裸金属）才有「运行中 / 已关机」的说法 */
const machine = computed(() => isMachineKind(group.value.kind));

const loading = ref(true);
/** 这条线下的总数（后端给的） */
const count = ref(0);
const all = ref<Instance[]>([]);
const briefs = ref<BriefMap>(new Map());
const acts = ref<Activity[]>([]);

/** quiet：切回页签时的悄悄刷新——不转圈，取不到就留着原来的 */
async function load(quiet = false) {
  if (!quiet) loading.value = true;
  loadActs(quiet);
  try {
    const d = await listLineInstances(line.value);
    all.value = d.list;
    briefs.value = d.briefs;
    count.value = d.count;
  } catch {
    if (quiet) return;
    all.value = [];
    briefs.value = new Map();
    count.value = 0;
  } finally {
    loading.value = false;
  }
}

/** 最近操作：这条线的操作记录前 6 条。取不到就不显示这一块 */
async function loadActs(quiet = false) {
  if (!line.value) {
    acts.value = [];
    return;
  }
  try {
    const d = await listActivities(1, 6, lineQuery(line.value), true);
    acts.value = d.list;
  } catch {
    if (!quiet) acts.value = [];
  }
}

/* ---------- 运行状态分布 ---------- */
const STATES: Array<{ color: string; key: ViewState }> = [
  { color: '#1677ff', key: 'provisioning' },
  { color: '#52c41a', key: 'running' },
  { color: '#bfbfbf', key: 'off' },
  { color: '#faad14', key: 'suspended' },
  { color: '#ff4d4f', key: 'expired' },
];
const stateOf = (it: Instance) =>
  viewState(it, briefs.value.get(it.id)?.power_status);
/** 没有主机的产品线：不列「已关机」，正常状态叫「服务中」 */
const stateText = (key: ViewState) =>
  t(!machine.value && key === 'running' ? '服务中' : STATE_TEXT[key]);

const R = 42;
const LEN = 2 * Math.PI * R;
/** 各状态的数量，和它在圆环上占的那一段 */
const states = computed(() => {
  const total = all.value.length;
  let offset = 0;
  const provisioning = all.value.some((it) => it.status === 0);
  // 「开通中」只在有刚买的机器时列出来，平时不占一行
  const shown = STATES.filter(
    (s) =>
      (machine.value || s.key !== 'off') &&
      (provisioning || s.key !== 'provisioning'),
  );
  return shown.map((s) => {
    const n = all.value.filter((it) => stateOf(it) === s.key).length;
    const seg = total > 0 ? (n / total) * LEN : 0;
    const row = {
      ...s,
      count: n,
      dash: `${seg} ${LEN - seg}`,
      offset: -offset,
      percent: total > 0 ? Math.round((n / total) * 100) : 0,
      text: stateText(s.key),
    };
    offset += seg;
    return row;
  });
});
const running = computed(
  () => states.value.find((s) => s.key === 'running')?.count ?? 0,
);

/* ---------- 即将到期 ---------- */
const WINDOW = 30;
/** 未来 30 天内到期的，加上已经过期还没处理的，最急的排前面 */
const dues = computed(() =>
  all.value
    .map((it) => ({ days: daysLeft(it.expire_at), it }))
    .filter(
      (x): x is { days: number; it: Instance } =>
        x.days !== null &&
        x.days <= WINDOW &&
        x.it.status !== 4 &&
        x.it.status !== 0,
    )
    .toSorted((a, b) => a.days - b.days),
);
const soon = computed(
  () => dues.value.filter((d) => d.days >= 0 && d.days <= 7).length,
);
/** 7 天内到期、又没开自动续费的：不处理就会停机 */
const urgent = computed(
  () =>
    dues.value.filter((d) => d.days >= 0 && d.days <= 7 && !d.it.auto_renew)
      .length,
);
const expired = computed(() => dues.value.filter((d) => d.days < 0).length);
const manual = computed(
  () => all.value.filter((it) => it.status === 1 && !it.auto_renew).length,
);

/* ---------- 最近开通 ---------- */
const recent = computed(() =>
  all.value
    .filter((it) => it.start_at || it.created_at)
    .toSorted(
      (a, b) =>
        new Date(b.start_at || b.created_at).getTime() -
        new Date(a.start_at || a.created_at).getTime(),
    )
    .slice(0, 6),
);

const nameOf = (it: Instance) => it.name || it.instance_no || `#${it.id}`;

const renewTarget = ref<Instance | null>(null);
const renewOpen = ref(false);
function renew(it: Instance) {
  renewTarget.value = it;
  renewOpen.value = true;
}

onMounted(() => load());
// 页签缓存着这一页时（客户在看别的页签）它还活着：切回来悄悄重新取一次
const { isMine } = useTabPage(() => load(true));
// 各条线共用这个组件：从一条线的总览直接点到另一条线时组件要是没重建，自己换线重新取
watch(routeLine, (k) => {
  // 地址已经不是这一页的了（客户切到了别的页签）：不是换线，别拿别的页面的地址去取数
  // 切回这一页时地址上的线变回自己这条，也不算换线（上面已经悄悄重取过了）
  if (!isMine() || k === line.value) return;
  line.value = k;
  load();
});
</script>

<template>
  <div class="pg lo">
    <header class="pg-head">
      <img alt="" class="lo-ic" :src="groupIconUrl(group)" />
      <h1>{{ title }}</h1>
      <span class="sc-muted sc-small">{{ t('总览') }}</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load()">
        {{ t('刷新') }}
      </button>
      <RouterLink class="sc-btn" :to="`${base}/instances`">
        {{ listTitle }}
      </RouterLink>
      <RouterLink class="sc-btn sc-btn--pri" to="/buy">
        {{ t('选购产品') }}
      </RouterLink>
    </header>

    <div v-loading="loading" class="lo-body">
      <section v-if="!loading && all.length === 0" class="sc-card pg-empty">
        <img alt="" :src="groupIconUrl(group)" />
        <p>{{ t('还没有{title}', { title }) }}</p>
        <p class="sc-small">
          {{ t('买了之后，数量、运行状态和到期情况会显示在这里。') }}
        </p>
        <RouterLink class="sc-btn sc-btn--pri" to="/buy">
          {{ t('选购产品') }}
        </RouterLink>
      </section>

      <template v-else-if="all.length > 0">
        <div class="lo-top">
          <section class="sc-card lo-count">
            <div>
              <div class="lo-k">{{ t('{title}数量', { title }) }}</div>
              <div class="lo-num">
                {{ count }}<small v-if="unit">{{ unit }}</small>
              </div>
              <div class="sc-muted sc-small">
                {{
                  machine
                    ? t('运行中 {n} {unit}', { n: running, unit })
                    : t('服务中 {n} {unit}', { n: running, unit })
                }}<template v-if="soon > 0">{{
                  t('，7 天内到期 {n} {unit}', { n: soon, unit })
                }}</template>
              </div>
            </div>
            <img alt="" :src="groupIconUrl(group)" />
          </section>

          <section class="sc-card lo-state">
            <h2>{{ t('运行状态') }}</h2>
            <div class="lo-state-in">
              <svg aria-hidden="true" viewBox="0 0 100 100">
                <circle class="lo-ring" cx="50" cy="50" :r="R" />
                <circle
                  v-for="s in states"
                  :key="s.key"
                  cx="50"
                  cy="50"
                  fill="none"
                  :r="R"
                  :stroke="s.color"
                  :stroke-dasharray="s.dash"
                  :stroke-dashoffset="s.offset"
                  stroke-width="12"
                  transform="rotate(-90 50 50)"
                />
                <text class="lo-ring-n" x="50" :y="unit ? 50 : 54">
                  {{ all.length }}
                </text>
                <text v-if="unit" class="lo-ring-u" x="50" y="64">
                  {{ unit }}
                </text>
              </svg>
              <ul>
                <li v-for="s in states" :key="s.key">
                  <i :style="{ background: s.color }"></i>
                  <span>{{ s.text }}</span>
                  <b>{{ s.count }}</b>
                  <span class="sc-muted sc-small">{{ s.percent }}%</span>
                </li>
              </ul>
            </div>
          </section>

          <section class="sc-card lo-care">
            <h2>{{ t('需要留意') }}</h2>
            <RouterLink class="lo-care-row" to="/billing/renewals">
              <img alt="" :src="iconUrl('icons-promo-5')" />
              <span>
                <b :class="{ hot: urgent > 0 }">{{ urgent }}</b>
                <span class="sc-muted sc-small">
                  {{ t('7 天内到期，没开自动续费') }}
                </span>
              </span>
              <span class="lo-go">{{ t('去续费') }}</span>
            </RouterLink>
            <RouterLink class="lo-care-row" to="/billing/renewals">
              <img alt="" :src="iconUrl('icons-promo-2')" />
              <span>
                <b :class="{ hot: expired > 0 }">{{ expired }}</b>
                <span class="sc-muted sc-small">
                  {{ t('已过期，还没续费') }}
                </span>
              </span>
              <span class="lo-go">{{ t('去处理') }}</span>
            </RouterLink>
            <RouterLink class="lo-care-row" :to="`${base}/instances`">
              <img alt="" :src="iconUrl('icons-feature-5')" />
              <span>
                <b>{{ manual }}</b>
                <span class="sc-muted sc-small">
                  {{ t('服务中的没开自动续费') }}
                </span>
              </span>
              <span class="lo-go">{{ t('去设置') }}</span>
            </RouterLink>
          </section>
        </div>

        <div class="lo-two">
          <section class="sc-card">
            <header class="lo-head">
              <h2>
                {{ t('即将到期')
                }}<small>{{
                  t('未来 {n} 天，含已过期的', { n: WINDOW })
                }}</small>
              </h2>
              <RouterLink to="/billing/renewals">
                {{ t('续费管理') }}
              </RouterLink>
            </header>
            <div v-if="dues.length > 0" class="pg-scroll">
              <table class="sc-table sc-cards">
                <thead>
                  <tr>
                    <th>{{ listTitle }}</th>
                    <th>{{ t('到期时间') }}</th>
                    <th>{{ t('状态') }}</th>
                    <th class="is-right">{{ t('操作') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="d in dues" :key="d.it.id">
                    <td class="c-main">
                      <RouterLink
                        class="lo-name"
                        :to="`${base}/instances/${d.it.id}`"
                      >
                        {{ nameOf(d.it) }}
                      </RouterLink>
                      <div class="sc-muted sc-small">
                        {{ briefs.get(d.it.id)?.main_ip || d.it.product_name }}
                      </div>
                    </td>
                    <td :data-label="t('到期时间')">
                      <span>{{ fmtDate(d.it.expire_at) }}</span>
                    </td>
                    <td class="c-state">
                      <span
                        v-if="expireHint(d.it)"
                        class="sc-hint"
                        :class="`sc-hint--${expireHint(d.it)!.kind}`"
                      >
                        {{ expireHintText(d.it) }}
                      </span>
                      <span v-else class="sc-muted">{{
                        t('{n} 天后到期', { n: d.days })
                      }}</span>
                    </td>
                    <td class="is-right c-ops">
                      <div class="pg-acts">
                        <button
                          class="sc-link"
                          type="button"
                          @click="renew(d.it)"
                        >
                          {{ t('续费') }}
                        </button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-else class="lo-quiet">
              {{ t('未来 {n} 天没有要到期的{title}。', { n: WINDOW, title }) }}
            </p>
          </section>

          <section class="sc-card">
            <header class="lo-head">
              <h2>{{ t('最近开通') }}</h2>
              <RouterLink :to="`${base}/instances`">{{ t('全部') }}</RouterLink>
            </header>
            <ul class="lo-feed">
              <li v-for="it in recent" :key="it.id">
                <OsIcon
                  v-if="briefs.get(it.id)?.os_name"
                  bare
                  :name="briefs.get(it.id)?.os_name"
                  :size="28"
                />
                <img
                  v-else
                  alt=""
                  class="lo-feed-ic"
                  :src="groupIconUrl(group)"
                />
                <span class="lo-feed-main">
                  <RouterLink
                    class="lo-name"
                    :to="`${base}/instances/${it.id}`"
                  >
                    {{ nameOf(it) }}
                  </RouterLink>
                  <span class="sc-muted sc-small">
                    {{ specSummary(it.specs, t) || it.product_name
                    }}<template v-if="briefs.get(it.id)?.os_name">
                      · {{ briefs.get(it.id)?.os_name }}</template
                    >
                  </span>
                </span>
                <span class="sc-tag" :class="`sc-tag--${stateOf(it)}`">
                  {{ stateText(stateOf(it)) }}
                </span>
                <time class="sc-muted sc-small">{{
                  fmtDate(it.start_at || it.created_at)
                }}</time>
              </li>
            </ul>
          </section>
        </div>

        <section v-if="acts.length > 0" class="sc-card lo-acts">
          <header class="lo-head">
            <h2>{{ t('最近操作') }}</h2>
            <RouterLink :to="`${base}/activities`">
              {{ t('全部操作记录') }}
            </RouterLink>
          </header>
          <div class="pg-scroll">
            <table class="sc-table sc-cards" style="min-width: 640px">
              <thead>
                <tr>
                  <th>{{ t('时间') }}</th>
                  <th>{{ listTitle }}</th>
                  <th>{{ t('操作') }}</th>
                  <th>{{ t('结果') }}</th>
                  <th>{{ t('操作人') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in acts" :key="a.id">
                  <td class="lo-time" :data-label="t('时间')">
                    <span>{{ fmtDate(a.created_at, true) }}</span>
                  </td>
                  <td :data-label="listTitle">
                    <RouterLink
                      v-if="a.instance.owned"
                      class="lo-name"
                      :to="`${base}/instances/${a.instance.id}`"
                    >
                      {{ a.instance.name || a.instance.instance_no }}
                    </RouterLink>
                    <span v-else class="sc-muted">{{
                      t('已转出 #{id}', { id: a.instance.id })
                    }}</span>
                  </td>
                  <td :data-label="t('操作')">
                    <span>{{ activityAction(a) }}</span>
                  </td>
                  <td class="c-state">
                    <span
                      class="sc-hint"
                      :class="
                        a.result === 'ok' ? 'sc-hint--auto' : 'sc-hint--expired'
                      "
                    >
                      {{ a.result === 'ok' ? t('成功') : t('失败') }}
                    </span>
                  </td>
                  <td :data-label="t('操作人')">
                    <span>{{ actorName(a) }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>
    </div>

    <RenewDialog v-model="renewOpen" :instance="renewTarget" />
  </div>
</template>

<style scoped>
.lo {
  font-variant-numeric: tabular-nums;
}

.lo-ic {
  width: 28px;
  height: 28px;
  object-fit: contain;
}

.lo-body {
  min-height: 240px;
}

.lo-top {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.25fr) minmax(0, 1.25fr);
  gap: 16px;
  margin-bottom: 16px;
}

.lo-top h2,
.lo-head h2 {
  font-size: 16px;
  font-weight: 600;
}

/* 数量块：白卡片无底色，数字大、右边一张产品图 */
.lo-count {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 20px 24px;
}

.lo-k {
  color: var(--sc-text-2);
}

.lo-num {
  margin: 4px 0;
  font-size: 38px;
  font-weight: 600;
  line-height: 1.2;
}

.lo-num small {
  margin-left: 6px;
  font-size: 14px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.lo-count img {
  flex: none;
  width: 96px;
  height: 96px;
  object-fit: contain;
}

.lo-state,
.lo-care {
  padding: 20px 24px 16px;
}

.lo-state-in {
  display: flex;
  gap: 24px;
  align-items: center;
  padding-top: 12px;
}

.lo-state svg {
  flex: none;
  width: 116px;
  height: 116px;
}

.lo-ring {
  fill: none;
  stroke: var(--sc-split);
  stroke-width: 12;
}

.lo-ring-n {
  font-size: 22px;
  font-weight: 600;
  dominant-baseline: middle;
  text-anchor: middle;
  fill: hsl(var(--foreground));
}

.lo-ring-u {
  font-size: 9px;
  dominant-baseline: middle;
  text-anchor: middle;
  fill: hsl(var(--muted-foreground));
}

.lo-state ul {
  flex: 1;
  min-width: 0;
}

.lo-state li {
  display: grid;
  grid-template-columns: 10px minmax(0, 1fr) auto 40px;
  gap: 8px;
  align-items: center;
  padding: 5px 0;
}

.lo-state li i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.lo-state li b {
  font-weight: 600;
}

.lo-state li span:last-child {
  text-align: right;
}

.lo-care-row {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 10px 0;
  color: hsl(var(--foreground));
  border-top: 1px solid var(--sc-split);
}

.lo-care h2 + .lo-care-row {
  margin-top: 8px;
  border-top: 0;
}

.lo-care-row img {
  flex: none;
  width: 34px;
  height: 34px;
  object-fit: contain;
}

.lo-care-row > span:nth-child(2) {
  display: flex;
  flex: 1;
  gap: 8px;
  align-items: baseline;
  min-width: 0;
}

.lo-care-row b {
  flex: none;
  min-width: 22px;
  font-size: 20px;
  font-weight: 600;
  line-height: 1.2;
}

.lo-care-row b.hot {
  color: var(--sc-err);
}

.lo-go {
  flex: none;
  color: hsl(var(--primary));
}

.lo-care-row:hover .lo-go {
  color: hsl(var(--primary) / 80%);
}

.lo-two {
  display: grid;
  grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.lo-acts {
  margin-top: 16px;
}

.lo-head {
  display: flex;
  gap: 12px;
  align-items: baseline;
  justify-content: space-between;
  padding: 16px 24px 12px;
}

.lo-head h2 small {
  margin-left: 8px;
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.lo-head a {
  flex: none;
  color: hsl(var(--primary));
}

.lo-head a:hover,
.lo-name:hover {
  color: hsl(var(--primary) / 80%);
}

.lo-name {
  color: hsl(var(--primary));
}

.lo-time {
  white-space: nowrap;
}

.lo-quiet {
  padding: 28px 24px 32px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.lo-feed {
  padding: 0 24px 8px;
}

.lo-feed li {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 10px 0;
  border-top: 1px solid var(--sc-split);
}

.lo-feed li:first-child {
  border-top: 0;
}

.lo-feed-ic {
  flex: none;
  width: 28px;
  height: 28px;
  object-fit: contain;
}

.lo-feed-main {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.lo-feed-main span,
.lo-feed-main a {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lo-feed .sc-tag,
.lo-feed time {
  flex: none;
}

@media (width <= 1100px) {
  .lo-top {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }

  .lo-count {
    grid-column: 1 / -1;
  }

  .lo-two {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (width <= 700px) {
  .lo-top {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    margin-bottom: 8px;
  }

  .lo-two {
    gap: 8px;
  }

  .lo-acts {
    margin-top: 8px;
  }

  .lo-count,
  .lo-state,
  .lo-care {
    padding: 16px;
  }

  .lo-count img {
    width: 72px;
    height: 72px;
  }

  .lo-state-in {
    gap: 16px;
  }

  .lo-state svg {
    width: 96px;
    height: 96px;
  }

  .lo-head {
    padding: 12px 16px 8px;
  }

  .lo-feed {
    padding: 0 16px 8px;
  }

  .lo-feed time {
    display: none;
  }

  /* 卡片里：结果标签浮在右上角，时间那一行给它让出位置 */
  .sc-cards td.lo-time {
    padding-right: 72px;
  }
}
</style>

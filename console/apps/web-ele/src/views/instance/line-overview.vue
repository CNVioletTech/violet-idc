<script lang="ts" setup>
import type { BriefMap, ViewState } from './parts/shared';

import type { Activity } from '#/api/activity';
import type { Instance } from '#/api/instance';

import { computed, onMounted, ref, watch } from 'vue';

import { actorText, listActivities } from '#/api/activity';
import { lineQuery, listLineInstances } from '#/api/instance';
import { groupIconUrl, iconUrl, isMachineKind, useLine } from '#/console/lines';
import RenewDialog from '#/views/billing/parts/renew-dialog.vue';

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
 */
const { base, group: found, key: line } = useLine();
/** 这一页的路由只在产品线存在时才有；万一对不上（比如后台刚隐藏了这条线）给个不出错的空壳 */
const group = computed(
  () =>
    found.value ?? {
      icon: 'icons-product-5',
      items: [],
      key: line.value,
      short: '',
      title: '',
    },
);
/** 量词：证书论「张」，机器论「台」 */
const unit = computed(() => group.value.unit ?? '台');
const listTitle = computed(
  () => group.value.items.find((i) => i.page === 'instances')?.title,
);
/** 有主机的业务线（云主机、物理机、裸金属）才有「运行中 / 已关机」的说法 */
const machine = computed(() => isMachineKind(group.value.kind));

const loading = ref(true);
/** 这条线下的总数（后端给的） */
const count = ref(0);
const all = ref<Instance[]>([]);
const briefs = ref<BriefMap>(new Map());
const acts = ref<Activity[]>([]);

async function load() {
  loading.value = true;
  loadActs();
  try {
    const d = await listLineInstances(line.value);
    all.value = d.list;
    briefs.value = d.briefs;
    count.value = d.count;
  } catch {
    all.value = [];
    briefs.value = new Map();
    count.value = 0;
  } finally {
    loading.value = false;
  }
}

/** 最近操作：这条线的操作记录前 6 条。取不到就不显示这一块 */
async function loadActs() {
  if (!line.value) {
    acts.value = [];
    return;
  }
  try {
    const d = await listActivities(1, 6, lineQuery(line.value), true);
    acts.value = d.list;
  } catch {
    acts.value = [];
  }
}

/* ---------- 运行状态分布 ---------- */
const STATES: Array<{ color: string; key: ViewState }> = [
  { color: '#2f54eb', key: 'provisioning' },
  { color: '#2aa36b', key: 'running' },
  { color: '#9aa3b2', key: 'off' },
  { color: '#e0912f', key: 'suspended' },
  { color: '#d9534f', key: 'expired' },
];
const stateOf = (it: Instance) =>
  viewState(it, briefs.value.get(it.id)?.power_status);
/** 没有主机的产品线：不列「已关机」，正常状态叫「服务中」 */
const stateText = (key: ViewState) =>
  !machine.value && key === 'running' ? '服务中' : STATE_TEXT[key];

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

onMounted(load);
// 各条线共用这个组件：从一条线的总览直接点到另一条线时组件不会重建，要自己重新取
watch(line, load);
</script>

<template>
  <div class="pg lo">
    <header class="pg-head">
      <img alt="" class="lo-ic" :src="groupIconUrl(group)" />
      <h1>{{ group.title }}</h1>
      <span class="sc-muted sc-small">总览</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load">刷新</button>
      <RouterLink class="sc-btn" :to="`${base}/instances`">
        {{ listTitle || '实例' }}
      </RouterLink>
      <RouterLink class="sc-btn sc-btn--pri" to="/buy">选购产品</RouterLink>
    </header>

    <div v-loading="loading" class="lo-body">
      <section v-if="!loading && all.length === 0" class="sc-card pg-empty">
        <img alt="" :src="groupIconUrl(group)" />
        <p>还没有{{ group.title }}</p>
        <p class="sc-small">买了之后，数量、运行状态和到期情况会显示在这里。</p>
        <RouterLink class="sc-btn sc-btn--pri" to="/buy">选购产品</RouterLink>
      </section>

      <template v-else-if="all.length > 0">
        <div class="lo-top">
          <section class="sc-card lo-count">
            <div>
              <div class="sc-muted sc-small">{{ group.title }}数量</div>
              <div class="lo-num">
                {{ count }}<small>{{ unit }}</small>
              </div>
              <div class="sc-muted sc-small">
                {{ machine ? '运行中' : '服务中' }} {{ running }} {{ unit
                }}<template v-if="soon > 0"
                  >，7 天内到期 {{ soon }} {{ unit }}</template
                >
              </div>
            </div>
            <img alt="" :src="groupIconUrl(group)" />
          </section>

          <section class="sc-card lo-state">
            <h2>运行状态</h2>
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
                <text class="lo-ring-n" x="50" y="50">{{ all.length }}</text>
                <text class="lo-ring-u" x="50" y="64">{{ unit }}</text>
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
            <h2>需要留意</h2>
            <RouterLink class="lo-care-row" to="/billing/renewals">
              <img alt="" :src="iconUrl('icons-promo-5')" />
              <span>
                <b :class="{ hot: urgent > 0 }">{{ urgent }}</b>
                <span class="sc-muted sc-small">7 天内到期，没开自动续费</span>
              </span>
              <span class="lo-go">去续费</span>
            </RouterLink>
            <RouterLink class="lo-care-row" to="/billing/renewals">
              <img alt="" :src="iconUrl('icons-promo-2')" />
              <span>
                <b :class="{ hot: expired > 0 }">{{ expired }}</b>
                <span class="sc-muted sc-small">已过期，还没续费</span>
              </span>
              <span class="lo-go">去处理</span>
            </RouterLink>
            <RouterLink class="lo-care-row" :to="`${base}/instances`">
              <img alt="" :src="iconUrl('icons-feature-5')" />
              <span>
                <b>{{ manual }}</b>
                <span class="sc-muted sc-small">服务中的没开自动续费</span>
              </span>
              <span class="lo-go">去设置</span>
            </RouterLink>
          </section>
        </div>

        <div class="lo-two">
          <section class="sc-card">
            <header class="lo-head">
              <h2>
                即将到期<small>未来 {{ WINDOW }} 天，含已过期的</small>
              </h2>
              <RouterLink to="/billing/renewals">续费管理</RouterLink>
            </header>
            <div v-if="dues.length > 0" class="pg-scroll">
              <table class="sc-table">
                <thead>
                  <tr>
                    <th>{{ listTitle || '实例' }}</th>
                    <th>到期时间</th>
                    <th>状态</th>
                    <th class="is-right">操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="d in dues" :key="d.it.id">
                    <td>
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
                    <td>{{ fmtDate(d.it.expire_at) }}</td>
                    <td>
                      <span
                        v-if="expireHint(d.it)"
                        class="sc-hint"
                        :class="`sc-hint--${expireHint(d.it)!.kind}`"
                      >
                        {{ expireHint(d.it)!.text }}
                      </span>
                      <span v-else class="sc-muted">{{ d.days }} 天后到期</span>
                    </td>
                    <td class="is-right">
                      <button
                        class="sc-link"
                        type="button"
                        @click="renew(d.it)"
                      >
                        续费
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-else class="lo-quiet">
              未来 {{ WINDOW }} 天没有要到期的{{ group.title }}。
            </p>
          </section>

          <section class="sc-card">
            <header class="lo-head">
              <h2>最近开通</h2>
              <RouterLink :to="`${base}/instances`">全部</RouterLink>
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
                    {{ specSummary(it.specs) || it.product_name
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
            <h2>最近操作</h2>
            <RouterLink :to="`${base}/activities`">全部操作记录</RouterLink>
          </header>
          <div class="pg-scroll">
            <table class="sc-table" style="min-width: 640px">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>{{ listTitle || '实例' }}</th>
                  <th>操作</th>
                  <th>结果</th>
                  <th>操作人</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in acts" :key="a.id">
                  <td>{{ fmtDate(a.created_at, true) }}</td>
                  <td>
                    <RouterLink
                      v-if="a.instance.owned"
                      class="lo-name"
                      :to="`${base}/instances/${a.instance.id}`"
                    >
                      {{ a.instance.name || a.instance.instance_no }}
                    </RouterLink>
                    <span v-else class="sc-muted"
                      >已转出 #{{ a.instance.id }}</span
                    >
                  </td>
                  <td>{{ a.action_label || a.action }}</td>
                  <td>
                    <span
                      class="sc-hint"
                      :class="
                        a.result === 'ok' ? 'sc-hint--auto' : 'sc-hint--expired'
                      "
                    >
                      {{ a.result === 'ok' ? '成功' : '失败' }}
                    </span>
                  </td>
                  <td>{{ actorText(a) }}</td>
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
  gap: 12px;
  margin-bottom: 12px;
}

.lo-top h2,
.lo-head h2 {
  font-size: 14px;
  font-weight: 600;
}

.lo-count {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 18px 20px;
  overflow: hidden;
  background:
    radial-gradient(
      260px 160px at 100% 100%,
      hsl(var(--primary) / 10%),
      transparent 70%
    ),
    hsl(var(--card));
}

.lo-num {
  margin: 4px 0;
  font-size: 44px;
  font-weight: 600;
  line-height: 1.1;
}

.lo-num small {
  margin-left: 6px;
  font-size: 14px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.lo-count img {
  flex: none;
  width: 112px;
  height: 112px;
  object-fit: contain;
}

.lo-state,
.lo-care {
  padding: 14px 16px 12px;
}

.lo-state-in {
  display: flex;
  gap: 20px;
  align-items: center;
  padding-top: 8px;
}

.lo-state svg {
  flex: none;
  width: 116px;
  height: 116px;
}

.lo-ring {
  fill: none;
  stroke: hsl(var(--muted));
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
  padding: 8px 0;
  color: hsl(var(--foreground));
  border-top: 1px solid hsl(var(--border) / 60%);
}

.lo-care h2 + .lo-care-row {
  margin-top: 6px;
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
  min-width: 22px;
  font-size: 20px;
  font-weight: 600;
  line-height: 1.2;
}

.lo-care-row b.hot {
  color: #c62f2f;
}

.lo-go {
  flex: none;
  font-size: 12px;
  color: hsl(var(--primary));
}

.lo-two {
  display: grid;
  grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr);
  gap: 12px;
  align-items: start;
}

.lo-acts {
  margin-top: 12px;
}

.lo-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 14px 16px 10px;
}

.lo-head h2 small {
  margin-left: 8px;
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.lo-head a {
  font-size: 12px;
  color: hsl(var(--primary));
}

.lo-name {
  font-weight: 600;
  color: hsl(var(--foreground));
}

.lo-name:hover {
  color: hsl(var(--primary));
}

.lo-quiet {
  padding: 28px 16px 32px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.lo-feed {
  padding: 0 16px 8px;
}

.lo-feed li {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 9px 0;
  border-top: 1px solid hsl(var(--border) / 60%);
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

.lo-feed-main span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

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
  }

  .lo-count img {
    width: 84px;
    height: 84px;
  }

  .lo-feed time {
    display: none;
  }
}
</style>

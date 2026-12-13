<script lang="ts" setup>
import type {
  Domain,
  DomainAvailability,
  DomainOverview,
  DomainTask,
} from '#/api/domain';

import { computed, onDeactivated, onMounted, ref } from 'vue';

import {
  getDomainAvailability,
  getDomainOverview,
  listDomains,
  listTasks,
} from '#/api/domain';
import heroGlobe from '#/assets/hero-globe.webp';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';

import RenewDialog from './parts/renew-dialog.vue';
import {
  dt,
  dueHint,
  fmtDay,
  fmtTime,
  manageable,
  taskAction,
  taskStatus,
} from './parts/shared';

import './parts/domain.css';

/**
 * 域名这条产品线的总览：有多少域名、各是什么状态、哪些快到期、最近做了什么。
 * 版式和云服务器那几条线的总览（views/instance/line-overview.vue）是同一套，
 * 以后别的产品线照这个样子做。数字来自总览接口，两张清单各取一页。
 */
const loading = ref(true);
const avail = ref<DomainAvailability | null>(null);
const ov = ref<DomainOverview | null>(null);
const dues = ref<Domain[]>([]);
const tasks = ref<DomainTask[]>([]);

/** quiet：页签切回来时悄悄重取，不转圈，哪一样没取到就留着原来的 */
async function load(quiet = false) {
  if (!quiet) loading.value = true;
  const [o, d, k, a] = await Promise.allSettled([
    getDomainOverview(),
    listDomains(1, 8, { status: 'expiring' }),
    listTasks(1, 6),
    getDomainAvailability(),
  ]);
  if (o.status === 'fulfilled') ov.value = o.value;
  else if (!quiet) ov.value = null;
  if (d.status === 'fulfilled') dues.value = d.value.list;
  else if (!quiet) dues.value = [];
  if (k.status === 'fulfilled') tasks.value = k.value.list;
  else if (!quiet) tasks.value = [];
  if (a.status === 'fulfilled') avail.value = a.value;
  else if (!quiet) avail.value = null;
  loading.value = false;
}

const total = computed(() => ov.value?.total ?? 0);
/** 还没有通过实名的模板数 */
const contactsTodo = computed(() =>
  Math.max(0, (ov.value?.contacts ?? 0) - (ov.value?.contacts_approved ?? 0)),
);
/** 一个域名都没有（也没有正在注册的）：显示「怎么开始」，不把一排 0 摆出来 */
const fresh = computed(
  () => !!ov.value && total.value === 0 && ov.value.pending === 0,
);

/* ---------- 状态分布 ---------- */
const R = 42;
const LEN = 2 * Math.PI * R;
const states = computed(() => {
  const o = ov.value;
  const parts = [
    { color: '#2aa36b', count: o?.active ?? 0, text: '正常' },
    { color: '#e0912f', count: o?.pending ?? 0, text: '注册 / 转入中' },
    { color: '#d9534f', count: o?.expired ?? 0, text: '已过期' },
    { color: '#9b2c2c', count: o?.redemption ?? 0, text: '赎回期' },
  ];
  const sum = parts.reduce((n, p) => n + p.count, 0);
  let offset = 0;
  return parts.map((p) => {
    const seg = sum > 0 ? (p.count / sum) * LEN : 0;
    const row = {
      ...p,
      dash: `${seg} ${LEN - seg}`,
      offset: -offset,
      percent: sum > 0 ? Math.round((p.count / sum) * 100) : 0,
    };
    offset += seg;
    return row;
  });
});

const renewOpen = ref(false);
const renewTargets = ref<Domain[]>([]);
function renew(d: Domain) {
  renewTargets.value = [d];
  renewOpen.value = true;
}

const STEPS = [
  {
    icon: 'icons-feature-6',
    text: '填持有人资料，向注册商提交实名',
    title: '建信息模板',
    to: '/domain/contacts/new',
  },
  {
    icon: 'icons-product-4',
    text: '查到能注册的，加入购物车',
    title: '查询域名',
    to: '/domain/register',
  },
  {
    icon: 'icons-promo-3',
    text: '结算时选持有人和 DNS，付款后提交注册商',
    title: '结算付款',
    to: '/cart',
  },
];

// 页签缓存（console/tab-cache.ts）：这页不看地址；切回来悄悄把四样数据重取一遍
useTabPage(() => load(true));
// 切到别的页签时把续费弹窗收起来（弹窗挂在页面外面，不关会盖在别的页面上）
onDeactivated(() => {
  renewOpen.value = false;
});

onMounted(() => load());
</script>

<template>
  <div class="pg do">
    <header class="pg-head">
      <img alt="" class="do-ic" :src="iconUrl('icons-product-4')" />
      <h1>{{ t('域名') }}</h1>
      <span class="sc-muted sc-small">{{ t('总览') }}</span>
      <span v-if="avail?.test_mode" class="dm-test">{{ t('测试环境') }}</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load()">
        {{ t('刷新') }}
      </button>
      <RouterLink class="sc-btn" to="/domain/list">{{
        t('域名列表')
      }}</RouterLink>
      <RouterLink class="sc-btn sc-btn--pri" to="/domain/register">
        {{ t('注册域名') }}
      </RouterLink>
    </header>

    <div v-loading="loading" class="do-body">
      <!-- 还没有域名：怎么开始 -->
      <template v-if="fresh">
        <section class="sc-card do-hello">
          <div>
            <h2>{{ t('还没有域名，注册第一个') }}</h2>
            <p class="sc-muted">
              {{
                t(
                  '查询、注册、续费、解析都在这里。也可以把别处的域名转进来一起管。',
                )
              }}
            </p>
            <div class="do-hello-act">
              <RouterLink class="sc-btn sc-btn--pri" to="/domain/register">
                {{ t('注册域名') }}
              </RouterLink>
              <RouterLink
                v-if="avail?.features.transfer"
                class="sc-btn"
                to="/domain/transfer"
              >
                {{ t('域名转入') }}
              </RouterLink>
            </div>
          </div>
          <img alt="" :src="heroGlobe" />
        </section>
        <div class="do-steps">
          <RouterLink
            v-for="(s, i) in STEPS"
            :key="s.title"
            class="sc-card do-step"
            :to="s.to"
          >
            <img alt="" :src="iconUrl(s.icon)" />
            <span>
              <b>{{ i + 1 }}. {{ t(s.title) }}</b>
              <span class="sc-muted sc-small">{{ t(s.text) }}</span>
              <span
                v-if="i === 0 && ov && ov.contacts_approved > 0"
                class="sc-hint sc-hint--auto"
              >
                {{ t('已有 {n} 个可用', { n: ov.contacts_approved }) }}
              </span>
            </span>
          </RouterLink>
        </div>
      </template>

      <template v-else-if="ov">
        <div class="do-top">
          <section class="sc-card do-count">
            <div>
              <div class="sc-muted sc-small">{{ t('域名数量') }}</div>
              <div class="do-num">
                {{ total }}<small>{{ t('个') }}</small>
              </div>
              <div class="sc-muted sc-small">
                {{
                  t('正常 {a} 个，开了自动续费 {b} 个', {
                    a: ov.active,
                    b: ov.auto_renew,
                  })
                }}
              </div>
            </div>
            <img alt="" :src="heroGlobe" />
          </section>

          <section class="sc-card do-state">
            <h2>{{ t('状态分布') }}</h2>
            <div class="do-state-in">
              <svg aria-hidden="true" viewBox="0 0 100 100">
                <circle class="do-ring" cx="50" cy="50" :r="R" />
                <circle
                  v-for="s in states"
                  :key="s.text"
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
                <text class="do-ring-n" x="50" y="50">{{ total }}</text>
                <text class="do-ring-u" x="50" y="64">{{ t('个') }}</text>
              </svg>
              <ul>
                <li v-for="s in states" :key="s.text">
                  <i :style="{ background: s.color }"></i>
                  <span>{{ t(s.text) }}</span>
                  <b>{{ s.count }}</b>
                  <span class="sc-muted sc-small">{{ s.percent }}%</span>
                </li>
              </ul>
            </div>
          </section>

          <section class="sc-card do-care">
            <h2>{{ t('需要留意') }}</h2>
            <RouterLink
              class="do-care-row"
              :to="{ path: '/domain/list', query: { status: 'expiring' } }"
            >
              <img alt="" :src="iconUrl('icons-promo-5')" />
              <span>
                <b :class="{ hot: ov.expiring_30 > 0 }">{{ ov.expiring_30 }}</b>
                <span class="sc-muted sc-small">{{
                  t('30 天内到期，含已过期的')
                }}</span>
              </span>
              <span class="do-go">{{ t('去续费') }}</span>
            </RouterLink>
            <RouterLink
              class="do-care-row"
              :to="{ path: '/domain/list', query: { status: 'redemption' } }"
            >
              <img alt="" :src="iconUrl('icons-promo-2')" />
              <span>
                <b :class="{ hot: ov.redemption > 0 }">{{ ov.redemption }}</b>
                <span class="sc-muted sc-small">{{
                  t('在赎回期，不赎回会被删除')
                }}</span>
              </span>
              <span class="do-go">{{ t('去赎回') }}</span>
            </RouterLink>
            <RouterLink class="do-care-row" to="/domain/contacts">
              <img alt="" :src="iconUrl('icons-feature-6')" />
              <span>
                <b :class="{ hot: contactsTodo > 0 }">{{ contactsTodo }}</b>
                <span class="sc-muted sc-small">
                  {{
                    t('信息模板还没通过实名（共 {n} 个）', { n: ov.contacts })
                  }}
                </span>
              </span>
              <span class="do-go">{{ t('去处理') }}</span>
            </RouterLink>
            <RouterLink class="do-care-row" to="/domain/tasks">
              <img alt="" :src="iconUrl('icons-feature-2')" />
              <span>
                <b>{{ ov.tasks_active }}</b>
                <span class="sc-muted sc-small">{{ t('操作正在处理') }}</span>
              </span>
              <span class="do-go">{{ t('看进度') }}</span>
            </RouterLink>
          </section>
        </div>

        <div class="do-two">
          <section class="sc-card">
            <header class="do-head">
              <h2>
                {{ t('即将到期')
                }}<small>{{ t('未来 30 天，含已过期的') }}</small>
              </h2>
              <RouterLink
                :to="{ path: '/domain/list', query: { status: 'expiring' } }"
              >
                {{ t('全部') }}
              </RouterLink>
            </header>
            <div v-if="dues.length > 0" class="pg-scroll">
              <table class="sc-table sc-cards">
                <thead>
                  <tr>
                    <th>{{ dt('域名') }}</th>
                    <th>{{ t('到期时间') }}</th>
                    <th>{{ t('状态') }}</th>
                    <th class="is-right">{{ t('操作') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="d in dues" :key="d.id">
                    <td class="c-main">
                      <RouterLink class="dm-name" :to="`/domain/list/${d.id}`">
                        {{ d.unicode_name }}
                      </RouterLink>
                    </td>
                    <td :data-label="t('到期时间')">
                      <span>{{ fmtDay(d.expires_at) }}</span>
                    </td>
                    <td class="c-state">
                      <span
                        v-if="dueHint(d)"
                        class="sc-hint"
                        :class="`sc-hint--${dueHint(d)!.kind}`"
                      >
                        {{ dueHint(d)!.text }}
                      </span>
                    </td>
                    <td class="is-right c-ops">
                      <button
                        class="sc-link"
                        :disabled="!manageable(d) || !d.renew_price"
                        type="button"
                        @click="renew(d)"
                      >
                        {{ t('续费') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-else class="do-quiet">
              {{ t('未来 30 天没有要到期的域名。') }}
            </p>
          </section>

          <section class="sc-card">
            <header class="do-head">
              <h2>{{ t('最近操作') }}</h2>
              <RouterLink to="/domain/tasks">{{ t('全部') }}</RouterLink>
            </header>
            <ul v-if="tasks.length > 0" class="do-feed">
              <li v-for="k in tasks" :key="k.id">
                <span class="do-feed-main">
                  <b>{{ k.name }}</b>
                  <span class="sc-muted sc-small">
                    {{ taskAction(k) }} ·
                    {{ fmtTime(k.created_at) }}
                  </span>
                </span>
                <span
                  class="sc-tag"
                  :class="`sc-tag--${taskStatus(k.status).kind}`"
                >
                  {{ dt(taskStatus(k.status).text) }}
                </span>
              </li>
            </ul>
            <p v-else class="do-quiet">{{ t('还没有操作记录。') }}</p>
          </section>
        </div>

        <div class="do-links">
          <RouterLink class="sc-card do-link" to="/domain/register">
            <img alt="" :src="iconUrl('icons-product-4')" />
            <span
              ><b>{{ t('注册域名') }}</b
              ><small>{{ t('查询并加入购物车') }}</small></span
            >
          </RouterLink>
          <RouterLink
            v-if="avail?.features.transfer"
            class="sc-card do-link"
            to="/domain/transfer"
          >
            <img alt="" :src="iconUrl('icons-feature-5')" />
            <span
              ><b>{{ t('域名转入') }}</b
              ><small>{{ t('把别处的域名转进来') }}</small></span
            >
          </RouterLink>
          <RouterLink class="sc-card do-link" to="/domain/contacts">
            <img alt="" :src="iconUrl('icons-feature-6')" />
            <span>
              <b>{{ t('信息模板') }}</b>
              <small>
                {{ t('{n} 个通过实名', { n: ov.contacts_approved }) }}
              </small>
            </span>
          </RouterLink>
          <RouterLink class="sc-card do-link" to="/domain/tasks">
            <img alt="" :src="iconUrl('icons-promo-6')" />
            <span
              ><b>{{ t('操作记录') }}</b
              ><small>{{ t('注册、续费、改 DNS 的进度') }}</small></span
            >
          </RouterLink>
        </div>
      </template>

      <section v-else-if="!loading" class="sc-card pg-empty">
        <p>{{ t('域名数据没有取到') }}</p>
        <button class="sc-btn" type="button" @click="load()">
          {{ t('再试一次') }}
        </button>
      </section>
    </div>

    <RenewDialog v-model="renewOpen" :domains="renewTargets" />
  </div>
</template>

<style scoped src="./parts/overview.css"></style>

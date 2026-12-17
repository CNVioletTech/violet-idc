<script lang="ts" setup>
import type { Mailbox, MailLine, MailOverview, MailTask } from '#/api/mail';

import { computed, onDeactivated, onMounted, ref } from 'vue';

import {
  getMailLine,
  getMailOverview,
  listMailboxes,
  listMailTasks,
} from '#/api/mail';
import { t } from '#/console/i18n';
import { iconUrl, lineOn, lineSellable } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { fmtDay, fmtTime, taskStatus } from '#/views/domain/parts/shared';

import BindDialog from './parts/bind-dialog.vue';
import RenewDialog from './parts/renew-dialog.vue';
import {
  boxName,
  changing,
  MAIL_ACTION,
  mailDueHint,
  renewable,
} from './parts/shared';

import '#/views/domain/parts/domain.css';
import './parts/mail.css';

/**
 * 企业邮箱这条产品线的总览：有几个邮箱、各是什么状态、哪些还没绑定域名、哪些快到期、最近做了什么。
 * 版式和域名总览是同一套（样式也是同一份，见下面的 style）。
 * 数字来自总览接口；待绑定的、快到期的、最近操作各取一页。
 */
const loading = ref(true);
const line = ref<MailLine | null>(null);
const ov = ref<MailOverview | null>(null);
const pendings = ref<Mailbox[]>([]);
const dues = ref<Mailbox[]>([]);
const tasks = ref<MailTask[]>([]);

/** quiet：页签切回来时悄悄重取，不转圈；这一次没取到的那一样留着原来的 */
async function load(quiet = false) {
  if (!quiet) loading.value = true;
  const [o, p, d, t, l] = await Promise.allSettled([
    getMailOverview(),
    listMailboxes(1, 5, { status: 'pending_domain' }),
    listMailboxes(1, 8, { status: 'expiring' }),
    listMailTasks(1, 6),
    getMailLine(),
  ]);
  if (quiet) {
    if (o.status === 'fulfilled') ov.value = o.value;
    if (p.status === 'fulfilled') pendings.value = p.value.list;
    if (d.status === 'fulfilled') dues.value = d.value.list;
    if (t.status === 'fulfilled') tasks.value = t.value.list;
    if (l.status === 'fulfilled') line.value = l.value;
    return;
  }
  ov.value = o.status === 'fulfilled' ? o.value : null;
  pendings.value = p.status === 'fulfilled' ? p.value.list : [];
  dues.value = d.status === 'fulfilled' ? d.value.list : [];
  tasks.value = t.status === 'fulfilled' ? t.value.list : [];
  line.value = l.status === 'fulfilled' ? l.value : null;
  loading.value = false;
}

const total = computed(() => ov.value?.total ?? 0);
/** 一个邮箱都没有：显示「怎么开始」，不把一排 0 摆出来 */
const fresh = computed(() => !!ov.value && total.value === 0);
const notice = computed(() => line.value?.notice?.text ?? '');

/* ---------- 状态分布 ---------- */
const R = 42;
const LEN = 2 * Math.PI * R;
const states = computed(() => {
  const o = ov.value;
  const parts = [
    { color: '#2aa36b', count: o?.active ?? 0, text: '正常' },
    { color: '#e0912f', count: o?.pending_domain ?? 0, text: '待绑定域名' },
    { color: '#5b8def', count: o?.opening ?? 0, text: '开通中' },
    { color: '#d9534f', count: o?.expired ?? 0, text: '已过期' },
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
const renewTargets = ref<Mailbox[]>([]);
function renew(m: Mailbox) {
  renewTargets.value = [m];
  renewOpen.value = true;
}

const bindOpen = ref(false);
const bindTarget = ref<Mailbox | null>(null);
function bind(m: Mailbox) {
  bindTarget.value = m;
  bindOpen.value = true;
}

const STEPS = [
  {
    icon: 'icons-product-mail',
    text: '选版本、用户数和年限，域名可以先不填',
    title: '选购邮箱',
    to: '/mail/buy',
  },
  {
    icon: 'icons-promo-3',
    text: '可以和域名、云服务器一起结算',
    title: '结算付款',
    to: '/cart',
  },
  {
    icon: 'icons-product-4',
    text: '绑定域名后开通，再添加解析记录',
    title: '绑定域名',
    to: '/mail/list',
  },
];

onMounted(() => load());
// 页签缓存（console/tab-cache.ts）：这一页不看地址；切回来悄悄把数字和几张小表重取一遍
useTabPage(() => load(true));
// 被缓存到后台时把弹窗收起来，免得盖在别的页面上
onDeactivated(() => {
  renewOpen.value = false;
  bindOpen.value = false;
});
</script>

<template>
  <div class="pg do">
    <header class="pg-head">
      <img alt="" class="do-ic" :src="iconUrl('icons-product-mail')" />
      <h1>{{ t('企业邮箱') }}</h1>
      <span class="sc-muted sc-small">{{ t('总览') }}</span>
      <span v-if="line?.test_mode" class="dm-test">{{ t('测试环境') }}</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load()">
        {{ t('刷新') }}
      </button>
      <RouterLink class="sc-btn" to="/mail/list">{{
        t('邮箱列表')
      }}</RouterLink>
      <RouterLink class="sc-btn sc-btn--pri" to="/mail/buy">
        {{ t('购买邮箱') }}
      </RouterLink>
    </header>

    <div v-loading="loading" class="do-body">
      <!-- 还没有邮箱：怎么开始 -->
      <template v-if="fresh">
        <section class="sc-card do-hello mo-hello">
          <div>
            <h2>{{ t('还没有企业邮箱，开通第一个') }}</h2>
            <p class="sc-muted">
              {{
                t(
                  '用自己的域名做邮箱地址，按用户数和年限购买。可以先买，之后再绑定域名。',
                )
              }}
            </p>
            <div class="do-hello-act">
              <RouterLink class="sc-btn sc-btn--pri" to="/mail/buy">
                {{ t('购买邮箱') }}
              </RouterLink>
              <RouterLink
                v-if="lineSellable('domain')"
                class="sc-btn"
                to="/domain/register"
              >
                {{ t('还没有域名，先注册一个') }}
              </RouterLink>
            </div>
          </div>
          <img alt="" :src="iconUrl('icons-product-mail')" />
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
            </span>
          </RouterLink>
        </div>
        <p v-if="notice" class="dm-note dm-note--warn mo-notice">
          {{ notice }}
        </p>
      </template>

      <template v-else-if="ov">
        <!-- 已付款、还没绑定域名的：钱花了还没用上，放在最上面 -->
        <section v-if="pendings.length > 0" class="sc-card mo-pending">
          <img alt="" :src="iconUrl('icons-product-4')" />
          <div class="mo-pending-main">
            <b>{{
              t('有 {n} 个邮箱已付款，还没绑定域名', { n: ov.pending_domain })
            }}</b>
            <p class="sc-muted sc-small">
              {{ t('绑定域名后才开通，到期时间从开通那天算。') }}
            </p>
          </div>
          <div class="mo-pending-list">
            <button
              v-for="m in pendings.slice(0, 3)"
              :key="m.id"
              class="sc-btn sc-btn--sm"
              type="button"
              @click="bind(m)"
            >
              {{
                t('{edition} · {n} 用户，去绑定', {
                  edition: m.edition_title,
                  n: m.users,
                })
              }}
            </button>
            <RouterLink
              v-if="ov.pending_domain > 3"
              class="sc-link sc-small"
              :to="{ path: '/mail/list', query: { status: 'pending_domain' } }"
            >
              {{ t('全部 {n} 个', { n: ov.pending_domain }) }}
            </RouterLink>
          </div>
        </section>

        <div class="do-top">
          <section class="sc-card do-count mo-count">
            <div>
              <div class="sc-muted sc-small">{{ t('邮箱数量') }}</div>
              <div class="do-num">
                {{ total }}<small>{{ t('个') }}</small>
              </div>
              <div class="sc-muted sc-small">
                {{
                  t('共 {users} 个用户，开了自动续费 {n} 个', {
                    n: ov.auto_renew,
                    users: ov.users,
                  })
                }}
              </div>
            </div>
            <img alt="" :src="iconUrl('icons-product-mail')" />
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
              :to="{ path: '/mail/list', query: { status: 'pending_domain' } }"
            >
              <img alt="" :src="iconUrl('icons-product-4')" />
              <span>
                <b :class="{ hot: ov.pending_domain > 0 }">{{
                  ov.pending_domain
                }}</b>
                <span class="sc-muted sc-small">{{
                  t('已付款，待绑定域名')
                }}</span>
              </span>
              <span class="do-go">{{ t('去绑定') }}</span>
            </RouterLink>
            <RouterLink
              class="do-care-row"
              :to="{ path: '/mail/list', query: { status: 'expiring' } }"
            >
              <img alt="" :src="iconUrl('icons-promo-5')" />
              <span>
                <b :class="{ hot: ov.expiring_30 > 0 }">{{ ov.expiring_30 }}</b>
                <span class="sc-muted sc-small">{{ t('30 天内到期') }}</span>
              </span>
              <span class="do-go">{{ t('去续费') }}</span>
            </RouterLink>
            <RouterLink
              class="do-care-row"
              :to="{ path: '/mail/list', query: { status: 'expired' } }"
            >
              <img alt="" :src="iconUrl('icons-promo-2')" />
              <span>
                <b :class="{ hot: ov.expired > 0 }">{{ ov.expired }}</b>
                <span class="sc-muted sc-small">{{
                  t('已过期，过了保留期会关闭')
                }}</span>
              </span>
              <span class="do-go">{{ t('去续费') }}</span>
            </RouterLink>
            <RouterLink class="do-care-row" to="/mail/tasks">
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
                {{ t('即将到期') }}<small>{{ t('未来 30 天') }}</small>
              </h2>
              <RouterLink
                :to="{ path: '/mail/list', query: { status: 'expiring' } }"
              >
                {{ t('全部') }}
              </RouterLink>
            </header>
            <div v-if="dues.length > 0" class="pg-scroll">
              <table class="sc-table sc-cards mo-dues">
                <thead>
                  <tr>
                    <th>{{ t('邮箱域名') }}</th>
                    <th>{{ t('版本 / 用户数') }}</th>
                    <th>{{ t('到期时间') }}</th>
                    <th>{{ t('状态') }}</th>
                    <th class="is-right">{{ t('操作') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="m in dues" :key="m.id">
                    <td class="c-main">
                      <RouterLink class="dm-name" :to="`/mail/list/${m.id}`">
                        {{ boxName(m) }}
                      </RouterLink>
                    </td>
                    <td :data-label="t('版本 / 用户数')">
                      {{
                        t('{edition} · {n} 用户', {
                          edition: m.edition_title,
                          n: m.users,
                        })
                      }}
                    </td>
                    <td :data-label="t('到期时间')">
                      {{ fmtDay(m.expires_at) }}
                    </td>
                    <td class="c-state">
                      <span
                        v-if="mailDueHint(m)"
                        class="sc-hint"
                        :class="`sc-hint--${mailDueHint(m)!.kind}`"
                      >
                        {{ mailDueHint(m)!.text }}
                      </span>
                    </td>
                    <td class="c-ops is-right">
                      <button
                        class="sc-link"
                        :disabled="
                          !renewable(m) || !m.renew_price || changing(m)
                        "
                        type="button"
                        @click="renew(m)"
                      >
                        {{ t('续费') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-else class="do-quiet">
              {{ t('未来 30 天没有要到期的邮箱。') }}
            </p>
          </section>

          <section class="sc-card">
            <header class="do-head">
              <h2>{{ t('最近操作') }}</h2>
              <RouterLink to="/mail/tasks">{{ t('全部') }}</RouterLink>
            </header>
            <ul v-if="tasks.length > 0" class="do-feed">
              <li v-for="row in tasks" :key="row.id">
                <span class="do-feed-main">
                  <b>{{ row.domain || t('未绑定域名') }}</b>
                  <span class="sc-muted sc-small">
                    {{ t(row.action_label || MAIL_ACTION[row.action] || '') }} ·
                    {{ fmtTime(row.created_at) }}
                  </span>
                </span>
                <span
                  class="sc-tag"
                  :class="`sc-tag--${taskStatus(row.status).kind}`"
                >
                  {{ t(taskStatus(row.status).text) }}
                </span>
              </li>
            </ul>
            <p v-else class="do-quiet">{{ t('还没有操作记录。') }}</p>
          </section>
        </div>

        <div class="do-links">
          <RouterLink class="sc-card do-link" to="/mail/buy">
            <img alt="" :src="iconUrl('icons-product-mail')" />
            <span
              ><b>{{ t('购买邮箱') }}</b
              ><small>{{ t('选版本、用户数和年限') }}</small></span
            >
          </RouterLink>
          <RouterLink class="sc-card do-link" to="/mail/list">
            <img alt="" :src="iconUrl('icons-feature-6')" />
            <span>
              <b>{{ t('邮箱列表') }}</b>
              <small>{{ t('登录邮箱、续费、加用户、绑定域名') }}</small>
            </span>
          </RouterLink>
          <RouterLink
            v-if="lineOn('domain')"
            class="sc-card do-link"
            to="/domain/list"
          >
            <img alt="" :src="iconUrl('icons-product-4')" />
            <span
              ><b>{{ t('我的域名') }}</b
              ><small>{{ t('在本平台的域名可以一键加解析') }}</small></span
            >
          </RouterLink>
          <RouterLink class="sc-card do-link" to="/mail/tasks">
            <img alt="" :src="iconUrl('icons-promo-6')" />
            <span
              ><b>{{ t('操作记录') }}</b
              ><small>{{ t('开通、续费、升级的进度') }}</small></span
            >
          </RouterLink>
        </div>
      </template>

      <section v-else-if="!loading" class="sc-card pg-empty">
        <p>{{ t('邮箱数据没有取到') }}</p>
        <button class="sc-btn" type="button" @click="load()">
          {{ t('再试一次') }}
        </button>
      </section>
    </div>

    <RenewDialog v-model="renewOpen" :boxes="renewTargets" :notice="notice" />
    <BindDialog
      v-if="bindTarget"
      v-model="bindOpen"
      :box="bindTarget"
      :notice="notice"
      @done="load()"
    />
  </div>
</template>

<style scoped src="../domain/parts/overview.css"></style>

<style scoped>
/* 邮箱没有横幅大图，用产品线的 3D 图标 */
.mo-count img {
  width: 132px;
  margin-right: 0;
}

.mo-hello img {
  width: 168px;
  margin: 0 4% 0 0;
}

.mo-notice {
  margin-top: 12px;
}

/* 待绑定域名的提醒条 */
.mo-pending {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 14px;
  align-items: center;
  padding: 12px 16px;
  margin-bottom: 12px;
  background: #fffbe6;
  border: 1px solid #ffe58f;
}

.mo-pending > img {
  flex: none;
  width: 40px;
  height: 40px;
  object-fit: contain;
}

.mo-pending-main {
  flex: 1;
  min-width: 200px;
}

.mo-pending-main b {
  font-weight: 600;
}

.mo-pending-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

@media (width <= 700px) {
  .mo-count img {
    width: 96px;
  }

  .mo-hello img {
    position: absolute;
    right: -20px;
    width: 150px;
    margin: 0;
    opacity: 0.25;
  }
}
</style>

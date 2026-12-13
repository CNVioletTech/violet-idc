<script lang="ts" setup>
import type { Activity } from '#/api/activity';
import type {
  Announcement,
  BalanceAlert,
  BillingSummary,
  CatalogOverview,
  ServiceInstance,
  TenantDashboard,
} from '#/api/console';
import type { SmartMe } from '#/api/core/user';

import { computed, onMounted, reactive, ref } from 'vue';

import { useUserStore } from '@vben/stores';

import { listActivities } from '#/api/activity';
import {
  countPendingTickets,
  getBalanceAlert,
  getBillingSummary,
  getCatalogOverview,
  getTenantDashboard,
  listAnnouncements,
  listMyInstances,
} from '#/api/console';
import { listHostBriefs } from '#/api/instance';
import { requestClient } from '#/api/request';
import heroImg from '#/assets/hero-cloud.webp';
import { t } from '#/console/i18n';
import {
  groupIconUrl,
  iconUrl,
  instancePath,
  lineByKey,
  lineGroups,
  loadLines,
} from '#/console/lines';
import { featureOn } from '#/console/site';
import { useTabPage } from '#/console/tab-cache';
import BalanceAlertDialog from '#/views/billing/parts/balance-alert-dialog.vue';
import { activityAction } from '#/views/instance/activity-text';

/**
 * 控制台总览。版式对应原型 reports/console-2026-11.prototype.html 的第一屏：
 * 欢迎横幅、四个待办数字、未来 30 天到期、我的产品、本月费用、底部三张卡。
 *
 * 「我的产品」是后端的产品线（名称、图标、数量都来自 /v1/product-lines）；
 * 底部第一张卡是「最近操作」（跨实例操作记录的前几条），一条操作都还没有时换成「最近开通」。
 */
const userStore = useUserStore();
const loading = ref(true);
const dash = reactive<TenantDashboard>({
  active_service_count: 0,
  credit_limit: '0',
  current_month_consumption: '0.00',
  expiring_service_count: 0,
  pending_invoice_amount: '0.00',
  pending_invoice_count: 0,
  real_name_status: 0,
  total_balance: '0.00',
});
const alert = ref<BalanceAlert | null>(null);
const alertOpen = ref(false);
const instances = ref<ServiceInstance[]>([]);
/**
 * 实例 ID → 业务线 key：给「我的产品」算每条线里几台在运行。
 * 新后端的实例列表里直接有 product_line；2.5 的后端要从主机信息里取资源类型，记成旧 key rt-<id>。
 * 存的是原样的 key，用的时候再按 lineByKey 对到菜单里的线（业务线可能比这里晚取到）。取不到就只显示数量
 */
const lineOf = ref<Map<number, string>>(new Map());
const acts = ref<Activity[]>([]);
const catalog = ref<CatalogOverview>({ categories: [], products: [] });
const billing = ref<BillingSummary | null>(null);
const notices = ref<Announcement[]>([]);
const pendingTickets = ref(0);
const me = ref<SmartMe>({});

const hello = computed(() => {
  const h = new Date().getHours();
  if (h < 6) return t('夜深了');
  if (h < 12) return t('上午好');
  if (h < 18) return t('下午好');
  return t('晚上好');
});
const userName = computed(
  () => userStore.userInfo?.realName || userStore.userInfo?.username || '',
);

const money = (v: number | string) =>
  Number(v || 0).toLocaleString('zh-CN', {
    maximumFractionDigits: 2,
    minimumFractionDigits: 2,
  });

const DAY = 86_400_000;
const WINDOW = 30;

interface DuePin {
  auto: boolean;
  days: number;
  id: number;
  left: string;
  level: number;
  name: string;
  /** 标签往哪边展开：靠右的往左展开，靠左的往右展开，不被卡片边裁掉 */
  side: 'end' | 'mid' | 'start';
  urgent: boolean;
}

/** 未来 30 天内到期的实例，按到期日排在时间轴上 */
const dues = computed<DuePin[]>(() => {
  const now = Date.now();
  const list = instances.value
    .map((it) => {
      const at = it.expire_at ? new Date(it.expire_at).getTime() : Number.NaN;
      return { days: Math.ceil((at - now) / DAY), it };
    })
    // 开通中的到期日是下单时预算的，开好以后才算数，先不上时间轴
    .filter(
      ({ days, it }) =>
        Number.isFinite(days) && days >= 0 && days <= WINDOW && it.status !== 0,
    )
    .toSorted((a, b) => a.days - b.days);
  return list.map(({ days, it }, i) => {
    const auto = Boolean(it.auto_renew);
    return {
      auto,
      days,
      id: it.id,
      left: `${Math.max(4, Math.min(96, (days / WINDOW) * 100))}%`,
      // 相邻的标签错开三层，避免叠在一起
      level: i % 3,
      name: it.name || it.product_name || it.instance_no || `#${it.id}`,
      side:
        days / WINDOW > 0.7 ? 'end' : days / WINDOW < 0.15 ? 'start' : 'mid',
      urgent: days <= 7 && !auto,
    };
  });
});

const urgentCount = computed(() => dues.value.filter((d) => d.urgent).length);

const summary = computed(() => {
  if (loading.value) return t('正在读取你的服务…');
  if (dash.expiring_service_count > 0) {
    return urgentCount.value > 0
      ? t('有 {n} 项服务即将到期，其中 {m} 项没开自动续费。', {
          m: urgentCount.value,
          n: dash.expiring_service_count,
        })
      : t('有 {n} 项服务即将到期，都已开启自动续费。', {
          n: dash.expiring_service_count,
        });
  }
  // 刚付款、还在开通的（实例 status 0）：后端的「服务中」不算它们，单独说一句
  const pending = instances.value.filter((it) => it.status === 0).length;
  if (dash.active_service_count > 0) {
    return pending > 0
      ? t('{n} 项服务运行中，{m} 项正在开通。', {
          m: pending,
          n: dash.active_service_count,
        })
      : t('{n} 项服务运行中，近期没有到期的。', {
          n: dash.active_service_count,
        });
  }
  if (pending > 0)
    return t('{n} 项服务正在开通，一般几分钟内开好。', { n: pending });
  return t('还没有已购的服务，先去选一款产品。');
});

const balanceHint = computed(() => {
  const a = alert.value;
  if (!a || Number(a.effective) <= 0) return t('可用余额');
  return t('可用余额，低于 ¥{amount} 时提醒', { amount: money(a.effective) });
});

const REAL_NAME: Record<number, { ok: boolean; text: string }> = {
  0: { ok: false, text: '未实名' },
  1: { ok: true, text: '已实名' },
  2: { ok: false, text: '实名审核中' },
  3: { ok: false, text: '实名未通过' },
};
const realName = computed(
  () => REAL_NAME[dash.real_name_status] ?? REAL_NAME[0]!,
);

/** 分类名里带这些词就用对应的图标，都不沾边的用通用图标 */
const LINE_ICONS: Array<[RegExp, string]> = [
  [/ssl|证书/i, 'icons-product-6'],
  [/物理|裸金属|独立服务器|独服/, 'icons-product-2'],
  [/托管|机柜/, 'icons-product-5'],
  [/邮箱|邮局/, 'icons-product-mail'],
  [/域名/, 'icons-product-4'],
  [/高防|防护|安全/, 'icons-product-3'],
  [/云|vps|主机|服务器/i, 'icons-product-1'],
];
const FALLBACK_ICONS = [
  'icons-product-1',
  'icons-product-5',
  'icons-product-3',
  'icons-feature-3',
  'icons-product-4',
  'icons-feature-5',
];
/** 名字对不上任何关键词时，按位置轮换图标，免得一排都是同一个 */
function lineIconFor(name: string, index = 0) {
  const hit = LINE_ICONS.find(([re]) => re.test(name));
  return iconUrl(hit ? hit[1] : FALLBACK_ICONS[index % FALLBACK_ICONS.length]!);
}

interface LineTile {
  count: number;
  go: string;
  hint: string;
  icon: string;
  key: number | string;
  title: string;
  to: string;
}

/** 买过东西没有：实例，或者别的产品线下的东西（域名这类不是实例） */
const hasService = computed(
  () =>
    instances.value.length > 0 ||
    lineGroups.value.some((g) => (g.count ?? 0) > 0),
);

const CYCLE_TEXT: Record<string, string> = {
  annually: '年',
  hourly: '小时',
  monthly: '月',
  quarterly: '季',
  semi_annually: '半年',
};

/** 还没买过东西时展示的在售商品：热门的排前面，最多 6 个 */
const picks = computed(() =>
  catalog.value.products
    .filter((p) => p.price !== undefined && p.price !== '')
    .toSorted((a, b) => Number(Boolean(b.hot)) - Number(Boolean(a.hot)))
    .slice(0, 6)
    .map((p, i) => ({
      category: p.category_name || '',
      cycle: t(CYCLE_TEXT[p.cycle || ''] || ''),
      hot: Boolean(p.hot),
      icon: lineIconFor(`${p.category_name || ''} ${p.name}`, i),
      id: p.id,
      name: p.name,
      price: p.price!,
    })),
);

/** 「几步开始使用」按步数各一条词条 */
const STEP_TITLE: Record<number, string> = {
  1: '一步开始使用',
  2: '两步开始使用',
  3: '三步开始使用',
};

/** 新客户的三步（实名关着时两步）：做完一步勾一步 */
const steps = computed(() =>
  [
    {
      action: t('去认证'),
      desc: t('购买和开票都需要先完成实名'),
      done: realName.value.ok,
      icon: iconUrl('icons-feature-6'),
      title: t('实名认证'),
      to: '/account/realname',
    },
    {
      action: t('去充值'),
      desc: t('余额可用于下单和自动续费'),
      done: Number(dash.total_balance) > 0,
      icon: iconUrl('icons-promo-3'),
      title: t('账户充值'),
      to: '/billing/recharge',
    },
    {
      action: t('去选购'),
      desc: t('选一款产品，付款后几分钟内开通'),
      done: hasService.value,
      icon: iconUrl('icons-product-1'),
      title: t('选购第一款产品'),
      to: '/buy',
    },
  ].filter((x) => x.to !== '/account/realname' || featureOn('realname')),
);

/**
 * 我的产品：后端的业务线，一条一格，数量是接口给的。
 * 每条线里几台在运行、几台暂停是从实例列表数出来的（实例列表一次最多取 100 台，
 * 数不全的时候只显示数量，不给一个对不上的分布）。
 */
const lines = computed<LineTile[]>(() => {
  const stat = new Map<
    string,
    {
      expired: number;
      paused: number;
      pending: number;
      running: number;
      total: number;
    }
  >();
  for (const it of instances.value) {
    const key = lineByKey(lineOf.value.get(it.id))?.key;
    if (!key) continue;
    const s = stat.get(key) ?? {
      expired: 0,
      paused: 0,
      pending: 0,
      running: 0,
      total: 0,
    };
    s.total += 1;
    switch (it.status) {
      case 0: {
        s.pending += 1;
        break;
      }
      case 1: {
        s.running += 1;
        break;
      }
      case 2: {
        s.paused += 1;
        break;
      }
      case 3: {
        s.expired += 1;
        break;
      }
    }
    stat.set(key, s);
  }
  return lineGroups.value
    .filter((g) => g.product)
    .map((g): LineTile => {
      const count = g.count ?? 0;
      const unit = g.unit ?? '个';
      const s = g.instanceLine ? stat.get(g.key) : undefined;
      // 业务线的名字是后台配的：内置的几条英文词表里有，管理员自己起的原样显示
      const title = t(g.title);
      let hint =
        count > 0
          ? t('共 {n} {unit}', { n: count, unit })
          : t('还没有{name}', { name: title });
      if (s && s.total === count) {
        const parts = [t('{n} {unit}服务中', { n: s.running, unit })];
        if (s.pending > 0)
          parts.push(t('{n} {unit}开通中', { n: s.pending, unit }));
        if (s.paused > 0)
          parts.push(t('{n} {unit}已暂停', { n: s.paused, unit }));
        if (s.expired > 0)
          parts.push(t('{n} {unit}已过期', { n: s.expired, unit }));
        hint = parts.join(t('，'));
      }
      return {
        count,
        go: count > 0 ? t('进入{name}', { name: title }) : t('去了解'),
        hint,
        icon: groupIconUrl(g),
        key: g.key,
        title,
        // 还没有东西：机器、证书去选购页；域名这类固定线有自己的购买页，进它的总览
        to: count > 0 || g.fixed ? (g.items[0]?.path ?? `/${g.key}`) : '/buy',
      };
    });
});

/** 本月费用的构成条：按商品，最多 4 段，其余合并 */
const SHADES = [1, 0.62, 0.36, 0.18];
const feeParts = computed(() => {
  const items = (billing.value?.items ?? [])
    .map((it) => ({ amount: Number(it.amount) || 0, name: it.product_name }))
    .filter((it) => it.amount > 0)
    .toSorted((a, b) => b.amount - a.amount);
  const top = items.slice(0, 3);
  const restSum = items.slice(3).reduce((n, it) => n + it.amount, 0);
  if (restSum > 0) top.push({ amount: restSum, name: t('其他') });
  const sum = top.reduce((n, it) => n + it.amount, 0);
  return top.map((it, i) => ({
    ...it,
    opacity: SHADES[i] ?? 0.18,
    pct: sum > 0 ? (it.amount / sum) * 100 : 0,
  }));
});
/**
 * 本月消费：收支流水里本月的付款与扣费（不扣退款）。不用账单汇总的合计：
 * 直接下单付款的订单不出账单，按账单算会显示 ¥0.00
 */
const monthTotal = computed(() => dash.current_month_consumption);

/** 最近开通的 4 个服务 */
const recent = computed(() =>
  instances.value
    .filter((it) => it.created_at)
    .toSorted(
      (a, b) =>
        new Date(b.created_at!).getTime() - new Date(a.created_at!).getTime(),
    )
    .slice(0, 4),
);

/**
 * 产品格子每行排几个：尽量一行排满，排不下时分成两行也要大致对半，
 * 不要出现「一行五个、下一行孤零零一个」。
 * 宽屏一行最多 6 个；中等宽度一行最多 3 个（4 个时 2+2）。
 */
function gridCols(n: number) {
  const wide = Math.min(Math.max(n, 1), 6);
  const mid = n <= 3 ? Math.max(n, 1) : n === 4 ? 2 : 3;
  return { '--cols-mid': mid, '--cols-wide': wide };
}

function shortDate(v?: string) {
  if (!v) return '';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '';
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

const security = computed(() =>
  [
    {
      done: realName.value.ok,
      text: realName.value.ok
        ? t('实名认证')
        : t('实名认证：{status}', { status: t(realName.value.text) }),
      to: '/account/realname',
    },
    {
      done: me.value.has_password !== false,
      text: t('登录密码'),
      to: '/account/security',
    },
    {
      done: Boolean(me.value.phone),
      text: t('绑定手机'),
      to: '/account/security',
    },
    {
      done: Boolean(me.value.email),
      text: t('绑定邮箱'),
      to: '/account/security',
    },
  ].filter((x) => x.to !== '/account/realname' || featureOn('realname')),
);

/** 取总览上的全部数字。打开时取一次；切回这个页签时再悄悄取一次（哪个取不到就留着原来的，页面不闪） */
async function loadAll() {
  // 这些接口互不依赖：哪个失败都不影响其余部分显示
  const [d, a, list, cat, bill, ann, tk, self] = await Promise.allSettled([
    getTenantDashboard(),
    getBalanceAlert(),
    listMyInstances(),
    getCatalogOverview(),
    getBillingSummary(),
    listAnnouncements(),
    countPendingTickets(),
    requestClient.get<SmartMe>('/v1/user/me', { silent: true } as any),
  ]);
  if (d.status === 'fulfilled' && d.value) Object.assign(dash, d.value);
  if (a.status === 'fulfilled') alert.value = a.value;
  if (list.status === 'fulfilled') instances.value = list.value.list;
  if (cat.status === 'fulfilled') catalog.value = cat.value;
  if (bill.status === 'fulfilled') billing.value = bill.value;
  if (ann.status === 'fulfilled') notices.value = ann.value.slice(0, 4);
  if (tk.status === 'fulfilled') pendingTickets.value = tk.value;
  if (self.status === 'fulfilled' && self.value) me.value = self.value;
  loading.value = false;
  // 下面两样只是锦上添花，取不到不影响页面：产品线的数量刷新一次、每台实例归哪条线、最近操作
  loadLines(true);
  listActivities(1, 5, {}, true)
    .then((d) => (acts.value = d.list))
    .catch(() => {});
  // 每台归哪条线：新后端的实例列表里就有；没有的（2.5 的后端）再从主机信息里找
  const own = new Map<number, string>();
  for (const it of instances.value)
    if (it.product_line) own.set(it.id, it.product_line);
  lineOf.value = own;
  const rest = instances.value.filter((it) => !own.get(it.id));
  if (rest.length > 0) {
    listHostBriefs(rest.map((it) => it.id))
      .then((list) => {
        const next = new Map(lineOf.value);
        for (const b of list) {
          const key =
            b.product_line ||
            (b.resource_type_id ? `rt-${b.resource_type_id}` : '');
          if (key) next.set(b.service_instance_id, key);
        }
        lineOf.value = next;
      })
      .catch(() => {});
  }
}
onMounted(loadAll);
// 总览开了页签缓存（切回来保持原样）：待办数字、到期、余额会变，切回来时重新取
useTabPage(loadAll);
</script>

<template>
  <div v-loading="loading" class="ov">
    <section class="ov-hello ov-card">
      <div>
        <h1>{{ t('{hello}，{name}', { hello, name: userName }) }}</h1>
        <p class="ov-muted">{{ summary }}</p>
        <div class="ov-actions">
          <RouterLink class="ov-btn ov-btn--pri" to="/buy">{{
            t('选购产品')
          }}</RouterLink>
          <RouterLink class="ov-btn" to="/billing/recharge">{{
            t('充值')
          }}</RouterLink>
          <RouterLink class="ov-btn" to="/support/tickets">{{
            t('提交工单')
          }}</RouterLink>
          <RouterLink
            v-if="featureOn('invoice')"
            class="ov-btn"
            to="/billing/invoices"
            >{{ t('申请发票') }}</RouterLink
          >
        </div>
      </div>
      <img :src="heroImg" alt="" class="ov-hello-img" />
    </section>

    <section class="ov-todo">
      <RouterLink class="ov-card ov-todo-item" to="/billing/bills">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <div>
          <div class="ov-num" :class="{ hot: dash.pending_invoice_count > 0 }">
            {{ dash.pending_invoice_count }}
          </div>
          <div class="ov-muted ov-small">
            {{
              dash.pending_invoice_count > 0
                ? t('待支付账单，共 ¥{amount}', {
                    amount: money(dash.pending_invoice_amount),
                  })
                : t('待支付账单')
            }}
          </div>
        </div>
        <span class="ov-go">{{ t('去支付') }}</span>
      </RouterLink>
      <RouterLink class="ov-card ov-todo-item" to="/billing/renewals">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <div>
          <div class="ov-num" :class="{ hot: dash.expiring_service_count > 0 }">
            {{ dash.expiring_service_count }}
          </div>
          <div class="ov-muted ov-small">{{ t('即将到期') }}</div>
        </div>
        <span class="ov-go">{{ t('去续费') }}</span>
      </RouterLink>
      <RouterLink class="ov-card ov-todo-item" to="/support/tickets">
        <img :src="iconUrl('icons-feature-4')" alt="" />
        <div>
          <div class="ov-num">{{ pendingTickets }}</div>
          <div class="ov-muted ov-small">{{ t('待处理工单') }}</div>
        </div>
        <span class="ov-go">{{ t('查看') }}</span>
      </RouterLink>
      <!-- 整张卡点了去充值（「充值」的点击区铺满整卡）；「修改」叠在上面，单独开余额预警弹窗 -->
      <div class="ov-card ov-todo-item ov-bal">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <div>
          <div class="ov-num">¥{{ money(dash.total_balance) }}</div>
          <div class="ov-muted ov-small ov-bal-hint">
            {{ balanceHint }}
            <button
              v-if="alert"
              class="sc-link ov-bal-edit"
              type="button"
              @click="alertOpen = true"
            >
              {{ Number(alert.effective) > 0 ? t('修改') : t('设置预警') }}
            </button>
          </div>
        </div>
        <RouterLink class="ov-go ov-bal-go" to="/billing/recharge">
          {{ t('充值') }}
        </RouterLink>
      </div>
    </section>

    <section v-if="!loading && !hasService" class="ov-card">
      <header class="ov-head">
        <!-- 词条按步数各一条：一步 / 两步 / 三步开始使用 -->
        <h2>
          {{ t(STEP_TITLE[steps.length] ?? '三步开始使用') }}
        </h2>
      </header>
      <!-- 实名关着时只有两步：按步数分列，不留一格空白 -->
      <div class="ov-steps" :style="{ '--steps': steps.length }">
        <RouterLink
          v-for="(st, i) in steps"
          :key="st.title"
          class="ov-step"
          :class="{ done: st.done }"
          :to="st.to"
        >
          <img :src="st.icon" alt="" />
          <div>
            <b>{{ i + 1 }}. {{ st.title }}</b>
            <span class="ov-muted ov-small">{{ st.desc }}</span>
          </div>
          <span v-if="st.done" class="ov-step-ok">{{ t('已完成') }}</span>
          <span v-else class="ov-btn ov-btn--pri ov-step-btn">{{
            st.action
          }}</span>
        </RouterLink>
      </div>
    </section>

    <section v-else class="ov-card">
      <header class="ov-head">
        <h2>{{ t('未来 30 天到期') }}</h2>
        <RouterLink to="/billing/renewals">{{ t('续费管理') }}</RouterLink>
      </header>
      <div v-if="dues.length > 0" class="ov-axis-wrap">
        <div class="ov-axis">
          <span class="ov-today">{{ t('今天') }}</span>
          <span
            v-for="d in [7, 14, 21, 30]"
            :key="d"
            class="ov-tick"
            :class="{ end: d === 30 }"
            :style="{ left: `${(d / 30) * 100}%` }"
          >
            {{ t('{n} 天后', { n: d }) }}
          </span>
          <RouterLink
            v-for="p in dues"
            :key="p.id"
            class="ov-pin"
            :class="[`ov-pin--${p.side}`, { auto: p.auto, urgent: p.urgent }]"
            :style="{ left: p.left, zIndex: 3 - p.level }"
            to="/billing/renewals"
          >
            <span class="ov-pin-lab" :title="p.name">{{
              t('{name}，{n} 天后', { n: p.days, name: p.name })
            }}</span>
            <span
              class="ov-pin-stem"
              :style="{ height: `${18 + p.level * 28}px` }"
            ></span>
            <span class="ov-pin-ball"></span>
          </RouterLink>
        </div>
        <!-- 手机上时间轴放不下（标签会被屏幕边切掉）：换成一行一台的清单，内容一样 -->
        <ul class="ov-due-list">
          <li v-for="p in dues" :key="p.id">
            <RouterLink to="/billing/renewals">
              <i :class="{ auto: p.auto, urgent: p.urgent }"></i>
              <span class="ov-due-name" :title="p.name">{{ p.name }}</span>
              <span
                class="ov-due-days"
                :class="{ auto: p.auto, urgent: p.urgent }"
              >
                {{ t('{n} 天后', { n: p.days }) }}
              </span>
            </RouterLink>
          </li>
        </ul>
        <div class="ov-legend ov-small ov-muted">
          <span><i class="urgent"></i>{{ t('7 天内到期，未开自动续费') }}</span>
          <span
            ><i class="auto"></i>{{ t('已开自动续费，到期前从余额扣款') }}</span
          >
          <span><i></i>{{ t('其余') }}</span>
        </div>
      </div>
      <p v-else class="ov-quiet">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        {{ t('未来 30 天没有到期的服务，可以放心。') }}
      </p>
    </section>

    <div class="ov-two">
      <section class="ov-card">
        <header class="ov-head">
          <h2>{{ hasService ? t('我的产品') : t('热门产品') }}</h2>
          <RouterLink to="/buy">{{
            hasService ? t('选购产品') : t('全部产品')
          }}</RouterLink>
        </header>
        <div
          v-if="!hasService && picks.length > 0"
          class="ov-lines"
          :style="gridCols(picks.length)"
        >
          <RouterLink v-for="p in picks" :key="p.id" :to="`/buy/${p.id}`">
            <img :src="p.icon" alt="" />
            <b :title="p.name">{{ p.name }}</b>
            <span class="ov-cnt ov-price">
              <small>¥</small>{{ money(p.price)
              }}<small v-if="p.cycle">/{{ p.cycle }}</small
              ><small>{{ t(' 起') }}</small>
            </span>
            <span class="ov-muted ov-small">
              {{ p.category }}<i v-if="p.hot" class="ov-hot">{{ t('热门') }}</i>
            </span>
            <span class="ov-go">{{ t('去选购') }}</span>
          </RouterLink>
        </div>
        <p v-else-if="!hasService" class="ov-empty">
          {{ t('还没有上架的商品，请联系客服。') }}
        </p>
        <div
          v-else-if="lines.length > 0"
          class="ov-lines"
          :style="gridCols(lines.length + 1)"
        >
          <RouterLink v-for="g in lines" :key="g.key" :to="g.to">
            <img :src="g.icon" alt="" />
            <b>{{ g.title }}</b>
            <span class="ov-cnt" :class="{ zero: g.count === 0 }">{{
              g.count
            }}</span>
            <span class="ov-muted ov-small">{{ g.hint }}</span>
            <span class="ov-go">{{ g.go }}</span>
          </RouterLink>
          <RouterLink class="ov-line-more" to="/buy">
            <b>{{ t('选购更多') }}</b>
            <span class="ov-muted ov-small">{{ t('看看还有哪些产品') }}</span>
            <span class="ov-go">{{ t('去选购') }}</span>
          </RouterLink>
        </div>
      </section>

      <section class="ov-card">
        <header class="ov-head">
          <h2>{{ t('本月费用') }}</h2>
          <RouterLink to="/billing/bills">{{ t('账单管理') }}</RouterLink>
        </header>
        <div class="ov-pad">
          <div class="ov-money">¥{{ money(monthTotal) }}</div>
          <div class="ov-muted ov-small">
            {{ t('本月 1 日至今的付款与扣费，不含退款') }}
          </div>
          <div class="ov-sub">{{ t('本月账单（按商品）') }}</div>
          <template v-if="feeParts.length > 0">
            <div class="ov-bar">
              <i
                v-for="part in feeParts"
                :key="part.name"
                :style="{ opacity: part.opacity, width: `${part.pct}%` }"
              ></i>
            </div>
            <div v-for="part in feeParts" :key="part.name" class="ov-kv">
              <span>{{ part.name }}</span
              ><b>¥{{ money(part.amount) }}</b>
            </div>
          </template>
          <template v-else>
            <div class="ov-kv">
              <span>{{ t('本月还没有账单') }}</span>
            </div>
            <div class="ov-kv">
              <span>{{ t('可用余额') }}</span
              ><b>¥{{ money(dash.total_balance) }}</b>
            </div>
          </template>
        </div>
      </section>
    </div>

    <div class="ov-three">
      <section v-if="acts.length > 0" class="ov-card ov-deco">
        <img :src="iconUrl('icons-feature-2')" alt="" />
        <header class="ov-head">
          <h2>{{ t('最近操作') }}</h2>
          <RouterLink to="/account/activities">{{ t('全部') }}</RouterLink>
        </header>
        <ul class="ov-feed">
          <li v-for="a in acts" :key="a.id">
            <time>{{ shortDate(a.created_at) }}</time>
            <RouterLink
              v-if="a.instance.owned"
              class="ov-feed-link"
              :to="instancePath(a.instance.id, a.instance.product_line)"
            >
              {{ a.instance.name || a.instance.instance_no }}
            </RouterLink>
            <span v-else class="ov-muted">#{{ a.instance.id }}</span>
            <span
              class="ov-feed-act"
              :class="a.result === 'ok' ? 'ov-muted' : 'ov-warn'"
            >
              {{
                a.result === 'ok'
                  ? activityAction(a)
                  : t('{action}失败', { action: activityAction(a) })
              }}
            </span>
          </li>
        </ul>
      </section>

      <section v-else class="ov-card ov-deco">
        <img :src="iconUrl('icons-feature-1')" alt="" />
        <header class="ov-head">
          <h2>{{ t('最近开通') }}</h2>
          <RouterLink to="/instances">{{ t('全部') }}</RouterLink>
        </header>
        <ul v-if="recent.length > 0" class="ov-feed">
          <li v-for="it in recent" :key="it.id">
            <time>{{ shortDate(it.created_at) }}</time>
            <span>{{ it.name || it.instance_no }}</span>
            <span class="ov-muted"
              >{{ it.status === 0 ? t('开通中 · ') : ''
              }}{{ it.product_name }}</span
            >
          </li>
        </ul>
        <p v-else class="ov-feed-empty">
          {{ t('还没有服务。')
          }}<RouterLink to="/buy">{{ t('去选购') }}</RouterLink>
        </p>
      </section>

      <section class="ov-card ov-deco">
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <header class="ov-head">
          <h2>{{ t('公告') }}</h2>
          <RouterLink to="/support/notices">{{ t('全部') }}</RouterLink>
        </header>
        <ul v-if="notices.length > 0" class="ov-feed">
          <li v-for="n in notices" :key="n.id">
            <time>{{ shortDate(n.published_at || n.created_at) }}</time>
            <RouterLink class="ov-feed-link" to="/support/notices">
              {{ n.title }}
            </RouterLink>
          </li>
        </ul>
        <p v-else class="ov-feed-empty">{{ t('暂时没有公告。') }}</p>
      </section>

      <section class="ov-card ov-deco">
        <img :src="iconUrl('icons-feature-6')" alt="" />
        <header class="ov-head">
          <h2>{{ t('账号安全') }}</h2>
        </header>
        <ul class="ov-feed">
          <li v-for="s in security" :key="s.text">
            <span :class="s.done ? 'ov-ok' : 'ov-warn'">
              {{ s.done ? t('已完成') : t('未完成') }}
            </span>
            <span>{{ s.text }}</span>
            <RouterLink v-if="!s.done" :to="s.to">{{ t('去设置') }}</RouterLink>
          </li>
        </ul>
      </section>
    </div>

    <BalanceAlertDialog
      v-model="alertOpen"
      :alert="alert"
      @saved="alert = $event"
    />
  </div>
</template>

<style scoped>
/*
 * 2026-12 样稿：照小诺首页（Ant Design）的样子——浅灰底上排白卡片（无边框、2px 圆角）、
 * 卡片标题 16px 加粗、数字放在浅灰统计块里、动态列表是时间线。
 */
.ov {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px;
  font-size: 14px;
  font-variant-numeric: tabular-nums;
}

.ov-card {
  background: hsl(var(--card));
  border-radius: 2px;
}

.ov-muted {
  color: hsl(var(--muted-foreground));
}

.ov-small {
  font-size: 12px;
}

.ov a {
  color: hsl(var(--primary));
}

/* 欢迎横幅 */
.ov-hello {
  position: relative;
  display: flex;
  align-items: center;
  min-height: 128px;
  padding: 24px;
  overflow: hidden;
}

.ov-hello h1 {
  font-size: 18px;
  font-weight: 600;
  line-height: 1.5;
}

.ov-hello h1 + p {
  margin-top: 4px;
}

.ov-hello-img {
  position: absolute;
  top: 50%;
  right: 24px;
  height: 140%;
  max-height: 200px;
  pointer-events: none;
  transform: translateY(-48%);
}

.ov-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 16px;
}

/* Ant Design 的按钮：默认白底灰边、悬停主色；主按钮实心 */
.ov-btn {
  display: inline-flex;
  align-items: center;
  height: 32px;
  padding: 4px 15px;
  font-size: 14px;
  color: rgb(0 0 0 / 88%) !important;
  white-space: nowrap;
  background: #fff;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
  box-shadow: 0 2px 0 rgb(0 0 0 / 2%);
  transition:
    color 0.2s,
    border-color 0.2s,
    background 0.2s;
}

.ov-btn:hover {
  color: hsl(var(--primary) / 80%) !important;
  border-color: hsl(var(--primary) / 80%);
}

.ov-btn--pri,
.ov-btn--pri:hover {
  color: #fff !important;
  background: hsl(var(--primary));
  border-color: hsl(var(--primary));
  box-shadow: 0 2px 0 hsl(var(--primary) / 10%);
}

.ov-btn--pri:hover {
  background: hsl(var(--primary) / 85%);
  border-color: transparent;
}

/* 待办：一张白卡片里排四个统计块，图标放在浅色方块里。
 * 统计块自己不带底色（主人第一轮意见：不要浅灰底），直接坐在白卡片上；能点的三块鼠标移上去才有浅主色底 */
.ov-todo {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  padding: 24px;
  background: hsl(var(--card));
  border-radius: 2px;
}

.ov-todo .ov-todo-item {
  display: flex;
  gap: 16px;
  align-items: flex-end;
  padding: 8px 12px;
  color: rgb(0 0 0 / 88%) !important;
  background: transparent;
  transition: background 0.2s;
}

.ov-todo .ov-todo-item:hover {
  background: hsl(var(--primary) / 6%);
}

.ov-todo-item > img {
  flex: none;
  align-self: center;
  width: 52px;
  height: 52px;
  padding: 8px;
  object-fit: contain;
  border-radius: 2px;
}

/* 四个图标底色：蓝、橙、红、绿（小诺首页统计块的配色） */
.ov-todo-item:nth-child(1) > img {
  background: #e6f4ff;
}

.ov-todo-item:nth-child(2) > img {
  background: #fff7e6;
}

.ov-todo-item:nth-child(3) > img {
  background: #fff1f0;
}

.ov-todo-item:nth-child(4) > img {
  background: #f6ffed;
}

.ov-todo-item > div {
  display: flex;
  flex-direction: column-reverse;
  margin-right: auto;
}

/* 数字在下、说明在上（统计数值的排法） */
.ov-todo-item > div > .ov-small {
  font-size: 14px;
}

.ov-num {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
}

.ov-num.hot {
  color: #d46b08;
}

.ov-go {
  font-size: 14px;
  color: hsl(var(--primary));
  white-space: nowrap;
}

.ov-bal {
  position: relative;
}

.ov-bal-go::after {
  position: absolute;
  inset: 0;
  content: '';
}

/* 中文不在字间断行，只在空格和标点处换行，「修改」换行时和上一行左对齐 */
.ov-bal-hint {
  word-break: keep-all;
}

.ov-bal-edit {
  position: relative;
  z-index: 1;
  font-size: 12px;
}

/* 卡片标题：16px 加粗，右边「更多」类链接 14px */
.ov-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 20px 24px 0;
}

.ov-head h2 {
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.ov-head a {
  font-size: 14px;
}

.ov-pad {
  padding: 16px 24px 24px;
}

.ov-empty {
  padding: 28px 16px 32px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

/* 到期时间轴 */
.ov-axis {
  position: relative;
  height: 118px;
  margin: 8px 24px 0;
  border-bottom: 1px solid #d9d9d9;
}

.ov-today {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  padding-left: 6px;
  font-size: 11px;
  white-space: nowrap;
  border-left: 2px solid hsl(var(--foreground));
}

.ov-tick {
  position: absolute;
  bottom: -22px;
  font-size: 11px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
  transform: translateX(-50%);
}

.ov-tick.end {
  transform: translateX(-100%);
}

.ov-pin {
  position: absolute;
  bottom: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  transform: translateX(-50%);
}

/* 手机上用的清单，电脑上不出 */
.ov-due-list {
  display: none;
}

.ov-pin--start {
  align-items: flex-start;
  transform: translateX(-4px);
}

.ov-pin--end {
  align-items: flex-end;
  transform: translateX(calc(-100% + 4px));
}

/* 相邻的标签上下错开三层：矮的那个整体盖在高的那根竖线上面（模板里按层数给 z-index），标签不被竖线穿过 */

/* 竖线和圆点对齐：圆点 7px 宽，竖线 1px，往里让 3px */
.ov-pin--start .ov-pin-stem {
  margin-left: 3px;
}

.ov-pin--end .ov-pin-stem {
  margin-right: 3px;
}

.ov-pin-lab {
  max-width: 260px;
  padding: 0 7px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  line-height: 20px;
  color: rgb(0 0 0 / 88%);
  white-space: nowrap;
  background: #fafafa;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
}

.ov-pin-stem {
  width: 1px;
  background: hsl(var(--muted-foreground));
}

.ov-pin-ball {
  width: 7px;
  height: 7px;
  margin-bottom: -4px;
  background: hsl(var(--muted-foreground));
  border-radius: 50%;
}

.ov-pin.urgent .ov-pin-lab {
  color: #d46b08;
  background: #fff7e6;
  border-color: #ffd591;
}

.ov-pin.urgent .ov-pin-ball {
  background: #fa8c16;
}

.ov-pin.auto .ov-pin-lab {
  color: #389e0d;
  background: #f6ffed;
  border-color: #b7eb8f;
}

.ov-pin.auto .ov-pin-ball {
  background: #52c41a;
}

.ov-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 18px;
  padding: 32px 24px 20px;
}

.ov-legend i {
  display: inline-block;
  width: 8px;
  height: 8px;
  margin-right: 6px;
  background: hsl(var(--muted-foreground));
  border-radius: 50%;
}

.ov-legend i.urgent {
  background: #fa8c16;
}

.ov-legend i.auto {
  background: #52c41a;
}

/* 产品与费用 */
.ov-two {
  display: grid;
  grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr);
  gap: 12px;
}

.ov-two > .ov-card {
  display: flex;
  flex-direction: column;
}

/* 产品格子：卡片里的浅灰块，块与块之间留缝（小诺首页「运维一览」） */
.ov-lines {
  display: grid;
  flex: 1;

  /* 列数由 gridCols() 按格子数算好传进来，见脚本里的说明 */
  grid-template-columns: repeat(var(--cols-wide, 3), minmax(0, 1fr));
  gap: 12px;
  padding: 16px 24px 24px;
}

.ov-lines a {
  position: relative;
  display: flex;
  flex-direction: column;
  min-height: 132px;
  padding: 16px;
  color: rgb(0 0 0 / 88%) !important;
  background: #fafafa;
  border-radius: 2px;
  transition: background 0.2s;
}

.ov-lines a:hover {
  background: hsl(var(--primary) / 6%);
}

.ov-lines img {
  position: absolute;
  top: 12px;
  right: 12px;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.ov-lines b {
  padding-right: 52px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 14px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.ov-cnt {
  margin-top: 4px;
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
}

.ov-cnt.zero {
  color: hsl(var(--muted-foreground));
}

/* 价格放到右上角图标的下面，长价格（¥1,200.00 起）不和图标挤在一起 */
.ov-lines .ov-price {
  margin-top: 22px;
  font-size: 22px;
}

.ov-price small {
  font-size: 13px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.ov-hot {
  padding: 0 6px;
  margin-left: 6px;
  font-size: 12px;
  font-style: normal;
  color: #d46b08;
  background: #fff7e6;
  border: 1px solid #ffd591;
  border-radius: 2px;
}

.ov-lines a.ov-line-more {
  justify-content: center;
  background: #fff;
  border: 1px dashed #d9d9d9;
}

.ov-lines a.ov-line-more:hover {
  border-color: hsl(var(--primary));
}

/* 没有到期项时的一行提示 */
.ov-quiet {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 16px 24px 24px;
  color: hsl(var(--muted-foreground));
}

.ov-quiet img {
  width: 40px;
  height: 40px;
  object-fit: contain;
}

/* 新客户三步 */
.ov-steps {
  display: grid;
  grid-template-columns: repeat(var(--steps, 3), minmax(0, 1fr));
  gap: 16px;
  padding: 16px 24px 24px;
}

.ov-step {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 16px;
  color: rgb(0 0 0 / 88%) !important;
  background: hsl(var(--primary) / 5%);
  border: 1px solid hsl(var(--primary) / 20%);
  border-radius: 2px;
}

.ov-step:hover {
  border-color: hsl(var(--primary));
}

.ov-step.done {
  background: #fafafa;
  border-color: #f0f0f0;
}

.ov-step img {
  flex: none;
  width: 56px;
  height: 56px;
  object-fit: contain;
}

.ov-step > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  margin-right: auto;
}

.ov-step b {
  font-size: 15px;
  font-weight: 600;
}

.ov-step-ok {
  font-size: 14px;
  color: #389e0d;
  white-space: nowrap;
}

.ov-step-btn {
  height: 32px;
  padding: 4px 15px;
  font-size: 14px;
}

.ov-lines .ov-go {
  padding-top: 10px;
  margin-top: auto;
}

/* 本月费用 */
.ov-money {
  font-size: 30px;
  font-weight: 600;
  line-height: 1.3;
}

.ov-kv {
  display: flex;
  justify-content: space-between;
  padding: 10px 0;
  font-size: 14px;
  border-top: 1px solid #f0f0f0;
}

.ov-kv b {
  font-weight: 600;
}

/* 没有消费明细时，金额和下面的行之间留出间距 */
.ov-sub {
  margin-top: 16px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.ov-sub + .ov-kv {
  border-top: 0;
}

.ov-bar {
  display: flex;
  height: 8px;
  margin: 12px 0 4px;
  overflow: hidden;
  background: rgb(0 0 0 / 6%);
  border-radius: 100px;
}

.ov-bar i {
  display: block;
  height: 100%;
  background: hsl(var(--primary));
}

.ov-bar + .ov-kv {
  border-top: 0;
}

/* 底部三张卡 */
.ov-three {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.ov-deco {
  position: relative;
  min-height: 168px;
  overflow: hidden;
}

/* 角上的装饰插画：小诺的卡片不放插画，藏起来 */
.ov-deco > img {
  display: none;
}

/* 动态列表排成时间线：空心圆点加竖线，时间放右边（小诺首页「访问记录」） */
.ov-feed {
  padding: 20px 24px 8px;
  margin: 0;
  list-style: none;
}

.ov-feed li {
  position: relative;
  display: flex;
  gap: 10px;
  min-width: 0;
  padding: 0 0 16px 24px;
  font-size: 14px;
  line-height: 22px;
}

.ov-feed li::before {
  position: absolute;
  top: 6px;
  left: 0;
  box-sizing: border-box;
  width: 10px;
  height: 10px;
  content: '';
  background: #fff;
  border: 2px solid hsl(var(--primary));
  border-radius: 50%;
}

.ov-feed li::after {
  position: absolute;
  top: 18px;
  bottom: 2px;
  left: 4px;
  content: '';
  border-left: 2px solid #f0f0f0;
}

.ov-feed li:last-child::after {
  display: none;
}

/* 结果不好（失败、未完成）的圆点换成橙色，已完成的换成绿色 */
.ov-feed li:has(.ov-warn)::before {
  border-color: #fa8c16;
}

.ov-feed li:has(.ov-ok)::before {
  border-color: #52c41a;
}

.ov-feed time {
  order: 9;
  min-width: 40px;
  margin-left: auto;
  font-size: 14px;
  line-height: 22px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.ov-feed-link {
  overflow: hidden;
  text-overflow: ellipsis;
  color: rgb(0 0 0 / 88%) !important;
  white-space: nowrap;
}

/* 操作名整个写在一行：实例名长的时候让实例名去截断，不把操作名挤成一字一行 */
.ov-feed-act {
  flex: none;
  white-space: nowrap;
}

.ov-feed-link:hover {
  color: hsl(var(--primary)) !important;
}

.ov-feed-empty {
  padding: 20px 24px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.ov-ok {
  color: #389e0d;
  white-space: nowrap;
}

.ov-warn {
  color: #d46b08;
  white-space: nowrap;
}

@media (width <= 1500px) {
  .ov-lines {
    grid-template-columns: repeat(var(--cols-mid, 3), minmax(0, 1fr));
  }
}

@media (width <= 980px) {
  .ov-lines {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .ov-todo {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .ov-two,
  .ov-three,
  .ov-steps {
    grid-template-columns: 1fr;
  }

  .ov-hello-img {
    right: -10%;
    opacity: 0.25;
  }

  .ov-axis-wrap {
    overflow-x: auto;
  }

  .ov-axis {
    min-width: 640px;

    /* 靠左的标签以圆点为中心向两边展开，左边留出半个标签的位置 */
    margin-left: 56px;
  }
}

@media (width <= 700px) {
  /* 时间轴在手机上放不下：收起来，换成一行一台的清单 */
  .ov-axis {
    display: none;
  }

  .ov-due-list {
    display: block;
    padding: 0 16px;
  }

  .ov-due-list li + li {
    border-top: 1px solid #f0f0f0;
  }

  .ov-due-list a {
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 10px 0;
    color: inherit;
  }

  .ov-due-list i {
    flex: none;
    width: 7px;
    height: 7px;
    background: hsl(var(--muted-foreground));
    border-radius: 50%;
  }

  .ov-due-list i.urgent {
    background: #fa8c16;
  }

  .ov-due-list i.auto {
    background: #52c41a;
  }

  .ov-due-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ov-due-days {
    flex: none;
    color: hsl(var(--muted-foreground));
  }

  .ov-due-days.urgent {
    color: #d46b08;
  }

  .ov-due-days.auto {
    color: #389e0d;
  }

  .ov-legend {
    gap: 6px 18px;
    padding: 12px 16px 16px;
  }
}

@media (width <= 560px) {
  .ov {
    gap: 8px;
    padding: 8px;
  }

  .ov-hello,
  .ov-todo {
    padding: 16px;
  }

  /* 手机上横幅只有一栏宽，插画只能压在问候语和按钮下面，字叠在图上显得乱：不放插画 */
  .ov-hello-img {
    display: none;
  }

  .ov-head {
    padding: 16px 16px 0;
  }

  .ov-pad,
  .ov-lines,
  .ov-steps {
    padding: 12px 16px 16px;
  }

  .ov-feed {
    padding: 16px 16px 4px;
  }

  /* 手机上统计块两个一排（小诺手机版首页的样子）：图标、数字、说明、去处竖着排 */
  .ov-todo {
    gap: 12px;
  }

  .ov-todo .ov-todo-item {
    flex-direction: column;
    gap: 8px;
    align-items: flex-start;
    padding: 8px;
  }

  .ov-todo-item > img {
    align-self: flex-start;
    width: 44px;
    height: 44px;
    padding: 6px;
  }

  .ov-todo-item > div {
    margin-right: 0;
  }

  .ov-lines {
    gap: 8px;
  }
}
</style>

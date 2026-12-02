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
import {
  groupIconUrl,
  iconUrl,
  instancePath,
  lineByKey,
  lineGroups,
  loadLines,
} from '#/console/lines';
import { featureOn } from '#/console/site';
import BalanceAlertDialog from '#/views/billing/parts/balance-alert-dialog.vue';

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
  if (h < 6) return '夜深了';
  if (h < 12) return '上午好';
  if (h < 18) return '下午好';
  return '晚上好';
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
      const t = it.expire_at ? new Date(it.expire_at).getTime() : Number.NaN;
      return { days: Math.ceil((t - now) / DAY), it };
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
  if (loading.value) return '正在读取你的服务…';
  if (dash.expiring_service_count > 0) {
    return urgentCount.value > 0
      ? `有 ${dash.expiring_service_count} 项服务即将到期，其中 ${urgentCount.value} 项没开自动续费。`
      : `有 ${dash.expiring_service_count} 项服务即将到期，都已开启自动续费。`;
  }
  // 刚付款、还在开通的（实例 status 0）：后端的「服务中」不算它们，单独说一句
  const pending = instances.value.filter((it) => it.status === 0).length;
  if (dash.active_service_count > 0) {
    return pending > 0
      ? `${dash.active_service_count} 项服务运行中，${pending} 项正在开通。`
      : `${dash.active_service_count} 项服务运行中，近期没有到期的。`;
  }
  if (pending > 0) return `${pending} 项服务正在开通，一般几分钟内开好。`;
  return '还没有已购的服务，先去选一款产品。';
});

const balanceHint = computed(() => {
  const a = alert.value;
  if (!a || Number(a.effective) <= 0) return '可用余额';
  return `可用余额，低于 ¥${money(a.effective)} 时提醒`;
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
      cycle: CYCLE_TEXT[p.cycle || ''] || '',
      hot: Boolean(p.hot),
      icon: lineIconFor(`${p.category_name || ''} ${p.name}`, i),
      id: p.id,
      name: p.name,
      price: p.price!,
    })),
);

const STEP_COUNT: Record<number, string> = { 1: '一', 2: '两', 3: '三' };

/** 新客户的三步（实名关着时两步）：做完一步勾一步 */
const steps = computed(() =>
  [
    {
      action: '去认证',
      desc: '购买和开票都需要先完成实名',
      done: realName.value.ok,
      icon: iconUrl('icons-feature-6'),
      title: '实名认证',
      to: '/account/realname',
    },
    {
      action: '去充值',
      desc: '余额可用于下单和自动续费',
      done: Number(dash.total_balance) > 0,
      icon: iconUrl('icons-promo-3'),
      title: '账户充值',
      to: '/billing/recharge',
    },
    {
      action: '去选购',
      desc: '选一款产品，付款后几分钟内开通',
      done: hasService.value,
      icon: iconUrl('icons-product-1'),
      title: '选购第一款产品',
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
      let hint = count > 0 ? `共 ${count} ${unit}` : `还没有${g.title}`;
      if (s && s.total === count) {
        const parts = [`${s.running} ${unit}服务中`];
        if (s.pending > 0) parts.push(`${s.pending} ${unit}开通中`);
        if (s.paused > 0) parts.push(`${s.paused} ${unit}已暂停`);
        if (s.expired > 0) parts.push(`${s.expired} ${unit}已过期`);
        hint = parts.join('，');
      }
      return {
        count,
        go: count > 0 ? `进入${g.title}` : '去了解',
        hint,
        icon: groupIconUrl(g),
        key: g.key,
        title: g.title,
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
  if (restSum > 0) top.push({ amount: restSum, name: '其他' });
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
      text: realName.value.ok ? '实名认证' : `实名认证：${realName.value.text}`,
      to: '/account/realname',
    },
    {
      done: me.value.has_password !== false,
      text: '登录密码',
      to: '/account/security',
    },
    {
      done: Boolean(me.value.phone),
      text: '绑定手机',
      to: '/account/security',
    },
    {
      done: Boolean(me.value.email),
      text: '绑定邮箱',
      to: '/account/security',
    },
  ].filter((x) => x.to !== '/account/realname' || featureOn('realname')),
);

onMounted(async () => {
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
});
</script>

<template>
  <div v-loading="loading" class="ov">
    <section class="ov-hello ov-card">
      <div>
        <h1>{{ hello }}，{{ userName }}</h1>
        <p class="ov-muted">{{ summary }}</p>
        <div class="ov-actions">
          <RouterLink class="ov-btn ov-btn--pri" to="/buy">选购产品</RouterLink>
          <RouterLink class="ov-btn" to="/billing/recharge">充值</RouterLink>
          <RouterLink class="ov-btn" to="/support/tickets">提交工单</RouterLink>
          <RouterLink
            v-if="featureOn('invoice')"
            class="ov-btn"
            to="/billing/invoices"
            >申请发票</RouterLink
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
            待支付账单<template v-if="dash.pending_invoice_count > 0"
              >，共 ¥{{ money(dash.pending_invoice_amount) }}</template
            >
          </div>
        </div>
        <span class="ov-go">去支付</span>
      </RouterLink>
      <RouterLink class="ov-card ov-todo-item" to="/billing/renewals">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <div>
          <div class="ov-num" :class="{ hot: dash.expiring_service_count > 0 }">
            {{ dash.expiring_service_count }}
          </div>
          <div class="ov-muted ov-small">即将到期</div>
        </div>
        <span class="ov-go">去续费</span>
      </RouterLink>
      <RouterLink class="ov-card ov-todo-item" to="/support/tickets">
        <img :src="iconUrl('icons-feature-4')" alt="" />
        <div>
          <div class="ov-num">{{ pendingTickets }}</div>
          <div class="ov-muted ov-small">待处理工单</div>
        </div>
        <span class="ov-go">查看</span>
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
              {{ Number(alert.effective) > 0 ? '修改' : '设置预警' }}
            </button>
          </div>
        </div>
        <RouterLink class="ov-go ov-bal-go" to="/billing/recharge">
          充值
        </RouterLink>
      </div>
    </section>

    <section v-if="!loading && !hasService" class="ov-card">
      <header class="ov-head">
        <h2>{{ STEP_COUNT[steps.length] ?? steps.length }}步开始使用</h2>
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
          <span v-if="st.done" class="ov-step-ok">已完成</span>
          <span v-else class="ov-btn ov-btn--pri ov-step-btn">{{
            st.action
          }}</span>
        </RouterLink>
      </div>
    </section>

    <section v-else class="ov-card">
      <header class="ov-head">
        <h2>未来 30 天到期</h2>
        <RouterLink to="/billing/renewals">续费管理</RouterLink>
      </header>
      <div v-if="dues.length > 0" class="ov-axis-wrap">
        <div class="ov-axis">
          <span class="ov-today">今天</span>
          <span
            v-for="d in [7, 14, 21, 30]"
            :key="d"
            class="ov-tick"
            :class="{ end: d === 30 }"
            :style="{ left: `${(d / 30) * 100}%` }"
          >
            {{ d }} 天后
          </span>
          <RouterLink
            v-for="p in dues"
            :key="p.id"
            class="ov-pin"
            :class="[`ov-pin--${p.side}`, { auto: p.auto, urgent: p.urgent }]"
            :style="{ left: p.left }"
            to="/billing/renewals"
          >
            <span class="ov-pin-lab" :title="p.name"
              >{{ p.name }}，{{ p.days }} 天后</span
            >
            <span
              class="ov-pin-stem"
              :style="{ height: `${18 + p.level * 28}px` }"
            ></span>
            <span class="ov-pin-ball"></span>
          </RouterLink>
        </div>
        <div class="ov-legend ov-small ov-muted">
          <span><i class="urgent"></i>7 天内到期，未开自动续费</span>
          <span><i class="auto"></i>已开自动续费，到期前从余额扣款</span>
          <span><i></i>其余</span>
        </div>
      </div>
      <p v-else class="ov-quiet">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        未来 30 天没有到期的服务，可以放心。
      </p>
    </section>

    <div class="ov-two">
      <section class="ov-card">
        <header class="ov-head">
          <h2>{{ hasService ? '我的产品' : '热门产品' }}</h2>
          <RouterLink to="/buy">{{
            hasService ? '选购产品' : '全部产品'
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
              ><small> 起</small>
            </span>
            <span class="ov-muted ov-small">
              {{ p.category }}<i v-if="p.hot" class="ov-hot">热门</i>
            </span>
            <span class="ov-go">去选购</span>
          </RouterLink>
        </div>
        <p v-else-if="!hasService" class="ov-empty">
          还没有上架的商品，请联系客服。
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
            <b>选购更多</b>
            <span class="ov-muted ov-small">看看还有哪些产品</span>
            <span class="ov-go">去选购</span>
          </RouterLink>
        </div>
      </section>

      <section class="ov-card">
        <header class="ov-head">
          <h2>本月费用</h2>
          <RouterLink to="/billing/bills">账单管理</RouterLink>
        </header>
        <div class="ov-pad">
          <div class="ov-money">¥{{ money(monthTotal) }}</div>
          <div class="ov-muted ov-small">
            本月 1 日至今的付款与扣费，不含退款
          </div>
          <div class="ov-sub">本月账单（按商品）</div>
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
              <span>本月还没有账单</span>
            </div>
            <div class="ov-kv">
              <span>可用余额</span><b>¥{{ money(dash.total_balance) }}</b>
            </div>
          </template>
        </div>
      </section>
    </div>

    <div class="ov-three">
      <section v-if="acts.length > 0" class="ov-card ov-deco">
        <img :src="iconUrl('icons-feature-2')" alt="" />
        <header class="ov-head">
          <h2>最近操作</h2>
          <RouterLink to="/account/activities">全部</RouterLink>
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
            <span :class="a.result === 'ok' ? 'ov-muted' : 'ov-warn'">
              {{ a.action_label || a.action
              }}{{ a.result === 'ok' ? '' : '失败' }}
            </span>
          </li>
        </ul>
      </section>

      <section v-else class="ov-card ov-deco">
        <img :src="iconUrl('icons-feature-1')" alt="" />
        <header class="ov-head">
          <h2>最近开通</h2>
          <RouterLink to="/instances">全部</RouterLink>
        </header>
        <ul v-if="recent.length > 0" class="ov-feed">
          <li v-for="it in recent" :key="it.id">
            <time>{{ shortDate(it.created_at) }}</time>
            <span>{{ it.name || it.instance_no }}</span>
            <span class="ov-muted"
              >{{ it.status === 0 ? '开通中 · ' : ''
              }}{{ it.product_name }}</span
            >
          </li>
        </ul>
        <p v-else class="ov-feed-empty">
          还没有服务。<RouterLink to="/buy">去选购</RouterLink>
        </p>
      </section>

      <section class="ov-card ov-deco">
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <header class="ov-head">
          <h2>公告</h2>
          <RouterLink to="/support/notices">全部</RouterLink>
        </header>
        <ul v-if="notices.length > 0" class="ov-feed">
          <li v-for="n in notices" :key="n.id">
            <time>{{ shortDate(n.published_at || n.created_at) }}</time>
            <RouterLink class="ov-feed-link" to="/support/notices">
              {{ n.title }}
            </RouterLink>
          </li>
        </ul>
        <p v-else class="ov-feed-empty">暂时没有公告。</p>
      </section>

      <section class="ov-card ov-deco">
        <img :src="iconUrl('icons-feature-6')" alt="" />
        <header class="ov-head"><h2>账号安全</h2></header>
        <ul class="ov-feed">
          <li v-for="s in security" :key="s.text">
            <span :class="s.done ? 'ov-ok' : 'ov-warn'">
              {{ s.done ? '已完成' : '未完成' }}
            </span>
            <span>{{ s.text }}</span>
            <RouterLink v-if="!s.done" :to="s.to">去设置</RouterLink>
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
.ov {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  font-size: 14px;
  font-variant-numeric: tabular-nums;
}

.ov-card {
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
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
  min-height: 132px;
  padding: 22px 24px;
  overflow: hidden;
  background: linear-gradient(
    100deg,
    hsl(var(--card)) 0 46%,
    hsl(var(--primary) / 10%) 100%
  );
}

.ov-hello h1 {
  font-size: 20px;
  font-weight: 600;
  line-height: 1.4;
}

.ov-hello-img {
  position: absolute;
  top: 50%;
  right: 3%;
  height: 165%;
  max-height: 260px;
  pointer-events: none;
  transform: translateY(-46%);
}

.ov-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 14px;
}

.ov-btn {
  display: inline-flex;
  align-items: center;
  height: 34px;
  padding: 0 16px;
  font-size: 14px;
  color: hsl(var(--primary)) !important;
  white-space: nowrap;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ov-btn:hover {
  color: hsl(var(--primary)) !important;
  border-color: hsl(var(--primary));
}

.ov-btn--pri,
.ov-btn--pri:hover {
  color: hsl(var(--primary-foreground)) !important;
  background: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

/* 待办 */
.ov-todo {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.ov-todo-item {
  display: flex;
  gap: 14px;
  align-items: flex-end;
  padding: 14px 16px;
  color: hsl(var(--foreground)) !important;
}

.ov-todo-item:hover {
  border-color: hsl(var(--primary));
}

.ov-todo-item > img {
  flex: none;
  align-self: center;
  width: 52px;
  height: 52px;
  object-fit: contain;
}

.ov-todo-item > div {
  margin-right: auto;
}

.ov-num {
  font-size: 26px;
  font-weight: 600;
  line-height: 1.15;
}

.ov-num.hot {
  color: #b4540a;
}

.ov-go {
  font-size: 12px;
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

/* 卡片标题 */
.ov-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 14px 16px 0;
}

.ov-head h2 {
  font-size: 14px;
  font-weight: 600;
}

.ov-head a {
  font-size: 12px;
}

.ov-pad {
  padding: 14px 16px 16px;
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
  margin: 6px 16px 0;
  border-bottom: 1px solid hsl(var(--border));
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

.ov-pin--start {
  align-items: flex-start;
  transform: translateX(-4px);
}

.ov-pin--end {
  align-items: flex-end;
  transform: translateX(calc(-100% + 4px));
}

/* 竖线和圆点对齐：圆点 7px 宽，竖线 1px，往里让 3px */
.ov-pin--start .ov-pin-stem {
  margin-left: 3px;
}

.ov-pin--end .ov-pin-stem {
  margin-right: 3px;
}

.ov-pin-lab {
  max-width: 260px;
  padding: 2px 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  color: hsl(var(--foreground));
  white-space: nowrap;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 4px;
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
  color: #b4540a;
  background: #fdf1e3;
  border-color: #f3cfa2;
}

.ov-pin.urgent .ov-pin-ball {
  background: #b4540a;
}

.ov-pin.auto .ov-pin-lab {
  color: #18794e;
  background: #e8f5ee;
  border-color: #bfe3cf;
}

.ov-pin.auto .ov-pin-ball {
  background: #18794e;
}

.ov-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 18px;
  padding: 30px 16px 14px;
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
  background: #b4540a;
}

.ov-legend i.auto {
  background: #18794e;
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

.ov-lines {
  display: grid;
  flex: 1;

  /* 列数由 gridCols() 按格子数算好传进来，见脚本里的说明 */
  grid-template-columns: repeat(var(--cols-wide, 3), minmax(0, 1fr));
  margin-top: 12px;
  overflow: hidden;
  border-top: 1px solid hsl(var(--border));
  border-radius: 0 0 8px 8px;
}

.ov-lines a {
  position: relative;
  display: flex;
  flex-direction: column;
  min-height: 132px;
  padding: 14px 16px;
  margin-bottom: -1px;
  color: hsl(var(--foreground)) !important;
  background: hsl(var(--card));

  /* 用每格自己的右、下边线画分隔，空着的格子不会露出底色 */
  border-right: 1px solid hsl(var(--border));
  border-bottom: 1px solid hsl(var(--border));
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
  font-size: 13px;
  font-weight: 500;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.ov-cnt {
  margin-top: 4px;
  font-size: 26px;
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
  font-size: 11px;
  font-style: normal;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 3px;
}

.ov-lines a.ov-line-more {
  justify-content: center;
  background: hsl(var(--muted) / 40%);
}

/* 没有到期项时的一行提示 */
.ov-quiet {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 14px 16px 18px;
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
  gap: 12px;
  padding: 12px 16px 16px;
}

.ov-step {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 14px 16px;
  color: hsl(var(--foreground)) !important;
  background: hsl(var(--primary) / 5%);
  border: 1px solid hsl(var(--primary) / 14%);
  border-radius: 8px;
}

.ov-step:hover {
  border-color: hsl(var(--primary));
}

.ov-step.done {
  background: hsl(var(--muted) / 40%);
  border-color: hsl(var(--border));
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
  font-size: 13px;
  color: #18794e;
  white-space: nowrap;
}

.ov-step-btn {
  height: 30px;
  padding: 0 14px;
  font-size: 13px;
}

.ov-lines .ov-go {
  padding-top: 10px;
  margin-top: auto;
}

/* 本月费用 */
.ov-money {
  font-size: 28px;
  font-weight: 600;
  line-height: 1.2;
}

.ov-kv {
  display: flex;
  justify-content: space-between;
  padding: 8px 0;
  font-size: 13px;
  border-top: 1px solid hsl(var(--border));
}

.ov-kv b {
  font-weight: 600;
}

/* 没有消费明细时，金额和下面的行之间留出间距 */
.ov-sub {
  margin-top: 14px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ov-sub + .ov-kv {
  border-top: 0;
}

.ov-bar {
  display: flex;
  height: 6px;
  margin: 12px 0 2px;
  overflow: hidden;
  background: hsl(var(--border));
  border-radius: 3px;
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

.ov-deco > img {
  position: absolute;
  right: 14px;
  bottom: 10px;
  width: 84px;
  height: 84px;
  pointer-events: none;
  object-fit: contain;
  opacity: 0.92;
}

.ov-feed {
  padding: 8px 110px 14px 16px;
  margin: 0;
  list-style: none;
}

.ov-feed li {
  display: flex;
  gap: 10px;
  padding: 7px 0;
  font-size: 13px;
  border-top: 1px solid hsl(var(--border));
}

.ov-feed li:first-child {
  border-top: 0;
}

.ov-feed time {
  min-width: 40px;
  font-size: 12px;
  line-height: 20px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.ov-feed-link {
  overflow: hidden;
  text-overflow: ellipsis;
  color: hsl(var(--foreground)) !important;
  white-space: nowrap;
}

.ov-feed-link:hover {
  color: hsl(var(--primary)) !important;
}

.ov-feed-empty {
  padding: 18px 16px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.ov-ok {
  color: #18794e;
  white-space: nowrap;
}

.ov-warn {
  color: #b4540a;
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

  .ov-deco > img {
    display: none;
  }

  .ov-feed {
    padding-right: 16px;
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

@media (width <= 560px) {
  .ov-todo {
    grid-template-columns: 1fr;
  }
}
</style>

<!--
  工作台（管理后台首页）。

  版式照客户端的总览页：问候和常用入口、等着处理的事、业务概况、收款、最近动态。
  数字全部来自现有的管理端接口（见 api/smart/index.ts 的 getAdminDashboard，以及订单、
  工单、实名待审的列表接口），没有接口的东西不摆。没有对应权限点的管理员看不到那一块，
  也不发那个请求。
-->
<template>
  <kit-page bare class="ah">
    <!-- 首次部署配置引导：配完自己消失 -->
    <SetupGuide />

    <section class="sc-card ah-hello">
      <div class="ah-hello-txt">
        <h1>{{ greetingText }}{{ $t('greeting.sep') }}{{ userName }}</h1>
        <p class="sc-muted">{{ summary }}</p>
        <div class="ah-act">
          <RouterLink
            v-for="(a, i) in actions"
            :key="a.to"
            class="sc-btn"
            :class="{ 'sc-btn--pri': i === 0 }"
            :to="a.to"
            >{{ a.label }}</RouterLink
          >
        </div>
      </div>
      <img class="ah-hello-img" :src="heroImg" alt="" />
    </section>

    <div v-if="todos.length" class="kit-stats">
      <RouterLink v-for="c in todos" :key="c.to" class="kit-stat" :to="c.to">
        <img :src="art(c.art)" alt="" />
        <div class="kit-stat__main">
          <div class="kit-stat__n" :class="{ 'is-hot': c.n > 0 }">{{
            c.n
          }}</div>
          <div class="kit-stat__label">{{ c.label }}</div>
        </div>
        <span class="kit-stat__go">{{ c.go }}</span>
      </RouterLink>
    </div>

    <div class="ah-two">
      <section v-if="lines.length" class="sc-card ah-card">
        <h2>{{ $t('业务概况') }}</h2>
        <div class="ah-lines">
          <RouterLink v-for="l in lines" :key="l.to" :to="l.to">
            <img :src="art(l.art)" alt="" />
            <b>{{ l.label }}</b>
            <span class="ah-cnt" :class="{ zero: !l.n }">{{ l.n }}</span>
            <span class="ah-st">{{ l.st }}</span>
            <span class="ah-go">{{ l.go }}</span>
          </RouterLink>
        </div>
      </section>

      <section v-if="canPayments" class="sc-card ah-card">
        <h2>
          {{ $t('近 7 日收款') }}
          <RouterLink to="/finance/payments">{{ $t('支付记录') }}</RouterLink>
        </h2>
        <div class="ah-pad">
          <div class="ah-money">{{ curSymbol }}{{ money(revenue7d) }}</div>
          <div class="sc-muted sc-small">
            {{
              t('本月合计 {cur}{v1}', {
                cur: curSymbol,
                v1: money(biz.revenueMonth)
              })
            }}
          </div>
          <!-- 每天一根柱子；鼠标移上去看当天的数，最高的那天一直标着 -->
          <ol class="ah-cols" :aria-label="$t('近 7 日收款')">
            <li
              v-for="d in revenueCols"
              :key="d.date"
              :class="{ peak: d.peak }"
              :aria-label="`${d.date} ${curSymbol}${money(d.amount)}`"
            >
              <span class="ah-col-v">{{ curSymbol }}{{ money(d.amount) }}</span>
              <i :style="{ height: d.height }"></i>
              <time>{{ d.date }}</time>
            </li>
          </ol>
        </div>
      </section>
    </div>

    <div class="ah-three">
      <section v-if="canOrders" class="sc-card ah-card">
        <h2>
          {{ $t('最近订单') }}
          <RouterLink to="/finance/orders">{{ $t('订单管理') }}</RouterLink>
        </h2>
        <ul v-if="recentOrders.length" class="ah-feed">
          <li v-for="o in recentOrders" :key="o.id">
            <time>{{ shortTime(o.created_at) }}</time>
            <span class="ah-feed-main">
              <span class="sc-mono">{{ o.order_no }}</span>
              <span class="sc-muted">{{
                o.tenant_name || `#${o.tenant_id}`
              }}</span>
            </span>
            <b>{{ curSymbol }}{{ money(o.payable_amount) }}</b>
            <el-tag
              size="small"
              :type="(ORDER_STATUS[o.status]?.type as any) || 'info'"
              >{{
                ORDER_STATUS[o.status] ? t(ORDER_STATUS[o.status]!.text) : o.status
              }}</el-tag
            >
          </li>
        </ul>
        <p v-else class="ah-none">{{ $t('还没有订单') }}</p>
      </section>

      <section v-if="canTickets" class="sc-card ah-card">
        <h2>
          {{ $t('待处理工单') }}
          <RouterLink to="/support/tickets">{{ $t('工单管理') }}</RouterLink>
        </h2>
        <ul v-if="pendingTickets.length" class="ah-feed">
          <li v-for="k in pendingTickets" :key="k.id">
            <time>{{ shortTime(k.created_at) }}</time>
            <RouterLink class="ah-feed-main" :to="`/support/tickets/${k.id}`">
              <span>{{ k.title }}</span>
              <span class="sc-muted">{{ k.user_name || k.ticket_no }}</span>
            </RouterLink>
            <el-tag
              v-if="TICKET_PRIORITY[k.priority]"
              size="small"
              effect="plain"
              :type="(TICKET_PRIORITY[k.priority].type as any) || 'primary'"
              >{{ t(TICKET_PRIORITY[k.priority].text) }}</el-tag
            >
          </li>
        </ul>
        <p v-else class="ah-none">{{ $t('没有待处理的工单') }}</p>
      </section>

      <section v-if="canDomains" class="sc-card ah-card">
        <h2>
          {{ $t('资源域') }}
          <RouterLink v-if="canPools" to="/res/pools">{{
            $t('资源池')
          }}</RouterLink>
        </h2>
        <ul v-if="biz.domains.length" class="ah-feed">
          <li v-for="d in biz.domains" :key="d.name">
            <span class="ah-feed-main">
              <span>{{ d.name }}</span>
              <span class="sc-muted">{{ d.region }}</span>
            </span>
            <el-tag size="small" :type="d.online ? 'success' : 'info'">{{
              d.online ? $t('在线') : $t('停用')
            }}</el-tag>
          </li>
        </ul>
        <p v-else class="ah-none">{{ $t('还没有资源域') }}</p>
      </section>
    </div>
  </kit-page>
</template>

<script lang="ts" setup>
  import { computed, onMounted, reactive, ref } from 'vue';
  import { RouterLink } from 'vue-router';
  import { art, hasPermission, useI18n } from '#/admin/kit';
  import { editionHas } from '#/console/edition';
  import heroImg from '#/assets/hero-cloud.webp';
  import SetupGuide from '@/components/SetupGuide/index.vue';
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  import { useLive } from '@/utils/live';
  import { useUserStore } from '@/store/modules/user';
  import { getAdminDashboard, type AdminDashboard } from '@/api/smart';
  import {
    adminListPendingRealName,
    ORDER_STATUS,
    pageList
  } from '@/api/smart/finance';
  import {
    adminListTickets,
    TICKET_PRIORITY,
    type TicketItem
  } from '@/api/smart/ticket';

  defineOptions({ name: 'Dashboard' });

  loadCurrencies();
  const { t } = useI18n();
  const userStore = useUserStore();
  const userName = computed(() => userStore.info?.nickname || t('管理员'));

  const greetingText = computed(() => {
    const h = new Date().getHours();
    if (h < 6) return t('夜深了，注意休息');
    if (h < 9) return t('早上好');
    if (h < 12) return t('上午好');
    if (h < 14) return t('中午好');
    if (h < 18) return t('下午好');
    return t('晚上好');
  });

  // 每一块对应菜单里的一页；没有那一页权限点的管理员不显示这一块
  const canTenants = hasPermission('admin:tenants:get');
  const canProducts = hasPermission('admin:products:get');
  const canOrders = hasPermission('admin:orders:get');
  const canInvoices = hasPermission('admin:invoices:get');
  const canPayments = hasPermission('admin:payments:get');
  const canRefunds = hasPermission('admin:refunds:get');
  const canInstances = hasPermission('admin:service-instances:get');
  const canPools = hasPermission('admin:resource-pools:get');
  const canDomains = hasPermission('admin:resource-domains:get');
  const canTickets = hasPermission('admin:tickets:get');
  // 实名只进商业版：社区版没有实名审批，也不去问待审数
  const canRealName =
    editionHas('realname') && hasPermission('admin:real-name:pending:get');

  /** 平台统计：各列表接口的总数，加最近 200 笔成功支付按日汇总 */
  const biz = reactive<AdminDashboard>({
    instances: { total: 0, running: 0, suspended: 0 },
    tenants: { total: 0, active: 0 },
    orders: { total: 0, pending: 0 },
    invoices: { total: 0, pending: 0, overdue: 0 },
    refundsPending: 0,
    products: 0,
    revenueDays: [],
    revenueMonth: 0,
    domains: []
  });
  const recentOrders = ref<any[]>([]);
  const pendingTickets = ref<TicketItem[]>([]);
  const ticketsPending = ref(0);
  const realNamePending = ref(0);

  const money = (v: number | string) =>
    (Number(v) || 0).toLocaleString('zh-CN', {
      maximumFractionDigits: 2,
      minimumFractionDigits: 2
    });

  /** 当天的只显示时分，更早的显示月日 */
  const shortTime = (v?: string) => {
    const d = v ? new Date(v) : null;
    if (!d || isNaN(d.getTime())) return '-';
    const two = (n: number) => String(n).padStart(2, '0');
    return d.toDateString() === new Date().toDateString()
      ? `${two(d.getHours())}:${two(d.getMinutes())}`
      : `${d.getMonth() + 1}/${d.getDate()}`;
  };

  const actions = computed(() =>
    [
      { label: t('商品管理'), on: canProducts, to: '/catalog/products' },
      { label: t('租户管理'), on: canTenants, to: '/customer/tenants' },
      { label: t('订单管理'), on: canOrders, to: '/finance/orders' },
      { label: t('服务实例'), on: canInstances, to: '/res/instances' }
    ].filter((a) => a.on)
  );

  /** 等着处理的事。数字大于 0 的标成警示色 */
  const todos = computed(() =>
    [
      {
        art: 'icons-promo-2',
        go: t('去处理'),
        label: t('待支付订单'),
        n: biz.orders.pending,
        on: canOrders,
        to: '/finance/orders'
      },
      {
        art: 'icons-promo-6',
        go: t('去催收'),
        label: t('逾期账单'),
        n: biz.invoices.overdue,
        on: canInvoices,
        to: '/finance/invoices'
      },
      {
        art: 'icons-promo-3',
        go: t('去审批'),
        label: t('待审退款'),
        n: biz.refundsPending,
        on: canRefunds,
        to: '/finance/refunds'
      },
      {
        art: 'icons-feature-4',
        go: t('去回复'),
        label: t('待处理工单'),
        n: ticketsPending.value,
        on: canTickets,
        to: '/support/tickets'
      },
      {
        art: 'icons-feature-6',
        go: t('去审批'),
        label: t('待审实名'),
        n: realNamePending.value,
        on: canRealName,
        to: '/customer/real-name'
      }
    ].filter((c) => c.on)
  );

  const summary = computed(() => {
    const n = todos.value.reduce((s, c) => s + (c.n > 0 ? 1 : 0), 0);
    return n > 0
      ? t('有 {v1} 类事情等着处理，见下面标了颜色的数字。', { v1: n })
      : t('现在没有等着处理的事。');
  });

  const lines = computed(() =>
    [
      {
        art: 'icons-feature-6',
        go: t('进入租户管理'),
        label: t('租户'),
        n: biz.tenants.total,
        on: canTenants,
        st: t('{v1} 个状态正常', { v1: biz.tenants.active }),
        to: '/customer/tenants'
      },
      {
        art: 'icons-product-1',
        go: t('进入服务实例'),
        label: t('服务实例'),
        n: biz.instances.total,
        on: canInstances,
        st: t('{v1} 个运行中，{v2} 个欠费暂停', {
          v1: biz.instances.running,
          v2: biz.instances.suspended
        }),
        to: '/res/instances'
      },
      {
        art: 'icons-promo-1',
        go: t('进入商品管理'),
        label: t('商品'),
        n: biz.products,
        on: canProducts,
        st: t('上架、定价和规格'),
        to: '/catalog/products'
      },
      {
        art: 'icons-promo-2',
        go: t('进入订单管理'),
        label: t('订单'),
        n: biz.orders.total,
        on: canOrders,
        st: t('{v1} 笔待支付', { v1: biz.orders.pending }),
        to: '/finance/orders'
      },
      {
        art: 'icons-promo-3',
        go: t('进入账单管理'),
        label: t('账单'),
        n: biz.invoices.total,
        on: canInvoices,
        st: t('{v1} 张待支付，{v2} 张逾期', {
          v1: biz.invoices.pending,
          v2: biz.invoices.overdue
        }),
        to: '/finance/invoices'
      },
      {
        art: 'icons-product-4',
        go: t('进入资源池'),
        label: t('资源域'),
        n: biz.domains.length,
        on: canPools && canDomains,
        st: t('{v1} 个在线', {
          v1: biz.domains.filter((d) => d.online).length
        }),
        to: '/res/pools'
      }
    ].filter((l) => l.on)
  );

  const revenue7d = computed(
    () =>
      Math.round(biz.revenueDays.reduce((s, d) => s + d.amount, 0) * 100) / 100
  );
  /** 柱子的高度按当周最高的那天算；全是 0 时都只留一条底线 */
  const revenueCols = computed(() => {
    const max = Math.max(0, ...biz.revenueDays.map((d) => d.amount));
    const peakAt = biz.revenueDays.findIndex((d) => max > 0 && d.amount === max);
    return biz.revenueDays.map((d, i) => ({
      ...d,
      height: max > 0 ? `${Math.max(2, (d.amount / max) * 100)}%` : '2%',
      peak: i === peakAt
    }));
  });

  // 每一项各自失败各自留空，不影响别的块。没有权限点的那几项不发请求
  const loadBiz = async () => {
    try {
      Object.assign(biz, await getAdminDashboard((a) => hasPermission(a)));
    } catch {
      /* 保持上一次的数 */
    }
  };
  const loadOrders = async () => {
    if (!canOrders) return;
    try {
      recentOrders.value = (
        await pageList('/v1/admin/orders', { limit: 6, page: 1 })
      ).list;
    } catch {
      recentOrders.value = [];
    }
  };
  const loadTickets = async () => {
    if (!canTickets) return;
    try {
      const res = await adminListTickets({ limit: 6, page: 1, status: 1 });
      pendingTickets.value = res.list;
      ticketsPending.value = res.count;
    } catch {
      pendingTickets.value = [];
      ticketsPending.value = 0;
    }
  };
  const loadRealName = async () => {
    if (!canRealName) return;
    try {
      realNamePending.value = (
        await adminListPendingRealName({ limit: 1, page: 1 })
      ).count;
    } catch {
      realNamePending.value = 0;
    }
  };
  const loadAll = () =>
    Promise.allSettled([loadBiz(), loadOrders(), loadTickets(), loadRealName()]);

  // 订单、工单、实例、余额一变，这里的数字跟着变
  useLive(['orders', 'tickets', 'instances', 'balance'], loadAll);
  onMounted(loadAll);
</script>

<style scoped>
  /* 尺寸和客户端总览页（views/overview/index.vue）一致，数值来自同一份原型 */
  .ah {
    font-variant-numeric: tabular-nums;
  }

  .ah :deep(.setup-guide) {
    margin-bottom: 12px;
  }

  .ah a {
    color: hsl(var(--primary));
  }

  /* 问候 */
  .ah-hello {
    position: relative;
    display: flex;
    align-items: center;
    min-height: 132px;
    padding: 22px 24px;
    margin-bottom: 12px;
    overflow: hidden;
    background: linear-gradient(
      100deg,
      hsl(var(--card)) 0 46%,
      hsl(var(--primary) / 10%) 100%
    );
  }

  .ah-hello-txt {
    position: relative;
    z-index: 1;
  }

  .ah-hello h1 {
    font-size: 20px;
    font-weight: 600;
    line-height: 1.4;
  }

  .ah-hello-img {
    position: absolute;
    top: 50%;
    right: 3%;
    height: 165%;
    max-height: 260px;
    pointer-events: none;
    transform: translateY(-46%);
  }

  .ah-act {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 14px;
  }

  .ah-act .sc-btn {
    height: 34px;
    padding: 0 16px;
    color: hsl(var(--foreground));
  }

  .ah-act .sc-btn:hover {
    color: hsl(var(--primary));
  }

  .ah-act .sc-btn--pri,
  .ah-act .sc-btn--pri:hover {
    color: hsl(var(--primary-foreground));
  }

  .ah .kit-stat {
    color: hsl(var(--foreground));
  }

  /* 卡片标题 */
  .ah-card {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .ah-card > h2 {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    padding: 14px 16px 0;
    font-size: 14px;
    font-weight: 600;
  }

  .ah-card > h2 a {
    font-size: 12px;
    font-weight: 400;
  }

  .ah-pad {
    padding: 14px 16px 16px;
  }

  .ah-none {
    padding: 28px 16px 32px;
    font-size: 13px;
    color: hsl(var(--muted-foreground));
    text-align: center;
  }

  /* 业务概况和收款 */
  .ah-two {
    display: grid;
    grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr);
    gap: 12px;
    margin-bottom: 12px;
  }

  .ah-two > :only-child {
    grid-column: 1 / -1;
  }

  .ah-lines {
    display: grid;
    flex: 1;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    margin-top: 12px;
    overflow: hidden;
    border-top: 1px solid hsl(var(--border));
    border-radius: 0 0 8px 8px;
  }

  .ah-lines a {
    position: relative;
    display: flex;
    flex-direction: column;
    min-height: 132px;
    padding: 14px 16px;
    margin-bottom: -1px;
    color: hsl(var(--foreground));
    background: hsl(var(--card));

    /* 用每格自己的右、下边线画分隔，空着的格子不会露出底色 */
    border-right: 1px solid hsl(var(--border));
    border-bottom: 1px solid hsl(var(--border));
  }

  .ah-lines a:hover {
    background: hsl(var(--primary) / 6%);
  }

  .ah-lines img {
    position: absolute;
    top: 12px;
    right: 12px;
    width: 44px;
    height: 44px;
    object-fit: contain;
  }

  .ah-lines b {
    padding-right: 52px;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 13px;
    font-weight: 500;
    color: #4a5160;
    white-space: nowrap;
  }

  .ah-cnt {
    margin-top: 4px;
    font-size: 26px;
    font-weight: 600;
    line-height: 1.3;
  }

  .ah-cnt.zero {
    color: hsl(var(--muted-foreground));
  }

  .ah-st {
    font-size: 12px;
    color: hsl(var(--muted-foreground));
  }

  .ah-go {
    padding-top: 10px;
    margin-top: auto;
    font-size: 12px;
    color: hsl(var(--primary));
  }

  .ah-money {
    font-size: 28px;
    font-weight: 600;
    line-height: 1.2;
  }

  /* 近 7 日收款：一天一根柱子。柱宽封顶 24px，顶上 4px 圆角，底边是一条细线 */
  .ah-cols {
    display: grid;
    grid-template-columns: repeat(7, minmax(0, 1fr));
    height: 150px;
    padding: 22px 0 0;
    margin: 12px 0 0;
    list-style: none;
  }

  .ah-cols li {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: flex-end;
    min-width: 0;
  }

  .ah-cols i {
    display: block;
    width: 60%;
    max-width: 24px;
    min-height: 2px;
    background: hsl(var(--primary));
    border-radius: 4px 4px 0 0;
  }

  .ah-cols time {
    width: 100%;
    padding-top: 6px;
    font-size: 11px;
    line-height: 1.5;
    color: hsl(var(--muted-foreground));
    text-align: center;
    border-top: 1px solid hsl(var(--border));
  }

  /* 当天的数：平时只标最高的那天，鼠标移到哪天显示哪天 */
  .ah-col-v {
    position: absolute;
    top: -20px;
    left: 50%;
    z-index: 1;
    display: none;
    padding: 0 4px;
    font-size: 12px;
    line-height: 18px;
    color: hsl(var(--foreground));
    white-space: nowrap;
    background: hsl(var(--card));
    border-radius: 3px;
    transform: translateX(-50%);
  }

  .ah-cols li.peak .ah-col-v,
  .ah-cols li:hover .ah-col-v {
    display: block;
  }

  .ah-cols:hover li.peak:not(:hover) .ah-col-v {
    display: none;
  }

  .ah-cols li:hover i {
    filter: brightness(0.9);
  }

  /* 最近动态 */
  .ah-three {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
    gap: 12px;
  }

  .ah-feed {
    padding: 8px 16px 12px;
    margin: 0;
    list-style: none;
  }

  .ah-feed li {
    display: flex;
    gap: 10px;
    align-items: center;
    padding: 7px 0;
    font-size: 13px;
    border-top: 1px solid #eef0f4;
  }

  .ah-feed li:first-child {
    border-top: 0;
  }

  .ah-feed time {
    flex: none;
    min-width: 40px;
    font-size: 12px;
    color: hsl(var(--muted-foreground));
    white-space: nowrap;
  }

  .ah-feed-main {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    color: hsl(var(--foreground)) !important;
  }

  .ah-feed-main > span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ah-feed-main > span + span {
    font-size: 12px;
  }

  a.ah-feed-main:hover > span:first-child {
    color: hsl(var(--primary));
  }

  .ah-feed b {
    flex: none;
    font-weight: 600;
    white-space: nowrap;
  }

  @media (width >= 1700px) {
    .ah-lines {
      grid-template-columns: repeat(6, minmax(0, 1fr));
    }

    .ah-two {
      grid-template-columns: minmax(0, 2.2fr) minmax(0, 1fr);
    }
  }

  @media (width <= 980px) {
    .ah-two {
      grid-template-columns: minmax(0, 1fr);
    }

    .ah-lines {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .ah-hello-img {
      right: -10%;
      opacity: 0.25;
    }
  }
</style>

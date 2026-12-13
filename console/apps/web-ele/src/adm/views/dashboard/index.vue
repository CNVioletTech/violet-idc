<!--
  工作台（管理后台首页）。

  2026-12 主人要求照原来经典版后台的工作台重做：最上面是初始配置引导，然后是横幅
  （站名、问候、时钟、三个常用入口，右边两张小统计卡），一排六张指标卡（带圆环 / 走势线），
  下面左边一大块「业务版图」，右边是运营待办、快捷导航、平台信息。
  版式照着经典版的样子自己写的（Element Plus 的圆环进度、我们自己的 3D 图标），没有用经典版的代码和图片；
  「业务版图」是世界地图（./maps/BusinessMap.vue，数据来自 Natural Earth，公有领域，来源和许可见 ./maps/README.md），
  资源域所在的国家 / 地区按个数着色；经典版用的地图数据出自它的模板，没有搬。

  数字全部来自现有的管理端接口（api/smart/index.ts 的 getAdminDashboard，以及工单、实名待审的列表接口）。
  没有对应权限点的管理员看不到那一块，也不发那个请求。
-->
<template>
  <kit-page bare class="wb">
    <!-- 首次部署配置引导：配完自己消失 -->
    <SetupGuide />

    <!-- 横幅 -->
    <section class="wb-hero">
      <img class="wb-hero-art" :src="heroImg" alt="" />
      <div class="wb-hero-main">
        <div class="wb-hero-title">{{ siteName }}</div>
        <div class="wb-hero-greet">
          {{ greetingText }}{{ $t('greeting.sep') }}{{ userName }}
        </div>
        <div class="wb-hero-clock">
          <Clock class="wb-ico" />
          {{ clock }}
        </div>
        <div class="wb-acts">
          <RouterLink
            v-for="a in actions"
            :key="a.to"
            class="wb-act"
            :to="a.to"
          >
            <span class="wb-act-icon" :style="{ background: a.color }">
              <component :is="a.icon" />
            </span>
            <span class="wb-act-txt">
              <b>{{ a.label }}</b>
              <small>{{ a.desc }}</small>
            </span>
            <ArrowRight class="wb-act-go" />
          </RouterLink>
        </div>
      </div>
      <div class="wb-hero-side">
        <RouterLink
          v-for="c in heroCards"
          :key="c.to"
          class="wb-hero-card"
          :to="c.to"
        >
          <span class="wb-hero-card-txt">
            <small>{{ c.label }}</small>
            <b>{{ c.n }}</b>
            <small>{{ c.sub }}</small>
          </span>
          <img :src="art(c.art)" alt="" />
        </RouterLink>
      </div>
    </section>

    <!-- 指标卡 -->
    <div class="wb-metrics" :class="{ 'is-en': locale === 'en' }">
      <RouterLink
        v-for="m in metrics"
        :key="m.label"
        class="wb-metric"
        :to="m.to"
      >
        <div class="wb-metric-info">
          <div class="wb-metric-label">{{ m.label }}</div>
          <div class="wb-metric-value">
            {{ m.value }}<small>{{ m.unit }}</small>
          </div>
          <div class="wb-metric-foot">
            <template v-if="m.dots">
              <span v-for="d in m.dots" :key="d.text" class="wb-dot-row">
                <i :style="{ background: d.color }"></i>{{ d.text }}
              </span>
            </template>
            <span v-else>{{ m.foot }}</span>
          </div>
        </div>
        <el-progress
          v-if="m.ring !== undefined"
          class="wb-ring"
          :color="m.ringColor"
          :percentage="m.ring"
          :stroke-width="9"
          type="circle"
          :width="76"
        />
        <img class="wb-metric-art" :src="art(m.art)" alt="" />
      </RouterLink>
      <RouterLink v-if="canPayments" class="wb-metric" to="/finance/payments">
        <div class="wb-metric-info wb-grow">
          <div class="wb-metric-label">{{ $t('近 7 日收款') }}</div>
          <div class="wb-metric-value">
            {{ curSymbol }}{{ money(revenue7d) }}
          </div>
          <svg
            class="wb-spark"
            preserveAspectRatio="none"
            viewBox="0 0 100 30"
            aria-hidden="true"
          >
            <polyline :points="sparkPoints" />
          </svg>
          <div class="wb-metric-foot">
            {{
              t('本月合计 {cur}{v1}', {
                cur: curSymbol,
                v1: money(biz.revenueMonth),
              })
            }}
          </div>
        </div>
        <img class="wb-metric-art" :src="art('icons-promo-6')" alt="" />
      </RouterLink>
    </div>

    <div class="wb-row">
      <!-- 业务版图 -->
      <section class="wb-card wb-map">
        <header class="wb-head">
          <span class="wb-title">{{ $t('业务版图') }}</span>
          <span class="wb-badge">{{
            t('{v1} 资源域 · {v2} 区域', { v1: biz.domains.length, v2: regions })
          }}</span>
        </header>
        <div class="wb-map-body">
          <BusinessMap class="wb-map-chart" :domains="biz.domains" />
          <div class="wb-map-nodes">
            <div class="wb-map-nodes-title">{{ $t('资源域') }}</div>
            <div v-for="d in biz.domains" :key="d.name" class="wb-map-node">
              <i :class="{ on: d.online }"></i>
              <span class="wb-map-name">{{ d.name }}</span>
              <span class="wb-map-region">{{ d.region || '-' }}</span>
            </div>
            <div v-if="!biz.domains.length" class="wb-map-empty">
              {{ $t('还没有资源域') }}
            </div>
          </div>
        </div>
      </section>

      <div class="wb-side">
        <!-- 运营待办 -->
        <section class="wb-card">
          <header class="wb-head">
            <span class="wb-title">{{ $t('运营待办') }}</span>
            <RouterLink v-if="todos[0]" class="wb-more" :to="todos[0].to"
              >{{ $t('查看全部') }} →</RouterLink
            >
          </header>
          <div class="wb-todos">
            <RouterLink v-for="c in todos" :key="c.to" class="wb-todo" :to="c.to">
              <i :style="{ background: c.color }"></i>
              <span>{{ c.label }}</span>
              <b :class="{ hot: c.n > 0 }">{{ c.n }}</b>
            </RouterLink>
          </div>
        </section>

        <!-- 快捷导航 -->
        <section class="wb-card">
          <header class="wb-head">
            <span class="wb-title">{{ $t('快捷导航') }}</span>
          </header>
          <div class="wb-navs">
            <RouterLink v-for="n in navs" :key="n.to" class="wb-nav" :to="n.to">
              <img :src="art(n.art)" alt="" />
              <span>{{ n.label }}</span>
            </RouterLink>
          </div>
        </section>

        <!-- 平台信息 -->
        <section class="wb-card">
          <header class="wb-head">
            <span class="wb-title">{{ $t('平台信息') }}</span>
          </header>
          <dl class="wb-info">
            <div>
              <dt>{{ $t('平台版本') }}</dt>
              <dd>{{ edition.versionLabel || '-' }}</dd>
            </div>
            <div v-if="canInstances">
              <dt>{{ $t('运行实例') }}</dt>
              <dd>{{ biz.instances.running }} / {{ biz.instances.total }}</dd>
            </div>
            <div v-if="canTenants">
              <dt>{{ $t('租户数') }}</dt>
              <dd>{{ biz.tenants.total }}</dd>
            </div>
            <div v-if="canProducts">
              <dt>{{ $t('在售商品') }}</dt>
              <dd>{{ biz.products }}</dd>
            </div>
          </dl>
        </section>
      </div>
    </div>
  </kit-page>
</template>

<script lang="ts" setup>
  import {
    computed,
    markRaw,
    onBeforeUnmount,
    onMounted,
    reactive,
    ref,
  } from 'vue';
  import { RouterLink } from 'vue-router';

  import { preferences } from '@vben/preferences';

  import {
    ArrowRight,
    Clock,
    Connection,
    Monitor,
    Setting,
  } from '@element-plus/icons-vue';

  import { art, hasPermission, useI18n } from '#/admin/kit';
  import { approvalCenterViewAuthorities } from '#/admin/finance-edition';
  import heroImg from '#/assets/hero-cloud.webp';
  import { edition, editionHas, loadEdition } from '#/console/edition';
  import { site } from '#/console/site';
  import SetupGuide from '@/components/SetupGuide/index.vue';
  import BusinessMap from './maps/BusinessMap.vue';
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  import { useLive } from '@/utils/live';
  import { useUserStore } from '@/store/modules/user';
  import { getAdminDashboard, type AdminDashboard } from '@/api/smart';
  import { adminListPendingRealName } from '@/api/smart/finance';
  import { adminListTickets } from '@/api/smart/ticket';

  defineOptions({ name: 'Dashboard' });

  loadCurrencies();
  loadEdition();
  const { locale, t } = useI18n();
  const userStore = useUserStore();
  const userName = computed(() => userStore.info?.nickname || t('管理员'));
  const siteName = computed(() => site.name || preferences.app.name);

  const greetingText = computed(() => {
    const h = new Date().getHours();
    if (h < 6) return t('夜深了，注意休息');
    if (h < 9) return t('早上好');
    if (h < 12) return t('上午好');
    if (h < 14) return t('中午好');
    if (h < 18) return t('下午好');
    return t('晚上好');
  });

  /** 横幅上的时钟：年月日、时分秒、星期 */
  const now = ref(new Date());
  const timer = setInterval(() => (now.value = new Date()), 1000);
  onBeforeUnmount(() => clearInterval(timer));
  const clock = computed(() => {
    const d = now.value;
    const two = (n: number) => String(n).padStart(2, '0');
    const week = d.toLocaleDateString(
      locale.value === 'en' ? 'en-US' : 'zh-CN',
      { weekday: 'long' },
    );
    return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())} ${week}`;
  });

  // 每一块对应菜单里的一页；没有那一页权限点的管理员不显示这一块
  const canTenants = hasPermission('admin:tenants:get');
  const canProducts = hasPermission('admin:products:get');
  const canOrders = hasPermission('admin:orders:get');
  const canInvoices = hasPermission('admin:invoices:get');
  const canPayments = hasPermission('admin:payments:get');
  const canRefunds = hasPermission('admin:refunds:get');
  // 审批中心：自己的查看权限点，或退款、提现、支付记录、开票任一个老查看权限点（和菜单的显示条件一样）
  const canApprovals = approvalCenterViewAuthorities().some((a) =>
    hasPermission(a)
  );
  const canInstances = hasPermission('admin:service-instances:get');
  const canCoupons = hasPermission('admin:coupon-templates:get');
  const canUsage = hasPermission('admin:usage-records:get');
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
    domains: [],
  });
  const ticketsPending = ref(0);
  const realNamePending = ref(0);

  const money = (v: number | string) =>
    (Number(v) || 0).toLocaleString('zh-CN', {
      maximumFractionDigits: 2,
      minimumFractionDigits: 2,
    });
  /** 百分比，0～100 取整；分母是 0 时算 0 */
  const pct = (a: number, b: number) =>
    b > 0 ? Math.max(0, Math.min(100, Math.round((a / b) * 100))) : 0;

  const actions = computed(() =>
    [
      {
        color: 'linear-gradient(135deg, #4f8cff, #2f54eb)',
        desc: t('上架与定价配置'),
        icon: markRaw(Monitor),
        label: t('商品管理'),
        on: canProducts,
        to: '/catalog/products',
      },
      {
        color: 'linear-gradient(135deg, #3ccfb4, #13a89e)',
        desc: t('客户与资产'),
        icon: markRaw(Connection),
        label: t('租户管理'),
        on: canTenants,
        to: '/customer/tenants',
      },
      {
        color: 'linear-gradient(135deg, #a78bfa, #7c3aed)',
        desc: t('交易与账务'),
        icon: markRaw(Setting),
        label: t('订单管理'),
        on: canOrders,
        to: '/finance/orders',
      },
    ].filter((a) => a.on),
  );

  const heroCards = computed(() =>
    [
      {
        art: 'icons-feature-6',
        label: t('租户'),
        n: biz.tenants.total,
        on: canTenants,
        sub: t('{v1} 正常', { v1: biz.tenants.active }),
        to: '/customer/tenants',
      },
      {
        art: 'icons-product-2',
        label: t('实例'),
        n: biz.instances.total,
        on: canInstances,
        sub: t('运行 {v1}', { v1: biz.instances.running }),
        to: '/res/instances',
      },
    ].filter((c) => c.on),
  );

  const metrics = computed(() => {
    const ins = biz.instances;
    const inv = biz.invoices;
    const paidInvoices = Math.max(0, inv.total - inv.pending - inv.overdue);
    return [
      {
        dots: [
          { color: '#52c41a', text: t('运行 {v1}', { v1: ins.running }) },
          {
            color: '#ff4d4f',
            text: t('停止 {v1}', { v1: Math.max(0, ins.total - ins.running) }),
          },
        ],
        art: 'icons-product-2',
        label: t('服务实例'),
        on: canInstances,
        ring: pct(ins.running, ins.total),
        ringColor: '#3b82f6',
        to: '/res/instances',
        unit: t('个'),
        value: ins.total,
      },
      {
        foot: t('{v1}/{v2} 正常', {
          v1: biz.tenants.active,
          v2: biz.tenants.total,
        }),
        art: 'icons-feature-6',
        label: t('租户'),
        on: canTenants,
        ring: pct(biz.tenants.active, biz.tenants.total),
        ringColor: '#4f8cff',
        to: '/customer/tenants',
        unit: t('个'),
        value: biz.tenants.total,
      },
      {
        foot: t('待支付 {v1}', { v1: biz.orders.pending }),
        art: 'icons-promo-2',
        label: t('订单'),
        on: canOrders,
        ring: pct(biz.orders.total - biz.orders.pending, biz.orders.total),
        ringColor: '#2f54eb',
        to: '/finance/orders',
        unit: t('笔'),
        value: biz.orders.total,
      },
      {
        foot: t('待付 {v1} · 逾期 {v2}', { v1: inv.pending, v2: inv.overdue }),
        art: 'icons-promo-3',
        label: t('账单回款'),
        on: canInvoices,
        ring: pct(paidInvoices, inv.total),
        ringColor: '#13c2c2',
        to: '/finance/invoices',
        unit: '%',
        value: pct(paidInvoices, inv.total),
      },
      {
        foot: t('占实例 {v1}%', { v1: pct(ins.suspended, ins.total) }),
        art: 'icons-product-5',
        label: t('欠费暂停'),
        on: canInstances,
        ring: pct(ins.suspended, ins.total),
        ringColor: '#fa8c16',
        to: '/res/instances',
        unit: t('个'),
        value: ins.suspended,
      },
    ].filter((m) => m.on);
  });

  const revenue7d = computed(
    () =>
      Math.round(biz.revenueDays.reduce((s, d) => s + d.amount, 0) * 100) / 100,
  );
  /** 近 7 日收款的走势线：按当周最高的那天归一 */
  const sparkPoints = computed(() => {
    const days = biz.revenueDays;
    if (!days.length) return '0,28 100,28';
    const max = Math.max(1, ...days.map((d) => d.amount));
    return days
      .map((d, i) => {
        const x = days.length === 1 ? 50 : (i / (days.length - 1)) * 100;
        const y = 28 - (d.amount / max) * 24;
        return `${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
  });

  /** 资源域分布在几个区域 */
  const regions = computed(
    () => new Set(biz.domains.map((d) => d.region).filter(Boolean)).size,
  );

  /** 等着处理的事 */
  const todos = computed(() =>
    [
      {
        color: '#ff4d4f',
        label: t('逾期账单'),
        n: biz.invoices.overdue,
        on: canInvoices,
        to: '/finance/invoices',
      },
      {
        color: '#fa8c16',
        label: t('待审退款'),
        n: biz.refundsPending,
        on: canRefunds,
        // 退款审批并进了审批中心：直接去审批中心的退款这一类
        to: '/finance/approvals?type=refund',
      },
      {
        color: '#8c8c8c',
        label: t('欠费暂停实例'),
        n: biz.instances.suspended,
        on: canInstances,
        to: '/res/instances',
      },
      {
        color: '#2f54eb',
        label: t('待处理工单'),
        n: ticketsPending.value,
        on: canTickets,
        to: '/support/tickets',
      },
      {
        color: '#13c2c2',
        label: t('待审实名'),
        n: realNamePending.value,
        on: canRealName,
        to: '/customer/real-name',
      },
    ].filter((c) => c.on),
  );

  /** 快捷导航：八个常用页面 */
  const navs = computed(() =>
    [
      { art: 'icons-product-1', label: t('商品管理'), on: canProducts, to: '/catalog/products' },
      { art: 'icons-promo-4', label: t('优惠券'), on: canCoupons, to: '/catalog/coupons' },
      { art: 'icons-feature-6', label: t('租户管理'), on: canTenants, to: '/customer/tenants' },
      { art: 'icons-product-2', label: t('服务实例'), on: canInstances, to: '/res/instances' },
      { art: 'icons-promo-2', label: t('订单管理'), on: canOrders, to: '/finance/orders' },
      { art: 'icons-promo-3', label: t('账单管理'), on: canInvoices, to: '/finance/invoices' },
      { art: 'icons-promo-6', label: t('审批中心'), on: canApprovals, to: '/finance/approvals' },
      { art: 'icons-product-5', label: t('用量记录'), on: canUsage, to: '/res/usage' },
    ].filter((n) => n.on),
  );

  // 每一项各自失败各自留空，不影响别的块。没有权限点的那几项不发请求
  const loadBiz = async () => {
    try {
      Object.assign(biz, await getAdminDashboard((a) => hasPermission(a)));
    } catch {
      /* 保持上一次的数 */
    }
  };
  const loadTickets = async () => {
    if (!canTickets) return;
    try {
      ticketsPending.value = (
        await adminListTickets({ limit: 1, page: 1, status: 1 })
      ).count;
    } catch {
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
    Promise.allSettled([loadBiz(), loadTickets(), loadRealName()]);

  // 订单、工单、实例、余额一变，这里的数字跟着变
  useLive(['orders', 'tickets', 'instances', 'balance'], loadAll);
  onMounted(loadAll);
</script>

<style scoped>
  .wb {
    font-variant-numeric: tabular-nums;
  }

  .wb a {
    color: inherit;
    text-decoration: none;
  }

  .wb-ico {
    width: 14px;
    height: 14px;
  }

  /* ---------- 横幅 ---------- */
  .wb-hero {
    position: relative;
    display: flex;
    gap: 16px;
    align-items: stretch;
    min-height: 200px;
    padding: 24px 28px;
    margin-bottom: 12px;
    overflow: hidden;
    background: linear-gradient(
      100deg,
      hsl(var(--card)) 0%,
      hsl(var(--primary) / 6%) 55%,
      hsl(var(--primary) / 12%) 100%
    );
    border-radius: 8px;
  }

  .wb-hero-art {
    position: absolute;
    top: -20px;
    left: 36%;
    width: 360px;
    pointer-events: none;
    opacity: 0.28;
  }

  .wb-hero-main {
    position: relative;
    flex: 1;
    min-width: 0;
  }

  .wb-hero-title {
    font-size: 24px;
    font-weight: 700;
    line-height: 1.4;
    color: hsl(var(--foreground));
  }

  .wb-hero-greet {
    margin-top: 6px;
    font-size: 16px;
    color: hsl(var(--foreground) / 80%);
  }

  .wb-hero-clock {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-top: 6px;
    font-size: 14px;
    color: hsl(var(--foreground) / 60%);
  }

  .wb-acts {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 12px;
    max-width: 760px;
    margin-top: 18px;
  }

  .wb-act {
    display: flex;
    gap: 12px;
    align-items: center;
    padding: 12px 14px;
    background: hsl(var(--card) / 85%);
    border-radius: 8px;
    box-shadow: 0 2px 8px rgb(0 21 41 / 6%);
    transition: transform 0.15s;
  }

  .wb-act:hover {
    transform: translateY(-2px);
  }

  .wb-act-icon {
    display: grid;
    flex: none;
    place-items: center;
    width: 40px;
    height: 40px;
    color: #fff;
    border-radius: 10px;
  }

  .wb-act-icon svg {
    width: 20px;
    height: 20px;
  }

  .wb-act-txt {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
  }

  .wb-act-txt b {
    font-size: 14px;
    font-weight: 600;
  }

  .wb-act-txt small {
    font-size: 12px;
    color: hsl(var(--foreground) / 55%);
  }

  .wb-act-go {
    flex: none;
    width: 14px;
    height: 14px;
    color: hsl(var(--foreground) / 35%);
  }

  .wb-hero-side {
    position: relative;
    display: flex;
    gap: 12px;
    align-items: center;
  }

  .wb-hero-card {
    display: flex;
    gap: 8px;
    align-items: center;
    justify-content: space-between;
    width: 200px;
    height: 116px;
    padding: 16px 18px;
    background: hsl(var(--card) / 80%);
    border-radius: 10px;
    box-shadow: 0 2px 10px rgb(0 21 41 / 6%);
  }

  .wb-hero-card-txt {
    display: flex;
    flex-direction: column;
  }

  .wb-hero-card-txt small {
    font-size: 13px;
    color: hsl(var(--foreground) / 55%);
  }

  .wb-hero-card-txt b {
    font-size: 28px;
    font-weight: 700;
    line-height: 1.3;
  }

  .wb-hero-card img {
    width: 64px;
    height: 64px;
    object-fit: contain;
  }

  /* ---------- 指标卡 ---------- */
  /* 宽屏一排六张（和经典版一样），窄了再折行 */
  .wb-metrics {
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    gap: 12px;
    margin-bottom: 12px;
  }

  @media (max-width: 1400px) {
    .wb-metrics {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }

  @media (max-width: 768px) {
    .wb-metrics {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  .wb-metric {
    display: flex;
    gap: 6px;
    align-items: center;
    justify-content: space-between;
    min-width: 0;
    min-height: 140px;
    padding: 14px;
    background: hsl(var(--card));
    border-top: 2px solid hsl(var(--primary) / 25%);
    border-radius: 8px;
  }

  /* 右下角的淡配图（简洁皮肤才摆出来，见 admin/shell/skin-clean.css 最后一节）：压在圆环、数字下面 */
  .wb-metric-art {
    position: absolute;
    right: -4px;
    bottom: -6px;
    display: none;
    width: 68px;
    height: 68px;
    pointer-events: none;
    object-fit: contain;
    opacity: 0.16;
  }

  .wb-metric:hover {
    box-shadow: 0 2px 10px rgb(0 21 41 / 8%);
  }

  /*
   * 英文下一排六张时（宽屏）卡片只有 180px 上下，「名称 + 数字 + 说明」和 76px 的圆环左右并排放不下：
   * 名称折成三行、「21 records」顶到圆环上。英文下换个摆法：名称、数字各占一整行，
   * 下面一行左边是说明、右边是圆环。中文不变；一排三张、一张时宽度够，也不变。
   */
  @media (min-width: 1401px) {
    .wb-metrics.is-en .wb-metric {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 4px 6px;
      align-content: start;
      align-items: center;
    }

    .wb-metrics.is-en .wb-metric-info {
      display: contents;
    }

    .wb-metrics.is-en .wb-metric-label,
    .wb-metrics.is-en .wb-metric-value {
      grid-column: 1 / -1;
    }

    .wb-metrics.is-en .wb-metric-label {
      font-size: 13px;
      line-height: 18px;
    }

    .wb-metrics.is-en .wb-metric-foot {
      grid-column: 1;
      align-self: center;
    }

    .wb-metrics.is-en .wb-ring {
      grid-column: 2;
    }

    /* 没有圆环的那张（近 7 日收款）：折线、说明都占整行 */
    .wb-metrics.is-en .wb-grow > * {
      grid-column: 1 / -1;
    }
  }

  .wb-metric-info {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }

  .wb-grow {
    flex: 1;
  }

  .wb-metric-label {
    font-size: 14px;
    color: hsl(var(--foreground) / 60%);
  }

  .wb-metric-value {
    font-size: 26px;
    font-weight: 700;
    line-height: 1.2;
    white-space: nowrap;
  }

  .wb-metric-value small {
    margin-left: 2px;
    font-size: 13px;
    font-weight: 400;
    color: hsl(var(--foreground) / 55%);
  }

  .wb-metric-foot {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 12px;
    color: hsl(var(--foreground) / 55%);
  }

  .wb-dot-row {
    display: inline-flex;
    gap: 6px;
    align-items: center;
  }

  .wb-dot-row i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
  }

  .wb-ring {
    flex: none;
  }

  .wb-ring :deep(.el-progress__text) {
    font-size: 15px !important;
    font-weight: 600;
  }

  .wb-spark {
    width: 100%;
    height: 32px;
  }

  .wb-spark polyline {
    fill: none;
    stroke: hsl(var(--primary));
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }

  /* ---------- 下面两栏 ---------- */
  .wb-row {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(300px, 1fr);
    gap: 12px;
    align-items: start;
  }

  .wb-side {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .wb-card {
    padding: 16px;
    background: hsl(var(--card));
    border-radius: 8px;
  }

  .wb-head {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 12px;
  }

  .wb-title {
    flex: 1;
    padding-left: 10px;
    font-size: 15px;
    font-weight: 600;
    border-left: 3px solid hsl(var(--primary));
  }

  .wb-badge {
    padding: 0 6px;
    font-size: 12px;
    line-height: 20px;
    color: hsl(var(--foreground) / 70%);
    border: 1px solid hsl(var(--border));
    border-radius: 4px;
  }

  .wb-more {
    font-size: 13px;
    color: hsl(var(--primary)) !important;
  }

  /* 业务版图：世界地图铺满，资源域清单浮在左下角（和经典版一样） */
  .wb-map-body {
    position: relative;
    height: 460px;
    overflow: hidden;
    border-radius: 6px;
  }

  .wb-map-chart {
    position: absolute;
    inset: 0;
  }

  .wb-map-nodes {
    position: absolute;
    bottom: 12px;
    left: 12px;
    width: 220px;
    max-height: 200px;
    padding: 10px 12px;
    overflow: auto;
    background: hsl(var(--card) / 88%);
    border: 1px solid hsl(var(--border));
    border-radius: 8px;
  }

  .wb-map-nodes-title {
    margin-bottom: 8px;
    font-size: 13px;
    font-weight: 600;
  }

  .wb-map-node {
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 4px 0;
    font-size: 13px;
  }

  .wb-map-node i {
    flex: none;
    width: 7px;
    height: 7px;
    background: #bfbfbf;
    border-radius: 50%;
  }

  .wb-map-node i.on {
    background: #52c41a;
  }

  .wb-map-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .wb-map-region,
  .wb-map-empty {
    font-size: 12px;
    color: hsl(var(--foreground) / 50%);
  }

  /* 运营待办 */
  .wb-todos {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .wb-todo {
    display: flex;
    gap: 10px;
    align-items: center;
    padding: 10px 12px;
    font-size: 14px;
    background: hsl(var(--accent) / 60%);
    border-radius: 6px;
  }

  .wb-todo i {
    width: 7px;
    height: 7px;
    border-radius: 50%;
  }

  .wb-todo span {
    flex: 1;
  }

  .wb-todo b {
    font-size: 15px;
  }

  .wb-todo b.hot {
    color: #fa541c;
  }

  /* 快捷导航 */
  .wb-navs {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }

  .wb-nav {
    display: flex;
    gap: 10px;
    align-items: center;
    padding: 8px 12px;
    font-size: 13px;
    border: 1px solid hsl(var(--border));
    border-radius: 6px;
  }

  .wb-nav:hover {
    color: hsl(var(--primary)) !important;
    border-color: hsl(var(--primary));
  }

  .wb-nav img {
    width: 28px;
    height: 28px;
    object-fit: contain;
  }

  /* 平台信息 */
  .wb-info {
    margin: 0;
  }

  .wb-info > div {
    display: flex;
    justify-content: space-between;
    padding: 9px 0;
    font-size: 14px;
    border-bottom: 1px solid hsl(var(--border) / 70%);
  }

  .wb-info > div:last-child {
    border-bottom: 0;
  }

  .wb-info dt {
    color: hsl(var(--foreground) / 60%);
  }

  .wb-info dd {
    margin: 0;
    font-weight: 600;
  }

  @media (max-width: 1200px) {
    .wb-hero-side {
      display: none;
    }

    .wb-row {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  @media (max-width: 768px) {
    .wb-hero {
      padding: 18px;
    }

    .wb-acts {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>

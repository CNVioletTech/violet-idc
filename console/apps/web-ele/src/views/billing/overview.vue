<script lang="ts" setup>
import type { Account, OrderRow, Transaction } from '#/api/billing';
import type {
  BalanceAlert,
  BillingSummary,
  TenantDashboard,
} from '#/api/console';

import { computed, onMounted, reactive, ref } from 'vue';

import {
  listAccounts,
  listOrders,
  listTransactions,
  ORDER_TYPE,
  TXN_TYPE,
} from '#/api/billing';
import {
  getBalanceAlert,
  getBillingSummary,
  getTenantDashboard,
} from '#/api/console';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { fmtDate } from '#/views/instance/parts/shared';

import BalanceAlertDialog from './parts/balance-alert-dialog.vue';

/** 费用总览：余额、待办、本月消费构成、最近的订单和收支 */
const loading = ref(true);
const accounts = ref<Account[]>([]);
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
const summary = ref<BillingSummary | null>(null);
const pendingOrders = ref(0);
const orders = ref<OrderRow[]>([]);
const txns = ref<Transaction[]>([]);

/** 余额预警现在是多少、是不是平台默认的 */
const alertText = computed(() => {
  const a = alert.value;
  if (!a || Number(a.effective) <= 0) return '没有设置余额预警';
  const text = `低于 ¥${money(a.effective)} 时提醒`;
  return a.custom ? text : `${text}（平台默认）`;
});

const balance = computed(() =>
  accounts.value.length > 0
    ? accounts.value.reduce((n, a) => n + (Number(a.balance) || 0), 0)
    : Number(dash.total_balance),
);

const SHADES = [1, 0.62, 0.36, 0.18];
const parts = computed(() => {
  const items = (summary.value?.items ?? [])
    .map((it) => ({ amount: Number(it.amount) || 0, name: it.product_name }))
    .filter((it) => it.amount > 0)
    .toSorted((a, b) => b.amount - a.amount);
  const top = items.slice(0, 3);
  const rest = items.slice(3).reduce((n, it) => n + it.amount, 0);
  if (rest > 0) top.push({ amount: rest, name: '其他' });
  const sum = top.reduce((n, it) => n + it.amount, 0);
  return top.map((it, i) => ({
    ...it,
    opacity: SHADES[i] ?? 0.18,
    pct: sum > 0 ? (it.amount / sum) * 100 : 0,
  }));
});

const isIn = (t: Transaction) =>
  t.transaction_type === 4
    ? Number(t.amount) > 0
    : [1, 3, 6].includes(t.transaction_type);

onMounted(async () => {
  // 各块互不依赖，哪个接口失败都不影响别的
  const [a, d, al, s, po, ro] = await Promise.allSettled([
    listAccounts(),
    getTenantDashboard(),
    getBalanceAlert(),
    getBillingSummary(),
    listOrders(1, 1, 0),
    listOrders(1, 5),
  ]);
  if (a.status === 'fulfilled') accounts.value = a.value;
  if (d.status === 'fulfilled' && d.value) Object.assign(dash, d.value);
  if (al.status === 'fulfilled') alert.value = al.value;
  if (s.status === 'fulfilled') summary.value = s.value;
  if (po.status === 'fulfilled') pendingOrders.value = po.value.count;
  if (ro.status === 'fulfilled') orders.value = ro.value.list;
  const first = accounts.value[0];
  if (first) {
    try {
      const page = await listTransactions(first.id, 1, 5);
      txns.value = page.list;
    } catch {
      txns.value = [];
    }
  }
  loading.value = false;
});
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head"><h1>费用总览</h1></header>

    <div class="bo-top">
      <section class="sc-card bo-balance">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <div class="bo-grow">
          <div class="sc-muted sc-small">可用余额</div>
          <div class="bo-num">¥{{ money(balance) }}</div>
          <!-- 读不到当前设置（老后端等）就不给修改入口 -->
          <div class="sc-muted sc-small bo-alert">
            {{ alertText }}
            <button
              v-if="alert"
              class="sc-link"
              type="button"
              @click="alertOpen = true"
            >
              {{ Number(alert.effective) > 0 ? '修改' : '设置' }}
            </button>
          </div>
        </div>
        <div class="bo-btns">
          <RouterLink class="sc-btn sc-btn--pri" to="/billing/recharge"
            >充值</RouterLink
          >
          <RouterLink class="sc-btn" to="/billing/transactions"
            >收支明细</RouterLink
          >
        </div>
      </section>

      <RouterLink class="sc-card bo-todo" to="/billing/orders">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <div>
          <div class="bo-num" :class="{ hot: pendingOrders > 0 }">
            {{ pendingOrders }}
          </div>
          <div class="sc-muted sc-small">待支付订单</div>
        </div>
      </RouterLink>
      <RouterLink class="sc-card bo-todo" to="/billing/bills">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <div>
          <div class="bo-num" :class="{ hot: dash.pending_invoice_count > 0 }">
            {{ dash.pending_invoice_count }}
          </div>
          <div class="sc-muted sc-small">
            待支付账单<template v-if="dash.pending_invoice_count > 0"
              >，共 ¥{{ money(dash.pending_invoice_amount) }}</template
            >
          </div>
        </div>
      </RouterLink>
      <RouterLink class="sc-card bo-todo" to="/billing/renewals">
        <img :src="iconUrl('icons-feature-5')" alt="" />
        <div>
          <div class="bo-num" :class="{ hot: dash.expiring_service_count > 0 }">
            {{ dash.expiring_service_count }}
          </div>
          <div class="sc-muted sc-small">即将到期</div>
        </div>
      </RouterLink>
    </div>

    <div class="bo-cols">
      <section class="sc-card">
        <header class="bo-h">
          <h2>本月消费</h2>
          <RouterLink to="/billing/bills">账单管理</RouterLink>
        </header>
        <div class="bo-pad">
          <!-- 大数字是收支流水里本月的付款与扣费（直接下单付款的也算）；
               下面的构成按账单汇总，直接付款的订单不在里面，所以分开标 -->
          <div class="bo-big">¥{{ money(dash.current_month_consumption) }}</div>
          <div class="sc-muted sc-small">
            本月 1 日至今的付款与扣费，不含退款
          </div>
          <div class="bo-sub">本月账单（按商品）</div>
          <template v-if="parts.length > 0">
            <div class="bo-bar">
              <i
                v-for="p in parts"
                :key="p.name"
                :style="{ opacity: p.opacity, width: `${p.pct}%` }"
              ></i>
            </div>
            <div v-for="p in parts" :key="p.name" class="bo-kv">
              <span>{{ p.name }}</span
              ><b>¥{{ money(p.amount) }}</b>
            </div>
          </template>
          <p v-else class="bo-none">本月还没有账单。</p>
        </div>
      </section>

      <section class="sc-card">
        <header class="bo-h">
          <h2>最近订单</h2>
          <RouterLink to="/billing/orders">全部</RouterLink>
        </header>
        <ul v-if="orders.length > 0" class="bo-feed">
          <li v-for="o in orders" :key="o.id">
            <time>{{ fmtDate(o.created_at).slice(5) }}</time>
            <span class="bo-grow">
              {{ ORDER_TYPE[String(o.order_type)] ?? '订单' }}：{{
                o.product_name || '多件商品'
              }}
            </span>
            <RouterLink v-if="o.status === 0" :to="`/pay/${o.order_no}`"
              >去支付</RouterLink
            >
            <b>¥{{ money(o.payable_amount) }}</b>
          </li>
        </ul>
        <p v-else class="bo-none">还没有订单。</p>
      </section>

      <section class="sc-card">
        <header class="bo-h">
          <h2>最近收支</h2>
          <RouterLink to="/billing/transactions">全部</RouterLink>
        </header>
        <ul v-if="txns.length > 0" class="bo-feed">
          <li v-for="t in txns" :key="t.id">
            <time>{{ fmtDate(t.created_at).slice(5) }}</time>
            <span class="bo-grow">
              {{ TXN_TYPE[t.transaction_type] ?? '其他'
              }}<template v-if="t.description">：{{ t.description }}</template>
            </span>
            <b :class="{ 'pg-in': isIn(t) }">
              {{ isIn(t) ? '+' : '−' }}¥{{ money(Math.abs(Number(t.amount))) }}
            </b>
          </li>
        </ul>
        <p v-else class="bo-none">还没有收支记录。</p>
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
.bo-top {
  display: grid;
  grid-template-columns: minmax(0, 2fr) repeat(3, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.bo-balance {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 16px;
  background: linear-gradient(
    110deg,
    hsl(var(--card)) 40%,
    hsl(var(--primary) / 9%)
  );
}

.bo-balance img,
.bo-todo img {
  flex: none;
  width: 52px;
  height: 52px;
  object-fit: contain;
}

.bo-grow {
  flex: 1;
  min-width: 0;
}

/* 中文不在字间断行，只在空格和标点处换行，免得「平台默认」「修改」被拆开 */
.bo-alert {
  word-break: keep-all;
}

.bo-btns {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
}

.bo-todo {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 16px;
  color: hsl(var(--foreground));
}

.bo-todo:hover {
  border-color: hsl(var(--primary));
}

.bo-num {
  font-size: 26px;
  font-weight: 600;
  line-height: 1.2;
}

.bo-num.hot {
  color: #b4540a;
}

.bo-cols {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  align-items: start;
}

.bo-h {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 14px 16px 0;
}

.bo-h h2 {
  font-size: 14px;
  font-weight: 600;
}

.bo-h a {
  font-size: 12px;
  color: hsl(var(--primary));
}

.bo-pad {
  padding: 14px 16px 16px;
}

.bo-big {
  font-size: 28px;
  font-weight: 600;
  line-height: 1.2;
}

/* 「本月账单（按商品）」小标题 */
.bo-sub {
  margin-top: 14px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.bo-sub + .bo-none {
  padding: 8px 0 0;
}

.bo-bar {
  display: flex;
  height: 6px;
  margin: 12px 0 2px;
  overflow: hidden;
  background: hsl(var(--border));
  border-radius: 3px;
}

.bo-bar i {
  display: block;
  height: 100%;
  background: hsl(var(--primary));
}

.bo-kv {
  display: flex;
  justify-content: space-between;
  padding: 8px 0;
  font-size: 13px;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.bo-bar + .bo-kv {
  border-top: 0;
}

.bo-kv b {
  font-weight: 600;
}

.bo-feed {
  padding: 8px 16px 14px;
  margin: 0;
  list-style: none;
}

.bo-feed li {
  display: flex;
  gap: 10px;
  align-items: baseline;
  padding: 8px 0;
  font-size: 13px;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.bo-feed li:first-child {
  border-top: 0;
}

.bo-feed time {
  min-width: 40px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.bo-feed .bo-grow {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.bo-feed a {
  font-size: 12px;
  color: hsl(var(--primary));
  white-space: nowrap;
}

.bo-feed b {
  font-weight: 600;
  white-space: nowrap;
}

.bo-none {
  padding: 18px 16px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.bo-pad .bo-none {
  padding: 14px 0 0;
}

@media (width <= 1200px) {
  .bo-top {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .bo-balance {
    grid-column: 1 / -1;
  }

  .bo-cols {
    grid-template-columns: 1fr;
  }
}

@media (width <= 640px) {
  .bo-top {
    grid-template-columns: 1fr;
  }

  /* 手机上两个按钮换到下一行铺满，给余额和预警那几行字留出宽度 */
  .bo-balance {
    flex-wrap: wrap;
  }

  .bo-btns {
    width: 100%;
  }

  .bo-btns .sc-btn {
    flex: 1;
    justify-content: center;
  }
}
</style>

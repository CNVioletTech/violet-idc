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
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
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
  if (!a || Number(a.effective) <= 0) return t('没有设置余额预警');
  const amount = money(a.effective);
  return a.custom
    ? t('低于 ¥{amount} 时提醒', { amount })
    : t('低于 ¥{amount} 时提醒（平台默认）', { amount });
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

const isIn = (x: Transaction) =>
  x.transaction_type === 4
    ? Number(x.amount) > 0
    : [1, 3, 6].includes(x.transaction_type);

async function loadAll() {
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
}

onMounted(loadAll);
// 页签缓存：切回来时悄悄把余额、待办、最近订单和收支重新取一遍（不转圈，取不到的块留着原来的）
useTabPage(loadAll);
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>{{ t('费用总览') }}</h1>
    </header>

    <!-- 一张白卡片：左边余额，右边三个待办数字（统计块不带底色，能点的鼠标移上去才有浅主色底） -->
    <div class="sc-card bo-top">
      <section class="bo-balance">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <div class="bo-grow">
          <div class="bo-label">{{ t('可用余额') }}</div>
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
              {{ Number(alert.effective) > 0 ? t('修改') : t('设置') }}
            </button>
          </div>
        </div>
        <div class="bo-btns">
          <RouterLink class="sc-btn sc-btn--pri" to="/billing/recharge">{{
            t('充值')
          }}</RouterLink>
          <RouterLink class="sc-btn" to="/billing/transactions">{{
            t('收支明细')
          }}</RouterLink>
        </div>
      </section>

      <RouterLink class="bo-todo" to="/billing/orders">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <div>
          <div class="bo-label">{{ t('待支付订单') }}</div>
          <div class="bo-num" :class="{ hot: pendingOrders > 0 }">
            {{ pendingOrders }}
          </div>
        </div>
      </RouterLink>
      <RouterLink class="bo-todo" to="/billing/bills">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <div>
          <div class="bo-label">
            {{
              dash.pending_invoice_count > 0
                ? t('待支付账单，共 ¥{amount}', {
                    amount: money(dash.pending_invoice_amount),
                  })
                : t('待支付账单')
            }}
          </div>
          <div class="bo-num" :class="{ hot: dash.pending_invoice_count > 0 }">
            {{ dash.pending_invoice_count }}
          </div>
        </div>
      </RouterLink>
      <RouterLink class="bo-todo" to="/billing/renewals">
        <img :src="iconUrl('icons-feature-5')" alt="" />
        <div>
          <div class="bo-label">{{ t('即将到期') }}</div>
          <div class="bo-num" :class="{ hot: dash.expiring_service_count > 0 }">
            {{ dash.expiring_service_count }}
          </div>
        </div>
      </RouterLink>
    </div>

    <div class="bo-cols">
      <section class="sc-card">
        <header class="bo-h">
          <h2>{{ t('本月消费') }}</h2>
          <RouterLink to="/billing/bills">{{ t('账单管理') }}</RouterLink>
        </header>
        <div class="bo-pad">
          <!-- 大数字是收支流水里本月的付款与扣费（直接下单付款的也算）；
               下面的构成按账单汇总，直接付款的订单不在里面，所以分开标 -->
          <div class="bo-big">¥{{ money(dash.current_month_consumption) }}</div>
          <div class="sc-muted sc-small">
            {{ t('本月 1 日至今的付款与扣费，不含退款') }}
          </div>
          <div class="bo-sub">{{ t('本月账单（按商品）') }}</div>
          <template v-if="parts.length > 0">
            <div class="bo-bar">
              <i
                v-for="p in parts"
                :key="p.name"
                :style="{ opacity: p.opacity, width: `${p.pct}%` }"
              ></i>
            </div>
            <div v-for="p in parts" :key="p.name" class="bo-kv">
              <span>{{ p.name === '其他' ? t('其他') : p.name }}</span
              ><b>¥{{ money(p.amount) }}</b>
            </div>
          </template>
          <p v-else class="bo-none">{{ t('本月还没有账单。') }}</p>
        </div>
      </section>

      <section class="sc-card">
        <header class="bo-h">
          <h2>{{ t('最近订单') }}</h2>
          <RouterLink to="/billing/orders">{{ t('全部') }}</RouterLink>
        </header>
        <ul v-if="orders.length > 0" class="bo-feed">
          <li v-for="o in orders" :key="o.id">
            <time>{{ fmtDate(o.created_at).slice(5) }}</time>
            <span class="bo-grow">
              {{
                t('{type}：{name}', {
                  name: o.product_name || t('多件商品'),
                  type: t(ORDER_TYPE[String(o.order_type)] ?? '订单'),
                })
              }}
            </span>
            <RouterLink v-if="o.status === 0" :to="`/pay/${o.order_no}`">{{
              t('去支付')
            }}</RouterLink>
            <b>¥{{ money(o.payable_amount) }}</b>
          </li>
        </ul>
        <p v-else class="bo-none">{{ t('还没有订单。') }}</p>
      </section>

      <section class="sc-card">
        <header class="bo-h">
          <h2>{{ t('最近收支') }}</h2>
          <RouterLink to="/billing/transactions">{{ t('全部') }}</RouterLink>
        </header>
        <ul v-if="txns.length > 0" class="bo-feed">
          <li v-for="x in txns" :key="x.id">
            <time>{{ fmtDate(x.created_at).slice(5) }}</time>
            <span class="bo-grow">
              {{
                x.description
                  ? t('{type}：{name}', {
                      name: x.description,
                      type: t(TXN_TYPE[x.transaction_type] ?? '其他'),
                    })
                  : t(TXN_TYPE[x.transaction_type] ?? '其他')
              }}
            </span>
            <b :class="{ 'pg-in': isIn(x) }">
              {{ isIn(x) ? '+' : '−' }}¥{{ money(Math.abs(Number(x.amount))) }}
            </b>
          </li>
        </ul>
        <p v-else class="bo-none">{{ t('还没有收支记录。') }}</p>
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
 * 2026-12 第 2 步：照总览页的做法——一张白卡片里排余额和三个待办数字，统计块自己不带底色；
 * 下面三张白卡片，标题 16px 加粗。
 */
.pg {
  font-variant-numeric: tabular-nums;
}

.bo-top {
  display: grid;
  grid-template-columns: minmax(0, 2fr) repeat(3, minmax(0, 1fr));
  gap: 16px;
  padding: 24px;
  margin-bottom: 16px;
}

.bo-balance,
.bo-todo {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 8px 12px;
  color: var(--sc-text);
}

.bo-balance {
  flex-wrap: wrap;
  border-right: 1px solid var(--sc-split);
}

/* 余额那几行字不被按钮挤窄：放不下时按钮折到下一行（英文下常见） */
.bo-balance .bo-grow {
  flex: 1 0 auto;
  max-width: calc(100% - 68px);
}

.bo-todo {
  transition: background 0.2s;
}

.bo-todo:hover {
  background: hsl(var(--primary) / 6%);
}

.bo-balance img,
.bo-todo img {
  flex: none;
  width: 52px;
  height: 52px;
  padding: 8px;
  object-fit: contain;
  border-radius: var(--sc-radius);
}

/* 图标底色：蓝、橙、红、绿（和总览页四个统计块同一套） */
.bo-balance img {
  background: #f6ffed;
}

.bo-todo:nth-child(2) img {
  background: #e6f4ff;
}

.bo-todo:nth-child(3) img {
  background: #fff7e6;
}

.bo-todo:nth-child(4) img {
  background: #fff1f0;
}

.bo-grow {
  flex: 1;
  min-width: 0;
}

.bo-label {
  font-size: 14px;
  color: hsl(var(--muted-foreground));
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
  padding-right: 12px;
}

.bo-num {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
}

.bo-num.hot {
  color: var(--sc-warn);
}

.bo-cols {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  align-items: start;
}

.bo-h {
  display: flex;
  gap: 12px;
  align-items: baseline;
  justify-content: space-between;
  padding: 20px 24px 0;
}

.bo-h h2 {
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.bo-h a {
  font-size: 14px;
  color: hsl(var(--primary));
  white-space: nowrap;
}

.bo-pad {
  padding: 16px 24px 24px;
}

.bo-big {
  font-size: 30px;
  font-weight: 600;
  line-height: 1.3;
}

/* 「本月账单（按商品）」小标题 */
.bo-sub {
  margin-top: 16px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.bo-sub + .bo-none {
  padding: 8px 0 0;
}

.bo-bar {
  display: flex;
  height: 8px;
  margin: 12px 0 4px;
  overflow: hidden;
  background: rgb(0 0 0 / 6%);
  border-radius: 100px;
}

.bo-bar i {
  display: block;
  height: 100%;
  background: hsl(var(--primary));
}

.bo-kv {
  display: flex;
  gap: 12px;
  justify-content: space-between;
  padding: 10px 0;
  border-top: 1px solid var(--sc-split);
}

.bo-bar + .bo-kv {
  border-top: 0;
}

.bo-kv b {
  font-weight: 600;
  white-space: nowrap;
}

.bo-feed {
  padding: 8px 24px 16px;
  margin: 0;
  list-style: none;
}

.bo-feed li {
  display: flex;
  gap: 12px;
  align-items: baseline;
  padding: 10px 0;
  border-top: 1px solid var(--sc-split);
}

.bo-feed li:first-child {
  border-top: 0;
}

.bo-feed time {
  min-width: 40px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.bo-feed .bo-grow {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.bo-feed a {
  color: hsl(var(--primary));
  white-space: nowrap;
}

.bo-feed b {
  font-weight: 600;
  white-space: nowrap;
}

.bo-none {
  padding: 20px 24px 24px;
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
    padding-bottom: 16px;
    border-right: 0;
    border-bottom: 1px solid var(--sc-split);
  }

  .bo-cols {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (width <= 640px) {
  .bo-top {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    padding: 16px;
    margin-bottom: 8px;
  }

  .bo-cols {
    gap: 8px;
  }

  .bo-balance,
  .bo-todo {
    padding: 8px 4px;
  }

  /* 手机上两个按钮换到下一行铺满，给余额和预警那几行字留出宽度 */
  .bo-balance {
    flex-wrap: wrap;
  }

  .bo-btns {
    width: 100%;
    padding-right: 0;
  }

  .bo-btns .sc-btn {
    flex: 1;
    justify-content: center;
  }

  .bo-h {
    padding: 16px 16px 0;
  }

  .bo-pad {
    padding: 12px 16px 16px;
  }

  .bo-feed {
    padding: 4px 16px 12px;
  }

  .bo-none {
    padding: 16px;
  }
}
</style>

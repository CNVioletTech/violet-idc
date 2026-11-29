<script lang="ts" setup>
import type { Order, PayMethod } from '#/api/shop';

import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import { getDomainOrder } from '#/api/domain';
import { getMailOrder } from '#/api/mail';
import {
  getBalance,
  listPayMethods,
  listPendingOrders,
  money,
  payOrder,
} from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { appUrl } from '#/utils/app-url';
import VoucherBox from '#/views/billing/parts/voucher-box.vue';

/**
 * 收银台：给一张待支付订单付款。
 * 余额够就默认用余额；不够时默认选第一个在线支付方式，由支付渠道收全款。
 * 「余额付一部分、其余在线付」后端没有这个组合，所以不提供。
 */
const route = useRoute();
const router = useRouter();
const orderNo = computed(() => String(route.params.orderNo ?? ''));

const loading = ref(true);
const order = ref<null | Order>(null);
const methods = ref<PayMethod[]>([]);
const balance = ref(0);
const method = ref('balance');
const busy = ref(false);
/** 付完之后的状态：done 已付清；manual 线下方式，等人工确认 */
const result = ref<'' | 'done' | 'manual'>('');
const instructions = ref('');
const paymentNo = ref('');
/** 这张订单里有几个域名、有没有别的商品：付完之后该指去哪里看进度 */
const domainCount = ref(0);
/** 订单里的企业邮箱：新开通的几个（其中几个还没填域名）、续费 / 加用户 / 升级的几个 */
const mail = ref({ changes: 0, creates: 0, noDomain: 0 });
/** 订单里只有域名、邮箱，没有别的商品 */
const extOnly = ref(false);

const payable = computed(() => Number(order.value?.payable_amount ?? 0));
const enough = computed(() => balance.value >= payable.value);

async function load() {
  loading.value = true;
  const [orders, ms, bal] = await Promise.allSettled([
    listPendingOrders(),
    listPayMethods(),
    getBalance(),
  ]);
  order.value =
    orders.status === 'fulfilled'
      ? (orders.value.find((o) => o.order_no === orderNo.value) ?? null)
      : null;
  methods.value =
    ms.status === 'fulfilled'
      ? ms.value.filter((m) => m.name !== 'balance')
      : [];
  balance.value = bal.status === 'fulfilled' ? bal.value : 0;
  method.value =
    enough.value || methods.value.length === 0
      ? 'balance'
      : methods.value[0]!.name;
  loading.value = false;
  // 订单里的域名、企业邮箱部分（没有这个功能或订单里没有时取不到，按普通订单显示）
  if (order.value) {
    const id = order.value.id;
    Promise.all([getDomainOrder(id), getMailOrder(id)]).then(([d, m]) => {
      domainCount.value = d?.items.length ?? 0;
      const creates = (m?.items ?? []).filter((i) => i.action === 'create');
      mail.value = {
        changes: (m?.items.length ?? 0) - creates.length,
        creates: creates.length,
        noDomain: creates.filter((i) => !i.domain).length,
      };
      const sum = (items?: Array<{ amount: string }>) =>
        (items ?? []).reduce((n, i) => n + (Number(i.amount) || 0), 0);
      extOnly.value =
        (!!d || !!m) &&
        sum(d?.items) + sum(m?.items) >= Number(order.value?.total_amount ?? 0);
    });
  }
}

const mailCount = computed(() => mail.value.creates + mail.value.changes);

async function pay() {
  if (!order.value) return;
  if (method.value === 'balance' && !enough.value) {
    ElMessage.warning('余额不够付这张订单，请先充值或换一种支付方式');
    return;
  }
  busy.value = true;
  try {
    const back = appUrl('/billing/orders');
    const r = await payOrder(order.value.id, method.value, back);
    // 线下方式（对公转账等）以付款指引为准，先判断它：这类方式也可能带一个地址
    if (r.pay_url && !r.manual && !r.instructions) {
      // 在线支付：整页跳到支付渠道，付完由渠道跳回订单页
      window.location.href = r.pay_url;
      return;
    }
    if (r.manual || r.instructions) {
      instructions.value = r.instructions ?? '';
      paymentNo.value = r.payment_no ?? '';
      result.value = 'manual';
      return;
    }
    result.value = 'done';
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div class="py">
    <header class="py-head"><h1>支付订单</h1></header>

    <div v-loading="loading" class="py-body">
      <section v-if="result === 'done'" class="sc-card py-result">
        <img :src="iconUrl('icons-feature-1')" alt="" />
        <template v-if="domainCount > 0 || mailCount > 0">
          <h2>
            付款成功，{{
              domainCount > 0 && mailCount > 0
                ? '域名和企业邮箱正在处理'
                : domainCount > 0
                  ? '域名正在提交注册商'
                  : mail.creates > 0 && mail.noDomain === mail.creates
                    ? '邮箱等你绑定域名'
                    : '企业邮箱正在处理'
            }}
          </h2>
          <p v-if="domainCount > 0" class="sc-muted">
            {{ domainCount }}
            个域名各自提交，一般几分钟内出结果。个别没成功的只退那一个，退回余额。
          </p>
          <p v-if="mail.creates > mail.noDomain" class="sc-muted">
            {{ mail.creates - mail.noDomain }}
            个企业邮箱正在向服务商开通，一般几分钟内完成。没开通成功的自动退回余额。
          </p>
          <p v-if="mail.noDomain > 0" class="sc-muted">
            {{ mail.noDomain }}
            个企业邮箱还没填域名：到邮箱列表里绑定域名后才开通，到期时间从开通那天算。
          </p>
          <p v-if="mail.changes > 0" class="sc-muted">
            企业邮箱的续费、加用户或升级正在提交服务商，没成功的自动退回余额。
          </p>
          <p v-if="!extOnly" class="sc-muted">
            订单里的其他商品正在开通，开通后会出现在实例列表里。
          </p>
          <div class="py-row">
            <RouterLink
              v-if="mail.noDomain > 0"
              class="sc-btn sc-btn--pri"
              :to="{ path: '/mail/list', query: { status: 'pending_domain' } }"
              >去绑定域名</RouterLink
            >
            <RouterLink
              v-if="domainCount > 0"
              class="sc-btn"
              :class="{ 'sc-btn--pri': mail.noDomain === 0 }"
              to="/domain/tasks"
              >{{ mailCount > 0 ? '域名处理进度' : '看处理进度' }}</RouterLink
            >
            <RouterLink v-if="domainCount > 0" class="sc-btn" to="/domain/list"
              >我的域名</RouterLink
            >
            <RouterLink
              v-if="mailCount > 0"
              class="sc-btn"
              :class="{
                'sc-btn--pri': mail.noDomain === 0 && domainCount === 0,
              }"
              to="/mail/tasks"
              >{{ domainCount > 0 ? '邮箱处理进度' : '看处理进度' }}</RouterLink
            >
            <RouterLink v-if="mailCount > 0" class="sc-btn" to="/mail/list"
              >我的邮箱</RouterLink
            >
            <RouterLink v-if="!extOnly" class="sc-btn" to="/instances"
              >去实例列表</RouterLink
            >
          </div>
        </template>
        <template v-else>
          <h2>付款成功，正在开通</h2>
          <p class="sc-muted">
            一般几分钟内开通完成，开通后会出现在实例列表里。
          </p>
          <div class="py-row">
            <RouterLink class="sc-btn sc-btn--pri" to="/instances"
              >去实例列表</RouterLink
            >
            <RouterLink class="sc-btn" to="/buy">继续选购</RouterLink>
          </div>
        </template>
      </section>

      <section v-else-if="result === 'manual'" class="sc-card py-result">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <h2>已提交，等待确认收款</h2>
        <p class="sc-muted">这种支付方式需要人工核对到账，确认后自动开通。</p>
        <pre v-if="instructions" class="py-note">{{ instructions }}</pre>
        <VoucherBox v-if="paymentNo" :payment-no="paymentNo" />
        <div class="py-row">
          <RouterLink class="sc-btn sc-btn--pri" to="/billing/orders"
            >查看订单</RouterLink
          >
        </div>
      </section>

      <section v-else-if="order" class="sc-card py-card">
        <div class="py-amount">
          <span class="sc-muted">应付金额</span>
          <b>¥{{ money(order.payable_amount) }}</b>
          <span class="sc-muted sc-small">
            订单号 <span class="sc-mono">{{ order.order_no }}</span>
            <template v-if="Number(order.discount_amount) > 0">
              ，已优惠 ¥{{ money(order.discount_amount) }}
            </template>
          </span>
        </div>

        <h2>支付方式</h2>
        <div class="py-methods" role="radiogroup">
          <button
            :aria-checked="method === 'balance'"
            class="py-method"
            :class="{ on: method === 'balance', dim: !enough }"
            role="radio"
            type="button"
            @click="method = 'balance'"
          >
            <b>余额支付</b>
            <span class="sc-small" :class="enough ? 'sc-muted' : 'py-warn'">
              可用 ¥{{ money(balance)
              }}<template v-if="!enough"
                >，还差 ¥{{ money(payable - balance) }}</template
              >
            </span>
          </button>
          <button
            v-for="m in methods"
            :key="m.name"
            :aria-checked="method === m.name"
            class="py-method"
            :class="{ on: method === m.name }"
            role="radio"
            type="button"
            @click="method = m.name"
          >
            <b>{{ m.title || m.name }}</b>
            <span class="sc-small sc-muted">
              {{
                m.manual ? '线下付款，人工确认后开通' : '跳转到支付页面完成付款'
              }}
            </span>
          </button>
        </div>
        <p v-if="!enough && method === 'balance'" class="py-warn sc-small">
          余额不够。可以<RouterLink to="/billing/recharge">先充值</RouterLink
          ><template v-if="methods.length > 0">，或者换一种支付方式</template>。
        </p>

        <div class="py-row py-foot">
          <button
            class="sc-btn sc-btn--pri py-big"
            :disabled="busy || (method === 'balance' && !enough)"
            type="button"
            @click="pay"
          >
            确认支付 ¥{{ money(order.payable_amount) }}
          </button>
          <button
            class="sc-btn py-big"
            type="button"
            @click="router.push('/billing/orders')"
          >
            稍后再付
          </button>
        </div>
      </section>

      <section v-else-if="!loading" class="sc-card py-result">
        <h2>没有找到这张待支付订单</h2>
        <p class="sc-muted">它可能已经付过、已取消，或者超时关闭了。</p>
        <div class="py-row">
          <RouterLink class="sc-btn" to="/billing/orders"
            >查看我的订单</RouterLink
          >
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.py {
  font-size: 14px;
}

.py-head {
  padding: 14px 16px;
  background: hsl(var(--card));
  border-bottom: 1px solid hsl(var(--border));
}

.py-head h1 {
  font-size: 18px;
  font-weight: 600;
}

.py-body {
  min-height: 200px;
  padding: 16px;
}

.py-card {
  max-width: 760px;
  padding: 20px;
}

.py-card h2 {
  margin: 18px 0 10px;
  font-size: 14px;
  font-weight: 600;
}

.py-amount {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-bottom: 16px;
  border-bottom: 1px solid hsl(var(--border));
}

.py-amount b {
  font-size: 30px;
  font-weight: 600;
  line-height: 1.2;
  color: #c62f2f;
}

.py-methods {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 8px;
}

.py-method {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.py-method:hover {
  border-color: hsl(var(--primary));
}

.py-method.on {
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.py-method b {
  font-weight: 600;
}

.py-warn {
  color: #b4540a;
}

.py-warn a {
  color: hsl(var(--primary));
}

p.py-warn {
  margin-top: 8px;
}

.py-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.py-foot {
  margin-top: 20px;
}

.py-big {
  height: 40px;
  padding: 0 24px;
  font-size: 15px;
}

.py-result {
  max-width: 760px;
  padding: 40px 20px;
  text-align: center;
}

.py-result img {
  display: block;
  width: 96px;
  height: 96px;
  margin: 0 auto 10px;
  object-fit: contain;
}

.py-result h2 {
  font-size: 18px;
  font-weight: 600;
}

.py-result .py-row {
  justify-content: center;
  margin-top: 18px;
}

.py-result :deep(.vb) {
  margin: 12px auto 0;
}

.py-note {
  max-width: 520px;
  padding: 10px 12px;
  margin: 14px auto 0;
  font-family: inherit;
  font-size: 13px;
  text-align: left;
  white-space: pre-wrap;
  background: hsl(var(--muted) / 50%);
  border-radius: 6px;
}
</style>

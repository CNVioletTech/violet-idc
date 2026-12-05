<script lang="ts" setup>
import type { Order, PayMethod } from '#/api/shop';
import type { ScanGuide, ScanResult } from '#/console/pay-action';

import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import { findOrderByNo, getOrder } from '#/api/billing';
import {
  getBalance,
  listPayMethods,
  listPendingOrders,
  money,
  payOrder,
} from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { payStep, scanApp, scanGuide } from '#/console/pay-action';
import { appUrl } from '#/utils/app-url';
import { isMobileDevice, isWechatBrowser } from '#/utils/device';
import ScanBox from '#/views/billing/parts/scan-box.vue';
import VoucherBox from '#/views/billing/parts/voucher-box.vue';

/**
 * 收银台：给一张待支付订单付款。
 * 余额够就默认用余额；不够时默认选第一个在线支付方式，由支付渠道收全款。
 * 「余额付一部分、其余在线付」后端没有这个组合，所以不提供。
 *
 * 付清以后去开通结果页（/pay/<订单号>/result，pay-result.vue）看进度：余额付完直接过去，
 * 在线支付由支付渠道跳回那一页；这张订单已经付过（刷新、从订单页点回来）也送过去。
 * 线下付款（对公转账等）要人工确认，付款指引还在这一页显示。
 *
 * 在线支付回来的不一定是能跳的网页地址：微信支付给的是 weixin://wxpay/…，只能画成二维码让微信扫
 * （跳过去只会打开微信电脑版，付不了款）。这种就在这一页出二维码，隔几秒查一次订单，付完自己去开通结果页。
 * 回来的东西怎么用，统一由 console/pay-action.ts 的 payStep 判断。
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
/** 付完之后的状态：manual 线下方式，等人工确认（付清的直接去开通结果页） */
const result = ref<'' | 'manual'>('');
const instructions = ref('');
const paymentNo = ref('');
/** 正在扫码付款：二维码里的内容、这笔支付单的单号，加上标题和说明；空 = 还在选支付方式 */
const scan = ref<null | (ScanGuide & { content: string; paymentNo: string })>(
  null,
);

/** 开通结果页的地址；via 是这次用的支付方式，结果页上写出来 */
const resultPath = (via: string) =>
  `/pay/${encodeURIComponent(orderNo.value)}/result?via=${encodeURIComponent(via)}`;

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
  // 待支付里没有：可能已经付过了（刷新、在线支付回来走错了地址），付过的去开通结果页
  if (!order.value) {
    const o = await findOrderByNo(orderNo.value).catch(() => null);
    if (o && (o.status === 1 || o.paid_at)) {
      router.replace(`/pay/${encodeURIComponent(orderNo.value)}/result`);
      return;
    }
  }
  loading.value = false;
}

async function pay() {
  if (!order.value) return;
  if (method.value === 'balance' && !enough.value) {
    ElMessage.warning('余额不够付这张订单，请先充值或换一种支付方式');
    return;
  }
  busy.value = true;
  try {
    // 在线支付付完由渠道跳回开通结果页（以前跳回订单列表，看不到开通进度）
    const back = appUrl(resultPath(method.value));
    const r = await payOrder(order.value.id, method.value, back);
    const step = payStep(r);
    switch (step.kind) {
      case 'manual': {
        // 线下方式（对公转账等）：显示付款指引，等人工确认
        instructions.value = r.instructions ?? '';
        paymentNo.value = r.payment_no ?? '';
        result.value = 'manual';
        break;
      }
      case 'qr': {
        // 只能扫码付的（微信）：在这一页出二维码，不跳。手机上同样不跳（手机浏览器拉不起微信付款），
        // 说明换成「截图后用微信扫一扫，或在电脑上打开扫码」；在手机微信里打开的，先让客户长按识别
        scan.value = {
          content: step.content,
          paymentNo: r.payment_no ?? '',
          ...scanGuide(
            scanApp(method.value, step.content),
            isMobileDevice(),
            isWechatBrowser(),
          ),
        };
        break;
      }
      case 'redirect': {
        // 在线支付：整页跳到支付渠道
        window.location.href = step.url;
        break;
      }
      default: {
        router.replace(resultPath(method.value));
      }
    }
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

/** 扫码付款时查一次这张订单：付了、还没付、还是已经关了（超时取消） */
async function checkPaid(): Promise<ScanResult> {
  if (!order.value) return 'pending';
  const o = await getOrder(order.value.id, true);
  if (o.status === 1 || o.paid_at) return 'done';
  return o.status === 0 ? 'pending' : 'closed';
}

/** 支付方式下面那行小字：微信是在本页扫码，不是跳走 */
function methodNote(m: PayMethod) {
  if (m.manual) return '线下付款，人工确认后开通';
  return scanApp(m.name, '') === 'wechat'
    ? '用微信扫码付款，付完自动开通'
    : '跳转到支付页面完成付款';
}

onMounted(load);
</script>

<template>
  <div class="py">
    <header class="py-head"><h1>支付订单</h1></header>

    <div v-loading="loading" class="py-body">
      <section v-if="result === 'manual'" class="sc-card py-result">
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

      <section v-else-if="order && scan" class="sc-card py-card">
        <div class="py-amount">
          <span class="sc-muted">应付金额</span>
          <b>¥{{ money(order.payable_amount) }}</b>
          <span class="sc-muted sc-small">
            订单号 <span class="sc-mono">{{ order.order_no }}</span>
            <template v-if="scan.paymentNo">
              ，支付单号 <span class="sc-mono">{{ scan.paymentNo }}</span>
            </template>
          </span>
        </div>
        <ScanBox
          class="py-scan"
          :check="checkPaid"
          closed-text="这张订单已经关闭（超时未付或已取消），请重新下单。"
          :content="scan.content"
          :lines="scan.lines"
          :title="scan.title"
          waiting-text="付款后本页会自动跳到开通结果，不用手动刷新。"
          @done="router.replace(resultPath(method))"
        >
          <button class="sc-btn" type="button" @click="scan = null">
            换一种支付方式
          </button>
          <button
            class="sc-btn"
            type="button"
            @click="router.push('/billing/orders')"
          >
            稍后再付
          </button>
        </ScanBox>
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
              {{ methodNote(m) }}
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

.py-scan {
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

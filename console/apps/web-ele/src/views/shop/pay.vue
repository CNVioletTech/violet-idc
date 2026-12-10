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
  payUsable,
} from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { offlineRejectedText } from '#/console/offline-rejected';
import {
  alipayAppLink,
  needsBrowser,
  payStep,
  productWay,
  scanApp,
  scanGuide,
  wechatBlocks,
} from '#/console/pay-action';
import {
  carried,
  keepInAddress,
  oauthFailText,
  payClient,
  takeOAuthReturn,
} from '#/console/pay-client';
import { appUrl } from '#/utils/app-url';
import { isMobileDevice, isWechatBrowser, payScene } from '#/utils/device';
import OpenInBrowser from '#/views/billing/parts/open-in-browser.vue';
import ScanBox from '#/views/billing/parts/scan-box.vue';
import VoucherBox from '#/views/billing/parts/voucher-box.vue';
import WxpayBox from '#/views/billing/parts/wxpay-box.vue';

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
 *
 * 支付方式按设备场景取（需求表 #4）：这台设备上用不了的渠道置灰，下面写后端给的原因。
 * 在微信里用微信支付（JSAPI）要先做一次网页授权：后端回 oauth 就整页跳去授权（静默的，客户看不到授权页），
 * 微信再跳回本页，地址里带着 code；页面打开时看到它，先把 code 从地址栏去掉，再带着它接着付（支付方式也在地址里）。
 * 这一次后端回 jsapi：把调起参数交给微信收银台（微信收银台框），微信回「成功」只写「确认中」，查到订单付了才去开通结果页。
 * 在微信里选支付宝、站长没签当面付：微信会拦支付宝的页面。后端回 open_in_browser（不建支付单），
 * 页面盖一层提示让客户点右上角在浏览器打开；后端回的还是要跳的支付宝地址时（没升级的后端）页面自己拦下来，同样处理。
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
/**
 * 正在扫码付款：二维码里的内容、这笔支付单的单号，加上标题和说明；空 = 还在选支付方式。
 * openUrl：支付宝的码在手机上能直接点开时，点开的地址（「打开支付宝付款」）；不能点开是空的
 */
const scan = ref<
  null | (ScanGuide & { content: string; openUrl: string; paymentNo: string })
>(null);
/** 这里付不了、要换到浏览器（微信里的支付宝）：盖一层提示让客户点右上角在浏览器打开 */
const openInBrowser = ref(false);
/** 那层提示中间的一句：后端给的（open_in_browser 的 instructions）；空 = 用提示自己写好的 */
const browserHint = ref('');
/** 正在微信收银台里付款（在微信里用 JSAPI）：调起参数和这笔支付单的单号；空 = 没有 */
const wxpay = ref<null | {
  params: Record<string, string>;
  paymentNo: string;
}>(null);

/**
 * 上一次交的线下付款（对公转账 / USDT）被财务驳回了：在支付方式上面写明原因，客户可以在这里重新付（2.6.0.0）。
 * 待支付列表里没有这个信息，要另查一次订单详情（console/offline-rejected.ts）；查不到、老后端没有这个字段就不提示。
 * 客户重新提交线下付款以后后端就不再给了，所以「已提交，等待确认收款」那一屏不显示它。
 */
const rejectedNote = ref('');
async function loadRejected() {
  rejectedNote.value = '';
  const id = order.value?.id;
  if (!id) return;
  try {
    const o = await getOrder(id, true);
    if (order.value?.id === id) rejectedNote.value = offlineRejectedText(o);
  } catch {
    /* 只是少一句提示，不影响付款 */
  }
}

/** 开通结果页的地址；via 是这次用的支付方式，结果页上写出来 */
const resultPath = (via: string) =>
  `/pay/${encodeURIComponent(orderNo.value)}/result?via=${encodeURIComponent(via)}`;

const payable = computed(() => Number(order.value?.payable_amount ?? 0));
const enough = computed(() => balance.value >= payable.value);
/** 在线、线下方式里，这台设备上能用的那些 */
const usable = computed(() => methods.value.filter((m) => payUsable(m)));

async function load() {
  loading.value = true;
  const [orders, ms, bal] = await Promise.allSettled([
    listPendingOrders(),
    listPayMethods(payScene()),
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
  // 余额不够时默认选第一个在这台设备上能用的；置灰的不选
  method.value =
    enough.value || usable.value.length === 0
      ? 'balance'
      : usable.value[0]!.name;
  // 待支付里没有：可能已经付过了（刷新、在线支付回来走错了地址），付过的去开通结果页
  if (!order.value) {
    const o = await findOrderByNo(orderNo.value).catch(() => null);
    if (o && (o.status === 1 || o.paid_at)) {
      router.replace(`/pay/${encodeURIComponent(orderNo.value)}/result`);
      return;
    }
  }
  loading.value = false;
  // 不等它：晚一点出来不挡付款
  loadRejected();
}

/** 发起付款。oauthCode：微信网页授权回来接着付的那一次带着的授权码，平时是空的 */
async function pay(oauthCode = '') {
  if (!order.value) return;
  if (method.value === 'balance' && !enough.value) {
    ElMessage.warning('余额不够付这张订单，请先充值或换一种支付方式');
    return;
  }
  busy.value = true;
  try {
    // 在线支付付完由渠道跳回开通结果页（以前跳回订单列表，看不到开通进度）
    const back = appUrl(resultPath(method.value));
    // 设备场景和发起页一起带上：后端按它在后台勾选的支付产品里挑（需求表 #4）
    const r = await payOrder(
      order.value.id,
      method.value,
      back,
      payClient({ method: method.value }, oauthCode),
    );
    const step = payStep(r);
    switch (step.kind) {
      case 'broken': {
        ElMessage.error(
          '这次支付没有发起成功，请重新点击支付，或者换一种支付方式',
        );
        break;
      }
      case 'browser': {
        // 后端说这里付不了、要换到浏览器（微信里的支付宝，没签当面付）。这一步没有支付单：不跳、不查订单
        askBrowser(step.hint);
        break;
      }
      case 'jsapi': {
        // 在微信里：把调起参数交给微信收银台，不跳、不出码；付没付以查到的订单状态为准
        wxpay.value = { params: step.params, paymentNo: r.payment_no ?? '' };
        break;
      }
      case 'manual': {
        // 线下方式（对公转账等）：显示付款指引，等人工确认
        instructions.value = r.instructions ?? '';
        paymentNo.value = r.payment_no ?? '';
        result.value = 'manual';
        break;
      }
      case 'oauth': {
        // 微信 JSAPI 的第一步：整页跳去微信做网页授权，授权完微信跳回本页（地址里带着支付方式和 code）。
        // 这一步后端没有建支付单：不出码、不查订单。已经带着授权码了还叫去授权的话不跟着来回跳
        if (oauthCode) ElMessage.error('微信授权没有完成，请重新点击支付');
        else window.location.href = step.url;
        break;
      }
      case 'qr': {
        // 扫码付的（微信 Native、支付宝当面付）：在这一页出二维码，不跳。手机上同样不跳（手机浏览器拉不起微信付款），
        // 说明换成「截图后用微信扫一扫，或在电脑上打开扫码」；在手机微信里打开的，微信的码先让客户长按识别。
        // 支付宝的码在手机浏览器、支付宝里另外给一个「打开支付宝付款」
        const app = scanApp(method.value, step.content, r.pay_product);
        const openUrl =
          app === 'alipay' ? alipayAppLink(payScene(), step.content) : '';
        scan.value = {
          content: step.content,
          openUrl,
          paymentNo: r.payment_no ?? '',
          ...scanGuide(app, isMobileDevice(), isWechatBrowser(), !!openUrl),
        };
        break;
      }
      case 'redirect': {
        if (wechatBlocks(payScene(), method.value, r)) {
          // 兜底：后端回的还是要跳的支付宝地址（没升级、不认识 open_in_browser 的后端）。微信会拦，不跳
          askBrowser('');
          break;
        }
        // 在线支付：整页跳到支付渠道
        window.location.href = step.url;
        break;
      }
      default: {
        router.replace(resultPath(method.value));
      }
    }
  } catch (error) {
    // 平时失败原因已由请求层提示；带着授权码的那一次由这里提示（多半是授权码过期，再点一次就好）
    if (oauthCode) ElMessage.error(oauthFailText(error));
  } finally {
    busy.value = false;
  }
}

/**
 * 盖上「请点右上角在浏览器打开」那一层。支付方式同时写进地址栏：
 * 客户按提示换到浏览器打开时已经选好，再点一次支付就行
 */
function askBrowser(hint: string) {
  keepInAddress({ method: method.value });
  browserHint.value = hint;
  openInBrowser.value = true;
}

/** 扫码付款、在微信收银台里付款时查一次这张订单：付了、还没付、还是已经关了（超时取消） */
async function checkPaid(): Promise<ScanResult> {
  if (!order.value) return 'pending';
  const o = await getOrder(order.value.id, true);
  if (o.status === 1 || o.paid_at) return 'done';
  return o.status === 0 ? 'pending' : 'closed';
}

/**
 * 支付方式下面那行小字。后端说了这台设备上用哪种支付产品就按产品写（扫码、跳转、微信里直接付）；
 * 没说（不分产品的渠道、老后端）照旧：微信是在本页扫码，别的是跳走
 */
function methodNote(m: PayMethod) {
  if (m.manual) return '线下付款，人工确认后开通';
  if (needsBrowser(payScene(), m.product))
    return '微信里打不开支付宝，点支付后按提示换到浏览器里付款';
  const way = productWay(m.product);
  if (way) return `${way}，付完自动开通`;
  return scanApp(m.name, '') === 'wechat'
    ? '用微信扫码付款，付完自动开通'
    : '跳转到支付页面完成付款';
}

onMounted(async () => {
  // 微信网页授权跳回来的：先把 code 从地址栏去掉（只能用一次，留着的话一刷新就会再交一次）
  const oauthCode = takeOAuthReturn();
  await load();
  // 地址里带着的支付方式选回去：微信网页授权回来、支付宝付到一半退回来的地址里都有（发起付款时写进 page_url 的）。
  // 不在列表里、在这台设备上用不了的不理它
  const via = carried('method');
  if (!order.value || !usable.value.some((m) => m.name === via)) return;
  method.value = via;
  // 带着授权码、又确实在微信里：接着把刚才那一笔付完
  if (oauthCode && payScene() === 'wechat') pay(oauthCode);
});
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
          <template v-if="scan.openUrl" #extra>
            <a
              class="sc-btn sc-btn--pri py-big py-open"
              :href="scan.openUrl"
              rel="noopener"
              target="_blank"
              >打开支付宝付款</a
            >
          </template>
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

      <section v-else-if="order && wxpay" class="sc-card py-card">
        <div class="py-amount">
          <span class="sc-muted">应付金额</span>
          <b>¥{{ money(order.payable_amount) }}</b>
          <span class="sc-muted sc-small">
            订单号 <span class="sc-mono">{{ order.order_no }}</span>
            <template v-if="wxpay.paymentNo">
              ，支付单号 <span class="sc-mono">{{ wxpay.paymentNo }}</span>
            </template>
          </span>
        </div>
        <WxpayBox
          class="py-scan"
          :check="checkPaid"
          closed-text="这张订单已经关闭（超时未付或已取消），请重新下单。"
          :params="wxpay.params"
          waiting-text="付款后本页会自动跳到开通结果，不用手动刷新。"
          @done="router.replace(resultPath(method))"
        >
          <button class="sc-btn" type="button" @click="wxpay = null">
            换一种支付方式
          </button>
          <button
            class="sc-btn"
            type="button"
            @click="router.push('/billing/orders')"
          >
            稍后再付
          </button>
        </WxpayBox>
      </section>

      <section v-else-if="order" class="sc-card py-card">
        <!-- 上一次交的线下付款被驳回了：写明原因，下面可以重新选支付方式付款 -->
        <p v-if="rejectedNote" class="py-rejected" role="note">
          {{ rejectedNote }}
        </p>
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
            :aria-disabled="!payUsable(m)"
            class="py-method"
            :class="{ on: method === m.name, off: !payUsable(m) }"
            :disabled="!payUsable(m)"
            role="radio"
            type="button"
            @click="method = m.name"
          >
            <b>{{ m.title || m.name }}</b>
            <span v-if="payUsable(m)" class="sc-small sc-muted">
              {{ methodNote(m) }}
            </span>
            <span v-else class="sc-small py-why">
              {{ m.hint || '这台设备上不能用这种支付方式' }}
            </span>
          </button>
        </div>
        <p v-if="!enough && method === 'balance'" class="py-warn sc-small">
          余额不够。可以<RouterLink to="/billing/recharge">先充值</RouterLink
          ><template v-if="usable.length > 0">，或者换一种支付方式</template>。
        </p>

        <div class="py-row py-foot">
          <button
            class="sc-btn sc-btn--pri py-big"
            :disabled="busy || (method === 'balance' && !enough)"
            type="button"
            @click="pay()"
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

      <OpenInBrowser
        v-if="openInBrowser"
        :hint="browserHint"
        @close="openInBrowser = false"
      />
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

/* 这台设备上用不了的渠道：置灰、点不动，原因照常显示（不跟着变淡，要看得清） */
.py-method.off {
  cursor: not-allowed;
  background: hsl(var(--muted) / 40%);
}

.py-method.off:hover {
  border-color: hsl(var(--border));
}

.py-method.off b {
  color: hsl(var(--muted-foreground));
}

.py-why {
  line-height: 1.5;
  color: #b4540a;
}

.py-rejected {
  padding: 10px 12px;
  margin-bottom: 14px;
  font-size: 13px;
  line-height: 1.6;
  color: #c62f2f;
  overflow-wrap: anywhere;
  background: #fdecec;
  border-radius: 6px;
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

/* 手机上「打开支付宝付款」：是这时候最该点的，和上下留一点空 */
.py-open {
  margin: 4px 0;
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

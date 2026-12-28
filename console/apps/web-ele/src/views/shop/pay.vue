<script lang="ts" setup>
import type { Order, PayMethod } from '#/api/shop';
import type { ScanGuide, ScanResult } from '#/console/pay-action';

import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import { findOrderByNo, getOrder } from '#/api/billing';
import {
  getBalance,
  listPayMethods,
  listPendingOrders,
  money,
  payOrder,
  payUsable,
} from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl, instancePath } from '#/console/lines';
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
import {
  isOrderAlreadyPaid,
  isOrderBusy,
  isOrderDead,
  isOrderPayFailed,
  prevPaymentPending,
} from '#/console/pay-pending';
import { voucherHold } from '#/console/voucher-hold';
import { appUrl } from '#/utils/app-url';
import { isMobileDevice, isWechatBrowser, payScene } from '#/utils/device';
import { askCancelOrder } from '#/views/billing/parts/cancel-order';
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
 *
 * 续费单、升配单开好以后机器变了（60713 等）：这张单再也付不了，写后端那句话，只留「取消订单」和「回到机器详情」。
 * 传过付款凭证、在等财务确认的（console/voucher-hold.ts）：写最多留到什么时候；过了付款时限不能再发起付款，收起支付方式。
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
/** 出码 / 微信收银台时显示的应付：付款接口回包的 amount（订单金额可能刚被调过）；空 = 用订单上的 */
const dueAmount = ref('');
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
    if (order.value?.id === id) rejectedNote.value = offlineRejectedText(o, t);
  } catch {
    /* 只是少一句提示，不影响付款 */
  }
}

/** 开通结果页的地址；via 是这次用的支付方式，结果页上写出来（不知道是哪种就不带） */
const resultPath = (via: string) =>
  `/pay/${encodeURIComponent(orderNo.value)}/result${via ? `?via=${encodeURIComponent(via)}` : ''}`;

/** 这张单付不了了（机器变了、终止了）：后端的话；空 = 没有 */
const deadNote = ref('');
/** 现在付不了、等一会儿还能付（同一台机器的另一张单没办完、机器停着）：后端的话，付款按钮照样能点 */
const busyNote = ref('');
const hold = computed(() => voucherHold(order.value, t));
/** 还能不能在这里付款 */
const canPay = computed(() => !deadNote.value && hold.value?.payable !== false);
/** 续费单、升配单是哪台机器；新购的没有 */
const machinePath = computed(() =>
  order.value?.service_instance_id
    ? instancePath(order.value.service_instance_id)
    : '',
);
async function cancel() {
  if (!order.value) return;
  const r = await askCancelOrder(order.value);
  if (r === 'cancelled') router.replace(machinePath.value || '/billing/orders');
  else if (r === 'paid') await refreshOrder();
}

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
  // 待支付列表只取最近 20 张：不在这里面时按订单号再查一次——
  // 已付过的去开通结果页；仍是待支付（前面有超过 20 张更新的待支付单）直接拿来付（webc1-11）
  if (!order.value) {
    const o = await findOrderByNo(orderNo.value).catch(() => null);
    if (o && (o.status === 1 || o.paid_at)) {
      router.replace(`/pay/${encodeURIComponent(orderNo.value)}/result`);
      return;
    }
    if (o && o.status === 0)
      order.value = { total_amount: o.payable_amount, ...o };
  }
  // 余额不够时默认选第一个在这台设备上能用的；置灰的不选（放到确定 order 之后再算）
  method.value =
    enough.value || usable.value.length === 0
      ? 'balance'
      : usable.value[0]!.name;
  loading.value = false;
  // 不等它：晚一点出来不挡付款
  loadRejected();
}

/** 发起付款。oauthCode：微信网页授权回来接着付的那一次带着的授权码，平时是空的 */
async function pay(oauthCode = '') {
  if (!order.value) return;
  if (method.value === 'balance' && !enough.value) {
    ElMessage.warning(t('余额不够付这张订单，请先充值或换一种支付方式'));
    return;
  }
  busy.value = true;
  busyNote.value = '';
  /** 上一笔还在确认中、客户点了「继续用原来的方式」：选回的那个渠道，付款按钮放开以后接着付 */
  let retryWith = '';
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
    dueAmount.value = r.amount ?? '';
    const step = payStep(r);
    switch (step.kind) {
      case 'broken': {
        ElMessage.error(
          t('这次支付没有发起成功，请重新点击支付，或者换一种支付方式'),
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
        if (oauthCode) ElMessage.error(t('微信授权没有完成，请重新点击支付'));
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
          ...scanGuide(app, isMobileDevice(), isWechatBrowser(), !!openUrl, t),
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
        // 付清了：结果页写真正付清的方式（换渠道时查到上一笔已付，是原来那个渠道，不是这次点的）
        router.replace(resultPath(r.pay_method || method.value));
      }
    }
  } catch (error) {
    const pending = prevPaymentPending(
      error,
      usable.value.map((m) => m.name),
    );
    if (pending) {
      // 换了付款方式，上一笔还在确认中（60712）：后端什么都没动，问客户是用回原来的方式还是稍后再试
      retryWith = await askPrevPending(pending.message, pending.retryWith);
    } else if (isOrderAlreadyPaid(error)) {
      // 点支付的同时订单被付清了（110007）：不是出错，去开通结果页看
      ElMessage.info(
        (error as Error).message || t('这张订单已经付过了，正在打开开通结果'),
      );
      router.replace(resultPath(''));
    } else if (isOrderDead(error)) {
      deadNote.value =
        (error as Error).message || t('这张订单不能再付款了，请取消后重新下单');
    } else if (isOrderBusy(error)) {
      busyNote.value =
        (error as Error).message ||
        t('这台机器的另一张订单还在处理，请过一两分钟再付');
    } else {
      // 平时失败原因已由请求层提示；带着授权码的那一次由这里提示（多半是授权码过期，再点一次就好）
      if (oauthCode) ElMessage.error(oauthFailText(error, t));
      // 支付订单失败（60710，含「订单待付金额刚刚变了」）：重新取一次订单和余额，让客户看清再点，不自动重付
      if (isOrderPayFailed(error)) await refreshOrder();
    }
  } finally {
    busy.value = false;
  }
  if (retryWith) {
    method.value = retryWith;
    await pay();
  }
}

/** 重新取订单、余额、付款方式，选着的方式还能用就留着（订单已经付了的话 load 会送去开通结果页） */
async function refreshOrder() {
  const keep = method.value;
  await load();
  const ok =
    keep === 'balance'
      ? enough.value
      : usable.value.some((m) => m.name === keep);
  if (ok) method.value = keep;
}

/**
 * 上一笔付款还在确认中（60712）的弹框。原来的渠道还能选就给「继续用原来的方式」「稍后再试」，写后端那句话；
 * 不能选（被停了、这台设备上用不了、后端没说是哪个）只给「稍后再试」，用页面自己的话：
 * 后端那句是通用的「…或继续用原来的方式付款」，这一版没有这个按钮，不能叫客户这么做。
 * 返回要选回的渠道；空 = 稍后再试
 */
async function askPrevPending(message: string, prev: string): Promise<string> {
  const title = t('付款提示');
  if (!prev) {
    await ElMessageBox.alert(t('上一笔付款还在确认中，请稍后再试'), title, {
      confirmButtonText: t('稍后再试'),
      type: 'warning',
    }).catch(() => {});
    return '';
  }
  const text =
    message || t('上一笔付款还在确认中，请稍后再试，或继续用原来的方式付款');
  return ElMessageBox.confirm(text, title, {
    cancelButtonText: t('稍后再试'),
    confirmButtonText: t('继续用原来的方式'),
    distinguishCancelAndClose: true,
    type: 'warning',
  }).then(
    () => prev,
    () => '',
  );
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
  if (m.manual) return t('线下付款，人工确认后开通');
  if (needsBrowser(payScene(), m.product))
    return t('微信里打不开支付宝，点支付后按提示换到浏览器里付款');
  // productWay 给的是中文原文（console/pay-action.ts），这里按当前语言写出来
  const way = productWay(m.product);
  if (way) return t('{way}，付完自动开通', { way: t(way) });
  return scanApp(m.name, '') === 'wechat'
    ? t('用微信扫码付款，付完自动开通')
    : t('跳转到支付页面完成付款');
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
    <header class="py-head">
      <h1>{{ t('支付订单') }}</h1>
    </header>

    <div v-loading="loading" class="py-body">
      <section v-if="result === 'manual'" class="sc-card py-result">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <h2>{{ t('已提交，等待确认收款') }}</h2>
        <p class="sc-muted">
          {{ t('这种支付方式需要人工核对到账，确认后自动开通。') }}
        </p>
        <pre v-if="instructions" class="py-note">{{ instructions }}</pre>
        <VoucherBox v-if="paymentNo" :payment-no="paymentNo" />
        <div class="py-row">
          <RouterLink class="sc-btn sc-btn--pri" to="/billing/orders">{{
            t('查看订单')
          }}</RouterLink>
        </div>
      </section>

      <section v-else-if="order && scan" class="sc-card py-card">
        <div class="py-amount">
          <span class="sc-muted">{{ t('应付金额') }}</span>
          <b>¥{{ money(dueAmount || order.payable_amount) }}</b>
          <span class="sc-muted sc-small">
            {{ t('订单号') }} <span class="sc-mono">{{ order.order_no }}</span>
            <template v-if="scan.paymentNo">
              {{ t('，') }}{{ t('支付单号') }}
              <span class="sc-mono">{{ scan.paymentNo }}</span>
            </template>
          </span>
        </div>
        <ScanBox
          class="py-scan"
          :check="checkPaid"
          :closed-text="t('这张订单已经关闭（超时未付或已取消），请重新下单。')"
          :content="scan.content"
          :lines="scan.lines"
          :title="scan.title"
          :waiting-text="t('付款后本页会自动跳到开通结果，不用手动刷新。')"
          @done="router.replace(resultPath(method))"
        >
          <template v-if="scan.openUrl" #extra>
            <a
              class="sc-btn sc-btn--pri py-big py-open"
              :href="scan.openUrl"
              rel="noopener"
              target="_blank"
              >{{ t('打开支付宝付款') }}</a
            >
          </template>
          <button class="sc-btn" type="button" @click="scan = null">
            {{ t('换一种支付方式') }}
          </button>
          <button
            class="sc-btn"
            type="button"
            @click="router.push('/billing/orders')"
          >
            {{ t('稍后再付') }}
          </button>
        </ScanBox>
      </section>

      <section v-else-if="order && wxpay" class="sc-card py-card">
        <div class="py-amount">
          <span class="sc-muted">{{ t('应付金额') }}</span>
          <b>¥{{ money(dueAmount || order.payable_amount) }}</b>
          <span class="sc-muted sc-small">
            {{ t('订单号') }} <span class="sc-mono">{{ order.order_no }}</span>
            <template v-if="wxpay.paymentNo">
              {{ t('，') }}{{ t('支付单号') }}
              <span class="sc-mono">{{ wxpay.paymentNo }}</span>
            </template>
          </span>
        </div>
        <WxpayBox
          class="py-scan"
          :check="checkPaid"
          :closed-text="t('这张订单已经关闭（超时未付或已取消），请重新下单。')"
          :params="wxpay.params"
          :waiting-text="t('付款后本页会自动跳到开通结果，不用手动刷新。')"
          @done="router.replace(resultPath(method))"
        >
          <button class="sc-btn" type="button" @click="wxpay = null">
            {{ t('换一种支付方式') }}
          </button>
          <button
            class="sc-btn"
            type="button"
            @click="router.push('/billing/orders')"
          >
            {{ t('稍后再付') }}
          </button>
        </WxpayBox>
      </section>

      <section v-else-if="order" class="sc-card py-card">
        <!-- 上一次交的线下付款被驳回了：写明原因，下面可以重新选支付方式付款 -->
        <p v-if="rejectedNote" class="py-rejected" role="note">
          {{ rejectedNote }}
        </p>
        <div class="py-amount">
          <span class="sc-muted">{{ t('应付金额') }}</span>
          <b>¥{{ money(order.payable_amount) }}</b>
          <span class="sc-muted sc-small">
            {{ t('订单号') }} <span class="sc-mono">{{ order.order_no }}</span>
            <template v-if="Number(order.discount_amount) > 0">
              {{ t('，')
              }}{{
                t('已优惠 ¥{amount}', { amount: money(order.discount_amount) })
              }}
            </template>
          </span>
        </div>

        <p
          v-if="deadNote"
          class="sc-alert sc-alert--err py-note-bar"
          role="alert"
        >
          {{ deadNote }}
        </p>
        <p v-else-if="hold" class="sc-alert py-note-bar" role="note">
          {{ hold.text }}
        </p>

        <template v-if="canPay">
          <h2>{{ t('支付方式') }}</h2>
          <div class="py-methods" role="radiogroup">
            <button
              :aria-checked="method === 'balance'"
              class="py-method"
              :class="{ on: method === 'balance', dim: !enough }"
              role="radio"
              type="button"
              @click="method = 'balance'"
            >
              <b>{{ t('余额支付') }}</b>
              <span class="sc-small" :class="enough ? 'sc-muted' : 'py-warn'">
                {{ t('可用 ¥{amount}', { amount: money(balance) })
                }}<template v-if="!enough"
                  >{{ t('，')
                  }}{{
                    t('还差 ¥{amount}', { amount: money(payable - balance) })
                  }}</template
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
                {{ m.hint || t('这台设备上不能用这种支付方式') }}
              </span>
            </button>
          </div>
          <p v-if="!enough && method === 'balance'" class="py-warn sc-small">
            {{ t('余额不够。可以')
            }}<RouterLink to="/billing/recharge">{{ t('先充值') }}</RouterLink
            ><template v-if="usable.length > 0"
              >{{ t('，') }}{{ t('或者换一种支付方式') }}</template
            >{{ t('。') }}
          </p>
          <p
            v-if="busyNote"
            class="sc-alert sc-alert--warn py-note-bar"
            role="alert"
          >
            {{ busyNote }}
          </p>
        </template>

        <div v-if="!canPay" class="py-row py-foot">
          <button class="sc-btn py-big" type="button" @click="cancel">
            {{ t('取消订单') }}
          </button>
          <RouterLink
            v-if="machinePath"
            class="sc-btn py-big"
            :to="machinePath"
          >
            {{ t('回到机器详情') }}
          </RouterLink>
          <RouterLink v-else class="sc-btn py-big" to="/billing/orders">
            {{ t('查看我的订单') }}
          </RouterLink>
        </div>
        <div v-else class="py-row py-foot">
          <button
            class="sc-btn sc-btn--pri py-big"
            :disabled="busy || (method === 'balance' && !enough)"
            type="button"
            @click="pay()"
          >
            {{
              t('确认支付 ¥{amount}', { amount: money(order.payable_amount) })
            }}
          </button>
          <button
            class="sc-btn py-big"
            type="button"
            @click="router.push('/billing/orders')"
          >
            {{ t('稍后再付') }}
          </button>
        </div>
      </section>

      <section v-else-if="!loading" class="sc-card py-result">
        <h2>{{ t('没有找到这张待支付订单') }}</h2>
        <p class="sc-muted">
          {{ t('它可能已经付过、已取消，或者超时关闭了。') }}
        </p>
        <div class="py-row">
          <RouterLink class="sc-btn" to="/billing/orders">{{
            t('查看我的订单')
          }}</RouterLink>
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
/* 2026-12 换样子：小诺（Ant Design）风格——直角白卡片、细分隔线、选中只描主色边 */
.py {
  padding: 16px;
  font-size: 14px;
}

.py-head {
  display: flex;
  align-items: center;
  min-height: 32px;
  margin-bottom: 16px;
}

.py-head h1 {
  font-size: 16px;
  font-weight: 600;
}

.py-body {
  min-height: 200px;
}

.py-card {
  max-width: 760px;
  padding: 24px;
}

.py-card h2 {
  margin: 20px 0 12px;
  font-size: 16px;
  font-weight: 600;
}

.py-amount {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--sc-split);
}

.py-amount b {
  font-size: 30px;
  font-weight: 600;
  line-height: 1.25;
  color: #ff4d4f;
}

.py-methods {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 12px;
}

.py-method {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  padding: 10px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition:
    border-color 0.2s,
    color 0.2s;
}

.py-method:hover {
  border-color: hsl(var(--primary) / 80%);
}

/* 选中：只描主色边、名字变主色，不铺底色 */
.py-method.on {
  border-color: hsl(var(--primary));
}

.py-method b {
  font-weight: 500;
}

.py-method.on b {
  color: hsl(var(--primary));
}

/* 这台设备上用不了的渠道：置灰、点不动，原因照常显示（不跟着变淡，要看得清） */
.py-method.off {
  cursor: not-allowed;
  background: #f5f5f5;
}

.py-method.off:hover {
  border-color: var(--sc-line);
}

.py-method.off b {
  color: rgb(0 0 0 / 25%);
}

.py-why {
  line-height: 1.5;
  color: var(--sc-warn);
}

/* 上一次线下付款被驳回：红色提示条（Ant Design 的 Alert） */
.py-rejected {
  padding: 8px 12px;
  margin-bottom: 16px;
  line-height: 22px;
  color: var(--sc-text);
  overflow-wrap: anywhere;
  background: var(--sc-err-bg);
  border: 1px solid var(--sc-err-bd);
  border-radius: var(--sc-radius);
}

.py-note-bar {
  margin-top: 16px;
  overflow-wrap: anywhere;
}

.py-warn {
  color: var(--sc-warn);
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
  padding-top: 20px;
  margin-top: 20px;
  border-top: 1px solid var(--sc-split);
}

.py-scan {
  margin-top: 20px;
}

.py-big {
  height: 40px;
  padding: 0 24px;
  font-size: 16px;
}

/* 手机上「打开支付宝付款」：是这时候最该点的，和上下留一点空 */
.py-open {
  margin: 4px 0;
}

.py-result {
  max-width: 760px;
  padding: 48px 24px;
  text-align: center;
}

.py-result img {
  display: block;
  width: 96px;
  height: 96px;
  margin: 0 auto 12px;
  object-fit: contain;
}

.py-result h2 {
  margin-bottom: 4px;
  font-size: 20px;
  font-weight: 600;
}

.py-result .py-row {
  justify-content: center;
  margin-top: 24px;
}

.py-result :deep(.vb) {
  margin: 12px auto 0;
}

.py-note {
  max-width: 520px;
  padding: 12px 16px;
  margin: 16px auto 0;
  font-family: inherit;
  font-size: 14px;
  text-align: left;
  white-space: pre-wrap;
  background: var(--sc-fill);
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

@media (width <= 640px) {
  .py {
    padding: 8px;
  }

  .py-head {
    padding: 4px 4px 0;
    margin-bottom: 8px;
  }

  .py-card {
    padding: 16px;
  }

  .py-methods {
    grid-template-columns: 1fr;
  }

  .py-foot .py-big {
    flex: 1 1 100%;
    justify-content: center;
  }

  .py-result {
    padding: 32px 16px;
  }
}
</style>

<script lang="ts" setup>
import type { Account, MyPayment, RechargeOptions } from '#/api/billing';
import type { ScanGuide, ScanResult } from '#/console/pay-action';
import type { PendingRecharge } from '#/console/pay-return';

import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  findPayment,
  getRechargeOptions,
  listAccounts,
  listOfflinePayments,
  recharge,
} from '#/api/billing';
import { money, payUsable } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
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
  forgetRecharge,
  recallRecharge,
  rememberRecharge,
} from '#/console/pay-return';
import { featureOn } from '#/console/site';
import { appUrl } from '#/utils/app-url';
import { isMobileDevice, isWechatBrowser, payScene } from '#/utils/device';
import OpenInBrowser from '#/views/billing/parts/open-in-browser.vue';
import PendingBox from '#/views/billing/parts/pending-box.vue';
import ScanBox from '#/views/billing/parts/scan-box.vue';
import VoucherBox from '#/views/billing/parts/voucher-box.vue';
import WxpayBox from '#/views/billing/parts/wxpay-box.vue';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 充值：选金额和支付方式，跳到支付渠道付款；线下方式给出转账说明。
 * 只能扫码付的（微信支付回来的是 weixin://wxpay/…，不是网址）在这一页出二维码，隔几秒查一次这笔支付单，
 * 到账了提示一声、余额跟着更新。回来的东西怎么用，统一由 console/pay-action.ts 的 payStep 判断。
 * 支付方式按设备场景取（需求表 #4）：这台设备上用不了的渠道置灰，下面写后端给的原因。
 * 在微信里用微信支付（JSAPI）要先做一次网页授权：后端回 oauth 就整页跳去授权（静默的，客户看不到授权页），
 * 微信再跳回本页，地址里带着 code；页面打开时看到它，先把 code 从地址栏去掉，再带着它接着充（金额、支付方式也在地址里）。
 * 这一次后端回 jsapi：把调起参数交给微信收银台（微信收银台框），微信回「成功」只写「确认中」，查到这笔支付单到账了才算充值成功。
 * 在微信里选支付宝、站长没签当面付：微信会拦支付宝的页面。后端回 open_in_browser（不建支付单），
 * 页面盖一层提示让客户点右上角在浏览器打开；后端回的还是要跳的支付宝地址时（没升级的后端）页面自己拦下来，同样处理。
 * 整页跳去付款的（支付宝网页支付、微信 H5、易支付）：跳走之前把这一笔记下来（console/pay-return.ts），
 * 付完跳回本页时接着查它到账没有——跳回来不代表付了，回调晚到几秒的话页面取到的还是旧余额。
 * 下面是「线下付款记录」：客户自己的对公转账、USDT 支付单（充值的和付订单的都列），
 * 被财务驳回的显示「已驳回」和驳回原因（只用接口的 reject_reason，备注 remark 里有内部文字，不显示）。
 */
const loading = ref(true);
const accounts = ref<Account[]>([]);
const options = ref<RechargeOptions>({ methods: [], min: 0 });
const PRESETS = [100, 500, 1000, 5000, 10_000];
const amount = ref('');
const method = ref('');
const busy = ref(false);
const instructions = ref('');
const paymentNo = ref('');
/**
 * 正在扫码付款：二维码里的内容、标题和说明，加上这笔支付单（查到账用）；空 = 还在填充值表单。
 * openUrl：支付宝的码在手机上能直接点开时，点开的地址（「打开支付宝付款」）；不能点开是空的
 */
const scan = ref<
  | null
  | (ScanGuide & {
      amount: string;
      content: string;
      method: string;
      openUrl: string;
      paymentNo: string;
    })
>(null);
/** 这里付不了、要换到浏览器（微信里的支付宝）：盖一层提示让客户点右上角在浏览器打开 */
const openInBrowser = ref(false);
/** 那层提示中间的一句：后端给的（open_in_browser 的 instructions）；空 = 用提示自己写好的 */
const browserHint = ref('');
/** 刚才整页跳去付的那一笔充值，回来以后正在查它到账没有；空 = 没有 */
const returned = ref<null | PendingRecharge>(null);
/** 正在微信收银台里付款（在微信里用 JSAPI）：调起参数，加上这笔支付单（查到账用）；空 = 没有 */
const wxpay = ref<null | {
  amount: string;
  method: string;
  params: Record<string, string>;
  paymentNo: string;
}>(null);

/* ---------- 线下付款记录 ---------- */
const offline = ref<MyPayment[]>([]);
async function loadOffline() {
  try {
    offline.value = await listOfflinePayments();
  } catch {
    offline.value = [];
  }
}
const OFFLINE_METHOD: Record<string, string> = {
  offline: '对公转账',
  usdt: 'USDT',
};
/** 这笔付的是什么：订单、账单，都不是就是充值 */
function purpose(p: MyPayment) {
  if (p.order_no) return t('付订单 {no}', { no: p.order_no });
  if (p.invoice_no) return t('付账单 {no}', { no: p.invoice_no });
  return t('充值');
}
/** 状态：待确认、已到账、已驳回（带原因）、已关闭 */
function stateOf(p: MyPayment): { cls: string; text: string } {
  switch (p.status) {
    case 0: {
      return { cls: 'sc-tag--suspended', text: '待确认' };
    }
    case 1: {
      return { cls: 'sc-tag--running', text: '已到账' };
    }
    case 3: {
      return p.reject_reason
        ? { cls: 'sc-tag--expired', text: '已驳回' }
        : { cls: 'sc-tag--off', text: '已关闭' };
    }
    case 4: {
      return { cls: 'sc-tag--off', text: '已退款' };
    }
    default: {
      return { cls: 'sc-tag--off', text: '未成功' };
    }
  }
}

const balance = computed(() =>
  accounts.value.reduce((n, a) => n + (Number(a.balance) || 0), 0),
);
const frozen = computed(() =>
  accounts.value.reduce((n, a) => n + (Number(a.frozen_amount) || 0), 0),
);

const value = computed(() => Number(amount.value));
const problem = computed(() => {
  if (amount.value.trim() === '') return '';
  if (!/^\d+(?:\.\d{1,2})?$/.test(amount.value.trim()))
    return t('金额最多两位小数');
  if (value.value <= 0) return t('金额要大于 0');
  if (options.value.min > 0 && value.value < options.value.min)
    return t('最少充 ¥{amount}', { amount: money(options.value.min) });
  return '';
});
const ready = computed(
  () =>
    amount.value.trim() !== '' &&
    !problem.value &&
    options.value.methods.some((m) => m.name === method.value && payUsable(m)),
);

async function load() {
  loading.value = true;
  const [a, o] = await Promise.allSettled([
    listAccounts(),
    getRechargeOptions(payScene()),
  ]);
  accounts.value = a.status === 'fulfilled' ? a.value : [];
  if (o.status === 'fulfilled') {
    options.value = o.value;
    // 默认选第一个在这台设备上能用的；置灰的不选
    method.value = o.value.methods.find((m) => payUsable(m))?.name ?? '';
  }
  loading.value = false;
}

/** 发起充值。oauthCode：微信网页授权回来接着充的那一次带着的授权码，平时是空的 */
async function submit(oauthCode = '') {
  if (!ready.value) return;
  busy.value = true;
  // 又发起一笔新的：上一笔（跳去付款以后回来、还在查的）不再查
  stopReturned();
  try {
    const back = appUrl('/billing/recharge');
    const sum = value.value.toFixed(2);
    // 设备场景和发起页一起带上：后端按它在后台勾选的支付产品里挑（需求表 #4）
    const r = await recharge(
      sum,
      method.value,
      back,
      payClient({ amount: sum, method: method.value }, oauthCode),
    );
    const step = payStep(r);
    switch (step.kind) {
      case 'broken': {
        ElMessage.error(
          t('这次支付没有发起成功，请重新点击充值，或者换一种支付方式'),
        );
        break;
      }
      case 'browser': {
        // 后端说这里付不了、要换到浏览器（微信里的支付宝，没签当面付）。这一步没有支付单：不跳、不查到账
        askBrowser(sum, step.hint);
        break;
      }
      case 'jsapi': {
        // 在微信里：把调起参数交给微信收银台，不跳、不出码；到账以查到的为准
        wxpay.value = {
          amount: sum,
          method: method.value,
          params: step.params,
          paymentNo: r.payment_no || r.order_no,
        };
        break;
      }
      case 'manual': {
        instructions.value =
          r.instructions ||
          t('已提交，请按线下方式付款，确认到账后余额会更新。');
        paymentNo.value = r.payment_no ?? '';
        loadOffline();
        break;
      }
      case 'oauth': {
        // 微信 JSAPI 的第一步：整页跳去微信做网页授权，授权完微信跳回本页（地址里带着金额、支付方式和 code）。
        // 这一步后端没有建支付单：不出码、不查到账。已经带着授权码了还叫去授权的话不跟着来回跳
        if (oauthCode) ElMessage.error(t('微信授权没有完成，请重新点击支付'));
        else window.location.href = step.url;
        break;
      }
      case 'qr': {
        // 扫码付的（微信 Native、支付宝当面付）：在这一页出二维码，不跳；手机上的说明见 scanGuide。
        // 支付宝的码在手机浏览器、支付宝里另外给一个「打开支付宝付款」
        const app = scanApp(method.value, step.content, r.pay_product);
        const openUrl =
          app === 'alipay' ? alipayAppLink(payScene(), step.content) : '';
        scan.value = {
          amount: sum,
          content: step.content,
          method: method.value,
          openUrl,
          paymentNo: r.payment_no || r.order_no,
          ...scanGuide(app, isMobileDevice(), isWechatBrowser(), !!openUrl, t),
        };
        break;
      }
      case 'redirect': {
        if (wechatBlocks(payScene(), method.value, r)) {
          // 兜底：后端回的还是要跳的支付宝地址（没升级、不认识 open_in_browser 的后端）。微信会拦，不跳
          askBrowser(sum, '');
          break;
        }
        // 整页跳到支付渠道，付完由渠道跳回本页。跳走之前把这一笔记下来，回来以后接着查它到账没有
        rememberRecharge({
          amount: sum,
          method: method.value,
          paymentNo: r.payment_no || r.order_no,
        });
        window.location.href = step.url;
        break;
      }
      default: {
        recharged();
      }
    }
  } catch (error) {
    // 平时请求层已经提示过；带着授权码的那一次由这里提示（多半是授权码过期，再点一次就好）
    if (oauthCode) ElMessage.error(oauthFailText(error, t));
  } finally {
    busy.value = false;
  }
}

/**
 * 盖上「请点右上角在浏览器打开」那一层。金额、支付方式同时写进地址栏：
 * 客户按提示换到浏览器打开时表单已经填好，再点一次充值就行
 */
function askBrowser(sum: string, hint: string) {
  keepInAddress({ amount: sum, method: method.value });
  browserHint.value = hint;
  openInBrowser.value = true;
}

/** 钱到账了：提示一声，回到充值表单，余额重新取 */
function recharged() {
  ElMessage.success(t('充值成功'));
  scan.value = null;
  wxpay.value = null;
  amount.value = '';
  load();
}

/** 扫码付款、在微信收银台里付款时查一次这笔支付单：到账了、还没付、还是已经关了 */
async function checkPaid(): Promise<ScanResult> {
  const paying = scan.value ?? wxpay.value;
  if (!paying) return 'pending';
  const p = await findPayment(paying.paymentNo, paying.method);
  if (!p || p.status === 0) return 'pending';
  return p.status === 1 ? 'done' : 'closed';
}

/* ---------- 整页跳去付款以后回来：接着查那一笔 ---------- */

/** 看看是不是刚从支付渠道回来（跳走之前记过一笔）：是的话开始查它 */
function resumeReturned() {
  if (scan.value || wxpay.value) return;
  returned.value = recallRecharge();
}

/** 不再查那一笔，也不再记着它（查到结果了、客户说不用查了、又发起了新的一笔） */
function stopReturned() {
  if (returned.value) forgetRecharge();
  returned.value = null;
}

/** 查一次刚才跳去付的那一笔：到账了、还没到、还是已经关了 */
async function checkReturned(): Promise<ScanResult> {
  const one = returned.value;
  if (!one) return 'pending';
  const p = await findPayment(one.paymentNo, one.method);
  if (!p) {
    // 这个账号名下没有这一笔（同一个浏览器换了账号登录）：不是这位客户的，悄悄收起
    if (returned.value === one) stopReturned();
    return 'pending';
  }
  if (p.status === 0) return 'pending';
  return p.status === 1 ? 'done' : 'closed';
}

/** 那一笔到账了：提示一声，余额重新取（表单里正在填的东西不动） */
function returnedPaid() {
  ElMessage.success(t('充值成功'));
  stopReturned();
  load();
}

/** 那一笔已经关了（超时没付、被取消） */
function returnedClosed() {
  ElMessage.warning(
    t('刚才那笔充值没有付成，支付单已经关闭。需要的话请重新充值。'),
  );
  stopReturned();
}

/** 浏览器没有重新加载、直接把这一页放回来的（在支付页面点了后退）：onMounted 不会再跑，这里补上 */
function onPageShow(e: Event) {
  if ((e as PageTransitionEvent).persisted) resumeReturned();
}

/**
 * 支付方式下面那行小字。后端说了这台设备上用哪种支付产品就按产品写（扫码、跳转、微信里直接付）；
 * 没说（不分产品的渠道、老后端）照旧：微信是在本页扫码，别的是跳走
 */
function methodNote(m: RechargeOptions['methods'][number]) {
  if (m.manual) return t('线下付款，人工确认后到账');
  if (needsBrowser(payScene(), m.product))
    return t('微信里打不开支付宝，点充值后按提示换到浏览器里付款');
  // productWay 给的是中文原文（console/pay-action.ts），这里按当前语言写出来
  const way = productWay(m.product);
  if (way) return t('{way}，付完自动到账', { way: t(way) });
  return scanApp(m.name, '') === 'wechat'
    ? t('用微信扫码付款，付完自动到账')
    : t('跳转到支付页面，付完自动到账');
}

/**
 * 地址里带着的金额、支付方式填回表单：微信网页授权回来、支付宝付到一半退回来的地址里都有
 * （发起充值时写进 page_url 的）。金额不像金额、支付方式不在列表里或在这台设备上用不了的，不理它。
 * 返回两样是不是都填上了。
 */
function prefill() {
  const sum = carried('amount');
  const via = carried('method');
  const sumOk = /^\d+(?:\.\d{1,2})?$/.test(sum);
  const viaOk = options.value.methods.some(
    (m) => m.name === via && payUsable(m),
  );
  if (sumOk) amount.value = sum;
  if (viaOk) method.value = via;
  return sumOk && viaOk;
}

onMounted(async () => {
  // 微信网页授权跳回来的：先把 code 从地址栏去掉（只能用一次，留着的话一刷新就会再交一次）
  const oauthCode = takeOAuthReturn();
  // 整页跳去付款以后回来的：接着查那一笔到账没有
  resumeReturned();
  window.addEventListener('pageshow', onPageShow);
  loadOffline();
  await load();
  // 带着授权码、又确实在微信里：接着把刚才那一笔充完
  if (prefill() && oauthCode && payScene() === 'wechat') submit(oauthCode);
});

onBeforeUnmount(() => {
  window.removeEventListener('pageshow', onPageShow);
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('充值') }}</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn" to="/billing/transactions">{{
        t('收支明细')
      }}</RouterLink>
    </header>

    <div v-loading="loading" class="rc">
      <PendingBox
        v-if="returned"
        :key="returned.paymentNo"
        :amount="`¥${money(returned.amount)}`"
        :check="checkReturned"
        class="rc-returned"
        :payment-no="returned.paymentNo"
        @closed="returnedClosed"
        @dismiss="stopReturned"
        @done="returnedPaid"
      />

      <section class="sc-card rc-balance">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <div>
          <div class="rc-label">{{ t('可用余额') }}</div>
          <div class="rc-num">¥{{ money(balance) }}</div>
          <div v-if="frozen > 0" class="sc-muted sc-small">
            {{ t('另有 ¥{amount} 冻结中', { amount: money(frozen) }) }}
          </div>
        </div>
      </section>

      <section v-if="scan" class="sc-card rc-form rc-scan">
        <p class="rc-sum">
          {{ t('充值 ¥{amount}', { amount: money(scan.amount) }) }}
        </p>
        <p v-if="scan.paymentNo" class="sc-muted sc-small rc-no">
          {{ t('支付单号') }} <span class="sc-mono">{{ scan.paymentNo }}</span>
        </p>
        <ScanBox
          :check="checkPaid"
          :content="scan.content"
          :lines="scan.lines"
          :title="scan.title"
          :waiting-text="t('付款后本页会自动更新余额，不用手动刷新。')"
          @done="recharged"
        >
          <template v-if="scan.openUrl" #extra>
            <a
              class="sc-btn sc-btn--pri rc-open"
              :href="scan.openUrl"
              rel="noopener"
              target="_blank"
              >{{ t('打开支付宝付款') }}</a
            >
          </template>
          <button class="sc-btn" type="button" @click="scan = null">
            {{ t('返回') }}
          </button>
        </ScanBox>
      </section>

      <section v-else-if="wxpay" class="sc-card rc-form rc-scan">
        <p class="rc-sum">
          {{ t('充值 ¥{amount}', { amount: money(wxpay.amount) }) }}
        </p>
        <p v-if="wxpay.paymentNo" class="sc-muted sc-small rc-no">
          {{ t('支付单号') }} <span class="sc-mono">{{ wxpay.paymentNo }}</span>
        </p>
        <WxpayBox
          :check="checkPaid"
          :params="wxpay.params"
          :waiting-text="t('到账后本页会自动更新余额，不用手动刷新。')"
          @done="recharged"
        >
          <button class="sc-btn" type="button" @click="wxpay = null">
            {{ t('返回') }}
          </button>
        </WxpayBox>
      </section>

      <section v-else class="sc-card rc-form">
        <template v-if="options.methods.length > 0">
          <h2>{{ t('充值金额') }}</h2>
          <div class="rc-opts">
            <button
              v-for="p in PRESETS"
              :key="p"
              :class="{ on: value === p }"
              type="button"
              @click="amount = String(p)"
            >
              ¥{{ p.toLocaleString('zh-CN') }}
            </button>
          </div>
          <label class="rc-input">
            <span>¥</span>
            <input
              v-model="amount"
              :aria-label="t('充值金额')"
              inputmode="decimal"
              :placeholder="t('其他金额')"
            />
          </label>
          <p v-if="problem" class="rc-err">{{ problem }}</p>
          <p v-else-if="options.min > 0" class="sc-muted sc-small rc-tip">
            {{ t('最少充 ¥{amount}', { amount: money(options.min) }) }}
          </p>

          <h2>{{ t('支付方式') }}</h2>
          <div class="rc-methods" role="radiogroup">
            <button
              v-for="m in options.methods"
              :key="m.name"
              :aria-checked="method === m.name"
              :aria-disabled="!payUsable(m)"
              :class="{ on: method === m.name, off: !payUsable(m) }"
              :disabled="!payUsable(m)"
              role="radio"
              type="button"
              @click="method = m.name"
            >
              <b>{{ m.title || m.name }}</b>
              <span v-if="payUsable(m)" class="sc-small sc-muted">{{
                methodNote(m)
              }}</span>
              <span v-else class="sc-small rc-why">{{
                m.hint || t('这台设备上不能用这种支付方式')
              }}</span>
            </button>
          </div>

          <pre v-if="instructions" class="rc-note">{{ instructions }}</pre>
          <VoucherBox
            v-if="instructions && paymentNo"
            :payment-no="paymentNo"
          />

          <button
            class="sc-btn sc-btn--pri rc-submit"
            :disabled="busy || !ready"
            type="button"
            @click="submit()"
          >
            {{
              ready ? t('充值 ¥{amount}', { amount: money(value) }) : t('充值')
            }}
          </button>
          <p class="sc-muted sc-small rc-tip">
            {{ t('充值的钱进入余额，可以用来付订单和账单。')
            }}<template v-if="featureOn('invoice')">{{
              t(
                '充值本身不开发票。目前只有按量、后付费的账单能在「发票管理」里申请开票；包年包月的订单要开票，请联系客服。',
              )
            }}</template>
          </p>
        </template>
        <p v-else-if="!loading" class="pg-empty">
          {{ t('还没有开通在线充值的支付方式，请联系客服。') }}
        </p>
      </section>

      <OpenInBrowser
        v-if="openInBrowser"
        :hint="browserHint"
        @close="openInBrowser = false"
      />

      <section v-if="offline.length > 0" class="sc-card rc-records">
        <h2>{{ t('线下付款记录') }}</h2>
        <p class="sc-muted sc-small">
          {{
            t(
              '对公转账、USDT 的付款，财务核对到账后才算数。被驳回的会写明原因，请按原因核对后重新付款。',
            )
          }}
        </p>
        <div class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 640px">
            <thead>
              <tr>
                <th>{{ t('时间') }}</th>
                <th>{{ t('用途') }}</th>
                <th>{{ t('方式') }}</th>
                <th class="is-right">{{ t('金额') }}</th>
                <th>{{ t('状态') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="p in offline" :key="p.id">
                <td :data-label="t('时间')">
                  <span>{{ fmtDate(p.created_at, true) }}</span>
                </td>
                <td :data-label="t('用途')">
                  <span>{{ purpose(p) }}</span>
                  <div class="sc-mono sc-muted sc-small">
                    {{ p.payment_no }}
                  </div>
                </td>
                <td :data-label="t('方式')">
                  <span>{{
                    t(OFFLINE_METHOD[p.pay_method] ?? p.pay_method)
                  }}</span>
                </td>
                <td class="is-right" :data-label="t('金额')">
                  <span>¥{{ money(p.amount) }}</span>
                </td>
                <td class="rc-state" :data-label="t('状态')">
                  <span class="sc-tag" :class="stateOf(p).cls">{{
                    t(stateOf(p).text)
                  }}</span>
                  <div
                    v-if="p.status === 3 && p.reject_reason"
                    class="rc-reason"
                  >
                    {{ t('原因：{reason}', { reason: p.reject_reason }) }}
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.rc {
  display: grid;
  grid-template-columns: 300px minmax(0, 720px);
  gap: 16px;
  align-items: start;
  min-height: 200px;
  font-variant-numeric: tabular-nums;
}

/* 「正在确认刚才那笔充值」：横着占满一整行，在余额和表单上面 */
.rc-returned {
  grid-column: 1 / -1;
}

/* 余额：白卡片上的统计块，不带底色 */
.rc-balance {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 24px;
}

.rc-balance img {
  width: 52px;
  height: 52px;
  padding: 8px;
  object-fit: contain;
  background: #f6ffed;
  border-radius: var(--sc-radius);
}

.rc-label {
  color: hsl(var(--muted-foreground));
}

.rc-num {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
}

.rc-form {
  padding: 4px 24px 24px;
}

.rc-scan {
  padding: 24px;
}

.rc-sum {
  font-size: 20px;
  font-weight: 600;
  text-align: center;
}

.rc-no {
  margin-bottom: 14px;
  text-align: center;
}

/* 手机上「打开支付宝付款」：比下面那排按钮大一号，是这时候最该点的 */
.rc-open {
  height: 40px;
  padding: 0 24px;
  margin: 4px 0;
  font-size: 16px;
}

.rc-form h2 {
  margin: 20px 0 12px;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.rc-opts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rc-opts button {
  min-width: 96px;
  height: 32px;
  padding: 0 15px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition:
    color 0.2s,
    border-color 0.2s;
}

.rc-opts button:hover,
.rc-methods button:not(.off):hover {
  border-color: hsl(var(--primary) / 80%);
}

/* 选中：主色边框和主色字，不铺底色（Ant Design 的按钮式单选） */
.rc-opts button.on,
.rc-methods button.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.rc-input {
  display: flex;
  align-items: center;
  width: 240px;
  max-width: 100%;
  height: 32px;
  padding: 0 11px;
  margin-top: 12px;
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition:
    border-color 0.2s,
    box-shadow 0.2s;
}

.rc-input:hover {
  border-color: hsl(var(--primary) / 80%);
}

.rc-input:focus-within {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.rc-input span {
  color: hsl(var(--muted-foreground));
}

.rc-input input {
  flex: 1;
  min-width: 0;
  padding-left: 6px;
  color: inherit;
  outline: 0;
  background: none;
  border: 0;
}

.rc-err {
  margin-top: 6px;
  font-size: 12px;
  color: #ff4d4f;
}

.rc-tip {
  margin-top: 6px;
}

.rc-methods {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 8px;
}

.rc-methods button {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition: border-color 0.2s;
}

/* 这台设备上用不了的渠道：置灰、点不动，原因照常显示（不跟着变淡，要看得清） */
.rc-methods button.off {
  cursor: not-allowed;
  background: #f5f5f5;
}

.rc-methods button.off b {
  color: rgb(0 0 0 / 25%);
}

.rc-why {
  line-height: 1.5;
  color: var(--sc-warn);
}

.rc-records {
  grid-column: 1 / -1;
  padding: 4px 24px 24px;
}

.rc-records h2 {
  margin: 16px 0 4px;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.rc-records .pg-scroll {
  margin-top: 12px;
}

.rc-reason {
  margin-top: 4px;
  font-size: 12px;
  color: var(--sc-err);
}

.rc-methods button.on b {
  color: hsl(var(--primary));
}

.rc-methods b {
  font-weight: 600;
}

.rc-methods button.on span {
  color: hsl(var(--muted-foreground));
}

/* 线下付款说明：橙色提示条 */
.rc-note {
  padding: 8px 12px;
  margin-top: 16px;
  font-family: inherit;
  font-size: 14px;
  line-height: 22px;
  white-space: pre-wrap;
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius);
}

.rc-submit {
  height: 40px;
  padding: 0 28px;
  margin-top: 20px;
  font-size: 16px;
}

@media (width <= 980px) {
  .rc {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (width <= 640px) {
  .rc {
    gap: 8px;
  }

  .rc-balance {
    padding: 16px;
  }

  .rc-form {
    padding: 0 16px 16px;
  }

  .rc-scan {
    padding: 16px;
  }

  .rc-opts button {
    flex: 1 1 28%;
    min-width: 0;
  }

  .rc-input,
  .rc-submit {
    width: 100%;
  }

  .rc-submit {
    justify-content: center;
  }

  .rc-records {
    padding: 0 0 8px;
  }

  .rc-records h2,
  .rc-records > p {
    padding: 0 16px;
  }

  .sc-cards td.rc-state > .sc-tag {
    justify-self: start;
  }
}
</style>

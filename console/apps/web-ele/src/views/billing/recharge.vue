<script lang="ts" setup>
import type { Account, RechargeOptions } from '#/api/billing';
import type { ScanGuide, ScanResult } from '#/console/pay-action';

import { computed, onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  findPayment,
  getRechargeOptions,
  listAccounts,
  recharge,
} from '#/api/billing';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { payStep, scanApp, scanGuide } from '#/console/pay-action';
import { featureOn } from '#/console/site';
import { appUrl } from '#/utils/app-url';
import { isMobileDevice, isWechatBrowser } from '#/utils/device';
import ScanBox from '#/views/billing/parts/scan-box.vue';
import VoucherBox from '#/views/billing/parts/voucher-box.vue';

/**
 * 充值：选金额和支付方式，跳到支付渠道付款；线下方式给出转账说明。
 * 只能扫码付的（微信支付回来的是 weixin://wxpay/…，不是网址）在这一页出二维码，隔几秒查一次这笔支付单，
 * 到账了提示一声、余额跟着更新。回来的东西怎么用，统一由 console/pay-action.ts 的 payStep 判断。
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
/** 正在扫码付款：二维码里的内容、标题和说明，加上这笔支付单（查到账用）；空 = 还在填充值表单 */
const scan = ref<
  | null
  | (ScanGuide & {
      amount: string;
      content: string;
      method: string;
      paymentNo: string;
    })
>(null);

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
    return '金额最多两位小数';
  if (value.value <= 0) return '金额要大于 0';
  if (options.value.min > 0 && value.value < options.value.min)
    return `最少充 ¥${money(options.value.min)}`;
  return '';
});
const ready = computed(
  () => amount.value.trim() !== '' && !problem.value && method.value !== '',
);

async function load() {
  loading.value = true;
  const [a, o] = await Promise.allSettled([
    listAccounts(),
    getRechargeOptions(),
  ]);
  accounts.value = a.status === 'fulfilled' ? a.value : [];
  if (o.status === 'fulfilled') {
    options.value = o.value;
    method.value = o.value.methods[0]?.name ?? '';
  }
  loading.value = false;
}

async function submit() {
  if (!ready.value) return;
  busy.value = true;
  try {
    const back = appUrl('/billing/recharge');
    const sum = value.value.toFixed(2);
    const r = await recharge(sum, method.value, back);
    const step = payStep(r);
    switch (step.kind) {
      case 'manual': {
        instructions.value =
          r.instructions || '已提交，请按线下方式付款，确认到账后余额会更新。';
        paymentNo.value = r.payment_no ?? '';
        break;
      }
      case 'qr': {
        // 只能扫码付的（微信）：在这一页出二维码，不跳；手机上的说明见 scanGuide
        scan.value = {
          amount: sum,
          content: step.content,
          method: method.value,
          paymentNo: r.payment_no || r.order_no,
          ...scanGuide(
            scanApp(method.value, step.content),
            isMobileDevice(),
            isWechatBrowser(),
          ),
        };
        break;
      }
      case 'redirect': {
        // 整页跳到支付渠道，付完由渠道跳回本页
        window.location.href = step.url;
        break;
      }
      default: {
        recharged();
      }
    }
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/** 钱到账了：提示一声，回到充值表单，余额重新取 */
function recharged() {
  ElMessage.success('充值成功');
  scan.value = null;
  amount.value = '';
  load();
}

/** 扫码付款时查一次这笔支付单：到账了、还没付、还是已经关了 */
async function checkPaid(): Promise<ScanResult> {
  if (!scan.value) return 'pending';
  const p = await findPayment(scan.value.paymentNo, scan.value.method);
  if (!p || p.status === 0) return 'pending';
  return p.status === 1 ? 'done' : 'closed';
}

/** 支付方式下面那行小字：微信是在本页扫码，不是跳走 */
function methodNote(m: RechargeOptions['methods'][number]) {
  if (m.manual) return '线下付款，人工确认后到账';
  return scanApp(m.name, '') === 'wechat'
    ? '用微信扫码付款，付完自动到账'
    : '跳转到支付页面，付完自动到账';
}

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>充值</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn" to="/billing/transactions"
        >收支明细</RouterLink
      >
    </header>

    <div v-loading="loading" class="rc">
      <section class="sc-card rc-balance">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <div>
          <div class="sc-muted sc-small">可用余额</div>
          <div class="rc-num">¥{{ money(balance) }}</div>
          <div v-if="frozen > 0" class="sc-muted sc-small">
            另有 ¥{{ money(frozen) }} 冻结中
          </div>
        </div>
      </section>

      <section v-if="scan" class="sc-card rc-form rc-scan">
        <p class="rc-sum">充值 ¥{{ money(scan.amount) }}</p>
        <p v-if="scan.paymentNo" class="sc-muted sc-small rc-no">
          支付单号 <span class="sc-mono">{{ scan.paymentNo }}</span>
        </p>
        <ScanBox
          :check="checkPaid"
          :content="scan.content"
          :lines="scan.lines"
          :title="scan.title"
          waiting-text="付款后本页会自动更新余额，不用手动刷新。"
          @done="recharged"
        >
          <button class="sc-btn" type="button" @click="scan = null">
            返回
          </button>
        </ScanBox>
      </section>

      <section v-else class="sc-card rc-form">
        <template v-if="options.methods.length > 0">
          <h2>充值金额</h2>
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
              aria-label="充值金额"
              inputmode="decimal"
              placeholder="其他金额"
            />
          </label>
          <p v-if="problem" class="rc-err">{{ problem }}</p>
          <p v-else-if="options.min > 0" class="sc-muted sc-small rc-tip">
            最少充 ¥{{ money(options.min) }}
          </p>

          <h2>支付方式</h2>
          <div class="rc-methods" role="radiogroup">
            <button
              v-for="m in options.methods"
              :key="m.name"
              :aria-checked="method === m.name"
              :class="{ on: method === m.name }"
              role="radio"
              type="button"
              @click="method = m.name"
            >
              <b>{{ m.title || m.name }}</b>
              <span class="sc-small sc-muted">{{ methodNote(m) }}</span>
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
            @click="submit"
          >
            {{ ready ? `充值 ¥${money(value)}` : '充值' }}
          </button>
          <p class="sc-muted sc-small rc-tip">
            充值的钱进入余额，可以用来付订单和账单。<template
              v-if="featureOn('invoice')"
              >充值本身不开发票，消费之后按订单开票。</template
            >
          </p>
        </template>
        <p v-else-if="!loading" class="pg-empty">
          还没有开通在线充值的支付方式，请联系客服。
        </p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.rc {
  display: grid;
  grid-template-columns: 300px minmax(0, 720px);
  gap: 12px;
  align-items: start;
  min-height: 200px;
}

.rc-balance {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 18px 16px;
  background: linear-gradient(
    120deg,
    hsl(var(--card)) 30%,
    hsl(var(--primary) / 9%)
  );
}

.rc-balance img {
  width: 56px;
  height: 56px;
  object-fit: contain;
}

.rc-num {
  font-size: 26px;
  font-weight: 600;
  line-height: 1.3;
}

.rc-form {
  padding: 4px 20px 20px;
}

.rc-scan {
  padding: 20px;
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

.rc-form h2 {
  margin: 16px 0 10px;
  font-size: 14px;
  font-weight: 600;
}

.rc-opts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rc-opts button {
  min-width: 96px;
  padding: 8px 14px;
  font-weight: 600;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.rc-opts button.on,
.rc-methods button.on {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.rc-input {
  display: flex;
  align-items: center;
  width: 240px;
  max-width: 100%;
  height: 38px;
  padding: 0 10px;
  margin-top: 10px;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.rc-input:focus-within {
  border-color: hsl(var(--primary));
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
  color: #c62f2f;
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
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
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

.rc-note {
  padding: 10px 12px;
  margin-top: 14px;
  font-family: inherit;
  font-size: 13px;
  white-space: pre-wrap;
  background: #fdf1e3;
  border-radius: 6px;
}

.rc-submit {
  height: 40px;
  padding: 0 28px;
  margin-top: 18px;
  font-size: 15px;
}

@media (width <= 980px) {
  .rc {
    grid-template-columns: 1fr;
  }
}
</style>

<script lang="ts" setup>
import type { Mailbox, MailEdition, MailQuote } from '#/api/mail';

import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog } from 'element-plus';

import { listEditions, quoteChange, upgradeMailbox } from '#/api/mail';
import { ApiError } from '#/api/request';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { fmtDay } from '#/views/domain/parts/shared';

import { boxName } from './shared';

/**
 * 升级版本：只能升到 upgrade_to 里的版本，不能降级。
 * 按剩余时间补差价：用户数 ×（新版本每用户单价 − 原版本每用户单价）× 剩余天数 / 365，以后端报价为准。
 * 两个版本没有差价时后端不让在线升级（72404），这里提示联系客服。
 */
const props = defineProps<{ box: Mailbox; notice?: string }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

/** 没有差价、不能在线升级 */
const CODE_NO_DIFF = 72_404;

const target = ref(0);
const coupon = ref('');
const busy = ref(false);
const quote = ref<MailQuote | null>(null);
const quoting = ref(false);
const error = ref('');
const noDiff = ref(false);
/** 在售版本的规格和价格，给目标版本配说明用；取不到不影响升级 */
const editions = ref<MailEdition[]>([]);

const options = computed(() =>
  props.box.upgrade_to.map((t) => ({
    ...t,
    info: editions.value.find((e) => e.id === t.id),
  })),
);

let seq = 0;
async function loadQuote() {
  if (!target.value) return;
  const mine = ++seq;
  quoting.value = true;
  error.value = '';
  noDiff.value = false;
  quote.value = null;
  try {
    const q = await quoteChange(props.box.id, {
      action: 'upgrade',
      edition_id: target.value,
    });
    if (mine === seq) quote.value = q;
  } catch (error_) {
    if (mine !== seq) return;
    if (error_ instanceof ApiError && error_.code === CODE_NO_DIFF) {
      noDiff.value = true;
    } else {
      error.value =
        error_ instanceof ApiError && error_.message
          ? error_.message
          : t('报价没有取到，请稍后再试');
    }
  } finally {
    if (mine === seq) quoting.value = false;
  }
}

function pick(id: number) {
  if (target.value === id) return;
  target.value = id;
  loadQuote();
}

watch(open, (v) => {
  if (!v) return;
  coupon.value = '';
  target.value = props.box.upgrade_to[0]?.id ?? 0;
  loadQuote();
  listEditions()
    .then((d) => (editions.value = d.list))
    .catch(() => {});
});

async function submit() {
  if (!quote.value || !target.value) return;
  busy.value = true;
  try {
    const r = await upgradeMailbox(
      props.box.id,
      target.value,
      coupon.value.trim(),
    );
    open.value = false;
    router.push(`/pay/${r.order_no}`);
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog v-model="open" append-to-body :title="t('升级版本')" width="560px">
    <div class="mg">
      <div class="mb-list">
        <div class="mb-list-row">
          <span>
            <b>{{ boxName(box) }}</b>
            <span class="sc-muted sc-small">
              {{
                t('现在是 {edition} · {n} 用户 · 到期 {day}', {
                  day: fmtDay(box.expires_at) || t('未知'),
                  edition: box.edition_title,
                  n: box.users,
                })
              }}
            </span>
          </span>
          <span v-if="box.prices" class="sc-muted sc-small">
            {{
              t('¥{price} / 用户 / 年', { price: money(box.prices.per_user) })
            }}
          </span>
        </div>
      </div>

      <div class="dm-label">{{ t('升级到') }}</div>
      <div class="dm-radios mg-radios">
        <label
          v-for="o in options"
          :key="o.id"
          class="dm-radio"
          :class="{ on: target === o.id }"
        >
          <input
            :checked="target === o.id"
            name="mg-target"
            type="radio"
            @change="pick(o.id)"
          />
          <span>
            <b>{{ o.title }}</b>
            <template v-if="o.info">
              <br />
              <span class="sc-muted sc-small">
                {{
                  t('¥{price} / 用户 / 年', {
                    price: money(o.info.prices.per_user),
                  })
                }}<template v-if="o.info.specs.length > 0"
                  >{{ t('，')
                  }}{{
                    o.info.specs
                      .slice(0, 2)
                      .map((s) => `${s.label} ${s.value}`)
                      .join(t('，'))
                  }}</template
                >
              </span>
            </template>
          </span>
        </label>
      </div>
      <p class="dm-hint">
        {{ t('只能升级，不能降回原来的版本。升级后续费按新版本的价格。') }}
      </p>

      <p v-if="noDiff" class="dm-note dm-note--warn mg-note">
        {{ t('这两个版本现在没有差价，不能在线升级。请') }}
        <RouterLink to="/support/tickets" @click="open = false">
          {{ t('提交工单') }}
        </RouterLink>
        {{ t('联系客服处理。') }}
      </p>
      <template v-else>
        <label class="mb-coupon">
          <span class="dm-label">{{ t('优惠券码') }}</span>
          <input
            v-model="coupon"
            autocomplete="off"
            class="fm-input"
            :placeholder="t('有适用于企业邮箱的券就填，没有留空')"
          />
        </label>

        <div class="mb-box">
          <div v-if="quote" class="dm-kv">
            <span>{{ t('每用户差价') }}</span>
            <span>{{
              t('¥{price} / 年', { price: money(quote.unit_price) })
            }}</span>
          </div>
          <div v-if="quote" class="dm-kv">
            <span>{{ t('折算') }}</span>
            <span>
              {{ quote.formula
              }}<template v-if="quote.days">
                {{ t('（剩余 {n} 天）', { n: quote.days }) }}</template
              >
            </span>
          </div>
          <div class="dm-kv">
            <span>{{ t('应补差价（未用券）') }}</span>
            <b class="mb-total" :class="{ dim: quoting }">
              {{ quote ? `¥${money(quote.amount)}` : '—' }}
            </b>
          </div>
        </div>
        <p v-if="error" class="fm-err">{{ error }}</p>
        <p v-if="notice" class="dm-note dm-note--warn mg-note">{{ notice }}</p>
      </template>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || quoting || !quote"
          type="button"
          @click="submit"
        >
          {{ t('去支付') }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.mg {
  font-size: 14px;
}

.mg-radios {
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
}

.mg-note {
  margin-top: 12px;
}
</style>

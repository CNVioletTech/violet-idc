<script lang="ts" setup>
import type { Mailbox, MailQuote } from '#/api/mail';

import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog } from 'element-plus';

import { listEditions, quoteChange, renewMailboxes } from '#/api/mail';
import { ApiError } from '#/api/request';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { fmtDay } from '#/views/domain/parts/shared';

import { boxName, changing, renewable } from './shared';

/**
 * 企业邮箱续费弹窗：一个或一批邮箱，选续几年，生成一张订单去付款。
 * 续费按每个邮箱现在的用户数和续费价算（renew_price 是续 1 年的金额）。
 * 待绑定、开通中、已关闭的不能续；没有续费价的（版本或服务商停了）、
 * 已经有续费 / 加用户 / 升级在处理的也续不了。这些在清单里标出来，不计入这次续费。
 */
const props = defineProps<{ boxes: Mailbox[]; notice?: string }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

const years = ref(1);
const coupon = ref('');
const busy = ref(false);
/** 能续几年：按这些邮箱所在版本的年限，取不到时给 1 到 5 年，不合适后端会拦 */
const maxYears = ref(5);
/** 只续一个邮箱时，向后端要一份报价（带算法说明） */
const quote = ref<MailQuote | null>(null);
const quoteError = ref('');

const rows = computed(() =>
  props.boxes.map((m) => ({
    m,
    skip: renewable(m)
      ? m.renew_price
        ? changing(m)
          ? '已有变更在处理或待支付'
          : ''
        : '暂时不能续费'
      : m.status === 'pending_domain'
        ? '还没绑定域名，没有开通'
        : '现在的状态不能续费',
  })),
);
const todo = computed(() => rows.value.filter((r) => !r.skip));
const only = computed(() =>
  todo.value.length === 1 ? todo.value[0]!.m : null,
);
const localTotal = computed(
  () =>
    todo.value.reduce((n, r) => n + (Number(r.m.renew_price) || 0), 0) *
    years.value,
);
const total = computed(() =>
  only.value && quote.value ? Number(quote.value.amount) : localTotal.value,
);

/** 续费后的到期日：只有一个邮箱时算给人看 */
const after = computed(() => {
  if (!only.value?.expires_at) return '';
  const d = new Date(only.value.expires_at.replace(' ', 'T'));
  if (Number.isNaN(d.getTime())) return '';
  d.setFullYear(d.getFullYear() + years.value);
  return fmtDay(d.toISOString());
});

let seq = 0;
async function loadQuote() {
  quote.value = null;
  quoteError.value = '';
  const m = only.value;
  if (!m) return;
  const mine = ++seq;
  try {
    const q = await quoteChange(m.id, { action: 'renew', years: years.value });
    if (mine === seq) quote.value = q;
  } catch (error) {
    if (mine === seq && error instanceof ApiError)
      quoteError.value = error.message;
  }
}

async function loadRange() {
  try {
    const { list } = await listEditions();
    const ids = new Set(todo.value.map((r) => r.m.edition_id));
    const hit = list.filter((e) => ids.has(e.id));
    maxYears.value = Math.min(
      10,
      Math.max(1, ...(hit.length > 0 ? hit : list).map((e) => e.max_years)),
    );
  } catch {
    maxYears.value = 5;
  }
  if (years.value > maxYears.value) years.value = 1;
}

watch(open, (v) => {
  if (!v) return;
  years.value = 1;
  coupon.value = '';
  loadRange();
  loadQuote();
});
watch(years, () => open.value && loadQuote());

async function submit() {
  if (todo.value.length === 0) return;
  busy.value = true;
  try {
    const r = await renewMailboxes(
      todo.value.map((x) => x.m.id),
      years.value,
      coupon.value.trim(),
    );
    open.value = false;
    router.push(`/pay/${r.order_no}`);
  } catch {
    /* 失败原因（年限超出、已有续费在处理等）已由请求层提示 */
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    :title="t('企业邮箱续费')"
    width="520px"
  >
    <div class="mr">
      <div class="mb-list">
        <div
          v-for="r in rows"
          :key="r.m.id"
          class="mb-list-row"
          :class="{ off: r.skip }"
        >
          <span>
            <b>{{ boxName(r.m) }}</b>
            <span class="sc-muted sc-small">
              {{
                r.m.expires_at
                  ? t('{edition} · {n} 用户 · 到期 {day}', {
                      day: fmtDay(r.m.expires_at),
                      edition: r.m.edition_title,
                      n: r.m.users,
                    })
                  : t('{edition} · {n} 用户', {
                      edition: r.m.edition_title,
                      n: r.m.users,
                    })
              }}
            </span>
          </span>
          <span v-if="r.skip" class="mb-skip">{{ t(r.skip) }}</span>
          <span v-else>{{
            t('¥{price} / 年', { price: money(r.m.renew_price!) })
          }}</span>
        </div>
      </div>

      <div class="dm-label">{{ t('续几年') }}</div>
      <div class="fm-seg">
        <button
          v-for="y in maxYears"
          :key="y"
          :class="{ on: years === y }"
          type="button"
          @click="years = y"
        >
          {{ t('{n} 年', { n: y }) }}
        </button>
      </div>
      <p class="dm-hint">
        {{ t('续费后的到期时间不能超过 10 年，超出时会提示。') }}
      </p>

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
        <div class="dm-kv">
          <span>{{ t('续费邮箱') }}</span
          ><span>{{ t('{n} 个', { n: todo.length }) }}</span>
        </div>
        <div v-if="quote" class="dm-kv">
          <span>{{ t('怎么算的') }}</span
          ><span>{{ quote.formula }}</span>
        </div>
        <div v-if="after" class="dm-kv">
          <span>{{ t('续费后到期') }}</span
          ><span>{{ after }}</span>
        </div>
        <div class="dm-kv">
          <span>{{ t('应付（未用券）') }}</span>
          <b class="mb-total">¥{{ money(total) }}</b>
        </div>
      </div>
      <p v-if="quoteError" class="fm-err">{{ quoteError }}</p>
      <p v-if="notice" class="dm-note dm-note--warn mr-note">{{ notice }}</p>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || todo.length === 0 || !!quoteError"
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
.mr {
  font-size: 14px;
}

.mr-note {
  margin-top: 12px;
}
</style>

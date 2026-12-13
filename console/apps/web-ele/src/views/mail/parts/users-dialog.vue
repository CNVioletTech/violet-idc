<script lang="ts" setup>
import type { Mailbox, MailQuote } from '#/api/mail';

import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog } from 'element-plus';

import { addMailUsers, quoteChange } from '#/api/mail';
import { ApiError } from '#/api/request';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { fmtDay } from '#/views/domain/parts/shared';

import { boxName } from './shared';

/**
 * 增加用户：选加几个，按剩余时间折算出金额，生成订单去付款。
 * 金额以后端的报价为准（新增用户数 × 每用户单价 × 剩余天数 / 365，向上取整到分），
 * 页面把算法那句话一起显示出来。加完的总数不能超过版本的上限。
 */
const props = defineProps<{ box: Mailbox; notice?: string }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

const count = ref(1);
const coupon = ref('');
const busy = ref(false);
const quote = ref<MailQuote | null>(null);
const quoting = ref(false);
const error = ref('');

/** 还能加几个 */
const room = computed(() =>
  Math.max(0, (props.box.max_users || 0) - props.box.users),
);

function setCount(n: number) {
  count.value = Math.min(
    Math.max(1, room.value),
    Math.max(1, Math.round(n) || 1),
  );
}

let seq = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
/** 上一次问的是加几个：数量没变就不重复问 */
let asked = 0;
async function loadQuote() {
  const mine = ++seq;
  asked = count.value;
  quoting.value = true;
  error.value = '';
  try {
    const q = await quoteChange(props.box.id, {
      action: 'add_users',
      add_users: count.value,
    });
    if (mine === seq) quote.value = q;
  } catch (error_) {
    if (mine !== seq) return;
    quote.value = null;
    error.value =
      error_ instanceof ApiError && error_.message
        ? error_.message
        : t('报价没有取到，请稍后再试');
  } finally {
    if (mine === seq) quoting.value = false;
  }
}

watch(open, (v) => {
  if (!v) return;
  count.value = Math.min(5, Math.max(1, room.value));
  coupon.value = '';
  quote.value = null;
  error.value = '';
  if (room.value > 0) loadQuote();
});
// 连着点加号时不每次都问后端
watch(count, (n) => {
  if (!open.value || n === asked) return;
  clearTimeout(timer);
  timer = setTimeout(loadQuote, 250);
});

async function submit() {
  if (!quote.value) return;
  busy.value = true;
  try {
    const r = await addMailUsers(
      props.box.id,
      count.value,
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
  <ElDialog v-model="open" append-to-body :title="t('增加用户')" width="520px">
    <div class="mu">
      <div class="mb-list">
        <div class="mb-list-row">
          <span>
            <b>{{ boxName(box) }}</b>
            <span class="sc-muted sc-small">
              {{
                t('{edition} · 现在 {n} 用户 · 到期 {day}', {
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

      <p v-if="room === 0" class="dm-note dm-note--warn mu-note">
        {{
          t(
            '这个版本最多 {n} 个用户，已经到上限了。要更多用户可以升级版本或联系客服。',
            { n: box.max_users },
          )
        }}
      </p>
      <template v-else>
        <div class="dm-label">{{ t('加几个用户') }}</div>
        <span class="mb-stepper">
          <button
            :aria-label="t('减少')"
            :disabled="count <= 1"
            type="button"
            @click="setCount(count - 1)"
          >
            −
          </button>
          <input
            :aria-label="t('增加的用户数')"
            inputmode="numeric"
            :value="count"
            @change="
              setCount(Number(($event.target as HTMLInputElement).value))
            "
          />
          <button
            :aria-label="t('增加')"
            :disabled="count >= room"
            type="button"
            @click="setCount(count + 1)"
          >
            +
          </button>
        </span>
        <span class="sc-muted sc-small mu-room">
          {{
            t('最多还能加 {n} 个（上限 {max}）', {
              max: box.max_users,
              n: room,
            })
          }}
        </span>
        <p class="dm-hint">
          {{
            t('新增的用户和现有的一起到期，按剩余天数折算，不足一天按一天算。')
          }}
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
            <span>{{ t('加完以后') }}</span>
            <span>{{ t('{n} 用户', { n: box.users + count }) }}</span>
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
            <span>{{ t('应付（未用券）') }}</span>
            <b class="mb-total" :class="{ dim: quoting }">
              {{ quote ? `¥${money(quote.amount)}` : '—' }}
            </b>
          </div>
        </div>
        <p v-if="error" class="fm-err">{{ error }}</p>
        <p v-if="notice" class="dm-note dm-note--warn mu-note">{{ notice }}</p>
      </template>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || quoting || !quote || room === 0"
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
.mu {
  font-size: 14px;
}

.mu-note {
  margin-top: 12px;
}

.mu-room {
  margin-left: 10px;
}
</style>

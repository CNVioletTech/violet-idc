<script lang="ts" setup>
import type { Domain } from '#/api/domain';

import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog } from 'element-plus';

import { renewDomains } from '#/api/domain';
import { money } from '#/api/shop';

import { fmtDay, manageable } from './shared';

/**
 * 域名续费弹窗：一个或一批域名，选续几年，生成一张订单去付款。
 * 续费按每个域名自己的续费价算；赎回期的不能续费（要走赎回），没有续费价的（注册商停用了）也续不了，
 * 这两种在清单里标出来，不计入这次续费。
 */
const props = defineProps<{ domains: Domain[] }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

const years = ref(1);
const coupon = ref('');
const busy = ref(false);

const rows = computed(() =>
  props.domains.map((d) => ({
    d,
    skip: manageable(d)
      ? d.renew_price
        ? ''
        : '暂时不能续费'
      : d.status === 'redemption'
        ? '在赎回期，要走赎回'
        : '现在的状态不能续费',
  })),
);
const todo = computed(() => rows.value.filter((r) => !r.skip));
const total = computed(
  () =>
    todo.value.reduce((n, r) => n + (Number(r.d.renew_price) || 0), 0) *
    years.value,
);

/** 续费后的到期日：只有一个域名时算给人看 */
const after = computed(() => {
  const only = todo.value.length === 1 ? todo.value[0]!.d : null;
  if (!only?.expires_at) return '';
  const d = new Date(only.expires_at.replace(' ', 'T'));
  if (Number.isNaN(d.getTime())) return '';
  d.setFullYear(d.getFullYear() + years.value);
  return fmtDay(d.toISOString());
});

watch(open, (v) => {
  if (!v) return;
  years.value = 1;
  coupon.value = '';
});

async function submit() {
  if (todo.value.length === 0) return;
  busy.value = true;
  try {
    const r = await renewDomains(
      todo.value.map((x) => x.d.id),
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
  <ElDialog v-model="open" append-to-body title="域名续费" width="520px">
    <div class="dr">
      <div class="dr-list">
        <div
          v-for="r in rows"
          :key="r.d.id"
          class="dr-row"
          :class="{ off: r.skip }"
        >
          <span>
            <b>{{ r.d.unicode_name }}</b>
            <span class="sc-muted sc-small">
              到期 {{ fmtDay(r.d.expires_at) || '未知' }}
            </span>
          </span>
          <span v-if="r.skip" class="sc-small dr-skip">{{ r.skip }}</span>
          <span v-else>¥{{ money(r.d.renew_price!) }} / 年</span>
        </div>
      </div>

      <div class="dm-label">续几年</div>
      <div class="dr-years">
        <button
          v-for="y in 10"
          :key="y"
          :class="{ on: years === y }"
          type="button"
          @click="years = y"
        >
          {{ y }} 年
        </button>
      </div>
      <p class="dm-hint">续费后的到期时间不能超过 10 年，超出时会提示。</p>

      <label class="dr-coupon">
        <span class="dm-label">优惠券码</span>
        <input
          v-model="coupon"
          autocomplete="off"
          class="fm-input"
          placeholder="有适用于域名的券就填，没有留空"
        />
      </label>

      <div class="dr-box">
        <div class="dm-kv">
          <span>续费域名</span><span>{{ todo.length }} 个</span>
        </div>
        <div v-if="after" class="dm-kv">
          <span>续费后到期</span><span>{{ after }}</span>
        </div>
        <div class="dm-kv">
          <span>应付（未用券）</span><b class="dr-total">¥{{ money(total) }}</b>
        </div>
      </div>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">取消</button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || todo.length === 0"
          type="button"
          @click="submit"
        >
          去支付
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.dr {
  font-size: 14px;
}

.dr-list {
  max-height: 200px;
  overflow-y: auto;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.dr-row {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.dr-row:first-child {
  border-top: 0;
}

.dr-row > span:first-child {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.dr-row b {
  font-weight: 600;
  word-break: break-all;
}

.dr-row.off b {
  color: hsl(var(--muted-foreground));
}

.dr-skip {
  flex: none;
  color: #b4540a;
}

.dr-years {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.dr-years button {
  min-width: 58px;
  padding: 5px 10px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.dr-years button.on {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.dr-coupon {
  display: block;
  max-width: 320px;
}

.dr-box {
  padding: 4px 14px;
  margin-top: 16px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
}

.dr-total {
  font-size: 22px;
  font-weight: 600;
  color: #c62f2f;
}
</style>

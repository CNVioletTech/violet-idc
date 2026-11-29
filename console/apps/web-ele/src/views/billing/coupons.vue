<script lang="ts" setup>
import type { Coupon } from '#/api/billing';

import { onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import { COUPON_STATUS, listCoupons, redeemCoupon } from '#/api/billing';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/** 优惠券：我的券包，用券码兑换新的券。下单时在购物车里填券码使用 */
const code = ref('');
const busy = ref(false);

const { limit, load, loading, page, rows, total } = usePaged<Coupon>((p, l) =>
  listCoupons(p, l),
);

/** 同一个面值在不同券型下含义不同，要带上单位才读得懂 */
function valueText(c: Coupon) {
  const v = Number(c.discount_value || 0);
  if (!v) return '见券说明';
  if (c.coupon_type === 2) return `${v}% 折扣`;
  if (c.coupon_type === 4) return `试用 ${v} 天`;
  return `¥${money(v)}`;
}

async function redeem() {
  const c = code.value.trim();
  if (!c) {
    ElMessage.warning('先输入券码');
    return;
  }
  busy.value = true;
  try {
    await redeemCoupon(c);
    code.value = '';
    ElMessage.success('兑换成功，券已放进你的券包');
    load();
  } catch {
    /* 券码无效、已被兑换等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

function copy(text: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success('已复制券码'))
    .catch(() => ElMessage.warning('复制失败，请手动选择复制'));
}

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head"><h1>优惠券</h1></header>

    <form class="sc-card cp-redeem" @submit.prevent="redeem">
      <label for="cp-code">兑换券码</label>
      <input
        id="cp-code"
        v-model="code"
        autocomplete="off"
        class="fm-input"
        placeholder="输入券码"
      />
      <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
        兑换
      </button>
      <span class="sc-muted sc-small"
        >兑换后券进入券包，下单时在购物车里填这张券的券码使用。</span
      >
    </form>

    <section v-loading="loading" class="sc-card pg-card">
      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table" style="min-width: 680px">
          <thead>
            <tr>
              <th>券名称</th>
              <th>面值</th>
              <th>券码</th>
              <th>有效期至</th>
              <th>状态</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in rows" :key="c.id">
              <td>{{ c.template_name || '优惠券' }}</td>
              <td class="pg-money">{{ valueText(c) }}</td>
              <td>
                <span class="sc-mono">{{ c.coupon_code }}</span>
                <button
                  v-if="c.status === 1"
                  class="sc-link sc-small"
                  style="margin-left: 6px"
                  type="button"
                  @click="copy(c.coupon_code)"
                >
                  复制
                </button>
              </td>
              <td>{{ fmtDate(c.valid_end) || '长期有效' }}</td>
              <td>
                <span
                  class="sc-hint"
                  :class="`sc-hint--${COUPON_STATUS[c.status]?.kind ?? 'plain'}`"
                >
                  {{ COUPON_STATUS[c.status]?.text ?? '未知' }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-1')" alt="" />
        <p>券包是空的</p>
        <p class="sc-small">有券码的话在上面兑换。</p>
      </div>
      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

<style scoped>
.cp-redeem {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  padding: 14px 16px;
  margin-bottom: 12px;
}

.cp-redeem label {
  font-weight: 600;
}

.cp-redeem input {
  width: 260px;
  max-width: 100%;
}
</style>

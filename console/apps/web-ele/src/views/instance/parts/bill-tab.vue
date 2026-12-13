<script lang="ts" setup>
import type { FeeRecord } from '#/api/billing';

import { onMounted } from 'vue';

import { listInstanceFees } from '#/api/billing';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import { fmtDate } from './shared';

/**
 * 这台实例的费用记录：新购、续费、升降配、加购的订单和后付费账单，各一条。
 * 每笔写怎么付的、第三方交易号（#110 A10）：余额支付没有交易号，没付的两项都空，显示「—」。
 */
const props = defineProps<{ id: number }>();

const TYPE: Record<string, string> = {
  addon: '加购',
  downgrade: '降配',
  invoice: '账单',
  new: '新购',
  renew: '续费',
  upgrade: '升配',
};

const { limit, load, loading, page, rows, total } = usePaged<FeeRecord>(
  (p, l) => listInstanceFees(props.id, p, l),
  10,
);

/** 类型：认得的过词表；认不出的是后端给的原文，原样显示；没有就写「费用」 */
const typeText = (r: FeeRecord) => {
  const known = TYPE[r.type ?? ''];
  return known ? t(known) : r.type || t('费用');
};

/**
 * 支付方式：名字是后端给的中文（「余额」「对公转账」，组合支付是「余额 + 支付宝」）。
 * 拆开一段一段过词表：系统自带的几种有英文；后台自己配的渠道名词表里没有，原样显示。
 */
const payText = (r: FeeRecord) =>
  (r.payment_method_name ?? '')
    .split(' + ')
    .map((s) => s.trim())
    .filter(Boolean)
    .map((s) => t(s))
    .join(' + ') || '—';

onMounted(load);
</script>

<template>
  <div v-loading="loading">
    <div v-if="rows.length > 0" class="tb-scroll">
      <table class="sc-table sc-cards">
        <thead>
          <tr>
            <th>{{ t('时间') }}</th>
            <th>{{ t('类型') }}</th>
            <th>{{ t('说明') }}</th>
            <th>{{ t('订单号') }}</th>
            <th>{{ t('支付方式') }}</th>
            <th>{{ t('第三方交易号') }}</th>
            <th class="is-right">{{ t('金额') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key || r.id">
            <td :data-label="t('时间')">
              <span>{{ fmtDate(r.created_at, true) }}</span>
            </td>
            <td :data-label="t('类型')">
              <span>{{ typeText(r) }}</span>
            </td>
            <td :data-label="t('说明')">
              <span>{{ r.description || t('无') }}</span>
            </td>
            <td :data-label="t('订单号')">
              <span class="sc-mono">{{ r.order_no }}</span>
            </td>
            <td :data-label="t('支付方式')">
              <span>{{ payText(r) }}</span>
            </td>
            <td :data-label="t('第三方交易号')">
              <span :class="{ 'sc-mono': r.trade_no }">{{
                r.trade_no || '—'
              }}</span>
            </td>
            <td class="is-right bt-money" :data-label="t('金额')">
              <span>¥{{ money(r.amount || r.payable_amount || 0) }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="!loading" class="tb-none">
      {{ t('这台实例还没有费用记录。') }}
    </p>
    <Pager
      v-if="total > limit"
      v-model:page="page"
      :limit="limit"
      :total="total"
    />
  </div>
</template>

<style scoped>
.bt-money {
  font-weight: 600;
  white-space: nowrap;
}
</style>

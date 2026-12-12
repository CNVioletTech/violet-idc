<script lang="ts" setup>
import type { FeeRecord } from '#/api/billing';

import { onMounted } from 'vue';

import { listInstanceFees } from '#/api/billing';
import { money } from '#/api/shop';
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

onMounted(load);
</script>

<template>
  <div v-loading="loading">
    <div v-if="rows.length > 0" class="tb-scroll">
      <table class="sc-table">
        <thead>
          <tr>
            <th>时间</th>
            <th>类型</th>
            <th>说明</th>
            <th>订单号</th>
            <th>支付方式</th>
            <th>第三方交易号</th>
            <th class="is-right">金额</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key || r.id">
            <td>{{ fmtDate(r.created_at, true) }}</td>
            <td>{{ TYPE[r.type ?? ''] ?? r.type ?? '费用' }}</td>
            <td>{{ r.description || '无' }}</td>
            <td class="sc-mono">{{ r.order_no }}</td>
            <td>{{ r.payment_method_name || '—' }}</td>
            <td :class="{ 'sc-mono': r.trade_no }">{{ r.trade_no || '—' }}</td>
            <td class="is-right" style="font-weight: 600">
              ¥{{ money(r.amount || r.payable_amount || 0) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="!loading" class="tb-none">这台实例还没有费用记录。</p>
    <Pager
      v-if="total > limit"
      v-model:page="page"
      :limit="limit"
      :total="total"
    />
  </div>
</template>

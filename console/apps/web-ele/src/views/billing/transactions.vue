<script lang="ts" setup>
import type { Account, Transaction } from '#/api/billing';

import { onMounted, ref } from 'vue';

import { listAccounts, listTransactions, TXN_TYPE } from '#/api/billing';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/**
 * 收支明细：余额账户的每一笔变动。
 * 有多个账户（现金、赠送、信用）时用页签切换，只有一个就不显示页签。
 */
const ACCOUNT_NAME: Record<string, string> = {
  cash: '现金账户',
  credit: '信用账户',
  gift: '赠送账户',
  voucher: '代金券账户',
};

const accounts = ref<Account[]>([]);
const current = ref(0);

const { limit, load, loading, page, reset, rows, total } =
  usePaged<Transaction>((p, l) =>
    current.value
      ? listTransactions(current.value, p, l)
      : Promise.resolve({ count: 0, list: [] }),
  );

/** 金额的正负：充值、退款、解冻是进账；人工调整看金额本身的正负；其余是出账 */
const isIn = (t: Transaction) =>
  t.transaction_type === 4
    ? Number(t.amount) > 0
    : [1, 3, 6].includes(t.transaction_type);

function pick(id: number) {
  current.value = id;
  reset();
}

onMounted(async () => {
  try {
    accounts.value = await listAccounts();
  } catch {
    accounts.value = [];
  }
  current.value = accounts.value[0]?.id ?? 0;
  load();
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>收支明细</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn sc-btn--pri" to="/billing/recharge"
        >充值</RouterLink
      >
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div v-if="accounts.length > 1" class="pg-tabs" role="tablist">
        <button
          v-for="a in accounts"
          :key="a.id"
          :aria-selected="current === a.id"
          :class="{ on: current === a.id }"
          role="tab"
          type="button"
          @click="pick(a.id)"
        >
          {{ a.name || ACCOUNT_NAME[a.type] || '账户' }} ¥{{ money(a.balance) }}
        </button>
      </div>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table" style="min-width: 760px">
          <thead>
            <tr>
              <th>时间</th>
              <th>类型</th>
              <th>说明</th>
              <th class="is-right">金额</th>
              <th class="is-right">变动后余额</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="t in rows" :key="t.id">
              <td>{{ fmtDate(t.created_at, true) }}</td>
              <td>{{ TXN_TYPE[t.transaction_type] ?? '其他' }}</td>
              <td>
                {{ t.description || '无' }}
                <div class="sc-mono sc-muted sc-small">
                  {{ t.transaction_no }}
                </div>
              </td>
              <td class="is-right pg-money" :class="{ 'pg-in': isIn(t) }">
                {{ isIn(t) ? '+' : '−' }}¥{{
                  money(Math.abs(Number(t.amount)))
                }}
              </td>
              <td class="is-right">¥{{ money(t.balance_after) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <p>还没有收支记录</p>
        <p class="sc-small">充值、付款、退款之后，每一笔都会记在这里。</p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

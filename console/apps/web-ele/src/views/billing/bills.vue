<script lang="ts" setup>
import type { Bill } from '#/api/billing';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import { BILL_STATUS, getBill, listBills, payBill } from '#/api/billing';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/**
 * 账单管理：自动续费和按量计费的服务，每个账期出一张账单。
 * 直接下单买的东西不在这里，在「订单管理」。
 */
const TABS: Array<{ status?: number; text: string }> = [
  { text: '全部' },
  { status: 0, text: '待支付' },
  { status: 2, text: '已逾期' },
  { status: 1, text: '已支付' },
];
const tab = ref(0);
const paying = ref(0);

/** 地址上带 ?id=账单ID 时只看这一张（顶栏搜索点进来的） */
const route = useRoute();
const router = useRouter();
const focusId = computed(() => Number(route.query.id) || 0);

const { limit, load, loading, page, reset, rows, total } = usePaged<Bill>(
  async (p, l) => {
    if (focusId.value) {
      const one = await getBill(focusId.value);
      return { count: one ? 1 : 0, list: one ? [one] : [] };
    }
    return listBills(p, l, TABS[tab.value]!.status);
  },
);

function pick(i: number) {
  tab.value = i;
  if (focusId.value) router.replace({ path: route.path });
  else reset();
}
watch(focusId, reset);

const due = (b: Bill) =>
  Math.max(0, Number(b.payable_amount) - Number(b.paid_amount || 0));

async function pay(b: Bill) {
  try {
    await ElMessageBox.confirm(
      `用余额支付账单 ${b.invoice_no}，金额 ¥${money(due(b))}。`,
      '支付账单',
      {
        cancelButtonText: '取消',
        confirmButtonText: '用余额支付',
        type: 'info',
      },
    );
  } catch {
    return;
  }
  paying.value = b.id;
  try {
    await payBill(b.id);
    ElMessage.success('账单已支付');
    load();
  } catch {
    /* 余额不足等原因已由请求层提示 */
  } finally {
    paying.value = 0;
  }
}

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>账单管理</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn" to="/billing/orders">订单管理</RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="(t, i) in TABS"
          :key="t.text"
          :aria-selected="tab === i"
          :class="{ on: tab === i }"
          role="tab"
          type="button"
          @click="pick(i)"
        >
          {{ t.text }}
        </button>
      </div>
      <p v-if="focusId" class="pg-focus">
        只显示搜索到的这一张账单。
        <button
          class="sc-link"
          type="button"
          @click="router.replace({ path: route.path })"
        >
          查看全部账单
        </button>
      </p>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table" style="min-width: 760px">
          <thead>
            <tr>
              <th>账单号</th>
              <th>出账时间</th>
              <th class="is-right">账单金额</th>
              <th class="is-right">已付</th>
              <th class="is-right">待付</th>
              <th>状态</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in rows" :key="b.id">
              <td class="sc-mono">{{ b.invoice_no }}</td>
              <td>{{ fmtDate(b.created_at, true) }}</td>
              <td class="is-right">¥{{ money(b.total_amount) }}</td>
              <td class="is-right">¥{{ money(b.paid_amount) }}</td>
              <td class="is-right pg-money">¥{{ money(due(b)) }}</td>
              <td>
                <span
                  class="sc-hint"
                  :class="`sc-hint--${BILL_STATUS[b.status]?.kind ?? 'plain'}`"
                >
                  {{ BILL_STATUS[b.status]?.text ?? '未知' }}
                </span>
              </td>
              <td>
                <div class="pg-acts">
                  <button
                    v-if="(b.status === 0 || b.status === 2) && due(b) > 0"
                    class="sc-link"
                    :disabled="paying === b.id"
                    type="button"
                    @click="pay(b)"
                  >
                    用余额支付
                  </button>
                  <RouterLink
                    class="sc-link"
                    :to="`/billing/bills/print/${b.id}`"
                  >
                    打印
                  </RouterLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <p>{{ tab === 0 ? '还没有账单' : '这个状态下没有账单' }}</p>
        <p v-if="tab === 0" class="sc-small">
          开了自动续费或按量计费的服务，每个账期会出一张账单。
        </p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

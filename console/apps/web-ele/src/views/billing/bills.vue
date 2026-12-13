<script lang="ts" setup>
import type { Bill } from '#/api/billing';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import { BILL_STATUS, getBill, listBills, payBill } from '#/api/billing';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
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

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<Bill>(async (p, l) => {
    if (focusId.value) {
      const one = await getBill(focusId.value);
      return { count: one ? 1 : 0, list: one ? [one] : [] };
    }
    return listBills(p, l, TABS[tab.value]!.status);
  });

function pick(i: number) {
  tab.value = i;
  if (focusId.value) router.replace({ path: route.path });
  else reset();
}
// 页签缓存着时别的页签的地址也会让 route.query 变：只认自己页面上的 ?id=
const { isMine } = useTabPage(refresh);
watch(focusId, () => {
  if (isMine()) reset();
});

const due = (b: Bill) =>
  Math.max(0, Number(b.payable_amount) - Number(b.paid_amount || 0));

async function pay(b: Bill) {
  try {
    await ElMessageBox.confirm(
      t('用余额支付账单 {no}，金额 ¥{amount}。', {
        amount: money(due(b)),
        no: b.invoice_no,
      }),
      t('支付账单'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('用余额支付'),
        type: 'info',
      },
    );
  } catch {
    return;
  }
  paying.value = b.id;
  try {
    await payBill(b.id);
    ElMessage.success(t('账单已支付'));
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
      <h1>{{ t('账单管理') }}</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn" to="/billing/orders">{{
        t('订单管理')
      }}</RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="(tb, i) in TABS"
          :key="tb.text"
          :aria-selected="tab === i"
          :class="{ on: tab === i }"
          role="tab"
          type="button"
          @click="pick(i)"
        >
          {{ t(tb.text) }}
        </button>
      </div>
      <p v-if="focusId" class="pg-focus">
        {{ t('只显示搜索到的这一张账单。') }}
        <button
          class="sc-link"
          type="button"
          @click="router.replace({ path: route.path })"
        >
          {{ t('查看全部账单') }}
        </button>
      </p>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 760px">
          <thead>
            <tr>
              <th>{{ t('账单号') }}</th>
              <th>{{ t('出账时间') }}</th>
              <th class="is-right">{{ t('账单金额') }}</th>
              <th class="is-right">{{ t('已付') }}</th>
              <th class="is-right">{{ t('待付') }}</th>
              <th>{{ t('状态') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in rows" :key="b.id">
              <td class="sc-mono c-main">{{ b.invoice_no }}</td>
              <td :data-label="t('出账时间')">
                <span>{{ fmtDate(b.created_at, true) }}</span>
              </td>
              <td class="is-right" :data-label="t('账单金额')">
                <span>¥{{ money(b.total_amount) }}</span>
              </td>
              <td class="is-right" :data-label="t('已付')">
                <span>¥{{ money(b.paid_amount) }}</span>
              </td>
              <td class="is-right pg-money" :data-label="t('待付')">
                <span>¥{{ money(due(b)) }}</span>
              </td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="`sc-hint--${BILL_STATUS[b.status]?.kind ?? 'plain'}`"
                >
                  {{ t(BILL_STATUS[b.status]?.text ?? '未知') }}
                </span>
              </td>
              <td class="c-ops">
                <div class="pg-acts">
                  <button
                    v-if="(b.status === 0 || b.status === 2) && due(b) > 0"
                    class="sc-link"
                    :disabled="paying === b.id"
                    type="button"
                    @click="pay(b)"
                  >
                    {{ t('用余额支付') }}
                  </button>
                  <RouterLink
                    class="sc-link"
                    :to="`/billing/bills/print/${b.id}`"
                  >
                    {{ t('打印') }}
                  </RouterLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <p>{{ tab === 0 ? t('还没有账单') : t('这个状态下没有账单') }}</p>
        <p v-if="tab === 0" class="sc-small">
          {{ t('开了自动续费或按量计费的服务，每个账期会出一张账单。') }}
        </p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

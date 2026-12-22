<script lang="ts" setup>
import type { OrderRow } from '#/api/billing';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  cancelOrder,
  FULFILLMENT,
  getOrder,
  listOrders,
  ORDER_STATUS,
  ORDER_TYPE,
} from '#/api/billing';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { offlineRejectedText } from '#/console/offline-rejected';
import { isOrderAlreadyPaid, prevPaymentPending } from '#/console/pay-pending';
import { placeText } from '#/console/route-text';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/** 订单管理：我的全部订单，待支付的可以去付款或取消 */
const TABS: Array<{ status?: number; text: string }> = [
  { text: '全部' },
  { status: 0, text: '待支付' },
  { status: 1, text: '已支付' },
  { status: 2, text: '已取消' },
  { status: 3, text: '已退款' },
];
const tab = ref(0);

/** 地址上带 ?id=订单ID 时只看这一张（顶栏搜索点进来的） */
const route = useRoute();
const router = useRouter();
const focusId = computed(() => Number(route.query.id) || 0);

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<OrderRow>(async (p, l) => {
    if (focusId.value) {
      const one = await getOrder(focusId.value);
      return { count: one ? 1 : 0, list: one ? [one] : [] };
    }
    return listOrders(p, l, TABS[tab.value]!.status);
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

/**
 * 线下付款（对公转账 / USDT）被财务驳回的订单，在那一行下面写明驳回原因（2.6.0.0，console/offline-rejected.ts）：
 * 不然客户只看到订单还是「待支付」，不知道自己交的那笔转账没被认。
 * 订单列表接口每一项都带 offline_payment_rejected（没被驳回是 null），直接用列表里的，不再逐张查详情。
 * 列表里只给待支付的写；已取消的订单只在按 ?id= 看这一张时提示（那时要告诉客户得重新下单）。
 */
const rejectedNotes = computed(() => {
  const notes = new Map<number, string>();
  for (const o of rows.value) {
    if (!focusId.value && o.status !== 0) continue;
    const text = offlineRejectedText(o, t);
    if (text) notes.set(o.id, text);
  }
  return notes;
});

async function cancel(o: OrderRow) {
  try {
    await ElMessageBox.confirm(
      t('取消订单 {no}？取消后不能恢复，要买得重新下单。', { no: o.order_no }),
      t('取消订单'),
      {
        cancelButtonText: t('不取消'),
        confirmButtonText: t('取消订单'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await cancelOrder(o.id);
    ElMessage.success(t('订单已取消'));
    load();
  } catch (error) {
    cancelFailed(error);
  }
}

/**
 * 取消前后端先去查这单的付款（2.6.3.1）：
 *  - 60712 查不清：订单没动，弹框只给「稍后再试」（这里没有「继续用原来的方式」）；
 *  - 110007 其实已经付了：订单没取消，提示一句、刷新列表看到「已支付」。
 * 两种都用页面自己的话（定稿 W1、W2），不用后端那句：后端 60712 给的是付款页那句通用的
 * 「…或继续用原来的方式付款」，和这里只有「稍后再试」对不上；110007 给的「订单已支付」没说订单没取消。
 * 别的失败请求层已经提示了。
 */
function cancelFailed(error: unknown) {
  if (prevPaymentPending(error, [])) {
    ElMessageBox.alert(
      t('这张订单的付款还在确认中，暂时不能取消，请稍后再试'),
      t('取消订单'),
      { confirmButtonText: t('稍后再试'), type: 'warning' },
    ).catch(() => {});
  } else if (isOrderAlreadyPaid(error)) {
    ElMessage.info(t('这张订单已经付过了，没有取消'));
    load();
  }
}

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('订单管理') }}</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn sc-btn--pri" to="/buy">{{
        t('选购产品')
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
        {{ t('只显示搜索到的这一张订单。') }}
        <button
          class="sc-link"
          type="button"
          @click="router.replace({ path: route.path })"
        >
          {{ t('查看全部订单') }}
        </button>
      </p>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 860px">
          <thead>
            <tr>
              <th>{{ t('订单号') }}</th>
              <th>{{ t('类型') }}</th>
              <th>{{ t('商品') }}</th>
              <th>{{ t('下单时间') }}</th>
              <th class="is-right">{{ t('应付') }}</th>
              <th>{{ t('状态') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="o in rows" :key="o.id">
              <tr :class="{ 'pg-has-note': rejectedNotes.has(o.id) }">
                <td class="sc-mono c-main">{{ o.order_no }}</td>
                <td :data-label="t('类型')">
                  <span>{{
                    t(ORDER_TYPE[String(o.order_type)] ?? '其他')
                  }}</span>
                </td>
                <td :data-label="t('商品')">
                  <span>
                    {{ o.product_name || t('多件商品') }}
                    <span v-if="o.quantity > 1" class="sc-muted"
                      >× {{ o.quantity }}</span
                    >
                  </span>
                  <!-- 买的是哪条线路（第三步一期）：没勾线路的商品不写，和原来一样 -->
                  <div v-if="o.route_name" class="sc-muted sc-small">
                    {{ placeText(o) }}
                  </div>
                </td>
                <td :data-label="t('下单时间')">
                  <span>{{ fmtDate(o.created_at, true) }}</span>
                </td>
                <td class="is-right pg-money" :data-label="t('应付')">
                  <span>¥{{ money(o.payable_amount) }}</span>
                  <div
                    v-if="Number(o.discount_amount) > 0"
                    class="sc-small sc-muted"
                    style="font-weight: 400"
                  >
                    {{
                      t('已优惠 ¥{amount}', {
                        amount: money(o.discount_amount),
                      })
                    }}
                  </div>
                </td>
                <td class="c-state">
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${ORDER_STATUS[o.status]?.kind ?? 'plain'}`"
                  >
                    {{ t(ORDER_STATUS[o.status]?.text ?? '未知') }}
                  </span>
                  <span
                    v-if="o.status === 1 && FULFILLMENT[o.fulfillment ?? '']"
                    class="sc-hint"
                    style="margin-left: 4px"
                    :class="`sc-hint--${FULFILLMENT[o.fulfillment ?? '']!.kind}`"
                  >
                    {{ t(FULFILLMENT[o.fulfillment ?? '']!.text) }}
                  </span>
                </td>
                <td v-if="o.status === 0" class="c-ops">
                  <div class="pg-acts">
                    <RouterLink class="sc-link" :to="`/pay/${o.order_no}`">{{
                      t('去支付')
                    }}</RouterLink>
                    <button class="sc-link" type="button" @click="cancel(o)">
                      {{ t('取消') }}
                    </button>
                  </div>
                </td>
                <td v-else class="pg-noop"></td>
              </tr>
              <!-- 线下付款被驳回：紧跟在这张订单下面写明原因 -->
              <tr v-if="rejectedNotes.has(o.id)" class="pg-note-row">
                <td colspan="7">
                  <div class="pg-rejected" role="note">
                    {{ rejectedNotes.get(o.id) }}
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <p>{{ tab === 0 ? t('还没有订单') : t('这个状态下没有订单') }}</p>
        <RouterLink v-if="tab === 0" class="sc-btn sc-btn--pri" to="/buy">{{
          t('选购产品')
        }}</RouterLink>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

<style scoped>
/* 线下付款被驳回的说明：紧贴在那张订单下面，中间不画分隔线 */
.pg-has-note td {
  border-bottom: 0;
}

.pg-note-row td {
  padding-top: 0;
}

.pg-note-row:hover td {
  background: none;
}

.pg-rejected {
  padding: 8px 12px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--sc-err);
  overflow-wrap: anywhere;
  background: var(--sc-err-bg);
  border: 1px solid var(--sc-err-bd);
  border-radius: var(--sc-radius);
}

@media (width <= 640px) {
  /* 卡片：没有操作的那一格不占地方；驳回说明贴在这张订单的卡片下面，中间不画线 */
  .pg .sc-cards td.pg-noop {
    display: none;
  }

  .sc-cards tr.pg-has-note {
    padding-bottom: 6px;
  }

  .sc-cards tr.pg-note-row {
    padding-top: 0;
    border-top: 0;
  }
}
</style>

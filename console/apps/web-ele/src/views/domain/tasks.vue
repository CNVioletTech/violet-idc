<script lang="ts" setup>
import type { DomainOrderItem, DomainTask } from '#/api/domain';

import { onMounted, ref } from 'vue';

import { listDomainOrderItems, listTasks } from '#/api/domain';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { domainText } from '#/utils/idn';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import {
  dt,
  FAIL_TEXT,
  fmtTime,
  ITEM_STATUS,
  itemStatus,
  TASK_ACTION,
  TASK_STATUS,
  taskAction,
  taskStatus,
} from './parts/shared';

import './parts/domain.css';

/**
 * 域名的操作记录。两张表：
 *  - 操作：每次交给注册商办的事（注册、续费、转入、赎回、改 DNS、过户）和它的结果；
 *  - 订单明细：花了钱的那几种，按域名一行，能看到哪个成功、哪个失败退了多少。
 * 一张订单里个别域名失败只退那一个，所以要按域名看，订单管理里只有整张订单。
 */
const view = ref<'items' | 'tasks'>('tasks');
const status = ref('');
const action = ref('');
const keyword = ref('');

const tasks = usePaged<DomainTask>((p, l) =>
  listTasks(p, l, {
    action: action.value,
    keyword: keyword.value.trim(),
    status: status.value,
  }),
);
const items = usePaged<DomainOrderItem>((p, l) =>
  listDomainOrderItems(p, l, {
    action: action.value,
    keyword: keyword.value.trim(),
    status: status.value,
  }),
);

/** 订单明细里只有花钱的四种操作 */
const PAID = new Set(['redeem', 'register', 'renew', 'transfer']);

function refilter() {
  (view.value === 'tasks' ? tasks : items).reset();
}

function pick(v: 'items' | 'tasks') {
  if (view.value === v) return;
  view.value = v;
  // 两张表的状态不是一套，换表时清掉；操作类型订单明细里没有的也清掉
  status.value = '';
  if (v === 'items' && !PAID.has(action.value)) action.value = '';
  refilter();
}

const failText = (k: DomainTask) =>
  k.status === 'failed' || k.status === 'suspended'
    ? FAIL_TEXT[k.fail_code]
      ? t(FAIL_TEXT[k.fail_code]!)
      : k.last_error
    : '';

// 页签缓存（console/tab-cache.ts）：这页不看地址；切回来悄悄重取正在看的那张表，筛选和页码不动
useTabPage(() => (view.value === 'tasks' ? tasks : items).refresh());

onMounted(() => tasks.load());
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('操作记录') }}</h1>
      <span class="sc-muted sc-small">{{ t('域名') }}</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="refilter">
        {{ t('刷新') }}
      </button>
    </header>

    <section
      v-loading="view === 'tasks' ? tasks.loading.value : items.loading.value"
      class="sc-card pg-card"
    >
      <div class="pg-tabs" role="tablist">
        <button
          :aria-selected="view === 'tasks'"
          :class="{ on: view === 'tasks' }"
          role="tab"
          type="button"
          @click="pick('tasks')"
        >
          {{ t('操作') }}
        </button>
        <button
          :aria-selected="view === 'items'"
          :class="{ on: view === 'items' }"
          role="tab"
          type="button"
          @click="pick('items')"
        >
          {{ t('订单明细') }}
        </button>
      </div>

      <div class="dm-bar">
        <input
          v-model="keyword"
          :aria-label="t('搜索')"
          class="dm-search"
          :placeholder="
            view === 'tasks'
              ? t('按域名搜索，回车确认')
              : t('按域名或订单号搜索')
          "
          @keyup.enter="refilter"
        />
        <select
          v-model="action"
          :aria-label="t('按操作筛选')"
          class="dm-select"
          @change="refilter"
        >
          <option value="">{{ t('全部操作') }}</option>
          <template v-for="(text, key) in TASK_ACTION" :key="key">
            <option
              v-if="view === 'tasks' || PAID.has(String(key))"
              :value="key"
            >
              {{ dt(text) }}
            </option>
          </template>
        </select>
        <select
          v-model="status"
          :aria-label="t('按状态筛选')"
          class="dm-select"
          @change="refilter"
        >
          <option value="">{{ t('全部状态') }}</option>
          <option
            v-for="(s, key) in view === 'tasks' ? TASK_STATUS : ITEM_STATUS"
            :key="key"
            :value="key"
          >
            {{ dt(s.text) }}
          </option>
        </select>
      </div>

      <!-- 操作 -->
      <template v-if="view === 'tasks'">
        <div v-if="tasks.rows.value.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards tk-table">
            <thead>
              <tr>
                <th>{{ dt('域名') }}</th>
                <th>{{ t('操作') }}</th>
                <th>{{ t('状态') }}</th>
                <th>{{ t('说明') }}</th>
                <th>{{ t('提交时间') }}</th>
                <th>{{ t('完成时间') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="k in tasks.rows.value" :key="k.id">
                <td class="c-main">
                  <RouterLink
                    v-if="k.domain_id"
                    class="dm-name"
                    :to="`/domain/list/${k.domain_id}`"
                  >
                    {{ domainText(k.name) }}
                  </RouterLink>
                  <b v-else class="dm-name">{{ domainText(k.name) }}</b>
                  <div class="sc-mono sc-muted sc-small">{{ k.task_no }}</div>
                </td>
                <td :data-label="t('操作')">
                  <span>{{ taskAction(k) }}</span>
                </td>
                <td class="c-state">
                  <span
                    class="sc-tag"
                    :class="`sc-tag--${taskStatus(k.status).kind}`"
                  >
                    {{ dt(taskStatus(k.status).text) }}
                  </span>
                </td>
                <td class="tk-note" :data-label="t('说明')">
                  <span>
                    {{
                      failText(k) ||
                      (k.order_no ? t('订单 {no}', { no: k.order_no }) : '—')
                    }}
                  </span>
                </td>
                <td :data-label="t('提交时间')">
                  <span>{{ fmtTime(k.created_at) }}</span>
                </td>
                <td :data-label="t('完成时间')">
                  <span>{{ fmtTime(k.finished_at) || '—' }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!tasks.loading.value" class="pg-empty">
          <template v-if="!status && !action && !keyword.trim()">
            <img alt="" :src="iconUrl('icons-promo-6')" />
            <p>{{ t('还没有操作记录') }}</p>
            <p class="sc-small">
              {{
                t(
                  '注册、续费、改 DNS、过户这些交给注册商办的事，进度和结果都记在这里。',
                )
              }}
            </p>
          </template>
          <template v-else>{{ t('这个筛选下没有记录。') }}</template>
        </div>
        <Pager
          v-model:page="tasks.page.value"
          :limit="tasks.limit"
          :total="tasks.total.value"
        />
      </template>

      <!-- 订单明细 -->
      <template v-else>
        <div v-if="items.rows.value.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards tk-table">
            <thead>
              <tr>
                <th>{{ dt('域名') }}</th>
                <th>{{ t('类型') }}</th>
                <th class="is-right">{{ t('实付') }}</th>
                <th>{{ t('状态') }}</th>
                <th>{{ t('说明') }}</th>
                <th>{{ t('订单号') }}</th>
                <th>{{ t('下单时间') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="it in items.rows.value" :key="it.id">
                <td class="c-main">
                  <RouterLink
                    v-if="it.domain_id && it.status === 'success'"
                    class="dm-name"
                    :to="`/domain/list/${it.domain_id}`"
                  >
                    {{ it.unicode_name || it.name }}
                  </RouterLink>
                  <b v-else class="dm-name">{{ it.unicode_name || it.name }}</b>
                </td>
                <td :data-label="t('类型')">
                  <span>
                    {{ dt(TASK_ACTION[it.action] || it.action) }}
                    <span class="sc-muted sc-small">
                      {{ t('{n} 年', { n: it.years }) }}
                    </span>
                  </span>
                </td>
                <td class="is-right pg-money" :data-label="t('实付')">
                  <span>¥{{ money(it.paid_amount || it.amount) }}</span>
                </td>
                <td class="c-state">
                  <span
                    class="sc-tag"
                    :class="`sc-tag--${itemStatus(it.status).kind}`"
                  >
                    {{ dt(itemStatus(it.status).text) }}
                  </span>
                </td>
                <td class="tk-note" :data-label="t('说明')">
                  <span v-if="it.status === 'refunded'">
                    {{
                      t('已退回余额 ¥{amount}', {
                        amount: money(it.refund_amount),
                      })
                    }}<template v-if="it.fail_reason"
                      >{{ t('，') }}{{ it.fail_reason }}</template
                    >
                  </span>
                  <span v-else>{{ it.fail_reason || '—' }}</span>
                </td>
                <td class="sc-mono" :data-label="t('订单号')">
                  <span>{{ it.order_no }}</span>
                </td>
                <td :data-label="t('下单时间')">
                  <span>{{ fmtTime(it.created_at) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!items.loading.value" class="pg-empty">
          <template v-if="!status && !action && !keyword.trim()">
            <img alt="" :src="iconUrl('icons-promo-3')" />
            <p>{{ t('还没有域名订单') }}</p>
            <p class="sc-small">
              {{ t('注册、续费、转入、赎回付款后，每个域名一行。') }}
            </p>
          </template>
          <template v-else>{{ t('这个筛选下没有记录。') }}</template>
        </div>
        <Pager
          v-model:page="items.page.value"
          :limit="items.limit"
          :total="items.total.value"
        />
      </template>
    </section>
  </div>
</template>

<style scoped>
.tk-table {
  min-width: 920px;
}

.tk-note {
  max-width: 320px;
  color: hsl(var(--muted-foreground));
}

@media (width <= 640px) {
  .tk-note {
    max-width: none;
  }
}
</style>

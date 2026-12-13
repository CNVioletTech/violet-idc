<script lang="ts" setup>
import type { MailOrderItem, MailTask } from '#/api/mail';

import { onMounted, ref } from 'vue';

import { listMailOrderItems, listMailTasks } from '#/api/mail';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtTime, TASK_STATUS, taskStatus } from '#/views/domain/parts/shared';

import {
  MAIL_ACTION,
  MAIL_ITEM_STATUS,
  mailItemStatus,
  PAID_ACTIONS,
  taskFailText,
} from './parts/shared';

import '#/views/domain/parts/domain.css';

/**
 * 企业邮箱的操作记录。两张表（和域名的操作记录同一种做法）：
 *  - 操作：每次交给服务商办的事（开通、续费、加用户、升级、换绑域名）和它的结果；
 *  - 订单明细：花了钱的那几种，按邮箱一行，能看到哪个成功、哪个失败退了多少。
 * 一张订单里个别邮箱失败只退那一个，所以要按邮箱看，订单管理里只有整张订单。
 */
const view = ref<'items' | 'tasks'>('tasks');
const status = ref('');
const action = ref('');
const keyword = ref('');

const tasks = usePaged<MailTask>((p, l) =>
  listMailTasks(p, l, {
    action: action.value,
    keyword: keyword.value.trim(),
    status: status.value,
  }),
);
const items = usePaged<MailOrderItem>((p, l) =>
  listMailOrderItems(p, l, {
    action: action.value,
    keyword: keyword.value.trim(),
    status: status.value,
  }),
);

function refilter() {
  (view.value === 'tasks' ? tasks : items).reset();
}

function pick(v: 'items' | 'tasks') {
  if (view.value === v) return;
  view.value = v;
  // 两张表的状态不是一套，换表时清掉；操作类型订单明细里没有的也清掉
  status.value = '';
  if (v === 'items' && !PAID_ACTIONS.includes(action.value)) action.value = '';
  refilter();
}

/** 订单行买的是什么：5 用户 · 1 年 / 加 5 个用户 / 升级到 Pro 版 */
function itemWhat(it: MailOrderItem) {
  if (it.action === 'add_users') return t('加 {n} 个用户', { n: it.add_users });
  if (it.action === 'upgrade')
    return it.target_edition_title
      ? t('升级到 {name}', { name: it.target_edition_title })
      : t('升级版本');
  return t('{users} 用户 · {years} 年', { users: it.users, years: it.years });
}

onMounted(() => tasks.load());
// 页签缓存（console/tab-cache.ts）：这一页不看地址；切回来悄悄重取正在看的那张表，筛选和页码不动
useTabPage(() => (view.value === 'tasks' ? tasks : items).refresh());
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('操作记录') }}</h1>
      <span class="sc-muted sc-small">{{ t('企业邮箱') }}</span>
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
          <template v-for="(text, key) in MAIL_ACTION" :key="key">
            <option
              v-if="view === 'tasks' || PAID_ACTIONS.includes(String(key))"
              :value="key"
            >
              {{ t(text) }}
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
            v-for="(s, key) in view === 'tasks'
              ? TASK_STATUS
              : MAIL_ITEM_STATUS"
            :key="key"
            :value="key"
          >
            {{ t(s.text) }}
          </option>
        </select>
      </div>

      <!-- 操作 -->
      <template v-if="view === 'tasks'">
        <div v-if="tasks.rows.value.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards mt-table">
            <thead>
              <tr>
                <th>{{ t('邮箱域名') }}</th>
                <th>{{ t('操作') }}</th>
                <th>{{ t('状态') }}</th>
                <th>{{ t('说明') }}</th>
                <th>{{ t('提交时间') }}</th>
                <th>{{ t('完成时间') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in tasks.rows.value" :key="row.id">
                <td class="c-main">
                  <RouterLink
                    v-if="row.mailbox_id"
                    class="dm-name"
                    :to="`/mail/list/${row.mailbox_id}`"
                  >
                    {{ row.domain || t('未绑定域名') }}
                  </RouterLink>
                  <b v-else class="dm-name">{{ row.domain || '—' }}</b>
                  <div class="sc-mono sc-muted sc-small">{{ row.task_no }}</div>
                </td>
                <td :data-label="t('操作')">
                  {{
                    t(row.action_label || MAIL_ACTION[row.action] || '') ||
                    row.action
                  }}
                </td>
                <td class="c-state">
                  <span
                    class="sc-tag"
                    :class="`sc-tag--${taskStatus(row.status).kind}`"
                  >
                    {{ t(taskStatus(row.status).text) }}
                  </span>
                </td>
                <td class="mt-note" :data-label="t('说明')">
                  {{
                    taskFailText(row) ||
                    (row.order_no ? t('订单 {no}', { no: row.order_no }) : '—')
                  }}
                </td>
                <td :data-label="t('提交时间')">
                  {{ fmtTime(row.created_at) }}
                </td>
                <td :data-label="t('完成时间')">
                  {{ fmtTime(row.finished_at) || '—' }}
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
                  '开通、续费、加用户、升级、换绑域名这些交给服务商办的事，进度和结果都记在这里。',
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
          <table class="sc-table sc-cards mt-table">
            <thead>
              <tr>
                <th>{{ t('邮箱域名') }}</th>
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
                    v-if="it.mailbox_id"
                    class="dm-name"
                    :to="`/mail/list/${it.mailbox_id}`"
                  >
                    {{ it.unicode_domain || it.domain || t('未绑定域名') }}
                  </RouterLink>
                  <b v-else class="dm-name">
                    {{ it.unicode_domain || it.domain || t('未绑定域名') }}
                  </b>
                  <div class="sc-muted sc-small">{{ it.edition_title }}</div>
                </td>
                <td :data-label="t('类型')">
                  {{
                    t(it.action_label || MAIL_ACTION[it.action] || '') ||
                    it.action
                  }}
                  <div class="sc-muted sc-small">{{ itemWhat(it) }}</div>
                </td>
                <td class="is-right pg-money" :data-label="t('实付')">
                  ¥{{ money(it.paid_amount || it.amount) }}
                </td>
                <td class="c-state">
                  <span
                    class="sc-tag"
                    :class="`sc-tag--${mailItemStatus(it.status).kind}`"
                  >
                    {{ t(mailItemStatus(it.status).text) }}
                  </span>
                </td>
                <td class="mt-note" :data-label="t('说明')">
                  <template v-if="it.status === 'refunded'">
                    {{
                      t('已退回余额 ¥{amount}', {
                        amount: money(it.refund_amount),
                      })
                    }}<template v-if="it.fail_reason"
                      >{{ t('，') }}{{ it.fail_reason }}</template
                    >
                  </template>
                  <template v-else-if="it.status === 'awaiting_domain'">
                    <RouterLink
                      v-if="it.mailbox_id"
                      class="sc-link"
                      :to="`/mail/list/${it.mailbox_id}`"
                    >
                      {{ t('去绑定域名') }}
                    </RouterLink>
                    <template v-else>{{ t('绑定域名后开通') }}</template>
                  </template>
                  <template v-else>{{ it.fail_reason || '—' }}</template>
                </td>
                <td class="sc-mono" :data-label="t('订单号')">
                  {{ it.order_no }}
                </td>
                <td :data-label="t('下单时间')">
                  {{ fmtTime(it.created_at) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!items.loading.value" class="pg-empty">
          <template v-if="!status && !action && !keyword.trim()">
            <img alt="" :src="iconUrl('icons-promo-3')" />
            <p>{{ t('还没有邮箱订单') }}</p>
            <p class="sc-small">
              {{ t('开通、续费、加用户、升级付款后，每个邮箱一行。') }}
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
.mt-table {
  min-width: 920px;
}

.mt-note {
  max-width: 320px;
  color: hsl(var(--muted-foreground));
}

@media (width <= 640px) {
  .mt-note {
    max-width: none;
  }
}
</style>

<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { AdminMailOrderItem, AdminMailTask } from '#/api/mail-admin';

import { onMounted, reactive, ref } from 'vue';
import { useRoute } from 'vue-router';

import {
  ElButton,
  ElInput,
  ElMessage,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSpace,
  ElTag,
} from 'element-plus';

import {
  art,
  KitCard,
  KitPage,
  KitProTable,
  KitStatusTabs,
  t,
} from '#/admin/kit';
import {
  cancelMailTask,
  listAdminMailOrderItems,
  listAdminMailTasks,
  retryMailTask,
} from '#/api/mail-admin';

import {
  money,
  shortTime,
  tabsOf,
  TASK_STATUS,
  taskStatus,
} from '../domain/shared';
import {
  MAIL_ACTION,
  MAIL_ITEM_STATUS,
  mailAction,
  mailFailText,
  mailItemStatus,
  PAID_ACTIONS,
} from './shared';

/**
 * 企业邮箱的订单与上游任务（和域名那一页同一种做法）。
 *
 * 开通、续费、加用户、升级各建一个上游任务提交给服务商：成功的生效，失败的自动退回余额。
 * 两种情况不退：平台在服务商那边的余额不够（或者服务商长时间没结果），任务「挂起」等人处理——
 * 给服务商充值后在这里点「重试」，或者确认办不了就「取消并退款」；
 * 还有服务商说域名不能用时，邮箱退回「待绑定域名」，由客户换一个域名，不用这边处理。
 *
 * 两张表：上游任务（要处理的在这里），订单行（按邮箱看钱：实付、退了多少）。
 */
defineOptions({ name: 'AdminMailOrders' });

const route = useRoute();
const view = ref<'items' | 'tasks'>('tasks');
const tableRef = ref<InstanceType<typeof KitProTable>>();
const where = reactive({
  action: '',
  keyword: String(route.query.keyword ?? ''),
  status: String(route.query.status ?? ''),
  tenant_id: '',
});
/** 挂起的任务有几个：页面顶上的提醒 */
const suspended = ref(0);

const taskColumns: Columns = [
  { label: t('域名 / 任务号'), minWidth: 172, slot: 'name' },
  { label: t('客户'), minWidth: 124, slot: 'tenant' },
  { label: t('操作类型'), slot: 'act', width: 92 },
  { label: t('状态'), slot: 'status', width: 86 },
  { label: t('失败原因'), minWidth: 180, slot: 'error' },
  { label: t('上游任务号 / 订单号'), minWidth: 172, slot: 'upstream' },
  { label: t('创建 / 完成'), slot: 'time', width: 150 },
  { align: 'right', label: t('操作'), slot: 'action', width: 160 },
];

const itemColumns: Columns = [
  { label: t('邮箱域名'), minWidth: 170, slot: 'name' },
  { label: t('客户'), minWidth: 130, slot: 'tenant' },
  { label: t('类型'), minWidth: 130, slot: 'act' },
  { align: 'right', label: t('实付'), minWidth: 110, slot: 'amount' },
  { label: t('状态'), slot: 'status', width: 110 },
  { label: t('退款'), minWidth: 180, slot: 'refund' },
  { label: t('订单号'), minWidth: 180, prop: 'order_no' },
  { label: t('下单时间'), slot: 'time', width: 150 },
];

const taskSource: DatasourceFunction = ({ limit, page }) =>
  listAdminMailTasks({ ...where, limit, page });
const itemSource: DatasourceFunction = ({ limit, page }) =>
  listAdminMailOrderItems({ ...where, limit, page });

const reload = () => tableRef.value?.reload({ page: 1 });

async function countSuspended() {
  try {
    const d = await listAdminMailTasks({
      limit: 1,
      page: 1,
      status: 'suspended',
    });
    suspended.value = d.count;
  } catch {
    suspended.value = 0;
  }
}

function pick(v: 'items' | 'tasks') {
  if (view.value === v) return;
  view.value = v;
  // 两张表的状态不是一套，换表时清掉
  where.status = '';
  if (v === 'items' && !PAID_ACTIONS.includes(where.action)) where.action = '';
}

function showSuspended() {
  view.value = 'tasks';
  where.status = 'suspended';
  reload();
}

function reset() {
  Object.assign(where, { action: '', keyword: '', tenant_id: '' });
  reload();
}

/** 任务是哪个邮箱的：没绑定域名的说清楚 */
const taskName = (row: AdminMailTask) => row.domain || t('未绑定域名');

/** 订单行买的是什么 */
function itemWhat(row: AdminMailOrderItem) {
  if (row.action === 'add_users')
    return t('加 {v1} 个用户', { v1: row.add_users });
  if (row.action === 'upgrade')
    return t('升级到 {v1}', { v1: row.target_edition_title ?? '' });
  return t('{v1} 用户 · {v2} 年', { v1: row.users, v2: row.years });
}

/* ---------- 重试、取消并退款 ---------- */
const acting = ref(0);

async function retry(row: AdminMailTask) {
  const funds = row.fail_code === 'insufficient_funds';
  try {
    await ElMessageBox.confirm(
      funds
        ? t(
            '重试 {v1} 的「{v2}」？会重新提交给服务商。请先确认已经给服务商账户充值，否则还会挂起。',
            { v1: taskName(row), v2: mailAction(row.action) },
          )
        : t('重试 {v1} 的「{v2}」？会接着向服务商查这次任务的结果。', {
            v1: taskName(row),
            v2: mailAction(row.action),
          }),
      t('重试任务'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('重试'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  acting.value = row.id;
  try {
    await retryMailTask(row.id);
    ElMessage.success(t('已重新提交，稍后刷新看结果'));
    await Promise.all([tableRef.value?.reload(), countSuspended()]);
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  } finally {
    acting.value = 0;
  }
}

async function cancel(row: AdminMailTask) {
  let reason: string;
  try {
    const r = await ElMessageBox.prompt(
      t(
        '放弃 {v1} 的「{v2}」并把钱退回客户余额？取消后不能恢复，客户要重新下单。',
        { v1: taskName(row), v2: mailAction(row.action) },
      ),
      t('取消并退款'),
      {
        cancelButtonText: t('不取消'),
        confirmButtonText: t('取消并退款'),
        inputPlaceholder: t('原因，如 上游确认未开通'),
        inputValidator: (v: string) => !!v?.trim() || t('请写明取消的原因'),
        type: 'warning',
      },
    );
    reason = String(r.value ?? '').trim();
  } catch {
    return;
  }
  acting.value = row.id;
  try {
    await cancelMailTask(row.id, reason);
    ElMessage.success(t('已取消，钱已退回客户余额'));
    await Promise.all([tableRef.value?.reload(), countSuspended()]);
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  } finally {
    acting.value = 0;
  }
}

onMounted(countSuspended);
</script>

<template>
  <KitPage>
    <!-- 有挂起的任务：最要紧的事，放在最上面 -->
    <div v-if="suspended > 0" class="mo-alert">
      <img alt="" :src="art('icons-promo-4')" />
      <div>
        <b>{{ t('有 {v1} 个任务挂起，等你处理', { v1: suspended }) }}</b>
        <p>
          {{
            t(
              '多半是平台在邮箱服务商那边的余额不够。客户的钱已经收了、没有退，给服务商充值后点「重试」；确认办不了就「取消并退款」。',
            )
          }}
        </p>
      </div>
      <ElButton type="primary" @click="showSuspended">
        {{ t('只看挂起的') }}
      </ElButton>
    </div>

    <KitCard :body-style="{ padding: 0 }">
      <div class="pg-tabs mo-views" role="tablist">
        <button
          :aria-selected="view === 'tasks'"
          :class="{ on: view === 'tasks' }"
          role="tab"
          type="button"
          @click="pick('tasks')"
        >
          {{ t('上游任务') }}
        </button>
        <button
          :aria-selected="view === 'items'"
          :class="{ on: view === 'items' }"
          role="tab"
          type="button"
          @click="pick('items')"
        >
          {{ t('订单行') }}
        </button>
      </div>

      <!-- 上游任务 -->
      <KitProTable
        v-if="view === 'tasks'"
        key="tasks"
        ref="tableRef"
        :columns="taskColumns"
        :datasource="taskSource"
        row-key="id"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.status"
            empty-value=""
            :numeric="false"
            :options="tabsOf(TASK_STATUS)"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="mo-kw"
              clearable
              :placeholder="t('域名 / 任务号 / 上游任务号')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="mo-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.action"
              class="mo-sel"
              clearable
              :placeholder="t('全部操作类型')"
              @change="reload"
            >
              <ElOption
                v-for="(text, key) in MAIL_ACTION"
                :key="key"
                :label="t(text)"
                :value="key"
              />
            </ElSelect>
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
            <ElButton @click="reset">{{ t('重置') }}</ElButton>
          </ElSpace>
        </template>

        <template #name="{ row }">
          <b class="mo-name">{{ taskName(row) }}</b>
          <div class="mo-sub num-cell">{{ row.task_no }}</div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="mo-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
        </template>
        <template #act="{ row }">
          {{ mailAction(row.action, row.action_label) }}
        </template>
        <template #status="{ row }">
          <ElTag size="small" :type="taskStatus(row.status).type">
            {{ t(taskStatus(row.status).text) }}
          </ElTag>
        </template>
        <template #error="{ row }">
          <template v-if="row.fail_code || row.last_error">
            <span :class="{ 'mo-bad': row.status === 'suspended' }">
              {{ mailFailText(row.fail_code) }}
            </span>
            <div class="mo-sub">{{ row.last_error }}</div>
          </template>
          <span v-else class="mo-none">—</span>
        </template>
        <template #upstream="{ row }">
          <span class="num-cell">{{ row.upstream_task_id || '—' }}</span>
          <span v-if="row.submit_seq > 1" class="mo-sub">
            {{ t('第 {v1} 次提交', { v1: row.submit_seq }) }}
          </span>
          <div v-if="row.order_no" class="mo-sub num-cell">
            {{ row.order_no }}
          </div>
        </template>
        <template #time="{ row }">
          {{ shortTime(row.created_at) }}
          <div class="mo-sub">
            {{ shortTime(row.finished_at) || t('未完成') }}
          </div>
        </template>
        <template #action="{ row }">
          <ElButton
            v-if="row.retryable"
            :loading="acting === row.id"
            size="small"
            type="primary"
            @click="retry(row)"
          >
            {{ t('重试') }}
          </ElButton>
          <ElButton
            v-if="row.cancellable"
            :disabled="acting === row.id"
            link
            type="danger"
            @click="cancel(row)"
          >
            {{ t('取消并退款') }}
          </ElButton>
          <span v-if="!row.retryable && !row.cancellable" class="mo-none">
            —
          </span>
        </template>
      </KitProTable>

      <!-- 订单行 -->
      <KitProTable
        v-else
        key="items"
        ref="tableRef"
        :columns="itemColumns"
        :datasource="itemSource"
        row-key="id"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.status"
            empty-value=""
            :numeric="false"
            :options="tabsOf(MAIL_ITEM_STATUS)"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="mo-kw"
              clearable
              :placeholder="t('域名 / 订单号')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="mo-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.action"
              class="mo-sel"
              clearable
              :placeholder="t('全部类型')"
              @change="reload"
            >
              <ElOption
                v-for="key in PAID_ACTIONS"
                :key="key"
                :label="mailAction(key)"
                :value="key"
              />
            </ElSelect>
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
            <ElButton @click="reset">{{ t('重置') }}</ElButton>
          </ElSpace>
        </template>

        <template #name="{ row }">
          <b class="mo-name">
            {{ row.unicode_domain || row.domain || t('未绑定域名') }}
          </b>
          <div class="mo-sub">{{ row.edition_title }} · {{ row.provider }}</div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="mo-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
        </template>
        <template #act="{ row }">
          {{ mailAction(row.action, row.action_label) }}
          <div class="mo-sub">{{ itemWhat(row) }}</div>
        </template>
        <template #amount="{ row }">
          <span class="num-cell num-cell-key"
            >¥{{ money(row.paid_amount) }}</span
          >
          <div
            v-if="Number(row.amount) !== Number(row.paid_amount)"
            class="mo-sub num-cell"
          >
            {{ t('原价 ¥{v1}', { v1: money(row.amount) }) }}
          </div>
        </template>
        <template #status="{ row }">
          <ElTag size="small" :type="mailItemStatus(row.status).type">
            {{ t(mailItemStatus(row.status).text) }}
          </ElTag>
        </template>
        <template #refund="{ row }">
          <template v-if="Number(row.refund_amount) > 0">
            <span class="num-cell">
              {{ t('已退 ¥{v1}', { v1: money(row.refund_amount) }) }}
            </span>
            <div class="mo-sub">{{ row.fail_reason || row.refund_no }}</div>
          </template>
          <span v-else-if="row.fail_reason" class="mo-bad">
            {{ row.fail_reason }}
          </span>
          <span v-else class="mo-none">—</span>
        </template>
        <template #time="{ row }">{{ shortTime(row.created_at) }}</template>
      </KitProTable>
    </KitCard>
  </KitPage>
</template>

<style scoped>
.mo-alert {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 12px 16px;
  margin-bottom: 12px;
  background: var(--k-warn-soft, #fdf1e3);
  border: 1px solid #f3cfa2;
  border-radius: 8px;
}

.mo-alert img {
  flex: none;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.mo-alert > div {
  flex: 1;
  min-width: 0;
}

.mo-alert b {
  font-size: 15px;
  font-weight: 600;
  color: #8a3f06;
}

.mo-alert p {
  font-size: 13px;
  color: #8a3f06;
}

.mo-views {
  padding-top: 6px;
  border-bottom: 1px solid var(--k-line, hsl(var(--border)));
}

.mo-kw {
  width: 240px;
}

.mo-id {
  width: 110px;
}

.mo-sel {
  width: 160px;
}

.mo-name {
  font-weight: 600;
  word-break: break-all;
}

.mo-link {
  color: var(--el-color-primary);
}

.mo-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.mo-bad {
  color: var(--k-bad, #c62f2f);
}

.mo-none {
  color: var(--k-ink-3, #6a7181);
}

@media (width <= 640px) {
  .mo-alert {
    flex-wrap: wrap;
  }
}
</style>

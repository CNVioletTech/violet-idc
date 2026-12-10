<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { AdminTask } from '#/api/domain-admin';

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
  cancelTask,
  listAdminOrderItems,
  listAdminTasks,
  retryTask,
} from '#/api/domain-admin';
import { domainText } from '#/utils/idn';

import {
  ACTION_TEXT,
  actionText,
  failText,
  ITEM_STATUS,
  itemStatus,
  money,
  shortTime,
  tabsOf,
  TASK_STATUS,
  taskStatus,
} from './shared';

/**
 * 域名订单与上游任务。
 *
 * 一张订单里每个域名各建一个上游任务，逐个提交注册商：成功的生效，失败的自动退回余额。
 * 只有一种情况不退：平台在注册商那边的余额不够（或者注册商长时间没结果），任务「挂起」等人处理——
 * 给注册商充值后在这里点「重试」，或者确认办不了就「取消并退款」。
 *
 * 两张表：上游任务（要处理的在这里），订单行（按域名看钱：实付、退了多少）。
 */
defineOptions({ name: 'AdminDomainOrders' });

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

// 列宽加起来不超过 1440 屏上的可用宽度（约 1130）：订单号收在上游任务号下面
const taskColumns: Columns = [
  { label: t('域名 / 任务号'), minWidth: 172, slot: 'name' },
  { label: t('客户'), minWidth: 124, slot: 'tenant' },
  { label: t('操作类型'), slot: 'act', width: 86 },
  { label: t('状态'), slot: 'status', width: 86 },
  { label: t('失败原因'), minWidth: 180, slot: 'error' },
  { label: t('上游任务号 / 订单号'), minWidth: 172, slot: 'upstream' },
  { label: t('创建 / 完成'), slot: 'time', width: 150 },
  { align: 'right', label: t('操作'), slot: 'action', width: 160 },
];

const itemColumns: Columns = [
  { label: t('域名'), minWidth: 180, slot: 'name' },
  { label: t('客户'), minWidth: 130, slot: 'tenant' },
  { label: t('类型'), slot: 'act', width: 110 },
  { align: 'right', label: t('实付'), minWidth: 110, slot: 'amount' },
  { label: t('状态'), slot: 'status', width: 110 },
  { label: t('退款'), minWidth: 190, slot: 'refund' },
  { label: t('订单号'), minWidth: 180, prop: 'order_no' },
  { label: t('下单时间'), slot: 'time', width: 150 },
];

const taskSource: DatasourceFunction = ({ limit, page }) =>
  listAdminTasks({ ...where, limit, page });
const itemSource: DatasourceFunction = ({ limit, page }) =>
  listAdminOrderItems({ ...where, limit, page });

const reload = () => tableRef.value?.reload({ page: 1 });

async function countSuspended() {
  try {
    const d = await listAdminTasks({ limit: 1, page: 1, status: 'suspended' });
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
  if (
    v === 'items' &&
    !['redeem', 'register', 'renew', 'transfer'].includes(where.action)
  )
    where.action = '';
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

/* ---------- 重试、取消并退款 ---------- */
const acting = ref(0);

async function retry(row: AdminTask) {
  const funds = row.fail_code === 'insufficient_funds';
  try {
    await ElMessageBox.confirm(
      funds
        ? t(
            '重试 {v1} 的「{v2}」？会重新提交给注册商。请先确认已经给注册商账户充值，否则还会挂起。',
            { v1: row.name, v2: actionText(row.action) },
          )
        : t('重试 {v1} 的「{v2}」？会接着向注册商查这次任务的结果。', {
            v1: row.name,
            v2: actionText(row.action),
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
    await retryTask(row.id);
    ElMessage.success(t('已重新提交，稍后刷新看结果'));
    await Promise.all([tableRef.value?.reload(), countSuspended()]);
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  } finally {
    acting.value = 0;
  }
}

async function cancel(row: AdminTask) {
  let reason: string;
  try {
    const r = await ElMessageBox.prompt(
      t(
        '放弃 {v1} 的「{v2}」并把钱退回客户余额？取消后不能恢复，客户要重新下单。',
        { v1: row.name, v2: actionText(row.action) },
      ),
      t('取消并退款'),
      {
        cancelButtonText: t('不取消'),
        confirmButtonText: t('取消并退款'),
        inputPlaceholder: t('原因，如 上游确认未注册'),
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
    await cancelTask(row.id, reason);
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
    <div v-if="suspended > 0" class="do-alert">
      <img alt="" :src="art('icons-promo-4')" />
      <div>
        <b>{{ t('有 {v1} 个任务挂起，等你处理', { v1: suspended }) }}</b>
        <p>
          {{
            t(
              '多半是平台在注册商那边的余额不够。客户的钱已经收了、没有退，给注册商充值后点「重试」；确认办不了就「取消并退款」。',
            )
          }}
        </p>
      </div>
      <ElButton type="primary" @click="showSuspended">
        {{ t('只看挂起的') }}
      </ElButton>
    </div>

    <KitCard :body-style="{ padding: 0 }">
      <div class="pg-tabs do-views" role="tablist">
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
              class="do-kw"
              clearable
              :placeholder="t('域名 / 任务号 / 上游任务号')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="do-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.action"
              class="do-sel"
              clearable
              :placeholder="t('全部操作类型')"
              @change="reload"
            >
              <ElOption
                v-for="(text, key) in ACTION_TEXT"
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
          <!-- 任务只带 punycode 的 name，和「订单行」页签一样显示成中文 -->
          <b class="do-name">{{ domainText(row.name) }}</b>
          <div class="do-sub num-cell">{{ row.task_no }}</div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="do-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
        </template>
        <template #act="{ row }">
          {{ row.action_label || actionText(row.action) }}
        </template>
        <template #status="{ row }">
          <ElTag size="small" :type="taskStatus(row.status).type">
            {{ t(taskStatus(row.status).text) }}
          </ElTag>
        </template>
        <template #error="{ row }">
          <template v-if="row.fail_code || row.last_error">
            <span :class="{ 'do-bad': row.status === 'suspended' }">
              {{ failText(row.fail_code) }}
            </span>
            <div class="do-sub">{{ row.last_error }}</div>
          </template>
          <span v-else class="do-none">—</span>
        </template>
        <template #upstream="{ row }">
          <span class="num-cell">{{ row.upstream_task_id || '—' }}</span>
          <span v-if="row.submit_seq > 1" class="do-sub">
            {{ t('第 {v1} 次提交', { v1: row.submit_seq }) }}
          </span>
          <div v-if="row.order_no" class="do-sub num-cell">
            {{ row.order_no }}
          </div>
        </template>
        <template #time="{ row }">
          {{ shortTime(row.created_at) }}
          <div class="do-sub">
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
          <span v-if="!row.retryable && !row.cancellable" class="do-none">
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
            :options="tabsOf(ITEM_STATUS)"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="do-kw"
              clearable
              :placeholder="t('域名 / 订单号')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="do-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.action"
              class="do-sel"
              clearable
              :placeholder="t('全部类型')"
              @change="reload"
            >
              <ElOption
                v-for="key in ['register', 'renew', 'transfer', 'redeem']"
                :key="key"
                :label="actionText(key)"
                :value="key"
              />
            </ElSelect>
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
            <ElButton @click="reset">{{ t('重置') }}</ElButton>
          </ElSpace>
        </template>

        <template #name="{ row }">
          <b class="do-name">{{ row.unicode_name || row.name }}</b>
          <div class="do-sub">{{ row.registrar }}</div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="do-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
        </template>
        <template #act="{ row }">
          {{ actionText(row.action) }}
          <span class="do-sub">{{ t('{v1} 年', { v1: row.years }) }}</span>
        </template>
        <template #amount="{ row }">
          <span class="num-cell num-cell-key"
            >¥{{ money(row.paid_amount) }}</span
          >
          <div
            v-if="Number(row.amount) !== Number(row.paid_amount)"
            class="do-sub num-cell"
          >
            {{ t('原价 ¥{v1}', { v1: money(row.amount) }) }}
          </div>
        </template>
        <template #status="{ row }">
          <ElTag size="small" :type="itemStatus(row.status).type">
            {{ t(itemStatus(row.status).text) }}
          </ElTag>
        </template>
        <template #refund="{ row }">
          <template v-if="Number(row.refund_amount) > 0">
            <span class="num-cell">
              {{ t('已退 ¥{v1}', { v1: money(row.refund_amount) }) }}
            </span>
            <div class="do-sub">{{ row.fail_reason || row.refund_no }}</div>
          </template>
          <span v-else-if="row.fail_reason" class="do-bad">
            {{ row.fail_reason }}
          </span>
          <span v-else class="do-none">—</span>
        </template>
        <template #time="{ row }">{{ shortTime(row.created_at) }}</template>
      </KitProTable>
    </KitCard>
  </KitPage>
</template>

<style scoped>
.do-alert {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 12px 16px;
  margin-bottom: 12px;
  background: var(--k-warn-soft, #fdf1e3);
  border: 1px solid #f3cfa2;
  border-radius: 8px;
}

.do-alert img {
  flex: none;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.do-alert > div {
  flex: 1;
  min-width: 0;
}

.do-alert b {
  font-size: 15px;
  font-weight: 600;
  color: #8a3f06;
}

.do-alert p {
  font-size: 13px;
  color: #8a3f06;
}

.do-views {
  padding-top: 6px;
  border-bottom: 1px solid var(--k-line, hsl(var(--border)));
}

.do-kw {
  width: 240px;
}

.do-id {
  width: 110px;
}

.do-sel {
  width: 160px;
}

.do-name {
  font-weight: 600;
  word-break: break-all;
}

.do-link {
  color: var(--el-color-primary);
}

.do-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.do-bad {
  color: var(--k-bad, #c62f2f);
}

.do-none {
  color: var(--k-ink-3, #6a7181);
}

@media (width <= 640px) {
  .do-alert {
    flex-wrap: wrap;
  }
}
</style>

<script lang="ts" setup>
/**
 * 对账（财务 › 账务 › 对账）：把 make reconcile（docs/finance_reconcile.sql）的 5 项检查做成页面。
 * 发起一轮 → 后台异步跑（同一时刻只会有一轮）→ 看每项各有多少条不一致、点开看差异明细。
 * 只读：整轮在只读事务里跑，只把问题列出来，不修数据、不冲正——页面上不放修复类按钮。
 * 每项的标题和说明用后端给的白话（title / description）；表名、判定规则这些在 technical 里，默认折叠。
 * name 是脚本里的检查名，只在技术细节里出现，不当标题。
 * 接口见 smart 仓库 docs/finance-frontend-api.md 第 5 节。
 */
import type {
  ReconcileCheck,
  ReconcileDiff,
  ReconcileRun,
} from '#/api/admin-finance';

import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElDrawer,
  ElPagination,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { hasPermission, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import { PageLink } from '#/admin/page-link';
import {
  getReconcileRun,
  listReconcileDiffs,
  listReconcileRuns,
  startReconcile,
} from '#/api/admin-finance';

defineOptions({ name: 'AdminReconcile' });

const route = useRoute();
const router = useRouter();

const can = {
  detail: hasPermission('admin:reconcile:runs::get'),
  diffs: hasPermission('admin:reconcile:runs::diffs:get'),
  start: hasPermission('admin:reconcile:runs:post'),
};

const RUN_STATUS: Record<
  string,
  { text: string; type: 'danger' | 'primary' | 'success' }
> = {
  failed: { text: '失败', type: 'danger' },
  running: { text: '运行中', type: 'primary' },
  succeeded: { text: '完成', type: 'success' },
};
/** 检查 3、5 应恒为 0：命中说明有新写入违反了记账口径（1、2、4 可能有历史存量） */
const MUST_BE_ZERO = new Set([3, 5]);

/** 白话标题（后端的 title）；老版本后端没有时退回检查名 */
const checkTitle = (c: ReconcileCheck) => c.title || c.name;

/** 哪几项展开了技术细节（表名、判定规则这些，默认折叠） */
const techOpen = reactive<Record<number, boolean>>({});

const current = ref<null | ReconcileRun>(null);
const history = ref<ReconcileRun[]>([]);
const historyCount = ref(0);
const historyPage = ref(1);
const starting = ref(false);
const loading = ref(false);
let timer: ReturnType<typeof setTimeout> | undefined;

async function loadHistory() {
  try {
    const d = await listReconcileRuns({ limit: 10, page: historyPage.value });
    history.value = d.list;
    historyCount.value = d.count;
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  }
}

/*
 * 运行中的一轮定时取进度（前端复查建议 1）：
 * - 有「对账-详情」权限按 id 取；没有就定时刷新历史列表、从里面找这一轮（历史每一项的结构和详情一样），
 *   不去请求会回无权限的详情接口；
 * - 连续失败 MAX_FAILS 次就停下，提示并给「再试」，不无限重试（断网、权限被收回）；
 * - 页面卸载后不再排下一次（卸载那一刻在途的请求回来也不排）。
 */
const MAX_FAILS = 5;
const POLL_MS = can.detail ? 1500 : 3000;
let disposed = false;
let fails = 0;
/** 连续取不到进度、已停止自动刷新 */
const pollStopped = ref(false);

async function fetchRun(id: number): Promise<ReconcileRun | undefined> {
  if (can.detail) return getReconcileRun(id);
  const d = await listReconcileRuns({ limit: 10, page: 1 });
  if (historyPage.value === 1) {
    history.value = d.list;
    historyCount.value = d.count;
  }
  return d.list.find((r) => r.id === id);
}

function poll(id: number) {
  if (timer) clearTimeout(timer);
  if (disposed) return;
  pollStopped.value = false;
  timer = setTimeout(async () => {
    try {
      const r = await fetchRun(id);
      if (disposed) return;
      fails = 0;
      // 历史第一页里找不到（被更新的几轮挤出去了）：不再跟这一轮
      if (!r) return;
      if (current.value?.id === id) current.value = r;
      if (r.status === 'running') poll(id);
      else loadHistory();
    } catch {
      if (disposed) return;
      fails += 1;
      if (fails < MAX_FAILS) {
        poll(id);
        return;
      }
      pollStopped.value = true;
      KitMessage.warning(
        t('连续 {v1} 次没取到这一轮的进度，已停止自动刷新', { v1: MAX_FAILS }),
      );
    }
  }, POLL_MS);
}

function retryPoll() {
  if (!current.value) return;
  fails = 0;
  poll(current.value.id);
}

async function show(run: ReconcileRun) {
  current.value = run;
  router.replace({ query: { ...route.query, run: String(run.id) } });
  if (can.detail) {
    loading.value = true;
    try {
      current.value = await getReconcileRun(run.id);
    } catch {
      /* 用列表里那一行 */
    } finally {
      loading.value = false;
    }
  }
  if (current.value?.status === 'running') poll(run.id);
}

async function start() {
  starting.value = true;
  try {
    const r = await startReconcile();
    if (r.already_running)
      KitMessage.warning(t('已有一次对账在运行，下面显示的就是它'));
    else KitMessage.success(t('已发起对账'));
    current.value = r;
    router.replace({ query: { ...route.query, run: String(r.id) } });
    poll(r.id);
    loadHistory();
  } catch (error: any) {
    KitMessage.error(error?.message || t('发起对账失败'));
  } finally {
    starting.value = false;
  }
}

const runText = (r: ReconcileRun) =>
  r.status === 'running'
    ? t('运行中…（开始于 {v1}）', { v1: r.started_at })
    : t('{v1} 发起，用时 {v2} 秒', {
        v1: r.started_at,
        v2: (r.duration_ms / 1000).toFixed(1),
      });

/* ---------- 差异明细 ---------- */
const diffOpen = ref(false);
const diffLoading = ref(false);
const diffCheck = ref<null | ReconcileCheck>(null);
const diffs = reactive({
  count: 0,
  list: [] as ReconcileDiff[],
  page: 1,
  truncated: false,
  violations: 0,
});

/** 每项检查明细里显示哪些字段（对接说明 5.4 的表） */
const DIFF_FIELDS: Record<number, [string, string][]> = {
  1: [
    ['account_id', '资产账户'],
    ['transaction_id', '流水 ID'],
    ['type', '类型'],
    ['prev_transaction_id', '上一条流水'],
    ['prev_balance_after', '上一条变动后余额'],
    ['balance_before', '本条变动前余额'],
    ['gap', '差额'],
    ['created_at', '时间'],
  ],
  2: [
    ['account_id', '资产账户'],
    ['tenant_id', '客户'],
    ['account_name', '账户'],
    ['balance', '账户余额'],
    ['last_balance_after', '最后一条流水的余额'],
    ['diff', '差额'],
    ['last_transaction_id', '最后一条流水'],
    ['last_transaction_at', '最后流水时间'],
  ],
  3: [
    ['transaction_id', '流水 ID'],
    ['account_id', '资产账户'],
    ['type', '类型'],
    ['amount', '金额'],
    ['balance_before', '变动前'],
    ['balance_after', '变动后'],
    ['related_type', '关联'],
    ['description', '说明'],
    ['created_at', '时间'],
  ],
  4: [
    ['payment_no', '支付单号'],
    ['tenant_id', '客户'],
    ['type', '用途'],
    ['amount', '金额'],
    ['payment_method', '渠道'],
    ['related_type', '关联'],
    ['paid_at', '支付时间'],
  ],
  5: [
    ['record_id', '交易流水 ID'],
    ['tenant_id', '客户'],
    ['type', '类型'],
    ['amount', '金额'],
    ['payment_id', '支付单'],
    ['related_type', '关联'],
    ['description', '说明'],
    ['created_at', '时间'],
  ],
};

const diffColumns = computed(() => DIFF_FIELDS[diffCheck.value?.no ?? 0] ?? []);
/** 说明一列给宽一点，时间一列放得下一整行，其余按表头长短，表头不截断 */
function diffWidth(k: string, label: string) {
  if (k === 'description') return 240;
  if (k.endsWith('_at')) return 160;
  const text = [...t(label)];
  return Math.max(
    100,
    text.reduce((n, c) => n + (c.codePointAt(0)! > 255 ? 14 : 8), 32),
  );
}

async function loadDiffs() {
  if (!current.value || !diffCheck.value) return;
  diffLoading.value = true;
  try {
    const d = await listReconcileDiffs(current.value.id, {
      check: diffCheck.value.no,
      limit: 50,
      page: diffs.page,
    });
    Object.assign(diffs, d);
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    diffLoading.value = false;
  }
}

function openDiffs(c: ReconcileCheck) {
  diffCheck.value = c;
  diffs.page = 1;
  diffs.list = [];
  diffOpen.value = true;
  loadDiffs();
}

const cellText = (v: any) =>
  v === undefined || v === null || v === '' ? '—' : String(v);

onMounted(async () => {
  await loadHistory();
  const want = Number(route.query.run);
  const run = history.value.find((r) => r.id === want) ?? history.value[0];
  if (want && !history.value.some((r) => r.id === want) && can.detail) {
    try {
      await show(await getReconcileRun(want));
      return;
    } catch {
      /* 没有就显示最近一轮 */
    }
  }
  if (run) await show(run);
});
onBeforeUnmount(() => {
  disposed = true;
  if (timer) clearTimeout(timer);
});
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton
        v-if="can.start"
        :loading="starting || (current?.status === 'running' && !pollStopped)"
        type="primary"
        @click="start"
      >
        {{
          current?.status === 'running' && !pollStopped
            ? t('对账中…')
            : t('发起对账')
        }}
      </ElButton>
    </template>
    <ElAlert
      class="rc-alert"
      :closable="false"
      show-icon
      :title="
        t(
          '对账只读，不会改任何数据：每一项检查只是把账上对不上的地方找出来列给你看，不修改数据，也不冲正；检查时不影响正常的收款、退款和提现。',
        )
      "
      type="info"
    />

    <KitCard v-if="current" v-loading="loading">
      <template #header>
        <span class="rc-title">{{ t('第 {v1} 轮', { v1: current.id }) }}</span>
        <ElTag
          class="rc-gap"
          disable-transitions
          size="small"
          :type="RUN_STATUS[current.status]?.type ?? 'primary'"
        >
          {{ t(RUN_STATUS[current.status]?.text ?? current.status) }}
        </ElTag>
        <span class="rc-sub rc-gap">
          {{ runText(current)
          }}<template v-if="current.triggered_name">
            · {{ t('发起人 {v1}', { v1: current.triggered_name }) }}</template
          >
        </span>
      </template>
      <ElAlert
        v-if="current.status === 'running' && pollStopped"
        class="rc-alert"
        :closable="false"
        show-icon
        :title="
          t(
            '暂时取不到这一轮的进度（连续 {v1} 次没取到，可能是网络断了或权限变了），已停止自动刷新。对账仍在后台跑，不受影响。',
            { v1: MAX_FAILS },
          )
        "
        type="warning"
      >
        <ElButton size="small" @click="retryPoll">{{ t('再试') }}</ElButton>
      </ElAlert>
      <ElAlert
        v-if="current.status === 'failed'"
        class="rc-alert"
        :closable="false"
        show-icon
        :title="t('这一轮没跑完：{v1}', { v1: current.error || t('原因未知') })"
        type="error"
      />
      <div v-if="current.status === 'succeeded'" class="rc-total">
        {{
          current.total_violations === 0
            ? t('5 项检查都没有发现不一致')
            : t('共 {v1} 条不一致', { v1: current.total_violations })
        }}
      </div>
      <div class="rc-checks">
        <div
          v-for="c in current.checks"
          :key="c.no"
          class="rc-check"
          :class="{
            'is-bad': current.status === 'succeeded' && c.violations > 0,
            'is-ok': current.status === 'succeeded' && c.violations === 0,
            'is-severe':
              current.status === 'succeeded' &&
              c.violations > 0 &&
              MUST_BE_ZERO.has(c.no),
          }"
        >
          <div class="rc-check-head">
            <b>{{ checkTitle(c) }}</b>
            <span class="rc-num">
              {{ current.status === 'running' ? '…' : c.violations }}
            </span>
          </div>
          <div class="rc-sub">{{ c.description }}</div>
          <div
            v-if="
              current.status === 'succeeded' &&
              c.violations > 0 &&
              MUST_BE_ZERO.has(c.no)
            "
            class="rc-severe"
          >
            {{ t('这一项正常应该始终为 0，现在出现了，请尽快排查。') }}
          </div>
          <div v-if="c.truncated" class="rc-sub">
            {{ t('只存了前 {v1} 行', { v1: c.detail_count }) }}
          </div>
          <!-- 技术细节：排查的人看，默认折叠 -->
          <dl v-if="c.technical && techOpen[c.no]" class="rc-tech">
            <dt>{{ t('检查名') }}</dt>
            <dd>{{ c.technical.check_name }}</dd>
            <dt>{{ t('涉及的表') }}</dt>
            <dd class="rc-mono">{{ c.technical.tables.join('、') }}</dd>
            <dt>{{ t('判定规则') }}</dt>
            <dd class="rc-mono">{{ c.technical.rule }}</dd>
            <dt>{{ t('历史存量') }}</dt>
            <dd>{{ c.technical.baseline }}</dd>
          </dl>
          <div class="rc-check-foot">
            <ElButton
              v-if="c.technical"
              link
              size="small"
              @click="techOpen[c.no] = !techOpen[c.no]"
            >
              {{ techOpen[c.no] ? t('收起技术细节') : t('技术细节') }}
            </ElButton>
            <span v-else></span>
            <ElButton
              v-if="
                can.diffs && current.status === 'succeeded' && c.violations > 0
              "
              link
              type="primary"
              @click="openDiffs(c)"
            >
              {{ t('看差异明细') }}
            </ElButton>
          </div>
        </div>
      </div>
    </KitCard>
    <KitCard v-else>
      <p class="rc-sub">
        {{ t('还没有对过账。点右上角「发起对账」跑一轮。') }}
      </p>
    </KitCard>

    <KitCard :header="t('历史记录')">
      <ElTable
        :data="history"
        highlight-current-row
        row-key="id"
        size="small"
        @row-click="show"
      >
        <ElTableColumn label="#" prop="id" width="70" />
        <ElTableColumn :label="t('状态')" width="90">
          <template #default="{ row }: { row: ReconcileRun }">
            <ElTag
              disable-transitions
              size="small"
              :type="RUN_STATUS[row.status]?.type ?? 'primary'"
            >
              {{ t(RUN_STATUS[row.status]?.text ?? row.status) }}
            </ElTag>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('发起时间')" prop="started_at" width="170" />
        <ElTableColumn :label="t('发起人')" prop="triggered_name" width="120" />
        <ElTableColumn :label="t('用时')" width="90">
          <template #default="{ row }: { row: ReconcileRun }">
            {{
              row.status === 'running'
                ? '—'
                : `${(row.duration_ms / 1000).toFixed(1)}s`
            }}
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('不一致')" min-width="160">
          <template #default="{ row }: { row: ReconcileRun }">
            <template v-if="row.status === 'succeeded'">
              <b :class="row.total_violations > 0 ? 'rc-bad' : 'rc-ok'">{{
                row.total_violations
              }}</b>
              <span class="rc-sub rc-gap">{{
                row.checks.map((c) => c.violations).join(' / ')
              }}</span>
            </template>
            <span
              v-else-if="row.status === 'failed'"
              class="rc-sub"
              :title="row.error"
              >{{ row.error }}</span
            >
            <span v-else class="rc-sub">—</span>
          </template>
        </ElTableColumn>
      </ElTable>
      <ElPagination
        v-if="historyCount > 10"
        v-model:current-page="historyPage"
        class="rc-pager"
        layout="prev, pager, next"
        :page-size="10"
        :total="historyCount"
        @current-change="loadHistory"
      />
    </KitCard>

    <ElDrawer
      v-model="diffOpen"
      append-to-body
      size="min(1100px, 96vw)"
      :title="diffCheck ? `${t('差异明细')} · ${checkTitle(diffCheck)}` : ''"
    >
      <ElAlert
        v-if="diffs.truncated"
        class="rc-alert"
        :closable="false"
        show-icon
        :title="
          t('只列出前 {v1} 行，共 {v2} 行。', {
            v1: diffs.count,
            v2: diffs.violations,
          })
        "
        type="warning"
      />
      <p v-else class="rc-sub">
        {{ t('共 {v1} 行。', { v1: diffs.violations }) }}
      </p>
      <ElTable v-loading="diffLoading" :data="diffs.list" size="small">
        <ElTableColumn
          v-for="[k, label] in diffColumns"
          :key="k"
          :label="t(label)"
          :min-width="diffWidth(k, label)"
        >
          <template #default="{ row }: { row: ReconcileDiff }">
            <!-- 没有「租户-查看」的角色进不去客户详情：只显示编号 -->
            <PageLink
              v-if="k === 'tenant_id' && row.detail?.tenant_id"
              class="rc-link"
              :to="`/customer/tenants/${row.detail.tenant_id}`"
              @click="diffOpen = false"
            >
              #{{ row.detail.tenant_id }}
            </PageLink>
            <span v-else>{{ cellText(row.detail?.[k]) }}</span>
          </template>
        </ElTableColumn>
      </ElTable>
      <ElPagination
        v-if="diffs.count > 50"
        v-model:current-page="diffs.page"
        class="rc-pager"
        layout="prev, pager, next, total"
        :page-size="50"
        :total="diffs.count"
        @current-change="loadDiffs"
      />
    </ElDrawer>
  </KitPage>
</template>

<style scoped>
.rc-alert {
  margin-bottom: 12px;
}

.rc-title {
  font-weight: 600;
}

.rc-gap {
  margin-left: 8px;
}

.rc-sub {
  font-size: 12px;
  line-height: 18px;
  color: var(--el-text-color-secondary);
}

.rc-total {
  margin-bottom: 10px;
  font-size: 14px;
}

.rc-checks {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 12px;
}

.rc-check {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 14px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
}

.rc-check.is-ok {
  border-color: var(--el-color-success-light-5);
}

.rc-check.is-bad {
  border-color: var(--el-color-warning-light-3);
}

.rc-check.is-severe {
  background: var(--el-color-danger-light-9);
  border-color: var(--el-color-danger);
}

.rc-check-head {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  justify-content: space-between;
  font-size: 13px;
}

.rc-num {
  font-size: 22px;
  font-weight: 600;
  line-height: 1;
}

.is-ok .rc-num,
.rc-ok {
  color: var(--el-color-success);
}

.is-bad .rc-num,
.rc-bad {
  color: var(--el-color-warning-dark-2);
}

.is-severe .rc-num,
.rc-severe {
  color: var(--el-color-danger);
}

.rc-severe {
  font-size: 12px;
  font-weight: 600;
}

.rc-tech {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 4px 10px;
  padding: 8px 10px;
  margin: 0;
  font-size: 12px;
  color: var(--el-text-color-regular);
  background: var(--el-fill-color-lighter);
  border-radius: 4px;
}

.rc-tech dt {
  color: var(--el-text-color-secondary);
}

.rc-tech dd {
  margin: 0;
  overflow-wrap: anywhere;
}

.rc-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.rc-check-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: auto;
}

.rc-link {
  color: hsl(var(--primary));
}

.rc-pager {
  justify-content: flex-end;
  margin-top: 10px;
}
</style>

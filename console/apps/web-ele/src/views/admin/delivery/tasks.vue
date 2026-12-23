<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
/**
 * 开通任务（资源与实例 › 开通任务）：开通、变配、暂停、退订这些发给上游的任务，
 * 排队中、重试中、失败的集中看。自动重试用尽的进「待人工」：处理后可以手动重试，或者写原因关闭。
 *
 * 「配了渠道却被直接激活」：以前商品配了开通渠道、渠道又用不了时，开通任务被当成没有渠道跳过、实例直接激活了；
 * 新单已经不会这样（按失败重试），老的列在这里方便核对。接口见 docs/delivery-frontend-api.md 第 4 节。
 *
 * 暂停、解除暂停、退订释放、变配、续费同步（4.5）：本地先生效，去上游那一步没做成就是一条任务。
 * 列表上带触发来源、「渠道用不了」「系统自动重排过」「上游未执行」，详情里用白话写没做成意味着什么、该怎么办
 * （admin/task-advice.ts）。地址上可以带 ?task=<任务号> 直接打开详情（后台操作的提示从这里链进来）。
 */
import type { ProvisionTask, TaskStage, TaskStats } from '#/api/admin-delivery';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElDrawer,
  ElInput,
  ElMessageBox,
  ElOption,
  ElRadioButton,
  ElRadioGroup,
  ElSelect,
  ElSpace,
  ElTag,
} from 'element-plus';

import {
  hasPermission,
  KitCard,
  KitMessage,
  KitPage,
  KitProTable,
  t,
} from '#/admin/kit';
import { latestOnly } from '#/admin/latest';
import { setTaskBadge } from '#/admin/menu-badges';
import { PageLink } from '#/admin/page-link';
import {
  closeHint,
  isLegacyTerminate,
  isPlainNote,
  LIFECYCLE_VERBS,
  renewSummary,
  taskAdvice,
} from '#/admin/task-advice';
import {
  closeTask,
  getTask,
  listTasks,
  noteTask,
  retryTask,
} from '#/api/admin-delivery';

defineOptions({ name: 'AdminDeliveryTasks' });

const route = useRoute();
const router = useRouter();

const can = {
  close: hasPermission('admin:provision-tasks::close:post'),
  detail: hasPermission('admin:provision-tasks::get'),
  note: hasPermission('admin:provision-tasks::note:put'),
  retry: hasPermission('admin:provision-tasks::retry:post'),
};

/** 页签的先后：要人管的排前面。用数组拼是为了不让代码检查按字母把顺序排掉 */
const STAGES: [
  TaskStage,
  string,
  'danger' | 'info' | 'primary' | 'success' | 'warning',
][] = [
  ['manual', '待人工', 'danger'],
  ['retrying', '重试中', 'warning'],
  ['queued', '排队中', 'info'],
  ['running', '执行中', 'primary'],
  ['closed', '已关闭', 'info'],
  ['succeeded', '已完成', 'success'],
  ['cancelled', '已取消', 'info'],
];
const stageType = (s: string) => STAGES.find((x) => x[0] === s)?.[2] ?? 'info';

const VERBS: Record<string, string> = Object.fromEntries([
  ['provision', '开通'],
  ['sync', '同步信息'],
  ['changeplan', '变配'],
  ['suspend', '暂停'],
  ['unsuspend', '解除暂停'],
  ['terminate', '退订释放'],
  ['renew', '续费同步'],
  ['transfer', '过户改归属'],
]);
/** 触发来源（对接说明 4.5；接口另给 trigger_label，列表上优先用它） */
const TRIGGERS: Record<string, string> = Object.fromEntries([
  ['admin', '管理员操作'],
  ['customer', '客户退订'],
  ['renew', '客户续费'],
  ['upgrade', '客户升配'],
  ['downgrade', '降配生效'],
  ['admin_specs', '管理员改配置'],
  ['overdue', '欠费'],
  ['expired', '到期未续费'],
  ['auto_renew', '自动续费'],
  ['overdue_paid', '结清欠费'],
  ['traffic_over', '流量超额'],
  ['traffic_reset', '流量月初恢复'],
  ['refund', '退款'],
  ['legacy_terminate_flag', '历史退订失败'],
  ['provision_term', '新购补足期数'],
  ['transfer', '实例过户'],
]);
const triggerText = (x: ProvisionTask) =>
  x.trigger_label || (x.trigger ? t(TRIGGERS[x.trigger] ?? x.trigger) : '');
const INSTANCE_STATUS: Record<number, string> = {
  0: '待开通',
  1: '运行中',
  2: '已暂停',
  3: '已过期',
  4: '已终止',
};
const ACTOR: Record<string, string> = {
  admin: '管理员',
  openapi: '开放接口',
  system: '系统',
  user: '客户',
};

const tableRef = ref<InstanceType<typeof KitProTable>>();
const stats = ref<null | TaskStats>(null);
/** 待人工按动作分的条数 */
const manualByVerb = ref<Record<string, number>>({});
const where = reactive({
  channel_unavailable: route.query.channel_unavailable === '1',
  order_id: '',
  service_instance_id: String(route.query.service_instance_id ?? ''),
  skipped: route.query.skipped_with_channel === '1',
  stage: String(route.query.stage ?? '') as '' | TaskStage,
  tenant_id: '',
  trigger: String(route.query.trigger ?? ''),
  verb: String(route.query.verb ?? ''),
});
/** 待人工按动作：只列有数的，按动作表的先后 */
const manualVerbs = computed(() =>
  Object.keys(VERBS)
    .map((v) => ({ n: manualByVerb.value[v] ?? 0, verb: v }))
    .filter((x) => x.n > 0),
);
/** 点「待人工 · 暂停 2」：切到待人工并按这个动作筛 */
function pickManualVerb(verb: string) {
  where.stage = 'manual';
  where.verb = verb;
  reload();
}

/** 任务所属实例的「地域 › 可用区 › 线路」（第三步一期；老数据里可用区就是地域的只写一次） */
const placeOf = (r: ProvisionTask) =>
  [r.region_name, r.domain_name, r.route_name]
    .filter((x, i, all): x is string => !!x && all.indexOf(x) === i)
    .join(' › ');

const columns = computed<Columns>(() => [
  { label: 'ID', slot: 'id', width: 70 },
  { label: t('实例'), minWidth: 170, slot: 'instance' },
  { label: t('客户'), minWidth: 110, slot: 'tenant' },
  { label: t('动作 / 触发'), slot: 'verb', width: 110 },
  { label: t('阶段'), slot: 'stage', width: 120 },
  { label: t('失败原因 / 备注'), minWidth: 190, slot: 'error' },
  { label: t('时间'), slot: 'time', width: 170 },
  {
    align: 'right',
    fixed: 'right',
    label: t('操作'),
    slot: 'action',
    width: 180,
  },
]);

const datasource: DatasourceFunction = async ({ limit, page }) => {
  try {
    const d = await listTasks({
      limit,
      order_id: Number(where.order_id) || undefined,
      page,
      service_instance_id: Number(where.service_instance_id) || undefined,
      channel_unavailable: where.channel_unavailable ? 1 : undefined,
      skipped_with_channel: where.skipped ? 1 : undefined,
      stage: where.stage || undefined,
      tenant_id: Number(where.tenant_id) || undefined,
      trigger: where.trigger || undefined,
      verb: where.verb,
    });
    stats.value = d.stats;
    manualByVerb.value = d.manual_by_verb ?? {};
    // 其它筛选条件会影响 stats，侧栏的数字（待人工总数）只在没筛的时候更新
    if (
      !where.verb &&
      !where.order_id &&
      !where.service_instance_id &&
      !where.tenant_id &&
      !where.skipped &&
      !where.trigger &&
      !where.channel_unavailable
    ) {
      setTaskBadge(d.stats.manual);
    }
    return { count: d.count, list: d.list };
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
    return { count: 0, list: [] };
  }
};
const reload = () => tableRef.value?.reload?.({ page: 1 });
const refresh = () => tableRef.value?.reload?.();

const stageLabel = (s: TaskStage, text: string) => {
  const n = stats.value?.[s];
  return n === undefined ? t(text) : `${t(text)} ${n}`;
};

/* ---------- 动作 ---------- */
const busy = ref<Record<number, boolean>>({});

async function retry(row: ProvisionTask) {
  try {
    await ElMessageBox.confirm(
      t(
        '重试次数清零、马上再执行一次，之后照原来的退避策略走。{v1}手动重试是后台执行的，返回时通常还在排队或执行，过几秒刷新。',
        {
          v1:
            row.stage === 'closed' ? t('已关闭的会重新打开（备注保留）。') : '',
        },
      ) +
        // 续费同步重试先读上游到期日、够了不续（8b780a9）；历史退订失败重试会按机器编号去上游删
        (row.verb === 'renew'
          ? ` ${t('续费同步重试会先读上游到期日：已经够了就不续，不够只补差的期数（补的这几期会花上游余额）。已经在上游手工续过的，重试不会重复续，也可以直接关闭这条任务。')}`
          : isLegacyTerminate(row)
            ? ` ${t('重试会按机器编号去上游释放这台机器：请先在上游确认这台机器还在、确实是这个实例的。')}`
            : ''),
      t('手动重试任务 #{v1}', { v1: row.id }),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('重试'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  busy.value[row.id] = true;
  try {
    const d = await retryTask(row.id);
    KitMessage.success(t('已重新排队：{v1}', { v1: d.stage_label }));
    refresh();
    if (detail.value?.id === row.id) detail.value = d;
  } catch (error: any) {
    KitMessage.error(error?.message || t('重试失败'));
  } finally {
    busy.value[row.id] = false;
  }
}

async function note(row: ProvisionTask) {
  let text: string;
  try {
    const r = await ElMessageBox.prompt(
      t('写一句处理情况，覆盖上一条备注，最多 2000 字。'),
      t('备注 · 任务 #{v1}', { v1: row.id }),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('保存'),
        inputType: 'textarea',
        inputValidator: (v) => (v ?? '').length <= 2000 || t('最多 2000 字'),
        inputValue: row.review?.note ?? '',
      },
    );
    text = (r.value ?? '').trim();
  } catch {
    return;
  }
  try {
    const d = await noteTask(row.id, text);
    KitMessage.success(t('已保存'));
    refresh();
    if (detail.value?.id === row.id) detail.value = d;
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  }
}

async function close(row: ProvisionTask) {
  let reason: string;
  const hint = closeHint(row.verb);
  try {
    const r = await ElMessageBox.prompt(
      hint.hint,
      t('关闭任务 #{v1}', { v1: row.id }),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('关闭任务'),
        inputPlaceholder: hint.placeholder,
        inputType: 'textarea',
        inputValidator: (v) => {
          const s = (v ?? '').trim();
          if (!s) return t('请填写关闭原因');
          return s.length <= 500 || t('最多 500 字');
        },
        type: 'warning',
      },
    );
    reason = (r.value ?? '').trim();
  } catch {
    return;
  }
  try {
    const d = await closeTask(row.id, reason);
    KitMessage.success(t('已关闭'));
    refresh();
    if (detail.value?.id === row.id) detail.value = d;
  } catch (error: any) {
    KitMessage.error(error?.message || t('关闭失败'));
  }
}

/* ---------- 详情 ---------- */
const detailOpen = ref(false);
const detailLoading = ref(false);
const detail = ref<null | ProvisionTask>(null);

/**
 * 详情的请求只认最后一次（admin/latest.ts）：关掉一条任务马上点开另一条时，前一条的回包可能后到，
 * 不能显示到后一条上。关掉抽屉时在途的也一起作废。
 */
const detailLatest = latestOnly();
/** 地址上带着任务号进来的那一次（openFromRoute）单独记：它回来之前又点开了列表里的另一条，以点的为准 */
const routeLatest = latestOnly();

async function openDetail(row: ProvisionTask) {
  const current = detailLatest.begin();
  routeLatest.cancel();
  detail.value = row;
  detailOpen.value = true;
  detailLoading.value = false;
  if (!can.detail) return;
  detailLoading.value = true;
  try {
    const d = await getTask(row.id);
    if (current()) detail.value = d;
  } catch {
    /* 用列表里那一行 */
  } finally {
    if (current()) detailLoading.value = false;
  }
}

/**
 * 关掉详情：在途的请求作废；地址上带着的任务号（?task=，后台操作的提示链进来的）抹掉。
 * 不抹的话，切回这个页签、（混合菜单时）点顶栏上的「资源与实例」、刷新页面时又会弹出这一条。
 */
function onDetailClose() {
  detailLatest.cancel();
  detailLoading.value = false;
  if (route.path === '/deliver/tasks' && route.query.task) {
    const { task: _task, ...query } = route.query;
    router.replace({ query });
  }
}

const json = (v: unknown) =>
  v === undefined || v === null ? '—' : JSON.stringify(v, null, 2);

/** 详情里的白话说明 */
const advice = computed(() => (detail.value ? taskAdvice(detail.value) : null));
/** 续费同步的结果（result.renew）：上游原到期、续了几期、续完到期，写成白话 */
const renewLines = computed(() =>
  detail.value ? renewSummary(detail.value) : [],
);

// 地址上带了任务号（后台操作的提示链过来）：直接打开这条任务的详情。
// 这一页已经开着时再从别处链进来，组件不会重建，所以也跟着地址变
async function openFromRoute() {
  const id = Number(route.query.task);
  if (!id || route.path !== '/deliver/tasks') return;
  const current = routeLatest.begin();
  try {
    const d = await getTask(id);
    // 回包前又带着另一个任务号进来了：以后来的为准
    if (!current()) return;
    // 刚取到的就是完整的详情，不用 openDetail 再取一遍
    detailLatest.cancel();
    detail.value = d;
    detailLoading.value = false;
    detailOpen.value = true;
  } catch (error: any) {
    if (current()) KitMessage.error(error?.message || t('加载失败'));
  }
}
onMounted(openFromRoute);
watch(
  () => route.query.task,
  (v, old) => {
    if (v && v !== old) openFromRoute();
  },
);
</script>

<template>
  <KitPage flex-table>
    <KitCard :body-style="{ paddingTop: '8px' }" flex-table>
      <KitProTable
        ref="tableRef"
        cache-key="AdminDeliveryTasks"
        :columns="columns"
        :datasource="datasource"
        row-key="id"
      >
        <template #toolbar>
          <div class="tk-bar">
            <ElRadioGroup
              v-model="where.stage"
              class="tk-stages"
              @change="reload"
            >
              <ElRadioButton value="">
                {{ t('全部') }}
              </ElRadioButton>
              <ElRadioButton v-for="s in STAGES" :key="s[0]" :value="s[0]">
                {{ stageLabel(s[0], s[1]) }}
              </ElRadioButton>
            </ElRadioGroup>
            <div v-if="manualVerbs.length > 0" class="tk-manual">
              <span class="tk-sub">{{ t('待人工按动作') }}：</span>
              <a
                v-for="x in manualVerbs"
                :key="x.verb"
                class="tk-chip"
                :class="{
                  'is-on': where.stage === 'manual' && where.verb === x.verb,
                }"
                href="#"
                @click.prevent="pickManualVerb(x.verb)"
              >
                {{ t(VERBS[x.verb] ?? x.verb) }} <b>{{ x.n }}</b>
              </a>
            </div>
            <ElSpace wrap>
              <ElCheckbox v-model="where.channel_unavailable" @change="reload">
                {{ t('只看渠道用不了的') }}
              </ElCheckbox>
              <ElCheckbox v-model="where.skipped" @change="reload">
                {{ t('配了渠道却被直接激活') }}
                <template v-if="stats"
                  >（{{ stats.skipped_with_channel }}）</template
                >
              </ElCheckbox>
              <ElSelect
                v-model="where.verb"
                clearable
                :placeholder="t('动作')"
                style="width: 120px"
                @change="reload"
              >
                <ElOption
                  v-for="(txt, v) in VERBS"
                  :key="v"
                  :label="t(txt)"
                  :value="v"
                />
              </ElSelect>
              <ElSelect
                v-model="where.trigger"
                clearable
                :placeholder="t('触发来源')"
                style="width: 140px"
                @change="reload"
              >
                <ElOption
                  v-for="(txt, v) in TRIGGERS"
                  :key="v"
                  :label="t(txt)"
                  :value="v"
                />
              </ElSelect>
              <ElInput
                v-model="where.service_instance_id"
                clearable
                :placeholder="t('实例 ID')"
                style="width: 110px"
                @clear="reload"
                @keyup.enter="reload"
              />
              <ElInput
                v-model="where.tenant_id"
                clearable
                :placeholder="t('客户 ID')"
                style="width: 110px"
                @clear="reload"
                @keyup.enter="reload"
              />
              <ElInput
                v-model="where.order_id"
                clearable
                :placeholder="t('订单 ID')"
                style="width: 110px"
                @clear="reload"
                @keyup.enter="reload"
              />
              <ElButton type="primary" @click="reload">{{
                t('查询')
              }}</ElButton>
            </ElSpace>
          </div>
        </template>

        <template #id="{ row }: { row: ProvisionTask }">
          <a
            class="tk-link"
            href="#"
            :title="t('详情')"
            @click.prevent="openDetail(row)"
          >
            #{{ row.id }}
          </a>
        </template>
        <template #instance="{ row }: { row: ProvisionTask }">
          <!-- 没有「服务实例-查看」的角色进不去实例详情：只显示名字（客户那一列同理） -->
          <PageLink
            v-if="row.service_instance_id"
            class="tk-link"
            :to="`/res/instances/${row.service_instance_id}`"
          >
            {{ row.instance_name || `#${row.service_instance_id}` }}
          </PageLink>
          <div class="tk-sub">
            {{ row.product_name || '—' }} ·
            {{ t(INSTANCE_STATUS[row.instance_status] ?? '') }}
          </div>
          <!-- 客户选的地域 / 可用区 / 线路（第三步一期）：待人工的标出来，照它处理 -->
          <div
            v-if="placeOf(row)"
            class="tk-place"
            :class="{ 'is-manual': row.stage === 'manual' }"
          >
            {{ t('线路') }}：{{ placeOf(row) }}
          </div>
        </template>
        <template #tenant="{ row }: { row: ProvisionTask }">
          <PageLink
            v-if="row.tenant_id"
            class="tk-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </PageLink>
          <div v-if="row.order_id" class="tk-sub">
            {{ t('单据:订单') }} #{{ row.order_id }}
          </div>
        </template>
        <template #verb="{ row }: { row: ProvisionTask }">
          {{ row.verb_label || t(VERBS[row.verb] ?? row.verb) }}
          <div v-if="triggerText(row)" class="tk-sub">
            {{ triggerText(row) }}
          </div>
        </template>
        <template #stage="{ row }: { row: ProvisionTask }">
          <ElTag disable-transitions size="small" :type="stageType(row.stage)">
            {{ row.stage_label }}
          </ElTag>
          <div class="tk-sub">
            {{
              t('第 {v1} / {v2} 次', { v1: row.attempts, v2: row.max_attempts })
            }}
          </div>
          <ElTag
            v-if="row.skipped_with_channel"
            class="tk-skip"
            disable-transitions
            size="small"
            type="warning"
          >
            {{ t('被直接激活') }}
          </ElTag>
          <ElTag
            v-if="row.channel_unavailable"
            class="tk-skip"
            disable-transitions
            size="small"
            type="warning"
          >
            {{ t('渠道用不了') }}
          </ElTag>
          <ElTag
            v-if="row.auto_requeued_at"
            class="tk-skip"
            disable-transitions
            size="small"
            :title="
              t('渠道恢复后系统自动重排于 {v1}', { v1: row.auto_requeued_at })
            "
            type="info"
          >
            {{ t('系统自动重排过') }}
          </ElTag>
          <div
            v-if="
              LIFECYCLE_VERBS.has(row.verb) &&
              row.upstream_called === false &&
              row.stage !== 'succeeded' &&
              !isLegacyTerminate(row)
            "
            class="tk-sub"
          >
            {{ t('上游未执行') }}
          </div>
        </template>
        <template #error="{ row }: { row: ProvisionTask }">
          <div
            v-if="row.last_error"
            class="tk-err"
            :class="{ 'is-note': isPlainNote(row) }"
            :title="row.last_error"
          >
            {{ row.last_error }}
          </div>
          <div v-if="row.review?.close_reason" class="tk-sub">
            {{ t('关闭原因') }}：{{ row.review.close_reason }}
          </div>
          <div
            v-if="row.review?.note"
            class="tk-sub tk-clip"
            :title="row.review.note"
          >
            {{ t('备注') }}：{{ row.review.note }}
          </div>
          <span
            v-if="
              !row.last_error && !row.review?.note && !row.review?.close_reason
            "
            class="tk-sub"
            >—</span
          >
        </template>
        <template #time="{ row }: { row: ProvisionTask }">
          {{ row.created_at }}
          <div
            v-if="row.stage === 'retrying' && row.next_run_at"
            class="tk-sub"
          >
            {{ t('下次重试 {v1}', { v1: row.next_run_at }) }}
          </div>
          <div v-else-if="row.finished_at" class="tk-sub">
            {{ t('结束 {v1}', { v1: row.finished_at }) }}
          </div>
        </template>
        <template #action="{ row }: { row: ProvisionTask }">
          <ElButton
            v-if="can.retry && row.retryable"
            link
            :loading="busy[row.id]"
            type="primary"
            @click="retry(row)"
          >
            {{ t('手动重试') }}
          </ElButton>
          <ElButton v-if="can.note" link type="primary" @click="note(row)">
            {{ t('备注') }}
          </ElButton>
          <ElButton
            v-if="can.close && row.closable"
            link
            type="danger"
            @click="close(row)"
          >
            {{ t('关闭') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <ElDrawer
      v-model="detailOpen"
      append-to-body
      size="min(620px, 94vw)"
      :title="t('开通任务 #{v1}', { v1: detail?.id ?? '' })"
      @close="onDetailClose"
    >
      <div v-if="detail" v-loading="detailLoading">
        <!-- 白话说明：没做成意味着什么、该怎么办 -->
        <div v-if="advice" class="tk-advice">
          <ElAlert
            v-if="advice.consequence"
            :closable="false"
            :description="advice.action"
            show-icon
            :title="advice.consequence"
            :type="detail.stage === 'closed' ? 'info' : 'warning'"
          />
          <ElAlert
            v-if="advice.closeReminder"
            class="tk-remind"
            :closable="false"
            show-icon
            :title="advice.closeReminder"
            type="error"
          />
          <ul v-if="advice.notes.length > 0" class="tk-notes">
            <li v-for="(n, i) in advice.notes" :key="i">{{ n }}</li>
          </ul>
          <div v-if="advice.manualCases" class="tk-cases">
            <div class="tk-cases__title">
              {{
                t(
                  '续费同步会先读上游到期日，够了不续、不够只续差的期数；下面几种情况直接转待人工，不自动重试、也不盲续（是哪一种看下面的失败原因）：',
                )
              }}
            </div>
            <ul class="tk-notes">
              <li v-for="(n, i) in advice.manualCases" :key="i">{{ n }}</li>
            </ul>
          </div>
        </div>
        <div class="kit-kvs is-one">
          <div class="kit-kv">
            <span>{{ t('阶段') }}</span>
            <span>
              <ElTag
                disable-transitions
                size="small"
                :type="stageType(detail.stage)"
              >
                {{ detail.stage_label }}
              </ElTag>
              <span class="tk-sub tk-gap">
                {{
                  t('第 {v1} / {v2} 次', {
                    v1: detail.attempts,
                    v2: detail.max_attempts,
                  })
                }}
              </span>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('动作') }}</span>
            <span>{{ detail.verb_label }}</span>
          </div>
          <div v-if="triggerText(detail)" class="kit-kv">
            <span>{{ t('触发来源') }}</span>
            <span>{{ triggerText(detail) }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('实例') }}</span>
            <span>
              {{ detail.instance_name || `#${detail.service_instance_id}` }}
              <span class="tk-sub">{{
                t(INSTANCE_STATUS[detail.instance_status] ?? '')
              }}</span>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('商品') }}</span>
            <span>{{ detail.product_name || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('地域 / 可用区 / 线路') }}</span>
            <span :class="{ 'tk-place-strong': detail.stage === 'manual' }">{{
              placeOf(detail) || t('没选可用区、没归线路')
            }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('客户 / 订单') }}</span>
            <span
              >{{ detail.tenant_name || '—' }} · #{{
                detail.order_id || '—'
              }}</span
            >
          </div>
          <div class="kit-kv">
            <span>{{ t('开通插件 / 接入点') }}</span>
            <span
              >{{ detail.provisioner || '—' }} ·
              {{ detail.endpoint_id ? `#${detail.endpoint_id}` : '—' }}</span
            >
          </div>
          <div class="kit-kv">
            <span>{{ t('发起') }}</span>
            <span
              >{{ t(ACTOR[detail.actor_type] ?? detail.actor_type)
              }}{{ detail.actor_id ? ` #${detail.actor_id}` : '' }}</span
            >
          </div>
          <div class="kit-kv">
            <span>{{ t('时间') }}</span>
            <span>
              {{ t('创建') }} {{ detail.created_at }}
              <template v-if="detail.started_at">
                · {{ t('开始') }} {{ detail.started_at }}</template
              >
              <template v-if="detail.finished_at">
                · {{ t('结束') }} {{ detail.finished_at }}</template
              >
              <template
                v-if="detail.next_run_at && detail.stage === 'retrying'"
              >
                · {{ t('下次重试') }} {{ detail.next_run_at }}</template
              >
            </span>
          </div>
          <div v-if="renewLines.length > 0" class="kit-kv">
            <span>{{ t('上游续费') }}</span>
            <span>
              <template v-for="(x, i) in renewLines" :key="i">
                {{ x }}<br v-if="i < renewLines.length - 1" />
              </template>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{
              detail.last_error && isPlainNote(detail)
                ? t('说明')
                : t('失败原因')
            }}</span>
            <span class="tk-pre">{{ detail.last_error || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('备注') }}</span>
            <span class="tk-pre"
              >{{ detail.review?.note || '—'
              }}<span v-if="detail.review?.note_at" class="tk-sub">
                · {{ detail.review.note_at }}</span
              ></span
            >
          </div>
          <div v-if="detail.review?.closed_at" class="kit-kv">
            <span>{{ t('关闭') }}</span>
            <span
              >{{ detail.review.closed_at }} ·
              {{ detail.review.close_reason }}</span
            >
          </div>
        </div>
        <h4>{{ t('请求') }}</h4>
        <pre class="tk-json">{{ json(detail.request) }}</pre>
        <h4>{{ t('结果') }}</h4>
        <pre class="tk-json">{{ json(detail.result) }}</pre>
        <div class="tk-foot">
          <ElButton v-if="can.note" @click="note(detail)">{{
            t('备注')
          }}</ElButton>
          <ElButton
            v-if="can.close && detail.closable"
            plain
            type="danger"
            @click="close(detail)"
          >
            {{ t('关闭') }}
          </ElButton>
          <ElButton
            v-if="can.retry && detail.retryable"
            type="primary"
            @click="retry(detail)"
          >
            {{ t('手动重试') }}
          </ElButton>
        </div>
      </div>
    </ElDrawer>
  </KitPage>
</template>

<style scoped>
.tk-bar {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.tk-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.tk-gap {
  margin-left: 8px;
}

.tk-place {
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-regular);
}

.tk-place.is-manual,
.tk-place-strong {
  font-weight: 600;
  color: var(--el-color-warning-dark-2);
}

.tk-link {
  color: hsl(var(--primary));
}

.tk-err {
  display: -webkit-box;
  overflow: hidden;
  -webkit-line-clamp: 2;
  font-size: 13px;
  color: var(--el-color-danger);
  -webkit-box-orient: vertical;
}

/* 还在排队等别的任务、已取消：只是说明，不是失败 */
.tk-err.is-note {
  color: var(--el-text-color-secondary);
}

.tk-clip {
  max-width: 320px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tk-skip {
  display: flex;
  width: fit-content;
  margin-top: 2px;
}

.tk-manual {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  font-size: 13px;
}

.tk-chip {
  padding: 1px 8px;
  color: var(--el-color-danger);
  background: var(--el-color-danger-light-9);
  border: 1px solid var(--el-color-danger-light-7);
  border-radius: 10px;
}

.tk-chip.is-on {
  color: #fff;
  background: var(--el-color-danger);
}

.tk-advice {
  margin-bottom: 12px;
}

.tk-remind {
  margin-top: 8px;
}

.tk-cases {
  margin-top: 8px;
}

.tk-cases__title {
  font-size: 12px;
  line-height: 1.7;
  color: var(--el-text-color-regular);
}

.tk-cases .tk-notes {
  margin-top: 2px;
}

.tk-notes {
  padding-left: 18px;
  margin: 8px 0 0;
  font-size: 12px;
  line-height: 1.7;
  color: var(--el-text-color-regular);
  list-style: disc;
}

.tk-pre {
  white-space: pre-wrap;
}

.tk-json {
  max-height: 240px;
  padding: 10px;
  overflow: auto;
  font-size: 12px;
  background: var(--el-fill-color-light);
  border-radius: 6px;
}

.tk-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  padding-top: 12px;
}
</style>

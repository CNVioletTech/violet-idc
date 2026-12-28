<script lang="ts" setup>
/**
 * 从上游批量导入 · 第五步：导入和结果（需求表 #3）。
 * 导入也是后台任务（按预览的结果逐个写，每个商品一个事务，一个失败不影响其它），外面的页面轮询，这里把任务画出来：
 *  - 跑的时候：进度条「已处理 3 / 6」，处理完的先列出来；
 *  - 跑完：新建 / 更新 / 跳过 / 失败各几个；这次新建了哪些分类、资源类型，哪些没用上又删掉了；
 *    逐个商品的结果和原因（后端的原话）；新建成功的能点进去看——商品列表里的那个商品、它的计价页和规格页；
 *    更新的逐个本地商品写成功还是失败；自定价商品这次按成本价补了哪些、哪些先没放开、
 *    哪些低于成本（2.6.3.4），一行写几处，点「查看」看明细。
 * 导入不会因为页面关掉而停：再打开这一页会接着显示。
 */
import type {
  BatchAction,
  BatchJob,
  BatchPlanItem,
  BatchUpdate,
} from '#/api/admin-upstream-batch';

import { computed, ref } from 'vue';

import {
  ElAlert,
  ElButton,
  ElProgress,
  ElRadioButton,
  ElRadioGroup,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { KitCard, KitModal, t } from '#/admin/kit';
import { buildSyncSpecsView } from '#/admin/sync-specs-result';
import {
  heldOffline,
  heldOfflineCount,
  jobCounts,
  manualPriceLines,
  needsManualPrice,
  plainWarnings,
  productListTo,
} from '#/admin/upstream-batch';

import SyncSpecsResult from './sync-specs-result.vue';

defineOptions({ name: 'AdminBatchResult' });
const props = defineProps<{
  job: BatchJob;
  /** 取不到进度的原话（最近一次） */
  pollError?: string;
  /** 进度停止自动刷新了：failed 连续取不到 / gone 任务已经不存在 */
  pollStopped?: '' | 'failed' | 'gone';
}>();
const emit = defineEmits<{
  /** 再导一批：回到上游目录 */
  again: [];
  /** 去商品列表；带分类 id 时直接筛到那个分类 */
  products: [categoryId?: number];
  retry: [];
}>();

const ACTION: Record<
  string,
  { text: string; type: 'danger' | 'info' | 'primary' | 'success' }
> = {
  created: { text: '新建成功', type: 'success' },
  failed: { text: '失败', type: 'danger' },
  pending: { text: '排队中', type: 'info' },
  skipped: { text: '跳过', type: 'info' },
  updated: { text: '已更新', type: 'primary' },
};
const PRODUCT_STATUS: Record<number, string> = {
  1: '上架',
  2: '下架',
  3: '草稿',
};

const counts = computed(() => jobCounts(props.job));

/**
 * 更新的自定价商品，这次同步规格时要站长处理的地方：和单个「同步上游规格」的结果是同一批内容。
 * 一行里只写几处要处理、有没有标红的，明细点「查看」在弹窗里看。
 */
const updateView = (u: BatchUpdate) => buildSyncSpecsView(u);
/** 标红的有几处：低于成本、写重了没法收、整项重写 */
const updateDanger = (u: BatchUpdate) => {
  const v = updateView(u);
  return v.belowCost.length + v.unresolved.length + v.rewritten;
};
const detailOf = ref<BatchUpdate | null>(null);
const detailOpen = ref(false);
function openDetail(u: BatchUpdate) {
  detailOf.value = u;
  detailOpen.value = true;
}
const running = computed(() => props.job.status === 'running');
const done = computed(() => props.job.status === 'done');
const percent = computed(() =>
  props.job.total > 0
    ? Math.min(100, Math.floor((props.job.done / props.job.total) * 100))
    : 0,
);
const createdCategories = computed(() => props.job.created_categories ?? []);
const createdTypes = computed(() => props.job.created_resource_types ?? []);
const removed = computed(() => props.job.removed_empty ?? []);
const statusText = computed(() =>
  t(PRODUCT_STATUS[props.job.settings?.status] ?? '下架'),
);
/** 设置是上架、但要先填价格，先按下架建的有几个（product-3） */
const held = computed(() => heldOfflineCount(props.job));
/** 设置是上架时「已经上架」的那句：先按下架建的不算在里面 */
const onlineNote = computed(() => {
  if (props.job.settings?.status !== 1) return '';
  if (held.value <= 0) return t('新建的商品已经是「上架」，客户现在就能买。');
  const online = counts.value.created - held.value;
  return online > 0
    ? t('新建的商品里有 {v1} 个已「上架」，客户现在就能买。', {
        v1: online,
      })
    : '';
});

const filter = ref<'all' | BatchAction>('all');
const FILTERS: BatchAction[] = [
  'created',
  'updated',
  'skipped',
  'failed',
  'pending',
];
const countOf = (a: BatchAction) => Number(props.job.summary?.[a] ?? 0);
const shown = computed(() =>
  filter.value === 'all'
    ? props.job.items
    : props.job.items.filter((it) => it.action === filter.value),
);
const typeText = (it: BatchPlanItem) =>
  [it.group_name, it.type_name || it.type, it.kind_name]
    .filter(Boolean)
    .join(' · ');
/** 新建成功、更新了的商品里有几个有规格要到计价页手填价格 */
const manualCount = computed(
  () =>
    props.job.items.filter(
      (it) =>
        (it.action === 'created' || it.action === 'updated') &&
        needsManualPrice(it),
    ).length,
);
/** 要手填价格的明细显示在哪些行上：写进去了的（新建成功、已更新） */
const showManual = (it: BatchPlanItem) =>
  (it.action === 'created' || it.action === 'updated') && needsManualPrice(it);
/** 「去商品列表」：只新建了一个分类时直接筛到它 */
function goProducts() {
  emit(
    'products',
    createdCategories.value.length === 1
      ? createdCategories.value[0]!.id
      : undefined,
  );
}
</script>

<template>
  <div class="ubr">
    <KitCard>
      <template #header>
        {{
          t('导入 · {v1} · {v2}', {
            v1: job.source.plugin_title,
            v2: job.source.title,
          })
        }}
        <ElTag
          class="ubr-gap"
          disable-transitions
          size="small"
          :type="running ? 'primary' : done ? 'success' : 'danger'"
        >
          {{ running ? t('导入中') : done ? t('导入完成') : t('导入没跑完') }}
        </ElTag>
      </template>

      <div v-if="running" class="ubr-progress">
        <ElProgress :percentage="percent" :stroke-width="10" />
        <div class="ubr-progress-text">
          {{ t('已处理 {v1} / {v2} 个商品', { v1: job.done, v2: job.total }) }}
        </div>
        <p class="ubr-sub">
          {{
            t(
              '按预览的结果逐个写入，一个失败不影响其它。这一页可以关掉，导入照跑，再打开会接着显示。',
            )
          }}
        </p>
      </div>
      <ElAlert
        v-if="pollStopped === 'failed'"
        class="ubr-alert"
        :closable="false"
        show-icon
        :title="
          t('暂时取不到导入的进度，已停止自动刷新（导入仍在后台跑，不受影响）')
        "
        type="warning"
      >
        <div v-if="pollError">{{ pollError }}</div>
        <ElButton size="small" @click="emit('retry')">{{ t('再试') }}</ElButton>
      </ElAlert>
      <ElAlert
        v-if="pollStopped === 'gone'"
        class="ubr-alert"
        :closable="false"
        show-icon
        :title="pollError || t('任务不存在或已过期')"
        type="error"
      >
        {{
          t(
            '已经建好的商品不受影响：重新读上游目录，导过的会标「已导入」，再导默认跳过。',
          )
        }}
      </ElAlert>
      <ElAlert
        v-if="job.error"
        class="ubr-alert"
        :closable="false"
        show-icon
        :title="job.error"
        type="error"
      />

      <template v-if="done">
        <div class="ubr-summary">
          <span class="ubr-stat ubr-stat--created">
            {{ t('新建') }} <b>{{ counts.created }}</b>
          </span>
          <span class="ubr-stat ubr-stat--updated">
            {{ t('更新') }} <b>{{ counts.updated }}</b>
          </span>
          <span class="ubr-stat">
            {{ t('跳过') }} <b>{{ counts.skipped }}</b>
          </span>
          <span
            class="ubr-stat"
            :class="{ 'ubr-stat--bad': counts.failed > 0 }"
          >
            {{ t('失败') }} <b>{{ counts.failed }}</b>
          </span>
        </div>
        <p
          v-if="
            counts.created > 0 && (job.settings?.status !== 1 || onlineNote)
          "
          class="ubr-note"
        >
          {{
            job.settings?.status === 1
              ? onlineNote
              : t(
                  '新建的商品现在是「{v1}」，客户看不到。点进去看过价格、规格和描述，再到商品列表里上架。',
                  { v1: statusText },
                )
          }}
        </p>
        <!-- 设置是上架、但要先填价格的：后端先按下架建了（product-3） -->
        <p v-if="held > 0" class="ubr-held-note">
          {{
            t('{v1} 个商品需先填价格才能上架，已先建为「下架」。', { v1: held })
          }}
        </p>
        <p v-if="manualCount > 0" class="ubr-manual-note">
          {{
            t(
              '{v1} 个商品有规格要到计价页手填价格（下面标红的），不填就等于白送。',
              { v1: manualCount },
            )
          }}
        </p>
        <dl
          v-if="
            createdCategories.length + createdTypes.length + removed.length > 0
          "
          class="ubr-made"
        >
          <template v-if="createdCategories.length > 0">
            <dt>{{ t('这次新建的分类') }}</dt>
            <dd>
              <template v-for="(c, i) in createdCategories" :key="c.id">
                <RouterLink
                  class="ubr-link"
                  target="_blank"
                  :to="productListTo(c.id)"
                >
                  {{ c.name }} </RouterLink
                ><span v-if="i < createdCategories.length - 1">、</span>
              </template>
            </dd>
          </template>
          <template v-if="createdTypes.length > 0">
            <dt>{{ t('这次新建的资源类型') }}</dt>
            <dd>{{ createdTypes.map((x) => x.name).join('、') }}</dd>
          </template>
          <template v-if="removed.length > 0">
            <dt>{{ t('没用上，已经删掉') }}</dt>
            <dd>
              {{ removed.map((x) => x.name).join('、') }}
              <span class="ubr-sub">
                {{ t('（要放进去的商品都没导成，不留空的）') }}
              </span>
            </dd>
          </template>
        </dl>
      </template>
    </KitCard>

    <KitCard>
      <div class="ubr-bar">
        <ElRadioGroup v-model="filter" size="small">
          <ElRadioButton value="all">
            {{ t('全部 {v1}', { v1: job.items.length }) }}
          </ElRadioButton>
          <template v-for="a in FILTERS" :key="a">
            <ElRadioButton v-if="countOf(a) > 0" :value="a">
              {{ t(ACTION[a]!.text) }} {{ countOf(a) }}
            </ElRadioButton>
          </template>
        </ElRadioGroup>
      </div>
      <ElTable
        class="ubr-table"
        :data="shown"
        :empty-text="t('没有商品')"
        row-key="upstream_id"
      >
        <ElTableColumn :label="t('上游商品')" min-width="190">
          <template #default="{ row }: { row: BatchPlanItem }">
            <b>{{ row.name }}</b>
            <div class="ubr-sub">{{ typeText(row) }}</div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('结果')" min-width="240">
          <template #default="{ row }: { row: BatchPlanItem }">
            <ElTag
              disable-transitions
              size="small"
              :type="ACTION[row.action]?.type ?? 'info'"
            >
              {{ t(ACTION[row.action]?.text ?? row.action) }}
            </ElTag>
            <!-- 设置是上架、这个商品要先填价格：实际按下架建了（后端 held_offline） -->
            <ElTag
              v-if="row.action === 'created' && heldOffline(row)"
              class="ubr-gap ubr-held"
              disable-transitions
              size="small"
              type="warning"
            >
              {{ t('先下架（待填价）') }}
            </ElTag>
            <div
              v-if="row.reason"
              class="ubr-reason"
              :class="{ 'is-bad': row.action === 'failed' }"
            >
              {{ row.reason }}
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('本地商品')" min-width="300">
          <template #default="{ row }: { row: BatchPlanItem }">
            <!-- 新建成功：点进去看 -->
            <template v-if="row.action === 'created' && row.product_id">
              <RouterLink
                class="ubr-link"
                target="_blank"
                :to="productListTo(row.category_id, row.name)"
              >
                #{{ row.product_id }} {{ row.name }}
              </RouterLink>
              <div class="ubr-links">
                <RouterLink
                  class="ubr-link"
                  target="_blank"
                  :to="`/catalog/products/${row.product_id}/pricing`"
                >
                  {{ t('计价') }}
                </RouterLink>
                <RouterLink
                  class="ubr-link"
                  target="_blank"
                  :to="`/catalog/products/${row.product_id}/specs`"
                >
                  {{ t('规格') }}
                </RouterLink>
                <span class="ubr-sub">
                  {{ t('规格 {v1} 项', { v1: row.specs ?? 0 })
                  }}<template v-if="row.rules">
                    ·
                    {{ t('组合规则 {v1} 条', { v1: row.rules }) }}</template
                  >
                </span>
              </div>
            </template>
            <!-- 更新：逐个本地商品 -->
            <template v-else-if="(row.updates ?? []).length > 0">
              <div
                v-for="u in row.updates"
                :key="u.product_id"
                class="ubr-update"
              >
                <RouterLink
                  class="ubr-link"
                  target="_blank"
                  :to="
                    productListTo(
                      row.existing?.find((e) => e.id === u.product_id)
                        ?.category_id,
                      u.name,
                    )
                  "
                >
                  #{{ u.product_id }} {{ u.name }}
                </RouterLink>
                <span class="ubr-sub">
                  {{ u.mode === 'follow' ? t('跟随上游') : t('自定价') }}
                </span>
                <span v-if="u.ok" class="ubr-ok">{{ t('已更新') }}</span>
                <RouterLink
                  v-if="showManual(row)"
                  class="ubr-link ubr-gap"
                  target="_blank"
                  :to="`/catalog/products/${u.product_id}/pricing`"
                >
                  {{ t('计价') }}
                </RouterLink>
                <div v-if="u.error" class="ubr-reason is-bad">
                  {{ u.error }}
                </div>
                <div v-else-if="u.note" class="ubr-sub">{{ u.note }}</div>
                <!-- 自定价商品这次同步规格的结果：按成本价补的、先没放开的、低于成本的、后端的提示 -->
                <div
                  v-if="updateView(u).hasDetail"
                  class="ubr-sync"
                  :data-sync-detail="u.product_id"
                >
                  <ElTag
                    v-if="updateDanger(u) > 0"
                    disable-transitions
                    size="small"
                    type="danger"
                  >
                    {{ t('要核对 {v1} 处', { v1: updateDanger(u) }) }}
                  </ElTag>
                  <span v-if="updateView(u).todo > 0" class="ubr-sub">
                    {{
                      t('同步规格后有 {v1} 处要处理', {
                        v1: updateView(u).todo,
                      })
                    }}
                  </span>
                  <span v-else class="ubr-sub">
                    {{
                      t('同步规格时有 {v1} 条提示', {
                        v1: updateView(u).warnings.length,
                      })
                    }}
                  </span>
                  <ElButton
                    link
                    size="small"
                    type="primary"
                    @click="openDetail(u)"
                  >
                    {{ t('查看') }}
                  </ElButton>
                </div>
              </div>
            </template>
            <!-- 跳过的：已经对应的本地商品 -->
            <template v-else-if="(row.existing ?? []).length > 0">
              <div v-for="e in row.existing" :key="e.id">
                <RouterLink
                  class="ubr-link"
                  target="_blank"
                  :to="productListTo(e.category_id, e.name)"
                >
                  #{{ e.id }} {{ e.name }}
                </RouterLink>
                <span class="ubr-sub">
                  {{ e.mode === 'follow' ? t('跟随上游') : t('自定价') }}
                </span>
              </div>
            </template>
            <span v-else class="ubr-sub">—</span>
            <!-- 要手填价格：认后端的 needs_manual_price，明细逐条写规格、原因、缺哪些周期 -->
            <div v-if="showManual(row)" class="ubr-manual">
              <ElTag disable-transitions size="small" type="danger">
                {{ t('要手填价格') }}
              </ElTag>
              <RouterLink
                v-if="row.action === 'created' && row.product_id"
                class="ubr-link ubr-gap"
                target="_blank"
                :to="`/catalog/products/${row.product_id}/pricing`"
              >
                {{ t('去计价页手填') }}
              </RouterLink>
              <div
                v-for="(m, i) in manualPriceLines(row)"
                :key="`m${i}`"
                class="ubr-manual-line"
              >
                <b v-if="m.spec">{{ m.spec }}</b>
                {{ m.reason }}
                <span v-if="m.cycles" class="ubr-manual-cycles">
                  {{ t('缺价的周期：{v1}', { v1: m.cycles }) }}
                </span>
              </div>
            </div>
            <template v-if="row.action === 'created'">
              <div
                v-for="(w, i) in plainWarnings(row)"
                :key="`w${i}`"
                class="ubr-warn"
              >
                {{ w }}
              </div>
            </template>
          </template>
        </ElTableColumn>
      </ElTable>

      <div class="ubr-foot">
        <ElButton :disabled="running" type="primary" @click="goProducts">
          {{ t('去商品列表') }}
        </ElButton>
        <ElButton :disabled="running" @click="emit('again')">
          {{ t('再导一批') }}
        </ElButton>
        <span v-if="running" class="ubr-sub">
          {{ t('导入跑完以后再接着操作') }}
        </span>
      </div>
    </KitCard>

    <!-- 某个更新了的商品，同步规格的明细（和商品列表点「同步上游规格」弹出来的是同一页） -->
    <KitModal
      v-model="detailOpen"
      :title="`${t('同步上游规格')} — ${detailOf?.name ?? ''}`"
      width="min(820px, 96vw)"
    >
      <SyncSpecsResult
        v-if="detailOf"
        :product-id="detailOf.product_id"
        :result="detailOf"
      />
      <template #footer>
        <ElButton type="primary" @click="detailOpen = false">
          {{ t('知道了') }}
        </ElButton>
      </template>
    </KitModal>
  </div>
</template>

<style scoped>
.ubr-gap {
  margin-left: 8px;
}

.ubr-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

p.ubr-sub {
  margin: 6px 0 0;
}

.ubr-alert {
  margin: 10px 0;
}

.ubr-progress-text {
  margin-top: 4px;
  font-size: 13px;
  font-weight: 600;
}

.ubr-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 20px;
  align-items: baseline;
  font-size: 13px;
}

.ubr-stat b {
  margin-left: 2px;
  font-size: 18px;
}

.ubr-stat--created b {
  color: var(--el-color-success);
}

.ubr-stat--updated b {
  color: var(--el-color-primary);
}

.ubr-stat--bad b {
  color: var(--el-color-danger);
}

.ubr-note {
  margin: 10px 0 0;
  font-size: 13px;
}

.ubr-made {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 6px 16px;
  margin: 12px 0 0;
  font-size: 13px;
}

.ubr-made dt {
  color: var(--el-text-color-secondary);
}

.ubr-made dd {
  margin: 0;
  overflow-wrap: anywhere;
}

.ubr-bar {
  margin-bottom: 10px;
}

.ubr-table :deep(td.el-table__cell) {
  vertical-align: top;
}

.ubr-reason {
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-regular);
}

.ubr-reason.is-bad {
  color: var(--el-color-danger);
}

.ubr-link {
  margin-right: 8px;
  color: var(--el-color-primary);
}

.ubr-link:hover {
  text-decoration: underline;
}

.ubr-links {
  margin-top: 2px;
  font-size: 13px;
}

.ubr-sync {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin-top: 2px;
}

.ubr-update + .ubr-update {
  margin-top: 6px;
}

.ubr-ok {
  margin-left: 6px;
  font-size: 12px;
  color: var(--el-color-success);
}

.ubr-manual {
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-color-danger);
}

.ubr-manual-line {
  margin-top: 2px;
}

.ubr-manual-cycles {
  margin-left: 4px;
  color: var(--el-text-color-secondary);
}

.ubr-held-note {
  margin: 6px 0 0;
  font-size: 13px;
  color: var(--el-color-warning-dark-2);
}

.ubr-manual-note {
  margin: 6px 0 0;
  font-size: 13px;
  color: var(--el-color-danger);
}

.ubr-warn {
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-warning-dark-2);
}

.ubr-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  margin-top: 16px;
}

.ubr-foot :deep(.el-button + .el-button) {
  margin-left: 0;
}
</style>

<script lang="ts" setup>
/**
 * 从上游批量导入 · 第四步：预览（需求表 #3）。
 * 预览是后台任务（逐个读上游商品的完整价格、套加价规则算价），外面的页面轮询，这里只管把任务画出来：
 *  - 跑的时候：进度条「已读 3 / 6」，已经读完的商品先列出来，没轮到的写「排队中」；
 *  - 跑完：新建 / 更新 / 跳过 / 不支持 / 失败各几个，会新建几个分类、资源类型；分类和资源类型的安排；
 *    逐个商品每个周期的上游价、售价、毛利（毛利为负标红），规格数，要手填价格的规格标出来，后端的提示照原话列；
 *    更新的商品列出每个本地商品会变几处价；
 *  - 预览跑完 30 分钟内可以导入：倒计时，过期了不让导、提示重新预览；
 *  - 失败的可以一键「取消勾选失败的并重新预览」；确认导入前再问一次。
 * 原因、提示都是后端（上游）的原话。
 */
import type {
  BatchAction,
  BatchJob,
  BatchLocalCategory,
  BatchPlanItem,
} from '#/api/admin-upstream-batch';

import { computed, onBeforeUnmount, ref } from 'vue';

import {
  ElAlert,
  ElButton,
  ElMessageBox,
  ElProgress,
  ElRadioButton,
  ElRadioGroup,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { KitCard, t } from '#/admin/kit';
import {
  categoryOptions,
  categoryPlanText,
  clockText,
  heldOffline,
  jobCounts,
  kindPlanText,
  manualPriceLines,
  needsManualPrice,
  negative,
  plainWarnings,
  previewRemainMs,
  productListTo,
} from '#/admin/upstream-batch';

defineOptions({ name: 'AdminBatchPreview' });
const props = defineProps<{
  /** 正在提交：preview 重新预览 / import 起导入 */
  busy?: '' | 'import' | 'preview';
  canImport?: boolean;
  canPreview?: boolean;
  /** 本站的分类树（把分类 id 写成名字） */
  categories: BatchLocalCategory[];
  /** 起导入被后端拒绝的原话（预览过期、这个上游正在导入……） */
  error?: string;
  job: BatchJob;
  /** 取不到进度的原话（最近一次） */
  pollError?: string;
  /** 进度停止自动刷新了：failed 连续取不到 / gone 任务已经不存在 */
  pollStopped?: '' | 'failed' | 'gone';
}>();
const emit = defineEmits<{
  back: [];
  /** 取消勾选失败的并重新预览 */
  dropFailed: [];
  import: [];
  repreview: [];
  /** 这次预览已经导入过：去看导入结果 */
  result: [];
  retry: [];
}>();

const ACTION: Record<
  string,
  { text: string; type: 'danger' | 'info' | 'primary' | 'success' | 'warning' }
> = {
  create: { text: '新建', type: 'success' },
  failed: { text: '失败', type: 'danger' },
  pending: { text: '排队中', type: 'info' },
  skip: { text: '跳过', type: 'info' },
  unsupported: { text: '不支持', type: 'warning' },
  update: { text: '更新', type: 'primary' },
};
const JOB_STATUS: Record<
  string,
  { text: string; type: 'danger' | 'info' | 'primary' | 'success' }
> = {
  canceled: { text: '已作废', type: 'info' },
  done: { text: '预览完成', type: 'success' },
  failed: { text: '预览失败', type: 'danger' },
  running: { text: '预览中', type: 'primary' },
};
const PRODUCT_STATUS: Record<number, string> = {
  1: '上架',
  2: '下架',
  3: '草稿',
};

const counts = computed(() => jobCounts(props.job));
const running = computed(() => props.job.status === 'running');
const done = computed(() => props.job.status === 'done');
const percent = computed(() =>
  props.job.total > 0
    ? Math.min(100, Math.floor((props.job.done / props.job.total) * 100))
    : 0,
);
const cats = computed(() => categoryOptions(props.categories));

/* ---------- 有效期 ---------- */
const now = ref(Date.now());
const clock = setInterval(() => (now.value = Date.now()), 1000);
onBeforeUnmount(() => clearInterval(clock));
const remain = computed(() => previewRemainMs(props.job, now.value));
const expired = computed(() => remain.value !== null && remain.value <= 0);
const validUntil = computed(() => {
  const d = new Date(props.job.valid_until ?? '');
  if (Number.isNaN(d.getTime())) return '';
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getHours())}:${p(d.getMinutes())}`;
});

/* ---------- 商品表 ---------- */
const filter = ref<'all' | BatchAction>('all');
const FILTERS: BatchAction[] = [
  'create',
  'update',
  'skip',
  'unsupported',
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
/** 这个商品几个周期用的默认配置（一般都一样，只写一次） */
const defaultConfigs = (it: BatchPlanItem) => [
  ...new Set((it.cycles ?? []).map((c) => c.default_config).filter(Boolean)),
];
/** 要新建、要更新的商品里有几个有规格要手填价格（跳过、失败的不会导，不算） */
const manualCount = computed(
  () =>
    props.job.items.filter(
      (it) =>
        (it.action === 'create' || it.action === 'update') &&
        needsManualPrice(it),
    ).length,
);
/**
 * 设置是上架时，新建的商品里有几个要先填价格、导入时会先按下架建（后端预览标的 held_offline，2.6.3.1 product-3）。
 * 老后端没有这个键，是 0。
 */
const heldCount = computed(() =>
  props.job.settings?.status === 1
    ? props.job.items.filter((it) => it.action === 'create' && heldOffline(it))
        .length
    : 0,
);
/** 上游不是按本位币标价：写明汇率 */
const converted = (it: BatchPlanItem) =>
  !!it.convert_rate && Number(it.convert_rate) !== 1;

/* ---------- 导入 ---------- */
const canGo = computed(
  () =>
    done.value &&
    !expired.value &&
    counts.value.todo > 0 &&
    !props.job.import_id,
);
async function confirmImport() {
  const c = counts.value;
  const lines = [
    t('按这次预览的结果导入：新建 {v1} 个商品，更新 {v2} 个。', {
      v1: c.create,
      v2: c.update,
    }),
    c.categoriesToCreate + c.resourceTypesToCreate > 0
      ? t('会新建 {v1} 个分类、{v2} 个资源类型。', {
          v1: c.categoriesToCreate,
          v2: c.resourceTypesToCreate,
        })
      : '',
    c.create > 0 && heldCount.value > 0
      ? t(
          '新建的商品导入后是「上架」，但其中 {v1} 个需先填价格才能上架，会先建为「下架」。',
          { v1: heldCount.value },
        )
      : '',
    c.create > 0 && heldCount.value === 0
      ? t('新建的商品导入后是「{v1}」。', {
          v1: t(PRODUCT_STATUS[props.job.settings?.status] ?? '下架'),
        })
      : '',
    c.skip + c.unsupported + c.failed > 0
      ? t('跳过 {v1} 个、不支持 {v2} 个、失败 {v3} 个，这些不会导。', {
          v1: c.skip,
          v2: c.unsupported,
          v3: c.failed,
        })
      : '',
    manualCount.value > 0
      ? t('其中 {v1} 个商品有规格要导入后到计价页手填价格。', {
          v1: manualCount.value,
        })
      : '',
    t('写进去的价格就是这里看到的价格。'),
  ].filter(Boolean);
  try {
    await ElMessageBox.confirm(lines.join(''), t('确认导入'), {
      cancelButtonText: t('再看看'),
      confirmButtonText: t('确认导入'),
      type: props.job.settings?.status === 1 ? 'warning' : 'info',
    });
  } catch {
    return;
  }
  emit('import');
}
</script>

<template>
  <div class="ubp">
    <KitCard>
      <template #header>
        {{
          t('预览 · {v1} · {v2}', {
            v1: job.source.plugin_title,
            v2: job.source.title,
          })
        }}
        <ElTag
          class="ubp-gap"
          disable-transitions
          size="small"
          :type="JOB_STATUS[job.status]?.type ?? 'info'"
        >
          {{ t(JOB_STATUS[job.status]?.text ?? job.status) }}
        </ElTag>
      </template>

      <!-- 进度 -->
      <div v-if="running" class="ubp-progress">
        <ElProgress :percentage="percent" :stroke-width="10" />
        <div class="ubp-progress-text">
          {{ t('已读 {v1} / {v2} 个商品', { v1: job.done, v2: job.total }) }}
        </div>
        <p class="ubp-sub">
          {{
            t(
              '正在逐个读上游商品的完整价格、算售价。魔方 V10 一个商品要向上游算价几十次，可能要一分钟；这一页可以关掉，任务照跑，再打开会接着显示。',
            )
          }}
        </p>
      </div>
      <ElAlert
        v-if="pollStopped === 'failed'"
        class="ubp-alert"
        :closable="false"
        show-icon
        :title="
          t('暂时取不到预览的进度，已停止自动刷新（预览仍在后台跑，不受影响）')
        "
        type="warning"
      >
        <div v-if="pollError">{{ pollError }}</div>
        <ElButton size="small" @click="emit('retry')">{{ t('再试') }}</ElButton>
      </ElAlert>
      <ElAlert
        v-if="pollStopped === 'gone'"
        class="ubp-alert"
        :closable="false"
        show-icon
        :title="pollError || t('任务不存在或已过期')"
        type="error"
      />
      <ElAlert
        v-if="job.status === 'failed'"
        class="ubp-alert"
        :closable="false"
        show-icon
        :title="t('预览没有跑完')"
        type="error"
      >
        {{ job.error || t('原因未知') }}
      </ElAlert>
      <ElAlert
        v-if="job.status === 'canceled'"
        class="ubp-alert"
        :closable="false"
        show-icon
        :title="
          t(
            '这次预览已经作废：同一个上游又提交了一次新的预览（可能是别的管理员）。请重新预览。',
          )
        "
        type="warning"
      />

      <!-- 汇总 -->
      <template v-if="done">
        <div class="ubp-summary">
          <span class="ubp-stat ubp-stat--create">
            {{ t('新建') }} <b>{{ counts.create }}</b>
          </span>
          <span class="ubp-stat ubp-stat--update">
            {{ t('更新') }} <b>{{ counts.update }}</b>
          </span>
          <span class="ubp-stat">
            {{ t('跳过') }} <b>{{ counts.skip }}</b>
          </span>
          <span class="ubp-stat">
            {{ t('不支持') }} <b>{{ counts.unsupported }}</b>
          </span>
          <span
            class="ubp-stat"
            :class="{ 'ubp-stat--bad': counts.failed > 0 }"
          >
            {{ t('失败') }} <b>{{ counts.failed }}</b>
          </span>
          <span class="ubp-sub">
            {{
              t('会新建 {v1} 个分类、{v2} 个资源类型', {
                v1: counts.categoriesToCreate,
                v2: counts.resourceTypesToCreate,
              })
            }}
          </span>
        </div>
        <p v-if="manualCount > 0" class="ubp-manual-note">
          {{
            t(
              '其中 {v1} 个商品有规格要导入后到计价页手填价格（下面标红的），不填就等于白送。',
              { v1: manualCount },
            )
          }}
        </p>

        <ElAlert
          v-if="job.import_id"
          class="ubp-alert"
          :closable="false"
          show-icon
          :title="t('这次预览已经导入过了，不会再导第二遍。')"
          type="info"
        >
          <ElButton size="small" type="primary" @click="emit('result')">
            {{ t('看导入结果') }}
          </ElButton>
        </ElAlert>
        <ElAlert
          v-else-if="expired"
          class="ubp-alert ubp-expired"
          :closable="false"
          show-icon
          :title="
            t(
              '这次预览已经过了 30 分钟的有效期，上游价格可能变了，不能再按它导入。请重新预览。',
            )
          "
          type="warning"
        />
        <div v-else-if="remain !== null" class="ubp-valid">
          {{
            t('这次预览还能用 {v1}（到 {v2}），过期要重新预览。', {
              v1: clockText(remain),
              v2: validUntil,
            })
          }}
        </div>

        <!-- 分类、资源类型的安排 -->
        <div
          v-if="job.categories.length > 0 || job.kinds.length > 0"
          class="ubp-plans"
        >
          <div v-if="job.categories.length > 0" class="ubp-plan">
            <h4 class="ubp-h">{{ t('上游分组放进哪个分类') }}</h4>
            <table class="ubp-mini">
              <tbody>
                <tr v-for="c in job.categories" :key="c.group_id">
                  <td>
                    {{ c.group_name }}
                    <span class="ubp-sub">
                      {{ t('{v1} 个商品', { v1: c.items }) }}
                    </span>
                  </td>
                  <td>{{ categoryPlanText(c.category, cats) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="job.kinds.length > 0" class="ubp-plan">
            <h4 class="ubp-h">{{ t('商品类型进哪条业务线') }}</h4>
            <table class="ubp-mini">
              <tbody>
                <tr v-for="k in job.kinds" :key="k.kind">
                  <td>{{ k.kind_name }}</td>
                  <td>
                    {{ kindPlanText(k) }}
                    <ElTag
                      v-if="k.mismatch"
                      class="ubp-gap"
                      disable-transitions
                      size="small"
                      type="warning"
                    >
                      {{ t('业务线对不上') }}
                    </ElTag>
                    <div v-if="k.mismatch && k.hint" class="ubp-warn">
                      {{ k.hint }}
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>
    </KitCard>

    <KitCard>
      <div class="ubp-bar">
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
        <span class="ubp-sub">
          {{
            t(
              '上游价、售价是默认配置（每项取第一档 / 最小值）的整机价；档位差价、按量价导入后到商品的计价页看。毛利 = 售价 − 上游价。',
            )
          }}
        </span>
      </div>
      <ElTable
        class="ubp-table"
        :data="shown"
        :empty-text="t('没有商品')"
        row-key="upstream_id"
      >
        <ElTableColumn :label="t('上游商品')" min-width="190">
          <template #default="{ row }: { row: BatchPlanItem }">
            <b>{{ row.name }}</b>
            <div class="ubp-sub">{{ typeText(row) }}</div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('做什么')" min-width="200">
          <template #default="{ row }: { row: BatchPlanItem }">
            <ElTag
              disable-transitions
              size="small"
              :type="ACTION[row.action]?.type ?? 'info'"
            >
              {{ t(ACTION[row.action]?.text ?? row.action) }}
            </ElTag>
            <!-- 设置是上架、这个商品要先填价格：导入时先按下架建（后端 held_offline） -->
            <ElTag
              v-if="row.action === 'create' && heldOffline(row)"
              class="ubp-gap ubp-held"
              disable-transitions
              size="small"
              type="warning"
            >
              {{ t('先下架（待填价）') }}
            </ElTag>
            <div
              v-if="row.reason"
              class="ubp-reason"
              :class="{ 'is-bad': row.action === 'failed' }"
            >
              {{ row.reason }}
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('各周期价格')" min-width="330">
          <template #default="{ row }: { row: BatchPlanItem }">
            <template v-if="(row.cycles ?? []).length > 0">
              <table class="ubp-prices">
                <thead>
                  <tr>
                    <th>{{ t('周期') }}</th>
                    <th>
                      {{ t('上游价')
                      }}<template v-if="row.currency">
                        （{{ row.currency }}）</template
                      >
                    </th>
                    <th>{{ t('售价') }}</th>
                    <th>{{ t('毛利') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="c in row.cycles" :key="c.cycle">
                    <td>{{ c.cycle_name }}</td>
                    <td>{{ c.upstream_price }}</td>
                    <td>
                      <b>{{ c.price }}</b>
                    </td>
                    <td :class="{ 'ubp-neg': negative(c.margin) }">
                      {{ c.margin }}
                    </td>
                  </tr>
                </tbody>
              </table>
              <div v-if="defaultConfigs(row).length > 0" class="ubp-sub">
                {{
                  t('默认配置：{v1}', { v1: defaultConfigs(row).join('；') })
                }}
              </div>
              <div v-if="converted(row)" class="ubp-sub">
                {{
                  t('上游按 {v1} 标价，按汇率 1 {v1} = {v2} 折成本位币再加价', {
                    v1: row.currency,
                    v2: row.convert_rate,
                  })
                }}
              </div>
            </template>
            <!-- 更新已导入的：每个本地商品会怎么变 -->
            <template v-else-if="(row.updates ?? []).length > 0">
              <div
                v-for="u in row.updates"
                :key="u.product_id"
                class="ubp-update"
              >
                <RouterLink
                  class="ubp-link"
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
                <span class="ubp-sub">
                  {{ u.mode === 'follow' ? t('跟随上游') : t('自定价') }}
                </span>
                <span v-if="!u.error" class="ubp-changes">
                  {{
                    u.changes < 0
                      ? t('价格变化导入时再算')
                      : t('价格会变 {v1} 处', { v1: u.changes })
                  }}
                </span>
                <div v-if="u.note" class="ubp-sub">{{ u.note }}</div>
                <div v-if="u.error" class="ubp-reason is-bad">
                  {{ u.error }}
                </div>
              </div>
            </template>
            <span v-else class="ubp-sub">—</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('规格和提示')" min-width="260">
          <template #default="{ row }: { row: BatchPlanItem }">
            <div v-if="row.specs" class="ubp-specs">
              {{
                t('规格 {v1} 项，其中 {v2} 项上游带档位价', {
                  v1: row.specs,
                  v2: row.priced_specs ?? 0,
                })
              }}
            </div>
            <!-- 要手填价格：认后端的 needs_manual_price，明细逐条写规格、原因、缺哪些周期 -->
            <div v-if="needsManualPrice(row)" class="ubp-manual">
              <ElTag disable-transitions size="small" type="danger">
                {{ t('要手填价格') }}
              </ElTag>
              <div
                v-for="(m, i) in manualPriceLines(row)"
                :key="`m${i}`"
                class="ubp-manual-line"
              >
                <b v-if="m.spec">{{ m.spec }}</b>
                {{ m.reason }}
                <span v-if="m.cycles" class="ubp-manual-cycles">
                  {{ t('缺价的周期：{v1}', { v1: m.cycles }) }}
                </span>
              </div>
            </div>
            <div
              v-for="(w, i) in plainWarnings(row)"
              :key="`w${i}`"
              class="ubp-warn"
            >
              {{ w }}
            </div>
            <template
              v-if="row.action === 'skip' || row.action === 'unsupported'"
            >
              <div v-for="e in row.existing ?? []" :key="e.id" class="ubp-sub">
                <RouterLink
                  class="ubp-link"
                  target="_blank"
                  :to="productListTo(e.category_id, e.name)"
                >
                  #{{ e.id }} {{ e.name }}
                </RouterLink>
                {{ e.mode === 'follow' ? t('跟随上游') : t('自定价') }}
              </div>
            </template>
          </template>
        </ElTableColumn>
      </ElTable>

      <ElAlert
        v-if="error"
        class="ubp-alert ubp-error"
        :closable="false"
        show-icon
        :title="t('导入没有开始')"
        type="error"
      >
        {{ error }}
      </ElAlert>
      <div class="ubp-foot">
        <ElButton :disabled="!!busy" @click="emit('back')">
          {{ t('上一步（改设置）') }}
        </ElButton>
        <ElButton
          :disabled="!canPreview || busy === 'import'"
          :loading="busy === 'preview'"
          :type="expired || job.status === 'canceled' ? 'primary' : 'default'"
          @click="emit('repreview')"
        >
          {{ t('重新预览') }}
        </ElButton>
        <ElButton
          v-if="done && counts.failed > 0"
          :disabled="!canPreview || !!busy"
          @click="emit('dropFailed')"
        >
          {{ t('取消勾选失败的并重新预览') }}
        </ElButton>
        <ElButton
          v-if="!job.import_id"
          :disabled="!canImport || !canGo || busy === 'preview'"
          :loading="busy === 'import'"
          type="primary"
          @click="confirmImport"
        >
          {{
            t('确认导入（新建 {v1}、更新 {v2}）', {
              v1: counts.create,
              v2: counts.update,
            })
          }}
        </ElButton>
        <span v-if="!canImport" class="ubp-sub">
          {{ t('没有「商品-批量导入」的权限') }}
        </span>
        <span v-else-if="running" class="ubp-sub">
          {{ t('等预览跑完才能导入') }}
        </span>
        <span v-else-if="done && counts.todo === 0" class="ubp-sub">
          {{ t('预览里没有要新建或更新的商品') }}
        </span>
      </div>
    </KitCard>
  </div>
</template>

<style scoped>
.ubp-gap {
  margin-left: 8px;
}

.ubp-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

p.ubp-sub {
  margin: 6px 0 0;
}

.ubp-alert {
  margin: 10px 0;
}

.ubp-progress-text {
  margin-top: 4px;
  font-size: 13px;
  font-weight: 600;
}

.ubp-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 20px;
  align-items: baseline;
  font-size: 13px;
}

.ubp-stat b {
  margin-left: 2px;
  font-size: 18px;
}

.ubp-stat--create b {
  color: var(--el-color-success);
}

.ubp-stat--update b {
  color: var(--el-color-primary);
}

.ubp-stat--bad b {
  color: var(--el-color-danger);
}

.ubp-valid {
  margin: 10px 0 0;
  font-size: 13px;
}

.ubp-plans {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 32px;
  margin-top: 14px;
}

.ubp-plan {
  flex: 1 1 360px;
  min-width: 0;
}

.ubp-h {
  margin: 0 0 6px;
  font-size: 13px;
  font-weight: 600;
}

.ubp-mini {
  width: 100%;
  font-size: 13px;
  border-collapse: collapse;
}

.ubp-mini td {
  padding: 5px 8px 5px 0;
  vertical-align: top;
  overflow-wrap: anywhere;
  border-top: 1px solid var(--el-border-color-lighter);
}

.ubp-mini td:first-child {
  width: 40%;
}

.ubp-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  align-items: center;
  margin-bottom: 10px;
}

.ubp-table :deep(td.el-table__cell) {
  vertical-align: top;
}

.ubp-reason {
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-regular);
}

.ubp-reason.is-bad {
  color: var(--el-color-danger);
}

.ubp-prices {
  font-size: 13px;
  border-collapse: collapse;
}

.ubp-prices th {
  padding: 0 14px 2px 0;
  font-size: 12px;
  font-weight: 400;
  color: var(--el-text-color-secondary);
  text-align: left;
  white-space: nowrap;
}

.ubp-prices td {
  padding: 1px 14px 1px 0;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.ubp-neg {
  font-weight: 600;
  color: var(--el-color-danger);
}

.ubp-update + .ubp-update {
  margin-top: 6px;
}

.ubp-link {
  margin-right: 6px;
  color: var(--el-color-primary);
}

.ubp-link:hover {
  text-decoration: underline;
}

.ubp-changes {
  margin-left: 6px;
  font-size: 13px;
  font-weight: 600;
}

.ubp-specs {
  font-size: 13px;
}

.ubp-manual {
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-color-danger);
}

.ubp-manual-line {
  margin-top: 2px;
}

.ubp-manual-cycles {
  margin-left: 4px;
  color: var(--el-text-color-secondary);
}

.ubp-manual-note {
  margin: 8px 0 0;
  font-size: 13px;
  color: var(--el-color-danger);
}

.ubp-warn {
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-warning-dark-2);
}

.ubp-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  margin-top: 16px;
}

.ubp-foot :deep(.el-button + .el-button) {
  margin-left: 0;
}
</style>

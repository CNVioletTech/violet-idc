<script lang="ts" setup>
/**
 * 从上游批量导入商品（需求表 #3）。入口在「商品管理」列表顶上，不单独占菜单。
 * 五步：选接入点 → 上游目录里勾商品 → 设置 → 预览 → 导入结果，每一步是 parts/ 下的一个组件，这里管状态和接口：
 *
 *  - 做成独立的页面而不是弹窗：预览和导入是后台任务，一跑可能几分钟，页面关掉任务照跑——
 *    任务 id 记在地址（?job=）和这台浏览器里，刷新、关掉再打开都能接着看；
 *    目录和预览的表又宽又长，弹窗里放不下；也免得点到弹窗外面把勾了半天的东西关掉。
 *    和「计价方案」「规格模板」一样是商品管理下面的子页面，菜单高亮落在「商品管理」上。
 *  - 预览、导入提交后立刻回任务，这里每 1.5 秒取一次进度（admin/job-poll.ts）：切到后台不取、切回来马上取，
 *    任务结束就停；连续取不到停下来给「再试」；任务已经不存在（后端只留 2 小时、重启会清空）照原话提示。
 *  - 导入只把预览的 id 交给后端，写进去的就是预览里看到的那张表；同一个预览重复点导入，后端回同一个任务。
 *  - 出错一律显示后端的 message 原话（上游的报错也在里面）。
 *
 * 接口、字段照后端分支 CNVioletTech/upstream-batch-import（fe2dc589），见 api/admin-upstream-batch.ts。
 */
import type { BatchSettings, ItemOverrides } from '#/admin/upstream-batch';
import type {
  BatchCatalog,
  BatchEndpoint,
  BatchJob,
  BatchLocalCategory,
} from '#/api/admin-upstream-batch';

import {
  computed,
  nextTick,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  watch,
} from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElAlert, ElButton, ElStep, ElSteps } from 'element-plus';

import { createJobPoll } from '#/admin/job-poll';
import { hasPermission, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import {
  buildPreviewBody,
  defaultSettings,
  forgetJob,
  previewRemainMs,
  productListTo,
  pruneSelection,
  recallJob,
  rememberJob,
  selectionFromJob,
  settingsFromJob,
} from '#/admin/upstream-batch';
import {
  BATCH_JOB_GONE,
  getBaseCurrencyCode,
  getBatchCatalog,
  getBatchJob,
  listLocalCategories,
  startBatchImport,
  startBatchPreview,
} from '#/api/admin-upstream-batch';
import { PERMISSION_DENIED } from '#/api/request';

import BatchCatalogStep from './parts/batch-catalog.vue';
import BatchPreviewStep from './parts/batch-preview.vue';
import BatchResultStep from './parts/batch-result.vue';
import BatchSettingsStep from './parts/batch-settings.vue';
import BatchSourceStep from './parts/batch-source.vue';

defineOptions({ name: 'AdminUpstreamBatch' });

const route = useRoute();
const router = useRouter();

const can = {
  categories: hasPermission('admin:product-categories:get'),
  import: hasPermission('admin:products:upstream-batch:import:post'),
  preview: hasPermission('admin:products:upstream-batch:preview:post'),
};

type Step = 'catalog' | 'preview' | 'result' | 'settings' | 'source';
const STEPS: Array<{ key: Step; text: string }> = [
  { key: 'source', text: '选接入点' },
  { key: 'catalog', text: '勾选商品' },
  { key: 'settings', text: '导入设置' },
  { key: 'preview', text: '预览' },
  { key: 'result', text: '导入结果' },
];
const step = ref<Step>('source');
const stepIndex = computed(() => STEPS.findIndex((s) => s.key === step.value));
/**
 * 换了一步就回到页面顶上：每一步的「下一步」都在最底下，不回顶的话新的一步一出来就停在半中间。
 * 滚动的可能是整个窗口，也可能是外壳里的内容区（看后台用哪种布局），两种都管。
 */
const topRef = ref<HTMLElement>();
watch(step, async () => {
  await nextTick();
  for (let el = topRef.value?.parentElement; el; el = el.parentElement)
    if (el.scrollTop > 0) el.scrollTop = 0;
  window.scrollTo?.({ top: 0 });
});

/* ---------- 上游和目录 ---------- */
const source = ref<BatchEndpoint | null>(null);
const catalog = ref<BatchCatalog | null>(null);
const catalogBusy = ref(false);
const catalogError = ref('');
const selected = ref<string[]>([]);
const overrides = ref<ItemOverrides>({});
const settings = ref<BatchSettings>(defaultSettings());

/** 接入点 id 为 0 的是插件的全局配置，要连插件名一起才分得开 */
const sourceKey = (s: null | Pick<BatchEndpoint, 'endpoint_id' | 'plugin'>) =>
  s ? `${s.plugin}#${s.endpoint_id}` : '';
/** 现在这份目录是哪个上游的 */
let catalogOf = '';

async function loadCatalog(refresh = false): Promise<boolean> {
  const s = source.value;
  if (!s) return false;
  catalogBusy.value = true;
  catalogError.value = '';
  try {
    const c = await getBatchCatalog(s, refresh);
    catalog.value = c;
    catalogOf = sourceKey(s);
    // 上游下架了的、变成不支持的，从勾选里去掉
    selected.value = pruneSelection(c, selected.value);
    return true;
  } catch (error: any) {
    catalogError.value = error?.message || t('加载失败');
    return false;
  } finally {
    catalogBusy.value = false;
  }
}

/** 换了一个上游：上一个上游的勾选、设置、任务都不作数了 */
function resetWork() {
  selected.value = [];
  overrides.value = {};
  settings.value = defaultSettings();
  dropJobs();
}

async function openCatalog() {
  if (!source.value) return;
  if (sourceKey(source.value) !== catalogOf) {
    catalog.value = null;
    resetWork();
  }
  if (await loadCatalog(false)) step.value = 'catalog';
}

async function refreshCatalog() {
  if (!(await loadCatalog(true)) && catalogError.value)
    KitMessage.error(catalogError.value);
}

watch(source, () => (catalogError.value = ''));

/* ---------- 设置要用的：本站分类、本位币 ---------- */
const categories = ref<BatchLocalCategory[]>([]);
const categoriesError = ref('');
async function loadCategories() {
  if (!can.categories) {
    categoriesError.value = t('没有「分类与资源类型」的查看权限');
    return;
  }
  try {
    categories.value = await listLocalCategories();
    categoriesError.value = '';
  } catch (error: any) {
    categoriesError.value = error?.message || t('加载失败');
  }
}
const baseCurrency = ref('');

function toSettings() {
  // 每次进设置都重新取：可能刚去分类页建了一个
  loadCategories();
  step.value = 'settings';
}

/* ---------- 预览、导入任务 ---------- */
const previewJob = ref<BatchJob | null>(null);
const importJob = ref<BatchJob | null>(null);
/** 这次预览用的入参：勾选和设置之后有没有变，拿它比 */
const previewedBody = ref('');
const busy = ref<'' | 'import' | 'preview'>('');
/** 后端不收预览 / 导入的原话 */
const previewError = ref('');
const importError = ref('');
/** 进度停止自动刷新了：failed 连续取不到 / gone 任务已经不存在 */
const pollStopped = ref<'' | 'failed' | 'gone'>('');
const pollError = ref('');

/** 现在盯着的任务 */
let watching = '';
const poll = createJobPoll<BatchJob>({
  fetch: () => getBatchJob(watching),
  finished: (job) => job.status !== 'running',
  onError: (error: any) => {
    pollError.value = error?.message || '';
    const code = Number(error?.code);
    // 任务没了、权限被收回：再试也没用
    return code === BATCH_JOB_GONE || code === PERMISSION_DENIED;
  },
  onStop: (why) => {
    pollStopped.value = why === 'done' ? '' : why;
  },
  onUpdate: (job) => {
    if (job.id !== watching) return;
    pollError.value = '';
    if (job.type === 'import') importJob.value = job;
    else previewJob.value = job;
  },
});

/** 地址上的 ?job=：刷新页面、把地址发给别人都能接着看这个任务 */
function setJobQuery(id: string) {
  const query = { ...route.query };
  if (id) query.job = id;
  else delete query.job;
  router.replace({ query });
}

/** 盯住一个任务：记下来，还在跑就开始取进度 */
function watchJob(job: BatchJob) {
  pollStopped.value = '';
  pollError.value = '';
  if (job.type === 'import') importJob.value = job;
  else previewJob.value = job;
  watching = job.id;
  rememberJob(job);
  setJobQuery(job.id);
  if (job.status === 'running') poll.start();
  else poll.stop();
}

function dropJobs() {
  poll.stop();
  watching = '';
  previewJob.value = null;
  importJob.value = null;
  previewedBody.value = '';
  previewError.value = '';
  importError.value = '';
  pollStopped.value = '';
  pollError.value = '';
}

const currentBody = computed(() =>
  source.value && catalog.value
    ? JSON.stringify(
        buildPreviewBody(
          source.value,
          catalog.value,
          selected.value,
          overrides.value,
          settings.value,
        ),
      )
    : '',
);
/** 勾选和设置都没变、刚才那次预览还能用：设置页给一个「回到刚才的预览」 */
const resumable = computed(() => {
  const job = previewJob.value;
  if (!job || job.import_id || currentBody.value !== previewedBody.value)
    return false;
  if (job.status === 'running') return true;
  return (previewRemainMs(job, Date.now()) ?? 0) > 0;
});

async function startPreview() {
  if (!source.value || !catalog.value || busy.value) return;
  const body = buildPreviewBody(
    source.value,
    catalog.value,
    selected.value,
    overrides.value,
    settings.value,
  );
  busy.value = 'preview';
  previewError.value = '';
  importError.value = '';
  try {
    const job = await startBatchPreview(body);
    previewedBody.value = JSON.stringify(body);
    importJob.value = null;
    watchJob(job);
    step.value = 'preview';
  } catch (error: any) {
    // 入参不对、上游读不到：回到设置页，原话显示在按钮上面
    previewError.value = error?.message || t('预览失败');
    step.value = 'settings';
  } finally {
    busy.value = '';
  }
}

/** 预览里失败的商品从勾选里去掉，再预览一次 */
function dropFailedAndPreview() {
  const failed = new Set(
    (previewJob.value?.items ?? [])
      .filter((it) => it.action === 'failed')
      .map((it) => it.upstream_id),
  );
  const left = selected.value.filter((id) => !failed.has(id));
  if (left.length === 0) {
    KitMessage.warning(t('去掉失败的以后一个商品都不剩了，请重新勾选'));
    step.value = 'catalog';
    return;
  }
  selected.value = left;
  startPreview();
}

async function startImport() {
  const job = previewJob.value;
  // busy 挡住连点；就算连点了，同一个预览后端也只回同一个导入任务
  if (!job || busy.value) return;
  busy.value = 'import';
  importError.value = '';
  try {
    const started = await startBatchImport(job.id);
    previewJob.value = { ...job, import_id: started.id };
    watchJob(started);
    step.value = 'result';
  } catch (error: any) {
    importError.value = error?.message || t('导入失败');
  } finally {
    busy.value = '';
  }
}

/** 这次预览已经导入过：去看那个导入任务 */
async function openResult() {
  const id = previewJob.value?.import_id;
  if (!id) return;
  try {
    watchJob(await getBatchJob(id));
    step.value = 'result';
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  }
}

/** 取不到进度后点「再试」 */
function retryPoll() {
  if (!watching) return;
  pollStopped.value = '';
  pollError.value = '';
  poll.start(true);
}

function backToSettings() {
  if (catalog.value) toSettings();
  else step.value = 'source';
}

/** 再导一批：回到上游目录。目录重新取一次——已导入的标记、分类的建议都变了 */
async function again() {
  dropJobs();
  forgetJob();
  setJobQuery('');
  selected.value = [];
  overrides.value = {};
  // 加价、导入后状态留着；每组的分类、每种的资源类型重新按建议来
  settings.value = { ...settings.value, groups: {}, kinds: {} };
  if (!source.value) {
    step.value = 'source';
    return;
  }
  step.value = (await loadCatalog(false)) ? 'catalog' : 'source';
}

function goProducts(categoryId?: number) {
  router.push(productListTo(categoryId));
}

/* ---------- 接着看上次的任务 ---------- */
/** 这台浏览器上次有一个已经跑完的任务：先问要不要接着看（还在跑的直接接着看） */
const offer = ref<BatchJob | null>(null);

/** 把一个任务（和它那一对预览 / 导入）摆回页面上，勾选和设置也从预览里还原 */
async function showJob(job: BatchJob) {
  offer.value = null;
  let pre: BatchJob | null = job.type === 'preview' ? job : null;
  let imp: BatchJob | null = job.type === 'import' ? job : null;
  try {
    if (imp?.preview_id) pre = await getBatchJob(imp.preview_id);
    else if (pre?.import_id) imp = await getBatchJob(pre.import_id);
  } catch {
    /* 另一半已经不在了：只显示手上这一个 */
  }
  source.value = { ...job.source, base_url: '', enabled: true };
  catalog.value = null;
  resetWork();
  // 预览里把分类 id 写成名字要用
  loadCategories();
  // 目录取不到（上游这会儿连不上）不妨碍看任务，只是不能回去改设置
  if ((await loadCatalog(false)) && catalog.value && pre) {
    const s = selectionFromJob(pre, catalog.value);
    selected.value = s.selected;
    overrides.value = s.overrides;
    settings.value = settingsFromJob(pre, catalog.value);
    previewedBody.value = currentBody.value;
  }
  catalogError.value = '';
  previewJob.value = pre;
  if (imp) {
    watchJob(imp);
    step.value = 'result';
  } else if (pre) {
    watchJob(pre);
    step.value = 'preview';
  }
}

async function restore() {
  const fromUrl = typeof route.query.job === 'string' ? route.query.job : '';
  const id = fromUrl || recallJob()?.id;
  if (!id) return;
  let job: BatchJob;
  try {
    job = await getBatchJob(id);
  } catch (error: any) {
    // 任务已经不在了：从头开始。地址上明说要看它的，告诉一声为什么没有
    forgetJob();
    if (fromUrl) {
      setJobQuery('');
      KitMessage.warning(error?.message || t('任务不存在或已过期'));
    }
    return;
  }
  // 这期间管理员已经自己往下走了（读了目录）：不打扰
  if (step.value !== 'source' || catalogBusy.value) return;
  if (fromUrl || job.status === 'running') await showJob(job);
  else offer.value = job;
}

function declineOffer() {
  offer.value = null;
  forgetJob();
}

onMounted(() => {
  restore();
  getBaseCurrencyCode()
    .then((v) => (baseCurrency.value = v))
    .catch(() => {
      /* 取不到本位币：固定加价的单位写「本位币」 */
    });
});
// 多页签栏里这一页被换下去时先不取进度，换回来马上取
onActivated(() => poll.resume());
onDeactivated(() => poll.pause());
onBeforeUnmount(() => poll.stop());
</script>

<template>
  <KitPage>
    <template #crumb>
      <RouterLink to="/catalog/products">{{ t('商品管理') }}</RouterLink>
      <span>/</span>
      <b>{{ t('从上游批量导入') }}</b>
    </template>

    <div ref="topRef"></div>
    <KitCard class="ub-steps">
      <ElSteps :active="stepIndex" align-center finish-status="success">
        <ElStep v-for="s in STEPS" :key="s.key" :title="t(s.text)" />
      </ElSteps>
    </KitCard>

    <ElAlert
      v-if="offer && step === 'source'"
      class="ub-offer"
      :closable="false"
      show-icon
      :title="
        offer.type === 'import'
          ? t('上次在这台浏览器上做的导入（{v1} · {v2}）还查得到', {
              v1: offer.source.plugin_title,
              v2: offer.source.title,
            })
          : t('上次在这台浏览器上做的预览（{v1} · {v2}）还查得到', {
              v1: offer.source.plugin_title,
              v2: offer.source.title,
            })
      "
      type="info"
    >
      <ElButton size="small" type="primary" @click="showJob(offer)">
        {{ t('接着看') }}
      </ElButton>
      <ElButton size="small" @click="declineOffer">{{ t('不用了') }}</ElButton>
    </ElAlert>

    <BatchSourceStep
      v-if="step === 'source'"
      v-model="source"
      :busy="catalogBusy"
      :error="catalogError"
      @next="openCatalog"
    />
    <BatchCatalogStep
      v-else-if="step === 'catalog' && catalog"
      v-model:overrides="overrides"
      v-model:selected="selected"
      :catalog="catalog"
      :loading="catalogBusy"
      @back="step = 'source'"
      @next="toSettings"
      @refresh="refreshCatalog"
    />
    <BatchSettingsStep
      v-else-if="step === 'settings' && catalog"
      v-model:settings="settings"
      :base-currency="baseCurrency"
      :busy="busy === 'preview'"
      :can-preview="can.preview"
      :catalog="catalog"
      :categories="categories"
      :categories-error="categoriesError"
      :error="previewError"
      :overrides="overrides"
      :resumable="resumable"
      :selected="selected"
      @back="step = 'catalog'"
      @preview="startPreview"
      @resume="step = 'preview'"
    />
    <BatchPreviewStep
      v-else-if="step === 'preview' && previewJob"
      :busy="busy"
      :can-import="can.import"
      :can-preview="can.preview && !!catalog"
      :categories="categories"
      :error="importError"
      :job="previewJob"
      :poll-error="pollError"
      :poll-stopped="pollStopped"
      @back="backToSettings"
      @drop-failed="dropFailedAndPreview"
      @import="startImport"
      @repreview="startPreview"
      @result="openResult"
      @retry="retryPoll"
    />
    <BatchResultStep
      v-else-if="step === 'result' && importJob"
      :job="importJob"
      :poll-error="pollError"
      :poll-stopped="pollStopped"
      @again="again"
      @products="goProducts"
      @retry="retryPoll"
    />
  </KitPage>
</template>

<style scoped>
.ub-steps :deep(.el-step__title) {
  font-size: 14px;
}

.ub-offer {
  margin-top: 12px;
}

.ub-offer :deep(.el-button) {
  margin-top: 6px;
}
</style>

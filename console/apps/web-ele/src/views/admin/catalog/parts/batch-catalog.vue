<script lang="ts" setup>
/**
 * 从上游批量导入 · 第二步：上游目录，勾要导的商品（需求表 #3）。
 * 左边是上游的分组（魔方 V10 的二级分组、老财务的商品分组，没分组的归「未分组」），右边是商品。
 * 能单个勾、整组勾（点分组前面的框）、全选（「全部分组」前面的框）：
 *  - 不支持跟随导入的商品（魔方 V10 的通用产品、免费 / 一次性付费的……）勾不了，原因直接写在行里；
 *  - 已导入过的标出来并列出对应的本地商品，可以勾：勾了按下一步「已导入的商品」的设置跳过或更新。
 * 没导入过的商品可以改导入后的名字、改归到哪种业务线。
 */
import type { ItemOverrides } from '#/admin/upstream-batch';
import type {
  BatchCatalog,
  BatchCatalogGroup,
  BatchCatalogItem,
  BatchKind,
} from '#/api/admin-upstream-batch';

import { computed, reactive, ref, watch } from 'vue';

import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElOption,
  ElSelect,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { KitCard, t } from '#/admin/kit';
import {
  BATCH_KINDS,
  BATCH_MAX_ITEMS,
  BATCH_NAME_MAX,
  checkState,
  countSelection,
  importable,
  isImported,
  kindNames,
  kindOf,
  normKind,
  productListTo,
  toggleItems,
} from '#/admin/upstream-batch';

defineOptions({ name: 'AdminBatchCatalog' });
const props = defineProps<{
  catalog: BatchCatalog;
  /** 正在重新读目录 */
  loading?: boolean;
  /** 单个商品改的名字、业务线种类 */
  overrides: ItemOverrides;
  /** 勾选的上游商品 id */
  selected: string[];
}>();
const emit = defineEmits<{
  back: [];
  next: [];
  refresh: [];
  'update:overrides': [value: ItemOverrides];
  'update:selected': [value: string[]];
}>();

const PRODUCT_STATUS: Record<number, string> = {
  1: '上架',
  2: '下架',
  3: '草稿',
};

const picked = computed(() => new Set(props.selected));
const count = computed(() => countSelection(props.catalog, props.selected));
const names = computed(() => kindNames(props.catalog));

/** 每个分组里的商品 */
const itemsOf = computed(() => {
  const m = new Map<string, BatchCatalogItem[]>();
  for (const it of props.catalog.items) {
    const list = m.get(it.group_id);
    if (list) list.push(it);
    else m.set(it.group_id, [it]);
  }
  return m;
});

/** 分组名：有上一级的写成「一级 / 二级」 */
const groupTitle = (g: BatchCatalogGroup) =>
  g.parent_name ? `${g.parent_name} / ${g.name}` : g.name;
const groupTitles = computed(
  () => new Map(props.catalog.groups.map((g) => [g.id, groupTitle(g)])),
);

/** 看哪个分组；空 = 全部 */
const activeGroup = ref('');
const keyword = ref('');
// 换了上游、刷新后那个分组没了：回到全部
watch(
  () => props.catalog,
  (c) => {
    if (!c.groups.some((g) => g.id === activeGroup.value))
      activeGroup.value = '';
  },
);

const shown = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  return props.catalog.items.filter(
    (it) =>
      (!activeGroup.value || it.group_id === activeGroup.value) &&
      (!kw ||
        it.name.toLowerCase().includes(kw) ||
        (props.overrides[it.id]?.name ?? '').toLowerCase().includes(kw)),
  );
});

const allState = computed(() => checkState(props.catalog.items, picked.value));
const shownState = computed(() => checkState(shown.value, picked.value));
const groupState = (g: BatchCatalogGroup) =>
  checkState(itemsOf.value.get(g.id) ?? [], picked.value);
/** 这一组有没有能勾的 */
const groupCan = (g: BatchCatalogGroup) =>
  (itemsOf.value.get(g.id) ?? []).some((it) => importable(it));
const anyCan = computed(() => props.catalog.items.some((it) => importable(it)));

function toggle(items: BatchCatalogItem[], on: boolean) {
  emit(
    'update:selected',
    toggleItems(props.catalog, props.selected, items, on),
  );
}
/** 点分组（或全部、当前列表）前面的框：没勾全就勾全，勾全了就去掉 */
function flip(items: BatchCatalogItem[]) {
  toggle(items, checkState(items, picked.value) !== 'all');
}
/** 只留没导入过的：上游加了新商品、回来补导时用 */
function pickFresh() {
  emit(
    'update:selected',
    props.catalog.items
      .filter((it) => importable(it) && !isImported(it))
      .map((it) => it.id),
  );
}

const fetchedAt = computed(() => {
  const d = new Date(props.catalog.fetched_at);
  if (Number.isNaN(d.getTime())) return props.catalog.fetched_at;
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
});

const priceText = (it: BatchCatalogItem) =>
  it.price
    ? `${it.price}${props.catalog.currency ? ` ${props.catalog.currency}` : ''}${it.cycle ? ` / ${it.cycle}` : ''}`
    : '—';
const nameOf = (it: BatchCatalogItem) =>
  props.overrides[it.id]?.name || it.name;
const renamed = (it: BatchCatalogItem) =>
  !!props.overrides[it.id]?.name && props.overrides[it.id]!.name !== it.name;
const kindChanged = (it: BatchCatalogItem) =>
  kindOf(it, props.overrides) !== normKind(it.kind);
const kindText = (it: BatchCatalogItem) =>
  kindChanged(it)
    ? names.value[kindOf(it, props.overrides)]
    : it.kind_name || names.value[normKind(it.kind)];

/* ---------- 改单个商品的名字、业务线 ---------- */
const editing = ref<BatchCatalogItem | null>(null);
const editForm = reactive({ kind: 'generic' as BatchKind, name: '' });
const editOpen = computed({
  get: () => !!editing.value,
  set: (v) => {
    if (!v) editing.value = null;
  },
});
function openEdit(it: BatchCatalogItem) {
  editing.value = it;
  editForm.name = nameOf(it);
  editForm.kind = kindOf(it, props.overrides);
}
function saveEdit() {
  const it = editing.value;
  if (!it) return;
  const name = editForm.name.trim();
  const next = { ...props.overrides };
  const o = {
    ...(name && name !== it.name.trim() ? { name } : {}),
    ...(editForm.kind === normKind(it.kind) ? {} : { kind: editForm.kind }),
  };
  if (Object.keys(o).length > 0) next[it.id] = o;
  else delete next[it.id];
  emit('update:overrides', next);
  editing.value = null;
}
</script>

<template>
  <KitCard>
    <template #header>
      {{
        t('{v1} · {v2} 的商品', {
          v1: catalog.source.plugin_title,
          v2: catalog.source.title,
        })
      }}
    </template>
    <template #extra>
      <span class="ubc-sub">
        {{ t('目录读取于 {v1}', { v1: fetchedAt }) }}
      </span>
      <ElButton :loading="loading" size="small" @click="emit('refresh')">
        {{ t('刷新目录') }}
      </ElButton>
    </template>

    <ElAlert
      v-for="(w, i) in catalog.warnings"
      :key="i"
      class="ubc-alert"
      :closable="false"
      show-icon
      :title="w"
      type="warning"
    />
    <p class="ubc-sub ubc-lead">
      {{
        t(
          '上游目录缓存 10 分钟，上游刚改过商品就点「刷新目录」。标价是上游目录上的标价，仅供参考；导入时会逐个读上游的完整价格重新算。',
        )
      }}
    </p>

    <div v-loading="loading" class="ubc-layout">
      <!-- 左：上游分组 -->
      <div class="ubc-groups">
        <div
          class="ubc-group"
          :class="{ 'is-active': activeGroup === '' }"
          @click="activeGroup = ''"
        >
          <ElCheckbox
            :aria-label="t('全选')"
            :disabled="!anyCan"
            :indeterminate="allState === 'some'"
            :model-value="allState === 'all'"
            @change="flip(catalog.items)"
            @click.stop
          />
          <div class="ubc-group-main">
            <div class="ubc-group-name">{{ t('全部分组') }}</div>
            <div class="ubc-sub">
              {{ t('共 {v1} 个商品', { v1: catalog.items.length }) }}
            </div>
          </div>
        </div>
        <div
          v-for="g in catalog.groups"
          :key="g.id"
          class="ubc-group"
          :class="{ 'is-active': activeGroup === g.id }"
          @click="activeGroup = g.id"
        >
          <ElCheckbox
            :aria-label="t('整组勾选')"
            :disabled="!groupCan(g)"
            :indeterminate="groupState(g) === 'some'"
            :model-value="groupState(g) === 'all'"
            @change="flip(itemsOf.get(g.id) ?? [])"
            @click.stop
          />
          <div class="ubc-group-main">
            <div class="ubc-group-name" :title="groupTitle(g)">
              {{ groupTitle(g) }}
            </div>
            <div class="ubc-sub">
              {{ t('共 {v1} 个', { v1: g.count }) }}
              <template v-if="g.imported > 0">
                · {{ t('已导入 {v1}', { v1: g.imported }) }}
              </template>
              <template v-if="g.unsupported > 0">
                · {{ t('不支持 {v1}', { v1: g.unsupported }) }}
              </template>
            </div>
          </div>
        </div>
      </div>

      <!-- 右：商品 -->
      <div class="ubc-items">
        <div class="ubc-bar">
          <ElInput
            v-model="keyword"
            clearable
            :placeholder="t('按商品名称找')"
            style="width: 200px"
          />
          <span class="ubc-picked">
            {{ t('已选 {v1} 个', { v1: count.total }) }}
            <span v-if="count.total > 0" class="ubc-sub">
              {{
                t('（没导入过的 {v1} 个，已导入过的 {v2} 个）', {
                  v1: count.fresh,
                  v2: count.existing,
                })
              }}
            </span>
          </span>
          <ElButton link type="primary" @click="pickFresh">
            {{ t('只选没导入过的') }}
          </ElButton>
          <ElButton
            :disabled="count.total === 0"
            link
            type="primary"
            @click="emit('update:selected', [])"
          >
            {{ t('清空') }}
          </ElButton>
        </div>
        <ElTable
          :data="shown"
          :empty-text="t('没有商品')"
          max-height="560"
          row-key="id"
          size="small"
        >
          <ElTableColumn align="center" width="48">
            <template #header>
              <ElCheckbox
                :aria-label="t('勾选当前列出的')"
                :disabled="!shown.some((it) => importable(it))"
                :indeterminate="shownState === 'some'"
                :model-value="shownState === 'all'"
                @change="flip(shown)"
              />
            </template>
            <template #default="{ row }: { row: BatchCatalogItem }">
              <ElCheckbox
                :aria-label="row.name"
                :disabled="!importable(row)"
                :model-value="picked.has(row.id)"
                @change="toggle([row], !picked.has(row.id))"
              />
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('上游商品')" min-width="200">
            <template #default="{ row }: { row: BatchCatalogItem }">
              <span :class="{ 'ubc-off': !importable(row) }">
                {{ nameOf(row) }}
              </span>
              <ElButton
                v-if="importable(row) && !isImported(row)"
                class="ubc-edit"
                link
                size="small"
                type="primary"
                @click="openEdit(row)"
              >
                {{ t('改') }}
              </ElButton>
              <div v-if="renamed(row)" class="ubc-sub">
                {{ t('上游叫「{v1}」', { v1: row.name }) }}
              </div>
              <div
                v-if="activeGroup === '' && groupTitles.get(row.group_id)"
                class="ubc-sub"
              >
                {{ groupTitles.get(row.group_id) }}
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('类型')" min-width="120">
            <template #default="{ row }: { row: BatchCatalogItem }">
              {{ row.type_name || row.type || '—' }}
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('业务线')" min-width="110">
            <template #default="{ row }: { row: BatchCatalogItem }">
              {{ kindText(row) }}
              <div v-if="kindChanged(row)" class="ubc-sub">
                {{ t('改过，上游归在「{v1}」', { v1: row.kind_name }) }}
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('上游标价（仅供参考）')" min-width="150">
            <template #default="{ row }: { row: BatchCatalogItem }">
              {{ priceText(row) }}
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('状态')" min-width="260">
            <template #default="{ row }: { row: BatchCatalogItem }">
              <template v-if="!importable(row)">
                <ElTag disable-transitions size="small" type="danger">
                  {{ t('不支持') }}
                </ElTag>
                <div class="ubc-why">{{ row.unsupported }}</div>
              </template>
              <template v-else-if="isImported(row)">
                <ElTag disable-transitions size="small" type="warning">
                  {{ t('已导入') }}
                </ElTag>
                <div v-for="p in row.imported" :key="p.id" class="ubc-linked">
                  <RouterLink
                    class="ubc-link"
                    target="_blank"
                    :to="productListTo(p.category_id, p.name)"
                  >
                    #{{ p.id }} {{ p.name }}
                  </RouterLink>
                  <span class="ubc-sub">
                    {{ p.mode === 'follow' ? t('跟随上游') : t('自定价') }}
                    ·
                    {{ t(PRODUCT_STATUS[p.status] ?? String(p.status)) }}
                  </span>
                </div>
              </template>
              <span v-else class="ubc-ok">{{ t('可导入') }}</span>
            </template>
          </ElTableColumn>
        </ElTable>
      </div>
    </div>

    <ElAlert
      v-if="count.total > BATCH_MAX_ITEMS"
      class="ubc-alert"
      :closable="false"
      show-icon
      :title="
        t('一次最多导入 {v1} 个商品，现在勾了 {v2} 个，请分批', {
          v1: BATCH_MAX_ITEMS,
          v2: count.total,
        })
      "
      type="error"
    />
    <div class="ubc-foot">
      <ElButton @click="emit('back')">{{ t('上一步') }}</ElButton>
      <ElButton
        :disabled="count.total === 0 || count.total > BATCH_MAX_ITEMS"
        type="primary"
        @click="emit('next')"
      >
        {{ t('下一步：设置') }}
      </ElButton>
      <span v-if="count.total === 0" class="ubc-sub">
        {{ t('先勾上要导的商品') }}
      </span>
    </div>

    <!-- 改单个商品导入后的名字、归到哪种业务线 -->
    <ElDialog
      v-model="editOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="t('改导入后的名字和业务线')"
      width="min(520px, 96vw)"
    >
      <ElForm v-if="editing" label-width="110px">
        <ElFormItem :label="t('上游商品')">
          <span>{{ editing.name }}</span>
        </ElFormItem>
        <ElFormItem :label="t('导入后的名字')">
          <ElInput
            v-model="editForm.name"
            :maxlength="BATCH_NAME_MAX"
            :placeholder="editing.name"
          />
          <div class="ubc-sub">{{ t('留空就用上游的名字。') }}</div>
        </ElFormItem>
        <ElFormItem :label="t('业务线')">
          <ElSelect v-model="editForm.kind" style="width: 220px">
            <ElOption
              v-for="k in BATCH_KINDS"
              :key="k"
              :label="names[k]"
              :value="k"
            />
          </ElSelect>
          <div class="ubc-sub">
            {{
              t(
                '上游把它归在「{v1}」。改了以后，这个商品按下一步里那种业务线选的资源类型导入。',
                { v1: editing.kind_name || names[normKind(editing.kind)] },
              )
            }}
          </div>
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="editing = null">{{ t('取消') }}</ElButton>
        <ElButton type="primary" @click="saveEdit">{{ t('确定') }}</ElButton>
      </template>
    </ElDialog>
  </KitCard>
</template>

<style scoped>
.ubc-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.ubc-lead {
  margin: 0 0 12px;
}

.ubc-alert {
  margin: 0 0 10px;
}

.ubc-layout {
  display: flex;
  gap: 16px;
  align-items: flex-start;
}

.ubc-groups {
  flex: 0 0 260px;
  max-height: 610px;
  overflow: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
}

.ubc-group {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  padding: 8px 10px;
  cursor: pointer;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.ubc-group:last-child {
  border-bottom: 0;
}

.ubc-group:hover {
  background: var(--el-fill-color-light);
}

.ubc-group.is-active {
  background: var(--el-color-primary-light-9);
}

.ubc-group :deep(.el-checkbox) {
  height: 20px;
}

.ubc-group-main {
  min-width: 0;
}

.ubc-group-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  font-weight: 600;
  line-height: 20px;
  white-space: nowrap;
}

.ubc-items {
  flex: 1;
  min-width: 0;
}

.ubc-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  margin-bottom: 8px;
}

.ubc-bar :deep(.el-button + .el-button) {
  margin-left: 0;
}

.ubc-picked {
  font-size: 13px;
  font-weight: 600;
}

.ubc-picked .ubc-sub {
  font-weight: 400;
}

.ubc-edit {
  margin-left: 4px;
}

.ubc-off {
  color: var(--el-text-color-secondary);
}

.ubc-why {
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-danger);
  white-space: normal;
}

.ubc-ok {
  font-size: 12px;
  color: var(--el-color-success);
}

.ubc-linked {
  margin-top: 2px;
  line-height: 1.5;
}

.ubc-link {
  margin-right: 6px;
  color: var(--el-color-primary);
}

.ubc-link:hover {
  text-decoration: underline;
}

.ubc-foot {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-top: 16px;
}

.ubc-foot :deep(.el-button + .el-button) {
  margin-left: 0;
}

/* 窄屏：分组放到商品上面 */
@media (width <= 900px) {
  .ubc-layout {
    flex-direction: column;
  }

  .ubc-groups {
    flex: none;
    width: 100%;
    max-height: 220px;
  }

  .ubc-items {
    width: 100%;
  }
}
</style>

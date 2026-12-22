<script lang="ts" setup>
/**
 * 从上游批量导入 · 第三步：设置（需求表 #3）。一屏表单：
 *  - 分类：每个有要新建商品的上游分组一行——新建分类（名字可改、可选上级）或并到已有分类，默认用后端的建议；
 *  - 业务线：要新建的商品里每种类型一行——用已有资源类型或新建，默认用后端的建议；
 *    选的资源类型归在别的业务线（对不上）时醒目地标出来，给一键改成新建；
 *  - 加价规则：整批统一一条，和单个导入向导的那一块一样；
 *  - 导入后状态：默认下架；
 *  - 已导入的商品：跳过（默认）/ 更新价格和规格，后者可勾「加价规则也换成这次的」。
 * 点「开始预览」前先在页面上核一遍，后端同样会核，后端报的错照原话显示在按钮上面。
 */
import type {
  BatchSettings,
  GroupRow,
  GroupSetting,
  ItemOverrides,
  KindRow,
  KindSetting,
} from '#/admin/upstream-batch';
import type {
  BatchCatalog,
  BatchLocalCategory,
} from '#/api/admin-upstream-batch';

import { computed, ref, watch } from 'vue';

import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElInput,
  ElOption,
  ElRadio,
  ElRadioGroup,
  ElSelect,
} from 'element-plus';

import { KitCard, t } from '#/admin/kit';
import {
  BATCH_NAME_MAX,
  categoryOptions,
  countSelection,
  defaultResourceTypeName,
  ensureSettings,
  kindMismatchHint,
  planRows,
  settingsProblems,
} from '#/admin/upstream-batch';

defineOptions({ name: 'AdminBatchSettings' });
const props = defineProps<{
  /** 本位币（固定加价的单位），取不到时为空 */
  baseCurrency?: string;
  /** 正在提交预览 */
  busy?: boolean;
  /** 有「批量导入预览」的权限点 */
  canPreview?: boolean;
  catalog: BatchCatalog;
  /** 本站的分类树 */
  categories: BatchLocalCategory[];
  /** 分类列表取不到的原话 */
  categoriesError?: string;
  /** 后端不收这次预览的原话（入参不对、上游读不到……） */
  error?: string;
  overrides: ItemOverrides;
  /** 勾选和设置都没变、刚才那次预览还能用：给一个「回到刚才的预览」 */
  resumable?: boolean;
  selected: string[];
}>();
const emit = defineEmits<{ back: []; preview: []; resume: [] }>();
/** 表单值。外面传进来的是同一个对象，这里直接改它里面的字段 */
const settings = defineModel<BatchSettings>('settings', { required: true });

const rows = computed(() =>
  planRows(props.catalog, props.selected, props.overrides),
);
const count = computed(() => countSelection(props.catalog, props.selected));
// 新出现的行补上默认值（后端的建议）；已经有值的不动
watch(rows, (r) => ensureSettings(settings.value, r, props.catalog), {
  immediate: true,
});

const groupOf = (r: GroupRow): GroupSetting =>
  settings.value.groups[r.group.id]!;
const kindOfRow = (r: KindRow): KindSetting => settings.value.kinds[r.kind]!;
const groupTitle = (r: GroupRow) =>
  r.group.parent_name
    ? `${r.group.parent_name} / ${r.group.name}`
    : r.group.name;

/* ---------- 分类 ---------- */
const cats = computed(() => categoryOptions(props.categories));
const topCats = computed(() => cats.value.filter((c) => c.top));
/** 分类列表里没有的（列表没取到、或者不止 100 个）：把后端建议的那个补进下拉，至少认得出选的是谁 */
const catOptionsFor = (r: GroupRow) => {
  const plan = r.group.category;
  const id = groupOf(r).category_id;
  if (id > 0 && !cats.value.some((c) => c.id === id))
    return [
      {
        id,
        path:
          plan.action === 'existing' && plan.category_id === id
            ? plan.name
            : `#${id}`,
        top: false,
      },
      ...cats.value,
    ];
  return cats.value;
};
const topOptionsFor = (r: GroupRow) => {
  const p = groupOf(r).parent;
  if (typeof p === 'number' && p > 0 && !topCats.value.some((c) => c.id === p))
    return [{ id: p, path: `#${p}`, top: true }, ...topCats.value];
  return topCats.value;
};
/** 上级下拉的取值：0 不挂 / 一级分类的 id / 'new' 新建一级分类（名字另填） */
const NEW_PARENT = 'new';
const parentChoice = (s: GroupSetting) =>
  typeof s.parent === 'string' ? NEW_PARENT : s.parent;
function setParent(r: GroupRow, v: number | string) {
  const s = groupOf(r);
  if (v === NEW_PARENT)
    // 默认叫上游一级分组的名字
    s.parent =
      typeof s.parent === 'string' ? s.parent : (r.group.parent_name ?? '');
  else s.parent = Number(v) || 0;
}

/* ---------- 业务线 ---------- */
const rtLabel = (rt: BatchCatalog['resource_types'][number]) =>
  t('{v1}（业务线：{v2}）', { v1: rt.name, v2: rt.line_name || t('未归线') }) +
  (rt.status === 1 ? '' : t('（已停用）'));
const mismatchOf = (r: KindRow) =>
  kindMismatchHint(r.kind, r.kind_name, kindOfRow(r), props.catalog);
function useNewResourceType(r: KindRow) {
  const s = kindOfRow(r);
  s.action = 'create';
  if (!s.name.trim())
    s.name = defaultResourceTypeName(props.catalog.source, r.kind_name);
}

/* ---------- 提交 ---------- */
/** 点了预览以后页面上核出来的问题 */
const problems = ref<string[]>([]);
function submit() {
  problems.value = settingsProblems(settings.value, rows.value, props.catalog);
  if (problems.value.length === 0) emit('preview');
}
// 改了设置就把上次核出来的问题收起来（再点预览会重新核）
watch(
  () => JSON.stringify(settings.value),
  () => {
    if (problems.value.length > 0) problems.value = [];
  },
);
</script>

<template>
  <div class="ubt">
    <KitCard>
      <template #header>
        {{
          t('这次勾了 {v1} 个商品：要新建 {v2} 个，已导入过 {v3} 个', {
            v1: count.total,
            v2: count.fresh,
            v3: count.existing,
          })
        }}
      </template>

      <!-- 分类 -->
      <h3 class="ubt-h">{{ t('上游分组放进哪个分类') }}</h3>
      <p class="ubt-sub">
        {{
          t(
            '每个有要新建商品的上游分组选一种：新建一个分类（名字可以改，可以挂到一级分类下面），或者并到本站已有的分类。分类导入时用到才建；组里的商品全失败时，新建的分类会自动删掉。',
          )
        }}
      </p>
      <ElAlert
        v-if="categoriesError"
        class="ubt-alert"
        :closable="false"
        show-icon
        :title="
          t(
            '读不到本站的分类列表（{v1}）：下面只能按后端的建议来，或者新建分类。',
            { v1: categoriesError },
          )
        "
        type="warning"
      />
      <p v-if="rows.groups.length === 0" class="ubt-none">
        {{ t('这次没有要新建的商品，不用选分类。') }}
      </p>
      <div
        v-for="r in rows.groups"
        :key="r.group.id"
        class="ubt-row"
        :data-group="r.group.id"
      >
        <div class="ubt-row-head">
          <b>{{ groupTitle(r) }}</b>
          <span class="ubt-sub">
            {{ t('{v1} 个要新建的商品', { v1: r.items }) }}
          </span>
        </div>
        <div class="ubt-row-body">
          <ElRadioGroup v-model="groupOf(r).action">
            <ElRadio value="create">{{ t('新建分类') }}</ElRadio>
            <ElRadio value="existing">{{ t('并到已有分类') }}</ElRadio>
          </ElRadioGroup>
          <div v-if="groupOf(r).action === 'create'" class="ubt-fields">
            <label class="ubt-field">
              <span>{{ t('名称') }}</span>
              <ElInput
                v-model="groupOf(r).name"
                :maxlength="BATCH_NAME_MAX"
                :placeholder="r.group.name"
                style="width: 220px"
              />
            </label>
            <label class="ubt-field">
              <span>{{ t('上级') }}</span>
              <ElSelect
                filterable
                :model-value="parentChoice(groupOf(r))"
                style="width: 220px"
                @change="(v: number | string) => setParent(r, v)"
              >
                <ElOption :label="t('不挂（建成一级分类）')" :value="0" />
                <ElOption :label="t('新建一级分类…')" :value="NEW_PARENT" />
                <ElOption
                  v-for="c in topOptionsFor(r)"
                  :key="c.id"
                  :label="c.path"
                  :value="c.id"
                />
              </ElSelect>
            </label>
            <label
              v-if="typeof groupOf(r).parent === 'string'"
              class="ubt-field"
            >
              <span>{{ t('一级分类叫') }}</span>
              <ElInput
                :maxlength="BATCH_NAME_MAX"
                :model-value="String(groupOf(r).parent)"
                :placeholder="t('一级分类的名称')"
                style="width: 200px"
                @update:model-value="(v: string) => (groupOf(r).parent = v)"
              />
              <span class="ubt-sub">
                {{ t('本站已有同名的一级分类就用它，没有才新建') }}
              </span>
            </label>
          </div>
          <div v-else class="ubt-fields">
            <label class="ubt-field">
              <span>{{ t('并到') }}</span>
              <ElSelect
                v-model="groupOf(r).category_id"
                filterable
                :placeholder="t('选择分类')"
                style="width: 320px"
              >
                <ElOption
                  v-for="c in catOptionsFor(r)"
                  :key="c.id"
                  :label="c.path"
                  :value="c.id"
                />
              </ElSelect>
            </label>
          </div>
          <div
            v-if="
              groupOf(r).reason && groupOf(r).action === r.group.category.action
            "
            class="ubt-sub"
          >
            {{ t('默认这样放是因为：{v1}', { v1: groupOf(r).reason }) }}
          </div>
        </div>
      </div>

      <!-- 业务线 -->
      <h3 class="ubt-h">{{ t('商品类型进哪条业务线') }}</h3>
      <p class="ubt-sub">
        {{
          t(
            '商品进哪条业务线（客户侧栏的「云服务器 / 物理服务器 / 其他」）由它的资源类型决定。每种类型选一个这个上游的资源类型，或者新建一个（新建的会自动归到对应的业务线）。资源类型也是导入时用到才建。',
          )
        }}
      </p>
      <p v-if="rows.kinds.length === 0" class="ubt-none">
        {{ t('这次没有要新建的商品，不用选资源类型。') }}
      </p>
      <div
        v-for="r in rows.kinds"
        :key="r.kind"
        class="ubt-row"
        :data-kind="r.kind"
      >
        <div class="ubt-row-head">
          <b>{{ r.kind_name }}</b>
          <span class="ubt-sub">
            {{ t('{v1} 个要新建的商品', { v1: r.items }) }}
          </span>
        </div>
        <div class="ubt-row-body">
          <ElRadioGroup v-model="kindOfRow(r).action">
            <ElRadio
              :disabled="catalog.resource_types.length === 0"
              value="existing"
            >
              {{ t('用已有资源类型') }}
            </ElRadio>
            <ElRadio value="create">{{ t('新建资源类型') }}</ElRadio>
          </ElRadioGroup>
          <div v-if="kindOfRow(r).action === 'existing'" class="ubt-fields">
            <label class="ubt-field">
              <span>{{ t('资源类型') }}</span>
              <ElSelect
                v-model="kindOfRow(r).resource_type_id"
                :placeholder="t('选择资源类型')"
                style="width: 320px"
              >
                <ElOption
                  v-for="rt in catalog.resource_types"
                  :key="rt.id"
                  :label="rtLabel(rt)"
                  :value="rt.id"
                />
              </ElSelect>
            </label>
          </div>
          <div v-else class="ubt-fields">
            <label class="ubt-field">
              <span>{{ t('名称') }}</span>
              <ElInput
                v-model="kindOfRow(r).name"
                :maxlength="BATCH_NAME_MAX"
                :placeholder="
                  defaultResourceTypeName(catalog.source, r.kind_name)
                "
                style="width: 260px"
              />
              <span class="ubt-sub">
                {{ t('会自动归到「{v1}」业务线', { v1: r.kind_name }) }}
              </span>
            </label>
          </div>
          <!-- 对不上：这类商品会出现在别的业务线里 -->
          <ElAlert
            v-if="mismatchOf(r)"
            class="ubt-mismatch"
            :closable="false"
            show-icon
            :title="t('业务线对不上')"
            type="warning"
          >
            <div>{{ mismatchOf(r) }}</div>
            <ElButton
              class="ubt-mismatch-btn"
              size="small"
              type="warning"
              @click="useNewResourceType(r)"
            >
              {{ t('改成新建资源类型') }}
            </ElButton>
          </ElAlert>
        </div>
      </div>
    </KitCard>

    <KitCard>
      <!-- 加价规则 -->
      <h3 class="ubt-h ubt-h--first">{{ t('加价规则') }}</h3>
      <p class="ubt-sub">
        {{
          t(
            '这一批新建的商品都用这一条，和单个导入一样；导入后每个商品还能单独改加价规则、同步上游、转自定价。',
          )
        }}
      </p>
      <div class="ubt-fields ubt-markup">
        <label class="ubt-field">
          <span>{{ t('定价基准') }}</span>
          <ElSelect v-model="settings.markup.basis" style="width: 190px">
            <ElOption :label="t('成本价（进货价）')" value="cost" />
            <ElOption :label="t('上游标准价（官网价）')" value="standard" />
          </ElSelect>
        </label>
        <label class="ubt-field">
          <span>{{ t('加价方式') }}</span>
          <ElSelect v-model="settings.markup.type" style="width: 120px">
            <ElOption :label="t('固定加价')" value="fixed" />
            <ElOption :label="t('比例加价')" value="percent" />
          </ElSelect>
        </label>
        <label class="ubt-field">
          <span>{{ t('数值') }}</span>
          <ElInput v-model="settings.markup.value" style="width: 150px">
            <template #append>
              {{
                settings.markup.type === 'percent'
                  ? '%'
                  : baseCurrency || t('本位币')
              }}
            </template>
          </ElInput>
        </label>
        <label class="ubt-field">
          <span>{{ t('取整') }}</span>
          <ElSelect v-model="settings.markup.rounding" style="width: 150px">
            <ElOption :label="t('保留两位小数')" value="cent" />
            <ElOption :label="t('向上取到 0.1')" value="dime_up" />
            <ElOption :label="t('向上取到整数')" value="yuan_up" />
          </ElSelect>
        </label>
      </div>
      <p class="ubt-sub">
        {{
          t(
            '固定加价只加在每个周期的整机价上（每单加一次）；比例加价整机价和每个档位的差价都按比例加',
          )
        }}
        <template v-if="settings.markup.basis === 'standard'">
          {{
            t(
              '按上游标准价（官网价）定价：数值可以填负数表示折扣，如 -10 表示按标准价九折卖',
            )
          }}
          {{ t('拿不到标准价的上游商品会在预览里标「失败」并写原因。') }}
        </template>
      </p>

      <!-- 导入后状态 -->
      <h3 class="ubt-h">{{ t('导入后状态') }}</h3>
      <ElRadioGroup v-model="settings.status" class="ubt-status">
        <ElRadio :value="2">{{ t('下架') }}</ElRadio>
        <ElRadio :value="1">{{ t('上架') }}</ElRadio>
        <ElRadio :value="3">{{ t('草稿') }}</ElRadio>
      </ElRadioGroup>
      <p class="ubt-sub">
        {{
          t(
            '建议先下架，看过价格再上架：预览只给默认配置的整机价，档位差价要到商品里才看得全；上游不标价的规格要到计价页手填；描述是上游原样的内容。下架和草稿客户都看不到。',
          )
        }}
      </p>
      <!-- 2.6.3.1 product-3 起：要手填价格的新商品后端先按下架建（held_offline），不会按 0 元卖 -->
      <ElAlert
        v-if="settings.status === 1"
        class="ubt-alert"
        :closable="false"
        show-icon
        :title="
          t(
            '选了直接上架：导入后客户马上就能买。有规格要手填价格的商品会先建为「下架」，填好价格再上架；新建的分类也会马上出现在购买页。',
          )
        "
        type="warning"
      />

      <!-- 已导入的商品 -->
      <h3 class="ubt-h">{{ t('已导入的商品') }}</h3>
      <p v-if="count.existing === 0" class="ubt-none">
        {{ t('这次勾的商品都没导入过。') }}
      </p>
      <template v-else>
        <p class="ubt-sub">
          {{
            t(
              '勾的商品里有 {v1} 个已经导入过（同一个上游站点的同一个上游商品不会再建第二个）：',
              { v1: count.existing },
            )
          }}
        </p>
        <ElRadioGroup v-model="settings.on_existing" class="ubt-existing">
          <ElRadio value="skip">{{ t('跳过，不动它们') }}</ElRadio>
          <ElRadio value="update">{{ t('更新价格和规格') }}</ElRadio>
        </ElRadioGroup>
        <div v-if="settings.on_existing === 'update'" class="ubt-update">
          <ElCheckbox v-model="settings.update_markup">
            {{ t('加价规则也换成这次的') }}
          </ElCheckbox>
          <p class="ubt-sub">
            {{
              t(
                '跟随上游的商品按上游重建规格和价格（不勾上面这项就用它自己的加价规则）；自定价的商品只同步规格，价格是自己定的、不动，但上游新增了带价的档位时，这个商品这次不更新（结果里写明原因，要单独「从上游同步规格」）。名称、分类、状态都不改。',
              )
            }}
          </p>
        </div>
      </template>

      <ElAlert
        v-if="problems.length > 0"
        class="ubt-alert ubt-problems"
        :closable="false"
        show-icon
        :title="t('还有地方没填对')"
        type="error"
      >
        <ul class="ubt-list">
          <li v-for="(p, i) in problems" :key="i">{{ p }}</li>
        </ul>
      </ElAlert>
      <ElAlert
        v-if="error"
        class="ubt-alert ubt-error"
        :closable="false"
        show-icon
        :title="t('预览没有开始')"
        type="error"
      >
        {{ error }}
      </ElAlert>
      <div class="ubt-foot">
        <ElButton :disabled="busy" @click="emit('back')">
          {{ t('上一步') }}
        </ElButton>
        <ElButton
          v-if="resumable"
          :disabled="busy"
          type="primary"
          @click="emit('resume')"
        >
          {{ t('回到刚才的预览') }}
        </ElButton>
        <ElButton
          :disabled="!canPreview"
          :loading="busy"
          :type="resumable ? 'default' : 'primary'"
          @click="submit"
        >
          {{ resumable ? t('重新预览') : t('开始预览') }}
        </ElButton>
        <span v-if="!canPreview" class="ubt-sub">
          {{ t('没有「商品-批量导入预览」的权限') }}
        </span>
        <span v-else class="ubt-sub">
          {{ t('预览只读上游、算价，不会建任何东西。') }}
        </span>
      </div>
    </KitCard>
  </div>
</template>

<style scoped>
.ubt-h {
  margin: 20px 0 6px;
  font-size: 15px;
  font-weight: 600;
}

.ubt-h:first-child,
.ubt-h--first {
  margin-top: 0;
}

.ubt-sub {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

p.ubt-sub {
  margin-bottom: 10px;
}

.ubt-none {
  margin: 0 0 10px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.ubt-alert {
  margin: 10px 0;
}

.ubt-row {
  display: flex;
  gap: 16px;
  padding: 12px 0;
  border-top: 1px solid var(--el-border-color-lighter);
}

.ubt-row-head {
  display: flex;
  flex: 0 0 240px;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  overflow-wrap: anywhere;
}

.ubt-row-body {
  flex: 1;
  min-width: 0;
}

.ubt-fields {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 20px;
  align-items: center;
  margin: 6px 0;
}

.ubt-field {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  font-size: 13px;
}

.ubt-markup {
  margin: 0 0 8px;
}

.ubt-mismatch {
  margin-top: 6px;
}

.ubt-mismatch-btn {
  margin-top: 6px;
}

.ubt-status,
.ubt-existing {
  margin-bottom: 4px;
}

.ubt-update {
  margin-top: 2px;
}

.ubt-list {
  padding-left: 18px;
  margin: 4px 0 0;
  line-height: 1.7;
}

.ubt-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  margin-top: 18px;
}

.ubt-foot :deep(.el-button + .el-button) {
  margin-left: 0;
}

@media (width <= 900px) {
  .ubt-row {
    flex-direction: column;
    gap: 6px;
  }

  .ubt-row-head {
    flex: none;
  }
}
</style>

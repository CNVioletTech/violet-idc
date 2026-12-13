<script lang="ts" setup>
import type { Columns, DatasourceFunction } from './types';

import {
  computed,
  inject,
  onMounted,
  ref,
  shallowRef,
  useAttrs,
  watch,
} from 'vue';
import { useRoute } from 'vue-router';

import { Fullscreen, Minimize, Settings, UnfoldVertical } from '@vben/icons';

import { useMediaQuery } from '@vueuse/core';
import {
  ElCheckbox,
  ElDropdown,
  ElDropdownItem,
  ElDropdownMenu,
  ElMessage,
  ElPagination,
  ElPopover,
  ElTable,
  ElTableColumn,
} from 'element-plus';

import { adminLookActive } from '#/admin/shell/look';

import { groupArt } from './art';
import { KIT_PAGE_ACTIONS } from './basic';
import { locale, t } from './i18n';

/**
 * 后台的数据表格：状态页签（可选）+ 工具栏（放筛选条件和按钮）+ 表格 + 分页。
 *
 * 数据由 datasource 提供：可以直接给数组，也可以给一个取数函数——
 * 表格自己管页码、每页条数和加载状态，翻页、改每页条数时重新调用它。
 * 取数函数返回 { list, count } 表示分页；返回数组表示这就是全部，不显示分页。
 * 每一列的单元格默认显示 row[prop]，列上写了 slot 的用同名插槽渲染。
 * 页面拿到表格的引用后调 reload() 重新取数，reload({ page: 1 }) 回到第一页。
 */
defineOptions({ name: 'KitProTable', inheritAttrs: false });

const props = withDefaults(
  defineProps<{
    /** 表格下面是否留一条分隔线（没有分页时用） */
    bottomLine?: boolean;
    /** 记住列设置用的标识。列设置还没做，先收下这个属性 */
    cacheKey?: string;
    columns: Columns;
    datasource?: any[] | DatasourceFunction;
    emptyText?: string;
    /** 进入页面时是否马上取数 */
    loadOnCreated?: boolean;
    /** false 表示不分页；对象里可以给 pageSize / pageSizes */
    pagination?: boolean | Record<string, any>;
    rowKey?: ((row: any) => string) | string;
    showOverflowTooltip?: boolean;
    /** false 表示不要工具栏 */
    toolbar?: boolean;
    /** 工具栏右侧的小工具。现在只认 reload */
    tools?: boolean | string[];
    where?: Record<string, unknown>;
  }>(),
  {
    cacheKey: '',
    datasource: undefined,
    emptyText: () => t('暂无数据'),
    loadOnCreated: true,
    pagination: true,
    rowKey: undefined,
    toolbar: true,
    tools: true,
    where: undefined,
  },
);

const emit = defineEmits<{
  done: [result: { data: any[]; page: number; total: number }];
}>();

const attrs = useAttrs();
/** 经典版样式的后台：页面的按钮放进工具栏（见 KitPage），分页居中 */
const classic = adminLookActive();
const pageActions = inject(KIT_PAGE_ACTIONS, null);
const ownsActions = !!pageActions?.claim();
const PageActions = () => (ownsActions ? pageActions?.render() : null);
/** 空状态的配图：这一页所在菜单组的图标 */
const emptyArt = groupArt(useRoute().path);
const tableRef = ref<InstanceType<typeof ElTable>>();

const rows = shallowRef<any[]>([]);
const total = ref(0);
const loading = ref(false);
const page = ref(1);
const paging = computed(() =>
  typeof props.pagination === 'object' ? props.pagination : {},
);
// 经典版样式的后台每页一律默认 10 条（主人 12-01 定的），页面自己写的条数只在别处用
const limit = ref(adminLookActive() ? 10 : Number(paging.value.pageSize) || 10);
const pageSizes = computed<number[]>(
  () => paging.value.pageSizes ?? [10, 20, 30, 50, 100],
);
const sorter = ref<{ order?: string; sort?: string }>({});
const lastWhere = ref<Record<string, unknown>>({ ...props.where });
/** 取数函数返回的是不是分页结果；不是的话不显示分页 */
const paged = ref(true);
const showPager = computed(
  () => props.pagination !== false && paged.value && total.value > 0,
);

/** 同时发出的多次取数，只认最后一次的结果（快速翻页、连点查询时旧结果可能后到） */
let ticket = 0;

async function load() {
  const source = props.datasource;
  if (Array.isArray(source)) {
    paged.value = props.pagination !== false && source.length > limit.value;
    total.value = source.length;
    rows.value = paged.value
      ? source.slice((page.value - 1) * limit.value, page.value * limit.value)
      : source;
    return;
  }
  if (typeof source !== 'function') {
    rows.value = [];
    total.value = 0;
    return;
  }
  const mine = ++ticket;
  loading.value = true;
  try {
    const result = await source({
      filters: {},
      limit: limit.value,
      orders: sorter.value,
      page: page.value,
      where: lastWhere.value,
    });
    if (mine !== ticket) return;
    if (Array.isArray(result)) {
      paged.value = false;
      rows.value = result;
      total.value = result.length;
    } else {
      paged.value = true;
      rows.value = result?.list ?? [];
      total.value = Number(result?.count ?? rows.value.length) || 0;
      // 删掉最后一页的最后一条后，这一页空了：退回上一页
      if (rows.value.length === 0 && total.value > 0 && page.value > 1) {
        page.value = Math.max(1, Math.ceil(total.value / limit.value));
        await load();
        return;
      }
    }
    emit('done', { data: rows.value, page: page.value, total: total.value });
  } catch (error: any) {
    if (mine !== ticket) return;
    rows.value = [];
    total.value = 0;
    // 页面自己的取数函数一般已经把错误转成了带说明的 Error
    ElMessage.error(error?.message || t('数据加载失败，请稍后再试'));
  } finally {
    if (mine === ticket) loading.value = false;
  }
}

/** 重新取数。可以顺便换页码、每页条数和筛选条件 */
function reload(option?: {
  limit?: number;
  page?: number;
  where?: Record<string, unknown>;
}) {
  if (option?.page) page.value = option.page;
  if (option?.limit) limit.value = option.limit;
  if (option?.where) lastWhere.value = { ...option.where };
  return load();
}

function onPage(p: number) {
  page.value = p;
  load();
}

function onLimit(l: number) {
  limit.value = l;
  page.value = 1;
  load();
}

function onSort({ order, prop }: { order: null | string; prop: string }) {
  sorter.value = order
    ? { order: order === 'descending' ? 'desc' : 'asc', sort: prop }
    : {};
  page.value = 1;
  load();
}

watch(
  () => props.datasource,
  () => {
    if (Array.isArray(props.datasource)) load();
  },
  { deep: false },
);

onMounted(() => {
  if (props.loadOnCreated) load();
});

const showReload = computed(() =>
  classic
    ? // 经典版样式：写了 tools 列表的页面只显示列出来的那几个工具（经典版没有刷新的就不加）
      props.tools === true ||
      (Array.isArray(props.tools) && props.tools.includes('reload'))
    : props.tools === true ||
      (Array.isArray(props.tools) && props.tools.length > 0),
);

/** 手机宽度：不固定列（固定列会把本来就窄的表格盖掉大半），翻页条也收成短的 */
const narrow = useMediaQuery('(max-width: 768px)');

/** 是不是「操作」列：页面里这一列的 columnKey 或插槽都叫 action */
const isActionColumn = (col: Columns[number]) =>
  col.columnKey === 'action' || col.slot === 'action';

/**
 * 英文下放宽写死宽度的窄列：页面里的宽度是按中文定的。
 * 操作列（两三个字一个按钮）英文（Details、Reset password）放不下会折成两三行，放宽到 1.3 倍
 * （130px 以内、只放两个动作的放宽到 1.5 倍：「改价 删除」→ Adjust price / Delete）；
 * 只放一个状态 / 类型标签的列（「正常」→ Operational）标签会压到隔壁那一列上，放宽到 1.4 倍。
 * 只放宽 180px 以内的：再宽的操作列是按「动作最多的那种行」留的宽度，多数行本来就有富余，
 * 再放宽只会白白盖住旁边的列（订单管理、商品管理），个别行放不下时折成两行。
 */
function enWiderColumn(width: unknown, times: number): Record<string, any> {
  const n = Number(width);
  if (locale.value !== 'en' || !width || !Number.isFinite(n) || n > 180)
    return {};
  return { width: Math.round(n * times) };
}

/** 是不是放状态 / 类型标签（或一个开关）的列：用插槽画、名字里带 status / state / type / enabled / auto 的 */
const isTagColumn = (col: Columns[number]) =>
  !!col.slot &&
  /status|state|type|realname|enabled|auto/i.test(
    `${col.slot} ${col.columnKey ?? ''}`,
  );

/** 传给列组件的属性：去掉表格自己用的那几个 */
function columnProps(col: Columns[number]): Record<string, any> {
  const { formatter, headerSlot: _headerSlot, slot, ...rest } = col;
  return {
    showOverflowTooltip: props.showOverflowTooltip,
    // 操作列默认固定在右边：列多、窗口窄的时候表格要横向滚动，操作不能滚出去找不到。
    // 也不做「超出显示省略号」：放不下时宁可换行，不能把按钮截掉
    ...(isActionColumn(col)
      ? { fixed: 'right', showOverflowTooltip: false }
      : {}),
    ...rest,
    ...(isActionColumn(col)
      ? enWiderColumn(rest.width, Number(rest.width) <= 130 ? 1.5 : 1.3)
      : isTagColumn(col)
        ? enWiderColumn(rest.width, 1.4)
        : {}),
    ...(narrow.value ? { fixed: false } : {}),
    // 用插槽的列不走 formatter
    ...(slot ? {} : { formatter }),
  };
}

const columnKeyOf = (col: Columns[number], i: number) =>
  String(col.columnKey ?? col.prop ?? col.type ?? i);

/**
 * 经典版样式的工具栏右边三个小工具（页面在 tools 里写了才显示）：
 * 表格密度、列设置（勾掉的列不显示）、全屏（表格铺满整个内容区）。
 */
const classicTools = computed(() =>
  classic && Array.isArray(props.tools) ? props.tools : [],
);
const density = ref<'default' | 'large' | 'small'>('default');
const DENSITIES = [
  { label: '宽松', value: 'large' },
  { label: '中等', value: 'default' },
  { label: '紧凑', value: 'small' },
] as const;
const hiddenCols = ref(new Set<string>());
const visibleColumns = computed(() =>
  props.columns.filter((c, i) => !hiddenCols.value.has(columnKeyOf(c, i))),
);
/** 列设置里能勾的列：有标题的（选择框、序号这类没有标题的列一直显示） */
const settableColumns = computed(() =>
  props.columns
    .map((c, i) => ({ key: columnKeyOf(c, i), label: String(c.label ?? '') }))
    .filter((c) => c.label),
);
function toggleColumn(key: string, show: boolean) {
  const next = new Set(hiddenCols.value);
  if (show) next.delete(key);
  else next.add(key);
  hiddenCols.value = next;
}
const maximized = ref(false);

defineExpose({
  getData: () => rows.value,
  getTableRef: () => tableRef.value,
  reload,
  /** 直接替换当前显示的数据（不重新取数） */
  setData: (list: any[]) => (rows.value = list),
});
</script>

<template>
  <div
    class="kit-pro-table"
    :class="{
      'has-bottom-line': bottomLine,
      'is-maximized': maximized,
      [`is-density-${density}`]: classic,
    }"
  >
    <!-- 状态页签（全部 / 待支付…）：放在筛选栏上面，见 KitStatusTabs。
         页面没有别的筛选条件时不单独占一行筛选栏，刷新按钮收到页签这一行的右边 -->
    <div v-if="$slots.tabs && !classic" class="kit-pro-table__tabs">
      <slot name="tabs"></slot>
      <div
        v-if="
          toolbar &&
          !$slots.toolbar &&
          !ownsActions &&
          ($slots.tools || showReload)
        "
        class="kit-pro-table__tools"
      >
        <slot name="tools"></slot>
        <button
          v-if="showReload && typeof datasource === 'function'"
          :aria-label="t('刷新')"
          class="kit-pro-table__tool"
          :disabled="loading"
          :title="t('刷新')"
          type="button"
          @click="reload()"
        >
          <svg aria-hidden="true" viewBox="0 0 16 16">
            <path
              d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3"
              fill="none"
              stroke="currentColor"
              stroke-linecap="round"
              stroke-linejoin="round"
              stroke-width="1.4"
            />
          </svg>
        </button>
      </div>
    </div>
    <div
      v-if="
        toolbar &&
        ($slots.toolbar ||
          ownsActions ||
          (classic && $slots.tabs) ||
          (!$slots.tabs && ($slots.tools || showReload)))
      "
      class="kit-pro-table__bar"
    >
      <div
        class="kit-pro-table__filters"
        :class="{ 'has-status': classic && $slots.tabs }"
      >
        <slot name="toolbar"></slot>
        <!-- 经典版样式：状态下拉框排在筛选条件后面、按钮前面（顺序靠样式排，见 shell.css） -->
        <slot v-if="classic" name="tabs"></slot>
        <PageActions v-if="ownsActions" />
      </div>
      <div class="kit-pro-table__tools">
        <slot name="tools"></slot>
        <ElDropdown
          v-if="classicTools.includes('size')"
          trigger="click"
          @command="density = $event"
        >
          <button class="kit-pro-table__tool" :title="t('密度')" type="button">
            <UnfoldVertical />
          </button>
          <template #dropdown>
            <ElDropdownMenu>
              <ElDropdownItem
                v-for="d in DENSITIES"
                :key="d.value"
                :command="d.value"
                :class="{ 'is-on': density === d.value }"
              >
                {{ t(d.label) }}
              </ElDropdownItem>
            </ElDropdownMenu>
          </template>
        </ElDropdown>
        <ElPopover
          v-if="classicTools.includes('columns')"
          placement="bottom-end"
          trigger="click"
          :width="180"
        >
          <template #reference>
            <button
              class="kit-pro-table__tool"
              :title="t('列设置')"
              type="button"
            >
              <Settings />
            </button>
          </template>
          <div class="kit-col-set">
            <ElCheckbox
              v-for="c in settableColumns"
              :key="c.key"
              :model-value="!hiddenCols.has(c.key)"
              @change="toggleColumn(c.key, !!$event)"
            >
              {{ c.label }}
            </ElCheckbox>
          </div>
        </ElPopover>
        <button
          v-if="classicTools.includes('maximized')"
          class="kit-pro-table__tool"
          :title="maximized ? t('退出全屏') : t('全屏')"
          type="button"
          @click="maximized = !maximized"
        >
          <Minimize v-if="maximized" />
          <Fullscreen v-else />
        </button>
        <button
          v-if="showReload && typeof datasource === 'function'"
          :aria-label="t('刷新')"
          class="kit-pro-table__tool"
          :disabled="loading"
          :title="t('刷新')"
          type="button"
          @click="reload()"
        >
          <svg aria-hidden="true" viewBox="0 0 16 16">
            <path
              d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3"
              fill="none"
              stroke="currentColor"
              stroke-linecap="round"
              stroke-linejoin="round"
              stroke-width="1.4"
            />
          </svg>
        </button>
      </div>
    </div>

    <ElTable
      ref="tableRef"
      v-loading="loading"
      v-bind="attrs"
      :data="rows"
      empty-text=" "
      :row-key="rowKey"
      @sort-change="onSort"
    >
      <template v-for="(col, i) in visibleColumns" :key="columnKeyOf(col, i)">
        <ElTableColumn v-bind="columnProps(col)">
          <template
            v-if="col.headerSlot && $slots[col.headerSlot]"
            #header="scope"
          >
            <slot :name="col.headerSlot" v-bind="scope"></slot>
          </template>
          <template v-if="col.slot && $slots[col.slot]" #default="scope">
            <slot :name="col.slot" v-bind="scope"></slot>
          </template>
        </ElTableColumn>
      </template>
      <template #empty>
        <slot v-if="!loading" name="empty">
          <div class="kit-empty">
            <img alt="" :src="emptyArt" />
            <p>{{ emptyText }}</p>
          </div>
        </slot>
      </template>
    </ElTable>

    <div v-if="showPager" class="kit-pro-table__pager">
      <ElPagination
        :size="classic ? 'small' : undefined"
        :current-page="page"
        :layout="
          narrow
            ? 'total, ->, prev, pager, next'
            : classic
              ? 'total, prev, pager, next, sizes, jumper'
              : 'total, ->, sizes, prev, pager, next, jumper'
        "
        :pager-count="narrow ? 5 : 7"
        :page-size="limit"
        :page-sizes="pageSizes"
        :total="total"
        @current-change="onPage"
        @size-change="onLimit"
      />
    </div>
  </div>
</template>

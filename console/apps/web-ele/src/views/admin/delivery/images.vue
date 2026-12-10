<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
/**
 * 镜像 › 镜像版本（交付 › 资源布局 › 镜像，合并页的一个页签，另一个是「系统类别」）。
 *
 * 按接入点导入一次，自动开放给绑定这个接入点的可用区；之后逐条改名称、类别、默认账号和端口、开放的可用区、显示隐藏。
 * 这里的镜像目录是给第三步「选购页按可用区选镜像」准备的，和商品开通参数里的「同步该节点镜像」互不相干，
 * 客户现在下单选系统还是读商品那边。接口见 smart 仓库 docs/delivery-frontend-api.md 第 3 节。
 *
 * 带 ?import=<接入点 ID> 进来（接入点页的「导入镜像」）直接打开导入弹窗并选好接入点。
 */
import type {
  Endpoint,
  ImageCategory,
  ImportResult,
  OsImage,
  UpstreamImage,
  Zone,
} from '#/api/admin-delivery';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElOption,
  ElSelect,
  ElSpace,
  ElSwitch,
  ElTable,
  ElTableColumn,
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
import {
  importImages,
  listEndpoints,
  listImageCategories,
  listImages,
  listUpstreamImages,
  listZones,
  setImageVisible,
  updateImage,
} from '#/api/admin-delivery';

defineOptions({ name: 'AdminDeliveryImages' });

const route = useRoute();
const router = useRouter();

const can = {
  categories: hasPermission('admin:os-image-categories:get'),
  endpoints: hasPermission('admin:provisioner-endpoints:get'),
  import: hasPermission('admin:os-images:import:post'),
  update: hasPermission('admin:os-images::put'),
  upstream: hasPermission('admin:os-images:upstream:get'),
  visibility: hasPermission('admin:os-images::visibility:put'),
  zones: hasPermission('admin:zones:get'),
};

const endpoints = ref<Endpoint[]>([]);
const categories = ref<ImageCategory[]>([]);
const zones = ref<Zone[]>([]);

const tableRef = ref<InstanceType<typeof KitProTable>>();
const where = reactive({
  category_id: undefined as number | undefined,
  endpoint_id: undefined as number | undefined,
  keyword: '',
  os_type: '',
  visible: '',
  zone_id: undefined as number | undefined,
});

const columns = computed<Columns>(() => [
  { label: t('名称'), minWidth: 190, slot: 'name' },
  { label: t('类别'), minWidth: 100, slot: 'category' },
  { label: t('来源接入点'), minWidth: 130, slot: 'endpoint' },
  { label: t('开放可用区'), minWidth: 160, slot: 'zones' },
  { label: t('默认账号 / 端口'), minWidth: 150, slot: 'account' },
  { align: 'center', label: t('系统盘'), slot: 'disk', width: 80 },
  { align: 'center', label: t('显示'), slot: 'visible', width: 80 },
  { label: t('导入时间'), minWidth: 150, prop: 'imported_at' },
  {
    align: 'right',
    fixed: 'right',
    label: t('操作'),
    slot: 'action',
    width: 90,
  },
]);

const datasource: DatasourceFunction = async ({ limit, page }) => {
  try {
    return await listImages({
      category_id: where.category_id,
      endpoint_id: where.endpoint_id,
      keyword: where.keyword.trim(),
      limit,
      os_type: where.os_type,
      page,
      visible: where.visible,
      zone_id: where.zone_id,
    });
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
    return { count: 0, list: [] };
  }
};
const reload = () => tableRef.value?.reload?.({ page: 1 });
const refresh = () => tableRef.value?.reload?.();

async function loadRefs() {
  await Promise.all([
    can.endpoints
      ? listEndpoints()
          .then((l) => (endpoints.value = l))
          .catch(() => {})
      : null,
    can.categories
      ? listImageCategories()
          .then((l) => (categories.value = l))
          .catch(() => {})
      : null,
    can.zones
      ? listZones()
          .then((d) => (zones.value = d.list))
          .catch(() => {})
      : null,
  ]);
}

/* ---------- 显示 / 隐藏 ---------- */
const toggling = ref<Record<number, boolean>>({});
async function toggleVisible(row: OsImage, v: boolean) {
  toggling.value[row.id] = true;
  try {
    await setImageVisible(row.id, v);
    row.visible = v;
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    toggling.value[row.id] = false;
  }
}

/* ---------- 修改 ---------- */
const editOpen = ref(false);
const saving = ref(false);
const editing = ref<null | OsImage>(null);
const form = reactive({
  category_id: 0,
  default_port: 22,
  default_username: 'root',
  name: '',
  os_type: 'linux',
  sort: 0,
  system_disk_gb: 20,
  visible: true,
  zone_ids: [] as number[],
});

function openEdit(row: OsImage) {
  editing.value = row;
  Object.assign(form, {
    category_id: row.category_id,
    default_port: row.default_port,
    default_username: row.default_username,
    name: row.name,
    os_type: row.os_type || 'linux',
    sort: row.sort,
    system_disk_gb: row.system_disk_gb,
    visible: row.visible,
    zone_ids: row.zones.map((z) => z.id),
  });
  editOpen.value = true;
}

async function save() {
  if (!editing.value) return;
  if (!form.name.trim()) {
    KitMessage.warning(t('请填写名称'));
    return;
  }
  saving.value = true;
  try {
    await updateImage(editing.value.id, {
      ...form,
      name: form.name.trim(),
      // 取不到可用区列表时不改开放范围
      zone_ids: can.zones ? form.zone_ids : undefined,
    });
    KitMessage.success(t('已保存'));
    editOpen.value = false;
    refresh();
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = false;
  }
}

/* ---------- 从接入点导入 ---------- */
const importOpen = ref(false);
const importForm = reactive({ endpoint_id: 0, system_disk_gb: 20 });
const upstream = ref<null | UpstreamImage[]>(null);
const upstreamLoading = ref(false);
const upstreamError = ref('');
const importing = ref(false);
const importResult = ref<ImportResult | null>(null);

const importable = computed(() =>
  endpoints.value.filter((e) => e.image_import_supported),
);
const notImported = computed(
  () => upstream.value?.filter((x) => !x.imported) ?? [],
);

/**
 * 弹窗里的上游镜像列表只认最后一次请求（admin/latest.ts）：快速切换接入点时，上一个接入点的列表可能后回来，
 * 「上游共 N 个、其中 M 个还没导入」「确认导入 M 个」就成了上一个接入点的数。
 * 换接入点、重新打开弹窗、导入完重新取，都算新的一次。
 */
const upstreamLatest = latestOnly();

function openImport(endpointId = 0) {
  importForm.endpoint_id =
    endpointId || where.endpoint_id || importable.value[0]?.id || 0;
  upstreamLatest.cancel();
  upstream.value = null;
  upstreamError.value = '';
  upstreamLoading.value = false;
  importResult.value = null;
  importOpen.value = true;
  if (importForm.endpoint_id && can.upstream) loadUpstream();
}

async function loadUpstream() {
  const current = upstreamLatest.begin();
  upstream.value = null;
  upstreamError.value = '';
  importResult.value = null;
  upstreamLoading.value = false;
  const endpointId = importForm.endpoint_id;
  if (!endpointId) return;
  upstreamLoading.value = true;
  try {
    const list = await listUpstreamImages(endpointId);
    if (current()) upstream.value = list;
  } catch (error: any) {
    if (current()) upstreamError.value = error?.message || t('取上游镜像失败');
  } finally {
    if (current()) upstreamLoading.value = false;
  }
}

async function doImport() {
  // 导入的是点下按钮那一刻选的接入点（导入中接入点下拉框是锁住的，见模板）
  const endpointId = importForm.endpoint_id;
  if (!endpointId) {
    KitMessage.warning(t('先选接入点'));
    return;
  }
  importing.value = true;
  try {
    const result = await importImages(endpointId, importForm.system_disk_gb);
    KitMessage.success(
      t('新建 {v1} 条，已有 {v2} 条', {
        v1: result.created,
        v2: result.existing,
      }),
    );
    where.endpoint_id = endpointId;
    reload();
    // 导入过程中弹窗被关掉又对着别的接入点打开了：结果和列表是原来那个接入点的，不往现在的弹窗里放
    if (importForm.endpoint_id !== endpointId) return;
    importResult.value = result;
    if (can.upstream) {
      const current = upstreamLatest.begin();
      const list = await listUpstreamImages(endpointId).catch(() => null);
      if (current() && list) upstream.value = list;
    }
  } catch (error: any) {
    KitMessage.error(error?.message || t('导入失败'));
  } finally {
    importing.value = false;
  }
}

const zoneName = (id: number) => zones.value.find((z) => z.id === id)?.name;

onMounted(async () => {
  const fromEndpoint = Number(route.query.import || route.query.endpoint_id);
  if (fromEndpoint) where.endpoint_id = fromEndpoint;
  await loadRefs();
  if (route.query.endpoint_id || route.query.import) reload();
  if (route.query.import && can.import) {
    openImport(Number(route.query.import));
    // 弹完把 ?import 抹掉，刷新时不再弹
    const { import: _i, ...query } = route.query;
    router.replace({ query });
  }
});
</script>

<template>
  <KitPage flex-table>
    <template #actions>
      <ElButton v-if="can.import" type="primary" @click="openImport()">
        {{ t('从接入点导入') }}
      </ElButton>
    </template>
    <KitCard :body-style="{ paddingTop: '8px' }" flex-table>
      <KitProTable
        ref="tableRef"
        cache-key="AdminDeliveryImages"
        :columns="columns"
        :datasource="datasource"
        row-key="id"
      >
        <template #toolbar>
          <ElSpace wrap>
            <ElSelect
              v-if="can.endpoints"
              v-model="where.endpoint_id"
              clearable
              :placeholder="t('接入点')"
              style="width: 160px"
              @change="reload"
            >
              <ElOption
                v-for="e in endpoints"
                :key="e.id"
                :label="e.title"
                :value="e.id"
              />
            </ElSelect>
            <ElSelect
              v-if="can.categories"
              v-model="where.category_id"
              clearable
              :placeholder="t('类别')"
              style="width: 130px"
              @change="reload"
            >
              <ElOption
                v-for="c in categories"
                :key="c.id"
                :label="c.name"
                :value="c.id"
              />
            </ElSelect>
            <ElSelect
              v-if="can.zones"
              v-model="where.zone_id"
              clearable
              :placeholder="t('开放的可用区')"
              style="width: 150px"
              @change="reload"
            >
              <ElOption
                v-for="z in zones"
                :key="z.id"
                :label="`${z.region_name} › ${z.name}`"
                :value="z.id"
              />
            </ElSelect>
            <ElSelect
              v-model="where.os_type"
              clearable
              :placeholder="t('系统')"
              style="width: 110px"
              @change="reload"
            >
              <ElOption label="Linux" value="linux" />
              <ElOption label="Windows" value="windows" />
            </ElSelect>
            <ElSelect
              v-model="where.visible"
              clearable
              :placeholder="t('显示')"
              style="width: 100px"
              @change="reload"
            >
              <ElOption :label="t('显示')" value="1" />
              <ElOption :label="t('隐藏')" value="0" />
            </ElSelect>
            <ElInput
              v-model="where.keyword"
              clearable
              :placeholder="t('名称')"
              style="width: 160px"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
          </ElSpace>
        </template>

        <template #name="{ row }: { row: OsImage }">
          <b>{{ row.name }}</b>
          <div v-if="row.upstream_name !== row.name" class="im-sub">
            {{ t('上游') }}：{{ row.upstream_name }}
          </div>
          <div class="im-sub">ID {{ row.upstream_id }}</div>
        </template>
        <template #category="{ row }: { row: OsImage }">
          {{ row.category_name || '—' }}
          <div class="im-sub">
            {{ row.os_type === 'windows' ? 'Windows' : 'Linux' }}
          </div>
        </template>
        <template #endpoint="{ row }: { row: OsImage }">
          {{ row.endpoint_title || `#${row.endpoint_id}` }}
        </template>
        <template #zones="{ row }: { row: OsImage }">
          <span v-if="row.zones.length === 0" class="im-sub">
            {{ t('没有开放') }}
          </span>
          <span v-else>{{ row.zones.map((z) => z.name).join('、') }}</span>
        </template>
        <template #account="{ row }: { row: OsImage }">
          {{ row.default_username }} / {{ row.default_port }}
        </template>
        <template #disk="{ row }: { row: OsImage }">
          {{ row.system_disk_gb }} GB
        </template>
        <template #visible="{ row }: { row: OsImage }">
          <ElSwitch
            v-if="can.visibility"
            :loading="toggling[row.id]"
            :model-value="row.visible"
            size="small"
            @change="(v: any) => toggleVisible(row, Boolean(v))"
          />
          <ElTag
            v-else
            disable-transitions
            size="small"
            :type="row.visible ? 'success' : 'info'"
          >
            {{ row.visible ? t('显示') : t('隐藏') }}
          </ElTag>
        </template>
        <template #action="{ row }: { row: OsImage }">
          <ElButton
            v-if="can.update"
            link
            type="primary"
            @click="openEdit(row)"
          >
            {{ t('编辑') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <!-- 修改 -->
    <ElDialog
      v-model="editOpen"
      append-to-body
      :title="t('编辑镜像')"
      width="580px"
    >
      <ElForm label-width="120px">
        <ElFormItem :label="t('名称')" required>
          <ElInput v-model="form.name" />
          <div v-if="editing" class="im-sub">
            {{ t('上游名称') }}：{{ editing.upstream_name }}（ID
            {{ editing.upstream_id }}）
          </div>
        </ElFormItem>
        <ElFormItem :label="t('类别')">
          <ElSelect
            v-if="can.categories"
            v-model="form.category_id"
            style="width: 200px"
          >
            <ElOption
              v-for="c in categories"
              :key="c.id"
              :label="c.name"
              :value="c.id"
            />
          </ElSelect>
          <span v-else>{{ editing?.category_name }}</span>
          <ElSelect v-model="form.os_type" class="im-gap" style="width: 120px">
            <ElOption label="Linux" value="linux" />
            <ElOption label="Windows" value="windows" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="t('默认账号 / 端口')">
          <ElInput v-model="form.default_username" style="width: 160px" />
          <ElInputNumber
            v-model="form.default_port"
            class="im-gap"
            controls-position="right"
            :max="65535"
            :min="1"
          />
        </ElFormItem>
        <ElFormItem :label="t('默认系统盘')">
          <ElInputNumber
            v-model="form.system_disk_gb"
            controls-position="right"
            :max="10240"
            :min="1"
          />
          <span class="im-sub im-gap">GB</span>
        </ElFormItem>
        <ElFormItem :label="t('开放的可用区')">
          <ElSelect
            v-if="can.zones"
            v-model="form.zone_ids"
            multiple
            :placeholder="t('不开放给任何可用区')"
            style="width: 100%"
          >
            <ElOption
              v-for="z in zones"
              :key="z.id"
              :label="`${z.region_name} › ${z.name}`"
              :value="z.id"
            />
          </ElSelect>
          <span v-else>{{
            editing?.zones.map((z) => z.name).join('、') || '—'
          }}</span>
        </ElFormItem>
        <ElFormItem :label="t('排序')">
          <ElInputNumber
            v-model="form.sort"
            controls-position="right"
            :min="0"
          />
        </ElFormItem>
        <ElFormItem :label="t('显示')">
          <ElSwitch v-model="form.visible" />
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="editOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="save">{{
          t('保存')
        }}</ElButton>
      </template>
    </ElDialog>

    <!-- 从接入点导入 -->
    <ElDialog
      v-model="importOpen"
      append-to-body
      :title="t('从接入点导入')"
      width="640px"
    >
      <ElForm label-width="110px">
        <ElFormItem :label="t('接入点')" required>
          <!-- 导入中不让换接入点：导入结果、列表要和选着的接入点对得上 -->
          <ElSelect
            v-model="importForm.endpoint_id"
            :disabled="importing"
            :placeholder="t('选支持导入镜像的接入点')"
            style="width: 280px"
            @change="can.upstream && loadUpstream()"
          >
            <ElOption
              v-for="e in importable"
              :key="e.id"
              :label="`${e.title}（${e.plugin_title || e.plugin_name}）`"
              :value="e.id"
            />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="t('默认系统盘')" required>
          <ElInputNumber
            v-model="importForm.system_disk_gb"
            controls-position="right"
            :max="10240"
            :min="1"
          />
          <span class="im-sub im-gap">GB</span>
        </ElFormItem>
      </ElForm>
      <p class="im-sub">
        {{
          t(
            '上游有、这里还没有的镜像各建一条（Windows 默认 administrator / 3389，其他 root / 22），按名称归进系统类别，并开放给绑定这个接入点的可用区。已导入过的不动。导入后可以逐条修改。',
          )
        }}
      </p>
      <ElAlert
        v-if="upstreamError"
        :closable="false"
        show-icon
        :title="upstreamError"
        type="error"
      />
      <template v-if="upstream">
        <div class="im-up-head">
          {{
            t('上游共 {v1} 个镜像，其中 {v2} 个还没导入', {
              v1: upstream.length,
              v2: notImported.length,
            })
          }}
        </div>
        <ElTable :data="upstream" max-height="280" size="small">
          <ElTableColumn :label="t('上游镜像')" min-width="200" prop="name" />
          <ElTableColumn :label="t('分组')" min-width="100" prop="group" />
          <ElTableColumn :label="t('状态')" width="120">
            <template #default="{ row }: { row: UpstreamImage }">
              <ElTag
                disable-transitions
                size="small"
                :type="row.imported ? 'info' : 'success'"
              >
                {{ row.imported ? t('已导入') : t('待导入') }}
              </ElTag>
            </template>
          </ElTableColumn>
        </ElTable>
      </template>
      <ElAlert
        v-if="importResult"
        class="im-result"
        :closable="false"
        show-icon
        type="success"
      >
        <template #title>
          {{
            t('上游列出 {v1} 个：新建 {v2} 条、已有 {v3} 条。', {
              v1: importResult.listed,
              v2: importResult.created,
              v3: importResult.existing,
            })
          }}
          <template v-if="importResult.zone_ids.length > 0">
            {{
              t('新建的已开放给 {v1}。', {
                v1: importResult.zone_ids
                  .map((id) => zoneName(id) ?? `#${id}`)
                  .join('、'),
              })
            }}
          </template>
          <template v-if="importResult.missing_upstream > 0">
            {{
              t(
                '另有 {v1} 条本地有、这次上游没列出来（可能已下架），没有自动删除。',
                {
                  v1: importResult.missing_upstream,
                },
              )
            }}
          </template>
        </template>
      </ElAlert>
      <template #footer>
        <ElButton @click="importOpen = false">{{ t('关闭') }}</ElButton>
        <ElButton
          v-if="can.upstream"
          :loading="upstreamLoading"
          @click="loadUpstream"
        >
          {{ t('看上游有哪些') }}
        </ElButton>
        <ElButton
          :disabled="
            !importForm.endpoint_id ||
            (upstream !== null && notImported.length === 0)
          "
          :loading="importing"
          type="primary"
          @click="doImport"
        >
          {{
            upstream
              ? t('确认导入 {v1} 个', { v1: notImported.length })
              : t('导入')
          }}
        </ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.im-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.im-gap {
  margin-left: 8px;
}

.im-up-head {
  margin: 8px 0;
  font-size: 13px;
}

.im-result {
  margin-top: 12px;
}
</style>

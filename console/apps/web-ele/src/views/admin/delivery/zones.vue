<script lang="ts" setup>
/**
 * 地域与可用区（资源与实例 › 地域与可用区）：左边地域和可用区的树，右边是选中那一项的详情。
 *
 * 可用区详情分三块：基本信息、去哪开通（接入点 + 上游位置）、这里的规矩（实名 / 备案 / IP 白名单
 * 各取「跟随全局 / 开 / 关」，最长购买年限）。接口见 smart 仓库 docs/delivery-frontend-api.md 第 2 节。
 *
 * 这一步的边界照对接说明写在页面上：绑定接入点和上游位置只做记录，实际开在哪仍按商品的开通参数；
 * 前台状态、最长购买年限只存储；合规三项里只有强制实名拦客户自助下单。
 * 社区版没有实名认证功能，社区版构建里不显示强制实名这一项。
 */
import type {
  ComplianceGlobal,
  Endpoint,
  EndpointHealth,
  LocationField,
  Policy,
  Region,
  Zone,
} from '#/api/admin-delivery';
import type { Route } from '#/api/admin-routes';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElEmpty,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElOption,
  ElPopconfirm,
  ElRadioButton,
  ElRadioGroup,
  ElSelect,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { hasPermission, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import { latestByKey } from '#/admin/latest';
import { BUILTIN_LINE_NAMES, routeSaleState } from '#/admin/route-text';
import {
  createRegion,
  createZone,
  deleteRegion,
  deleteZone,
  getUpstreamLocations,
  listEndpoints,
  listRegions,
  updateRegion,
  updateZone,
} from '#/api/admin-delivery';
import { listRoutes } from '#/api/admin-routes';
import { editionHas } from '#/console/edition';

defineOptions({ name: 'AdminDeliveryZones' });

const route = useRoute();
const router = useRouter();

const can = {
  createRegion: hasPermission('admin:regions:post'),
  createZone: hasPermission('admin:zones:post'),
  deleteRegion: hasPermission('admin:regions::delete'),
  deleteZone: hasPermission('admin:zones::delete'),
  endpoints: hasPermission('admin:provisioner-endpoints:get'),
  locations: hasPermission(
    'admin:provisioner-endpoints::upstream-locations:get',
  ),
  routes: hasPermission('admin:routes:get'),
  updateRegion: hasPermission('admin:regions::put'),
  updateZone: hasPermission('admin:zones::put'),
};
/** 社区版没有实名认证功能：不显示强制实名 */
const realnameShown = editionHas('realname');

const loading = ref(false);
const regions = ref<Region[]>([]);
const global = ref<ComplianceGlobal>({
  icp_required: false,
  ip_whitelist: false,
  realname_gate_enabled: true,
  realname_required: false,
});
const endpoints = ref<Endpoint[]>([]);

/** 右边在编辑什么：地域 / 可用区；id 为 0 是新建 */
const selected = ref<null | { id: number; kind: 'region' | 'zone' }>(null);

/** 合规三项（可用区详情里的 compliance 键） */
type PolicyKind = 'icp' | 'ip_whitelist' | 'realname';

/** 从设置总览点过来（?policy=realname）：只看单独设置了这一项的可用区 */
const policyFilter = ref<'' | PolicyKind>('');
const POLICY_NAME: Record<PolicyKind, string> = {
  icp: '需要备案',
  ip_whitelist: 'IP 白名单',
  realname: '下单必须实名',
};

const STOREFRONT: Record<
  string,
  { text: string; type: 'info' | 'success' | 'warning' }
> = {
  hidden: { text: '隐藏', type: 'info' },
  sold_out: { text: '售罄', type: 'warning' },
  visible: { text: '在售', type: 'success' },
};
const DOMAIN_STATUS: Record<number, string> = {
  1: '可用',
  2: '维护',
  3: '下线',
};

const healthBad = (h?: EndpointHealth | null) =>
  h?.status === 'error' || h?.status === 'timeout';

const treeRegions = computed(() =>
  regions.value.map((r) => ({
    ...r,
    zones: policyFilter.value
      ? r.zones.filter(
          (z) =>
            z.compliance?.[policyFilter.value as PolicyKind]?.source === 'zone',
        )
      : r.zones,
  })),
);

async function load() {
  loading.value = true;
  try {
    const d = await listRegions();
    regions.value = d.list;
    global.value = d.global;
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    loading.value = false;
  }
}

async function loadEndpoints() {
  if (!can.endpoints) return;
  try {
    endpoints.value = await listEndpoints();
  } catch {
    /* 取不到就只显示可用区里存的接入点名称 */
  }
}

const allZones = computed(() => regions.value.flatMap((r) => r.zones));

/* ---------- 地域表单 ---------- */
const regionForm = reactive({
  city: '',
  code: '',
  country: '',
  name: '',
  sort_order: 0,
  status: 1,
});

/* ---------- 可用区表单 ---------- */
const zoneForm = reactive({
  address: '',
  code: '',
  endpoint_id: 0,
  icp_policy: 'inherit' as Policy,
  ip_whitelist_policy: 'inherit' as Policy,
  max_purchase_years: 0,
  name: '',
  realname_policy: 'inherit' as Policy,
  region_id: 0,
  sort_order: 0,
  status: 1,
  storefront_status: 'visible',
  upstream_labels: {} as Record<string, string>,
  upstream_params: {} as Record<string, string>,
});
const currentZone = ref<null | Zone>(null);

function selectRegion(r?: Region) {
  selected.value = { id: r?.id ?? 0, kind: 'region' };
  Object.assign(regionForm, {
    city: r?.city ?? '',
    code: r?.code ?? '',
    country: r?.country ?? '',
    name: r?.name ?? '',
    sort_order: r?.sort_order ?? 0,
    status: r?.status ?? 1,
  });
}

function selectZone(z?: Zone, regionId?: number) {
  selected.value = { id: z?.id ?? 0, kind: 'zone' };
  currentZone.value = z ?? null;
  Object.assign(zoneForm, {
    address: z?.address ?? '',
    code: z?.code ?? '',
    endpoint_id: z?.endpoint_id ?? 0,
    icp_policy: z?.compliance?.icp?.policy ?? 'inherit',
    ip_whitelist_policy: z?.compliance?.ip_whitelist?.policy ?? 'inherit',
    max_purchase_years: z?.max_purchase_years ?? 0,
    name: z?.name ?? '',
    realname_policy: z?.compliance?.realname?.policy ?? 'inherit',
    region_id: z?.region_id ?? regionId ?? regions.value[0]?.id ?? 0,
    sort_order: z?.sort_order ?? 0,
    status: z?.status ?? 1,
    storefront_status: z?.storefront_status ?? 'visible',
    upstream_labels: { ...z?.upstream_labels },
    upstream_params: { ...z?.upstream_params },
  });
  loadLocationFields();
  loadZoneRoutes(z?.id ?? 0);
  router.replace({
    query: { ...route.query, zone: z?.id ? String(z.id) : undefined },
  });
}

/* ---------- 本区线路（第三步一期） ---------- */
const zoneRoutes = ref<Route[]>([]);
const zoneRoutesLoading = ref(false);
let zoneRoutesSeq = 0;

async function loadZoneRoutes(zoneId: number) {
  zoneRoutes.value = [];
  if (!zoneId || !can.routes) return;
  const mine = ++zoneRoutesSeq;
  zoneRoutesLoading.value = true;
  try {
    const d = await listRoutes({ limit: 100, page: 1, zone_id: zoneId });
    if (mine === zoneRoutesSeq) zoneRoutes.value = d.list;
  } catch {
    /* 取不到就不显示这一块的内容 */
  } finally {
    if (mine === zoneRoutesSeq) zoneRoutesLoading.value = false;
  }
}

/** 线路的上游参数，写成「名称（键=值）」 */
const upstreamText = (r: Route) =>
  Object.entries(r.upstream_params ?? {})
    .map(([k, v]) =>
      r.upstream_labels?.[k]
        ? `${r.upstream_labels[k]}（${k}=${v}）`
        : `${k}=${v}`,
    )
    .join('、');

function goRoutes(zoneId: number) {
  router.push({ path: '/deliver/routes', query: { zone: String(zoneId) } });
}

/** 新建可用区：挂在当前选中的地域（或选中可用区所在的地域）下 */
function newZone() {
  const regionId =
    selected.value?.kind === 'region'
      ? selected.value.id
      : (currentZone.value?.region_id ?? regions.value[0]?.id);
  selectZone(undefined, regionId);
}

/* ---------- 去哪开通：接入点和上游位置 ---------- */
const boundEndpoint = computed(() =>
  endpoints.value.find((e) => e.id === zoneForm.endpoint_id),
);
const locFields = ref<LocationField[]>([]);
const locSupported = ref(false);
const locOptions = reactive<Record<string, { label: string; value: string }[]>>(
  {},
);
const locLoading = reactive<Record<string, boolean>>({});
const locError = ref('');

/**
 * 上游位置的请求只认最后一次（admin/latest.ts）：快速切换可用区、换接入点、连着改上一级时，
 * 先发的请求可能后回来，把上一个接入点（或上一个上级）的字段、候选显示到后选的那个上。
 * 换了可用区 / 接入点是整组作废；每个下拉框的候选各按自己的键记，只认最后拉的那一次。
 */
const locLatest = latestByKey();

async function loadLocationFields() {
  // 上一个可用区 / 接入点在途的请求全部作废，它们的转圈也收掉
  locLatest.cancelAll();
  const same = locLatest.group();
  locFields.value = [];
  locSupported.value = false;
  locError.value = '';
  Object.keys(locOptions).forEach((k) => delete locOptions[k]);
  Object.keys(locLoading).forEach((k) => delete locLoading[k]);
  const endpointId = zoneForm.endpoint_id;
  if (!endpointId || !can.locations) return;
  try {
    const d = await getUpstreamLocations(endpointId);
    if (!same()) return;
    locSupported.value = d.supported;
    locFields.value = d.fields;
    for (const f of d.fields) {
      if (!f.remote) locOptions[f.key] = f.options;
    }
    // 依次拉候选：上级都有值的才拉
    for (const f of d.fields.filter((x) => x.remote)) {
      if (f.depends_on.every((k) => zoneForm.upstream_params[k])) {
        await loadOptions(f);
        // 拉的过程中又换了可用区 / 接入点：剩下的字段是上一个接入点的，不再拉
        if (!same()) return;
      }
    }
  } catch (error: any) {
    if (same()) locError.value = error?.message || t('取上游位置失败');
  }
}

async function loadOptions(f: LocationField) {
  const current = locLatest.begin(f.key);
  locLoading[f.key] = true;
  try {
    const params: Record<string, string> = { key: f.key };
    for (const k of f.depends_on) params[k] = zoneForm.upstream_params[k] ?? '';
    const d = await getUpstreamLocations(zoneForm.endpoint_id, params);
    if (!current()) return;
    locOptions[f.key] = d.list;
    locError.value = '';
  } catch (error: any) {
    if (current()) locError.value = error?.message || t('取上游位置失败');
  } finally {
    if (current()) locLoading[f.key] = false;
  }
}

function onEndpointChange() {
  zoneForm.upstream_params = {};
  zoneForm.upstream_labels = {};
  loadLocationFields();
}

/** 选了一个位置：记下名字；依赖它的下级清空重拉 */
async function onLocationChange(f: LocationField, value: string) {
  // 同一项连着改了两次：以后一次为准，前一次不再接着拉下级
  const current = locLatest.begin(`#change:${f.key}`);
  zoneForm.upstream_params[f.key] = value;
  const label =
    locOptions[f.key]?.find((o) => o.value === value)?.label ?? value;
  zoneForm.upstream_labels[f.key] = label;
  const children = locFields.value.filter((x) => x.depends_on.includes(f.key));
  // 下级先清掉：选的值；按原来的上级拉的候选和还在途的请求（回来的也是原来上级的）
  for (const child of children) {
    delete zoneForm.upstream_params[child.key];
    delete zoneForm.upstream_labels[child.key];
    if (child.remote) {
      locLatest.begin(child.key);
      delete locOptions[child.key];
      delete locLoading[child.key];
    }
  }
  if (!value) return;
  for (const child of children) {
    if (!child.remote) continue;
    await loadOptions(child);
    if (!current()) return;
  }
}

/** 下拉框里显示的选项：候选还没拉到时，至少把存着的那一项显示成名字 */
function optionsOf(f: LocationField) {
  const list = locOptions[f.key] ?? [];
  const v = zoneForm.upstream_params[f.key];
  if (v && !list.some((o) => o.value === v)) {
    return [{ label: zoneForm.upstream_labels[f.key] || v, value: v }, ...list];
  }
  return list;
}

/* ---------- 这里的规矩 ---------- */
const POLICY_ROWS = computed(() =>
  [
    {
      global: global.value.realname_required,
      // 按对接说明 2.6 写：全站开时所有客户自助下单都要实名；全站关、只这个区单独开时拦不严，要如实写明
      hint: global.value.realname_gate_enabled
        ? global.value.realname_required
          ? t(
              '全站已打开强制实名：所有客户（含开放 API 和下游代理商）自助下单都要先实名，跟随全局或设成「开」都拦；单独设成「关」则这个可用区不拦。管理员代客下单不拦，只提示。',
            )
          : t(
              '全站没开强制实名时，这里设成「开」只对选了这个可用区的订单生效：客户不选它、或者选别的可用区照样能下单，后续版本做完之前拦不严。要全站都拦，请打开全站默认的强制实名（在「官网管理 › 内容管理 › 站点信息」的功能开关里）。管理员代客下单不拦，只提示。',
            )
        : t('这个版本不拦截下单，只记录设置。'),
      key: 'realname_policy' as const,
      label: t('强制实名'),
      shown: realnameShown,
    },
    {
      global: global.value.icp_required,
      hint: t('这一步只存储，在选购页提示客户，下单不拦。'),
      key: 'icp_policy' as const,
      label: t('需要备案'),
      shown: true,
    },
    {
      global: global.value.ip_whitelist,
      hint: t('这一步只存储，在选购页提示客户，下单不拦。'),
      key: 'ip_whitelist_policy' as const,
      label: t('IP 白名单'),
      shown: true,
    },
  ].filter((r) => r.shown),
);

/* ---------- 保存 / 删除 ---------- */
const saving = ref(false);

async function saveRegion() {
  if (!regionForm.name.trim()) {
    KitMessage.warning(t('请填写名称'));
    return;
  }
  saving.value = true;
  try {
    const body = { ...regionForm, name: regionForm.name.trim() };
    if (selected.value?.id) {
      await updateRegion(selected.value.id, body);
    } else {
      const d = await createRegion(body);
      selected.value = { id: d.id, kind: 'region' };
    }
    KitMessage.success(t('已保存'));
    await load();
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = false;
  }
}

async function saveZone() {
  if (!zoneForm.name.trim()) {
    KitMessage.warning(t('请填写名称'));
    return;
  }
  if (!zoneForm.region_id) {
    KitMessage.warning(t('先选所属地域'));
    return;
  }
  saving.value = true;
  try {
    const params = Object.fromEntries(
      Object.entries(zoneForm.upstream_params).filter(([, v]) => v),
    );
    const labels = Object.fromEntries(
      Object.keys(params).map((k) => [
        k,
        zoneForm.upstream_labels[k] ?? params[k]!,
      ]),
    );
    const body = {
      ...zoneForm,
      name: zoneForm.name.trim(),
      upstream_labels: labels,
      upstream_params: params,
    };
    // 社区版构建不显示强制实名：不改它
    if (!realnameShown) delete (body as Partial<typeof body>).realname_policy;
    let id = selected.value?.id ?? 0;
    if (id) {
      await updateZone(id, body);
    } else {
      const created = await createZone(body);
      id = created.id;
    }
    KitMessage.success(t('已保存'));
    await load();
    const fresh = allZones.value.find((z) => z.id === id);
    if (fresh) selectZone(fresh);
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = false;
  }
}

async function removeSelected() {
  if (!selected.value?.id) return;
  try {
    await (selected.value.kind === 'region'
      ? deleteRegion(selected.value.id)
      : deleteZone(selected.value.id));
    KitMessage.success(t('已删除'));
    selected.value = null;
    currentZone.value = null;
    await load();
  } catch (error: any) {
    KitMessage.error(error?.message || t('删除失败'));
  }
}

const regionOf = (id: number) => regions.value.find((r) => r.id === id);

/** 没有「上游位置候选」权限时只显示存着的名字：上级在前（区域 › 节点 › 存储） */
const LOCATION_ORDER = ['region', 'node', 'storage'];
const labelsText = (labels: Record<string, string>) =>
  Object.keys(labels)
    .toSorted(
      (a, b) =>
        (LOCATION_ORDER.indexOf(a) + 1 || 99) -
        (LOCATION_ORDER.indexOf(b) + 1 || 99),
    )
    .map((k) => labels[k])
    .join(' › ');
const canSaveZone = computed(() =>
  selected.value?.id ? can.updateZone : can.createZone,
);
const canSaveRegion = computed(() =>
  selected.value?.id ? can.updateRegion : can.createRegion,
);

watch(
  () => route.query.policy,
  (v) => {
    policyFilter.value = (
      ['icp', 'ip_whitelist', 'realname'].includes(String(v)) ? v : ''
    ) as '' | PolicyKind;
  },
  { immediate: true },
);

function clearPolicyFilter() {
  router.replace({ query: { ...route.query, policy: undefined } });
}

onMounted(async () => {
  await Promise.all([load(), loadEndpoints()]);
  const want = Number(route.query.zone);
  const z = allZones.value.find((x) => x.id === want);
  if (z) selectZone(z);
  else if (allZones.value[0]) selectZone(allZones.value[0]);
  else if (regions.value[0]) selectRegion(regions.value[0]);
});
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton :loading="loading" @click="load">{{ t('刷新') }}</ElButton>
    </template>
    <div class="zn">
      <!-- 左边：地域和可用区的树 -->
      <KitCard class="zn-tree" :body-style="{ padding: '8px' }">
        <div v-if="policyFilter" class="zn-filter">
          {{
            t('只看单独设置了「{v1}」的可用区', {
              v1: t(POLICY_NAME[policyFilter]),
            })
          }}
          <a href="#" @click.prevent="clearPolicyFilter">{{ t('看全部') }}</a>
        </div>
        <div v-loading="loading">
          <template v-for="r in treeRegions" :key="r.id">
            <button
              class="zn-region"
              :class="{
                on: selected?.kind === 'region' && selected.id === r.id,
              }"
              type="button"
              @click="selectRegion(regionOf(r.id))"
            >
              <span>{{ r.name }}</span>
              <ElTag
                v-if="r.status !== 1"
                disable-transitions
                size="small"
                type="info"
              >
                {{ t(DOMAIN_STATUS[r.status] ?? '') }}
              </ElTag>
            </button>
            <button
              v-for="z in r.zones"
              :key="z.id"
              class="zn-zone"
              :class="{ on: selected?.kind === 'zone' && selected.id === z.id }"
              type="button"
              @click="selectZone(z)"
            >
              <span>{{ z.name }}</span>
              <ElTag
                v-if="healthBad(z.endpoint_health)"
                disable-transitions
                size="small"
                type="danger"
              >
                {{ t('异常') }}
              </ElTag>
              <ElTag
                v-else-if="z.status !== 1"
                disable-transitions
                size="small"
                type="info"
              >
                {{ t(DOMAIN_STATUS[z.status] ?? '') }}
              </ElTag>
              <ElTag
                v-else
                disable-transitions
                size="small"
                :type="STOREFRONT[z.storefront_status]?.type ?? 'info'"
              >
                {{ t(STOREFRONT[z.storefront_status]?.text ?? '') }}
              </ElTag>
            </button>
            <div v-if="r.zones.length === 0" class="zn-empty-zone">
              {{ policyFilter ? t('没有') : t('还没有可用区') }}
            </div>
          </template>
          <ElEmpty
            v-if="!loading && regions.length === 0"
            :description="t('还没有地域，先加一个')"
            :image-size="60"
          />
        </div>
        <div class="zn-add">
          <ElButton
            v-if="can.createRegion"
            size="small"
            @click="selectRegion()"
          >
            + {{ t('地域') }}
          </ElButton>
          <ElButton
            v-if="can.createZone && regions.length > 0"
            size="small"
            @click="newZone"
          >
            + {{ t('可用区') }}
          </ElButton>
        </div>
      </KitCard>

      <!-- 右边：详情 -->
      <div class="zn-main">
        <ElEmpty
          v-if="!selected"
          :description="t('在左边选一个地域或可用区')"
        />

        <!-- 地域 -->
        <KitCard
          v-else-if="selected.kind === 'region'"
          :header="
            selected.id
              ? t('地域 · {v1}', { v1: regionForm.name })
              : t('新建地域')
          "
        >
          <ElForm
            class="zn-form"
            :disabled="!canSaveRegion"
            label-width="110px"
          >
            <ElFormItem :label="t('名称')" required>
              <ElInput
                v-model="regionForm.name"
                :placeholder="t('如 中国香港、华南')"
              />
            </ElFormItem>
            <ElFormItem :label="t('编码')">
              <ElInput
                v-model="regionForm.code"
                :placeholder="t('不填自动生成')"
              />
            </ElFormItem>
            <ElFormItem :label="t('国家 / 城市')">
              <ElInput
                v-model="regionForm.country"
                :placeholder="t('国家')"
                style="width: 160px"
              />
              <ElInput
                v-model="regionForm.city"
                class="zn-gap"
                :placeholder="t('城市')"
                style="width: 160px"
              />
            </ElFormItem>
            <ElFormItem :label="t('状态')">
              <ElRadioGroup v-model="regionForm.status">
                <ElRadioButton
                  v-for="(txt, v) in DOMAIN_STATUS"
                  :key="v"
                  :value="Number(v)"
                >
                  {{ t(txt) }}
                </ElRadioButton>
              </ElRadioGroup>
              <div class="zn-hint">
                {{ t('不是「可用」的地域，它下面的可用区选购页都不显示。') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="t('排序')">
              <ElInputNumber
                v-model="regionForm.sort_order"
                controls-position="right"
                :min="0"
              />
            </ElFormItem>
          </ElForm>
          <div class="zn-foot">
            <ElPopconfirm
              v-if="selected.id && can.deleteRegion"
              :title="
                t('删除地域「{v1}」？下面还有可用区时不能删。', {
                  v1: regionForm.name,
                })
              "
              width="260"
              @confirm="removeSelected"
            >
              <template #reference>
                <ElButton plain type="danger">{{ t('删除') }}</ElButton>
              </template>
            </ElPopconfirm>
            <ElButton
              v-if="canSaveRegion"
              :loading="saving"
              type="primary"
              @click="saveRegion"
            >
              {{ t('保存') }}
            </ElButton>
          </div>
        </KitCard>

        <!-- 可用区 -->
        <template v-else>
          <KitCard
            :header="selected.id ? t('基本信息') : t('新建可用区 · 基本信息')"
          >
            <ElForm
              class="zn-form"
              :disabled="!canSaveZone"
              label-width="110px"
            >
              <ElFormItem :label="t('名称')" required>
                <ElInput
                  v-model="zoneForm.name"
                  :placeholder="t('如 香港一区')"
                />
              </ElFormItem>
              <ElFormItem :label="t('所属地域')" required>
                <ElSelect v-model="zoneForm.region_id" style="width: 240px">
                  <ElOption
                    v-for="r in regions"
                    :key="r.id"
                    :label="r.name"
                    :value="r.id"
                  />
                </ElSelect>
              </ElFormItem>
              <ElFormItem :label="t('编码')">
                <ElInput
                  v-model="zoneForm.code"
                  :placeholder="t('不填自动生成')"
                  style="width: 240px"
                />
                <span v-if="currentZone?.type" class="zn-hint zn-gap"
                  >type: {{ currentZone.type }}</span
                >
              </ElFormItem>
              <ElFormItem :label="t('机房地址')">
                <ElInput
                  v-model="zoneForm.address"
                  :placeholder="t('如 香港将军澳 ×× 数据中心')"
                />
              </ElFormItem>
              <ElFormItem :label="t('前台状态')">
                <ElRadioGroup v-model="zoneForm.storefront_status">
                  <ElRadioButton value="visible">{{ t('显示') }}</ElRadioButton>
                  <ElRadioButton value="sold_out">{{
                    t('售罄')
                  }}</ElRadioButton>
                  <ElRadioButton value="hidden">{{ t('隐藏') }}</ElRadioButton>
                </ElRadioGroup>
              </ElFormItem>
              <ElFormItem :label="t('状态')">
                <ElRadioGroup v-model="zoneForm.status">
                  <ElRadioButton
                    v-for="(txt, v) in DOMAIN_STATUS"
                    :key="v"
                    :value="Number(v)"
                  >
                    {{ t(txt) }}
                  </ElRadioButton>
                </ElRadioGroup>
              </ElFormItem>
              <ElFormItem :label="t('排序')">
                <ElInputNumber
                  v-model="zoneForm.sort_order"
                  controls-position="right"
                  :min="0"
                />
              </ElFormItem>
            </ElForm>
            <div class="zn-hint zn-note">
              {{
                t(
                  '前台状态和下面的最长购买年限这一步只存储，在选购页的可用区接口里返回；下单接口还不按它们拦。「状态」不是可用的可用区，选购页直接不显示。',
                )
              }}
            </div>
          </KitCard>

          <KitCard :header="t('去哪开通')">
            <ElAlert
              class="zn-alert"
              :closable="false"
              show-icon
              :title="
                t(
                  '绑定接入点和上游位置目前只做记录，实际开通位置仍按商品的开通参数。',
                )
              "
              type="warning"
            />
            <ElForm
              class="zn-form"
              :disabled="!canSaveZone"
              label-width="110px"
            >
              <ElFormItem :label="t('接入点')">
                <ElSelect
                  v-if="can.endpoints"
                  v-model="zoneForm.endpoint_id"
                  clearable
                  filterable
                  :placeholder="t('不绑')"
                  style="width: 300px"
                  @change="onEndpointChange"
                  @clear="zoneForm.endpoint_id = 0"
                >
                  <ElOption
                    v-for="e in endpoints"
                    :key="e.id"
                    :label="`${e.title}（${e.plugin_title || e.plugin_name}）`"
                    :value="e.id"
                  />
                </ElSelect>
                <span v-else>{{
                  currentZone?.endpoint_title || t('不绑')
                }}</span>
                <ElTag
                  v-if="
                    zoneForm.endpoint_id &&
                    (boundEndpoint?.health || currentZone?.endpoint_health)
                  "
                  class="zn-gap"
                  disable-transitions
                  size="small"
                  :type="
                    healthBad(
                      boundEndpoint?.health ?? currentZone?.endpoint_health,
                    )
                      ? 'danger'
                      : (boundEndpoint?.health ?? currentZone?.endpoint_health)
                            ?.status === 'ok'
                        ? 'success'
                        : 'info'
                  "
                >
                  {{
                    {
                      error: t('失败'),
                      ok: t('探测:正常'),
                      timeout: t('超时'),
                      unknown: t('未探测'),
                      unsupported: t('不支持探测'),
                    }[
                      (boundEndpoint?.health ?? currentZone?.endpoint_health)!
                        .status
                    ]
                  }}
                </ElTag>
              </ElFormItem>
              <template v-if="zoneForm.endpoint_id">
                <ElFormItem
                  v-if="can.locations && locSupported"
                  :label="t('上游位置')"
                >
                  <div class="zn-locs">
                    <div v-for="f in locFields" :key="f.key" class="zn-loc">
                      <span class="zn-loc-label">{{ f.label }}</span>
                      <ElSelect
                        v-if="f.remote || f.options.length > 0"
                        clearable
                        filterable
                        :loading="locLoading[f.key]"
                        :model-value="zoneForm.upstream_params[f.key] ?? ''"
                        :placeholder="
                          f.depends_on.some((k) => !zoneForm.upstream_params[k])
                            ? t('先选上一级')
                            : t('请选择')
                        "
                        style="width: 200px"
                        @update:model-value="
                          (v: any) => onLocationChange(f, String(v ?? ''))
                        "
                        @visible-change="
                          (open: boolean) =>
                            open &&
                            f.remote &&
                            !locOptions[f.key] &&
                            f.depends_on.every(
                              (k) => zoneForm.upstream_params[k],
                            ) &&
                            loadOptions(f)
                        "
                      >
                        <ElOption
                          v-for="o in optionsOf(f)"
                          :key="o.value"
                          :label="
                            o.label === o.value
                              ? o.label
                              : `${o.label}（ID ${o.value}）`
                          "
                          :value="o.value"
                        />
                      </ElSelect>
                      <ElInput
                        v-else
                        :model-value="zoneForm.upstream_params[f.key] ?? ''"
                        style="width: 200px"
                        @update:model-value="
                          (v: string) => onLocationChange(f, v)
                        "
                      />
                    </div>
                  </div>
                  <div class="zn-hint">
                    {{
                      t(
                        '候选项从接入点实时拉取，保存后连同名称一起存到本地，客户下单时不再去上游查。',
                      )
                    }}
                  </div>
                </ElFormItem>
                <ElFormItem
                  v-else-if="can.locations && !locError"
                  :label="t('上游位置')"
                >
                  <span class="zn-hint">{{
                    t('这类接入点没有可用区级的位置参数，只选接入点即可。')
                  }}</span>
                </ElFormItem>
                <ElFormItem
                  v-else-if="
                    !can.locations &&
                    Object.keys(zoneForm.upstream_labels).length > 0
                  "
                  :label="t('上游位置')"
                >
                  <span>{{ labelsText(zoneForm.upstream_labels) }}</span>
                </ElFormItem>
                <ElAlert
                  v-if="locError"
                  class="zn-alert"
                  :closable="false"
                  show-icon
                  :title="locError"
                  type="error"
                />
              </template>
            </ElForm>
          </KitCard>

          <KitCard :header="t('这里的规矩')">
            <ElForm
              class="zn-form"
              :disabled="!canSaveZone"
              label-width="110px"
            >
              <ElFormItem
                v-for="p in POLICY_ROWS"
                :key="p.key"
                :label="p.label"
              >
                <ElRadioGroup v-model="zoneForm[p.key]">
                  <ElRadioButton value="inherit">
                    {{
                      t('跟随全局（{v1}）', {
                        v1: p.global ? t('开') : t('关'),
                      })
                    }}
                  </ElRadioButton>
                  <ElRadioButton value="on">{{ t('开') }}</ElRadioButton>
                  <ElRadioButton value="off">{{ t('关') }}</ElRadioButton>
                </ElRadioGroup>
                <div class="zn-hint">{{ p.hint }}</div>
              </ElFormItem>
              <ElFormItem :label="t('最长购买年限')">
                <ElInputNumber
                  v-model="zoneForm.max_purchase_years"
                  controls-position="right"
                  :max="10"
                  :min="0"
                />
                <span class="zn-hint zn-gap">{{ t('年，0 表示不限') }}</span>
              </ElFormItem>
            </ElForm>
            <div class="zn-hint zn-note">
              {{
                t(
                  '全站默认的开关在「官网管理 › 内容管理 › 站点信息」的功能开关里改。',
                )
              }}
            </div>
          </KitCard>

          <KitCard v-if="can.routes && selected.id" class="zn-routes">
            <template #header>
              <div class="zn-card-head">
                <span>{{ t('本区线路') }}</span>
                <a
                  class="zn-link"
                  href="#"
                  @click.prevent="goRoutes(selected.id)"
                >
                  {{ t('管理线路 →') }}
                </a>
              </div>
            </template>
            <ElTable
              v-loading="zoneRoutesLoading"
              :data="zoneRoutes"
              :empty-text="t('这个可用区还没有线路')"
              row-key="id"
              size="small"
            >
              <ElTableColumn :label="t('线路')" min-width="140">
                <template #default="{ row }: { row: Route }">
                  <b>{{ row.name }}</b>
                  <span v-if="row.subtitle" class="zn-hint">
                    · {{ row.subtitle }}</span
                  >
                </template>
              </ElTableColumn>
              <ElTableColumn :label="t('适用业务线')" min-width="100">
                <template #default="{ row }: { row: Route }">
                  {{
                    row.business_lines.length === 0
                      ? t('全部业务线')
                      : row.business_lines
                          .map((k) => t(BUILTIN_LINE_NAMES[k] ?? k))
                          .join('、')
                  }}
                </template>
              </ElTableColumn>
              <ElTableColumn :label="t('上游参数')" min-width="120">
                <template #default="{ row }: { row: Route }">
                  <span class="zn-hint">{{ upstreamText(row) || '—' }}</span>
                </template>
              </ElTableColumn>
              <ElTableColumn :label="t('商品 / 实例')" width="90">
                <template #default="{ row }: { row: Route }">
                  {{ row.product_count }} / {{ row.active_instances }}
                </template>
              </ElTableColumn>
              <ElTableColumn :label="t('状态')" width="130">
                <template #default="{ row }: { row: Route }">
                  <span :class="`zn-state--${routeSaleState(row).kind}`">{{
                    t(routeSaleState(row).text)
                  }}</span>
                </template>
              </ElTableColumn>
            </ElTable>
            <div class="zn-hint zn-note">
              {{
                t(
                  '这个可用区换了接入点后，勾了本区线路的商品（手工交付的除外）会不再满足开通位置限制：在商品的「可售范围」里标红，客户下单被拒。换之前先看接入点的影响面。',
                )
              }}
            </div>
          </KitCard>

          <div class="zn-foot">
            <span v-if="currentZone" class="zn-hint">
              {{ t('已开放的镜像 {v1} 个', { v1: currentZone.image_count }) }}
            </span>
            <span class="zn-sp"></span>
            <ElPopconfirm
              v-if="selected.id && can.deleteZone"
              :title="
                t(
                  '删除可用区「{v1}」？有在用实例、子级或资源池时不能删；镜像的开放关系一起清掉。',
                  { v1: zoneForm.name },
                )
              "
              width="300"
              @confirm="removeSelected"
            >
              <template #reference>
                <ElButton plain type="danger">{{ t('删除') }}</ElButton>
              </template>
            </ElPopconfirm>
            <ElButton
              v-if="canSaveZone"
              :loading="saving"
              type="primary"
              @click="saveZone"
            >
              {{ t('保存') }}
            </ElButton>
          </div>
        </template>
      </div>
    </div>
  </KitPage>
</template>

<style scoped>
.zn-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.zn-link {
  font-size: 13px;
  font-weight: 400;
  color: var(--el-color-primary);
}

.zn-state--bad {
  color: var(--el-color-danger);
}

.zn-state--warn {
  color: var(--el-color-warning);
}

.zn-state--ok {
  color: var(--el-color-success);
}

.zn {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.zn-tree {
  position: sticky;
  top: 12px;
  flex: none;
  width: 240px;
}

.zn-main {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.zn-region,
.zn-zone {
  display: flex;
  gap: 6px;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 7px 10px;
  font-size: 14px;
  color: var(--el-text-color-primary);
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.zn-region {
  margin-top: 4px;
  font-weight: 600;
}

.zn-zone {
  padding-left: 22px;
}

.zn-region:hover,
.zn-zone:hover {
  background: var(--el-fill-color-light);
}

.zn-region.on,
.zn-zone.on {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}

.zn-empty-zone {
  padding: 4px 22px;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.zn-add {
  display: flex;
  gap: 6px;
  padding: 10px 6px 4px;
  margin-top: 6px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.zn-filter {
  padding: 6px 8px;
  margin-bottom: 6px;
  font-size: 12px;
  color: var(--el-color-warning-dark-2);
  background: var(--el-color-warning-light-9);
  border-radius: 4px;
}

.zn-filter a {
  margin-left: 6px;
  color: var(--el-color-primary);
}

.zn-form {
  max-width: 760px;
}

.zn-hint {
  font-size: 12px;
  line-height: 18px;
  color: var(--el-text-color-secondary);
}

.zn-form .zn-hint {
  flex: 0 0 100%;
}

.zn-form .zn-gap.zn-hint,
.zn-gap {
  flex: none;
  margin-left: 8px;
}

.zn-note {
  padding-top: 4px;
}

.zn-alert {
  margin-bottom: 12px;
}

.zn-locs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
}

.zn-loc {
  display: flex;
  gap: 6px;
  align-items: center;
}

.zn-loc-label {
  font-size: 13px;
  color: var(--el-text-color-regular);
}

.zn-foot {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: flex-end;
}

.zn-sp {
  flex: 1;
}

@media (width <= 900px) {
  .zn {
    flex-direction: column;
  }

  .zn-tree {
    position: static;
    width: 100%;
  }
}
</style>

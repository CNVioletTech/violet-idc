<script lang="ts" setup>
/**
 * 接入点（资源与实例 › 接入点）：开通插件连的每一个上游（一套魔方云、一个 PVE 集群……）一行。
 * 带通讯状态（后台定时探测 + 手动测试连接）、绑定的可用区、导入的镜像数，点开看影响面。
 *
 * 接口见 smart 仓库 docs/delivery-frontend-api.md 第 1 节。插件管理页里原来的「接入点」弹窗照旧能用，
 * 两边改的是同一张表。新增、编辑时可以先测还没保存的配置（不落库）。
 */
import type {
  Endpoint,
  EndpointHealth,
  EndpointImpact,
  ProbeResult,
  ProvisionerPlugin,
} from '#/api/admin-delivery';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElDialog,
  ElDrawer,
  ElForm,
  ElFormItem,
  ElInput,
  ElOption,
  ElPopconfirm,
  ElSelect,
  ElSpace,
  ElSwitch,
  ElTable,
  ElTableColumn,
  ElTag,
  ElTooltip,
} from 'element-plus';

import { hasPermission, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import { canVisit } from '#/admin/page-link';
import {
  createEndpoint,
  deleteEndpoint,
  getEndpointImpact,
  listEndpoints,
  listProvisionerPlugins,
  PROBE_LOGIN_CONFIG_KEY,
  PROBE_LOGIN_PLUGINS,
  testAllEndpoints,
  testEndpoint,
  testEndpointConfig,
  updateEndpoint,
} from '#/api/admin-delivery';
import { listSysConfigs } from '#/api/admin-settings';

defineOptions({ name: 'AdminDeliveryEndpoints' });

const router = useRouter();

const can = {
  create: hasPermission('admin:provisioner-endpoints:post'),
  delete: hasPermission('admin:provisioner-endpoints::delete'),
  impact: hasPermission('admin:provisioner-endpoints::impact:get'),
  routes: hasPermission('admin:routes:get'),
  importImages: hasPermission('admin:os-images:import:post'),
  // 「导入镜像」是带着接入点去镜像页的「镜像版本」页签里导入：进不去那个页签（没有「镜像-查看」）就点不了
  imagesPage: canVisit(router, '/deliver/images', 'images'),
  // 可用区的名字链到「地域与可用区」页：进不去（没有「地域-查看」）就只显示名字
  zonesPage: canVisit(router, '/deliver/zones'),
  test: hasPermission('admin:provisioner-endpoints::test:post'),
  testAll: hasPermission('admin:provisioner-endpoints:test-all:post'),
  testConfig: hasPermission('admin:provisioner-endpoints:test:post'),
  update: hasPermission('admin:provisioner-endpoints::put'),
};

const loading = ref(false);
const rows = ref<Endpoint[]>([]);
const pluginFilter = ref('');
const keyword = ref('');

/** 通讯状态的叫法和颜色 */
const HEALTH: Record<
  string,
  { text: string; type: 'danger' | 'info' | 'success' | 'warning' }
> = {
  error: { text: '失败', type: 'danger' },
  ok: { text: '探测:正常', type: 'success' },
  timeout: { text: '超时', type: 'danger' },
  unknown: { text: '未探测', type: 'info' },
  unsupported: { text: '不支持探测', type: 'info' },
};

const healthText = (h?: EndpointHealth | null) => {
  const s = h?.status ?? 'unknown';
  const base = t(HEALTH[s]?.text ?? s);
  return s === 'ok' ? `${base} · ${h!.latency_ms}ms` : base;
};
const healthType = (h?: EndpointHealth | null) =>
  HEALTH[h?.status ?? 'unknown']?.type ?? 'info';

/**
 * 没开定时探测的接入点（老魔方财务：每次探测都得重新登录上游，默认只能手动测试）：
 * 通讯状态显示「未开启定时探测」，不算异常，不进上面的异常提示条。
 */
const probeLogin = ref(false);
async function loadProbeLogin() {
  if (!hasPermission('admin:config:list:get')) return;
  try {
    const list = await listSysConfigs();
    probeLogin.value =
      list.find((c) => c.key === PROBE_LOGIN_CONFIG_KEY)?.value === '1';
  } catch {
    /* 取不到按默认（不跑） */
  }
}
const noScheduledProbe = (e: Endpoint) =>
  PROBE_LOGIN_PLUGINS.has(e.plugin_name) && !probeLogin.value;

const isAbnormal = (e: Endpoint) =>
  e.enabled &&
  !noScheduledProbe(e) &&
  (e.health?.status === 'error' || e.health?.status === 'timeout');

/** 类型筛选的候选：列表里出现过的插件 */
const pluginOptions = computed(() => {
  const m = new Map<string, string>();
  for (const e of rows.value)
    m.set(e.plugin_name, e.plugin_title || e.plugin_name);
  return [...m].map(([value, label]) => ({ label, value }));
});

const shown = computed(() => {
  const k = keyword.value.trim().toLowerCase();
  return rows.value.filter(
    (e) =>
      (!pluginFilter.value || e.plugin_name === pluginFilter.value) &&
      (!k ||
        e.title.toLowerCase().includes(k) ||
        e.api_url.toLowerCase().includes(k)),
  );
});

/* ---------- 通讯异常的提示条 ---------- */
const abnormal = computed(() => rows.value.filter((e) => isAbnormal(e)));
const impactOf = reactive<Record<number, EndpointImpact>>({});
const abnormalSummary = computed(() => {
  const zones = new Set<number>();
  const products = new Map<number, number>();
  const routes = new Set<number>();
  let instances = 0;
  let known = true;
  for (const e of abnormal.value) {
    for (const z of e.zones) zones.add(z.id);
    const imp = impactOf[e.id];
    if (!imp) {
      known = false;
      continue;
    }
    for (const p of imp.products) products.set(p.id, p.status);
    for (const r of imp.routes ?? []) routes.add(r.id);
    instances += imp.active_instances;
  }
  return {
    instances,
    routes: routes.size,
    known,
    onSale: [...products.values()].filter((s) => s === 1).length,
    products: products.size,
    zones: zones.size,
  };
});

async function loadAbnormalImpact() {
  if (!can.impact) return;
  await Promise.all(
    abnormal.value.map((e) =>
      getEndpointImpact(e.id)
        .then((d) => (impactOf[e.id] = d))
        .catch(() => {}),
    ),
  );
}

async function load() {
  loading.value = true;
  try {
    rows.value = await listEndpoints();
    await loadAbnormalImpact();
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    loading.value = false;
  }
}

/* ---------- 测试连接 ---------- */
const testing = ref<Record<number, boolean>>({});
const testingAll = ref(false);

function applyProbe(r: ProbeResult) {
  const row = rows.value.find((e) => e.id === r.endpoint_id);
  if (!row) return;
  row.health = {
    consecutive_failures: r.ok
      ? 0
      : (row.health?.consecutive_failures ?? 0) + (r.supported ? 1 : 0),
    last_error: r.error,
    last_probe_at: r.probed_at.replace('T', ' ').slice(0, 19),
    last_source: 'manual',
    last_success_at: r.ok
      ? r.probed_at.replace('T', ' ').slice(0, 19)
      : (row.health?.last_success_at ?? ''),
    latency_ms: r.latency_ms,
    status: r.status,
  };
}

function probeMessage(r: ProbeResult) {
  if (!r.supported) {
    KitMessage.info(t('「{v1}」这类接入点不支持探测', { v1: r.title }));
  } else if (r.ok) {
    KitMessage.success(
      t('「{v1}」连接成功，耗时 {v2}ms', { v1: r.title, v2: r.latency_ms }),
    );
  } else {
    KitMessage.error(
      t('「{v1}」连接失败：{v2}', { v1: r.title, v2: r.error || r.status }),
    );
  }
}

async function test(row: Endpoint) {
  testing.value[row.id] = true;
  try {
    const r = await testEndpoint(row.id);
    applyProbe(r);
    probeMessage(r);
    if (!r.ok && r.supported) await loadAbnormalImpact();
  } catch (error: any) {
    KitMessage.error(error?.message || t('测试失败'));
  } finally {
    testing.value[row.id] = false;
  }
}

async function testAll() {
  testingAll.value = true;
  try {
    const list = await testAllEndpoints();
    list.forEach((r) => applyProbe(r));
    const bad = list.filter((r) => r.supported && !r.ok).length;
    const okCount = list.filter((r) => r.ok).length;
    (bad > 0 ? KitMessage.warning : KitMessage.success)(
      t('测了 {v1} 个：正常 {v2} 个，失败 {v3} 个', {
        v1: list.length,
        v2: okCount,
        v3: bad,
      }),
    );
    await loadAbnormalImpact();
  } catch (error: any) {
    KitMessage.error(error?.message || t('测试失败'));
  } finally {
    testingAll.value = false;
  }
}

/* ---------- 影响面 ---------- */
const impactOpen = ref(false);
const impactLoading = ref(false);
const impact = ref<EndpointImpact | null>(null);
const impactRow = ref<Endpoint | null>(null);

const PRODUCT_STATUS: Record<
  number,
  { text: string; type: 'info' | 'success' | 'warning' }
> = {
  1: { text: '上架', type: 'success' },
  2: { text: '下架', type: 'info' },
  3: { text: '维护', type: 'warning' },
};
const INSTANCE_STATUS: Record<string, string> = {
  '0': '待开通',
  '1': '运行中',
  '2': '已暂停',
  '3': '已过期',
};

async function openImpact(row: Endpoint) {
  impactRow.value = row;
  impact.value = null;
  impactOpen.value = true;
  impactLoading.value = true;
  try {
    impact.value = await getEndpointImpact(row.id);
    impactOf[row.id] = impact.value;
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    impactLoading.value = false;
  }
}

function goZone(id: number) {
  impactOpen.value = false;
  router.push({ path: '/deliver/zones', query: { zone: String(id) } });
}

function goRoutes(zoneId: number) {
  impactOpen.value = false;
  router.push({ path: '/deliver/routes', query: { zone: String(zoneId) } });
}

function goImport(row: Endpoint) {
  router.push({
    path: '/deliver/images',
    query: { import: String(row.id), tab: 'images' },
  });
}

/* ---------- 新增 / 编辑 ---------- */
const plugins = ref<ProvisionerPlugin[]>([]);
const pluginsLoaded = ref(false);
const editOpen = ref(false);
const saving = ref(false);
const formTesting = ref(false);
const formProbe = ref<null | ProbeResult>(null);
const form = reactive({
  config: {} as Record<string, string>,
  enabled: true,
  id: 0,
  plugin_name: '',
  title: '',
});

async function loadPlugins() {
  if (pluginsLoaded.value) return;
  try {
    plugins.value = await listProvisionerPlugins();
  } catch {
    /* 没有「插件-查看」权限：编辑时按这个接入点现有的配置项画表单 */
  } finally {
    pluginsLoaded.value = true;
  }
}

const formPlugin = computed(() =>
  plugins.value.find((p) => p.name === form.plugin_name),
);

/** 表单上的配置项：有插件的配置说明就按它画，取不到就按这一行现有的键 */
type ConfigField = NonNullable<ProvisionerPlugin['config_schema']>[number];
const formFields = computed((): ConfigField[] => {
  const schema = formPlugin.value?.config_schema;
  if (schema?.length) return schema;
  return Object.keys(form.config).map((key) => ({
    key,
    label: key,
    secret: form.config[key] === '******',
    type: 'text',
  }));
});

/**
 * 配置项下面的说明：文本框的说明当占位提示，下拉、开关、多行、密钥框放不下，写在框下面。
 * 「上游时区」（老魔方财务、通用上游，后端 8b780a9）另写一句白话：选错的后果是续费同步多续或少续。
 */
const UPSTREAM_TZ_NOTE =
  '上游返回的到期日不带时区时按它来算，选错会导致续费同步多续或少续。上游服务器（或它的 Docker 容器）没设时区时一般是 UTC，请对照上游后台显示的时间选；没配过的按东八区。';
function fieldNote(f: ConfigField): string {
  if (f.key === 'upstream_timezone') return t(UPSTREAM_TZ_NOTE);
  if (!f.help) return '';
  return f.secret || ['select', 'switch', 'textarea'].includes(f.type ?? '')
    ? f.help
    : '';
}

function fillConfig(existing: Record<string, string> = {}) {
  const cfg: Record<string, string> = { ...existing };
  for (const f of formPlugin.value?.config_schema ?? []) {
    if (cfg[f.key] === undefined) cfg[f.key] = String(f.default ?? '');
  }
  form.config = cfg;
}

async function openEdit(row?: Endpoint) {
  await loadPlugins();
  Object.assign(form, {
    enabled: row ? row.enabled : true,
    id: row?.id ?? 0,
    plugin_name: row?.plugin_name ?? pluginFilter.value ?? '',
    title: row?.title ?? '',
  });
  fillConfig(row?.config ?? {});
  formProbe.value = null;
  secretRefill.value = '';
  editOpen.value = true;
}

/**
 * 编辑时改了地址等非密钥项、密钥还是 ****** 就点测试连接或保存：后端不再沿用库里的密钥，回 72916
 * （保存时什么都不存，后端 1319ae9 起）。把还是 ****** 的密钥框清空，并在对话框里说明原因
 * （防止已保存的密钥被发到别的地址）。secretRefill 记着是测试还是保存时碰到的，说法不同。
 */
const secretRefill = ref<'' | 'save' | 'test'>('');
function clearMaskedSecrets() {
  for (const f of formFields.value) {
    if (f.secret && form.config[f.key] === '******') form.config[f.key] = '';
  }
}

function onPluginChange() {
  fillConfig({});
  formProbe.value = null;
}

async function testForm() {
  if (!form.id && !form.plugin_name) {
    KitMessage.warning(t('先选插件'));
    return;
  }
  formTesting.value = true;
  formProbe.value = null;
  try {
    formProbe.value = await testEndpointConfig(
      form.id
        ? { config: form.config, endpoint_id: form.id }
        : { config: form.config, plugin_name: form.plugin_name },
    );
    secretRefill.value = '';
  } catch (error: any) {
    if (error?.code === 72_916) {
      clearMaskedSecrets();
      secretRefill.value = 'test';
      KitMessage.warning(t('请重新填写密钥后再测试连接'));
    } else {
      KitMessage.error(error?.message || t('测试失败'));
    }
  } finally {
    formTesting.value = false;
  }
}

async function save() {
  if (!form.title.trim()) {
    KitMessage.warning(t('请填写接入点名称'));
    return;
  }
  if (!form.id && !form.plugin_name) {
    KitMessage.warning(t('先选插件'));
    return;
  }
  saving.value = true;
  try {
    const body = {
      config: form.config,
      enabled: form.enabled,
      title: form.title.trim(),
    };
    await (form.id
      ? updateEndpoint(form.id, body)
      : createEndpoint({ ...body, plugin_name: form.plugin_name }));
    KitMessage.success(t('已保存'));
    secretRefill.value = '';
    editOpen.value = false;
    await load();
  } catch (error: any) {
    if (error?.code === 72_916) {
      // 改了地址等配置却没重填密钥：后端什么都没存，和测试连接一样清空密钥框、提示重填再保存
      clearMaskedSecrets();
      secretRefill.value = 'save';
      KitMessage.warning(t('接入点的地址等配置改了，请重新填写密钥再保存'));
    } else {
      KitMessage.error(error?.message || t('保存失败'));
    }
  } finally {
    saving.value = false;
  }
}

async function remove(row: Endpoint) {
  try {
    await deleteEndpoint(row.id);
    KitMessage.success(t('已删除'));
    await load();
  } catch (error: any) {
    KitMessage.error(error?.message || t('删除失败（可能有实例仍在使用）'));
  }
}

onMounted(() => {
  loadProbeLogin();
  load();
});
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton v-if="can.testAll" :loading="testingAll" @click="testAll">
        {{ t('全部测试连接') }}
      </ElButton>
      <ElButton v-if="can.create" type="primary" @click="openEdit()">
        {{ t('新增接入点') }}
      </ElButton>
    </template>

    <ElAlert
      v-if="abnormal.length > 0"
      class="ep-alert"
      :closable="false"
      show-icon
      type="error"
    >
      <template #title>
        <b>
          {{
            t('{v1} 通讯异常', {
              v1: abnormal
                .map((e) =>
                  (e.health?.consecutive_failures ?? 0) > 1
                    ? t('「{v1}」连续 {v2} 次{v3}', {
                        v1: e.title,
                        v2: e.health!.consecutive_failures,
                        v3: t(HEALTH[e.health!.status]?.text ?? ''),
                      })
                    : t('「{v1}」{v2}', {
                        v1: e.title,
                        v2: t(HEALTH[e.health!.status]?.text ?? ''),
                      }),
                )
                .join('、'),
            })
          }}
        </b>
        <span v-if="abnormalSummary.known">
          {{
            t(
              '，影响 {v1} 个可用区、{v5} 条线路、{v2} 个商品（在售 {v3} 个）、{v4} 台在用实例。',
              {
                v1: abnormalSummary.zones,
                v2: abnormalSummary.products,
                v3: abnormalSummary.onSale,
                v4: abnormalSummary.instances,
                v5: abnormalSummary.routes,
              },
            )
          }}
        </span>
        <span v-else>
          {{ t('，影响 {v1} 个可用区。', { v1: abnormalSummary.zones }) }}
        </span>
        <template v-if="can.impact">
          <a
            v-for="e in abnormal"
            :key="e.id"
            class="ep-link"
            href="#"
            @click.prevent="openImpact(e)"
          >
            {{ t('查看「{v1}」的影响面', { v1: e.title }) }}
          </a>
        </template>
      </template>
    </ElAlert>

    <KitCard :body-style="{ paddingTop: '8px' }">
      <div class="ep-bar">
        <ElSpace wrap>
          <ElSelect
            v-model="pluginFilter"
            clearable
            :placeholder="t('类型')"
            style="width: 160px"
          >
            <ElOption
              v-for="o in pluginOptions"
              :key="o.value"
              :label="o.label"
              :value="o.value"
            />
          </ElSelect>
          <ElInput
            v-model="keyword"
            clearable
            :placeholder="t('名称 / API 地址')"
            style="width: 220px"
          />
          <ElButton :loading="loading" @click="load">{{ t('刷新') }}</ElButton>
        </ElSpace>
        <span class="ep-hint">
          {{
            t(
              '通讯状态由后台定时探测（间隔在「系统管理 › 系统配置」里改），也可以手动测试连接；探测都是只读调用，不会在上游开机器。',
            )
          }}
        </span>
      </div>
      <ElTable v-loading="loading" :data="shown" row-key="id">
        <ElTableColumn :label="t('名称')" min-width="140">
          <template #default="{ row }: { row: Endpoint }">
            <b>{{ row.title }}</b>
            <ElTag
              v-if="!row.enabled"
              class="ep-gap"
              disable-transitions
              size="small"
              type="info"
            >
              {{ t('停用') }}
            </ElTag>
            <div class="ep-sub">#{{ row.id }}</div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('类型')" width="100">
          <template #default="{ row }: { row: Endpoint }">
            {{ row.plugin_title || row.plugin_name }}
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('API 地址')" min-width="160">
          <template #default="{ row }: { row: Endpoint }">
            <span class="ep-mono">{{ row.api_url || '—' }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('通讯状态')" width="150">
          <template #default="{ row }: { row: Endpoint }">
            <template v-if="noScheduledProbe(row)">
              <ElTooltip
                :content="
                  t(
                    '老魔方财务每次探测都要重新登录上游，默认不做定时探测，只能点「测试连接」手动测。',
                  )
                "
                placement="top"
              >
                <ElTag disable-transitions size="small" type="info">
                  {{ t('未开启定时探测') }}
                </ElTag>
              </ElTooltip>
              <div v-if="row.health?.last_probe_at" class="ep-sub">
                {{ t('上次手动测试：{v1}', { v1: healthText(row.health) }) }}
                · {{ row.health.last_probe_at }}
              </div>
              <div v-else class="ep-sub">{{ t('只能手动测试连接') }}</div>
            </template>
            <ElTooltip
              v-else
              :disabled="!row.health?.last_probe_at"
              placement="top"
            >
              <template #content>
                <div>
                  {{ t('最近一次探测') }}：{{ row.health?.last_probe_at }} （{{
                    row.health?.last_source === 'manual'
                      ? t('手动')
                      : t('定时')
                  }}）
                </div>
                <div v-if="row.health?.last_success_at">
                  {{ t('最近一次成功') }}：{{ row.health.last_success_at }}
                </div>
                <div v-if="row.health?.last_error">
                  {{ t('原因') }}：{{ row.health.last_error }}
                </div>
              </template>
              <ElTag
                disable-transitions
                size="small"
                :type="healthType(row.health)"
              >
                {{ healthText(row.health) }}
              </ElTag>
            </ElTooltip>
            <div
              v-if="row.health?.last_error && isAbnormal(row)"
              class="ep-sub ep-err"
              :title="row.health.last_error"
            >
              {{ row.health.last_error }}
            </div>
            <div
              v-else-if="row.health?.last_probe_at && !noScheduledProbe(row)"
              class="ep-sub"
            >
              {{ row.health.last_probe_at }}
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('绑定可用区')" min-width="120">
          <template #default="{ row }: { row: Endpoint }">
            <template v-if="row.zones.length > 0">
              <template v-for="(z, i) in row.zones" :key="z.id">
                <a
                  v-if="can.zonesPage"
                  class="ep-zone"
                  href="#"
                  @click.prevent="goZone(z.id)"
                  >{{ z.name }}</a
                ><span v-else>{{ z.name }}</span
                ><span v-if="i < row.zones.length - 1">、</span>
              </template>
            </template>
            <span v-else class="ep-sub">{{ t('没有可用区绑定') }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('镜像')" align="center" width="60">
          <template #default="{ row }: { row: Endpoint }">
            {{ row.image_import_supported ? row.image_count : '—' }}
          </template>
        </ElTableColumn>
        <!-- 日期、时间分两行：1440 宽时整张表放得下，这一列不会被右边固定的操作列压住 -->
        <ElTableColumn :label="t('上次导入')" width="110">
          <template #default="{ row }: { row: Endpoint }">
            <template v-if="row.last_image_import_at">
              <div>{{ row.last_image_import_at.slice(0, 10) }}</div>
              <div class="ep-sub">{{ row.last_image_import_at.slice(11) }}</div>
            </template>
            <span v-else>—</span>
          </template>
        </ElTableColumn>
        <ElTableColumn
          align="right"
          fixed="right"
          :label="t('操作')"
          width="290"
        >
          <template #default="{ row }: { row: Endpoint }">
            <ElButton
              v-if="can.test && row.probe_supported"
              link
              :loading="testing[row.id]"
              type="primary"
              @click="test(row)"
            >
              {{ t('测试连接') }}
            </ElButton>
            <!-- 有导入权限但进不去镜像页（没有「镜像-查看」）：按钮置灰，鼠标停上去说明原因 -->
            <ElButton
              v-if="can.importImages && row.image_import_supported"
              :disabled="!can.imagesPage"
              link
              :title="
                can.imagesPage
                  ? undefined
                  : t('导入要在镜像页里操作，你的角色没有「镜像-查看」权限')
              "
              type="primary"
              @click="goImport(row)"
            >
              {{ t('导入镜像') }}
            </ElButton>
            <ElButton
              v-if="can.impact"
              link
              type="primary"
              @click="openImpact(row)"
            >
              {{ t('影响面') }}
            </ElButton>
            <ElButton
              v-if="can.update"
              link
              type="primary"
              @click="openEdit(row)"
            >
              {{ t('编辑') }}
            </ElButton>
            <ElPopconfirm
              v-if="can.delete"
              :title="
                t('删除接入点「{v1}」？有存活实例引用时会被拒绝。', {
                  v1: row.title,
                })
              "
              width="260"
              @confirm="remove(row)"
            >
              <template #reference>
                <ElButton link type="danger">{{ t('删除') }}</ElButton>
              </template>
            </ElPopconfirm>
          </template>
        </ElTableColumn>
      </ElTable>
    </KitCard>

    <!-- 影响面 -->
    <ElDrawer
      v-model="impactOpen"
      append-to-body
      size="min(560px, 94vw)"
      :title="t('影响面 · {v1}', { v1: impactRow?.title ?? '' })"
    >
      <div v-loading="impactLoading" class="ep-impact">
        <template v-if="impact">
          <div class="kit-facts">
            <div class="kit-fact">
              <div class="kit-fact__k">{{ t('通讯状态') }}</div>
              <div class="kit-fact__v">
                <ElTag disable-transitions :type="healthType(impact.health)">
                  {{ healthText(impact.health) }}
                </ElTag>
              </div>
              <div v-if="impact.health?.last_error" class="kit-fact__s">
                {{ impact.health.last_error }}
              </div>
            </div>
            <div class="kit-fact">
              <div class="kit-fact__k">{{ t('可用区') }}</div>
              <div class="kit-fact__v">{{ impact.zones.length }}</div>
            </div>
            <div class="kit-fact">
              <div class="kit-fact__k">{{ t('商品（在售）') }}</div>
              <div class="kit-fact__v">
                {{ impact.products.length }}（{{ impact.on_sale_products }}）
              </div>
            </div>
            <div class="kit-fact">
              <div class="kit-fact__k">{{ t('在用实例') }}</div>
              <div class="kit-fact__v">{{ impact.active_instances }}</div>
              <div class="kit-fact__s">
                <span
                  v-for="(n, s) in impact.instances_by_status"
                  :key="s"
                  class="ep-gap"
                >
                  {{ t(INSTANCE_STATUS[s] ?? String(s)) }} {{ n }}
                </span>
              </div>
            </div>
          </div>
          <h4>{{ t('绑定这个接入点的可用区') }}</h4>
          <p v-if="impact.zones.length === 0" class="ep-sub">
            {{ t('没有可用区绑定它') }}
          </p>
          <ul v-else class="ep-list">
            <li v-for="z in impact.zones" :key="z.id">
              <a
                v-if="can.zonesPage"
                class="ep-link"
                href="#"
                @click.prevent="goZone(z.id)"
              >
                {{ z.region_name }} › {{ z.name }}
              </a>
              <span v-else>{{ z.region_name }} › {{ z.name }}</span>
            </li>
          </ul>
          <h4>{{ t('开通参数里选了它的商品') }}</h4>
          <p v-if="impact.products.length === 0" class="ep-sub">
            {{ t('没有商品选了它') }}
          </p>
          <ul v-else class="ep-list">
            <li v-for="p in impact.products" :key="p.id">
              {{ p.name }}
              <ElTag
                class="ep-gap"
                disable-transitions
                size="small"
                :type="PRODUCT_STATUS[p.status]?.type ?? 'info'"
              >
                {{ t(PRODUCT_STATUS[p.status]?.text ?? String(p.status)) }}
              </ElTag>
            </li>
          </ul>
          <template v-if="impact.routes">
            <h4>{{ t('这些可用区里的线路') }}</h4>
            <p class="ep-sub">
              {{
                t(
                  '停了这个接入点，这些线路上的新单开不出来（手工交付的商品除外）。',
                )
              }}
            </p>
            <p v-if="impact.routes.length === 0" class="ep-sub">
              {{ t('没有线路') }}
            </p>
            <ul v-else class="ep-list">
              <li v-for="r in impact.routes" :key="r.id">
                <a
                  v-if="can.routes"
                  class="ep-link"
                  href="#"
                  @click.prevent="goRoutes(r.zone_id)"
                  >{{ r.zone_name }} › {{ r.name }}</a
                >
                <span v-else>{{ r.zone_name }} › {{ r.name }}</span>
                <ElTag
                  v-if="r.status !== 1"
                  class="ep-gap"
                  disable-transitions
                  size="small"
                  type="info"
                >
                  {{ t('停用') }}
                </ElTag>
                <ElTag
                  v-else-if="!r.allow_new"
                  class="ep-gap"
                  disable-transitions
                  size="small"
                  type="warning"
                >
                  {{ t('停售') }}
                </ElTag>
                <span class="ep-sub ep-gap">
                  {{
                    t('{v1} 个商品勾了它，{v2} 台实例', {
                      v1: r.product_count,
                      v2: r.active_instances,
                    })
                  }}
                </span>
              </li>
            </ul>
          </template>
          <template v-if="impact.scope_products">
            <h4>{{ t('可售范围受影响的商品') }}</h4>
            <p class="ep-sub">
              {{
                t(
                  '开通参数选了这个接入点、或勾的线路所在可用区绑了它的商品。标红的商品有线路已不满足开通位置限制：客户选那几条线路下单会被拒，去商品的「可售范围」里处理。',
                )
              }}
            </p>
            <p v-if="impact.scope_products.length === 0" class="ep-sub">
              {{ t('没有') }}
            </p>
            <ul v-else class="ep-list">
              <li
                v-for="p in impact.scope_products"
                :key="p.id"
                :class="{ 'ep-bad': !p.scope_ok }"
              >
                {{ p.name }}
                <ElTag
                  class="ep-gap"
                  disable-transitions
                  size="small"
                  :type="PRODUCT_STATUS[p.status]?.type ?? 'info'"
                >
                  {{ t(PRODUCT_STATUS[p.status]?.text ?? String(p.status)) }}
                </ElTag>
                <ElTag
                  class="ep-gap"
                  disable-transitions
                  size="small"
                  :type="p.scope_ok ? 'success' : 'danger'"
                >
                  {{ p.scope_ok ? t('可售范围正常') : t('有线路不满足限制') }}
                </ElTag>
                <ul v-if="p.problems.length > 0" class="ep-problems">
                  <li v-for="(x, i) in p.problems" :key="i">{{ x }}</li>
                </ul>
              </li>
            </ul>
          </template>
          <p class="ep-sub">
            {{
              t('从它导入的镜像 {v1} 个。', {
                v1: impact.image_count,
              })
            }}
          </p>
        </template>
      </div>
    </ElDrawer>

    <!-- 新增 / 编辑 -->
    <ElDialog
      v-model="editOpen"
      append-to-body
      :title="form.id ? t('编辑接入点') : t('新增接入点')"
      width="620px"
    >
      <ElForm label-width="140px">
        <ElFormItem :label="t('插件')" required>
          <ElSelect
            v-if="!form.id"
            v-model="form.plugin_name"
            filterable
            :placeholder="t('选开通插件')"
            style="width: 100%"
            @change="onPluginChange"
          >
            <ElOption
              v-for="p in plugins"
              :key="p.name"
              :label="p.enabled ? p.title : `${p.title}（${t('插件未启用')}）`"
              :value="p.name"
            />
          </ElSelect>
          <span v-else>{{ formPlugin?.title || form.plugin_name }}</span>
        </ElFormItem>
        <ElFormItem :label="t('接入点名称')" required>
          <ElInput
            v-model="form.title"
            :placeholder="t('如「华东集群1」「上游A」')"
          />
        </ElFormItem>
        <ElFormItem :label="t('启用')">
          <ElSwitch v-model="form.enabled" />
        </ElFormItem>
        <ElFormItem
          v-for="f in formFields"
          :key="f.key"
          :label="f.label"
          :required="!!f.required"
        >
          <ElSwitch
            v-if="f.type === 'switch'"
            v-model="form.config[f.key]"
            active-value="1"
            inactive-value="0"
          />
          <ElSelect
            v-else-if="f.type === 'select'"
            v-model="form.config[f.key]"
            :placeholder="t('请选择')"
            style="width: 100%"
          >
            <ElOption
              v-for="o in f.options || []"
              :key="o.value"
              :label="o.label"
              :value="o.value"
            />
          </ElSelect>
          <ElInput
            v-else-if="f.type === 'textarea'"
            v-model="form.config[f.key]"
            :rows="3"
            type="textarea"
          />
          <ElInput
            v-else
            v-model="form.config[f.key]"
            :placeholder="
              f.secret
                ? secretRefill
                  ? t('请重新填写密钥')
                  : t('已配置时显示为 ******，保持原样即不修改')
                : f.help || ''
            "
            :show-password="!!f.secret"
            :type="f.secret ? 'password' : 'text'"
          />
          <div v-if="fieldNote(f)" class="ep-help">{{ fieldNote(f) }}</div>
        </ElFormItem>
      </ElForm>
      <ElAlert
        v-if="secretRefill"
        class="ep-refill"
        :closable="false"
        show-icon
        :title="
          secretRefill === 'save'
            ? t(
                '改了接口地址等配置后，保存时不会沿用已保存的密钥，请重新填写密钥再保存。这次什么都没保存。',
              )
            : t(
                '改了接口地址等配置后，测试连接不会带上已保存的密钥，请重新填写密钥再测试。',
              )
        "
        :description="
          secretRefill === 'save'
            ? t(
                '这是为了防止已保存的密钥被发到别的地址：改了地址却留着旧密钥，定时探测会带着它去连新地址。密钥框已经清空，填好后再点保存。',
              )
            : t(
                '这是为了防止已保存的密钥被发到别的地址：只有「测试连接」权限的人不能借着改地址把密钥带到别的服务器。密钥框已经清空，填好后再点测试。',
              )
        "
        type="warning"
      />
      <ElAlert
        v-if="formProbe"
        :closable="false"
        show-icon
        :title="
          !formProbe.supported
            ? t('这类接入点不支持探测')
            : formProbe.ok
              ? t('连接成功，耗时 {v1}ms（还没保存）', {
                  v1: formProbe.latency_ms,
                })
              : t('连接失败：{v1}', { v1: formProbe.error || formProbe.status })
        "
        :type="
          !formProbe.supported ? 'info' : formProbe.ok ? 'success' : 'error'
        "
      />
      <template #footer>
        <ElButton
          v-if="can.testConfig"
          :loading="formTesting"
          @click="testForm"
        >
          {{ t('测试连接（不保存）') }}
        </ElButton>
        <ElButton @click="editOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="save">
          {{ t('保存') }}
        </ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.ep-alert {
  margin-bottom: 12px;
}

.ep-refill {
  margin-bottom: 8px;
}

.ep-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.ep-help {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: hsl(var(--muted-foreground));
}

.ep-hint,
.ep-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.ep-err {
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--el-color-danger);
  white-space: nowrap;
}

.ep-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  word-break: break-all;
}

.ep-link {
  margin-left: 8px;
  color: var(--el-color-primary);
}

.ep-list .ep-link {
  margin-left: 0;
}

.ep-zone {
  color: var(--el-color-primary);
}

.ep-gap {
  margin-left: 6px;
}

.ep-bad {
  color: var(--el-color-danger);
}

.ep-problems {
  padding-left: 18px;
  margin: 0 0 4px;
  font-size: 12px;
  line-height: 1.6;
}

.ep-impact h4 {
  margin: 16px 0 6px;
  font-size: 14px;
}

.ep-list {
  padding-left: 18px;
  margin: 0;
  line-height: 26px;
}
</style>

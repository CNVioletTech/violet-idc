<script lang="ts" setup>
import type { Region } from '#/api/admin-delivery';
/**
 * 线路（资源与实例 › 线路，后台改造第三步一期）。
 *
 * 所有业务线共用一张表，用「适用业务线」筛（顶部页签），还能按地域、可用区、状态、名称筛。
 * 每行四个开关（前台显示、新购、升级、续费）和状态能直接拨（单独的权限点），编辑里改可用区、可见范围、
 * 保留天数、适用业务线、上游参数、排序。接口见 smart 仓库 docs/route-frontend-api.md 第 1 节。
 *
 * 这一期的边界照对接说明写在页面上：开通位置不变（机器仍按商品的开通参数开），线路只决定能不能买、
 * 买的是哪条；线路不改定价。四个开关各管什么写在表格上方。
 *
 * 改保留天数、关续费会动到已有实例（后端 971cc1aa，对接说明 1.3 / 1.4 / 第 6 节）：后端在保存之后算出影响面
 * 随响应返回（只提示、不拦），页面把它弹给管理员看，有实例会被终止时用醒目的样式；编辑弹窗里取消勾选
 * 「续费」、把保留天数改短，保存前先二次确认（那时还不知道台数，用通用的提醒）。
 * 「仅会员」「仅代理商」有没有看后端回的 capabilities（admin/route-edition.ts）。
 */
import type { AdminLine } from '#/api/admin-platform';
import type {
  Route,
  RouteBody,
  RouteCapabilities,
  RouteSaved,
  RouteSwitches,
} from '#/api/admin-routes';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElMessageBox,
  ElOption,
  ElOptionGroup,
  ElPagination,
  ElPopconfirm,
  ElRadio,
  ElRadioGroup,
  ElSelect,
  ElSpace,
  ElSwitch,
  ElTable,
  ElTableColumn,
  ElTag,
  ElTooltip,
} from 'element-plus';

import { hasPermission, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import { locale } from '#/admin/kit/i18n';
import {
  VISIBILITY_HELP,
  VISIBILITY_TEXT,
  visibilityOptions,
} from '#/admin/route-edition';
import { editRisks, impactView } from '#/admin/route-impact';
import {
  BUILTIN_LINE_NAMES,
  ROUTE_SWITCHES,
  routeSaleState,
} from '#/admin/route-text';
import { listRegions } from '#/api/admin-delivery';
import { listAdminLines } from '#/api/admin-platform';
import {
  createRoute,
  deleteRoute,
  listRoutes,
  reasonsOf,
  ROUTE_CODE,
  setRouteSwitches,
  updateRoute,
} from '#/api/admin-routes';

defineOptions({ name: 'AdminDeliveryRoutes' });

const route = useRoute();
const router = useRouter();

/**
 * 四个开关列的宽度。中文表头两到四个字（前台显示 / 新购 / 升级 / 续费）；
 * 英文（Show in store / New orders / Upgrade / Renew）放不下会截成「Ne…」，英文下放宽。
 */
function switchWidth(key: string) {
  const en = locale.value === 'en';
  if (key === 'show_front') return en ? 124 : 86;
  return en ? 98 : 64;
}
const can = {
  create: hasPermission('admin:routes:post'),
  delete: hasPermission('admin:routes::delete'),
  instances: hasPermission('admin:service-instances:get'),
  lines: hasPermission('admin:product-lines:get'),
  regions: hasPermission('admin:regions:get'),
  switches: hasPermission('admin:routes::switches:put'),
  update: hasPermission('admin:routes::put'),
};

/* ---------- 业务线（顶部页签、编辑里的适用业务线） ---------- */
/** 没有业务线的查看权限时，内置线的名字用 BUILTIN_LINE_NAMES */
const lines = ref<Array<{ key: string; name: string }>>(
  Object.entries(BUILTIN_LINE_NAMES).map(([key, name]) => ({ key, name })),
);
const lineName = (key: string) =>
  lines.value.find((l) => l.key === key)?.name ?? key;

async function loadLines() {
  if (!can.lines) return;
  try {
    const list: AdminLine[] = await listAdminLines();
    // 域名、企业邮箱是固定线，不走线路
    lines.value = list
      .filter((l) => l.type !== 'fixed')
      .map((l) => ({ key: l.key, name: l.name || l.title || l.key }));
  } catch {
    /* 取不到就用内置线的名字 */
  }
}

/* ---------- 地域、可用区（筛选和编辑里选可用区） ---------- */
const regions = ref<Region[]>([]);
async function loadRegions() {
  if (!can.regions) return;
  try {
    const d = await listRegions();
    regions.value = d.list;
  } catch {
    /* 取不到就只能按地址上带的可用区筛 */
  }
}
const allZones = computed(() => regions.value.flatMap((r) => r.zones));

/* ---------- 列表 ---------- */
const loading = ref(false);
const rows = ref<Route[]>([]);
const total = ref(0);
const globalDays = ref(7);
const caps = ref<null | RouteCapabilities>(null);
const filter = reactive({
  keyword: '',
  line: String(route.query.line ?? ''),
  limit: 20,
  page: 1,
  region_id: Number(route.query.region) || undefined,
  status: Number(route.query.status) || undefined,
  zone_id: Number(route.query.zone) || undefined,
});
/** 各业务线页签上的条数（含没限定业务线的） */
const lineCounts = reactive<Record<string, number>>({});

const zoneOptions = computed(() =>
  filter.region_id
    ? allZones.value.filter((z) => z.region_id === filter.region_id)
    : allZones.value,
);

function params(extra: Record<string, unknown> = {}) {
  return {
    keyword: filter.keyword.trim(),
    region_id: filter.region_id,
    status: filter.status,
    zone_id: filter.zone_id,
    ...extra,
  };
}

/**
 * 连着切业务线页签、改筛选条件时，先发的请求可能晚到：按序号只认最后一次发的，
 * 过期的响应丢弃，表格和选中的页签、筛选条件才对得上（同 zones.vue 的 loadZoneRoutes）。
 */
let loadSeq = 0;
async function load() {
  const mine = ++loadSeq;
  loading.value = true;
  try {
    const d = await listRoutes(
      params({
        business_line: filter.line,
        limit: filter.limit,
        page: filter.page,
      }),
    );
    if (mine !== loadSeq) return;
    rows.value = d.list;
    total.value = d.count;
    globalDays.value = d.global?.retain_days ?? 7;
    caps.value = d.capabilities ?? null;
  } catch (error: any) {
    if (mine !== loadSeq) return;
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    if (mine === loadSeq) loading.value = false;
  }
  if (mine === loadSeq) loadCounts();
}

/** 页签上的数：每条业务线问一次 limit=1 只要 count（线路不多，业务线也就几条） */
let countsSeq = 0;
async function loadCounts() {
  const mine = ++countsSeq;
  const keys = ['', ...lines.value.map((l) => l.key)];
  await Promise.all(
    keys.map(async (key) => {
      try {
        const d = await listRoutes(
          params({ business_line: key, limit: 1, page: 1 }),
        );
        if (mine === countsSeq) lineCounts[key] = d.count;
      } catch {
        if (mine === countsSeq) Reflect.deleteProperty(lineCounts, key);
      }
    }),
  );
}

/** 筛选条件记在地址上：从可用区详情点「管理线路」带 ?zone= 进来，刷新也还在 */
function syncQuery() {
  router.replace({
    query: {
      line: filter.line || undefined,
      region: filter.region_id ? String(filter.region_id) : undefined,
      status: filter.status ? String(filter.status) : undefined,
      zone: filter.zone_id ? String(filter.zone_id) : undefined,
    },
  });
}

function search() {
  filter.page = 1;
  syncQuery();
  load();
}

function pickLine(key: string) {
  filter.line = key;
  search();
}

function onRegionChange() {
  if (
    filter.zone_id &&
    !zoneOptions.value.some((z) => z.id === filter.zone_id)
  ) {
    filter.zone_id = undefined;
  }
  search();
}

/* ---------- 每行的状态说明 ---------- */
const STOREFRONT_TEXT: Record<string, string> = {
  hidden: '可用区隐藏',
  sold_out: '可用区售罄',
};
const DOMAIN_STATUS: Record<number, string> = { 2: '维护中', 3: '已下线' };

/** 可用区、地域不可售的提示（这时线路的新购也拒，73135；隐藏只是不列出） */
function zoneProblems(r: Route): string[] {
  const out: string[] = [];
  if (r.region_status !== 1 && DOMAIN_STATUS[r.region_status])
    out.push(t('地域{v1}', { v1: t(DOMAIN_STATUS[r.region_status]!) }));
  if (r.zone_status !== 1 && DOMAIN_STATUS[r.zone_status])
    out.push(t('可用区{v1}', { v1: t(DOMAIN_STATUS[r.zone_status]!) }));
  if (STOREFRONT_TEXT[r.zone_storefront_status])
    out.push(t(STOREFRONT_TEXT[r.zone_storefront_status]!));
  return out;
}

const retainText = (days: null | number) =>
  days === null || days === undefined
    ? t('跟随全站（{v1} 天）', { v1: globalDays.value })
    : t('{v1} 天', { v1: days });

/* ---------- 列表上直接拨开关 ---------- */
const switching = reactive<Record<number, boolean>>({});

async function flip(r: Route, key: keyof RouteSwitches, value: boolean) {
  const body: RouteSwitches =
    key === 'status' ? { status: value ? 1 : 2 } : { [key]: value };
  // 关续费影响已买的客户（自动续费也停），先说清楚再关
  if (key === 'allow_renew' && !value) {
    try {
      await ElMessageBox.confirm(
        t(
          '关掉后，这条线路上的实例客户不能手动续费，开着自动续费的到期也不扣费（按没开自动续费处理：置过期并停机，之后按保留天数回收）；到期提醒里会写明「该线路已停止续费」。管理员仍可以在后台续费。现在归在这条线路上、没终止的实例有 {v1} 台。',
          { v1: r.active_instances },
        ),
        t('关闭「{v1}」的续费', { v1: r.name }),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: t('关闭续费'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  switching[r.id] = true;
  try {
    const d = await setRouteSwitches(r.id, body);
    if (key === 'status') r.status = value ? 1 : 2;
    else (r as any)[key] = value;
    KitMessage.success(switchDone(key, value));
    // 关续费时后端返回有多少台开着自动续费的实例受影响
    showImpact(r, d, false);
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    switching[r.id] = false;
  }
}

/** 拨完开关后的提示：说清楚这一下管什么、不管什么 */
function switchDone(key: keyof RouteSwitches, on: boolean): string {
  if (on) return t('已打开');
  switch (key) {
    case 'allow_new': {
      return t(
        '已停止新购：选购页标「停售」，直接购买、购物车、开放接口都买不了；已买的实例续费、升级不受影响。',
      );
    }
    case 'allow_renew': {
      return t(
        '已停止续费：客户手动续费和自动续费都停，管理员仍可在后台续费。',
      );
    }
    case 'allow_upgrade': {
      return t('已停止升级：客户不能升级配置，降级不受影响。');
    }
    case 'show_front': {
      return t(
        '选购页不再列出这条线路。注意：这只是不列出，知道链接仍能买；要彻底不让买请关「新购」。',
      );
    }
    default: {
      return t(
        '已停用：选购页不列出、不能新购；已买实例的续费、升级只看各自的开关。',
      );
    }
  }
}

/* ---------- 保存后的影响面（后端在保存之后才算，只提示、不拦） ---------- */
const impactOpen = ref(false);
const impact = ref<{
  /** 有实例下一轮出账就会被终止（不可恢复）：醒目的样式 */
  danger: boolean;
  /** 是不是编辑弹窗保存出来的（是的话可以直接回去改） */
  fromEdit: boolean;
  name: string;
  notices: string[];
  routeId: number;
  willTerminate: number;
} | null>(null);

/** 修改、拨开关成功后：后端有话要说（notices 非空，或有实例会被终止）就弹出来，要管理员点了才关 */
function showImpact(
  r: { id: number; name: string },
  saved: RouteSaved,
  fromEdit: boolean,
) {
  const v = impactView(saved?.impact);
  if (!v) return;
  impact.value = { ...v, fromEdit, name: r.name, routeId: r.id };
  impactOpen.value = true;
}

/** 影响面里的「回去改保留天数」：重新打开这条线路的编辑弹窗 */
function reviseAfterImpact() {
  const r = rows.value.find((x) => x.id === impact.value?.routeId);
  impactOpen.value = false;
  if (r) openEdit(r);
}

/**
 * 编辑弹窗保存前的二次确认：取消勾选「续费」、把保留天数改短，都可能让线路上已过期的实例在下一轮出账时被终止
 * （上游机器删除不可恢复）。后端只在保存之后才给台数，这里只能用通用的提醒。不确认返回 false。
 */
async function confirmRiskyEdit(r: Route, body: RouteBody): Promise<boolean> {
  const risk = editRisks(
    r,
    {
      allow_renew: body.allow_renew ?? r.allow_renew,
      retain_days: body.retain_days ?? null,
    },
    globalDays.value,
    caps.value?.retain_days !== false,
  );
  if (!risk) return true;
  const what: string[] = [];
  if (risk.renewOff)
    what.push(
      t(
        '取消了「续费」（客户不能手动续费，开着自动续费的到期不扣费、转成过期并停机）',
      ),
    );
  if (risk.retainShorter)
    what.push(
      t('把到期后保留从 {v1} 天改短到 {v2} 天', {
        v1: risk.retainFrom,
        v2: risk.retainTo,
      }),
    );
  try {
    await ElMessageBox.confirm(
      [
        t('这次修改{v1}。', { v1: what.join(t('，并且')) }),
        t('已过期的实例可能在下一轮出账时被终止，上游机器删除不可恢复。'),
        t(
          '这条线路上现在有 {v1} 台没终止的实例；会影响其中多少台，要保存之后才算得出来，保存后会马上提示。确定保存吗？',
          { v1: r.active_instances },
        ),
      ].join(''),
      t('保存「{v1}」前请确认', { v1: r.name }),
      {
        cancelButtonText: t('先不保存'),
        confirmButtonText: t('确认保存'),
        type: 'warning',
      },
    );
    return true;
  } catch {
    return false;
  }
}

/* ---------- 新建 / 编辑 ---------- */
interface ParamRow {
  key: string;
  label: string;
  value: string;
}
const editOpen = ref(false);
const saving = ref(false);
const editing = ref<null | Route>(null);
/** 保存被拒（换了可用区后勾它的商品不再满足限制等）：原因逐条列在弹窗里 */
const editError = ref<null | { reasons: string[]; title: string }>(null);
const form = reactive({
  allow_new: true,
  allow_renew: true,
  allow_upgrade: true,
  business_lines: [] as string[],
  code: '',
  name: '',
  params: [] as ParamRow[],
  retain_custom: false,
  retain_days: 7,
  show_front: true,
  sort_order: 0,
  status: 1,
  subtitle: '',
  visibility: 0,
  zone_id: 0 as number | undefined,
});

/** 编辑时能选的可见范围：后端说有的，加上这条线路现在存的（后端说没有、库里留着的 1 / 2 也要显示出来） */
const visOptions = computed(() => {
  const list = visibilityOptions(caps.value);
  if (editing.value && !list.includes(editing.value.visibility))
    list.push(editing.value.visibility);
  return list;
});
const visAvailable = (v: number) => visibilityOptions(caps.value).includes(v);

function openEdit(r?: Route) {
  editing.value = r ?? null;
  editError.value = null;
  Object.assign(form, {
    allow_new: r?.allow_new ?? true,
    allow_renew: r?.allow_renew ?? true,
    allow_upgrade: r?.allow_upgrade ?? true,
    business_lines: [...(r?.business_lines ?? [])],
    code: r?.code ?? '',
    name: r?.name ?? '',
    params: Object.entries(r?.upstream_params ?? {}).map(([key, value]) => ({
      key,
      label: r?.upstream_labels?.[key] ?? '',
      value,
    })),
    retain_custom: r?.retain_days !== null && r?.retain_days !== undefined,
    retain_days: r?.retain_days ?? globalDays.value,
    show_front: r?.show_front ?? true,
    sort_order: r?.sort_order ?? 0,
    status: r?.status ?? 1,
    subtitle: r?.subtitle ?? '',
    visibility: r?.visibility ?? 0,
    zone_id: r?.zone_id ?? filter.zone_id ?? undefined,
  });
  editOpen.value = true;
}

const PARAM_KEY = /^[a-z][a-z0-9_]*$/;

function formInvalid(): string {
  if (!form.zone_id) return t('请选择所属可用区');
  if (!form.name.trim()) return t('请填写线路名称');
  if (form.name.trim().length > 64) return t('线路名称最多 64 个字');
  if (form.code.includes('~')) return t('编码不能含「~」');
  const keys = form.params.filter((p) => p.key.trim() || p.value.trim());
  if (keys.length > 20) return t('上游参数最多 20 个');
  for (const p of keys) {
    if (!PARAM_KEY.test(p.key.trim()))
      return t(
        '上游参数的键「{v1}」不对：要小写字母开头，只能有小写字母、数字、下划线',
        {
          v1: p.key,
        },
      );
    if (p.value.length > 255) return t('上游参数的值最长 255 个字');
  }
  if (
    form.retain_custom &&
    (!Number.isInteger(form.retain_days) ||
      form.retain_days < 1 ||
      form.retain_days > 365)
  )
    return t('保留天数要在 1 到 365 天之间，不填表示跟随全站');
  return '';
}

async function save() {
  const why = formInvalid();
  if (why) {
    KitMessage.warning(why);
    return;
  }
  const params: Record<string, string> = {};
  const labels: Record<string, string> = {};
  for (const p of form.params) {
    const k = p.key.trim();
    // 值为空的键后端会丢掉
    if (!k || !p.value.trim()) continue;
    params[k] = p.value.trim();
    if (p.label.trim()) labels[k] = p.label.trim();
  }
  const body: RouteBody = {
    allow_new: form.allow_new,
    allow_renew: form.allow_renew,
    allow_upgrade: form.allow_upgrade,
    business_lines: form.business_lines,
    code: form.code.trim(),
    name: form.name.trim(),
    retain_days: form.retain_custom ? form.retain_days : null,
    show_front: form.show_front,
    sort_order: form.sort_order,
    status: form.status,
    subtitle: form.subtitle.trim(),
    upstream_labels: labels,
    upstream_params: params,
    visibility: form.visibility,
    zone_id: form.zone_id,
  };
  const target = editing.value;
  // 取消勾选「续费」、把保留天数改短：先问一句，不确认就留在弹窗里
  if (target && !(await confirmRiskyEdit(target, body))) return;
  saving.value = true;
  editError.value = null;
  try {
    let saved: RouteSaved = null;
    if (target) {
      // 编码不填时新建自动生成；修改时空着不改
      if (!body.code) delete body.code;
      saved = await updateRoute(target.id, body);
    } else {
      await createRoute(body);
    }
    KitMessage.success(t('已保存'));
    editOpen.value = false;
    await load();
    // 这次修改对已有实例的影响（改了上游参数、保留天数、关了续费）
    if (target)
      showImpact(
        { id: target.id, name: body.name || target.name },
        saved,
        true,
      );
  } catch (error: any) {
    if (Number(error?.code) === ROUTE_CODE.productsBroken) {
      editError.value = reasonsOf(error);
    } else {
      KitMessage.error(error?.message || t('保存失败'));
    }
  } finally {
    saving.value = false;
  }
}

function addParam() {
  form.params.push({ key: '', label: '', value: '' });
}

/* ---------- 删除 ---------- */
async function remove(r: Route) {
  try {
    await deleteRoute(r.id);
    KitMessage.success(t('已删除'));
    await load();
  } catch (error: any) {
    if (Number(error?.code) === ROUTE_CODE.inUse) {
      // 被商品勾着、或还有没终止的实例：原因里写明各有多少
      ElMessageBox.alert(
        `${error.message}${t('。先去这些商品的「可售范围」里取消勾选；实例终止后才能删。')}`,
        t('删不掉「{v1}」', { v1: r.name }),
        { confirmButtonText: t('知道了'), type: 'warning' },
      ).catch(() => {});
    } else {
      KitMessage.error(error?.message || t('删除失败'));
    }
  }
}

function goInstances(r: Route) {
  router.push({ path: '/res/instances', query: { route_id: String(r.id) } });
}

function goZone(r: Route) {
  router.push({ path: '/deliver/zones', query: { zone: String(r.zone_id) } });
}

watch(
  () => route.query.zone,
  (z) => {
    const id = Number(z) || undefined;
    if (id !== filter.zone_id && route.path === '/deliver/routes') {
      // 从可用区详情点「管理线路」进来：只按这个可用区筛，别的地域条件清掉
      filter.zone_id = id;
      if (id) filter.region_id = undefined;
      filter.page = 1;
      load();
    }
  },
);

onMounted(async () => {
  await Promise.all([loadLines(), loadRegions()]);
  await load();
});
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton v-if="can.create" type="primary" @click="openEdit()">
        {{ t('新建线路') }}
      </ElButton>
    </template>

    <ElAlert class="rt-alert" :closable="false" show-icon type="info">
      <template #title>
        {{
          t(
            '这一期开通位置不变：机器仍按商品「开通参数」里的接入点、节点开，线路只决定「能不能买、买的是哪条」，并记在订单和实例上（魔方 V10 转售商品例外：线路的上游线路会在下单时转给上游）。线路不改定价，价格还是商品的计价方案。',
          )
        }}
      </template>
    </ElAlert>

    <KitCard class="rt-legend" :body-style="{ padding: '10px 14px' }">
      <div class="rt-legend__title">{{ t('四个开关管什么') }}</div>
      <dl class="rt-legend__grid">
        <template v-for="s in ROUTE_SWITCHES" :key="s.key">
          <dt>{{ t(s.title) }}</dt>
          <dd>
            {{ t(s.off) }}
            <b v-if="s.stress" class="rt-stress">{{ t(s.stress) }}</b>
          </dd>
        </template>
      </dl>
    </KitCard>

    <KitCard :body-style="{ paddingTop: '8px' }">
      <div class="rt-tabs" role="tablist">
        <button
          :aria-selected="filter.line === ''"
          class="rt-tab"
          :class="{ on: filter.line === '' }"
          role="tab"
          type="button"
          @click="pickLine('')"
        >
          {{ t('全部') }}
          <span v-if="lineCounts[''] !== undefined" class="rt-tab__n">{{
            lineCounts['']
          }}</span>
        </button>
        <button
          v-for="l in lines"
          :key="l.key"
          :aria-selected="filter.line === l.key"
          class="rt-tab"
          :class="{ on: filter.line === l.key }"
          role="tab"
          type="button"
          @click="pickLine(l.key)"
        >
          {{ t(l.name) }}
          <span v-if="lineCounts[l.key] !== undefined" class="rt-tab__n">{{
            lineCounts[l.key]
          }}</span>
        </button>
      </div>
      <p class="rt-sub rt-tabs-help">
        {{
          t(
            '按「适用业务线」筛：选了某条业务线时，没限定业务线（适用全部）的线路也算在里面。',
          )
        }}
      </p>

      <div class="rt-bar">
        <ElSpace wrap>
          <ElSelect
            v-model="filter.region_id"
            clearable
            :placeholder="t('地域')"
            style="width: 140px"
            @change="onRegionChange"
          >
            <ElOption
              v-for="r in regions"
              :key="r.id"
              :label="r.name"
              :value="r.id"
            />
          </ElSelect>
          <ElSelect
            v-model="filter.zone_id"
            clearable
            :placeholder="t('可用区')"
            style="width: 160px"
            @change="search"
          >
            <ElOption
              v-for="z in zoneOptions"
              :key="z.id"
              :label="`${z.region_name} › ${z.name}`"
              :value="z.id"
            />
          </ElSelect>
          <ElSelect
            v-model="filter.status"
            clearable
            :placeholder="t('状态')"
            style="width: 110px"
            @change="search"
          >
            <ElOption :label="t('启用')" :value="1" />
            <ElOption :label="t('停用')" :value="2" />
          </ElSelect>
          <ElInput
            v-model="filter.keyword"
            clearable
            :placeholder="t('名称 / 编码')"
            style="width: 180px"
            @change="search"
          />
          <ElButton :loading="loading" @click="load">{{ t('刷新') }}</ElButton>
        </ElSpace>
      </div>

      <ElTable v-loading="loading" :data="rows" row-key="id">
        <ElTableColumn :label="t('线路')" min-width="160">
          <template #default="{ row }: { row: Route }">
            <a
              v-if="can.update"
              class="rt-name"
              href="#"
              @click.prevent="openEdit(row)"
              >{{ row.name }}</a
            >
            <b v-else>{{ row.name }}</b>
            <span v-if="row.subtitle" class="rt-sub">
              · {{ row.subtitle }}</span
            >
            <div class="rt-sub rt-mono">{{ row.code }}</div>
            <div class="rt-sub">
              {{ t('{v1} 个商品', { v1: row.product_count }) }} ·
              <a
                v-if="can.instances && row.active_instances > 0"
                class="rt-link"
                href="#"
                :title="t('看归在这条线路上的实例')"
                @click.prevent="goInstances(row)"
                >{{ t('{v1} 台实例', { v1: row.active_instances }) }}</a
              >
              <span v-else>{{
                t('{v1} 台实例', { v1: row.active_instances })
              }}</span>
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('可用区')" min-width="140">
          <template #default="{ row }: { row: Route }">
            <a
              v-if="can.regions"
              class="rt-link"
              href="#"
              @click.prevent="goZone(row)"
              >{{ row.region_name }} › {{ row.zone_name }}</a
            >
            <span v-else>{{ row.region_name }} › {{ row.zone_name }}</span>
            <div class="rt-sub">
              {{
                row.zone_endpoint_id
                  ? t('接入点：{v1}', { v1: row.zone_endpoint_title })
                  : t('可用区没绑接入点')
              }}
            </div>
            <ElTag
              v-for="p in zoneProblems(row)"
              :key="p"
              class="rt-tag"
              disable-transitions
              size="small"
              type="warning"
            >
              {{ p }}
            </ElTag>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('适用业务线')" min-width="100">
          <template #default="{ row }: { row: Route }">
            <span v-if="row.business_lines.length === 0" class="rt-sub">{{
              t('全部业务线')
            }}</span>
            <ElTag
              v-for="k in row.business_lines"
              :key="k"
              class="rt-tag"
              disable-transitions
              effect="plain"
              size="small"
            >
              {{ t(lineName(k)) }}
            </ElTag>
          </template>
        </ElTableColumn>
        <ElTableColumn
          v-for="s in ROUTE_SWITCHES.filter((x) => x.column)"
          :key="s.key"
          align="center"
          :width="switchWidth(s.key)"
        >
          <template #header>
            <ElTooltip placement="top" :show-after="200">
              <template #content>
                <div class="rt-tip">
                  {{ t(s.off) }}
                  <b v-if="s.stress">{{ t(s.stress) }}</b>
                </div>
              </template>
              <span class="rt-th">{{ t(s.title) }}</span>
            </ElTooltip>
          </template>
          <template #default="{ row }: { row: Route }">
            <ElSwitch
              v-if="can.switches"
              :aria-label="t('{v1}：{v2}', { v1: row.name, v2: t(s.title) })"
              :loading="switching[row.id]"
              :model-value="(row as any)[s.key]"
              size="small"
              @change="(v) => flip(row, s.key as keyof RouteSwitches, !!v)"
            />
            <span v-else :class="(row as any)[s.key] ? 'rt-on' : 'rt-off'">{{
              (row as any)[s.key] ? t('开') : t('关')
            }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('可见范围')" width="96">
          <template #default="{ row }: { row: Route }">
            <ElTooltip
              v-if="!row.visibility_effective"
              :content="
                t(
                  '这一版没有「{v1}」：这条线路谁都看不到、买不到。改成「不限」才会重新在选购页出现。',
                  { v1: t(VISIBILITY_TEXT[row.visibility] ?? '') },
                )
              "
              placement="top"
            >
              <ElTag disable-transitions size="small" type="danger">
                {{
                  t(VISIBILITY_TEXT[row.visibility] ?? String(row.visibility))
                }}
                · {{ t('不生效') }}
              </ElTag>
            </ElTooltip>
            <ElTag
              v-else-if="row.visibility !== 0"
              disable-transitions
              size="small"
              type="warning"
            >
              {{ t(VISIBILITY_TEXT[row.visibility] ?? String(row.visibility)) }}
            </ElTag>
            <span v-else>{{ t('不限') }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('到期后保留')" width="124">
          <template #default="{ row }: { row: Route }">
            <span :class="{ 'rt-sub': row.retain_days === null }">{{
              retainText(row.retain_days)
            }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('状态')" width="124">
          <template #default="{ row }: { row: Route }">
            <ElSwitch
              v-if="can.switches"
              :active-text="t('启用')"
              :aria-label="t('{v1}：启用', { v1: row.name })"
              inline-prompt
              :inactive-text="t('停用')"
              :loading="switching[row.id]"
              :model-value="row.status === 1"
              @change="(v) => flip(row, 'status', !!v)"
            />
            <ElTag
              v-else
              disable-transitions
              size="small"
              :type="row.status === 1 ? 'success' : 'info'"
            >
              {{ row.status === 1 ? t('启用') : t('停用') }}
            </ElTag>
            <div
              class="rt-sub"
              :class="`rt-state--${routeSaleState(row).kind}`"
            >
              {{ t(routeSaleState(row).text) }}
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn
          v-if="can.update || can.delete"
          align="center"
          fixed="right"
          :label="t('操作')"
          width="104"
        >
          <template #default="{ row }: { row: Route }">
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
                t('删除线路「{v1}」？历史订单和实例上的线路名照样显示。', {
                  v1: row.name,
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
      <div class="rt-pager">
        <ElPagination
          v-model:current-page="filter.page"
          v-model:page-size="filter.limit"
          background
          layout="total, sizes, prev, pager, next"
          :page-sizes="[20, 50, 100]"
          :total="total"
          @current-change="load"
          @size-change="search"
        />
      </div>
    </KitCard>

    <!-- 新建 / 编辑 -->
    <ElDialog
      v-model="editOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="
        editing ? t('编辑线路 · {v1}', { v1: editing.name }) : t('新建线路')
      "
      width="min(760px, 96vw)"
    >
      <ElAlert
        v-if="editError"
        class="rt-alert"
        :closable="false"
        show-icon
        type="error"
      >
        <template #title>{{ editError.title }}</template>
        <ul class="rt-reasons">
          <li v-for="(r, i) in editError.reasons" :key="i">{{ r }}</li>
        </ul>
        <div>
          {{
            t(
              '这些商品勾着这条线路：要么先去它们的「可售范围」里取消勾选，要么别改可用区、适用业务线或上游参数。',
            )
          }}
        </div>
      </ElAlert>
      <ElForm label-width="120px">
        <ElFormItem :label="t('所属可用区')" required>
          <ElSelect
            v-model="form.zone_id"
            filterable
            :placeholder="
              can.regions
                ? t('选可用区')
                : t('要「地域与可用区」的查看权限才能选')
            "
            style="width: 100%"
          >
            <ElOptionGroup v-for="r in regions" :key="r.id" :label="r.name">
              <ElOption
                v-for="z in r.zones"
                :key="z.id"
                :label="`${r.name} › ${z.name}`"
                :value="z.id"
              />
            </ElOptionGroup>
            <!-- 地域列表里没有（没权限看）时也把现在的可用区显示出来 -->
            <ElOption
              v-if="editing && !allZones.some((z) => z.id === editing!.zone_id)"
              :label="`${editing.region_name} › ${editing.zone_name}`"
              :value="editing.zone_id"
            />
          </ElSelect>
          <div class="rt-help">
            {{
              t(
                '线路挂在可用区下面（不能挂地域）。改了可用区，勾了这条线路的商品会重新按开通位置限制检查一遍，不满足就保存不了。',
              )
            }}
          </div>
        </ElFormItem>
        <ElFormItem :label="t('线路名称')" required>
          <ElInput
            v-model="form.name"
            maxlength="64"
            :placeholder="t('如「CN2 GIA」「BGP 多线」')"
          />
        </ElFormItem>
        <ElFormItem :label="t('编码')">
          <ElInput
            v-model="form.code"
            :placeholder="editing ? '' : t('不填自动生成，全库唯一')"
          />
        </ElFormItem>
        <ElFormItem :label="t('选购页副标题')">
          <ElInput
            v-model="form.subtitle"
            :placeholder="t('如「回国优化」，显示在选购页线路名下面')"
          />
        </ElFormItem>
        <ElFormItem :label="t('适用业务线')">
          <ElSelect
            v-model="form.business_lines"
            clearable
            multiple
            :placeholder="t('不选 = 全部业务线')"
            style="width: 100%"
          >
            <ElOption
              v-for="l in lines"
              :key="l.key"
              :label="t(l.name)"
              :value="l.key"
            />
          </ElSelect>
          <div class="rt-help">
            {{
              t(
                '只有业务线对得上的商品才能勾这条线路。改了适用业务线，已勾它的商品同样会重新检查。',
              )
            }}
          </div>
        </ElFormItem>
        <ElFormItem :label="t('销售控制')">
          <div class="rt-switches">
            <label
              v-for="s in ROUTE_SWITCHES.filter((x) => x.column)"
              :key="s.key"
              class="rt-switch"
            >
              <ElCheckbox v-model="(form as any)[s.key]">
                {{ t(s.title) }}
              </ElCheckbox>
              <span class="rt-help">
                {{ t(s.off) }}
                <b v-if="s.stress" class="rt-stress">{{ t(s.stress) }}</b>
              </span>
            </label>
          </div>
        </ElFormItem>
        <ElFormItem :label="t('可见范围')">
          <ElRadioGroup v-model="form.visibility">
            <ElRadio v-for="v in visOptions" :key="v" :value="v">
              {{ t(VISIBILITY_TEXT[v] ?? String(v)) }}
              <span v-if="!visAvailable(v)" class="rt-warn">
                （{{ t('这一版没有，谁都看不到') }}）
              </span>
            </ElRadio>
          </ElRadioGroup>
          <div class="rt-help">
            {{ t(VISIBILITY_HELP[form.visibility] ?? '') }}
          </div>
        </ElFormItem>
        <ElFormItem :label="t('到期后保留')">
          <ElRadioGroup v-model="form.retain_custom">
            <ElRadio :value="false">
              {{ t('跟随全站（{v1} 天）', { v1: globalDays }) }}
            </ElRadio>
            <ElRadio :value="true">{{ t('单独设置') }}</ElRadio>
          </ElRadioGroup>
          <template v-if="form.retain_custom">
            <ElInputNumber
              v-model="form.retain_days"
              class="rt-days"
              :max="365"
              :min="1"
              :step="1"
              step-strictly
            />
            <span class="rt-sub">{{ t('天') }}</span>
          </template>
          <div class="rt-help">
            {{
              t(
                '欠费暂停或到期未续费后，过多少天终止回收。只管归在这条线路上的实例，没归线路的照旧按全站（「系统管理 › 系统配置」里的停机保留期）。',
              )
            }}
          </div>
        </ElFormItem>
        <ElFormItem :label="t('上游参数')">
          <div class="rt-params">
            <div v-for="(p, i) in form.params" :key="i" class="rt-param">
              <ElInput
                v-model="p.key"
                :aria-label="t('键')"
                :placeholder="t('键，如 line_id')"
                style="width: 150px"
              />
              <ElInput
                v-model="p.value"
                :aria-label="t('值')"
                :placeholder="t('值')"
                style="width: 150px"
              />
              <ElInput
                v-model="p.label"
                :aria-label="t('名称')"
                :placeholder="t('名称（给人看的）')"
                style="width: 170px"
              />
              <ElButton link type="danger" @click="form.params.splice(i, 1)">
                {{ t('删除') }}
              </ElButton>
            </div>
            <ElButton size="small" @click="addParam">{{
              t('加一项')
            }}</ElButton>
          </div>
          <div class="rt-help">
            {{
              t(
                '这条线路在上游 / 插件里的位置参数。这一期只有一个用处：键和商品某个规格同名时，下单时替客户选进规格、转给上游（魔方 V10 的 line_id、data_center_id）；其他键（PVE 的 bridge、PVE Cloud 的 ip_pool）只存着，二期开通位置跟随线路时才用。',
              )
            }}
          </div>
        </ElFormItem>
        <ElFormItem :label="t('排序')">
          <ElInputNumber v-model="form.sort_order" :min="0" :step="1" />
          <span class="rt-sub rt-gap">{{ t('小的在前') }}</span>
        </ElFormItem>
        <ElFormItem :label="t('状态')">
          <ElRadioGroup v-model="form.status">
            <ElRadio :value="1">{{ t('启用') }}</ElRadio>
            <ElRadio :value="2">{{ t('停用') }}</ElRadio>
          </ElRadioGroup>
          <div class="rt-help">
            {{
              t(
                '停用：选购页不列出、不能新购；已买实例的续费、升级只看各自的开关。',
              )
            }}
          </div>
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="editOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="save">
          {{ t('保存') }}
        </ElButton>
      </template>
    </ElDialog>

    <!-- 保存后的影响面：后端给的提示原样列出来；有实例会被终止时用醒目的样式 -->
    <ElDialog
      v-model="impactOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="
        impact?.danger
          ? t('已保存 · 有 {v1} 台实例会被终止', { v1: impact.willTerminate })
          : t('已保存 · 请留意这次修改的影响')
      "
      width="min(640px, 96vw)"
    >
      <div
        v-if="impact"
        class="rt-impact"
        :class="{ 'rt-impact--danger': impact.danger }"
      >
        <ElAlert
          :closable="false"
          show-icon
          :type="impact.danger ? 'error' : 'warning'"
        >
          <template #title>
            {{
              impact.danger
                ? t(
                    '「{v1}」上有 {v2} 台实例下一轮出账就会被终止：终止会删除上游机器，不可恢复。',
                    { v1: impact.name, v2: impact.willTerminate },
                  )
                : t('「{v1}」已保存。这次修改会影响线路上已有的实例：', {
                    v1: impact.name,
                  })
            }}
          </template>
          <ul class="rt-reasons">
            <li v-for="(n, i) in impact.notices" :key="i">{{ n }}</li>
          </ul>
          <div v-if="impact.danger" class="rt-impact__undo">
            {{
              t(
                '不是本意的话，请马上把保留天数改回去：到期处理每天 00:05、欠费处理每天 06:00 各跑一次（管理员也可以在后台手动触发），在那之前改回去就不会终止。',
              )
            }}
          </div>
        </ElAlert>
      </div>
      <template #footer>
        <ElButton
          v-if="impact?.danger && impact.fromEdit && can.update"
          @click="reviseAfterImpact"
        >
          {{ t('回去改保留天数') }}
        </ElButton>
        <ElButton type="primary" @click="impactOpen = false">
          {{ t('知道了') }}
        </ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.rt-alert {
  margin-bottom: 12px;
}

.rt-legend {
  margin-bottom: 12px;
}

.rt-legend__title {
  margin-bottom: 6px;
  font-weight: 600;
}

.rt-legend__grid {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 4px 14px;
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
}

.rt-legend__grid dt {
  font-weight: 600;
  white-space: nowrap;
}

.rt-legend__grid dd {
  margin: 0;
  color: var(--el-text-color-regular);
}

.rt-stress {
  color: var(--el-color-danger);
}

.rt-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.rt-tab {
  padding: 8px 2px;
  margin-bottom: -1px;
  font-size: 14px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
}

.rt-tab.on {
  font-weight: 600;
  color: var(--el-color-primary);
  border-bottom-color: var(--el-color-primary);
}

.rt-tab__n {
  margin-left: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.rt-tabs-help {
  margin: 6px 0 10px;
}

.rt-bar {
  margin-bottom: 8px;
}

.rt-name {
  font-weight: 600;
  color: var(--el-color-primary);
}

.rt-link {
  color: var(--el-color-primary);
}

.rt-sub,
.rt-help {
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.rt-help {
  width: 100%;
  margin-top: 2px;
}

.rt-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.rt-tag {
  margin: 2px 4px 2px 0;
}

.rt-th {
  border-bottom: 1px dashed var(--el-text-color-placeholder);
}

.rt-tip {
  max-width: 320px;
  line-height: 1.5;
}

.rt-on {
  color: var(--el-color-success);
}

.rt-off {
  color: var(--el-text-color-secondary);
}

.rt-state--bad {
  color: var(--el-color-danger);
}

.rt-state--warn {
  color: var(--el-color-warning);
}

.rt-state--ok {
  color: var(--el-color-success);
}

.rt-pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

.rt-switches {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 100%;
}

.rt-switch {
  display: grid;
  grid-template-columns: 110px 1fr;
  gap: 8px;
  align-items: start;
}

.rt-switch .rt-help {
  margin-top: 6px;
}

.rt-warn {
  color: var(--el-color-danger);
}

.rt-days {
  margin: 0 6px 0 12px;
}

.rt-gap {
  margin-left: 8px;
}

.rt-params {
  display: flex;
  flex-direction: column;
  gap: 6px;
  align-items: flex-start;
}

.rt-param {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}

.rt-reasons {
  padding-left: 18px;
  margin: 4px 0;
}

.rt-impact {
  font-size: 13px;
  line-height: 1.7;
}

.rt-impact :deep(.el-alert__title) {
  font-weight: 600;
}

.rt-impact .rt-reasons {
  margin: 6px 0;
  list-style: disc;
}

.rt-impact--danger :deep(.el-alert__title) {
  font-size: 14px;
}

.rt-impact__undo {
  margin-top: 6px;
  font-weight: 600;
}
</style>

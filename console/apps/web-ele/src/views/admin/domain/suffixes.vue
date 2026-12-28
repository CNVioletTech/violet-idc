<script lang="ts" setup>
import type { Columns } from '#/admin/kit';
import type {
  AdminSuffix,
  DomainSettings,
  Registrar,
  SuffixPatch,
  SyncResult,
} from '#/api/domain-admin';

import { computed, onMounted, reactive, ref } from 'vue';

import {
  ElButton,
  ElCheckbox,
  ElDatePicker,
  ElInput,
  ElInputNumber,
  ElMessage,
  ElMessageBox,
  ElOption,
  ElRadioButton,
  ElRadioGroup,
  ElSelect,
  ElSpace,
  ElSwitch,
  ElTag,
} from 'element-plus';

import {
  art,
  KitCard,
  KitModal,
  KitPage,
  KitProTable,
  KitStatusTabs,
  t,
} from '#/admin/kit';
import LoadGateNotice from '#/admin/load-gate-notice.vue';
import {
  batchEnableSuffixes,
  createSuffix,
  deleteSuffix,
  getDomainSettings,
  listAdminSuffixes,
  listRegistrars,
  saveDomainSettings,
  syncSuffixes,
  updateSuffix,
} from '#/api/domain-admin';
import { createLoadGate, pickChanged } from '#/utils/load-gate';

import {
  markupText,
  money,
  PRICE_KINDS,
  priceByMarkup,
  shortDay,
  shortTime,
} from './shared';

/**
 * 后缀与价格。卖哪些后缀、卖多少钱都在这里定：
 *  - 成本价从注册商同步；售价 = 成本按加价规则算（全站一条默认规则，后缀可以有自己的）；
 *  - 某个后缀可以直接手填售价（首年 / 续费 / 转入 / 赎回），手填的优先；
 *  - 特惠价只影响首年注册价，可以设起止时间。
 * 一个后缀只从一个注册商买。页面上方列出注册商插件的状态，没有启用的注册商时域名不会对客户开放。
 */
defineOptions({ name: 'AdminDomainSuffixes' });

const loading = ref(true);
const rows = ref<AdminSuffix[]>([]);
const registrars = ref<Registrar[]>([]);
const settings = ref<DomainSettings | null>(null);
const where = reactive<{ enabled: string; keyword: string; registrar: string }>(
  { enabled: '', keyword: '', registrar: '' },
);
const selected = ref<AdminSuffix[]>([]);

const enabledRegistrars = computed(() =>
  registrars.value.filter((r) => r.enabled),
);
const onSale = computed(() => rows.value.filter((r) => r.enabled).length);
const belowCost = computed(
  () => rows.value.filter((r) => r.below_cost?.length > 0).length,
);
const onPromo = computed(
  () => rows.value.filter((r) => r.prices?.promo_active).length,
);

// 列宽加起来不超过 1440 屏上的可用宽度（约 1130），不出横向滚动条；
// 注册商和同步时间收进别的格子的第二行
const columns: Columns = [
  { type: 'selection', width: 44 },
  { label: t('后缀'), minWidth: 170, slot: 'suffix' },
  {
    label: t('成本（首年 / 续费 / 转入 / 赎回）'),
    // 四个价格排一行（150.00 这种三位数的赎回价原来会折到第二行）
    minWidth: 244,
    slot: 'cost',
  },
  { label: t('加价规则'), minWidth: 120, slot: 'markup' },
  {
    label: t('售价（首年 / 续费 / 转入 / 赎回）'),
    minWidth: 220,
    slot: 'price',
  },
  { label: t('特惠'), minWidth: 140, slot: 'promo' },
  { align: 'center', label: t('在售'), slot: 'enabled', width: 70 },
  { align: 'right', label: t('操作'), slot: 'action', width: 110 },
];

/** 页签的值 → 接口的 enabled 参数（页签要「在售」排前面，所以不直接用 1 / 0 当键） */
const SALE: Record<string, string> = { off: '0', on: '1' };

async function load() {
  loading.value = true;
  try {
    rows.value = await listAdminSuffixes({
      ...where,
      enabled: SALE[where.enabled] ?? '',
    });
    selected.value = [];
  } catch (error: any) {
    rows.value = [];
    ElMessage.error(error?.message || t('数据加载失败，请稍后再试'));
  } finally {
    loading.value = false;
  }
}

async function loadMeta() {
  const [r, s] = await Promise.allSettled([
    listRegistrars(),
    getDomainSettings(),
  ]);
  registrars.value = r.status === 'fulfilled' ? r.value : [];
  settings.value = s.status === 'fulfilled' ? s.value : null;
}

/** 这一项的售价是不是低于成本（标红提醒，不拦截） */
const isBelow = (row: AdminSuffix, kind: string) =>
  row.below_cost?.includes(kind);

/** 这个后缀的价是怎么来的：手填、自己的规则，还是默认规则 */
function ruleOf(row: AdminSuffix) {
  const manual = PRICE_KINDS.filter(
    (k) => row[`price_${k.key}`] !== null && row[`price_${k.key}`] !== '',
  );
  return {
    manual: manual.map((k) => t(k.text)).join('、'),
    own: !!row.markup_type,
    text: markupText(row.effective_markup),
  };
}

async function toggle(row: AdminSuffix, enabled: boolean) {
  try {
    await updateSuffix(row.id, { enabled });
    row.enabled = enabled;
    ElMessage.success(enabled ? t('已上架') : t('已停售'));
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  }
}

async function batch(enabled: boolean) {
  const ids = selected.value.map((r) => r.id);
  if (ids.length === 0) return;
  try {
    const r = await batchEnableSuffixes(ids, enabled);
    ElMessage.success(
      t(enabled ? '已上架 {v1} 个后缀' : '已停售 {v1} 个后缀', {
        v1: r?.updated ?? ids.length,
      }),
    );
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  }
}

async function remove(row: AdminSuffix) {
  try {
    await ElMessageBox.confirm(
      t(
        '删除后缀 {v1}？删除后客户不能再新注册这个后缀；已经注册的域名不受影响，照常续费。',
        { v1: row.suffix },
      ),
      t('删除后缀'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await deleteSuffix(row.id);
    ElMessage.success(t('已删除'));
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  }
}

/* ---------- 改价 ---------- */
const editOpen = ref(false);
const editing = ref<AdminSuffix | null>(null);
const saving = ref(false);
const form = reactive({
  enabled: true,
  markup_type: '' as '' | 'fixed' | 'percent',
  markup_value: '',
  max_years: 10,
  min_years: 1,
  price_redeem: '',
  price_register: '',
  price_renew: '',
  price_transfer: '',
  promo: [] as string[],
  promo_price: '',
  registrar: '',
  sort_order: 0,
});

function openEdit(row: AdminSuffix) {
  editing.value = row;
  Object.assign(form, {
    enabled: row.enabled,
    markup_type: row.markup_type || '',
    markup_value: row.markup_type ? String(Number(row.markup_value)) : '',
    max_years: row.max_years,
    min_years: row.min_years,
    price_redeem: row.price_redeem ?? '',
    price_register: row.price_register ?? '',
    price_renew: row.price_renew ?? '',
    price_transfer: row.price_transfer ?? '',
    promo:
      row.promo_start || row.promo_end
        ? [row.promo_start ?? '', row.promo_end ?? '']
        : [],
    promo_price: row.promo_price ?? '',
    registrar: row.registrar,
    sort_order: row.sort_order,
  });
  editOpen.value = true;
}

/** 表单里现在选的加价规则（没选自己的就是默认的） */
const formMarkup = computed(() =>
  form.markup_type
    ? { type: form.markup_type, value: form.markup_value || '0' }
    : (settings.value?.default_markup ?? editing.value?.effective_markup),
);

/** 不手填时这一项会卖多少：按现在选的规则从成本算 */
const autoPrice = (kind: string) =>
  editing.value
    ? priceByMarkup(
        (editing.value as any)[`cost_${kind}`] as string,
        formMarkup.value,
      )
    : '';

const isMoney = (v: string) => v === '' || /^\d+(?:\.\d{1,2})?$/.test(v.trim());

async function saveEdit() {
  const row = editing.value;
  if (!row) return;
  const prices = [
    form.price_register,
    form.price_renew,
    form.price_transfer,
    form.price_redeem,
    form.promo_price,
  ];
  if (prices.some((v) => !isMoney(v))) {
    ElMessage.warning(t('价格只能填数字，最多两位小数；不填就留空'));
    return;
  }
  if (
    form.markup_type &&
    !/^\d+(?:\.\d{1,2})?$/.test(form.markup_value.trim())
  ) {
    ElMessage.warning(t('请填写加价的数值'));
    return;
  }
  if (form.min_years > form.max_years) {
    ElMessage.warning(t('最短年限不能大于最长年限'));
    return;
  }
  const patch: SuffixPatch = {
    enabled: form.enabled,
    markup_type: form.markup_type,
    markup_value: form.markup_type ? form.markup_value.trim() : '0',
    max_years: form.max_years,
    min_years: form.min_years,
    price_redeem: form.price_redeem.trim(),
    price_register: form.price_register.trim(),
    price_renew: form.price_renew.trim(),
    price_transfer: form.price_transfer.trim(),
    promo_end: form.promo?.[1] ?? '',
    promo_price: form.promo_price.trim(),
    promo_start: form.promo?.[0] ?? '',
    registrar: form.registrar,
    sort_order: form.sort_order,
  };
  saving.value = true;
  try {
    const r = await updateSuffix(row.id, patch);
    editOpen.value = false;
    if (r?.warnings?.length) {
      ElMessage.warning(`${t('已保存')}。${r.warnings.join('；')}`);
    } else {
      ElMessage.success(t('已保存'));
    }
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = false;
  }
}

/* ---------- 同步成本价 ---------- */
const syncOpen = ref(false);
const syncing = ref(false);
const syncForm = reactive({ enableNew: false, registrar: '' });
const syncResult = ref<null | SyncResult>(null);

function openSync() {
  syncResult.value = null;
  syncForm.enableNew = false;
  syncForm.registrar =
    enabledRegistrars.value.find((r) => r.name === syncForm.registrar)?.name ??
    enabledRegistrars.value[0]?.name ??
    '';
  syncOpen.value = true;
}

async function runSync() {
  if (!syncForm.registrar) return;
  syncing.value = true;
  try {
    syncResult.value = await syncSuffixes(
      syncForm.registrar,
      syncForm.enableNew,
    );
    await Promise.all([load(), loadMeta()]);
  } catch (error: any) {
    ElMessage.error(error?.message || t('同步失败'));
  } finally {
    syncing.value = false;
  }
}

/* ---------- 手工加后缀 ---------- */
const addOpen = ref(false);
const adding = ref(false);
const addForm = reactive({ registrar: '', suffix: '' });

function openAdd() {
  addForm.suffix = '';
  addForm.registrar = enabledRegistrars.value[0]?.name ?? '';
  addOpen.value = true;
}

async function runAdd() {
  const suffix = addForm.suffix.trim().toLowerCase();
  if (!/^\.?[\da-z-]+(?:\.[\da-z-]+)*$/.test(suffix) || !addForm.registrar) {
    ElMessage.warning(t('请填写后缀（如 .com）并选择注册商'));
    return;
  }
  adding.value = true;
  try {
    await createSuffix(
      suffix.startsWith('.') ? suffix : `.${suffix}`,
      addForm.registrar,
    );
    addOpen.value = false;
    ElMessage.success(t('后缀已添加，默认停售，定好价再上架'));
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  } finally {
    adding.value = false;
  }
}

/* ---------- 业务设置 ---------- */
/*
 * 打开弹窗时现取一次设置，取到了才显示表单、才能保存（utils/load-gate.ts）。
 * 以前表单的初值是写死的一套数（加价 20%、提前 15 天……），设置没取到时弹窗照开、保存照样能点，
 * 交上去的就是这套写死的数，全站默认加价被悄悄改掉。现在没取到就没有表单，也不发保存请求；
 * 保存只交改过的那几项（后端是「没带的不改」），页面开着期间别人改的不会被这次保存冲回去。
 */
const setOpen = ref(false);
const setSaving = ref(false);
const setGate = createLoadGate<DomainSettings>({
  onBlocked: () => ElMessage.error(t('数据没取到，不能保存')),
});

/** 表单里的值。初值只是占位，表单要等取到设置、填好以后才显示 */
const setForm = reactive({
  auto_renew_days_before: 1,
  grace_days: 0,
  guest_captcha: false,
  markup_type: 'percent' as 'fixed' | 'percent',
  markup_value: '',
  redemption_days: 0,
  reminder_days: '',
  user_query_limit: 1,
});

/** 加价数值按数比：20 和 20.00 算一样 */
const markupNumber = (v: unknown) => String(Number(v ?? 0));

/** 设置整理成比较用的形状：取回来的原值和表单现在的值都过这一遍，才比得出哪几项改过 */
const settingsShape = (s: {
  auto_renew_days_before: number;
  default_markup?: { type?: 'fixed' | 'percent'; value?: number | string };
  grace_days: number;
  guest_captcha: boolean;
  redemption_days: number;
  reminder_days?: number[];
  user_query_limit: number;
}) => ({
  auto_renew_days_before: s.auto_renew_days_before,
  default_markup: {
    type: s.default_markup?.type ?? 'percent',
    value: markupNumber(s.default_markup?.value),
  },
  grace_days: s.grace_days,
  guest_captcha: !!s.guest_captcha,
  redemption_days: s.redemption_days,
  reminder_days: [...(s.reminder_days ?? [])],
  user_query_limit: s.user_query_limit,
});

const parseReminderDays = () =>
  setForm.reminder_days
    .split(/[\s,，、]+/)
    .filter(Boolean)
    .map(Number);

async function loadSettings() {
  const r = await setGate.load(getDomainSettings);
  if (r.status !== 'ok') return;
  const s = r.data;
  settings.value = s;
  Object.assign(setForm, {
    auto_renew_days_before: s.auto_renew_days_before,
    grace_days: s.grace_days,
    guest_captcha: !!s.guest_captcha,
    markup_type: s.default_markup?.type ?? 'percent',
    markup_value: markupNumber(s.default_markup?.value),
    redemption_days: s.redemption_days,
    reminder_days: (s.reminder_days ?? []).join(', '),
    user_query_limit: s.user_query_limit,
  });
}

function openSettings() {
  setOpen.value = true;
  loadSettings();
}

async function saveSettings() {
  // 没取到现有设置就不发请求：按钮禁用是给人看的，这一行才是保险
  if (!setGate.assertReady()) return;
  const original = setGate.data.value;
  if (!original) return;
  const days = parseReminderDays();
  if (
    days.length === 0 ||
    days.length > 5 ||
    days.some((d) => !Number.isInteger(d) || d < 1 || d > 90)
  ) {
    ElMessage.warning(t('到期提醒填 1 到 5 个档位，每个 1 到 90 天'));
    return;
  }
  if (!/^\d+(?:\.\d{1,2})?$/.test(setForm.markup_value.trim())) {
    ElMessage.warning(t('请填写加价的数值'));
    return;
  }
  // 只交改过的：拿取回来的原值比，改成关、改成 0 也算改过
  const changed: Partial<DomainSettings> = pickChanged(
    settingsShape(original),
    settingsShape({
      auto_renew_days_before: setForm.auto_renew_days_before,
      default_markup: {
        type: setForm.markup_type,
        value: setForm.markup_value.trim(),
      },
      grace_days: setForm.grace_days,
      guest_captcha: setForm.guest_captcha,
      redemption_days: setForm.redemption_days,
      reminder_days: days,
      user_query_limit: setForm.user_query_limit,
    }),
  );
  if (Object.keys(changed).length === 0) {
    ElMessage.info(t('没有改动，不用保存'));
    setOpen.value = false;
    return;
  }
  // 加价规则是一个整体：类型或数值改了任一个，两样一起交，数值照填的原样交
  if (changed.default_markup) {
    changed.default_markup = {
      type: setForm.markup_type,
      value: setForm.markup_value.trim(),
    };
  }
  setSaving.value = true;
  try {
    settings.value = await saveDomainSettings(changed);
    setOpen.value = false;
    ElMessage.success(t('已保存'));
    // 默认加价规则变了，没有自己规则的后缀售价跟着变
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('保存失败'));
  } finally {
    setSaving.value = false;
  }
}

onMounted(() => {
  load();
  loadMeta();
});
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton @click="openSettings">{{ t('业务设置') }}</ElButton>
      <ElButton :disabled="enabledRegistrars.length === 0" @click="openAdd">
        {{ t('手工加后缀') }}
      </ElButton>
      <ElButton
        :disabled="enabledRegistrars.length === 0"
        type="primary"
        @click="openSync"
      >
        {{ t('同步成本价') }}
      </ElButton>
    </template>

    <!-- 注册商：域名从谁那里买 -->
    <div class="ds-regs">
      <div v-for="r in registrars" :key="r.name" class="kit-stat ds-reg">
        <img alt="" :src="art('icons-domain')" />
        <div class="kit-stat__main">
          <div class="ds-reg-name">
            {{ r.title }}
            <ElTag :type="r.enabled ? 'success' : 'info'" size="small">
              {{ r.enabled ? t('已启用') : t('未启用') }}
            </ElTag>
            <ElTag
              v-if="r.test_only"
              effect="plain"
              size="small"
              type="warning"
            >
              {{ t('仅测试') }}
            </ElTag>
            <ElTag v-if="r.external" effect="plain" size="small" type="warning">
              {{ t('外部插件') }}
            </ElTag>
          </div>
          <div class="kit-stat__label">
            {{ r.name }} · v{{ r.version }} ·
            {{ t('{v1} 个后缀', { v1: r.suffix_count }) }}
            <template v-if="r.consent?.required">
              ·
              {{
                r.consent.confirmed ? t('已确认证件外发') : t('未确认证件外发')
              }}
            </template>
          </div>
        </div>
        <RouterLink class="kit-stat__go" to="/platform/plugins">
          {{ t('插件管理') }}
        </RouterLink>
      </div>
      <div v-if="!loading && registrars.length === 0" class="kit-stat ds-reg">
        <img alt="" :src="art('icons-domain')" />
        <div class="kit-stat__main">
          <div class="ds-reg-name">{{ t('还没有注册商插件') }}</div>
          <div class="kit-stat__label">
            {{ t('域名要通过注册商插件对接上游，启用后才能同步后缀和价格') }}
          </div>
        </div>
        <RouterLink class="kit-stat__go" to="/platform/plugins">
          {{ t('插件管理') }}
        </RouterLink>
      </div>
    </div>

    <!-- 定价的几个要点 -->
    <div class="kit-facts">
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('默认加价规则') }}</div>
        <div class="kit-fact__v">
          {{ markupText(settings?.default_markup) || '—' }}
        </div>
        <div class="kit-fact__s">
          {{ t('后缀没有自己的规则、也没手填价时按它算') }}
        </div>
      </div>
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('在售后缀') }}</div>
        <div class="kit-fact__v">
          {{ onSale }}<small class="ds-of">/ {{ rows.length }}</small>
        </div>
        <div class="kit-fact__s">{{ t('停售的后缀客户查不到、买不了') }}</div>
      </div>
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('售价低于成本') }}</div>
        <div class="kit-fact__v" :class="{ 'ds-bad': belowCost > 0 }">
          {{ belowCost }}
        </div>
        <div class="kit-fact__s">{{ t('表里标红的价格，卖一个亏一个') }}</div>
      </div>
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('特惠中') }}</div>
        <div class="kit-fact__v">{{ onPromo }}</div>
        <div class="kit-fact__s">{{ t('特惠只影响首年注册价') }}</div>
      </div>
    </div>

    <KitCard :body-style="{ padding: 0 }">
      <KitProTable
        v-loading="loading"
        :columns="columns"
        :datasource="rows"
        :pagination="false"
        row-key="id"
        @selection-change="(list: AdminSuffix[]) => (selected = list)"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.enabled"
            empty-value=""
            :numeric="false"
            :options="{ on: t('在售'), off: t('停售') }"
            @change="load"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="ds-kw"
              clearable
              :placeholder="t('搜索后缀，如 .com')"
              @clear="load"
              @keyup.enter="load"
            />
            <ElSelect
              v-model="where.registrar"
              class="ds-sel"
              clearable
              :placeholder="t('全部注册商')"
              @change="load"
            >
              <ElOption
                v-for="r in registrars"
                :key="r.name"
                :label="r.title"
                :value="r.name"
              />
            </ElSelect>
            <ElButton type="primary" @click="load">{{ t('查询') }}</ElButton>
            <ElButton :disabled="selected.length === 0" @click="batch(true)">
              {{ t('批量上架') }}
            </ElButton>
            <ElButton :disabled="selected.length === 0" @click="batch(false)">
              {{ t('批量停售') }}
            </ElButton>
          </ElSpace>
        </template>

        <template #suffix="{ row }">
          <b class="ds-suffix">{{ row.suffix }}</b>
          <ElTag v-if="row.is_test" effect="plain" size="small" type="warning">
            {{ t('测试后缀') }}
          </ElTag>
          <ElTag v-if="!row.registrar_ready" size="small" type="danger">
            {{ t('注册商未启用') }}
          </ElTag>
          <div class="ds-sub">{{ row.registrar_title || row.registrar }}</div>
        </template>
        <template #cost="{ row }">
          <span class="num-cell ds-four">
            <span v-for="k in PRICE_KINDS" :key="k.key">
              {{ money(row[`cost_${k.key}`]) }}
            </span>
          </span>
          <div class="ds-sub">
            <template v-if="row.cost_currency !== 'CNY'">
              {{ t('上游报价币种 {v1}，已折算', { v1: row.cost_currency }) }} ·
            </template>
            {{
              row.synced_at
                ? t('{v1} 同步', { v1: shortTime(row.synced_at) })
                : t('没同步过')
            }}
          </div>
        </template>
        <template #markup="{ row }">
          <template v-if="ruleOf(row).manual">
            <ElTag effect="plain" size="small">{{ t('手填价') }}</ElTag>
            <div class="ds-sub">{{ ruleOf(row).manual }}</div>
          </template>
          <template v-else>
            {{ ruleOf(row).text }}
            <div class="ds-sub">
              {{ ruleOf(row).own ? t('这个后缀自己的规则') : t('默认规则') }}
            </div>
          </template>
        </template>
        <template #price="{ row }">
          <span class="num-cell num-cell-key ds-four">
            <span
              v-for="k in PRICE_KINDS"
              :key="k.key"
              :class="{ 'ds-bad': isBelow(row, k.key) }"
              :title="isBelow(row, k.key) ? t('低于成本') : ''"
            >
              {{ money(row.prices?.[k.key]) }}
            </span>
          </span>
          <div v-if="row.below_cost?.length" class="ds-sub ds-bad">
            {{ t('有价格低于成本') }}
          </div>
          <div v-else class="ds-sub">
            {{
              t('可注册 {v1}–{v2} 年', { v1: row.min_years, v2: row.max_years })
            }}
          </div>
        </template>
        <template #promo="{ row }">
          <template v-if="row.promo_price">
            <span class="num-cell">¥{{ money(row.promo_price) }}</span>
            <ElTag
              size="small"
              :type="row.prices?.promo_active ? 'danger' : 'info'"
            >
              {{ row.prices?.promo_active ? t('进行中') : t('未生效') }}
            </ElTag>
            <div class="ds-sub">
              {{ shortDay(row.promo_start) || t('即刻') }} ~
              {{ shortDay(row.promo_end) || t('不截止') }}
            </div>
          </template>
          <span v-else class="ds-none">—</span>
        </template>
        <template #enabled="{ row }">
          <ElSwitch
            :model-value="row.enabled"
            @change="(v: boolean | number | string) => toggle(row, !!v)"
          />
        </template>
        <template #action="{ row }">
          <ElButton link type="primary" @click="openEdit(row)">
            {{ t('改价') }}
          </ElButton>
          <ElButton link type="danger" @click="remove(row)">
            {{ t('删除') }}
          </ElButton>
        </template>
        <template #empty>
          <div class="kit-empty">
            <img alt="" :src="art('icons-domain')" />
            <p>
              {{
                enabledRegistrars.length > 0
                  ? t(
                      '还没有后缀。点右上角「同步成本价」从注册商取回后缀和成本。',
                    )
                  : t('先到插件管理里启用一个注册商插件，再回来同步后缀。')
              }}
            </p>
          </div>
        </template>
      </KitProTable>
    </KitCard>

    <!-- 改价 -->
    <KitModal
      v-model="editOpen"
      :title="t('改价：{v1}', { v1: editing?.suffix ?? '' })"
      width="720px"
    >
      <div v-if="editing" class="ds-form">
        <h3 class="kit-sub">
          {{ t('加价规则') }}
          <small>{{
            t('售价 = 成本按规则加价；下面手填了的以手填为准')
          }}</small>
        </h3>
        <div class="ds-row">
          <ElRadioGroup v-model="form.markup_type">
            <ElRadioButton value="">
              {{ t('用默认规则') }}
              <template v-if="settings">
                （{{ markupText(settings.default_markup) }}）
              </template>
            </ElRadioButton>
            <ElRadioButton value="percent">{{ t('按百分比') }}</ElRadioButton>
            <ElRadioButton value="fixed">{{ t('加固定金额') }}</ElRadioButton>
          </ElRadioGroup>
          <ElInput
            v-if="form.markup_type"
            v-model="form.markup_value"
            class="ds-num"
            :placeholder="form.markup_type === 'percent' ? '20' : '8.00'"
          >
            <template #append>
              {{ form.markup_type === 'percent' ? '%' : t('元') }}
            </template>
          </ElInput>
        </div>

        <h3 class="kit-sub">
          {{ t('手填售价') }}
          <small>{{ t('留空 = 按成本加价') }}</small>
        </h3>
        <div class="ds-prices">
          <div class="ds-prices-h">
            <span></span><span>{{ t('成本') }}</span>
            <span>{{ t('按规则是') }}</span
            ><span>{{ t('手填售价') }}</span>
          </div>
          <div v-for="k in PRICE_KINDS" :key="k.key" class="ds-prices-r">
            <span>
              {{ t(k.text)
              }}<template v-if="k.key === 'renew'">{{ t(' / 年') }}</template>
            </span>
            <span class="num-cell"
              >¥{{ money((editing as any)[`cost_${k.key}`]) }}</span
            >
            <span class="num-cell">¥{{ money(autoPrice(k.key)) }}</span>
            <ElInput v-model="form[`price_${k.key}`]" :placeholder="t('留空')">
              <template #prepend>¥</template>
            </ElInput>
          </div>
        </div>

        <h3 class="kit-sub">
          {{ t('特惠') }}
          <small>{{ t('只影响首年注册价；不设截止时间会一直生效') }}</small>
        </h3>
        <div class="ds-row">
          <ElInput
            v-model="form.promo_price"
            class="ds-num"
            :placeholder="t('留空 = 没有特惠')"
          >
            <template #prepend>¥</template>
          </ElInput>
          <ElDatePicker
            v-model="form.promo"
            :end-placeholder="t('截止时间')"
            :start-placeholder="t('开始时间')"
            type="datetimerange"
            value-format="YYYY-MM-DD HH:mm:ss"
          />
        </div>

        <h3 class="kit-sub">{{ t('售卖') }}</h3>
        <div class="ds-row ds-row--wrap">
          <label>
            {{ t('可注册年限') }}
            <ElInputNumber
              v-model="form.min_years"
              controls-position="right"
              :max="10"
              :min="1"
            />
            <span>~</span>
            <ElInputNumber
              v-model="form.max_years"
              controls-position="right"
              :max="10"
              :min="1"
            />
            {{ t('年') }}
          </label>
          <label>
            {{ t('排序') }}
            <ElInputNumber
              v-model="form.sort_order"
              controls-position="right"
              :min="0"
            />
          </label>
          <label>
            {{ t('归属注册商') }}
            <ElSelect v-model="form.registrar" class="ds-sel">
              <ElOption
                v-for="r in registrars"
                :key="r.name"
                :label="r.title"
                :value="r.name"
              />
            </ElSelect>
          </label>
          <label>
            {{ t('在售') }}
            <ElSwitch v-model="form.enabled" />
          </label>
        </div>
        <p class="ds-tip">
          {{ t('排序小的排前面，查询页默认勾选排在最前面的几个后缀。') }}
        </p>
      </div>
      <template #footer>
        <ElButton @click="editOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="saveEdit">
          {{ t('保存') }}
        </ElButton>
      </template>
    </KitModal>

    <!-- 同步成本价 -->
    <KitModal v-model="syncOpen" :title="t('同步成本价')" width="520px">
      <div class="ds-form">
        <p class="ds-tip">
          {{
            t(
              '从注册商取回它卖的后缀和成本价。已有的后缀只更新成本，手填的售价和特惠不动；一个后缀只归一个注册商，已归别家的会跳过。',
            )
          }}
        </p>
        <div class="ds-row ds-row--wrap">
          <label>
            {{ t('注册商') }}
            <ElSelect v-model="syncForm.registrar" class="ds-sel">
              <ElOption
                v-for="r in enabledRegistrars"
                :key="r.name"
                :label="r.title"
                :value="r.name"
              />
            </ElSelect>
          </label>
          <ElCheckbox v-model="syncForm.enableNew">
            {{ t('新后缀直接上架（不勾就先停售，定好价再上架）') }}
          </ElCheckbox>
        </div>
        <div v-if="syncResult" class="ds-sync">
          <div>
            <b>{{
              t('新增 {v1} 个', { v1: syncResult.created?.length ?? 0 })
            }}</b>
            <span>{{ (syncResult.created ?? []).join(' ') }}</span>
          </div>
          <div>
            <b>{{
              t('更新 {v1} 个', { v1: syncResult.updated?.length ?? 0 })
            }}</b>
            <span>{{ (syncResult.updated ?? []).join(' ') }}</span>
          </div>
          <div v-if="syncResult.skipped?.length">
            <b>{{ t('跳过 {v1} 个', { v1: syncResult.skipped.length }) }}</b>
            <span>
              {{ syncResult.skipped.join(' ') }}（{{ t('已归属别的注册商') }}）
            </span>
          </div>
        </div>
      </div>
      <template #footer>
        <ElButton @click="syncOpen = false">
          {{ syncResult ? t('关闭') : t('取消') }}
        </ElButton>
        <ElButton
          :disabled="!syncForm.registrar"
          :loading="syncing"
          type="primary"
          @click="runSync"
        >
          {{ syncResult ? t('再同步一次') : t('开始同步') }}
        </ElButton>
      </template>
    </KitModal>

    <!-- 手工加后缀 -->
    <KitModal v-model="addOpen" :title="t('手工加后缀')" width="460px">
      <div class="ds-form">
        <p class="ds-tip">
          {{
            t('注册商的价目里没有、但它能注册的后缀，可以手工加上再手填价格。')
          }}
        </p>
        <div class="ds-row ds-row--wrap">
          <label>
            {{ t('后缀') }}
            <ElInput
              v-model="addForm.suffix"
              class="ds-num"
              placeholder=".com"
            />
          </label>
          <label>
            {{ t('注册商') }}
            <ElSelect v-model="addForm.registrar" class="ds-sel">
              <ElOption
                v-for="r in enabledRegistrars"
                :key="r.name"
                :label="r.title"
                :value="r.name"
              />
            </ElSelect>
          </label>
        </div>
      </div>
      <template #footer>
        <ElButton @click="addOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="adding" type="primary" @click="runAdd">
          {{ t('添加') }}
        </ElButton>
      </template>
    </KitModal>

    <!-- 业务设置 -->
    <KitModal v-model="setOpen" :title="t('域名业务设置')" width="620px">
      <LoadGateNotice
        :failed="setGate.failed.value"
        :reason="setGate.error.value"
        @retry="loadSettings"
      />
      <div
        v-if="setGate.loading.value"
        v-loading="true"
        class="ds-form ds-form--loading"
      ></div>
      <div v-if="setGate.ready.value" class="ds-form">
        <h3 class="kit-sub">
          {{ t('默认加价规则') }}
          <small>{{ t('没有自己规则的后缀都按它算售价') }}</small>
        </h3>
        <div class="ds-row">
          <ElRadioGroup v-model="setForm.markup_type">
            <ElRadioButton value="percent">{{ t('按百分比') }}</ElRadioButton>
            <ElRadioButton value="fixed">{{ t('加固定金额') }}</ElRadioButton>
          </ElRadioGroup>
          <ElInput v-model="setForm.markup_value" class="ds-num">
            <template #append>
              {{ setForm.markup_type === 'percent' ? '%' : t('元') }}
            </template>
          </ElInput>
        </div>

        <h3 class="kit-sub">{{ t('续费与提醒') }}</h3>
        <div class="ds-row ds-row--wrap">
          <label>
            {{ t('到期前') }}
            <ElInputNumber
              v-model="setForm.auto_renew_days_before"
              controls-position="right"
              :max="60"
              :min="1"
            />
            {{ t('天自动续费') }}
          </label>
          <label>
            {{ t('到期提醒档位') }}
            <ElInput
              v-model="setForm.reminder_days"
              class="ds-num"
              placeholder="30, 7, 1"
            />
            {{ t('天前') }}
          </label>
        </div>
        <div class="ds-row ds-row--wrap">
          <label>
            {{ t('续费期') }}
            <ElInputNumber
              v-model="setForm.grace_days"
              controls-position="right"
              :max="90"
              :min="0"
            />
            {{ t('天') }}
          </label>
          <label>
            {{ t('赎回期') }}
            <ElInputNumber
              v-model="setForm.redemption_days"
              controls-position="right"
              :max="90"
              :min="0"
            />
            {{ t('天') }}
          </label>
        </div>
        <p class="ds-tip">
          {{
            t(
              '续费期、赎回期以注册商同步回来的为准，这两个数只在没同步到时用来推算。',
            )
          }}
        </p>

        <h3 class="kit-sub">{{ t('查询防刷') }}</h3>
        <div class="ds-row ds-row--wrap">
          <label>
            {{ t('访客查询要人机验证') }}
            <ElSwitch v-model="setForm.guest_captcha" />
          </label>
          <label>
            {{ t('登录用户 10 分钟内查询超过') }}
            <ElInputNumber
              v-model="setForm.user_query_limit"
              controls-position="right"
              :min="1"
            />
            {{ t('次后要验证') }}
          </label>
        </div>
      </div>
      <template #footer>
        <ElButton @click="setOpen = false">{{ t('取消') }}</ElButton>
        <ElButton
          :disabled="!setGate.canSave.value"
          :loading="setSaving"
          type="primary"
          @click="saveSettings"
        >
          {{ t('保存') }}
        </ElButton>
      </template>
    </KitModal>
  </KitPage>
</template>

<style scoped>
.ds-regs {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.ds-reg {
  align-items: center;
}

.ds-reg-name {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  font-size: 15px;
  font-weight: 600;
}

.ds-of {
  margin-left: 4px;
  font-size: 13px;
  font-weight: 400;
  color: var(--k-ink-3, #6a7181);
}

.ds-bad {
  color: var(--k-bad, #c62f2f);
}

.ds-kw {
  width: 200px;
}

.ds-sel {
  width: 220px;
}

.ds-num {
  width: 160px;
}

.ds-suffix {
  margin-right: 6px;
  font-size: 15px;
  font-weight: 600;
}

.ds-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.ds-sub.ds-bad {
  color: var(--k-bad, #c62f2f);
}

.ds-none {
  color: var(--k-ink-3, #6a7181);
}

/* 四个价格排成一行等宽的四格，上下行能对齐着看 */
.ds-four {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 6px;
}

.ds-form {
  font-size: 14px;
}

/* 业务设置还在取的时候：留一块地方转圈，取到了才出表单 */
.ds-form--loading {
  min-height: 120px;
}

.ds-form .kit-sub {
  margin-top: 18px;
}

.ds-form .kit-sub:first-child {
  margin-top: 0;
}

.ds-row {
  display: flex;
  gap: 12px;
  align-items: center;
}

.ds-row + .ds-row {
  margin-top: 10px;
}

.ds-row--wrap {
  flex-wrap: wrap;
  gap: 10px 24px;
}

.ds-row label {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  white-space: nowrap;
}

.ds-row :deep(.el-input-number) {
  width: 104px;
}

.ds-tip {
  margin-top: 8px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--k-ink-3, #6a7181);
}

.ds-form > .ds-tip:first-child {
  margin: 0 0 12px;
}

.ds-prices {
  border: 1px solid var(--k-line, hsl(var(--border)));
  border-radius: 8px;
}

.ds-prices-h,
.ds-prices-r {
  display: grid;
  grid-template-columns: 90px 110px 110px minmax(0, 1fr);
  gap: 12px;
  align-items: center;
  padding: 8px 12px;
}

.ds-prices-h {
  font-size: 12px;
  color: var(--k-ink-3, #6a7181);
  background: hsl(var(--muted) / 45%);
  border-radius: 8px 8px 0 0;
}

.ds-prices-r {
  border-top: 1px solid var(--k-line-2, #eef0f4);
}

.ds-sync {
  padding: 10px 12px;
  margin-top: 14px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
}

.ds-sync div {
  display: flex;
  gap: 12px;
  padding: 3px 0;
}

.ds-sync b {
  flex: none;
  min-width: 84px;
  font-weight: 600;
}

@media (width <= 640px) {
  .ds-regs {
    grid-template-columns: minmax(0, 1fr);
  }

  .ds-row {
    flex-wrap: wrap;
  }

  /* 「可注册年限 [ ] ~ [ ] 年」一行比手机上的弹窗宽：允许折行 */
  .ds-row label {
    flex-wrap: wrap;
    white-space: normal;
  }

  .ds-prices-h,
  .ds-prices-r {
    grid-template-columns: 56px 1fr 1fr;
  }

  .ds-prices-h > :last-child {
    display: none;
  }

  .ds-prices-r > :last-child {
    grid-column: 1 / -1;
  }
}
</style>

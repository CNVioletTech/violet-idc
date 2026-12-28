<script lang="ts" setup>
import type { Columns } from '#/admin/kit';
import type {
  AdminEdition,
  EditionPatch,
  EditionSyncResult,
  MailAdminSettings,
  MailProvider,
} from '#/api/mail-admin';

import { computed, onMounted, reactive, ref } from 'vue';

import {
  ElButton,
  ElCheckbox,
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
  batchEnableEditions,
  deleteEdition,
  getMailSettings,
  listAdminEditions,
  listMailProviders,
  saveMailSettings,
  syncEditions,
  updateEdition,
} from '#/api/mail-admin';
import { createLoadGate, pickChanged } from '#/utils/load-gate';

import { markupText, money, priceByMarkup, shortTime } from '../domain/shared';
import { MAIL_PRICE_KINDS } from './shared';

/**
 * 企业邮箱的版本与价格。卖哪些版本、卖多少钱都在这里定（放法照域名的「后缀与价格」）：
 *  - 版本由服务商插件声明，成本价从服务商同步；售价 = 成本按加价规则算（全站一条默认规则，版本可以有自己的）；
 *  - 某个版本可以直接手填售价（首年 / 续费 / 每用户单价），手填的优先。价格都是「每用户每年」；
 *  - 每用户单价用来折算加用户、升级的差价。
 * 页面上方列出邮箱服务商插件的状态（启用和配置在「插件管理」里），没有启用的服务商时企业邮箱不会对客户开放。
 * 业务设置（最少用户数、年限、自动续费、「开通后不退款」的提示文案）也在这一页。
 */
defineOptions({ name: 'AdminMailEditions' });

const loading = ref(true);
const rows = ref<AdminEdition[]>([]);
const providers = ref<MailProvider[]>([]);
const settings = ref<MailAdminSettings | null>(null);
const where = reactive<{ enabled: string; provider: string }>({
  enabled: '',
  provider: '',
});
const selected = ref<AdminEdition[]>([]);

const enabledProviders = computed(() =>
  providers.value.filter((p) => p.enabled),
);
const onSale = computed(() => rows.value.filter((r) => r.enabled).length);
const belowCost = computed(
  () => rows.value.filter((r) => r.below_cost?.length > 0).length,
);

const columns: Columns = [
  { type: 'selection', width: 44 },
  { label: t('邮箱版本'), minWidth: 190, slot: 'edition' },
  { label: t('成本（首年 / 续费 / 每用户）'), minWidth: 190, slot: 'cost' },
  { label: t('加价规则'), minWidth: 120, slot: 'markup' },
  { label: t('售价（首年 / 续费 / 每用户）'), minWidth: 200, slot: 'price' },
  { label: t('用户数范围'), minWidth: 120, slot: 'users' },
  { align: 'center', label: t('在售'), slot: 'enabled', width: 70 },
  { align: 'right', label: t('操作'), slot: 'action', width: 110 },
];

/** 页签的值 → 接口的 enabled 参数（页签要「在售」排前面，所以不直接用 1 / 0 当键） */
const SALE: Record<string, string> = { off: '0', on: '1' };

async function load() {
  loading.value = true;
  try {
    rows.value = await listAdminEditions({
      enabled: SALE[where.enabled] ?? '',
      provider: where.provider,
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
  const [p, s] = await Promise.allSettled([
    listMailProviders(),
    getMailSettings(),
  ]);
  providers.value = p.status === 'fulfilled' ? p.value : [];
  settings.value = s.status === 'fulfilled' ? s.value : null;
}

/** 这一项的售价是不是低于成本（标红提醒，不拦截） */
/**
 * 用户数范围。上限 0 表示不限（插件、设置里都这么约定），不能拼成「5–0 用户」
 */
function usersText(min?: number, max?: number) {
  const lo = Number(min) || 0;
  const hi = Number(max) || 0;
  if (hi > 0) {
    return lo > 0
      ? t('{v1}–{v2} 用户', { v1: lo, v2: hi })
      : t('最多 {v1} 用户', { v1: hi });
  }
  return lo > 0 ? t('{v1} 用户起', { v1: lo }) : t('用户数不限');
}

const isBelow = (row: AdminEdition, kind: string) =>
  row.below_cost?.includes(kind);

/** 这个版本的价是怎么来的：手填、自己的规则，还是默认规则 */
function ruleOf(row: AdminEdition) {
  const manual = MAIL_PRICE_KINDS.filter(
    (k) => row[`price_${k.key}`] !== null && row[`price_${k.key}`] !== '',
  );
  return {
    manual: manual.map((k) => t(k.text)).join('、'),
    own: !!row.markup_type,
    text: markupText(row.effective_markup),
  };
}

async function toggle(row: AdminEdition, enabled: boolean) {
  try {
    await updateEdition(row.id, { enabled });
    row.enabled = enabled;
    ElMessage.success(enabled ? t('已上架') : t('已停售'));
    loadMeta();
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  }
}

async function batch(enabled: boolean) {
  const ids = selected.value.map((r) => r.id);
  if (ids.length === 0) return;
  try {
    const r = await batchEnableEditions(ids, enabled);
    ElMessage.success(
      t(enabled ? '已上架 {v1} 个版本' : '已停售 {v1} 个版本', {
        v1: r?.updated ?? ids.length,
      }),
    );
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  }
}

async function remove(row: AdminEdition) {
  try {
    await ElMessageBox.confirm(
      t(
        '删除版本「{v1}」？删除后客户不能再新购这个版本；已有的邮箱续费、加用户、升级时找不到价格，会提示暂停销售。只是不想卖了，停售就行。',
        { v1: row.effective_title },
      ),
      t('删除版本'),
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
    await deleteEdition(row.id);
    ElMessage.success(t('已删除'));
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  }
}

/* ---------- 改价 ---------- */
const editOpen = ref(false);
const editing = ref<AdminEdition | null>(null);
const saving = ref(false);
const form = reactive({
  description: '',
  enabled: true,
  markup_type: '' as '' | 'fixed' | 'percent',
  markup_value: '',
  max_users: 0,
  min_users: 0,
  price_first_year: '',
  price_per_user: '',
  price_renew: '',
  sort_order: 0,
  title: '',
});

function openEdit(row: AdminEdition) {
  editing.value = row;
  Object.assign(form, {
    description: row.description ?? '',
    enabled: row.enabled,
    markup_type: row.markup_type || '',
    markup_value: row.markup_type ? String(Number(row.markup_value)) : '',
    max_users: row.max_users ?? 0,
    min_users: row.min_users ?? 0,
    price_first_year: row.price_first_year ?? '',
    price_per_user: row.price_per_user ?? '',
    price_renew: row.price_renew ?? '',
    sort_order: row.sort_order ?? 0,
    title: row.title ?? '',
  });
  editOpen.value = true;
}

/** 表单里现在选的加价规则（没选自己的就是默认的） */
const formMarkup = computed(() =>
  form.markup_type
    ? { type: form.markup_type, value: form.markup_value || '0' }
    : (settings.value?.default_markup ?? editing.value?.effective_markup),
);

/** 这一项的成本。每用户单价的成本是 0 时，按续费的成本算 */
function costOf(kind: string) {
  const row = editing.value as any;
  if (!row) return '0';
  const v = row[`cost_${kind}`] as string;
  return kind === 'per_user' && !(Number(v) > 0) ? row.cost_renew : v;
}

/** 不手填时这一项会卖多少：按现在选的规则从成本算 */
const autoPrice = (kind: string) =>
  editing.value ? priceByMarkup(costOf(kind), formMarkup.value) : '';

const isMoney = (v: string) => v === '' || /^\d+(?:\.\d{1,2})?$/.test(v.trim());

async function saveEdit() {
  const row = editing.value;
  if (!row) return;
  const prices = [form.price_first_year, form.price_renew, form.price_per_user];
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
  if (form.max_users > 0 && form.min_users > form.max_users) {
    ElMessage.warning(t('最少用户数不能大于最多用户数'));
    return;
  }
  const patch: EditionPatch = {
    description: form.description.trim(),
    enabled: form.enabled,
    markup_type: form.markup_type,
    markup_value: form.markup_type ? form.markup_value.trim() : '0',
    max_users: form.max_users || 0,
    min_users: form.min_users || 0,
    price_first_year: form.price_first_year.trim(),
    price_per_user: form.price_per_user.trim(),
    price_renew: form.price_renew.trim(),
    sort_order: form.sort_order || 0,
    title: form.title.trim(),
  };
  saving.value = true;
  try {
    await updateEdition(row.id, patch);
    editOpen.value = false;
    ElMessage.success(t('已保存'));
    await load();
  } catch (error: any) {
    ElMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = false;
  }
}

/* ---------- 同步版本与成本价 ---------- */
const syncOpen = ref(false);
const syncing = ref(false);
const syncForm = reactive({ enableNew: false, provider: '' });
const syncResult = ref<EditionSyncResult | null>(null);

function openSync() {
  syncResult.value = null;
  syncForm.enableNew = false;
  syncForm.provider =
    enabledProviders.value.find((p) => p.name === syncForm.provider)?.name ??
    enabledProviders.value[0]?.name ??
    '';
  syncOpen.value = true;
}

async function runSync() {
  if (!syncForm.provider) return;
  syncing.value = true;
  try {
    syncResult.value = await syncEditions(
      syncForm.provider,
      syncForm.enableNew,
    );
    await Promise.all([load(), loadMeta()]);
  } catch (error: any) {
    ElMessage.error(error?.message || t('同步失败'));
  } finally {
    syncing.value = false;
  }
}

/* ---------- 业务设置 ---------- */
/*
 * 打开弹窗时现取一次设置，取到了才显示表单、才能保存（utils/load-gate.ts）。
 * 以前表单的初值是写死的一套数（加价 20%、最少 5 个用户……），设置没取到时弹窗照开、保存照样能点，
 * 交上去的就是这套写死的数。现在没取到就没有表单，也不发保存请求；
 * 保存只交改过的那几项（后端是「没带的不改」），页面开着期间别人改的不会被这次保存冲回去。
 */
const setOpen = ref(false);
const setSaving = ref(false);
const setGate = createLoadGate<MailAdminSettings>({
  onBlocked: () => ElMessage.error(t('数据没取到，不能保存')),
});

/** 表单里的值。初值只是占位，表单要等取到设置、填好以后才显示 */
const setForm = reactive({
  auto_renew_days_before: 1,
  grace_days: 1,
  markup_type: 'percent' as 'fixed' | 'percent',
  markup_value: '',
  max_users: 1,
  max_years: 1,
  min_users: 1,
  no_refund_notice: '',
  reminder_days: '',
});

/** 加价数值按数比：20 和 20.00 算一样 */
const markupNumber = (v: unknown) => String(Number(v ?? 0));

/** 设置整理成比较用的形状：取回来的原值和表单现在的值都过这一遍，才比得出哪几项改过 */
const settingsShape = (s: {
  auto_renew_days_before: number;
  default_markup?: { type?: 'fixed' | 'percent'; value?: number | string };
  grace_days: number;
  max_users: number;
  max_years: number;
  min_users: number;
  no_refund_notice?: string;
  reminder_days?: number[];
}) => ({
  auto_renew_days_before: s.auto_renew_days_before,
  default_markup: {
    type: s.default_markup?.type ?? 'percent',
    value: markupNumber(s.default_markup?.value),
  },
  grace_days: s.grace_days,
  max_users: s.max_users,
  max_years: s.max_years,
  min_users: s.min_users,
  no_refund_notice: (s.no_refund_notice ?? '').trim(),
  reminder_days: [...(s.reminder_days ?? [])],
});

async function loadSettings() {
  const r = await setGate.load(getMailSettings);
  if (r.status !== 'ok') return;
  const s = r.data;
  settings.value = s;
  Object.assign(setForm, {
    auto_renew_days_before: s.auto_renew_days_before,
    grace_days: s.grace_days,
    markup_type: s.default_markup?.type ?? 'percent',
    markup_value: markupNumber(s.default_markup?.value),
    max_users: s.max_users,
    max_years: s.max_years,
    min_users: s.min_users,
    no_refund_notice: s.no_refund_notice ?? '',
    reminder_days: (s.reminder_days ?? []).join(', '),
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
  const days = setForm.reminder_days
    .split(/[\s,，、]+/)
    .filter(Boolean)
    .map(Number);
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
  if (setForm.min_users > setForm.max_users) {
    ElMessage.warning(t('最少用户数不能大于最多用户数'));
    return;
  }
  if (!setForm.no_refund_notice.trim()) {
    ElMessage.warning(t('请填写「开通后不退款」的提示文案'));
    return;
  }
  // 只交改过的：拿取回来的原值比
  const changed: Partial<MailAdminSettings> = pickChanged(
    settingsShape(original),
    settingsShape({
      auto_renew_days_before: setForm.auto_renew_days_before,
      default_markup: {
        type: setForm.markup_type,
        value: setForm.markup_value.trim(),
      },
      grace_days: setForm.grace_days,
      max_users: setForm.max_users,
      max_years: setForm.max_years,
      min_users: setForm.min_users,
      no_refund_notice: setForm.no_refund_notice,
      reminder_days: days,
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
    settings.value = await saveMailSettings(changed);
    setOpen.value = false;
    ElMessage.success(t('已保存'));
    // 默认加价规则、用户数范围变了，没有自己规则的版本跟着变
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
      <ElButton
        :disabled="enabledProviders.length === 0"
        type="primary"
        @click="openSync"
      >
        {{ t('同步版本与成本价') }}
      </ElButton>
    </template>

    <!-- 服务商：邮箱从谁那里开。启用和配置在插件管理里 -->
    <div class="me-provs">
      <div v-for="p in providers" :key="p.name" class="kit-stat me-prov">
        <img alt="" :src="art('icons-product-mail')" />
        <div class="kit-stat__main">
          <div class="me-prov-name">
            {{ p.title }}
            <ElTag :type="p.enabled ? 'success' : 'info'" size="small">
              {{ p.enabled ? t('已启用') : t('未启用') }}
            </ElTag>
            <ElTag
              v-if="p.test_only"
              effect="plain"
              size="small"
              type="warning"
            >
              {{ t('仅测试') }}
            </ElTag>
            <ElTag v-if="p.external" effect="plain" size="small" type="warning">
              {{ t('外部插件') }}
            </ElTag>
            <ElTag v-if="p.offline" size="small" type="danger">
              {{ t('离线') }}
            </ElTag>
          </div>
          <div class="kit-stat__label">
            {{ p.name }} · v{{ p.version }} ·
            {{ t('{v1} 个版本', { v1: p.edition_count }) }} ·
            {{ usersText(p.min_users, p.max_users) }}
            <template v-if="p.features?.upgrade_edition">
              · {{ t('能升级版本') }}
            </template>
            <template v-if="p.features?.change_domain">
              · {{ t('能换绑域名') }}
            </template>
          </div>
          <div v-if="p.description" class="kit-stat__label me-prov-desc">
            {{ p.description }}
          </div>
        </div>
        <RouterLink class="kit-stat__go" to="/platform/plugins">
          {{ t('插件管理') }}
        </RouterLink>
      </div>
      <div v-if="!loading && providers.length === 0" class="kit-stat me-prov">
        <img alt="" :src="art('icons-product-mail')" />
        <div class="kit-stat__main">
          <div class="me-prov-name">{{ t('还没有邮箱服务商插件') }}</div>
          <div class="kit-stat__label">
            {{
              t('企业邮箱要通过服务商插件对接上游，启用后才能同步版本和价格')
            }}
          </div>
        </div>
        <RouterLink class="kit-stat__go" to="/platform/plugins">
          {{ t('插件管理') }}
        </RouterLink>
      </div>
    </div>

    <!-- 定价和售卖的几个要点 -->
    <div class="kit-facts">
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('默认加价规则') }}</div>
        <div class="kit-fact__v">
          {{ markupText(settings?.default_markup) || '—' }}
        </div>
        <div class="kit-fact__s">
          {{ t('版本没有自己的规则、也没手填价时按它算') }}
        </div>
      </div>
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('在售版本') }}</div>
        <div class="kit-fact__v">
          {{ onSale }}<small class="me-of">/ {{ rows.length }}</small>
        </div>
        <div class="kit-fact__s">{{ t('停售的版本客户看不到、买不了') }}</div>
      </div>
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('售价低于成本') }}</div>
        <div class="kit-fact__v" :class="{ 'me-bad': belowCost > 0 }">
          {{ belowCost }}
        </div>
        <div class="kit-fact__s">{{ t('表里标红的价格，卖一个亏一个') }}</div>
      </div>
      <div class="kit-fact">
        <div class="kit-fact__k">{{ t('购买限制') }}</div>
        <div class="kit-fact__v">
          <template v-if="settings">
            {{ t('{v1} 用户起', { v1: settings.min_users })
            }}<small class="me-of">{{
              t('最多 {v1} 年', { v1: settings.max_years })
            }}</small>
          </template>
          <template v-else>—</template>
        </div>
        <div class="kit-fact__s">{{ t('在「业务设置」里改') }}</div>
      </div>
    </div>

    <KitCard :body-style="{ padding: 0 }">
      <KitProTable
        v-loading="loading"
        :columns="columns"
        :datasource="rows"
        :pagination="false"
        row-key="id"
        @selection-change="(list: AdminEdition[]) => (selected = list)"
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
            <ElSelect
              v-model="where.provider"
              class="me-sel"
              clearable
              :placeholder="t('全部服务商')"
              @change="load"
            >
              <ElOption
                v-for="p in providers"
                :key="p.name"
                :label="p.title"
                :value="p.name"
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

        <template #edition="{ row }">
          <b class="me-title">{{ row.effective_title }}</b>
          <ElTag v-if="!row.declared" size="small" type="danger">
            {{ t('插件已不声明') }}
          </ElTag>
          <ElTag v-if="!row.provider_ready" size="small" type="danger">
            {{ t('服务商未启用') }}
          </ElTag>
          <div class="me-sub">{{ row.provider_title || row.provider }}</div>
          <div class="me-sub">
            {{ row.edition
            }}<template v-if="row.upgrade_to?.length">
              ·
              {{
                t('可升级到 {v1}', {
                  v1: row.upgrade_to
                    .map((u: { title: string }) => u.title)
                    .join('、'),
                })
              }}
            </template>
          </div>
        </template>
        <template #cost="{ row }">
          <span class="num-cell me-three">
            <span v-for="k in MAIL_PRICE_KINDS" :key="k.key">
              {{ money(row[`cost_${k.key}`]) }}
            </span>
          </span>
          <div class="me-sub">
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
            <div class="me-sub">{{ ruleOf(row).manual }}</div>
          </template>
          <template v-else>
            {{ ruleOf(row).text }}
            <div class="me-sub">
              {{ ruleOf(row).own ? t('这个版本自己的规则') : t('默认规则') }}
            </div>
          </template>
        </template>
        <template #price="{ row }">
          <span class="num-cell num-cell-key me-three">
            <span
              v-for="k in MAIL_PRICE_KINDS"
              :key="k.key"
              :class="{ 'me-bad': isBelow(row, k.key) }"
              :title="isBelow(row, k.key) ? t('低于成本') : ''"
            >
              {{ money(row.prices?.[k.key]) }}
            </span>
          </span>
          <div v-if="row.below_cost?.length" class="me-sub me-bad">
            {{ t('有价格低于成本') }}
          </div>
          <div v-else class="me-sub">{{ t('每用户每年，元') }}</div>
        </template>
        <template #users="{ row }">
          {{ usersText(row.effective_min_users, row.effective_max_users) }}
          <div class="me-sub">
            {{
              row.min_users || row.max_users
                ? t('这个版本自己的限制')
                : t('按设置和插件声明')
            }}
          </div>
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
            <img alt="" :src="art('icons-product-mail')" />
            <p>
              {{
                enabledProviders.length > 0
                  ? t(
                      '还没有版本。点右上角「同步版本与成本价」从服务商取回版本和成本。',
                    )
                  : t('先到插件管理里启用一个邮箱服务商插件，再回来同步版本。')
              }}
            </p>
          </div>
        </template>
      </KitProTable>
    </KitCard>

    <!-- 改价 -->
    <KitModal
      v-model="editOpen"
      :title="t('改价：{v1}', { v1: editing?.effective_title ?? '' })"
      width="720px"
    >
      <div v-if="editing" class="me-form">
        <h3 class="kit-sub">
          {{ t('展示') }}
          <small>{{ t('留空 = 用插件声明的名称和说明') }}</small>
        </h3>
        <div class="me-row me-row--wrap">
          <label>
            {{ t('展示名') }}
            <ElInput
              v-model="form.title"
              class="me-name"
              maxlength="40"
              :placeholder="editing.declared_title"
            />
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
            {{ t('在售') }}
            <ElSwitch v-model="form.enabled" />
          </label>
        </div>
        <div class="me-row">
          <ElInput
            v-model="form.description"
            maxlength="120"
            :placeholder="t('一句话说明，留空用插件声明的')"
          />
        </div>

        <h3 class="kit-sub">
          {{ t('加价规则') }}
          <small>{{
            t('售价 = 成本按规则加价；下面手填了的以手填为准')
          }}</small>
        </h3>
        <div class="me-row">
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
            class="me-num"
            :placeholder="form.markup_type === 'percent' ? '20' : '10.00'"
          >
            <template #append>
              {{ form.markup_type === 'percent' ? '%' : t('元') }}
            </template>
          </ElInput>
        </div>

        <h3 class="kit-sub">
          {{ t('手填售价') }}
          <small>{{ t('每用户每年；留空 = 按成本加价') }}</small>
        </h3>
        <div class="me-prices">
          <div class="me-prices-h">
            <span></span><span>{{ t('成本') }}</span>
            <span>{{ t('按规则是') }}</span
            ><span>{{ t('手填售价') }}</span>
          </div>
          <div v-for="k in MAIL_PRICE_KINDS" :key="k.key" class="me-prices-r">
            <span>{{ t(k.text) }}</span>
            <span class="num-cell">¥{{ money(costOf(k.key)) }}</span>
            <span class="num-cell">¥{{ money(autoPrice(k.key)) }}</span>
            <ElInput v-model="form[`price_${k.key}`]" :placeholder="t('留空')">
              <template #prepend>¥</template>
            </ElInput>
          </div>
        </div>
        <p class="me-tip">
          {{
            t(
              '首年价只算新购的第一年；续费价用于续费和新购的第 2 年起；每用户单价用来折算加用户和升级的差价。',
            )
          }}
        </p>

        <h3 class="kit-sub">
          {{ t('用户数范围') }}
          <small>{{ t('0 = 不另外限制，按业务设置和插件声明的来') }}</small>
        </h3>
        <div class="me-row me-row--wrap">
          <label>
            {{ t('最少') }}
            <ElInputNumber
              v-model="form.min_users"
              controls-position="right"
              :min="0"
            />
          </label>
          <label>
            {{ t('最多') }}
            <ElInputNumber
              v-model="form.max_users"
              controls-position="right"
              :min="0"
            />
          </label>
          <span class="me-tip me-tip--inline">
            {{
              t('现在实际是 {v1}–{v2} 个', {
                v1: editing.effective_min_users,
                v2: editing.effective_max_users,
              })
            }}
          </span>
        </div>
      </div>
      <template #footer>
        <ElButton @click="editOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="saveEdit">
          {{ t('保存') }}
        </ElButton>
      </template>
    </KitModal>

    <!-- 同步版本与成本价 -->
    <KitModal v-model="syncOpen" :title="t('同步版本与成本价')" width="520px">
      <div class="me-form">
        <p class="me-tip">
          {{
            t(
              '从服务商取回它声明的版本和成本价。已有的版本只更新成本，手填的售价、展示名不动；新版本默认停售。',
            )
          }}
        </p>
        <div class="me-row me-row--wrap">
          <label>
            {{ t('服务商') }}
            <ElSelect v-model="syncForm.provider" class="me-sel">
              <ElOption
                v-for="p in enabledProviders"
                :key="p.name"
                :label="p.title"
                :value="p.name"
              />
            </ElSelect>
          </label>
          <ElCheckbox v-model="syncForm.enableNew">
            {{ t('新版本直接上架（不勾就先停售，定好价再上架）') }}
          </ElCheckbox>
        </div>
        <div v-if="syncResult" class="me-sync">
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
          <div v-if="syncResult.missing?.length">
            <b>{{
              t('插件已不声明 {v1} 个', { v1: syncResult.missing.length })
            }}</b>
            <span>
              {{ syncResult.missing.join(' ') }}（{{ t('建议下架') }}）
            </span>
          </div>
        </div>
      </div>
      <template #footer>
        <ElButton @click="syncOpen = false">
          {{ syncResult ? t('关闭') : t('取消') }}
        </ElButton>
        <ElButton
          :disabled="!syncForm.provider"
          :loading="syncing"
          type="primary"
          @click="runSync"
        >
          {{ syncResult ? t('再同步一次') : t('开始同步') }}
        </ElButton>
      </template>
    </KitModal>

    <!-- 业务设置 -->
    <KitModal v-model="setOpen" :title="t('企业邮箱业务设置')" width="640px">
      <LoadGateNotice
        :failed="setGate.failed.value"
        :reason="setGate.error.value"
        @retry="loadSettings"
      />
      <div
        v-if="setGate.loading.value"
        v-loading="true"
        class="me-form me-form--loading"
      ></div>
      <div v-if="setGate.ready.value" class="me-form">
        <h3 class="kit-sub">
          {{ t('默认加价规则') }}
          <small>{{ t('没有自己规则的版本都按它算售价') }}</small>
        </h3>
        <div class="me-row">
          <ElRadioGroup v-model="setForm.markup_type">
            <ElRadioButton value="percent">{{ t('按百分比') }}</ElRadioButton>
            <ElRadioButton value="fixed">{{ t('加固定金额') }}</ElRadioButton>
          </ElRadioGroup>
          <ElInput v-model="setForm.markup_value" class="me-num">
            <template #append>
              {{ setForm.markup_type === 'percent' ? '%' : t('元') }}
            </template>
          </ElInput>
        </div>
        <p class="me-tip">
          {{ t('固定金额是在每用户每年的成本上加多少元。') }}
        </p>

        <h3 class="kit-sub">
          {{ t('购买限制') }}
          <small>{{ t('和服务商、版本声明的合起来取更严的') }}</small>
        </h3>
        <div class="me-row me-row--wrap">
          <label>
            {{ t('最少买') }}
            <ElInputNumber
              v-model="setForm.min_users"
              controls-position="right"
              :max="1000"
              :min="1"
            />
            {{ t('个用户') }}
          </label>
          <label>
            {{ t('一个邮箱最多') }}
            <ElInputNumber
              v-model="setForm.max_users"
              controls-position="right"
              :min="1"
            />
            {{ t('个用户') }}
          </label>
          <label>
            {{ t('一次最多买 / 续') }}
            <ElInputNumber
              v-model="setForm.max_years"
              controls-position="right"
              :max="10"
              :min="1"
            />
            {{ t('年') }}
          </label>
        </div>

        <h3 class="kit-sub">{{ t('续费与提醒') }}</h3>
        <div class="me-row me-row--wrap">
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
              class="me-num"
              placeholder="30, 7, 1"
            />
            {{ t('天前') }}
          </label>
          <label>
            {{ t('过期后保留') }}
            <ElInputNumber
              v-model="setForm.grace_days"
              controls-position="right"
              :max="180"
              :min="1"
            />
            {{ t('天') }}
          </label>
        </div>
        <p class="me-tip">
          {{
            t(
              '保留期内客户还能续费，过了保留期邮箱标为已关闭。实际以服务商同步回来的为准。',
            )
          }}
        </p>

        <h3 class="kit-sub">
          {{ t('「开通后不退款」提示') }}
          <small>{{ t('显示在下单页、购物车和邮箱详情里') }}</small>
        </h3>
        <ElInput
          v-model="setForm.no_refund_notice"
          maxlength="300"
          :rows="3"
          show-word-limit
          type="textarea"
        />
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
.me-provs {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.me-prov {
  align-items: center;
}

.me-prov-name {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  font-size: 15px;
  font-weight: 600;
}

.me-prov-desc {
  margin-top: 2px;
}

.me-of {
  margin-left: 6px;
  font-size: 13px;
  font-weight: 400;
  color: var(--k-ink-3, #6a7181);
}

.me-bad {
  color: var(--k-bad, #c62f2f);
}

.me-sel {
  width: 240px;
}

.me-num {
  width: 160px;
}

.me-name {
  width: 220px;
}

.me-title {
  margin-right: 6px;
  font-size: 15px;
  font-weight: 600;
}

.me-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.me-sub.me-bad {
  color: var(--k-bad, #c62f2f);
}

/* 三个价格排成一行等宽的三格，上下行能对齐着看 */
.me-three {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.me-form {
  font-size: 14px;
}

/* 业务设置还在取的时候：留一块地方转圈，取到了才出表单 */
.me-form--loading {
  min-height: 120px;
}

.me-form .kit-sub {
  margin-top: 18px;
}

.me-form .kit-sub:first-child {
  margin-top: 0;
}

.me-row {
  display: flex;
  gap: 12px;
  align-items: center;
}

.me-row + .me-row {
  margin-top: 10px;
}

.me-row--wrap {
  flex-wrap: wrap;
  gap: 10px 24px;
}

.me-row label {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  white-space: nowrap;
}

.me-row :deep(.el-input-number) {
  width: 104px;
}

.me-tip {
  margin-top: 8px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--k-ink-3, #6a7181);
}

.me-tip--inline {
  margin-top: 0;
}

.me-form > .me-tip:first-child {
  margin: 0 0 12px;
}

.me-prices {
  border: 1px solid var(--k-line, hsl(var(--border)));
  border-radius: 8px;
}

.me-prices-h,
.me-prices-r {
  display: grid;
  grid-template-columns: 100px 110px 110px minmax(0, 1fr);
  gap: 12px;
  align-items: center;
  padding: 8px 12px;
}

.me-prices-h {
  font-size: 12px;
  color: var(--k-ink-3, #6a7181);
  background: hsl(var(--muted) / 45%);
  border-radius: 8px 8px 0 0;
}

.me-prices-r {
  border-top: 1px solid var(--k-line-2, #eef0f4);
}

.me-sync {
  padding: 10px 12px;
  margin-top: 14px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
}

.me-sync div {
  display: flex;
  gap: 12px;
  padding: 3px 0;
}

.me-sync b {
  flex: none;
  min-width: 110px;
  font-weight: 600;
}

@media (width <= 640px) {
  .me-provs {
    grid-template-columns: minmax(0, 1fr);
  }

  .me-row {
    flex-wrap: wrap;
  }

  /* 标签连着几个输入框（如「展示名」「最少 [ ] 人」）一行比手机上的弹窗宽：允许折行 */
  .me-row label {
    flex-wrap: wrap;
    white-space: normal;
  }

  .me-prices-h,
  .me-prices-r {
    grid-template-columns: 76px 1fr 1fr;
  }

  .me-prices-h > :last-child {
    display: none;
  }

  .me-prices-r > :last-child {
    grid-column: 1 / -1;
  }
}
</style>

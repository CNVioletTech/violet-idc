<script lang="ts" setup>
import type { Domain, DomainOverview, DomainSuffix } from '#/api/domain';

import { computed, onDeactivated, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  getDomainOverview,
  listDomains,
  listSuffixes,
  setAutoRenew,
} from '#/api/domain';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import NsDialog from './parts/ns-dialog.vue';
import RenewDialog from './parts/renew-dialog.vue';
import {
  batchSummary,
  domainStatus,
  dt,
  dueHint,
  fmtDay,
  manageable,
} from './parts/shared';

import './parts/domain.css';

/**
 * 我的域名。筛选和翻页都由后端做（域名多的客户有几百上千个）；
 * 页签上的数量来自总览接口，「注册中 / 转入中」总览里是合在一起的，这两个页签不标数。
 * 批量操作只作用于当前页勾选的：续费、改 DNS 服务器、开关自动续费。
 */
const TABS: Array<{
  count?: keyof DomainOverview;
  status: string;
  text: string;
}> = [
  { count: 'total', status: '', text: '全部' },
  { count: 'active', status: 'active', text: '正常' },
  { count: 'expiring_30', status: 'expiring', text: '30 天内到期' },
  { count: 'expired', status: 'expired', text: '已过期' },
  { count: 'redemption', status: 'redemption', text: '赎回期' },
  { status: 'pending', text: '注册中' },
  { status: 'transferring', text: '转入中' },
];

// 从总览点「30 天内到期」等进来时地址里带着 ?status=，直接落在那个页签上
const route = useRoute();
const wanted = String(route.query.status ?? '');
const tab = ref(TABS.some((x) => x.status === wanted) ? wanted : '');
const keyword = ref('');
const suffix = ref('');
const autoRenew = ref<'0' | '1' | ''>('');
const overview = ref<DomainOverview | null>(null);
const suffixes = ref<DomainSuffix[]>([]);
const selected = ref<Set<number>>(new Set());
const busy = ref(false);

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<Domain>((p, l) =>
    listDomains(p, l, {
      auto_renew: autoRenew.value,
      keyword: keyword.value.trim(),
      status: tab.value,
      suffix: suffix.value,
    }),
  );

const filtered = computed(
  () =>
    !!tab.value ||
    !!keyword.value.trim() ||
    !!suffix.value ||
    !!autoRenew.value,
);

function refilter() {
  selected.value = new Set();
  reset();
}

function pick(status: string) {
  tab.value = status;
  refilter();
}

async function reload() {
  selected.value = new Set();
  await Promise.all([
    load(),
    getDomainOverview()
      .then((o) => (overview.value = o))
      .catch(() => {}),
  ]);
}

/* ---------- 勾选 ---------- */
const picked = computed(() =>
  rows.value.filter((d) => selected.value.has(d.id)),
);
const allChecked = computed(
  () =>
    rows.value.length > 0 && rows.value.every((d) => selected.value.has(d.id)),
);

function toggle(id: number, on: boolean) {
  const next = new Set(selected.value);
  if (on) next.add(id);
  else next.delete(id);
  selected.value = next;
}

function toggleAll(on: boolean) {
  selected.value = on ? new Set(rows.value.map((d) => d.id)) : new Set();
}

/* ---------- 续费、改 DNS ---------- */
const targets = ref<Domain[]>([]);
const renewOpen = ref(false);
const nsOpen = ref(false);

function openRenew(list: Domain[]) {
  targets.value = list;
  renewOpen.value = true;
}

function openNs(list: Domain[]) {
  targets.value = list;
  nsOpen.value = true;
}

/* ---------- 自动续费 ---------- */
async function switchAuto(list: Domain[], enabled: boolean) {
  const todo = list.filter((d) => manageable(d) && d.auto_renew !== enabled);
  if (todo.length === 0) {
    ElMessage.info(
      list.length === 1
        ? t('这个域名现在的状态不能设置自动续费')
        : enabled
          ? t('选中的域名都已经开着，或者状态不能设置')
          : t('选中的域名都已经关着，或者状态不能设置'),
    );
    return;
  }
  if (todo.length > 1 || enabled) {
    try {
      await ElMessageBox.confirm(
        enabled
          ? t(
              '给 {n} 个域名开自动续费？到期前会自动续 1 年，从余额扣款；余额不够时不会续，会发提醒。',
              { n: todo.length },
            )
          : t('关掉 {n} 个域名的自动续费？关掉后到期要自己续费。', {
              n: todo.length,
            }),
        enabled ? t('开自动续费') : t('关自动续费'),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: enabled ? t('开启') : t('关闭'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  busy.value = true;
  try {
    const results = await setAutoRenew(
      todo.map((d) => d.id),
      enabled,
    );
    const sum = batchSummary(
      results,
      enabled ? t('已开自动续费') : t('已关自动续费'),
    );
    ElMessage[sum.failed > 0 ? 'warning' : 'success'](sum.text);
    await reload();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/**
 * 页签缓存（console/tab-cache.ts）：切回来时悄悄重取当前页和页签上的数量，筛选、页码、勾选都不动。
 * 从总览点「30 天内到期」这类链接进来时地址带着 ?status=：页面已经缓存着的话不会重新打开，
 * 所以看着地址落到那个页签上；地址是别的页签的（这一页正被缓存着）不理。
 */
const { isMine } = useTabPage(() => {
  refresh();
  getDomainOverview()
    .then((o) => (overview.value = o))
    .catch(() => {});
});
watch(
  () => route.query.status,
  (s) => {
    if (!isMine() || s === undefined) return;
    const next = String(s);
    if (next !== tab.value && TABS.some((x) => x.status === next)) pick(next);
  },
);

// 切到别的页签时把弹窗收起来（弹窗挂在页面外面，不关会盖在别的页面上）
onDeactivated(() => {
  renewOpen.value = false;
  nsOpen.value = false;
});

onMounted(() => {
  reload();
  listSuffixes()
    .then((l) => (suffixes.value = l))
    .catch(() => {});
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('域名列表') }}</h1>
      <span class="sc-muted sc-small">{{ t('域名') }}</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="reload">
        {{ t('刷新') }}
      </button>
      <RouterLink class="sc-btn" to="/domain/transfer">{{
        t('域名转入')
      }}</RouterLink>
      <RouterLink class="sc-btn sc-btn--pri" to="/domain/register">
        {{ t('注册域名') }}
      </RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs dl-tabs" role="tablist">
        <button
          v-for="tb in TABS"
          :key="tb.status"
          :aria-selected="tab === tb.status"
          :class="{ on: tab === tb.status }"
          role="tab"
          type="button"
          @click="pick(tb.status)"
        >
          {{ t(tb.text)
          }}<b v-if="tb.count && overview">{{ overview[tb.count] }}</b>
        </button>
      </div>

      <div class="dm-bar">
        <input
          v-model="keyword"
          :aria-label="t('搜索域名')"
          class="dm-search"
          :placeholder="t('按域名搜索，回车确认')"
          @keyup.enter="refilter"
        />
        <select
          v-model="suffix"
          :aria-label="t('按后缀筛选')"
          class="dm-select"
          @change="refilter"
        >
          <option value="">{{ t('全部后缀') }}</option>
          <option v-for="s in suffixes" :key="s.suffix" :value="s.suffix">
            {{ s.suffix }}
          </option>
        </select>
        <select
          v-model="autoRenew"
          :aria-label="t('按自动续费筛选')"
          class="dm-select"
          @change="refilter"
        >
          <option value="">{{ t('自动续费：全部') }}</option>
          <option value="1">{{ t('已开自动续费') }}</option>
          <option value="0">{{ t('没开自动续费') }}</option>
        </select>
        <span class="sp"></span>
        <span v-if="selected.size > 0" class="sc-muted sc-small">
          {{ t('已选 {n} 个', { n: selected.size }) }}
        </span>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0"
          type="button"
          @click="openRenew(picked)"
        >
          {{ t('续费') }}
        </button>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0"
          type="button"
          @click="openNs(picked)"
        >
          {{ t('改 DNS') }}
        </button>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0 || busy"
          type="button"
          @click="switchAuto(picked, true)"
        >
          {{ t('开自动续费') }}
        </button>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0 || busy"
          type="button"
          @click="switchAuto(picked, false)"
        >
          {{ t('关自动续费') }}
        </button>
      </div>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards dl-table">
          <thead>
            <tr>
              <th class="dm-check-col">
                <input
                  :aria-label="t('全选这一页')"
                  :checked="allChecked"
                  type="checkbox"
                  @change="
                    toggleAll(($event.target as HTMLInputElement).checked)
                  "
                />
              </th>
              <th>{{ dt('域名') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('到期时间') }}</th>
              <th>{{ t('自动续费') }}</th>
              <th>{{ t('DNS 服务器') }}</th>
              <th>{{ t('持有人') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="d in rows"
              :key="d.id"
              :class="{ 'is-selected': selected.has(d.id) }"
            >
              <td class="dm-check-col">
                <input
                  :aria-label="t('选择 {name}', { name: d.unicode_name })"
                  :checked="selected.has(d.id)"
                  type="checkbox"
                  @change="
                    toggle(d.id, ($event.target as HTMLInputElement).checked)
                  "
                />
              </td>
              <td class="c-main">
                <RouterLink class="dm-name" :to="`/domain/list/${d.id}`">
                  {{ d.unicode_name }}
                </RouterLink>
                <div class="sc-muted sc-small">
                  <template v-if="d.registered_at">
                    {{
                      d.source === 'transfer'
                        ? t('转入于 {date}', { date: fmtDay(d.registered_at) })
                        : t('注册于 {date}', { date: fmtDay(d.registered_at) })
                    }}
                  </template>
                  <template v-else>
                    {{ d.source === 'transfer' ? t('转入') : dt('注册') }}
                  </template>
                </div>
              </td>
              <td class="c-state">
                <span
                  class="sc-tag"
                  :class="`sc-tag--${domainStatus(d.status).kind}`"
                >
                  {{ t(domainStatus(d.status).text) }}
                </span>
              </td>
              <td :data-label="t('到期时间')">
                <span>{{ fmtDay(d.expires_at) || '—' }}</span>
                <div v-if="dueHint(d)">
                  <span class="sc-hint" :class="`sc-hint--${dueHint(d)!.kind}`">
                    {{ dueHint(d)!.text }}
                  </span>
                </div>
              </td>
              <td :data-label="t('自动续费')">
                <button
                  :aria-label="t('{name} 的自动续费', { name: d.unicode_name })"
                  :aria-pressed="d.auto_renew"
                  class="sc-switch"
                  :class="{ on: d.auto_renew }"
                  :disabled="busy || !manageable(d)"
                  type="button"
                  @click="switchAuto([d], !d.auto_renew)"
                ></button>
              </td>
              <td :data-label="t('DNS 服务器')">
                <template v-if="d.dns_mode === 'custom'">
                  <span class="sc-mono">{{ d.name_servers?.[0] }}</span>
                  <div
                    v-if="(d.name_servers?.length ?? 0) > 1"
                    class="sc-muted sc-small"
                  >
                    {{ t('等 {n} 个', { n: d.name_servers.length }) }}
                  </div>
                </template>
                <span v-else class="sc-muted">{{ t('注册商默认') }}</span>
              </td>
              <td :data-label="t('持有人')">
                <span>{{ d.contact_owner || '—' }}</span>
              </td>
              <td class="c-ops">
                <div class="pg-acts">
                  <RouterLink
                    v-if="d.status === 'redemption'"
                    class="sc-link"
                    :to="`/domain/list/${d.id}`"
                  >
                    {{ t('赎回') }}
                  </RouterLink>
                  <button
                    v-else
                    class="sc-link"
                    :disabled="!manageable(d) || !d.renew_price"
                    type="button"
                    @click="openRenew([d])"
                  >
                    {{ t('续费') }}
                  </button>
                  <button
                    class="sc-link"
                    :disabled="
                      !manageable(d) || d.busy_actions?.includes('nameservers')
                    "
                    type="button"
                    @click="openNs([d])"
                  >
                    {{ t('改 DNS') }}
                  </button>
                  <RouterLink class="sc-link" :to="`/domain/list/${d.id}`">
                    {{ t('管理') }}
                  </RouterLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <template v-if="!filtered">
          <img alt="" :src="iconUrl('icons-product-4')" />
          <p>{{ t('还没有域名') }}</p>
          <p class="sc-small">
            {{
              t('注册或转入的域名会出现在这里，可以续费、改 DNS、设置解析。')
            }}
          </p>
          <RouterLink class="sc-btn sc-btn--pri" to="/domain/register">
            {{ t('注册域名') }}
          </RouterLink>
        </template>
        <template v-else>{{ t('这个筛选下没有域名。') }}</template>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <RenewDialog v-model="renewOpen" :domains="targets" />
    <NsDialog v-model="nsOpen" :domains="targets" @done="reload" />
  </div>
</template>

<style scoped>
.dl-tabs button b {
  margin-left: 4px;
  font-weight: 400;
}

.dl-table {
  min-width: 980px;
}

@media (width <= 640px) {
  /* 卡片里：勾选框在左上角，域名往右让一点；开关不被拉成一整行宽 */
  .dl-table td.dm-check-col {
    position: absolute;
    top: 14px;
    left: 16px;
    width: auto;
    padding: 0;
  }

  .dl-table td.c-main {
    padding-left: 28px;
  }

  /* 「DNS 服务器」五个字加空格，小标题列放宽一点不折行 */
  .dl-table {
    --sc-cards-label: 6.5em;
  }

  .dl-table td .sc-switch {
    justify-self: start;
  }

  .dl-bar-n {
    flex-basis: 100%;
  }
}
</style>

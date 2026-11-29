<script lang="ts" setup>
import type { Domain, DomainOverview, DomainSuffix } from '#/api/domain';

import { computed, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  getDomainOverview,
  listDomains,
  listSuffixes,
  setAutoRenew,
} from '#/api/domain';
import { iconUrl } from '#/console/lines';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import NsDialog from './parts/ns-dialog.vue';
import RenewDialog from './parts/renew-dialog.vue';
import {
  batchSummary,
  domainStatus,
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
const wanted = String(useRoute().query.status ?? '');
const tab = ref(TABS.some((t) => t.status === wanted) ? wanted : '');
const keyword = ref('');
const suffix = ref('');
const autoRenew = ref<'0' | '1' | ''>('');
const overview = ref<DomainOverview | null>(null);
const suffixes = ref<DomainSuffix[]>([]);
const selected = ref<Set<number>>(new Set());
const busy = ref(false);

const { limit, load, loading, page, reset, rows, total } = usePaged<Domain>(
  (p, l) =>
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
        ? '这个域名现在的状态不能设置自动续费'
        : `选中的域名都已经${enabled ? '开' : '关'}着，或者状态不能设置`,
    );
    return;
  }
  if (todo.length > 1 || enabled) {
    try {
      await ElMessageBox.confirm(
        enabled
          ? `给 ${todo.length} 个域名开自动续费？到期前会自动续 1 年，从余额扣款；余额不够时不会续，会发提醒。`
          : `关掉 ${todo.length} 个域名的自动续费？关掉后到期要自己续费。`,
        enabled ? '开自动续费' : '关自动续费',
        {
          cancelButtonText: '取消',
          confirmButtonText: enabled ? '开启' : '关闭',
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
      enabled ? '已开自动续费' : '已关自动续费',
    );
    ElMessage[sum.failed > 0 ? 'warning' : 'success'](sum.text);
    await reload();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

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
      <h1>域名列表</h1>
      <span class="sc-muted sc-small">域名</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="reload">刷新</button>
      <RouterLink class="sc-btn" to="/domain/transfer">域名转入</RouterLink>
      <RouterLink class="sc-btn sc-btn--pri" to="/domain/register">
        注册域名
      </RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs dl-tabs" role="tablist">
        <button
          v-for="t in TABS"
          :key="t.status"
          :aria-selected="tab === t.status"
          :class="{ on: tab === t.status }"
          role="tab"
          type="button"
          @click="pick(t.status)"
        >
          {{ t.text }}<b v-if="t.count && overview">{{ overview[t.count] }}</b>
        </button>
      </div>

      <div class="dm-bar">
        <input
          v-model="keyword"
          aria-label="搜索域名"
          class="dm-search"
          placeholder="按域名搜索，回车确认"
          @keyup.enter="refilter"
        />
        <select
          v-model="suffix"
          aria-label="按后缀筛选"
          class="dm-select"
          @change="refilter"
        >
          <option value="">全部后缀</option>
          <option v-for="s in suffixes" :key="s.suffix" :value="s.suffix">
            {{ s.suffix }}
          </option>
        </select>
        <select
          v-model="autoRenew"
          aria-label="按自动续费筛选"
          class="dm-select"
          @change="refilter"
        >
          <option value="">自动续费：全部</option>
          <option value="1">已开自动续费</option>
          <option value="0">没开自动续费</option>
        </select>
        <span class="sp"></span>
        <span v-if="selected.size > 0" class="sc-muted sc-small">
          已选 {{ selected.size }} 个
        </span>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0"
          type="button"
          @click="openRenew(picked)"
        >
          续费
        </button>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0"
          type="button"
          @click="openNs(picked)"
        >
          改 DNS
        </button>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0 || busy"
          type="button"
          @click="switchAuto(picked, true)"
        >
          开自动续费
        </button>
        <button
          class="sc-btn sc-btn--sm"
          :disabled="selected.size === 0 || busy"
          type="button"
          @click="switchAuto(picked, false)"
        >
          关自动续费
        </button>
      </div>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table dl-table">
          <thead>
            <tr>
              <th class="dm-check-col">
                <input
                  aria-label="全选这一页"
                  :checked="allChecked"
                  type="checkbox"
                  @change="
                    toggleAll(($event.target as HTMLInputElement).checked)
                  "
                />
              </th>
              <th>域名</th>
              <th>状态</th>
              <th>到期时间</th>
              <th>自动续费</th>
              <th>DNS 服务器</th>
              <th>持有人</th>
              <th class="is-right">操作</th>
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
                  :aria-label="`选择 ${d.unicode_name}`"
                  :checked="selected.has(d.id)"
                  type="checkbox"
                  @change="
                    toggle(d.id, ($event.target as HTMLInputElement).checked)
                  "
                />
              </td>
              <td>
                <RouterLink class="dm-name" :to="`/domain/list/${d.id}`">
                  {{ d.unicode_name }}
                </RouterLink>
                <div class="sc-muted sc-small">
                  {{ d.source === 'transfer' ? '转入' : '注册'
                  }}<template v-if="d.registered_at"
                    >于 {{ fmtDay(d.registered_at) }}</template
                  >
                </div>
              </td>
              <td>
                <span
                  class="sc-tag"
                  :class="`sc-tag--${domainStatus(d.status).kind}`"
                >
                  {{ domainStatus(d.status).text }}
                </span>
              </td>
              <td>
                {{ fmtDay(d.expires_at) || '—' }}
                <div v-if="dueHint(d)">
                  <span class="sc-hint" :class="`sc-hint--${dueHint(d)!.kind}`">
                    {{ dueHint(d)!.text }}
                  </span>
                </div>
              </td>
              <td>
                <button
                  :aria-label="`${d.unicode_name} 的自动续费`"
                  :aria-pressed="d.auto_renew"
                  class="sc-switch"
                  :class="{ on: d.auto_renew }"
                  :disabled="busy || !manageable(d)"
                  type="button"
                  @click="switchAuto([d], !d.auto_renew)"
                ></button>
              </td>
              <td>
                <template v-if="d.dns_mode === 'custom'">
                  <span class="sc-mono">{{ d.name_servers?.[0] }}</span>
                  <div
                    v-if="(d.name_servers?.length ?? 0) > 1"
                    class="sc-muted sc-small"
                  >
                    等 {{ d.name_servers.length }} 个
                  </div>
                </template>
                <span v-else class="sc-muted">注册商默认</span>
              </td>
              <td>{{ d.contact_owner || '—' }}</td>
              <td>
                <div class="pg-acts">
                  <RouterLink
                    v-if="d.status === 'redemption'"
                    class="sc-link"
                    :to="`/domain/list/${d.id}`"
                  >
                    赎回
                  </RouterLink>
                  <button
                    v-else
                    class="sc-link"
                    :disabled="!manageable(d) || !d.renew_price"
                    type="button"
                    @click="openRenew([d])"
                  >
                    续费
                  </button>
                  <button
                    class="sc-link"
                    :disabled="
                      !manageable(d) || d.busy_actions?.includes('nameservers')
                    "
                    type="button"
                    @click="openNs([d])"
                  >
                    改 DNS
                  </button>
                  <RouterLink class="sc-link" :to="`/domain/list/${d.id}`">
                    管理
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
          <p>还没有域名</p>
          <p class="sc-small">
            注册或转入的域名会出现在这里，可以续费、改 DNS、设置解析。
          </p>
          <RouterLink class="sc-btn sc-btn--pri" to="/domain/register">
            注册域名
          </RouterLink>
        </template>
        <template v-else>这个筛选下没有域名。</template>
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
</style>

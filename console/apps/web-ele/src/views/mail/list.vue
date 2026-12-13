<script lang="ts" setup>
import type { Mailbox, MailOverview } from '#/api/mail';

import { computed, onDeactivated, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  getMailLine,
  getMailOverview,
  listMailboxes,
  setMailAutoRenew,
} from '#/api/mail';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { batchSummary, fmtDay } from '#/views/domain/parts/shared';

import BindDialog from './parts/bind-dialog.vue';
import RenewDialog from './parts/renew-dialog.vue';
import {
  boxName,
  changing,
  mailDueHint,
  mailStatus,
  renewable,
} from './parts/shared';

import '#/views/domain/parts/domain.css';
import './parts/mail.css';

/**
 * 我的企业邮箱。筛选和翻页都由后端做；页签上的数量来自总览接口。
 * 待绑定域名的排在最前（后端排的）：已经付了款，绑定域名后才开通。
 * 批量操作只作用于当前页勾选的：续费、开关自动续费。
 */
const TABS: Array<{
  count?: keyof MailOverview;
  status: string;
  text: string;
}> = [
  { count: 'total', status: '', text: '全部' },
  { count: 'pending_domain', status: 'pending_domain', text: '待绑定域名' },
  { count: 'active', status: 'active', text: '正常' },
  { count: 'expiring_30', status: 'expiring', text: '30 天内到期' },
  { count: 'expired', status: 'expired', text: '已过期' },
  { count: 'opening', status: 'opening', text: '开通中' },
  { status: 'closed', text: '已关闭' },
];

// 从总览点「待绑定域名」等进来时地址里带着 ?status=，直接落在那个页签上
const route = useRoute();
const router = useRouter();
const wanted = String(route.query.status ?? '');
const tab = ref(TABS.some((x) => x.status === wanted) ? wanted : '');
const keyword = ref('');
const autoRenew = ref<'0' | '1' | ''>('');
const overview = ref<MailOverview | null>(null);
const notice = ref('');
const selected = ref<Set<number>>(new Set());
const busy = ref(false);

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<Mailbox>((p, l) =>
    listMailboxes(p, l, {
      auto_renew: autoRenew.value,
      keyword: keyword.value.trim(),
      status: tab.value,
    }),
  );

const filtered = computed(
  () => !!tab.value || !!keyword.value.trim() || !!autoRenew.value,
);

function refilter() {
  selected.value = new Set();
  reset();
}

function pick(status: string) {
  tab.value = status;
  // 地址上带着 ?status=（从总览点进来的）：自己换了页签就把它去掉，
  // 不然从页签栏切回来时又会按地址落回那个页签
  if (route.query.status && isMine()) router.replace({ path: route.path });
  refilter();
}

async function reload() {
  selected.value = new Set();
  await Promise.all([
    load(),
    getMailOverview()
      .then((o) => (overview.value = o))
      .catch(() => {}),
  ]);
}

/* ---------- 勾选 ---------- */
const picked = computed(() =>
  rows.value.filter((m) => selected.value.has(m.id)),
);
const allChecked = computed(
  () =>
    rows.value.length > 0 && rows.value.every((m) => selected.value.has(m.id)),
);

function toggle(id: number, on: boolean) {
  const next = new Set(selected.value);
  if (on) next.add(id);
  else next.delete(id);
  selected.value = next;
}

function toggleAll(on: boolean) {
  selected.value = on ? new Set(rows.value.map((m) => m.id)) : new Set();
}

/* ---------- 续费、绑定域名 ---------- */
const targets = ref<Mailbox[]>([]);
const renewOpen = ref(false);
function openRenew(list: Mailbox[]) {
  targets.value = list;
  renewOpen.value = true;
}

const bindOpen = ref(false);
const bindTarget = ref<Mailbox | null>(null);
function openBind(m: Mailbox) {
  bindTarget.value = m;
  bindOpen.value = true;
}

/* ---------- 自动续费 ---------- */
async function switchAuto(list: Mailbox[], enabled: boolean) {
  const todo = list.filter((m) => renewable(m) && m.auto_renew !== enabled);
  if (todo.length === 0) {
    ElMessage.info(
      list.length === 1
        ? t('这个邮箱现在的状态不能设置自动续费')
        : enabled
          ? t('选中的邮箱都已经开着，或者状态不能设置')
          : t('选中的邮箱都已经关着，或者状态不能设置'),
    );
    return;
  }
  if (todo.length > 1 || enabled) {
    try {
      await ElMessageBox.confirm(
        enabled
          ? t(
              '给 {n} 个邮箱开自动续费？到期前会自动续 1 年，从余额扣款；余额不够时不会续，会发提醒。',
              { n: todo.length },
            )
          : t('关掉 {n} 个邮箱的自动续费？关掉后到期要自己续费。', {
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
    const results = await setMailAutoRenew(
      todo.map((m) => m.id),
      enabled,
    );
    const sum = batchSummary(
      results.map((r) => ({
        ...r,
        name: r.domain || t('邮箱 #{id}', { id: r.id }),
      })),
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

/*
 * 页签缓存（console/tab-cache.ts）：切回来时悄悄重取当前页和页签上的数量，筛选、页码、勾选都不动。
 * 例外：是从总览的「待绑定域名 / 30 天内到期」这类链接进来的（地址上带着和现在不一样的 ?status=），按链接落到那个页签。
 */
const { isMine } = useTabPage(() => {
  const want = String(route.query.status ?? '');
  if (want && want !== tab.value && TABS.some((x) => x.status === want)) {
    // 等于重新进了一次列表：上次留下的搜索词、自动续费筛选不带过来，不然会把要看的那几个筛没了
    tab.value = want;
    keyword.value = '';
    autoRenew.value = '';
    refilter();
  } else {
    refresh();
  }
  getMailOverview()
    .then((o) => (overview.value = o))
    .catch(() => {});
});
// 被缓存到后台时把弹窗收起来，免得盖在别的页面上
onDeactivated(() => {
  renewOpen.value = false;
  bindOpen.value = false;
});

onMounted(() => {
  reload();
  getMailLine().then((l) => (notice.value = l.notice?.text ?? ''));
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('邮箱列表') }}</h1>
      <span class="sc-muted sc-small">{{ t('企业邮箱') }}</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="reload">
        {{ t('刷新') }}
      </button>
      <RouterLink class="sc-btn sc-btn--pri" to="/mail/buy">
        {{ t('购买邮箱') }}
      </RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs ml-tabs" role="tablist">
        <button
          v-for="row in TABS"
          :key="row.status"
          :aria-selected="tab === row.status"
          :class="{ on: tab === row.status }"
          role="tab"
          type="button"
          @click="pick(row.status)"
        >
          {{ t(row.text)
          }}<b v-if="row.count && overview">{{ overview[row.count] }}</b>
        </button>
      </div>

      <div class="dm-bar">
        <input
          v-model="keyword"
          :aria-label="t('搜索邮箱')"
          class="dm-search"
          :placeholder="t('按域名或版本名搜索，回车确认')"
          @keyup.enter="refilter"
        />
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
        <table class="sc-table sc-cards ml-table">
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
              <th>{{ t('邮箱域名') }}</th>
              <th>{{ t('版本 / 用户数') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('到期时间') }}</th>
              <th>{{ t('自动续费') }}</th>
              <th>{{ t('管理员账号') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="m in rows"
              :key="m.id"
              :class="{ 'is-selected': selected.has(m.id) }"
            >
              <td class="dm-check-col">
                <input
                  :aria-label="t('选择 {name}', { name: boxName(m) })"
                  :checked="selected.has(m.id)"
                  type="checkbox"
                  @change="
                    toggle(m.id, ($event.target as HTMLInputElement).checked)
                  "
                />
              </td>
              <td class="c-main">
                <RouterLink
                  class="dm-name"
                  :class="{ 'ml-nodomain': !m.domain }"
                  :to="`/mail/list/${m.id}`"
                >
                  {{ boxName(m) }}
                </RouterLink>
                <div class="sc-muted sc-small">
                  <template v-if="m.status === 'pending_domain'">
                    {{
                      t('{day} 购买，绑定域名后开通', {
                        day: fmtDay(m.created_at),
                      })
                    }}
                  </template>
                  <template v-else-if="m.opened_at">
                    {{ t('{day} 开通', { day: fmtDay(m.opened_at) }) }}
                  </template>
                  <template v-else>{{
                    t('{day} 购买', { day: fmtDay(m.created_at) })
                  }}</template>
                </div>
              </td>
              <td :data-label="t('版本 / 用户数')">
                {{ m.edition_title }}
                <div class="sc-muted sc-small">
                  {{ t('{n} 用户', { n: m.users }) }}
                </div>
              </td>
              <td class="c-state">
                <span
                  class="sc-tag"
                  :class="`sc-tag--${mailStatus(m.status).kind}`"
                >
                  {{ t(mailStatus(m.status).text) }}
                </span>
              </td>
              <td :data-label="t('到期时间')">
                <template v-if="m.expires_at">
                  {{ fmtDay(m.expires_at) }}
                  <div v-if="mailDueHint(m)">
                    <span
                      class="sc-hint"
                      :class="`sc-hint--${mailDueHint(m)!.kind}`"
                    >
                      {{ mailDueHint(m)!.text }}
                    </span>
                  </div>
                </template>
                <span v-else class="sc-muted">
                  {{ t('开通后算 {n} 年', { n: m.years }) }}
                </span>
              </td>
              <td :data-label="t('自动续费')">
                <button
                  :aria-label="t('{name} 的自动续费', { name: boxName(m) })"
                  :aria-pressed="m.auto_renew"
                  class="sc-switch"
                  :class="{ on: m.auto_renew }"
                  :disabled="busy || !renewable(m)"
                  type="button"
                  @click="switchAuto([m], !m.auto_renew)"
                ></button>
              </td>
              <td :data-label="t('管理员账号')">
                <span v-if="m.admin_account" class="sc-mono">
                  {{ m.admin_account }}
                </span>
                <span v-else class="sc-muted">—</span>
              </td>
              <td class="c-ops">
                <div class="pg-acts">
                  <button
                    v-if="m.status === 'pending_domain'"
                    class="sc-link"
                    type="button"
                    @click="openBind(m)"
                  >
                    {{ t('绑定域名') }}
                  </button>
                  <template v-else>
                    <a
                      v-if="m.webmail_url && m.status === 'active'"
                      class="sc-link"
                      :href="m.webmail_url"
                      rel="noopener noreferrer"
                      target="_blank"
                    >
                      {{ t('mail:登录邮箱') }}
                    </a>
                    <button
                      class="sc-link"
                      :disabled="!renewable(m) || !m.renew_price || changing(m)"
                      type="button"
                      @click="openRenew([m])"
                    >
                      {{ t('续费') }}
                    </button>
                  </template>
                  <RouterLink class="sc-link" :to="`/mail/list/${m.id}`">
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
          <img alt="" :src="iconUrl('icons-product-mail')" />
          <p>{{ t('还没有企业邮箱') }}</p>
          <p class="sc-small">
            {{
              t('买了的邮箱会出现在这里，可以登录、续费、加用户、绑定域名。')
            }}
          </p>
          <RouterLink class="sc-btn sc-btn--pri" to="/mail/buy">
            {{ t('购买邮箱') }}
          </RouterLink>
        </template>
        <template v-else>{{ t('这个筛选下没有邮箱。') }}</template>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <RenewDialog v-model="renewOpen" :boxes="targets" :notice="notice" />
    <BindDialog
      v-if="bindTarget"
      v-model="bindOpen"
      :box="bindTarget"
      :notice="notice"
      @done="reload"
    />
  </div>
</template>

<style scoped>
.ml-tabs button b {
  margin-left: 4px;
  font-weight: 400;
}

.ml-table {
  min-width: 980px;
}

/* 还没绑定域名的：名字位置写的是说明，不加粗成域名的样子 */
.ml-nodomain {
  font-weight: 400;
  color: var(--sc-warn);
}

@media (width <= 640px) {
  /* 卡片：勾选框放左上角，名字让出位置；开关靠左不拉宽 */
  .ml-table td.dm-check-col {
    position: absolute;
    top: 14px;
    left: 16px;
    width: auto;
    padding: 0;
  }

  .ml-table td.c-main {
    padding-left: 28px;
  }

  .ml-table td .sc-switch {
    place-self: center start;
  }

  /* 「版本 / 用户数」五个字放不下，小标题列放宽一点 */
  .ml-table {
    --sc-cards-label: 6.5em;
  }
}
</style>

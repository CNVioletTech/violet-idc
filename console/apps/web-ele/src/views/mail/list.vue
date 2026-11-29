<script lang="ts" setup>
import type { Mailbox, MailOverview } from '#/api/mail';

import { computed, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  getMailLine,
  getMailOverview,
  listMailboxes,
  setMailAutoRenew,
} from '#/api/mail';
import { iconUrl } from '#/console/lines';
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
const wanted = String(useRoute().query.status ?? '');
const tab = ref(TABS.some((t) => t.status === wanted) ? wanted : '');
const keyword = ref('');
const autoRenew = ref<'0' | '1' | ''>('');
const overview = ref<MailOverview | null>(null);
const notice = ref('');
const selected = ref<Set<number>>(new Set());
const busy = ref(false);

const { limit, load, loading, page, reset, rows, total } = usePaged<Mailbox>(
  (p, l) =>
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
        ? '这个邮箱现在的状态不能设置自动续费'
        : `选中的邮箱都已经${enabled ? '开' : '关'}着，或者状态不能设置`,
    );
    return;
  }
  if (todo.length > 1 || enabled) {
    try {
      await ElMessageBox.confirm(
        enabled
          ? `给 ${todo.length} 个邮箱开自动续费？到期前会自动续 1 年，从余额扣款；余额不够时不会续，会发提醒。`
          : `关掉 ${todo.length} 个邮箱的自动续费？关掉后到期要自己续费。`,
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
    const results = await setMailAutoRenew(
      todo.map((m) => m.id),
      enabled,
    );
    const sum = batchSummary(
      results.map((r) => ({ ...r, name: r.domain || `邮箱 #${r.id}` })),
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
  getMailLine().then((l) => (notice.value = l.notice?.text ?? ''));
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>邮箱列表</h1>
      <span class="sc-muted sc-small">企业邮箱</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="reload">刷新</button>
      <RouterLink class="sc-btn sc-btn--pri" to="/mail/buy">
        购买邮箱
      </RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs ml-tabs" role="tablist">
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
          aria-label="搜索邮箱"
          class="dm-search"
          placeholder="按域名或版本名搜索，回车确认"
          @keyup.enter="refilter"
        />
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
        <table class="sc-table ml-table">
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
              <th>邮箱域名</th>
              <th>版本 / 用户数</th>
              <th>状态</th>
              <th>到期时间</th>
              <th>自动续费</th>
              <th>管理员账号</th>
              <th class="is-right">操作</th>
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
                  :aria-label="`选择 ${boxName(m)}`"
                  :checked="selected.has(m.id)"
                  type="checkbox"
                  @change="
                    toggle(m.id, ($event.target as HTMLInputElement).checked)
                  "
                />
              </td>
              <td>
                <RouterLink
                  class="dm-name"
                  :class="{ 'ml-nodomain': !m.domain }"
                  :to="`/mail/list/${m.id}`"
                >
                  {{ boxName(m) }}
                </RouterLink>
                <div class="sc-muted sc-small">
                  <template v-if="m.status === 'pending_domain'">
                    {{ fmtDay(m.created_at) }} 购买，绑定域名后开通
                  </template>
                  <template v-else-if="m.opened_at">
                    {{ fmtDay(m.opened_at) }} 开通
                  </template>
                  <template v-else>{{ fmtDay(m.created_at) }} 购买</template>
                </div>
              </td>
              <td>
                {{ m.edition_title }}
                <div class="sc-muted sc-small">{{ m.users }} 用户</div>
              </td>
              <td>
                <span
                  class="sc-tag"
                  :class="`sc-tag--${mailStatus(m.status).kind}`"
                >
                  {{ mailStatus(m.status).text }}
                </span>
              </td>
              <td>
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
                <span v-else class="sc-muted"> 开通后算 {{ m.years }} 年 </span>
              </td>
              <td>
                <button
                  :aria-label="`${boxName(m)} 的自动续费`"
                  :aria-pressed="m.auto_renew"
                  class="sc-switch"
                  :class="{ on: m.auto_renew }"
                  :disabled="busy || !renewable(m)"
                  type="button"
                  @click="switchAuto([m], !m.auto_renew)"
                ></button>
              </td>
              <td>
                <span v-if="m.admin_account" class="sc-mono">
                  {{ m.admin_account }}
                </span>
                <span v-else class="sc-muted">—</span>
              </td>
              <td>
                <div class="pg-acts">
                  <button
                    v-if="m.status === 'pending_domain'"
                    class="sc-link"
                    type="button"
                    @click="openBind(m)"
                  >
                    绑定域名
                  </button>
                  <template v-else>
                    <a
                      v-if="m.webmail_url && m.status === 'active'"
                      class="sc-link"
                      :href="m.webmail_url"
                      rel="noopener noreferrer"
                      target="_blank"
                    >
                      登录邮箱
                    </a>
                    <button
                      class="sc-link"
                      :disabled="!renewable(m) || !m.renew_price || changing(m)"
                      type="button"
                      @click="openRenew([m])"
                    >
                      续费
                    </button>
                  </template>
                  <RouterLink class="sc-link" :to="`/mail/list/${m.id}`">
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
          <img alt="" :src="iconUrl('icons-product-mail')" />
          <p>还没有企业邮箱</p>
          <p class="sc-small">
            买了的邮箱会出现在这里，可以登录、续费、加用户、绑定域名。
          </p>
          <RouterLink class="sc-btn sc-btn--pri" to="/mail/buy">
            购买邮箱
          </RouterLink>
        </template>
        <template v-else>这个筛选下没有邮箱。</template>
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
  color: #b4540a;
}
</style>

<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type {
  AdminMailbox,
  AdminMailTask,
  MailProvider,
} from '#/api/mail-admin';

import { onMounted, reactive, ref } from 'vue';

import {
  ElButton,
  ElInput,
  ElMessage,
  ElOption,
  ElSelect,
  ElSpace,
  ElTag,
} from 'element-plus';

import {
  art,
  KitCard,
  KitDrawer,
  KitPage,
  KitProTable,
  KitStatusTabs,
  t,
} from '#/admin/kit';
import {
  listAdminMailboxes,
  listAdminMailTasks,
  listMailProviders,
  syncAdminMailbox,
} from '#/api/mail-admin';

import {
  money,
  shortDay,
  shortTime,
  tabsOf,
  taskStatus,
} from '../domain/shared';
import {
  boxName,
  MAIL_STATUS,
  mailAction,
  mailFailText,
  mailStatus,
} from './shared';

/**
 * 全部邮箱：所有客户的企业邮箱。按状态、服务商、客户筛。
 * 这里不替客户改东西，只看状态和从服务商同步一次（到期时间、用户数、登录地址）；
 * 点邮箱看详情和它的上游任务。平台不保存邮箱密码，这里也看不到。
 */
defineOptions({ name: 'AdminMailMailboxes' });

const tableRef = ref<InstanceType<typeof KitProTable>>();
const providers = ref<MailProvider[]>([]);
const where = reactive({
  auto_renew: '',
  keyword: '',
  provider: '',
  status: '',
  tenant_id: '',
});

const columns: Columns = [
  { label: t('邮箱域名'), minWidth: 190, slot: 'name' },
  { label: t('客户'), minWidth: 150, slot: 'tenant' },
  { label: t('版本 / 用户数'), minWidth: 130, slot: 'edition' },
  { label: t('状态'), slot: 'status', width: 110 },
  { label: t('到期时间'), minWidth: 130, slot: 'expires' },
  { align: 'center', label: t('自动续费'), slot: 'auto', width: 90 },
  { label: t('服务商'), minWidth: 170, prop: 'provider_title' },
  { align: 'right', label: t('操作'), slot: 'action', width: 120 },
];

const datasource: DatasourceFunction = ({ limit, page }) =>
  listAdminMailboxes({ ...where, limit, page });

const reload = () => tableRef.value?.reload({ page: 1 });

function reset() {
  Object.assign(where, {
    auto_renew: '',
    keyword: '',
    provider: '',
    tenant_id: '',
  });
  reload();
}

/** 到期那一格的补充：已过期几天 / 还有几天 */
function dueText(m: AdminMailbox) {
  if (m.days_left === null || m.days_left === undefined) return '';
  if (m.days_left < 0) return t('已过期 {v1} 天', { v1: -m.days_left });
  if (m.days_left <= 30) return t('还有 {v1} 天', { v1: m.days_left });
  return '';
}

/** 待绑定、开通中的还没有上游的邮箱，同步不了 */
const cantSync = (m: AdminMailbox) =>
  m.status === 'pending_domain' || m.status === 'opening';

const syncing = ref(0);
async function sync(row: AdminMailbox) {
  syncing.value = row.id;
  try {
    const next = await syncAdminMailbox(row.id);
    Object.assign(row, next);
    if (current.value?.id === row.id) current.value = { ...row };
    ElMessage.success(t('已从服务商同步'));
  } catch (error: any) {
    ElMessage.error(error?.message || t('同步失败'));
  } finally {
    syncing.value = 0;
  }
}

/* ---------- 详情 ---------- */
const open = ref(false);
const current = ref<AdminMailbox | null>(null);
const tasks = ref<AdminMailTask[]>([]);
const tasksLoading = ref(false);

async function show(row: AdminMailbox) {
  current.value = row;
  open.value = true;
  tasks.value = [];
  tasksLoading.value = true;
  try {
    const d = await listAdminMailTasks({
      limit: 20,
      mailbox_id: row.id,
      page: 1,
    });
    tasks.value = d.list;
  } catch {
    tasks.value = [];
  } finally {
    tasksLoading.value = false;
  }
}

onMounted(() => {
  listMailProviders()
    .then((l) => (providers.value = l))
    .catch(() => {});
});
</script>

<template>
  <KitPage>
    <KitCard :body-style="{ padding: 0 }">
      <KitProTable
        ref="tableRef"
        :columns="columns"
        :datasource="datasource"
        row-key="id"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.status"
            empty-value=""
            :numeric="false"
            :options="{ expiring: t('30 天内到期'), ...tabsOf(MAIL_STATUS) }"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="mm-kw"
              clearable
              :placeholder="t('搜索域名 / 版本名')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="mm-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.provider"
              class="mm-sel"
              clearable
              :placeholder="t('全部服务商')"
              @change="reload"
            >
              <ElOption
                v-for="p in providers"
                :key="p.name"
                :label="p.title"
                :value="p.name"
              />
            </ElSelect>
            <ElSelect
              v-model="where.auto_renew"
              class="mm-auto"
              clearable
              :placeholder="t('自动续费')"
              @change="reload"
            >
              <ElOption :label="t('已开自动续费')" value="1" />
              <ElOption :label="t('没开自动续费')" value="0" />
            </ElSelect>
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
            <ElButton @click="reset">{{ t('重置') }}</ElButton>
          </ElSpace>
        </template>

        <template #name="{ row }">
          <button class="mm-name" type="button" @click="show(row)">
            {{ boxName(row) }}
          </button>
          <div
            v-if="row.unicode_domain && row.unicode_domain !== row.domain"
            class="mm-sub"
          >
            {{ row.domain }}
          </div>
          <div v-else class="mm-sub">
            {{
              row.opened_at
                ? t('{v1} 开通', { v1: shortDay(row.opened_at) })
                : t('{v1} 购买', { v1: shortDay(row.created_at) })
            }}
          </div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="mm-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
          <div class="mm-sub">ID {{ row.tenant_id }}</div>
        </template>
        <template #edition="{ row }">
          {{ row.edition_title }}
          <div class="mm-sub">{{ t('{v1} 用户', { v1: row.users }) }}</div>
        </template>
        <template #status="{ row }">
          <ElTag size="small" :type="mailStatus(row.status).type">
            {{ t(mailStatus(row.status).text) }}
          </ElTag>
        </template>
        <template #expires="{ row }">
          {{ shortDay(row.expires_at) || '—' }}
          <div
            v-if="dueText(row)"
            class="mm-sub"
            :class="{
              'mm-bad': row.days_left < 0,
              'mm-warn': row.days_left >= 0,
            }"
          >
            {{ dueText(row) }}
          </div>
          <div v-else-if="!row.expires_at" class="mm-sub">
            {{ t('开通后算 {v1} 年', { v1: row.years }) }}
          </div>
        </template>
        <template #auto="{ row }">
          <ElTag
            :effect="row.auto_renew ? 'light' : 'plain'"
            size="small"
            :type="row.auto_renew ? 'success' : 'info'"
          >
            {{ row.auto_renew ? t('已开') : t('没开') }}
          </ElTag>
        </template>
        <template #action="{ row }">
          <ElButton link type="primary" @click="show(row)">
            {{ t('详情') }}
          </ElButton>
          <ElButton
            :disabled="cantSync(row)"
            link
            :loading="syncing === row.id"
            type="primary"
            @click="sync(row)"
          >
            {{ t('同步') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <KitDrawer v-model="open" size="620px" :title="t('邮箱详情')">
      <template v-if="current">
        <div class="kit-hero mm-hero">
          <img alt="" :src="art('icons-product-mail')" />
          <div class="kit-hero__main">
            <h1>
              {{ boxName(current) }}
              <ElTag size="small" :type="mailStatus(current.status).type">
                {{ t(mailStatus(current.status).text) }}
              </ElTag>
            </h1>
            <div class="kit-hero__meta">
              <span>{{ current.tenant_name || `#${current.tenant_id}` }}</span>
              <span>{{ current.edition_title }}</span>
              <span>{{ t('{v1} 用户', { v1: current.users }) }}</span>
            </div>
          </div>
          <div class="kit-hero__ops">
            <ElButton
              :disabled="cantSync(current)"
              :loading="syncing === current.id"
              @click="sync(current)"
            >
              {{ t('从服务商同步') }}
            </ElButton>
          </div>
        </div>

        <p v-if="current.fail_reason" class="mm-reason">
          {{ current.fail_reason }}
        </p>

        <div class="kit-kvs">
          <div class="kit-kv">
            <span>{{ t('到期时间') }}</span>
            <span>{{ shortTime(current.expires_at) || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('开通时间') }}</span>
            <span>{{ shortTime(current.opened_at) || t('还没开通') }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('购买时间') }}</span>
            <span>{{ shortTime(current.created_at) || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('购买年限') }}</span>
            <span>{{ t('{v1} 年', { v1: current.years }) }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('自动续费') }}</span>
            <span>{{ current.auto_renew ? t('已开') : t('没开') }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('续费价') }}</span>
            <span>
              {{
                current.renew_price
                  ? `¥${money(current.renew_price)}${t(' / 年')}`
                  : '—'
              }}
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('管理员账号') }}</span>
            <span>{{ current.admin_account || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('管理员密码') }}</span>
            <span>
              {{ current.password_set ? t('客户设置过') : t('客户还没设置') }}
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('服务商') }}</span>
            <span>{{ current.provider_title || current.provider }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('上游邮箱编号') }}</span>
            <span>{{ current.upstream_id || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('服务商状态') }}</span>
            <span>{{ current.upstream_status || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('上次同步') }}</span>
            <span>{{
              shortTime(current.last_synced_at) || t('没同步过')
            }}</span>
          </div>
        </div>
        <div v-if="current.webmail_url" class="mm-url">
          <span>{{ t('网页邮箱') }}</span>
          <code>{{ current.webmail_url }}</code>
        </div>

        <h3 class="kit-sub mm-h3">
          {{ t('上游任务') }}
          <small>{{ t('最近 20 条') }}</small>
        </h3>
        <div v-loading="tasksLoading" class="mm-tasks">
          <div v-for="k in tasks" :key="k.id" class="mm-task">
            <span>
              <b>{{ mailAction(k.action, k.action_label) }}</b>
              <span class="mm-sub">
                {{ k.task_no }} · {{ shortTime(k.created_at) }}
              </span>
              <span v-if="k.fail_code || k.last_error" class="mm-sub mm-bad">
                {{ mailFailText(k.fail_code) }} {{ k.last_error }}
              </span>
            </span>
            <ElTag size="small" :type="taskStatus(k.status).type">
              {{ t(taskStatus(k.status).text) }}
            </ElTag>
          </div>
          <p v-if="!tasksLoading && tasks.length === 0" class="mm-sub mm-none">
            {{ t('这个邮箱还没有上游任务') }}
          </p>
        </div>
        <RouterLink
          v-if="current.domain"
          class="mm-link mm-more"
          :to="{ path: '/mail/orders', query: { keyword: current.domain } }"
        >
          {{ t('到「订单与上游任务」里看') }}
        </RouterLink>
      </template>
    </KitDrawer>
  </KitPage>
</template>

<style scoped>
.mm-kw {
  width: 200px;
}

.mm-id {
  width: 110px;
}

.mm-sel {
  width: 220px;
}

.mm-auto {
  width: 150px;
}

.mm-name {
  padding: 0;
  font-weight: 600;
  color: var(--el-color-primary);
  text-align: left;
  word-break: break-all;
  cursor: pointer;
  background: none;
  border: 0;
}

.mm-link {
  color: var(--el-color-primary);
}

.mm-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.mm-bad {
  color: var(--k-bad, #c62f2f);
}

.mm-warn {
  color: var(--k-warn, #b4540a);
}

.mm-hero {
  margin-bottom: 4px;
}

.mm-hero h1 {
  font-size: 18px;
  word-break: break-all;
}

.mm-reason {
  padding: 8px 12px;
  margin: 8px 0;
  font-size: 13px;
  color: #8a3f06;
  background: var(--k-warn-soft, #fdf1e3);
  border-radius: 6px;
}

.mm-url {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: baseline;
  padding: 6px 16px;
  font-size: 13px;
}

.mm-url span {
  color: var(--k-ink-3, #6a7181);
}

.mm-url code {
  padding: 1px 8px;
  font-size: 12px;
  word-break: break-all;
  background: hsl(var(--muted) / 60%);
  border-radius: 4px;
}

.mm-h3 {
  margin: 18px 0 6px;
}

.mm-tasks {
  min-height: 60px;
}

.mm-task {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 0;
  border-top: 1px solid var(--k-line-2, #eef0f4);
}

.mm-task > span:first-child {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.mm-task b {
  font-weight: 600;
}

.mm-none {
  padding: 16px 0;
}

.mm-more {
  display: inline-block;
  margin-top: 10px;
  font-size: 13px;
}
</style>

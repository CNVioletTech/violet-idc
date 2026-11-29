<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { AdminDomain, AdminTask, Registrar } from '#/api/domain-admin';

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
  listAdminDomains,
  listAdminTasks,
  listRegistrars,
  syncAdminDomain,
} from '#/api/domain-admin';

import {
  actionText,
  DOMAIN_STATUS,
  domainStatus,
  failText,
  money,
  shortDay,
  shortTime,
  tabsOf,
  taskStatus,
} from './shared';

/**
 * 全部域名：所有客户的域名。按状态、注册商、客户、到期时间筛。
 * 这里不替客户改东西，只看状态和从注册商同步一次（到期时间、DNS、锁、赎回期）；
 * 点域名看详情和它的上游任务。
 */
defineOptions({ name: 'AdminDomainDomains' });

const tableRef = ref<InstanceType<typeof KitProTable>>();
const registrars = ref<Registrar[]>([]);
const where = reactive({
  auto_renew: '',
  keyword: '',
  registrar: '',
  status: '',
  tenant_id: '',
});

// 上次同步时间在详情里看，列表里不占一列（列太多会出横向滚动条）
const columns: Columns = [
  { label: t('域名'), minWidth: 190, slot: 'name' },
  { label: t('客户'), minWidth: 150, slot: 'tenant' },
  { label: t('状态'), slot: 'status', width: 96 },
  { label: t('到期时间'), minWidth: 130, slot: 'expires' },
  { align: 'center', label: t('自动续费'), slot: 'auto', width: 90 },
  { label: t('注册商'), minWidth: 170, prop: 'registrar_title' },
  { label: t('持有人'), minWidth: 140, prop: 'contact_owner' },
  { align: 'right', label: t('操作'), slot: 'action', width: 120 },
];

const datasource: DatasourceFunction = ({ limit, page }) =>
  listAdminDomains({ ...where, limit, page });

const reload = () => tableRef.value?.reload({ page: 1 });

function reset() {
  Object.assign(where, {
    auto_renew: '',
    keyword: '',
    registrar: '',
    tenant_id: '',
  });
  reload();
}

/** 到期那一格的补充：已过期几天 / 还有几天 */
function dueText(d: AdminDomain) {
  if (d.days_left === null || d.days_left === undefined) return '';
  if (d.days_left < 0) return t('已过期 {v1} 天', { v1: -d.days_left });
  if (d.days_left <= 30) return t('还有 {v1} 天', { v1: d.days_left });
  return '';
}

const syncing = ref(0);
async function sync(row: AdminDomain) {
  syncing.value = row.id;
  try {
    const next = await syncAdminDomain(row.id);
    Object.assign(row, next);
    if (current.value?.id === row.id) current.value = { ...row };
    ElMessage.success(t('已从注册商同步'));
  } catch (error: any) {
    ElMessage.error(error?.message || t('同步失败'));
  } finally {
    syncing.value = 0;
  }
}

/* ---------- 详情 ---------- */
const open = ref(false);
const current = ref<AdminDomain | null>(null);
const tasks = ref<AdminTask[]>([]);
const tasksLoading = ref(false);

async function show(row: AdminDomain) {
  current.value = row;
  open.value = true;
  tasks.value = [];
  tasksLoading.value = true;
  try {
    const d = await listAdminTasks({ domain_id: row.id, limit: 20, page: 1 });
    tasks.value = d.list;
  } catch {
    tasks.value = [];
  } finally {
    tasksLoading.value = false;
  }
}

onMounted(() => {
  listRegistrars()
    .then((l) => (registrars.value = l))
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
            :options="{ expiring: t('30 天内到期'), ...tabsOf(DOMAIN_STATUS) }"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="dd-kw"
              clearable
              :placeholder="t('搜索域名')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="dd-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.registrar"
              class="dd-sel"
              clearable
              :placeholder="t('全部注册商')"
              @change="reload"
            >
              <ElOption
                v-for="r in registrars"
                :key="r.name"
                :label="r.title"
                :value="r.name"
              />
            </ElSelect>
            <ElSelect
              v-model="where.auto_renew"
              class="dd-auto"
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
          <button class="dd-name" type="button" @click="show(row)">
            {{ row.unicode_name }}
          </button>
          <div v-if="row.unicode_name !== row.name" class="dd-sub">
            {{ row.name }}
          </div>
          <div v-else class="dd-sub">
            {{ row.source === 'transfer' ? t('转入') : t('新注册') }}
            {{ shortDay(row.registered_at) }}
          </div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="dd-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
          <div class="dd-sub">ID {{ row.tenant_id }}</div>
        </template>
        <template #status="{ row }">
          <ElTag size="small" :type="domainStatus(row.status).type">
            {{ t(domainStatus(row.status).text) }}
          </ElTag>
        </template>
        <template #expires="{ row }">
          {{ shortDay(row.expires_at) || '—' }}
          <div
            v-if="dueText(row)"
            class="dd-sub"
            :class="{
              'dd-bad': row.days_left < 0,
              'dd-warn': row.days_left >= 0,
            }"
          >
            {{ dueText(row) }}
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
            :disabled="
              row.status === 'pending' || row.status === 'transferring'
            "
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

    <KitDrawer v-model="open" size="620px" :title="t('域名详情')">
      <template v-if="current">
        <div class="kit-hero dd-hero">
          <img alt="" :src="art('icons-domain')" />
          <div class="kit-hero__main">
            <h1>
              {{ current.unicode_name }}
              <ElTag size="small" :type="domainStatus(current.status).type">
                {{ t(domainStatus(current.status).text) }}
              </ElTag>
            </h1>
            <div class="kit-hero__meta">
              <span>{{ current.tenant_name || `#${current.tenant_id}` }}</span>
              <span>{{ current.registrar_title || current.registrar }}</span>
            </div>
          </div>
          <div class="kit-hero__ops">
            <ElButton
              :disabled="
                current.status === 'pending' ||
                current.status === 'transferring'
              "
              :loading="syncing === current.id"
              @click="sync(current)"
            >
              {{ t('从注册商同步') }}
            </ElButton>
          </div>
        </div>

        <div class="kit-kvs">
          <div class="kit-kv">
            <span>{{ t('到期时间') }}</span>
            <span>{{ shortTime(current.expires_at) || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('注册时间') }}</span>
            <span>{{ shortTime(current.registered_at) || '—' }}</span>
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
            <span>{{ t('持有人') }}</span>
            <span>{{ current.contact_owner || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('来源') }}</span>
            <span>
              {{ current.source === 'transfer' ? t('转入') : t('新注册') }}
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('注册商锁') }}</span>
            <span>{{ current.locked ? t('已锁定') : t('未锁定') }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('注册商状态') }}</span>
            <span>{{ current.upstream_status || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('上次同步') }}</span>
            <span>{{
              shortTime(current.last_synced_at) || t('没同步过')
            }}</span>
          </div>
          <div class="kit-kv">
            <span>DNS</span>
            <span>
              {{
                current.dns_mode === 'custom' ? t('自定义') : t('注册商默认')
              }}
            </span>
          </div>
        </div>
        <div class="dd-ns">
          <code v-for="n in current.name_servers" :key="n">{{ n }}</code>
        </div>

        <h3 class="kit-sub dd-h3">
          {{ t('上游任务') }}
          <small>{{ t('最近 20 条') }}</small>
        </h3>
        <div v-loading="tasksLoading" class="dd-tasks">
          <div v-for="k in tasks" :key="k.id" class="dd-task">
            <span>
              <b>{{ k.action_label || actionText(k.action) }}</b>
              <span class="dd-sub">
                {{ k.task_no }} · {{ shortTime(k.created_at) }}
              </span>
              <span v-if="k.fail_code || k.last_error" class="dd-sub dd-bad">
                {{ failText(k.fail_code) }} {{ k.last_error }}
              </span>
            </span>
            <ElTag size="small" :type="taskStatus(k.status).type">
              {{ t(taskStatus(k.status).text) }}
            </ElTag>
          </div>
          <p v-if="!tasksLoading && tasks.length === 0" class="dd-sub dd-none">
            {{ t('这个域名还没有上游任务') }}
          </p>
        </div>
        <RouterLink
          class="dd-link dd-more"
          :to="{ path: '/domain/orders', query: { keyword: current.name } }"
        >
          {{ t('到「订单与上游任务」里看') }}
        </RouterLink>
      </template>
    </KitDrawer>
  </KitPage>
</template>

<style scoped>
.dd-kw {
  width: 200px;
}

.dd-id {
  width: 110px;
}

.dd-sel {
  width: 200px;
}

.dd-auto {
  width: 150px;
}

.dd-name {
  padding: 0;
  font-weight: 600;
  color: var(--el-color-primary);
  text-align: left;
  word-break: break-all;
  cursor: pointer;
  background: none;
  border: 0;
}

.dd-link {
  color: var(--el-color-primary);
}

.dd-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.dd-bad {
  color: var(--k-bad, #c62f2f);
}

.dd-warn {
  color: var(--k-warn, #b4540a);
}

.dd-hero {
  margin-bottom: 4px;
}

.dd-hero h1 {
  font-size: 18px;
  word-break: break-all;
}

.dd-ns {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 0 16px 6px;
}

.dd-ns code {
  padding: 1px 8px;
  font-size: 12px;
  background: hsl(var(--muted) / 60%);
  border-radius: 4px;
}

.dd-h3 {
  margin: 18px 0 6px;
}

.dd-tasks {
  min-height: 60px;
}

.dd-task {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 0;
  border-top: 1px solid var(--k-line-2, #eef0f4);
}

.dd-task > span:first-child {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.dd-task b {
  font-weight: 600;
}

.dd-none {
  padding: 16px 0;
}

.dd-more {
  display: inline-block;
  margin-top: 10px;
  font-size: 13px;
}
</style>

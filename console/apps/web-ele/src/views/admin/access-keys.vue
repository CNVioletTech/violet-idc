<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { AdminAccessKey, AdminKeyLog } from '#/api/admin-platform';

import { computed, onMounted, reactive, ref } from 'vue';

import {
  ElButton,
  ElDialog,
  ElDrawer,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElMessage,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSpace,
  ElTag,
} from 'element-plus';

import {
  art,
  hasPermission,
  KitCard,
  KitPage,
  KitProTable,
  KitStatusTabs,
  t,
} from '#/admin/kit';
import {
  adminDisableAccessKey,
  adminEnableAccessKey,
  getAccessKeySettings,
  listAdminAccessKeyLogs,
  listAdminAccessKeys,
  saveAccessKeySettings,
} from '#/api/admin-platform';

/**
 * 访问密钥管理：全部客户的访问密钥，平台可以停用和恢复。
 * 密钥是客户自己建的（控制台「账号中心 › 访问密钥」），平台这边看不到也改不了 Secret；
 * 这一页用来在密钥泄露、被滥用时当场停掉。平台停用的密钥客户不能自行启用。
 * 代理商中心建的供货密钥也列在这里（来源是「代理商供货」）。
 */
defineOptions({ name: 'AdminAccessKeys' });

const STATUS = { 1: '启用', 2: '停用' };
const SCOPE_TEXT: Record<string, string> = {
  manage: '管理资源',
  read: '只读',
  trade: '交易权限',
};
const LOG_ACTION: Record<string, string> = {
  admin_disable: '平台停用',
  admin_enable: '平台恢复',
  create: '创建',
  delete: '删除',
  disable: '停用',
  enable: '启用',
  reset_secret: '重置 Secret',
  update: '修改',
};

const tableRef = ref<InstanceType<typeof KitProTable>>();
const where = reactive<{ keyword: string; source: string; status?: number }>({
  keyword: '',
  source: '',
  status: undefined,
});

const columns = computed<Columns>(() => [
  { label: t('密钥'), minWidth: 250, slot: 'key' },
  { label: t('客户'), minWidth: 150, slot: 'tenant' },
  { label: t('权限范围'), minWidth: 170, slot: 'scopes' },
  { label: t('来源 IP'), minWidth: 150, slot: 'ips' },
  { label: t('状态'), slot: 'status', width: 120 },
  { label: t('最后使用 / 创建'), slot: 'used', width: 180 },
  {
    align: 'right',
    fixed: 'right',
    label: t('操作'),
    slot: 'action',
    width: 130,
  },
]);

const datasource: DatasourceFunction = async ({ limit, page }) => {
  try {
    return await listAdminAccessKeys(page, limit, where);
  } catch {
    return { count: 0, list: [] };
  }
};
const reload = () => tableRef.value?.reload?.({ page: 1 });
const refresh = () => tableRef.value?.reload?.();

/* ---------- 停用 / 恢复 ---------- */
const canToggle = (row: AdminAccessKey) =>
  hasPermission(
    row.status === 1
      ? 'admin:access-keys::disable:post'
      : 'admin:access-keys::enable:post',
  );

async function toggle(row: AdminAccessKey) {
  const off = row.status === 1;
  try {
    await ElMessageBox.confirm(
      off
        ? t(
            '停用后用这把密钥的程序会立刻调用失败，客户不能自己重新启用，只能由平台恢复。',
          )
        : t('恢复后这把密钥可以继续调用。'),
      off
        ? t('停用 {v1}', { v1: row.key_id })
        : t('恢复 {v1}', { v1: row.key_id }),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: off ? t('按钮:停用') : t('恢复'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await (off ? adminDisableAccessKey(row.id) : adminEnableAccessKey(row.id));
    ElMessage.success(off ? t('已停用') : t('已恢复'));
    refresh();
  } catch {
    /* 已提示 */
  }
}

/* ---------- 操作记录 ---------- */
const logOpen = ref(false);
const logKey = ref<AdminAccessKey | null>(null);
const logs = ref<AdminKeyLog[]>([]);
const logTotal = ref(0);
const logLoading = ref(false);
const LOG_LIMIT = 50;

async function openLogs(row: AdminAccessKey | null) {
  logKey.value = row;
  logOpen.value = true;
  logLoading.value = true;
  try {
    const d = await listAdminAccessKeyLogs(
      1,
      LOG_LIMIT,
      row ? { key_id: row.id } : {},
    );
    logs.value = d.list;
    logTotal.value = d.count;
  } catch {
    logs.value = [];
    logTotal.value = 0;
  } finally {
    logLoading.value = false;
  }
}

function logDetail(l: AdminKeyLog) {
  const d = l.detail ?? {};
  const parts: string[] = [];
  if (typeof d.remark === 'string') parts.push(`${t('备注')} ${d.remark}`);
  if (Array.isArray(d.scopes))
    parts.push(
      d.scopes.map((s) => t(SCOPE_TEXT[String(s)] ?? String(s))).join(' / '),
    );
  if (Array.isArray(d.ip_whitelist))
    parts.push(
      d.ip_whitelist.length > 0 ? d.ip_whitelist.join(', ') : t('来源 IP 不限'),
    );
  return parts.join('；');
}

/* ---------- 设置：数量上限、下游控制台域名 ---------- */
const limit = ref(0);
/** undefined = 后端版本旧，没有这一项，不显示 */
const consoleUrl = ref<string>();
const setOpen = ref(false);
const setSaving = ref(false);
const draft = reactive({ consoleUrl: '', limit: 20 });

function openSettings() {
  draft.limit = limit.value || 20;
  draft.consoleUrl = consoleUrl.value ?? '';
  setOpen.value = true;
}

async function saveSettings() {
  setSaving.value = true;
  try {
    const saved = await saveAccessKeySettings({
      max_per_tenant: draft.limit,
      ...(consoleUrl.value === undefined
        ? {}
        : { downstream_console_url: draft.consoleUrl.trim() }),
    });
    limit.value = saved.max_per_tenant;
    consoleUrl.value = saved.downstream_console_url;
    setOpen.value = false;
    ElMessage.success(t('已保存'));
  } catch {
    /* 已提示 */
  } finally {
    setSaving.value = false;
  }
}

onMounted(async () => {
  if (!hasPermission('admin:access-keys:settings:get')) return;
  try {
    const s = await getAccessKeySettings();
    limit.value = s.max_per_tenant;
    consoleUrl.value = s.downstream_console_url;
  } catch {
    /* 取不到就不显示上限 */
  }
});
</script>

<template>
  <KitPage flex-table>
    <template #actions>
      <span v-if="limit > 0" class="ak-limit">
        {{ t('每个客户最多 {v1} 把', { v1: limit }) }}
      </span>
      <ElButton
        v-if="limit > 0"
        v-permission="'admin:access-keys:settings:put'"
        @click="openSettings"
      >
        {{ t('密钥与控制台设置') }}
      </ElButton>
      <ElButton
        v-permission="'admin:access-keys:logs:get'"
        @click="openLogs(null)"
      >
        {{ t('全部操作记录') }}
      </ElButton>
    </template>

    <KitCard :body-style="{ paddingTop: '8px' }" flex-table>
      <KitProTable
        ref="tableRef"
        cache-key="AdminAccessKeysTable"
        :columns="columns"
        :datasource="datasource"
        row-key="id"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.status"
            :options="STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElSelect
              v-model="where.source"
              clearable
              :placeholder="t('全部来源')"
              style="width: 150px"
              @change="reload"
            >
              <ElOption :label="t('客户自建')" value="console" />
              <ElOption :label="t('代理商供货')" value="reseller" />
            </ElSelect>
            <ElInput
              v-model="where.keyword"
              clearable
              :placeholder="t('Key ID / 备注 / 客户名称')"
              style="width: 240px"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
          </ElSpace>
        </template>

        <template #key="{ row }: { row: AdminAccessKey }">
          <div class="sc-mono ak-id ak-nowrap">{{ row.key_id }}</div>
          <div class="ak-sub">
            {{ row.remark || t('没有备注') }}
            <ElTag
              disable-transitions
              v-if="row.source === 'reseller'"
              effect="plain"
              size="small"
              type="warning"
            >
              {{ t('代理商供货') }}
            </ElTag>
          </div>
        </template>
        <template #tenant="{ row }: { row: AdminAccessKey }">
          <!-- 代理商供货的密钥不属于任何客户：后端不返回 tenant_id，不能拼出 #undefined 的链接。
               「代理商供货」已经标在 Key ID 下面，这里只写「—」 -->
          <RouterLink
            v-if="Number(row.tenant_id) > 0"
            class="ak-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
          <span v-else class="ak-sub">—</span>
          <div class="ak-sub">
            {{ t('创建人') }} {{ row.created_by?.name || '—' }}
          </div>
        </template>
        <template #scopes="{ row }: { row: AdminAccessKey }">
          <div class="ak-scopes">
            <ElTag
              disable-transitions
              v-for="s in row.scopes"
              :key="s"
              effect="plain"
              size="small"
              :type="s === 'trade' ? 'warning' : 'primary'"
            >
              {{ t(SCOPE_TEXT[s] ?? s) }}
            </ElTag>
          </div>
        </template>
        <template #ips="{ row }: { row: AdminAccessKey }">
          <template v-if="row.ip_whitelist?.length">
            <span class="sc-mono">{{ row.ip_whitelist[0] }}</span>
            <span
              v-if="row.ip_whitelist.length > 1"
              class="ak-sub"
              :title="row.ip_whitelist.join('\n')"
            >
              {{ t('等 {v1} 条', { v1: row.ip_whitelist.length }) }}
            </span>
          </template>
          <span v-else class="ak-sub">{{ t('不限') }}</span>
        </template>
        <template #status="{ row }: { row: AdminAccessKey }">
          <ElTag
            disable-transitions
            size="small"
            :type="row.status === 1 ? 'success' : 'info'"
          >
            {{ row.status === 1 ? t('启用') : t('停用') }}
          </ElTag>
          <div v-if="row.status !== 1 && row.disabled_by" class="ak-sub">
            {{
              row.disabled_by === 'admin' ? t('平台停用') : t('客户自己停用')
            }}
          </div>
        </template>
        <template #used="{ row }: { row: AdminAccessKey }">
          <span v-if="row.last_used_at" class="ak-nowrap">
            {{ row.last_used_at }}
          </span>
          <span v-else class="ak-sub">{{ t('从未使用') }}</span>
          <div class="ak-sub ak-nowrap">
            {{ t('创建于 {v1}', { v1: row.created_at }) }}
          </div>
        </template>
        <template #action="{ row }: { row: AdminAccessKey }">
          <ElButton
            v-if="canToggle(row)"
            link
            :type="row.status === 1 ? 'danger' : 'primary'"
            @click="toggle(row)"
          >
            {{ row.status === 1 ? t('按钮:停用') : t('恢复') }}
          </ElButton>
          <ElButton
            v-if="hasPermission('admin:access-keys:logs:get')"
            link
            type="primary"
            @click="openLogs(row)"
          >
            {{ t('记录') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <ElDrawer
      v-model="logOpen"
      append-to-body
      size="min(640px, 94vw)"
      :title="
        logKey
          ? t('{v1} 的操作记录', { v1: logKey.key_id })
          : t('访问密钥操作记录')
      "
    >
      <div v-loading="logLoading" class="ak-logs">
        <ul v-if="logs.length > 0">
          <li v-for="l in logs" :key="l.id">
            <time>{{ l.created_at }}</time>
            <div>
              <b>{{ t(LOG_ACTION[l.action] ?? l.action) }}</b>
              <span v-if="!logKey" class="sc-mono">{{ l.target_label }}</span>
              <p v-if="logDetail(l)">{{ logDetail(l) }}</p>
              <p>
                {{
                  l.actor_type === 'admin'
                    ? t('平台管理员 {v1}', { v1: l.actor_name })
                    : l.actor_name
                }}
                <template v-if="l.ip"> · {{ l.ip }}</template>
              </p>
            </div>
          </li>
        </ul>
        <div v-else-if="!logLoading" class="kit-empty">
          <img alt="" :src="art('icons-promo-6')" />
          <p>{{ t('还没有操作记录') }}</p>
        </div>
        <p v-if="logTotal > logs.length" class="ak-sub ak-more">
          {{
            t('只显示最近 {v1} 条，共 {v2} 条', {
              v1: logs.length,
              v2: logTotal,
            })
          }}
        </p>
      </div>
    </ElDrawer>

    <ElDialog
      v-model="setOpen"
      append-to-body
      :title="t('密钥与控制台设置')"
      width="480px"
    >
      <ElForm label-position="top" @submit.prevent>
        <ElFormItem :label="t('每个客户最多几把密钥')">
          <ElInputNumber v-model="draft.limit" :max="1000" :min="1" />
          <p class="ak-sub ak-tip">
            {{
              t(
                '代理商供货密钥也算在内。调小不会删掉已有的密钥，只是超出的客户不能再建新的。同一个值也在「系统配置」里。',
              )
            }}
          </p>
        </ElFormItem>
        <ElFormItem
          v-if="consoleUrl !== undefined"
          :label="t('下游控制台域名')"
        >
          <ElInput
            v-model="draft.consoleUrl"
            clearable
            maxlength="200"
            placeholder="https://vnc.example.com"
          />
          <p class="ak-sub ak-tip">
            {{
              t(
                '仅用于下游客户打开控制台，不影响本站。请先将域名解析到本站并配好 HTTPS 证书，不填则使用本站域名。',
              )
            }}
          </p>
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="setOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="setSaving" type="primary" @click="saveSettings">
          {{ t('保存') }}
        </ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.ak-limit {
  margin-right: 4px;
  font-size: 13px;
  color: #6a7181;
}

.ak-id {
  font-weight: 600;
}

.ak-nowrap {
  white-space: nowrap;
}

.ak-scopes {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.ak-sub {
  font-size: 12px;
  color: #6a7181;
}

.ak-link {
  color: hsl(var(--primary));
}

.ak-tip {
  margin-top: 10px;
  line-height: 1.7;
}

.ak-logs {
  min-height: 160px;
}

.ak-logs li {
  display: grid;
  grid-template-columns: 150px minmax(0, 1fr);
  gap: 12px;
  padding: 10px 0;
  font-size: 13px;
  border-bottom: 1px solid #eef0f4;
}

.ak-logs time {
  color: #6a7181;
  white-space: nowrap;
}

.ak-logs b {
  margin-right: 8px;
  font-weight: 600;
}

.ak-logs p {
  margin-top: 2px;
  font-size: 12px;
  color: #6a7181;
  overflow-wrap: anywhere;
}

.ak-more {
  padding-top: 10px;
  text-align: center;
}

@media (width <= 640px) {
  .ak-logs li {
    grid-template-columns: minmax(0, 1fr);
    gap: 2px;
  }
}
</style>

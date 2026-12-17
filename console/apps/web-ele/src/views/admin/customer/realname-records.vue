<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { InfoRow } from '#/admin/realname-records';
import type { SetRealNameStatusResult } from '#/api/admin-realname';
import type {
  RealNameRecord,
  RealNameVerification,
} from '#/api/admin-realname-records';

import { computed, reactive, ref } from 'vue';

import {
  ElAlert,
  ElButton,
  ElDialog,
  ElDrawer,
  ElInput,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSpace,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import {
  realNameVerifySourceText,
  realNameVerifyStatusTag,
  realNameVerifyStatusText,
  tenantTypeText,
} from '#/adm/api/smart/enums.generated';
import {
  hasPermission,
  KitCard,
  KitMessage,
  KitPage,
  KitProTable,
  KitStatusTabs,
  t,
} from '#/admin/kit';
import {
  infoBrief,
  infoRows,
  recordQuery,
  statusTabs,
  totalOf,
} from '#/admin/realname-records';
import { realNameStatusTag, realNameStatusText } from '#/admin/realname-status';
import {
  PERM_REALNAME_STATUS_LOGS,
  PERM_SET_REALNAME_STATUS,
} from '#/api/admin-realname';
import {
  getTenantFullMaterial,
  getVerificationFullCert,
  listRealNameRecords,
  listTenantVerifications,
  PERM_REALNAME_FULL_CERT,
  PERM_REALNAME_FULL_MATERIAL,
  PERM_REALNAME_VERIFICATIONS,
} from '#/api/admin-realname-records';

import RealnameStatusDialog from './parts/realname-status-dialog.vue';
import RealnameStatusLogs from './parts/realname-status-logs.vue';

/**
 * 「实名认证 › 全部记录」（2.6.0.0 需求表 #12 第 3 条）：所有客户的实名状态一屏看全——
 * 按状态、关键词、类型筛；每行能看信息（提交的材料、核验记录、手工设置的变更记录）、能设置状态。
 * 接口见 smart 仓库 docs/realname-frontend-api.md。
 *
 * 列表和材料里的证件号都是打码的。完整证件号照旧要单独授权，而且只在管理员明确点了、确认了以后才取一次：
 * 后端每取一次写一条审计日志，绝不放进自动加载。
 * 设置状态复用「设置实名状态」弹窗（必须填原因，记操作日志）。
 */
defineOptions({ name: 'AdminRealnameRecords' });

const can = {
  fullCert: hasPermission(PERM_REALNAME_FULL_CERT),
  fullMaterial: hasPermission(PERM_REALNAME_FULL_MATERIAL),
  logs: hasPermission(PERM_REALNAME_STATUS_LOGS),
  set: hasPermission(PERM_SET_REALNAME_STATUS),
  /** 进得了租户详情：客户名做成链接 */
  tenant: hasPermission('admin:tenants:get'),
  verifications: hasPermission(PERM_REALNAME_VERIFICATIONS),
};

/** 核验结果标签的颜色（对照表里是普通字符串，收成标签组件认的那几种） */
const verifyTag = (
  status: number,
): 'danger' | 'info' | 'success' | 'warning' => {
  const type = realNameVerifyStatusTag(status);
  return type === 'success' || type === 'warning' || type === 'danger'
    ? type
    : 'info';
};

const tableRef = ref<InstanceType<typeof KitProTable>>();
const where = reactive<{
  keyword: string;
  status?: number;
  tenant_type?: number;
}>({ keyword: '', status: undefined, tenant_type: undefined });

/** 各状态的人数（接口随列表一起回，不受状态筛选影响） */
const counts = ref<Record<string, number>>();
const tabs = computed(() =>
  statusTabs(counts.value, (s) => t(realNameStatusText(s))),
);
const allText = computed(() => {
  const n = totalOf(counts.value);
  return n === undefined ? t('全部') : `${t('全部')} (${n})`;
});

const columns = computed<Columns>(() => [
  { label: t('客户'), minWidth: 170, slot: 'tenant' },
  { align: 'center', label: t('类型'), slot: 'type', width: 80 },
  { label: t('联系方式'), minWidth: 170, slot: 'contact' },
  { align: 'center', label: t('实名状态'), slot: 'status', width: 130 },
  { label: t('实名信息'), minWidth: 190, slot: 'info' },
  { label: t('最近核验'), minWidth: 150, slot: 'latest' },
  { label: t('最近手工设置'), minWidth: 210, slot: 'change' },
  { label: t('更新时间'), prop: 'updated_at', width: 180 },
  {
    align: 'right',
    fixed: 'right',
    label: t('操作'),
    slot: 'action',
    width: can.set ? 150 : 80,
  },
]);

/** 「查看」抽屉里是哪位客户（列表里的那一行） */
const detailOpen = ref(false);
const detail = ref<null | RealNameRecord>(null);

const datasource: DatasourceFunction = async ({ limit, page }) => {
  try {
    const d = await listRealNameRecords(recordQuery(where, page, limit));
    counts.value = d.status_counts;
    const list = d.list ?? [];
    // 抽屉开着时（刚设完状态）：换成刚取回来的那一行
    const open = detail.value;
    if (open) {
      const fresh = list.find((r) => r.tenant_id === open.tenant_id);
      if (fresh) detail.value = fresh;
    }
    return { count: d.count ?? 0, list };
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
    return { count: 0, list: [] };
  }
};
const reload = () => tableRef.value?.reload?.({ page: 1 });
const refresh = () => tableRef.value?.reload?.();
function reset() {
  where.keyword = '';
  where.status = undefined;
  where.tenant_type = undefined;
  reload();
}

/* ---------- 看信息 ---------- */
const material = computed<InfoRow[]>(() => [
  ...infoRows(detail.value?.real_name_info),
  ...infoRows(detail.value?.extra),
]);
const verifications = ref<RealNameVerification[]>([]);
const verLoading = ref(false);
const verFailed = ref('');
/** 每设一次状态加一：抽屉里的变更记录跟着重新取 */
const logSeq = ref(0);

/** 同时发出的几次取数只认最后一次（连着点开两位客户） */
let verTicket = 0;
async function loadVerifications(tenantId: number) {
  const mine = ++verTicket;
  verifications.value = [];
  verFailed.value = '';
  if (!can.verifications) return;
  verLoading.value = true;
  try {
    const list = await listTenantVerifications(tenantId);
    if (mine === verTicket) verifications.value = list;
  } catch (error: any) {
    if (mine === verTicket) verFailed.value = error?.message || t('加载失败');
  } finally {
    if (mine === verTicket) verLoading.value = false;
  }
}

function openDetail(row: RealNameRecord) {
  detail.value = row;
  detailOpen.value = true;
  loadVerifications(row.tenant_id);
}

/* ---------- 完整证件号（调证）：点了、确认了才取，每次都留痕 ---------- */
const fullOpen = ref(false);
const full = ref<null | { auditId: number; rows: InfoRow[]; who: string }>(
  null,
);
const fullLoading = ref(false);

async function confirmFull(): Promise<boolean> {
  try {
    await ElMessageBox.confirm(
      t(
        '查看完整证件号会记入操作日志（记下你的账号、时间和查的是哪位客户），只能用于依法配合调证。确认继续？',
      ),
      t('查看完整证件号'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('确认查看'),
        type: 'warning',
      },
    );
    return true;
  } catch {
    return false;
  }
}

/** 人工提交的材料里的完整证件号 */
async function openFullMaterial() {
  const row = detail.value;
  if (!row || fullLoading.value || !(await confirmFull())) return;
  fullLoading.value = true;
  try {
    const d = await getTenantFullMaterial(row.tenant_id);
    full.value = {
      auditId: d.audit_log_id,
      rows: [...infoRows(d.real_name_info), ...infoRows(d.extra)],
      who: d.tenant_name || row.tenant_name,
    };
    fullOpen.value = true;
  } catch (error: any) {
    KitMessage.error(error?.message || t('查看失败'));
  } finally {
    fullLoading.value = false;
  }
}

/** 一条核验流水（在线核验渠道回传）的完整证件号 */
async function openFullCert(v: RealNameVerification) {
  if (fullLoading.value || !(await confirmFull())) return;
  fullLoading.value = true;
  try {
    const d = await getVerificationFullCert(v.id);
    full.value = {
      auditId: d.audit_log_id,
      rows: [
        { key: 'name', label: '姓名', value: d.cert_name || '—' },
        { key: 'id_card', label: '证件号', value: d.cert_no },
        { key: 'provider', label: '渠道', value: d.provider || '—' },
        { key: 'created_at', label: '核验时间', value: d.created_at || '—' },
      ],
      who: d.tenant_name || detail.value?.tenant_name || '',
    };
    fullOpen.value = true;
  } catch (error: any) {
    KitMessage.error(error?.message || t('查看失败'));
  } finally {
    fullLoading.value = false;
  }
}

/* ---------- 设置状态 ---------- */
const setOpen = ref(false);
const setting = ref<null | RealNameRecord>(null);
const settingTenant = computed(() =>
  setting.value
    ? {
        id: setting.value.tenant_id,
        name: setting.value.tenant_name,
        real_name_status: setting.value.real_name_status,
      }
    : null,
);

function openSet(row: RealNameRecord) {
  setting.value = row;
  setOpen.value = true;
}

/** 设好了（或者发现别人刚改过）：列表、各状态人数、抽屉里的变更记录都重新取 */
function onSet(result: null | SetRealNameStatusResult) {
  const open = detail.value;
  if (result && open && open.tenant_id === result.tenant_id) {
    // 先把抽屉里的状态改过来，不等列表取回来（筛着状态时这一行可能已经不在这一页了）
    detail.value = { ...open, real_name_status: result.to_status };
  }
  logSeq.value++;
  refresh();
}
</script>

<template>
  <KitPage flex-table>
    <KitCard :body-style="{ paddingTop: '8px' }" flex-table>
      <KitProTable
        ref="tableRef"
        cache-key="AdminRealnameRecordsTable"
        :columns="columns"
        :datasource="datasource"
        :pagination="{ pageSize: 20 }"
        row-key="tenant_id"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.status"
            :all-text="allText"
            :options="tabs"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              clearable
              :placeholder="
                t('租户名 / 企业名 / 电话 / 邮箱 / 用户名 / 租户 ID')
              "
              style="width: 300px"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.tenant_type"
              clearable
              :placeholder="t('类型')"
              style="width: 110px"
              @change="reload"
            >
              <ElOption :label="t('个人')" :value="1" />
              <ElOption :label="t('企业')" :value="2" />
            </ElSelect>
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
            <ElButton @click="reset">{{ t('重置') }}</ElButton>
          </ElSpace>
        </template>
        <template #tools>
          <span class="rr-tip">
            {{
              t('证件号都是打码的；看完整证件号要单独授权，每次查看都会留痕。')
            }}
          </span>
        </template>

        <template #tenant="{ row }: { row: RealNameRecord }">
          <RouterLink
            v-if="can.tenant"
            class="rr-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
          <span v-else>{{ row.tenant_name || `#${row.tenant_id}` }}</span>
          <div class="rr-sub">
            #{{ row.tenant_id }}
            <template v-if="row.username"> · {{ row.username }}</template>
          </div>
        </template>
        <template #type="{ row }: { row: RealNameRecord }">
          <ElTag disable-transitions effect="plain" size="small">
            {{ t(tenantTypeText(row.tenant_type)) }}
          </ElTag>
        </template>
        <template #contact="{ row }: { row: RealNameRecord }">
          {{ row.contact_phone || '—' }}
          <div v-if="row.contact_email" class="rr-sub">
            {{ row.contact_email }}
          </div>
        </template>
        <template #status="{ row }: { row: RealNameRecord }">
          <ElTag
            disable-transitions
            effect="plain"
            size="small"
            :type="realNameStatusTag(row.real_name_status)"
          >
            {{ t(realNameStatusText(row.real_name_status)) }}
          </ElTag>
        </template>
        <template #info="{ row }: { row: RealNameRecord }">
          <span v-if="infoBrief(row)" class="rr-mask">{{
            infoBrief(row)
          }}</span>
          <span v-else class="rr-none">—</span>
        </template>
        <template #latest="{ row }: { row: RealNameRecord }">
          <template v-if="row.latest">
            <ElTag
              disable-transitions
              effect="plain"
              size="small"
              :type="verifyTag(row.latest.status)"
            >
              {{ t(realNameVerifySourceText(row.latest.source)) }} ·
              {{ t(realNameVerifyStatusText(row.latest.status)) }}
            </ElTag>
            <div class="rr-sub">
              {{ row.latest.finished_at || row.latest.created_at }}
            </div>
          </template>
          <span v-else class="rr-none">{{ t('没有核验记录') }}</span>
        </template>
        <template #change="{ row }: { row: RealNameRecord }">
          <template v-if="row.last_change">
            <span>
              {{ t(realNameStatusText(row.last_change.from_status)) }}
              <span class="rr-arrow">→</span>
              {{ t(realNameStatusText(row.last_change.to_status)) }}
            </span>
            <div class="rr-sub rr-clip" :title="row.last_change.reason">
              {{ row.last_change.admin_name || `#${row.last_change.admin_id}` }}
              · {{ row.last_change.created_at }}
            </div>
          </template>
          <span v-else class="rr-none">—</span>
        </template>
        <template #action="{ row }: { row: RealNameRecord }">
          <ElButton link type="primary" @click="openDetail(row)">
            {{ t('查看') }}
          </ElButton>
          <ElButton v-if="can.set" link type="primary" @click="openSet(row)">
            {{ t('设置状态') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <!-- 看信息：基本情况、提交的材料（打码）、核验记录、手工设置的变更记录 -->
    <ElDrawer
      v-model="detailOpen"
      append-to-body
      size="min(680px, 96vw)"
      :title="t('实名信息')"
    >
      <div v-if="detail" class="rr-detail">
        <section class="rr-hero">
          <div>
            <b>{{ detail.tenant_name || `#${detail.tenant_id}` }}</b>
            <span class="rr-sub">
              #{{ detail.tenant_id }} ·
              {{ t(tenantTypeText(detail.tenant_type)) }}
            </span>
          </div>
          <ElTag
            disable-transitions
            :type="realNameStatusTag(detail.real_name_status)"
          >
            {{ t(realNameStatusText(detail.real_name_status)) }}
          </ElTag>
          <ElButton v-if="can.set" size="small" @click="openSet(detail)">
            {{ t('设置状态') }}
          </ElButton>
        </section>

        <div class="kit-kvs">
          <div class="kit-kv">
            <span>{{ t('账号') }}</span>
            <span>{{ detail.username || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('企业名称') }}</span>
            <span>{{ detail.company_name || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('联系电话') }}</span>
            <span>{{ detail.contact_phone || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('联系邮箱') }}</span>
            <span>{{ detail.contact_email || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('更新时间') }}</span>
            <span>{{ detail.updated_at || '—' }}</span>
          </div>
          <div v-if="can.tenant" class="kit-kv">
            <span>{{ t('客户详情') }}</span>
            <span>
              <RouterLink
                class="rr-link"
                :to="`/customer/tenants/${detail.tenant_id}`"
                @click="detailOpen = false"
              >
                {{ t('打开租户详情') }}
              </RouterLink>
            </span>
          </div>
        </div>

        <h4 class="rr-title">
          {{ t('提交的实名材料') }}
          <ElButton
            v-if="can.fullMaterial && material.length > 0"
            :loading="fullLoading"
            plain
            size="small"
            type="warning"
            @click="openFullMaterial"
          >
            {{ t('查看完整证件号') }}
          </ElButton>
        </h4>
        <div v-if="material.length > 0" class="kit-kvs is-one rr-material">
          <div v-for="(m, i) in material" :key="i" class="kit-kv">
            <span>{{ m.label ? t(m.label) : t('材料') }}</span>
            <span class="rr-mask">{{ m.value }}</span>
          </div>
        </div>
        <p v-else class="rr-empty">{{ t('没有提交过实名材料') }}</p>

        <h4 class="rr-title">{{ t('核验记录') }}</h4>
        <template v-if="can.verifications">
          <ElTable
            v-loading="verLoading"
            :data="verifications"
            :empty-text="verFailed || t('该租户暂无核验记录')"
            size="small"
          >
            <ElTableColumn :label="t('来源')" width="92">
              <template #default="{ row }: { row: RealNameVerification }">
                {{ t(realNameVerifySourceText(row.source)) }}
              </template>
            </ElTableColumn>
            <ElTableColumn :label="t('结果')" width="84">
              <template #default="{ row }: { row: RealNameVerification }">
                <ElTag
                  disable-transitions
                  effect="plain"
                  size="small"
                  :type="verifyTag(row.status)"
                >
                  {{ t(realNameVerifyStatusText(row.status)) }}
                </ElTag>
              </template>
            </ElTableColumn>
            <ElTableColumn :label="t('姓名 / 证件号')" min-width="170">
              <template #default="{ row }: { row: RealNameVerification }">
                {{ row.cert_name || '—' }}
                <div v-if="row.cert_no_mask" class="rr-sub rr-mask">
                  {{ row.cert_no_mask }}
                </div>
              </template>
            </ElTableColumn>
            <ElTableColumn :label="t('时间')" width="150">
              <template #default="{ row }: { row: RealNameVerification }">
                {{ row.created_at || '—' }}
                <div v-if="row.reason" class="rr-sub">{{ row.reason }}</div>
              </template>
            </ElTableColumn>
            <ElTableColumn
              v-if="can.fullCert"
              align="right"
              :label="t('操作')"
              width="130"
            >
              <template #default="{ row }: { row: RealNameVerification }">
                <ElButton
                  v-if="row.has_full_cert"
                  link
                  type="danger"
                  @click="openFullCert(row)"
                >
                  {{ t('查看完整证件号') }}
                </ElButton>
                <span v-else class="rr-none">{{ t('未留存') }}</span>
              </template>
            </ElTableColumn>
          </ElTable>
        </template>
        <!-- 没有「看核验流水」的权限点：只有列表带回来的最近一条 -->
        <p v-else-if="detail.latest" class="rr-empty">
          {{ t(realNameVerifySourceText(detail.latest.source)) }} ·
          {{ t(realNameVerifyStatusText(detail.latest.status)) }} ·
          {{ detail.latest.finished_at || detail.latest.created_at }}
        </p>
        <p v-else class="rr-empty">{{ t('没有核验记录') }}</p>

        <h4 class="rr-title">{{ t('实名状态变更记录') }}</h4>
        <RealnameStatusLogs
          v-if="can.logs"
          :key="detail.tenant_id"
          :seq="logSeq"
          :tenant-id="detail.tenant_id"
        />
        <!-- 没有「租户-详情」的权限点：只有列表带回来的最近一次 -->
        <p v-else-if="detail.last_change" class="rr-empty">
          {{ t(realNameStatusText(detail.last_change.from_status)) }} →
          {{ t(realNameStatusText(detail.last_change.to_status)) }} ·
          {{
            detail.last_change.admin_name || `#${detail.last_change.admin_id}`
          }}
          · {{ detail.last_change.created_at }} ·
          {{ detail.last_change.reason }}
        </p>
        <p v-else class="rr-empty">{{ t('还没有手工设置过实名状态') }}</p>
      </div>
    </ElDrawer>

    <!-- 完整证件号：这次查看后端已经记了一条审计日志 -->
    <ElDialog
      v-model="fullOpen"
      append-to-body
      :title="t('完整证件信息（已留痕）')"
      width="min(520px, 96vw)"
    >
      <template v-if="full">
        <ElAlert
          :closable="false"
          show-icon
          :title="
            t(
              '本次查看已写入审计日志（#{id}），记录了操作人、时间与被查租户。请勿截图外传。',
              { id: full.auditId },
            )
          "
          type="warning"
        />
        <div class="kit-kvs is-one rr-material">
          <div class="kit-kv">
            <span>{{ t('客户') }}</span>
            <span>{{ full.who || '—' }}</span>
          </div>
          <div v-for="(m, i) in full.rows" :key="i" class="kit-kv">
            <span>{{ m.label ? t(m.label) : t('材料') }}</span>
            <span class="rr-mask">{{ m.value }}</span>
          </div>
        </div>
      </template>
      <template #footer>
        <ElButton @click="fullOpen = false">{{ t('关闭') }}</ElButton>
      </template>
    </ElDialog>

    <RealnameStatusDialog
      v-model="setOpen"
      :tenant="settingTenant"
      @done="onSet"
    />
  </KitPage>
</template>

<style scoped>
.rr-tip {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.rr-link {
  color: hsl(var(--primary));
}

.rr-sub {
  font-size: 12px;
  color: #6a7181;
}

.rr-clip {
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rr-mask {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  letter-spacing: 0.02em;
}

.rr-none {
  color: var(--el-text-color-placeholder);
}

.rr-arrow {
  margin: 0 4px;
  color: #9aa3b2;
}

.rr-hero {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 12px 14px;
  margin-bottom: 6px;
  background: var(--el-fill-color-light, #f4f5f7);
  border-radius: 8px;
}

.rr-hero > div {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.rr-hero b {
  font-size: 15px;
  font-weight: 600;
}

.rr-detail .kit-kvs {
  padding: 6px 2px 10px;
}

.rr-title {
  display: flex;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
  margin: 16px 0 8px;
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.rr-material .kit-kv {
  grid-template-columns: 110px minmax(0, 1fr);
}

.rr-empty {
  margin: 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
</style>

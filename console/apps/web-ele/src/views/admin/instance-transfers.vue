<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { AdminTransfer } from '#/api/admin-platform';

import { computed, onMounted, reactive, ref } from 'vue';

import {
  ElButton,
  ElDrawer,
  ElInput,
  ElMessage,
  ElMessageBox,
  ElSpace,
  ElSwitch,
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
  adminCancelTransfer,
  getAdminTransfer,
  getTransferEnabled,
  listAdminTransfers,
  saveTransferEnabled,
} from '#/api/admin-platform';

/**
 * 过户记录：客户之间自助转移实例的全部记录。
 * 平台可以强制取消还没被接受的过户（比如客户投诉账号被盗后发起的），
 * 也可以整个关掉过户功能——这个开关和「内容管理 › 站点信息 › 功能开关」里的「实例过户」是同一个。
 */
defineOptions({ name: 'AdminInstanceTransfers' });

/** 页签的先后：待处理的排最前。用数组拼是为了不让代码检查按字母把顺序排掉 */
const STATUS: Record<string, string> = Object.fromEntries([
  ['pending', '待接受'],
  ['accepted', '已过户'],
  ['rejected', '已拒绝'],
  ['cancelled', '已撤回'],
  ['expired', '超时失效'],
  ['admin_cancelled', '平台取消'],
]);
const STATUS_TYPE: Record<
  string,
  'danger' | 'info' | 'primary' | 'success' | 'warning'
> = {
  accepted: 'success',
  admin_cancelled: 'danger',
  cancelled: 'info',
  expired: 'info',
  pending: 'warning',
  rejected: 'danger',
};
const HANDLER: Record<string, string> = {
  admin: '平台管理员',
  system: '系统（超时）',
  user: '客户',
};

/** 续费周期的叫法。后台可以切英文，所以不用客户端那个写死中文的 renewalText */
const CYCLE: Record<string, string> = {
  annually: '每年',
  biennially: '每 2 年',
  monthly: '每月',
  quarterly: '每季',
  semi_annually: '每半年',
  triennially: '每 3 年',
};
const priceText = (i?: { billing_cycle: string; renewal_price: string }) =>
  i?.renewal_price
    ? `¥${i.renewal_price} ${t(CYCLE[i.billing_cycle] ?? i.billing_cycle)}`
    : '—';

const tableRef = ref<InstanceType<typeof KitProTable>>();
const where = reactive({ keyword: '', status: '', tenant_id: '' });

const columns = computed<Columns>(() => [
  { label: t('单号'), minWidth: 190, slot: 'no' },
  { label: t('实例'), minWidth: 150, slot: 'instance' },
  { label: t('转出方 → 接收方'), minWidth: 200, slot: 'parties' },
  { label: t('续费价 / 到期'), minWidth: 150, slot: 'price' },
  { label: t('状态'), slot: 'status', width: 120 },
  { label: t('发起 / 处理'), minWidth: 160, slot: 'time' },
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
    return await listAdminTransfers(page, limit, {
      keyword: where.keyword.trim(),
      status: where.status,
      tenant_id: Number(where.tenant_id) || undefined,
    });
  } catch {
    return { count: 0, list: [] };
  }
};
const reload = () => tableRef.value?.reload?.({ page: 1 });
const refresh = () => tableRef.value?.reload?.();

/** 平台取消时记的原因；实例被管理员转走时后端记的是一个固定的词 */
const noteText = (row: AdminTransfer) =>
  row.handle_note === 'instance_owner_changed'
    ? t('接受时实例已不在发起方名下')
    : row.handle_note;

/* ---------- 功能开关 ---------- */
const enabled = ref(true);
const switchReady = ref(false);
const switching = ref(false);
const canSwitch = hasPermission('admin:instance-transfers:settings:put');

async function setEnabled(v: boolean) {
  if (!v) {
    try {
      await ElMessageBox.confirm(
        t(
          '关掉后客户不能再发起和接受过户，已经发起、还没接受的会留着等超时。记录照常能看。',
        ),
        t('关闭实例过户'),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: t('关闭'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  switching.value = true;
  try {
    await saveTransferEnabled(v);
    enabled.value = v;
    ElMessage.success(v ? t('已开启实例过户') : t('已关闭实例过户'));
  } catch {
    /* 已提示 */
  } finally {
    switching.value = false;
  }
}

/* ---------- 强制取消 ---------- */
async function cancel(row: AdminTransfer) {
  let reason: string;
  try {
    const r = await ElMessageBox.prompt(
      t(
        '取消后这次过户立即结束，实例仍归转出方，双方都会收到通知。可以写一句原因，双方看得到。',
      ),
      t('强制取消 {v1}', { v1: row.transfer_no }),
      {
        cancelButtonText: t('不取消'),
        confirmButtonText: t('强制取消'),
        inputPlaceholder: t('原因，选填，最多 200 字'),
        inputValidator: (v) => (v ?? '').length <= 200 || t('原因最多 200 字'),
        type: 'warning',
      },
    );
    reason = (r.value ?? '').trim();
  } catch {
    return;
  }
  try {
    await adminCancelTransfer(row.id, reason);
    ElMessage.success(t('已取消'));
    detailOpen.value = false;
    refresh();
  } catch {
    /* 已提示 */
  }
}

/* ---------- 详情 ---------- */
const detailOpen = ref(false);
const detail = ref<AdminTransfer | null>(null);
const detailLoading = ref(false);

async function openDetail(row: AdminTransfer) {
  detail.value = row;
  detailOpen.value = true;
  if (!hasPermission('admin:instance-transfers::get')) return;
  detailLoading.value = true;
  try {
    detail.value = await getAdminTransfer(row.id);
  } catch {
    /* 用列表里的那一行 */
  } finally {
    detailLoading.value = false;
  }
}

const canCancel = (row: AdminTransfer) =>
  row.can_cancel && hasPermission('admin:instance-transfers::cancel:post');

onMounted(async () => {
  if (!hasPermission('admin:instance-transfers:settings:get')) return;
  try {
    enabled.value = await getTransferEnabled();
    switchReady.value = true;
  } catch {
    /* 取不到就不显示开关 */
  }
});
</script>

<template>
  <KitPage flex-table>
    <template #actions>
      <label v-if="switchReady" class="it-switch">
        <span>{{ t('允许客户过户') }}</span>
        <ElSwitch
          :disabled="!canSwitch || switching"
          :model-value="enabled"
          @change="(v) => setEnabled(Boolean(v))"
        />
      </label>
    </template>

    <p v-if="switchReady && !enabled" class="it-off">
      {{
        t(
          '实例过户现在是关着的：客户不能发起和接受。这个开关和「内容管理 › 站点信息 › 功能开关」里的「实例过户」是同一个。',
        )
      }}
    </p>

    <KitCard :body-style="{ paddingTop: '8px' }" flex-table>
      <KitProTable
        ref="tableRef"
        cache-key="AdminInstanceTransfersTable"
        :columns="columns"
        :datasource="datasource"
        row-key="id"
      >
        <template #tabs>
          <KitStatusTabs
            v-model="where.status"
            empty-value=""
            :numeric="false"
            :options="STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              clearable
              :placeholder="t('过户单号 / 实例名')"
              style="width: 240px"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              clearable
              :placeholder="t('客户 ID（转出或接收）')"
              style="width: 190px"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
          </ElSpace>
        </template>

        <template #no="{ row }: { row: AdminTransfer }">
          <span class="sc-mono">{{ row.transfer_no }}</span>
          <div v-if="row.remark" class="it-sub it-clip" :title="row.remark">
            {{ row.remark }}
          </div>
        </template>
        <template #instance="{ row }: { row: AdminTransfer }">
          <RouterLink class="it-link" :to="`/res/instances/${row.instance.id}`">
            {{ row.instance.name || `#${row.instance.id}` }}
          </RouterLink>
          <div class="it-sub sc-mono">{{ row.instance.instance_no }}</div>
        </template>
        <template #parties="{ row }: { row: AdminTransfer }">
          <RouterLink
            class="it-link"
            :to="`/customer/tenants/${row.from.tenant_id}`"
          >
            {{ row.from.name || `#${row.from.tenant_id}` }}
          </RouterLink>
          <span class="it-arrow">→</span>
          <RouterLink
            v-if="row.to?.tenant_id"
            class="it-link"
            :to="`/customer/tenants/${row.to.tenant_id}`"
          >
            {{ row.to.name || `#${row.to.tenant_id}` }}
          </RouterLink>
          <span v-else>{{ row.target_hint }}</span>
        </template>
        <template #price="{ row }: { row: AdminTransfer }">
          {{ priceText(row.instance) }}
          <div class="it-sub">{{ row.instance.expires_at }}</div>
        </template>
        <template #status="{ row }: { row: AdminTransfer }">
          <ElTag
            disable-transitions
            size="small"
            :type="STATUS_TYPE[row.status] ?? 'info'"
          >
            {{ t(STATUS[row.status] ?? row.status) }}
          </ElTag>
          <div
            v-if="noteText(row)"
            class="it-sub it-clip"
            :title="noteText(row)"
          >
            {{ noteText(row) }}
          </div>
        </template>
        <template #time="{ row }: { row: AdminTransfer }">
          {{ row.created_at }}
          <div class="it-sub">
            <template v-if="row.status === 'pending'">
              {{ t('截止 {v1}', { v1: row.deadline }) }}
            </template>
            <template v-else>
              {{ row.handled_at }}
              <template v-if="row.handled_by_type">
                · {{ t(HANDLER[row.handled_by_type] ?? row.handled_by_type) }}
              </template>
            </template>
          </div>
        </template>
        <template #action="{ row }: { row: AdminTransfer }">
          <ElButton link type="primary" @click="openDetail(row)">
            {{ t('详情') }}
          </ElButton>
          <ElButton
            v-if="canCancel(row)"
            link
            type="danger"
            @click="cancel(row)"
          >
            {{ t('强制取消') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <ElDrawer
      v-model="detailOpen"
      append-to-body
      size="min(560px, 94vw)"
      :title="t('过户详情')"
    >
      <div v-if="detail" v-loading="detailLoading" class="it-detail">
        <section class="it-hero">
          <img alt="" :src="art('icons-feature-2')" />
          <div>
            <b>{{ detail.instance.name || `#${detail.instance.id}` }}</b>
            <span class="it-sub sc-mono">{{ detail.transfer_no }}</span>
          </div>
          <ElTag
            disable-transitions
            :type="STATUS_TYPE[detail.status] ?? 'info'"
          >
            {{ t(STATUS[detail.status] ?? detail.status) }}
          </ElTag>
        </section>

        <div class="kit-kvs is-one">
          <div class="kit-kv">
            <span>{{ t('转出方') }}</span>
            <span>
              <RouterLink
                class="it-link"
                :to="`/customer/tenants/${detail.from.tenant_id}`"
                @click="detailOpen = false"
              >
                {{ detail.from.name }}
              </RouterLink>
              <span class="it-sub">
                {{ t('发起人 ID {v1}', { v1: detail.from_user_id }) }}
              </span>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('接收方') }}</span>
            <span>
              <RouterLink
                v-if="detail.to?.tenant_id"
                class="it-link"
                :to="`/customer/tenants/${detail.to.tenant_id}`"
                @click="detailOpen = false"
              >
                {{ detail.to.name }}
              </RouterLink>
              <span class="it-sub">
                {{ t('发起时填的 {v1}', { v1: detail.target_hint }) }}
              </span>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('实例') }}</span>
            <span>
              <RouterLink
                class="it-link"
                :to="`/res/instances/${detail.instance.id}`"
                @click="detailOpen = false"
              >
                {{ detail.instance.instance_no || `#${detail.instance.id}` }}
              </RouterLink>
              <span v-if="detail.instance.product_name" class="it-sub">
                {{ detail.instance.product_name }}
              </span>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('续费价') }}</span>
            <span>{{ priceText(detail.instance) }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('到期时间') }}</span>
            <span>
              {{ detail.instance.expires_at || '—' }}
              <span v-if="detail.instance.live === false" class="it-sub">
                {{ t('发起时的快照') }}
              </span>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('留言') }}</span>
            <span>{{ detail.remark || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('发起时间') }}</span>
            <span>{{ detail.created_at }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('处理期限') }}</span>
            <span>{{ detail.deadline }}</span>
          </div>
          <div v-if="detail.handled_at" class="kit-kv">
            <span>{{ t('处理') }}</span>
            <span>
              {{ detail.handled_at }}
              <span class="it-sub">
                {{
                  t(HANDLER[detail.handled_by_type] ?? detail.handled_by_type)
                }}
              </span>
            </span>
          </div>
          <div v-if="noteText(detail)" class="kit-kv">
            <span>{{ t('处理说明') }}</span>
            <span>{{ noteText(detail) }}</span>
          </div>
          <div v-if="detail.voided_invoice_ids?.length" class="kit-kv">
            <span>{{ t('作废的账单') }}</span>
            <span>{{ detail.voided_invoice_ids.join(', ') }}</span>
          </div>
        </div>

        <div v-if="canCancel(detail)" class="it-foot">
          <ElButton plain type="danger" @click="cancel(detail)">
            {{ t('强制取消') }}
          </ElButton>
        </div>
      </div>
    </ElDrawer>
  </KitPage>
</template>

<style scoped>
.it-switch {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  font-size: 13px;
  color: #4a5160;
}

.it-off {
  padding: 8px 12px;
  margin-bottom: 12px;
  font-size: 13px;
  color: #b4540a;
  background: var(--k-warn-soft, #fdf1e3);
  border-radius: 8px;
}

.it-sub {
  font-size: 12px;
  color: #6a7181;
}

.it-clip {
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.it-link {
  color: hsl(var(--primary));
}

.it-arrow {
  margin: 0 6px;
  color: #9aa3b2;
}

.it-hero {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 12px 14px;
  margin-bottom: 6px;
  background: var(--el-fill-color-light, #f4f5f7);
  border-radius: 8px;
}

.it-hero img {
  flex: none;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.it-hero > div {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.it-hero b {
  font-size: 15px;
  font-weight: 600;
}

.it-detail .kit-kvs {
  padding: 6px 2px 10px;
}

.it-foot {
  display: flex;
  justify-content: flex-end;
  padding-top: 12px;
}
</style>

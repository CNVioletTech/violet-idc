<script lang="ts" setup>
import type { Columns, DatasourceFunction } from '#/admin/kit';
import type { AdminContact, Registrar } from '#/api/domain-admin';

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
  listAdminContacts,
  listRegistrars,
  refreshAdminContact,
} from '#/api/domain-admin';

import { CONTACT_STATUS, contactStatus, shortTime, tabsOf } from './shared';

/**
 * 信息模板的审核状态：所有客户的域名持有人模板，以及它们在每个注册商那边的实名结果。
 * 实名由注册商审，平台只转交资料、留下结果，所以这里只能看和催（立即向注册商查一次），不能代审。
 * 平台不保存证件照片，详情里只有资料和审核结果。
 */
defineOptions({ name: 'AdminDomainContacts' });

const tableRef = ref<InstanceType<typeof KitProTable>>();
const registrars = ref<Registrar[]>([]);
const where = reactive({
  keyword: '',
  registrar: '',
  status: '',
  tenant_id: '',
});

const columns: Columns = [
  { label: t('持有人'), minWidth: 170, slot: 'owner' },
  { label: t('客户'), minWidth: 140, slot: 'tenant' },
  { label: t('证件'), minWidth: 150, slot: 'idno' },
  { label: t('联系方式'), minWidth: 190, slot: 'contact' },
  { label: t('各注册商的实名状态'), minWidth: 240, slot: 'regs' },
  { align: 'center', label: t('在用域名'), prop: 'domain_count', width: 86 },
  { align: 'right', label: t('操作'), slot: 'action', width: 150 },
];

const datasource: DatasourceFunction = ({ limit, page }) =>
  listAdminContacts({ ...where, limit, page });

const reload = () => tableRef.value?.reload({ page: 1 });

function reset() {
  Object.assign(where, { keyword: '', registrar: '', tenant_id: '' });
  reload();
}

const typeText = (c: AdminContact) =>
  c.type === 'enterprise' ? t('企业') : t('个人');
const hasPending = (c: AdminContact) =>
  c.registrars?.some((r) => r.status === 'pending');

const busy = ref(0);
async function refresh(row: AdminContact) {
  busy.value = row.id;
  try {
    const next = await refreshAdminContact(row.id);
    Object.assign(row, next);
    if (current.value?.id === row.id) current.value = { ...row };
    ElMessage.success(
      hasPending(row) ? t('注册商还在审核') : t('审核结果已更新'),
    );
  } catch (error: any) {
    ElMessage.error(error?.message || t('操作失败'));
  } finally {
    busy.value = 0;
  }
}

const open = ref(false);
const current = ref<AdminContact | null>(null);
function show(row: AdminContact) {
  current.value = row;
  open.value = true;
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
            :options="tabsOf(CONTACT_STATUS)"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <ElSpace wrap>
            <ElInput
              v-model="where.keyword"
              class="dc-kw"
              clearable
              :placeholder="t('持有人 / 备注 / 邮箱 / 电话')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElInput
              v-model="where.tenant_id"
              class="dc-id"
              clearable
              :placeholder="t('客户 ID')"
              @clear="reload"
              @keyup.enter="reload"
            />
            <ElSelect
              v-model="where.registrar"
              class="dc-sel"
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
            <ElButton type="primary" @click="reload">{{ t('查询') }}</ElButton>
            <ElButton @click="reset">{{ t('重置') }}</ElButton>
          </ElSpace>
        </template>

        <template #owner="{ row }">
          <button class="dc-name" type="button" @click="show(row)">
            {{ row.owner }}
          </button>
          <ElTag effect="plain" size="small" type="info">
            {{ typeText(row) }}
          </ElTag>
          <div v-if="row.alias" class="dc-sub">{{ row.alias }}</div>
        </template>
        <template #tenant="{ row }">
          <RouterLink
            class="dc-link"
            :to="`/customer/tenants/${row.tenant_id}`"
          >
            {{ row.tenant_name || `#${row.tenant_id}` }}
          </RouterLink>
          <div class="dc-sub">ID {{ row.tenant_id }}</div>
        </template>
        <template #idno="{ row }">
          <span class="num-cell">{{ row.id_number_masked || '—' }}</span>
        </template>
        <template #contact="{ row }">
          {{ row.contact || row.owner }} · {{ row.phone }}
          <div class="dc-sub">{{ row.email }}</div>
        </template>
        <template #regs="{ row }">
          <div v-for="r in row.registrars" :key="r.registrar" class="dc-reg">
            <ElTag size="small" :type="contactStatus(r.status).type">
              {{ t(contactStatus(r.status).text) }}
            </ElTag>
            <span>{{ r.registrar_title || r.registrar }}</span>
            <span v-if="r.status === 'rejected' && r.reason" class="dc-sub">
              {{ r.reason }}
            </span>
          </div>
        </template>
        <template #action="{ row }">
          <ElButton link type="primary" @click="show(row)">
            {{ t('详情') }}
          </ElButton>
          <ElButton
            :disabled="!hasPending(row)"
            link
            :loading="busy === row.id"
            type="primary"
            @click="refresh(row)"
          >
            {{ t('查审核结果') }}
          </ElButton>
        </template>
      </KitProTable>
    </KitCard>

    <KitDrawer v-model="open" size="560px" :title="t('信息模板')">
      <template v-if="current">
        <div class="kit-hero dc-hero">
          <img alt="" :src="art('icons-feature-6')" />
          <div class="kit-hero__main">
            <h1>
              {{ current.owner }}
              <ElTag effect="plain" size="small" type="info">
                {{ typeText(current) }}
              </ElTag>
            </h1>
            <div class="kit-hero__meta">
              <span>{{ current.tenant_name || `#${current.tenant_id}` }}</span>
              <span>
                {{ t('在用域名 {v1} 个', { v1: current.domain_count }) }}
              </span>
            </div>
          </div>
        </div>

        <h3 class="kit-sub">{{ t('各注册商的实名状态') }}</h3>
        <div v-for="r in current.registrars" :key="r.registrar" class="dc-row">
          <div>
            <b>{{ r.registrar_title || r.registrar }}</b>
            <div class="dc-sub">
              <template v-if="r.submitted_at">
                {{ t('提交 {v1}', { v1: shortTime(r.submitted_at) }) }}
              </template>
              <template v-if="r.reviewed_at">
                · {{ t('出结果 {v1}', { v1: shortTime(r.reviewed_at) }) }}
              </template>
              <template v-if="!r.submitted_at">{{ t('还没有提交') }}</template>
            </div>
            <div v-if="r.reason" class="dc-sub dc-bad">{{ r.reason }}</div>
          </div>
          <ElTag size="small" :type="contactStatus(r.status).type">
            {{ t(contactStatus(r.status).text) }}
          </ElTag>
        </div>
        <ElButton
          v-if="hasPending(current)"
          class="dc-refresh"
          :loading="busy === current.id"
          @click="refresh(current)"
        >
          {{ t('立即向注册商查一次') }}
        </ElButton>

        <h3 class="kit-sub dc-h3">{{ t('持有人资料') }}</h3>
        <div class="kit-kvs is-one">
          <div class="kit-kv">
            <span>{{ t('持有人') }}</span>
            <span>
              {{ current.owner }}
              <template v-if="current.owner_en">
                （{{ current.owner_en }}）
              </template>
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('证件号') }}</span>
            <span>{{ current.id_number_masked || '—' }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('联系人') }}</span>
            <span>{{ current.contact || current.owner }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('电话') }}</span
            ><span>{{ current.phone }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('邮箱') }}</span
            ><span>{{ current.email }}</span>
          </div>
          <div class="kit-kv">
            <span>{{ t('地址') }}</span>
            <span>
              {{ current.country }} {{ current.province }} {{ current.city }}
              {{ current.address }}
            </span>
          </div>
          <div class="kit-kv">
            <span>{{ t('备注名') }}</span>
            <span>{{ current.alias || '—' }}</span>
          </div>
        </div>
        <p class="dc-sub dc-tip">
          {{
            t(
              '平台不保存证件照片：客户提交时直接转交注册商，这里只有资料和审核结果。',
            )
          }}
        </p>
      </template>
    </KitDrawer>
  </KitPage>
</template>

<style scoped>
.dc-kw {
  width: 240px;
}

.dc-id {
  width: 110px;
}

.dc-sel {
  width: 200px;
}

.dc-name {
  padding: 0;
  margin-right: 6px;
  font-weight: 600;
  color: var(--el-color-primary);
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
}

.dc-link {
  color: var(--el-color-primary);
}

.dc-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--k-ink-3, #6a7181);
}

.dc-bad {
  color: var(--k-bad, #c62f2f);
}

.dc-reg {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  padding: 2px 0;
}

.dc-hero h1 {
  font-size: 18px;
}

.dc-row {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 10px 0;
  border-top: 1px solid var(--k-line-2, #eef0f4);
}

.dc-row b {
  font-weight: 600;
}

.dc-refresh {
  margin-top: 6px;
}

.dc-h3 {
  margin-top: 20px;
}

.dc-hero + .kit-sub {
  margin-top: 4px;
}

.dc-tip {
  padding: 0 16px;
  margin-top: 6px;
}

:deep(.kit-kvs.is-one) {
  padding-right: 0;
  padding-left: 0;
}
</style>

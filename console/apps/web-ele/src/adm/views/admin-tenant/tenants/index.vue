<!-- 租户管理（管理端）：名称点击进详情页；可按销售归属 / 客户分组筛 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminTenants"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="TENANT_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.name"
              :placeholder="$t('租户名称')"
              clearable
              style="width: 220px"
              @keyup.enter="reload"
            />
            <el-select
              v-model="where.sales_admin_id"
              :placeholder="$t('销售归属')"
              clearable
              filterable
              style="width: 150px"
              @change="reload"
            >
              <el-option :value="0" :label="$t('未分配')" />
              <el-option
                v-for="a in admins"
                :key="a.id"
                :value="a.id"
                :label="a.nickname || a.username"
              />
            </el-select>
            <el-select
              v-model="where.group_id"
              :placeholder="$t('客户分组')"
              clearable
              style="width: 150px"
              @change="reload"
            >
              <el-option :value="0" :label="$t('未分组')" />
              <el-option
                v-for="g in groups"
                :key="g.id"
                :value="g.id"
                :label="g.name"
              />
            </el-select>
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
          </el-space>
        </template>
        <template #name="{ row }">
          <el-link
            type="primary"
            :underline="false"
            @click="router.push(`/customer/tenants/${row.id}`)"
          >
            {{ row.name }}
          </el-link>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(TENANT_STATUS[row.status]?.type as any) || 'info'"
            >{{ TENANT_STATUS[row.status]?.text || row.status }}</el-tag
          >
        </template>
        <template #realname="{ row }">
          <el-tag
            size="small"
            :type="realNameStatusTag(row.real_name_status) as any"
            effect="plain"
          >
            {{ realNameStatusText(row.real_name_status) }}
          </el-tag>
        </template>
        <template #group="{ row }">
          <el-tag
            v-if="row._crm?.group_id"
            size="small"
            effect="plain"
            :type="(row._crm.group_color as any) || 'primary'"
            >{{ row._crm.group_name }}</el-tag
          >
          <span v-else class="muted">-</span>
        </template>
        <template #sales="{ row }">
          {{ row._crm?.sales_admin_name || '-' }}
        </template>
        <template #action="{ row }">
          <el-link
            type="primary"
            :underline="false"
            @click="router.push(`/customer/tenants/${row.id}`)"
            >{{ $t('详情') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm
            v-if="row.status !== 2"
            :title="$t('确认冻结该租户？')"
            @confirm="doFreeze(row, true)"
          >
            <template #reference
              ><el-link
                v-permission="'admin:tenants::freeze:post'"
                type="danger"
                :underline="false"
                >{{ $t('冻结') }}</el-link
              ></template
            >
          </el-popconfirm>
          <el-link
            v-else
            v-permission="'admin:tenants::unfreeze:post'"
            type="success"
            :underline="false"
            @click="doFreeze(row, false)"
            >{{ $t('解冻') }}</el-link
          >
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { editionHas } from '#/console/edition';
  import { useRoute, useRouter } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListTenants,
    adminFreezeTenant,
    adminUnfreezeTenant,
    fmtTime,
    TENANT_STATUS,
    tenantTypeText,
    realNameStatusText,
    realNameStatusTag
  } from '@/api/smart/finance';
  import { listAdmins } from '@/api/smart/admin-system';
  import {
    listCustomerGroups,
    listTenantProfiles,
    type CustomerGroup
  } from '@/api/smart/crm';

  defineOptions({ name: 'AdminTenants' });

  const { t } = useI18n();

  const route = useRoute();
  const router = useRouter();
  const tableRef = ref<any>(null);
  const where = reactive<{
    name?: string;
    sales_admin_id?: number;
    group_id?: number;
    status?: number;
  }>({});
  // 从分组页「客户数」点进来带 group_id
  if (route.query.group_id !== undefined) {
    where.group_id = Number(route.query.group_id);
  }

  const admins = ref<any[]>([]);
  const groups = ref<CustomerGroup[]>([]);
  onMounted(async () => {
    try {
      admins.value = (await listAdmins({ page: 1, limit: 200 })).list;
    } catch {
      /* 无权限看管理员列表时下拉留空即可 */
    }
    try {
      groups.value = await listCustomerGroups();
    } catch {
      /* ignore */
    }
  });

  const allColumns = (): Columns => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { columnKey: 'name', label: t('租户名称'), minWidth: 140, slot: 'name' },
    {
      prop: 'contact_name',
      label: t('联系人'),
      width: 110,
      formatter: (r: any) => r.contact_name || '-'
    },
    {
      prop: 'tenant_type',
      label: t('类型'),
      width: 80,
      align: 'center',
      formatter: (r: any) => tenantTypeText(r.tenant_type)
    },
    { columnKey: 'group', label: t('分组'), slot: 'group', width: 110 },
    { columnKey: 'sales', label: t('销售'), slot: 'sales', width: 100 },
    {
      columnKey: 'realname',
      label: t('实名'),
      slot: 'realname',
      width: 90,
      align: 'center'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('注册时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 130,
      align: 'center',
      slot: 'action'
    }
  ];
  // 实名只进商业版：社区版里每个租户都是「未实名」，这一列没意义
  const columns = computed<Columns>(() =>
    allColumns().filter(
      (c) => c.columnKey !== 'realname' || editionHas('realname')
    )
  );

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      // 空值剔除交给 pageList；但 0（未分配/未分组）是有效筛选，得留住
      const q: Record<string, unknown> = { page, limit, name: where.name };
      if (where.sales_admin_id !== undefined && where.sales_admin_id !== null) {
        q.sales_admin_id = String(where.sales_admin_id);
      }
      if (where.group_id !== undefined && where.group_id !== null) {
        q.group_id = String(where.group_id);
      }
      if (where.status !== undefined && where.status !== null) {
        q.status = where.status;
      }
      const res = await adminListTenants(q);
      // 补销售/分组两列（列表 proto 没这些字段，批量按 id 取，取不到不影响列表）
      try {
        const ids = (res.list as any[]).map((r) => r.id).filter(Boolean);
        const map = ids.length ? await listTenantProfiles(ids) : {};
        for (const r of res.list as any[]) r._crm = map?.[String(r.id)] || null;
      } catch {
        /* ignore */
      }
      return res;
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const doFreeze = (row: any, freeze: boolean) =>
    (freeze ? adminFreezeTenant : adminUnfreezeTenant)(row.id)
      .then(() => {
        KitMessage.success(freeze ? t('已冻结') : t('已解冻'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
</script>

<style scoped>
  .muted {
    color: var(--el-text-color-placeholder);
  }
</style>

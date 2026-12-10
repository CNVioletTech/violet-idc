<!-- API 日志：开放供货 API 的调用流水（按 key / 租户 / 结果筛） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button type="primary" @click="$router.push('/customer/open-api')">{{
        $t('管理 API Key')
      }}</el-button>
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['reload', 'size']"
        :row-class-name="rowClass"
        cache-key="LogApi"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.result"
            :numeric="false"
            :options="RESULT_TABS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.method"
              :placeholder="$t('方法')"
              clearable
              style="width: 110px"
              @change="reload"
            >
              <el-option
                v-for="m in ['GET', 'POST', 'PUT', 'DELETE']"
                :key="m"
                :label="m"
                :value="m"
              />
            </el-select>
            <el-input
              v-model="where.key_code"
              clearable
              :placeholder="$t('Key 标识')"
              style="width: 160px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-input
              v-model="where.keyword"
              clearable
              :placeholder="$t('路径 / IP / 租户')"
              style="width: 200px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
          </el-space>
        </template>
        <template #tenant="{ row }">
          <el-link
            v-if="row.tenant_id"
            type="primary"
            :underline="false"
            @click="$router.push(`/customer/tenants/${row.tenant_id}`)"
          >
            {{ row.tenant_name || '#' + row.tenant_id }}
          </el-link>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #method="{ row }">
          <el-tag
            size="small"
            :type="(METHOD_TYPE[row.method] as any) || 'info'"
            effect="plain"
            >{{ row.method }}</el-tag
          >
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="isOk(row) ? 'success' : 'danger'">
            {{ row.status_code
            }}<template v-if="row.biz_code"> / {{ row.biz_code }}</template>
          </el-tag>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, reactive, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listApiCallLogs, type ApiCallLog } from '@/api/smart/admin-system';

  defineOptions({ name: 'LogApi' });

  const { t: tr } = useI18n();
  const tableRef = ref<any>(null);
  const where = reactive<{
    result?: string;
    method?: string;
    key_code?: string;
    keyword?: string;
  }>({});
  const METHOD_TYPE: Record<string, string> = {
    GET: 'success',
    POST: 'primary',
    PUT: 'warning',
    DELETE: 'danger'
  };
  // 结果页签：值和接口的 result 参数一致
  const RESULT_TABS = { ok: '成功', error: '失败' };
  const isOk = (r: ApiCallLog) =>
    r.status_code >= 200 && r.status_code < 300 && !r.biz_code;
  const rowClass = ({ row }: any) => (row && !isOk(row) ? 'al-failed' : '');

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 80, align: 'center' },
    { prop: 'key_code', label: tr('Key 标识'), width: 150 },
    { columnKey: 'tenant', label: tr('租户'), slot: 'tenant', width: 150 },
    {
      columnKey: 'method',
      label: tr('方法'),
      slot: 'method',
      width: 90,
      align: 'center'
    },
    { prop: 'path', label: tr('路径'), minWidth: 260 },
    {
      columnKey: 'status',
      label: tr('HTTP / 业务码'),
      slot: 'status',
      width: 120,
      align: 'center'
    },
    { prop: 'duration_ms', label: tr('耗时(ms)'), width: 90, align: 'right' },
    { prop: 'client_ip', label: 'IP', width: 140 },
    { prop: 'created_at', label: tr('时间'), width: 160 }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listApiCallLogs({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.result = undefined;
    where.method = undefined;
    where.key_code = undefined;
    where.keyword = undefined;
    reload();
  };
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) tableRef.value?.reload?.();
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  // 失败的整行浅红。选择器要比 Element 表格的悬停底色长，否则盖不过
  :deep(.el-table__body tr.el-table__row.al-failed > td.el-table__cell) {
    background: var(--el-color-danger-light-9);
  }
  :deep(.el-table__body tr.el-table__row.al-failed:hover > td.el-table__cell) {
    background: var(--el-color-danger-light-8);
  }
</style>

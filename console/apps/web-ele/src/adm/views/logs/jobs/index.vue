<!-- 定时任务日志：所有后台任务的每一次执行（出账、扣费、提醒、同步…） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button type="primary" @click="$router.push('/platform/billing-jobs')">{{
        $t('任务管理 / 手动补跑')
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
        cache-key="LogJobs"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="STATUS_TABS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.name"
              :placeholder="$t('任务')"
              clearable
              filterable
              style="width: 200px"
              @change="reload"
            >
              <el-option
                v-for="j in jobs"
                :key="j.name"
                :label="j.title || j.name"
                :value="j.name"
              />
            </el-select>
            <el-select
              v-model="where.trigger"
              :placeholder="$t('触发方式')"
              clearable
              style="width: 120px"
              @change="reload"
            >
              <el-option :label="$t('定时调度')" value="cron" />
              <el-option :label="$t('手动补跑')" value="manual" />
            </el-select>
            <el-input
              v-model="where.keyword"
              clearable
              :placeholder="$t('执行说明')"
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
        <template #job="{ row }">
          <span>{{ jobTitle(row.job_name) }}</span>
          <kit-text
            v-if="jobTitle(row.job_name) !== row.job_name"
            type="placeholder"
            size="xs"
          >
            {{ row.job_name }}
          </kit-text>
        </template>
        <template #trigger="{ row }">
          {{ row.trigger === 'manual' ? $t('手动补跑') : $t('定时调度') }}
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="statusTag(row.status)">{{
            statusText(row.status)
          }}</el-tag>
        </template>
        <template #message="{ row }">
          <span :class="{ 'jb-err': row.status === 2 }">{{
            row.message || '-'
          }}</span>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, reactive, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listJobRunLogs } from '@/api/smart/admin-system';
  import { listBillingJobs, type BillingJob } from '@/api/smart/admin-ops';

  defineOptions({ name: 'LogJobs' });

  const { t: tr } = useI18n();
  const tableRef = ref<any>(null);
  const jobs = ref<BillingJob[]>([]);
  const where = reactive<{
    name?: string;
    status?: number;
    trigger?: string;
    keyword?: string;
  }>({});

  const jobTitle = (name: string) =>
    jobs.value.find((j) => j.name === name)?.title || name;
  const statusText = (s: number) =>
    ({ 1: tr('成功'), 2: tr('失败'), 3: tr('跳过') })[s] || String(s);
  // 结果页签：值和接口的 status 参数一致
  const STATUS_TABS = { 1: '成功', 2: '失败', 3: '跳过' };
  const statusTag = (s: number): any =>
    ({ 1: 'success', 2: 'danger', 3: 'info' })[s] || 'info';
  const rowClass = ({ row }: any) => (row?.status === 2 ? 'jb-failed' : '');

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 80, align: 'center' },
    { columnKey: 'job', label: tr('任务'), slot: 'job', minWidth: 220 },
    {
      columnKey: 'trigger',
      label: tr('触发'),
      slot: 'trigger',
      width: 100,
      align: 'center'
    },
    {
      columnKey: 'status',
      label: tr('结果'),
      slot: 'status',
      width: 80,
      align: 'center'
    },
    { prop: 'duration_ms', label: tr('耗时(ms)'), width: 100, align: 'right' },
    {
      columnKey: 'message',
      label: tr('执行说明'),
      slot: 'message',
      minWidth: 300
    },
    { prop: 'started_at', label: tr('开始'), width: 160 },
    { prop: 'finished_at', label: tr('结束'), width: 160 }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listJobRunLogs({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.name = undefined;
    where.status = undefined;
    where.trigger = undefined;
    where.keyword = undefined;
    reload();
  };
  onMounted(async () => {
    try {
      jobs.value = (await listBillingJobs()).list;
    } catch {
      /* 任务清单拉不到只影响下拉里的中文名 */
    }
  });
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) tableRef.value?.reload?.();
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  .jb-err {
    color: var(--el-color-danger);
  }
  // 失败的整行浅红。选择器要比 Element 表格的悬停底色长，否则盖不过
  :deep(.el-table__body tr.el-table__row.jb-failed > td.el-table__cell) {
    background: var(--el-color-danger-light-9);
  }
  :deep(.el-table__body tr.el-table__row.jb-failed:hover > td.el-table__cell) {
    background: var(--el-color-danger-light-8);
  }
</style>

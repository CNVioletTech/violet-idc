<!-- 用量记录（按登录身份切换管理端/用户端接口） -->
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
        cache-key="UsageRecords"
      >
        <template #toolbar>
          <el-input
            v-model="where.metric_code"
            :placeholder="$t('指标编码，如 cpu_hours')"
            clearable
            style="width: 200px"
            @keyup.enter="reload"
            @clear="reload"
          />
          <el-button type="primary" style="margin-left: 8px" @click="reload"
            >{{ $t('查询') }}</el-button
          >
          <el-button v-if="isAdmin" type="success" @click="openReport"
            >{{ $t('上报用量') }}</el-button
          >
        </template>
        <template #usage="{ row }">
          <span class="num-cell">{{ row.usage_value }}</span>
        </template>
        <template #billing="{ row }">
          <el-tag
            size="small"
            :type="row.billing_status === 2 ? 'success' : 'warning'"
          >
            {{ row.billing_status === 2 ? t('已计费') : t('未计费') }}
          </el-tag>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 手工上报用量（写入未计费记录，由按量计费任务扣费出账） -->
    <kit-modal v-model="reportVisible" :title="$t('上报用量')" width="480px">
      <el-form label-width="100px">
        <el-form-item :label="$t('服务实例')" required>
          <el-select
            v-model="reportForm.service_instance_id"
            filterable
            style="width: 280px"
            :placeholder="$t('选择运行中的实例')"
          >
            <el-option
              v-for="i in instOptions"
              :key="i.id"
              :value="i.id"
              :label="`#${i.id} ${i.name}`"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('指标编码')" required>
          <el-input
            v-model="reportForm.metric_code"
            :placeholder="$t('如 cpu_hours / bandwidth_gb')"
            style="width: 200px"
          />
        </el-form-item>
        <el-form-item :label="$t('指标名称')" required>
          <el-input
            v-model="reportForm.metric_name"
            :placeholder="$t('如 CPU 小时')"
            style="width: 200px"
          />
        </el-form-item>
        <el-form-item :label="$t('用量值')" required>
          <el-input-number
            v-model="reportForm.usage_value"
            :min="0.0001"
            :precision="4"
            controls-position="right"
          />
        </el-form-item>
        <el-form-item :label="$t('单位')" required>
          <el-input
            v-model="reportForm.unit"
            :placeholder="$t('如 小时 / GB')"
            style="width: 120px"
          />
        </el-form-item>
        <el-form-item :label="$t('计量区间')" required>
          <el-date-picker
            v-model="reportForm.range"
            type="datetimerange"
            start-placeholder="开始"
            end-placeholder="结束"
            style="width: 320px"
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input v-model="reportForm.remark" style="width: 280px" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="reportVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="reporting" @click="submitReport"
          >{{ $t('上报') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { getLoginMode } from '@/utils/login-mode';
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListUsageRecords,
    listMyUsageRecords,
    adminCreateUsageRecord,
    adminListInstances,
    fmtTime
  } from '@/api/smart/finance';
  defineOptions({ name: 'UsageRecords' });

  const { t } = useI18n();
  const isAdmin = getLoginMode() !== 'user';
  const tableRef = ref<any>(null);
  const where = reactive<{ metric_code?: string }>({});
  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    ...(isAdmin
      ? [
          {
            prop: 'tenant_name',
            label: t('租户'),
            width: 110,
            formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
          }
        ]
      : []),
    {
      prop: 'service_instance_name',
      label: t('服务实例'),
      minWidth: 180,
      formatter: (r: any) =>
        r.service_instance_name || `#${r.service_instance_id}`
    },
    {
      prop: 'metric_name',
      label: t('指标'),
      width: 120,
      formatter: (r: any) => r.metric_name || r.metric_code
    },
    {
      prop: 'usage_value',
      label: t('用量'),
      width: 110,
      align: 'right',
      slot: 'usage'
    },
    {
      prop: 'unit',
      label: t('单位'),
      width: 70,
      align: 'center',
      formatter: (r: any) => r.unit || '-'
    },
    {
      columnKey: 'billing',
      label: t('计费状态'),
      slot: 'billing',
      width: 90,
      align: 'center'
    },
    {
      prop: 'usage_start',
      label: t('开始'),
      width: 165,
      formatter: (r: any) => fmtTime(r.usage_start)
    },
    {
      prop: 'usage_end',
      label: t('结束'),
      width: 165,
      formatter: (r: any) => fmtTime(r.usage_end)
    }
  ]);
  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await (isAdmin ? adminListUsageRecords : listMyUsageRecords)({
        page,
        limit,
        ...where
      });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  // ==================== 手工上报（管理端） ====================
  const reportVisible = ref(false);
  const reporting = ref(false);
  const instOptions = ref<any[]>([]);
  const reportForm = reactive<any>({
    service_instance_id: undefined,
    metric_code: '',
    metric_name: '',
    usage_value: 1,
    unit: '',
    range: [] as Date[],
    remark: ''
  });
  const openReport = async () => {
    Object.assign(reportForm, {
      service_instance_id: undefined,
      metric_code: '',
      metric_name: '',
      usage_value: 1,
      unit: '',
      range: [],
      remark: ''
    });
    reportVisible.value = true;
    try {
      const d = await adminListInstances({ page: 1, limit: 100, status: 1 });
      instOptions.value = d.list;
    } catch {
      instOptions.value = [];
    }
  };
  const submitReport = () => {
    const [start, end] = reportForm.range || [];
    if (
      !reportForm.service_instance_id ||
      !reportForm.metric_code ||
      !reportForm.metric_name ||
      !reportForm.unit ||
      !start ||
      !end
    ) {
      KitMessage.warning(t('请完整填写必填项'));
      return;
    }
    reporting.value = true;
    adminCreateUsageRecord({
      service_instance_id: reportForm.service_instance_id,
      metric_code: reportForm.metric_code.trim(),
      metric_name: reportForm.metric_name.trim(),
      usage_value: String(reportForm.usage_value),
      unit: reportForm.unit.trim(),
      usage_start: new Date(start).toISOString(),
      usage_end: new Date(end).toISOString(),
      remark: reportForm.remark || undefined
    })
      .then(() => {
        reportVisible.value = false;
        KitMessage.success(t('已上报'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('上报失败')))
      .finally(() => (reporting.value = false));
  };
</script>

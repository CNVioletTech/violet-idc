<!-- 运营洞察（管理端）：闲置资源清单 + 可升配增收线索 -->
<template>
  <kit-page>
    <!-- 概览 -->
    <smart-stat-grid :items="statCards" :loading="loading" />

    <kit-card style="margin-top: 4px">
      <template #header>
        <div class="oi-head">
          <span>{{ $t('优化建议清单') }}</span>
          <el-radio-group v-model="filterType" size="small" @change="load">
            <el-radio-button value="">{{ $t('全部') }}</el-radio-button>
            <el-radio-button value="upsize">{{
              $t('可升配(增收)')
            }}</el-radio-button>
            <el-radio-button value="idle">{{ $t('疑似闲置') }}</el-radio-button>
            <el-radio-button value="downsize">{{
              $t('可降配')
            }}</el-radio-button>
            <el-radio-button value="traffic">{{
              $t('流量预警')
            }}</el-radio-button>
          </el-radio-group>
        </div>
      </template>
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
        :title="
          $t(
            '「可升配」是主动联系客户的增收线索；「疑似闲置」需关注流失风险，可主动回访'
          )
        "
      />
      <el-table :data="list" v-loading="loading" border>
        <el-table-column :label="$t('类型')" width="110" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="(ADVICE_TYPE[row.type]?.type as any) || 'info'"
            >
              {{ ADVICE_TYPE[row.type]?.text || row.type }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="tenant_name"
          :label="$t('客户')"
          width="130"
          :formatter="(r: any) => r.tenant_name || `#${r.tenant_id}`"
        />
        <el-table-column
          prop="instance_name"
          :label="$t('实例')"
          min-width="180"
          show-overflow-tooltip
        />
        <el-table-column
          prop="detail"
          :label="$t('依据')"
          min-width="260"
          show-overflow-tooltip
        />
        <el-table-column :label="$t('月增收')" width="100" align="right">
          <template #default="{ row }">
            <span v-if="Number(row.estimated_revenue) > 0" class="oi-revenue"
              >{{ curSymbol }}{{ row.estimated_revenue }}</span
            >
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column :label="$t('客户可省')" width="100" align="right">
          <template #default="{ row }">
            <span v-if="Number(row.estimated_saving) > 0"
              >{{ curSymbol }}{{ row.estimated_saving }}</span
            >
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="created_at"
          :label="$t('发现时间')"
          width="165"
          :formatter="(r: any) => fmtTime(r.created_at)"
        />
      </el-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { useI18n } from '#/admin/kit';
  import { ref, computed, onMounted } from 'vue';
  import { Monitor, TrendCharts, Box, Odometer } from '@element-plus/icons-vue';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import { ADVICE_TYPE } from '@/api/smart/market';
  import { fmtTime } from '@/api/smart/finance';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'AdminOpsInsight' });

  const { t } = useI18n();

  // 初值为 true：首屏在请求发出前就该是加载态，否则统计卡会先闪一下 0 / ¥0.00 再跳成真实值
  const loading = ref(true);
  const summary = ref<any>({});

  const statCards = computed<StatItem[]>(() => [
    {
      label: t('监控中实例'),
      value: summary.value.monitored_instances ?? 0,
      unit: t('台'),
      icon: Monitor,
      tone: 'primary',
      sub: t('已接入利用率采集')
    },
    {
      // 平台侧最该盯的数：主动联系客户就能拿到的钱
      label: t('可升配增收线索'),
      value: `${curSymbol.value}${summary.value.potential_revenue ?? '0.00'}`,
      unit: t('/月'),
      icon: TrendCharts,
      tone: 'warning',
      emphasis: true,
      sub: t('{v1} 台负载偏高', { v1: summary.value.upsize_count ?? 0 })
    },
    {
      label: t('闲置/可降配资源'),
      value:
        (summary.value.idle_count ?? 0) + (summary.value.downsize_count ?? 0),
      unit: t('台'),
      icon: Box,
      tone: 'info',
      sub: t('客户侧可省 {cur}{v1}/月', {
        cur: curSymbol.value,
        v1: summary.value.potential_saving ?? '0.00'
      })
    },
    {
      label: t('流量预警'),
      value: summary.value.traffic_count ?? 0,
      unit: t('台'),
      icon: Odometer,
      tone: 'danger',
      emphasis: (summary.value.traffic_count ?? 0) > 0,
      sub: t('可推荐流量包')
    }
  ]);
  const list = ref<any[]>([]);
  const filterType = ref('');

  const load = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/insight/advices', {
        params: filterType.value ? { type: filterType.value } : {}
      });
      list.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } finally {
      loading.value = false;
    }
  };

  onMounted(async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/insight/summary');
      if (r.data.code === 0 && r.data.data) summary.value = r.data.data;
    } catch {
      /* 忽略 */
    }
    load();
  });
</script>

<style lang="scss" scoped>
  .oi-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }

  // 表格里的"月增收"列：增收是运营要主动跟进的信号，给它颜色
  .oi-revenue {
    color: var(--el-color-warning);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
</style>

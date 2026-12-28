<!-- 客户健康分与流失预警（管理端） -->
<template>
  <kit-page>
    <!-- 概览 -->
    <smart-stat-grid :items="statCards" :loading="loading" />

    <kit-card style="margin-top: 4px">
      <template #header>
        <div class="hs-head">
          <span>{{ $t('客户健康清单') }}</span>
          <el-radio-group v-model="risk" size="small" @change="load">
            <el-radio-button value="">{{ $t('全部') }}</el-radio-button>
            <el-radio-button value="3">{{ $t('高风险') }}</el-radio-button>
            <el-radio-button value="2">{{ $t('观察') }}</el-radio-button>
            <el-radio-button value="1">{{ $t('健康') }}</el-radio-button>
          </el-radio-group>
        </div>
      </template>
      <el-alert
        v-if="summary.proxy_hint && summary.proxy_hint.count > 0"
        type="warning"
        :closable="false"
        show-icon
        style="margin-bottom: 10px"
        :title="$t('检测到前置 CDN/负载均衡但未配置可信网段：24 小时内 {v1} 次请求的来源 IP 被记成了代理节点（最近一次对端 {v2}）。请把 CDN 回源节点网段填入 /opt/smart/.env 的 TRUSTED_PROXY_CIDRS 并重启 web，否则登录限流、审计和风控看到的都是代理 IP。', { v1: summary.proxy_hint.count, v2: summary.proxy_hint.last_peer })"
      />
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
        :title="$t('健康分基于用量趋势、逾期次数、临期未续、工单评价、余额与登录活跃度综合计算，每日更新')"
      />
      <el-table :data="list" v-loading="loading" border>
        <el-table-column :label="$t('健康分')" width="100" align="center">
          <template #default="{ row }">
            <span class="hs-score" :class="scoreClass(row.risk_level)">{{
              row.score
            }}</span>
          </template>
        </el-table-column>
        <el-table-column :label="$t('风险')" width="90" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="(RISK[row.risk_level]?.type as any) || 'info'"
            >
              {{ RISK[row.risk_level]?.text || row.risk_level }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="tenant_name"
          :label="$t('客户')"
          width="140"
          show-overflow-tooltip
          :formatter="(r: any) => r.tenant_name || `#${r.tenant_id}`"
        />
        <el-table-column :label="$t('风险归因')" min-width="300">
          <template #default="{ row }">
            <el-tag
              v-for="f in parseFactors(row.factors)"
              :key="f.factor"
              size="small"
              effect="plain"
              type="danger"
              style="margin: 2px 4px 2px 0"
            >
              {{ f.label }} ({{ f.delta }})
            </el-tag>
            <span
              v-if="!parseFactors(row.factors).length"
              style="color: var(--el-text-color-placeholder)"
              >{{ $t('无扣分项') }}</span
            >
          </template>
        </el-table-column>
        <el-table-column
          prop="suggestion"
          :label="$t('建议动作')"
          min-width="220"
          show-overflow-tooltip
        />
        <el-table-column :label="$t('操作')" width="150" align="center">
          <template #default="{ row }">
            <el-link type="primary" :underline="false" @click="showTrend(row)"
              >{{ $t('走势') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="
                $t(
                  '将创建一张高优先级回访工单，只有后台看得到，客户看不到。确认？'
                )
              "
              width="260"
              @confirm="followUp(row)"
            >
              <template #reference
                ><el-link type="warning" :underline="false"
                  >{{ $t('建回访工单') }}</el-link
                ></template
              >
            </el-popconfirm>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty :image-size="60" :description="emptyText" />
        </template>
      </el-table>
    </kit-card>

    <!-- 走势 -->
    <kit-modal
      v-model="trendVisible"
      :title="t('{v1} · 健康分走势', { v1: trendName })"
      width="600px"
    >
      <v-chart
        v-if="trendPoints.length"
        :option="trendOption"
        autoresize
        style="height: 260px"
      />
      <el-empty v-else :description="$t('暂无历史数据（每日生成一条快照）')" />
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    Odometer,
    WarnTriangleFilled,
    View,
    CircleCheckFilled
  } from '@element-plus/icons-vue';
  import { use } from 'echarts/core';
  import type { EChartsCoreOption } from 'echarts/core';
  import { CanvasRenderer } from 'echarts/renderers';
  import { LineChart } from 'echarts/charts';
  import { TooltipComponent, GridComponent } from 'echarts/components';
  import VChart from 'vue-echarts';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'AdminCustomerHealth' });

  const { t } = useI18n();

  use([CanvasRenderer, LineChart, TooltipComponent, GridComponent]);

  const RISK: Record<number, { text: string; type: string }> = {
    1: { text: '健康', type: 'success' },
    2: { text: '观察', type: 'warning' },
    3: { text: '高风险', type: 'danger' }
  };

  // 初值为 true：首屏在请求发出前就该是加载态，否则统计卡会先闪一下 0 分 / 0 户再跳成真实值
  const loading = ref(true);
  const summary = ref<any>({});
  const list = ref<any[]>([]);
  const risk = ref('3');
  const trendVisible = ref(false);
  const trendName = ref('');
  const trendPoints = ref<{ date: string; score: number }[]>([]);

  const statCards = computed<StatItem[]>(() => [
    {
      label: t('平均健康分'),
      value: summary.value.avg_score ?? 0,
      unit: t('分'),
      icon: Odometer,
      tone: 'primary',
      sub: t('统计日 {v1}', { v1: summary.value.computed_on || '-' })
    },
    {
      label: t('高风险客户'),
      value: summary.value.high_risk ?? 0,
      unit: t('户'),
      icon: WarnTriangleFilled,
      tone: 'danger',
      emphasis: true,
      sub: t('建议尽快跟进')
    },
    {
      label: t('观察客户'),
      value: summary.value.watch ?? 0,
      unit: t('户'),
      icon: View,
      tone: 'warning',
      emphasis: true
    },
    {
      label: t('健康客户'),
      value: summary.value.healthy ?? 0,
      unit: t('户'),
      icon: CircleCheckFilled,
      tone: 'success',
      emphasis: true
    }
  ]);

  // 空态文案跟随筛选，避免「没有高风险客户」被误读成没数据
  const emptyText = computed(
    () =>
      ({
        '1': t('当前筛选下暂无健康客户'),
        '2': t('当前没有需要观察的客户'),
        '3': t('当前没有高风险客户')
      })[risk.value] || t('暂无健康分数据，系统每日更新')
  );

  const scoreClass = (r: number) =>
    r === 3 ? 'hs-danger' : r === 2 ? 'hs-warn' : 'hs-ok';
  const parseFactors = (raw: string) => {
    try {
      return JSON.parse(raw || '[]') as {
        factor: string;
        label: string;
        delta: number;
      }[];
    } catch {
      return [];
    }
  };

  const trendOption = computed<EChartsCoreOption>(() => ({
    tooltip: { trigger: 'axis' },
    grid: { left: 45, right: 20, top: 20, bottom: 30 },
    xAxis: { type: 'category', data: trendPoints.value.map((p) => p.date) },
    yAxis: { type: 'value', max: 100 },
    series: [
      {
        name: t('健康分'),
        type: 'line',
        smooth: true,
        data: trendPoints.value.map((p) => p.score)
      }
    ]
  }));

  const load = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/health/scores', {
        params: risk.value ? { risk: risk.value } : {}
      });
      list.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } finally {
      loading.value = false;
    }
  };

  const showTrend = async (row: any) => {
    trendName.value = row.tenant_name || `#${row.tenant_id}`;
    trendVisible.value = true;
    const r = await request.get<ApiResult<any>>(
      `/v1/admin/health/tenants/${row.tenant_id}/trend`
    );
    trendPoints.value =
      r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
  };

  const followUp = async (row: any) => {
    const r = await request.post<ApiResult<any>>(
      `/v1/admin/health/tenants/${row.tenant_id}/follow-up`,
      {}
    );
    if (r.data.code === 0)
      KitMessage.success(t('已创建回访工单 {v1}', { v1: r.data.data?.ticket_no || '' }));
    else KitMessage.error(r.data.message);
  };

  onMounted(async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/health/summary');
      if (r.data.code === 0 && r.data.data) summary.value = r.data.data;
    } catch {
      /* 忽略 */
    }
    load();
  });
</script>

<style lang="scss" scoped>
  .hs-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  .hs-score {
    font-size: 17px;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .hs-danger {
    color: var(--el-color-danger);
  }
  .hs-warn {
    color: var(--el-color-warning);
  }
  .hs-ok {
    color: var(--el-color-success);
  }
</style>

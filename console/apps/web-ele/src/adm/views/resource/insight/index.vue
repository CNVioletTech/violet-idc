<!-- 资源洞察（用户端）：利用率趋势 + 优化建议 -->
<template>
  <kit-page>
    <smart-stat-grid :items="statCards" :loading="loading" />

    <!-- 优化建议 -->
    <kit-card v-loading="loading">
      <template #header>
        <div class="ins-head">
          <span>{{ $t('优化建议') }}</span>
          <kit-text type="placeholder" size="xs">{{
            $t('基于近期实际利用率生成，每日更新')
          }}</kit-text>
        </div>
      </template>

      <el-empty
        v-if="!loading && !advices.length"
        :description="$t('暂无优化建议，资源配置合理')"
      />

      <div v-for="a in advices" :key="a.id" class="ins-advice">
        <div class="ins-advice-main">
          <div class="ins-advice-title">
            <el-tag
              size="small"
              :type="(ADVICE_TYPE[a.type]?.type as any) || 'info'"
            >
              {{ ADVICE_TYPE[a.type]?.text || a.type }}
            </el-tag>
            <span>{{ a.title }}</span>
          </div>
          <div class="ins-advice-detail">{{ a.detail }}</div>
          <div class="ins-advice-money">
            <span v-if="Number(a.estimated_saving) > 0" class="ins-saving">
              预计每月可省 {{ curSymbol }}{{ a.estimated_saving }}
            </span>
            <el-link type="primary" :underline="false" @click="showTrend(a)">{{
              $t('查看利用率趋势')
            }}</el-link>
          </div>
        </div>
        <div class="ins-advice-op">
          <el-button
            v-if="a.type === 'upsize' || a.type === 'traffic'"
            type="primary"
            size="small"
            @click="goInstance(a)"
            >{{ $t('去升配') }}</el-button
          >
          <el-button v-else size="small" @click="goInstance(a)">{{
            $t('查看实例')
          }}</el-button>
          <el-popconfirm
            :title="$t('忽略后该建议不再展示')"
            @confirm="ignore(a)"
          >
            <template #reference
              ><el-button size="small" text>{{
                $t('忽略')
              }}</el-button></template
            >
          </el-popconfirm>
        </div>
      </div>
    </kit-card>

    <!-- 利用率趋势 -->
    <kit-card
      v-if="trendVisible"
      v-loading="trendLoading"
      style="margin-top: 12px"
    >
      <template #header>
        <div class="ins-head">
          <span>{{ trendTitle }} · 利用率趋势</span>
          <el-radio-group v-model="hours" size="small" @change="loadTrend">
            <el-radio-button :value="24">{{ $t('24小时') }}</el-radio-button>
            <el-radio-button :value="72">{{ $t('3天') }}</el-radio-button>
            <el-radio-button :value="336">{{ $t('14天') }}</el-radio-button>
          </el-radio-group>
        </div>
      </template>
      <v-chart
        v-if="points.length"
        :option="chartOption"
        autoresize
        style="height: 300px"
      />
      <el-empty
        v-else-if="!trendLoading"
        :description="$t('该实例暂无采样数据（需已通过自动开通并等待采集）')"
      />
      <div v-else style="height: 300px"></div>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { useRouter } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import { use } from 'echarts/core';
  import type { EChartsCoreOption } from 'echarts/core';
  import { CanvasRenderer } from 'echarts/renderers';
  import { LineChart } from 'echarts/charts';
  import {
    TooltipComponent,
    LegendComponent,
    GridComponent
  } from 'echarts/components';
  import VChart from 'vue-echarts';
  import {
    Opportunity,
    Wallet,
    TrendCharts,
    Monitor
  } from '@element-plus/icons-vue';
  import {
    listMyAdvices,
    updateAdvice,
    instanceMetrics,
    ADVICE_TYPE,
    type OptimizationAdvice,
    type MetricPoint
  } from '@/api/smart/market';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'ResourceInsight' });

  const { t } = useI18n();

  use([
    CanvasRenderer,
    LineChart,
    TooltipComponent,
    LegendComponent,
    GridComponent
  ]);

  const router = useRouter();
  const loading = ref(false);
  const advices = ref<OptimizationAdvice[]>([]);
  const trendVisible = ref(false);
  const trendTitle = ref('');
  const currentInstance = ref(0);
  const hours = ref(72);
  const points = ref<MetricPoint[]>([]);
  const trendLoading = ref(false);

  // 建议列表本身看不出"总共能省多少"，先给结论再给清单
  const statCards = computed<StatItem[]>(() => {
    const saving = advices.value.reduce(
      (s, a) => s + Number(a.estimated_saving || 0),
      0
    );
    const savingCount = advices.value.filter(
      (a) => Number(a.estimated_saving) > 0
    ).length;
    const riskCount = advices.value.filter(
      (a) => a.type === 'upsize' || a.type === 'traffic'
    ).length;
    const instanceCount = new Set(
      advices.value.map((a) => a.service_instance_id)
    ).size;
    return [
      {
        label: t('待处理建议'),
        value: advices.value.length,
        unit: t('条'),
        icon: Opportunity,
        tone: 'primary',
        sub: t('每日更新')
      },
      {
        label: t('预计每月可省'),
        value: `${curSymbol.value}${saving.toFixed(2)}`,
        icon: Wallet,
        tone: 'success',
        emphasis: true,
        sub: t('{v1} 条降本建议', { v1: savingCount })
      },
      {
        label: t('性能/流量风险'),
        value: riskCount,
        unit: t('条'),
        icon: TrendCharts,
        tone: 'warning',
        emphasis: riskCount > 0,
        sub: t('负载偏高或流量将超额')
      },
      {
        label: t('涉及实例'),
        value: instanceCount,
        unit: t('台'),
        icon: Monitor,
        tone: 'info',
        sub: t('去实例列表处理'),
        to: '/resource/instances'
      }
    ];
  });

  const chartOption = computed<EChartsCoreOption>(() => ({
    tooltip: { trigger: 'axis' },
    legend: { data: ['CPU %', '内存 %', '流量配额 %'] },
    grid: { left: 50, right: 20, top: 40, bottom: 30 },
    xAxis: { type: 'category', data: points.value.map((p) => p.at) },
    yAxis: { type: 'value', max: 100 },
    series: [
      {
        name: 'CPU %',
        type: 'line',
        smooth: true,
        data: points.value.map((p) => p.cpu)
      },
      {
        name: t('内存 %'),
        type: 'line',
        smooth: true,
        data: points.value.map((p) => p.mem)
      },
      {
        name: t('流量配额 %'),
        type: 'line',
        smooth: true,
        data: points.value.map((p) => p.traffic_percent)
      }
    ]
  }));

  const load = async () => {
    loading.value = true;
    try {
      advices.value = await listMyAdvices();
    } finally {
      loading.value = false;
    }
  };

  const loadTrend = async () => {
    if (!currentInstance.value) return;
    trendLoading.value = true;
    try {
      points.value = await instanceMetrics(currentInstance.value, hours.value);
    } finally {
      trendLoading.value = false;
    }
  };

  const showTrend = (a: OptimizationAdvice) => {
    currentInstance.value = a.service_instance_id;
    trendTitle.value =
      a.instance_name || t('实例 #{v1}', { v1: a.service_instance_id });
    trendVisible.value = true;
    loadTrend();
  };

  const ignore = (a: OptimizationAdvice) =>
    updateAdvice(a.id, 3)
      .then(() => {
        KitMessage.success(t('已忽略'));
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  const goInstance = (a: OptimizationAdvice) =>
    router.push(`/ecs/instances/${a.service_instance_id}`);

  onMounted(load);
</script>

<style lang="scss" scoped>
  .ins-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
  .ins-advice {
    display: flex;
    gap: 16px;
    align-items: flex-start;
    padding: 14px 0;
    border-bottom: 1px solid var(--el-border-color-lighter);

    &:last-child {
      border-bottom: none;
    }
  }
  .ins-advice-main {
    flex: 1;
    min-width: 0;
  }
  .ins-advice-title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 600;
  }
  .ins-advice-detail {
    margin-top: 6px;
    color: var(--el-text-color-regular);
    font-size: 13px;
    line-height: 1.7;
  }
  .ins-advice-money {
    margin-top: 6px;
    display: flex;
    align-items: center;
    gap: 14px;
    font-size: 13px;
  }
  .ins-saving {
    color: var(--el-color-success);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  // 不设 flex: none 时按钮会被长建议文案压扁换行
  .ins-advice-op {
    display: flex;
    flex: none;
    flex-direction: column;
    gap: 6px;
  }
</style>

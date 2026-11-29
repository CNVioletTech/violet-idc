<!-- 实例监控曲线页签：渠道实现了 MetricsHistorySource 才有 -->
<template>
  <div>
    <div style="margin-bottom: 10px">
      <el-radio-group
        v-model="mhFrame"
        size="small"
        @change="loadMetricsHistory"
      >
        <el-radio-button value="hour">{{ $t('1 小时') }}</el-radio-button>
        <el-radio-button value="day">{{ $t('1 天') }}</el-radio-button>
        <el-radio-button value="week">{{ $t('1 周') }}</el-radio-button>
        <el-radio-button value="month">{{ $t('1 月') }}</el-radio-button>
      </el-radio-group>
      <el-button
        size="small"
        style="margin-left: 8px"
        :loading="mhLoading"
        @click="loadMetricsHistory"
        >{{ $t('刷新') }}</el-button
      >
    </div>
    <template v-if="mhPoints.length">
      <kit-text v-if="rangeHint" type="placeholder" size="sm" class="mh-hint">{{
        rangeHint
      }}</kit-text>
      <!-- 两图一排；最后落单的一张独占一排（见 .mh-grid 的 CSS） -->
      <div class="mh-grid">
        <div v-for="c in charts" :key="c.key" class="mh-chart">
          <div class="mh-chart__title">{{ c.title }}</div>
          <v-chart :option="c.option" autoresize style="height: 240px" />
        </div>
      </div>
    </template>
    <el-empty
      v-else-if="!mhLoading"
      :description="$t('暂无采样数据（刚开通的实例需要等渠道积累一段）')"
    />
  </div>
</template>

<script setup lang="ts">
  import { ref, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { use } from 'echarts/core';
  import type { EChartsCoreOption } from 'echarts/core';
  import { CanvasRenderer } from 'echarts/renderers';
  import { LineChart, BarChart } from 'echarts/charts';
  import {
    TooltipComponent,
    LegendComponent,
    GridComponent
  } from 'echarts/components';
  import VChart from 'vue-echarts';
  import type {
    VmOpsApi,
    VMMetricPoint,
    VMTimeframe
  } from '@/api/smart/vm-ops';
  import { useTabActivate } from './shared';

  defineOptions({ name: 'InstanceMetricsTab' });

  // 与原页面相同的按需注册；重复调用 use 是幂等的
  use([
    BarChart,
    CanvasRenderer,
    LineChart,
    TooltipComponent,
    LegendComponent,
    GridComponent
  ]);

  const props = withDefaults(
    defineProps<{
      instanceId: number;
      instanceName?: string;
      caps: Partial<Record<string, boolean>>;
      api: VmOpsApi;
      active?: boolean;
    }>(),
    { active: true }
  );
  defineEmits<{ (e: 'changed'): void }>();

  const { t } = useI18n();

  const mhFrame = ref<VMTimeframe>('hour');
  const mhPoints = ref<VMMetricPoint[]>([]);
  const mhLoading = ref(false);
  const loadMetricsHistory = () => {
    mhLoading.value = true;
    props.api
      .getMetricsHistory(props.instanceId, mhFrame.value)
      .then((l) => (mhPoints.value = l))
      .catch((e: Error) => {
        mhPoints.value = [];
        KitMessage.error(e.message || t('加载失败'));
      })
      .finally(() => (mhLoading.value = false));
  };
  const fmtTs = (sec: number) =>
    new Date(sec * 1000).toLocaleString('zh-CN', {
      hour12: false,
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit'
    });
  // 渠道返回的数据往往比选的时间档短（按小时聚合、只保留实例存活期），
  // 把真实覆盖范围写出来，免得"选了 1 月轴上只有一天"看起来像时间轴坏了
  const rangeHint = computed(() => {
    const l = mhPoints.value;
    if (!l.length) return '';
    return t(
      '数据范围 {v1} ~ {v2}（渠道按小时聚合，仅保留实例存活期内的采样）',
      {
        v1: fmtTs(l[0].time),
        v2: fmtTs(l[l.length - 1].time)
      }
    );
  });
  // 每张图只在渠道真的给了这项数据时才画：很多渠道只有网络，画一条零线只会误导
  const any = (pick: (p: VMMetricPoint) => number | boolean | undefined) =>
    mhPoints.value.some((p) => !!pick(p));
  const hasCpu = computed(() => any((p) => p.cpu > 0));
  const hasMem = computed(() => any((p) => p.mem_total > 0));
  const hasBw = computed(() => any((p) => p.net_in > 0 || p.net_out > 0));
  const hasDisk = computed(() =>
    any((p) => p.disk_read > 0 || p.disk_write > 0)
  );
  const hasIops = computed(() =>
    any((p) => (p.disk_read_iops || 0) > 0 || (p.disk_write_iops || 0) > 0)
  );
  const hasTraffic = computed(() => any((p) => p.has_traffic));

  // 时间轴用真实时间：类目轴会把点均匀铺开，采样间隔不均时时间刻度就是错的
  const timeSeries = (
    pick: (p: VMMetricPoint) => number,
    filter: (p: VMMetricPoint) => boolean = () => true
  ) => mhPoints.value.filter(filter).map((p) => [p.time * 1000, pick(p)]);
  const timeAxis = {
    type: 'time',
    axisLabel: {
      hideOverlap: true,
      formatter: (v: number) => fmtTs(Math.round(v / 1000))
    }
  };
  const line = (
    name: string,
    data: unknown[],
    extra: Record<string, unknown> = {}
  ) => ({
    name,
    type: 'line',
    smooth: true,
    showSymbol: false,
    data,
    ...extra
  });
  const base = (names: string[], yAxis: Record<string, unknown> = {}) => ({
    tooltip: { trigger: 'axis' },
    legend: { data: names },
    grid: { left: 56, right: 20, top: 36, bottom: 30 },
    xAxis: timeAxis,
    yAxis: { type: 'value', ...yAxis }
  });

  const cpuOption = computed<EChartsCoreOption>(() => ({
    ...base(['CPU %'], { max: 100 }),
    series: [
      line(
        'CPU %',
        timeSeries((p) => Number(p.cpu.toFixed(2))),
        {
          areaStyle: { opacity: 0.15 }
        }
      )
    ]
  }));
  const memOption = computed<EChartsCoreOption>(() => ({
    ...base([t('已用内存 MB'), t('内存总量 MB')]),
    series: [
      line(
        t('已用内存 MB'),
        timeSeries((p) => Number((p.mem_used / 1024 / 1024).toFixed(1))),
        { areaStyle: { opacity: 0.15 } }
      ),
      line(
        t('内存总量 MB'),
        timeSeries((p) => Number((p.mem_total / 1024 / 1024).toFixed(1)))
      )
    ]
  }));
  // 带宽按 Mbps：客户买的是"10M 带宽"，看 KB/s 还要自己换算
  const bwOption = computed<EChartsCoreOption>(() => ({
    ...base([t('入方向 Mbps'), t('出方向 Mbps')]),
    series: [
      line(
        t('入方向 Mbps'),
        timeSeries((p) => Number(((p.net_in * 8) / 1e6).toFixed(3)))
      ),
      line(
        t('出方向 Mbps'),
        timeSeries((p) => Number(((p.net_out * 8) / 1e6).toFixed(3)))
      )
    ]
  }));
  const diskOption = computed<EChartsCoreOption>(() => ({
    ...base([t('磁盘读 KB/s'), t('磁盘写 KB/s')]),
    series: [
      line(
        t('磁盘读 KB/s'),
        timeSeries((p) => Number((p.disk_read / 1024).toFixed(2)))
      ),
      line(
        t('磁盘写 KB/s'),
        timeSeries((p) => Number((p.disk_write / 1024).toFixed(2)))
      )
    ]
  }));
  const iopsOption = computed<EChartsCoreOption>(() => ({
    ...base([t('读 IOPS'), t('写 IOPS')]),
    series: [
      line(
        t('读 IOPS'),
        timeSeries((p) => Number((p.disk_read_iops || 0).toFixed(2)))
      ),
      line(
        t('写 IOPS'),
        timeSeries((p) => Number((p.disk_write_iops || 0).toFixed(2)))
      )
    ]
  }));
  // 流量总量是按小时/天的账单口径，用柱状图，只取带流量的点
  const trafficOption = computed<EChartsCoreOption>(() => ({
    ...base([t('入流量 MB'), t('出流量 MB')]),
    series: [
      {
        name: t('入流量 MB'),
        type: 'bar',
        data: timeSeries(
          (p) => Number(((p.net_in_bytes || 0) / 1024 / 1024).toFixed(2)),
          (p) => !!p.has_traffic
        )
      },
      {
        name: t('出流量 MB'),
        type: 'bar',
        data: timeSeries(
          (p) => Number(((p.net_out_bytes || 0) / 1024 / 1024).toFixed(2)),
          (p) => !!p.has_traffic
        )
      }
    ]
  }));

  const charts = computed(() =>
    [
      {
        key: 'cpu',
        title: t('CPU 占用'),
        show: hasCpu.value,
        option: cpuOption.value
      },
      {
        key: 'mem',
        title: t('内存用量'),
        show: hasMem.value,
        option: memOption.value
      },
      {
        key: 'bw',
        title: t('网络带宽'),
        show: hasBw.value,
        option: bwOption.value
      },
      {
        key: 'disk',
        title: t('磁盘 IO'),
        show: hasDisk.value,
        option: diskOption.value
      },
      {
        key: 'iops',
        title: t('磁盘 IOPS'),
        show: hasIops.value,
        option: iopsOption.value
      },
      {
        key: 'traffic',
        title: t('网络流量'),
        show: hasTraffic.value,
        option: trafficOption.value
      }
    ].filter((c) => c.show)
  );

  useTabActivate(
    () => props.active,
    () => {
      if (!mhPoints.value.length) loadMetricsHistory();
    }
  );

  defineExpose({ reload: loadMetricsHistory });
</script>

<style scoped>
  .mh-hint {
    display: block;
    margin-bottom: 6px;
  }
  .mh-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
  }
  /* 奇数个图时最后一张独占一排 */
  .mh-chart:last-child:nth-child(odd) {
    grid-column: 1 / -1;
  }
  @media (max-width: 900px) {
    .mh-grid {
      grid-template-columns: 1fr;
    }
  }
  .mh-chart {
    min-width: 0;
    padding: 8px 4px 0;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
  }
  .mh-chart__title {
    padding: 0 10px 2px;
    font-size: 13px;
    font-weight: 500;
  }
</style>

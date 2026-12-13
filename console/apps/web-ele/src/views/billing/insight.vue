<script lang="ts" setup>
import type { Advice, MetricPoint } from '#/api/usage';

import { computed, onMounted, ref } from 'vue';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  ADVICE_TYPE,
  ignoreAdvice,
  instanceMetrics,
  listAdvices,
} from '#/api/usage';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import LineChart from '#/views/instance/parts/line-chart.vue';

/**
 * 资源洞察：按近期实际利用率给的优化建议（闲置、可降配、建议升配、流量预警），和单台实例的利用率趋势。
 * 先给结论（几条建议、每月能省多少、有几条风险），再给清单。
 * 2026-12 从旧后台页（adm/views/resource/insight）改写成用户端写法，功能一样；
 * 趋势图用实例详情同一个折线组件，三项指标各画一张（旧页面是三条线画在一张图里）。
 */
const loading = ref(true);
const advices = ref<Advice[]>([]);

/** 正在看趋势的实例；0 是没在看 */
const trendOf = ref(0);
const trendName = ref('');
const hours = ref(72);
const points = ref<MetricPoint[]>([]);
const trendLoading = ref(false);
const ignoring = ref(0);

const RANGES: Array<{ hours: number; text: string }> = [
  { hours: 24, text: '24 小时' },
  { hours: 72, text: '3 天' },
  { hours: 336, text: '14 天' },
];

const isRisk = (a: Advice) => a.type === 'upsize' || a.type === 'traffic';
const fix2 = (n: number) => n.toFixed(2);

const stats = computed(() => {
  const list = advices.value;
  return {
    instances: new Set(list.map((a) => a.service_instance_id)).size,
    risk: list.filter((a) => isRisk(a)).length,
    saving: list.reduce((s, a) => s + Number(a.estimated_saving || 0), 0),
    savingCount: list.filter((a) => Number(a.estimated_saving) > 0).length,
    total: list.length,
  };
});

/** 三项指标：各自的折线、现在的值、峰值 */
const charts = computed(() => {
  const rows: Array<{ key: 'cpu' | 'mem' | 'traffic_percent'; text: string }> =
    [
      { key: 'cpu', text: 'CPU' },
      { key: 'mem', text: '内存' },
      { key: 'traffic_percent', text: '流量配额' },
    ];
  return rows.map((r) => {
    const values = points.value.map((p) => Number(p[r.key]) || 0);
    return {
      ...r,
      last: values[values.length - 1] ?? 0,
      peak: Math.max(0, ...values),
      values,
    };
  });
});

async function load(quiet = false) {
  if (!quiet) loading.value = true;
  try {
    advices.value = await listAdvices();
  } catch {
    if (!quiet) advices.value = [];
  } finally {
    loading.value = false;
  }
}

async function loadTrend(quiet = false) {
  const id = trendOf.value;
  if (!id) return;
  if (!quiet) trendLoading.value = true;
  try {
    const list = await instanceMetrics(id, hours.value);
    if (id === trendOf.value) points.value = list;
  } catch {
    if (!quiet && id === trendOf.value) points.value = [];
  } finally {
    if (id === trendOf.value) trendLoading.value = false;
  }
}

function showTrend(a: Advice) {
  trendOf.value = a.service_instance_id;
  trendName.value =
    a.instance_name || t('实例 #{id}', { id: a.service_instance_id });
  points.value = [];
  loadTrend();
}

function pickRange(h: number) {
  if (hours.value === h) return;
  hours.value = h;
  loadTrend();
}

async function ignore(a: Advice) {
  try {
    await ElMessageBox.confirm(t('忽略后该建议不再展示'), t('忽略这条建议'), {
      cancelButtonText: t('取消'),
      confirmButtonText: t('忽略'),
      type: 'warning',
    });
  } catch {
    return;
  }
  ignoring.value = a.id;
  try {
    await ignoreAdvice(a.id);
    ElMessage.success(t('已忽略'));
    await load(true);
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    ignoring.value = 0;
  }
}

onMounted(() => load());

// 页签缓存：这页不看地址；切回来时悄悄重取建议，正在看的趋势也重取一次，选着的时间段不动
useTabPage(() => {
  load(true);
  loadTrend(true);
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('资源洞察') }}</h1>
    </header>

    <section v-loading="loading" class="sc-card ri-top">
      <div class="ri-stat">
        <img alt="" :src="iconUrl('icons-feature-5')" />
        <div>
          <div class="ri-label">{{ t('待处理建议') }}</div>
          <div class="ri-num">{{ stats.total }}</div>
          <div class="ri-sub">{{ t('每日更新') }}</div>
        </div>
      </div>
      <div class="ri-stat">
        <img alt="" :src="iconUrl('icons-promo-3')" />
        <div>
          <div class="ri-label">{{ t('预计每月可省') }}</div>
          <div class="ri-num ok">¥{{ fix2(stats.saving) }}</div>
          <div class="ri-sub">
            {{ t('{n} 条降本建议', { n: stats.savingCount }) }}
          </div>
        </div>
      </div>
      <div class="ri-stat">
        <img alt="" :src="iconUrl('icons-promo-5')" />
        <div>
          <div class="ri-label">{{ t('性能 / 流量风险') }}</div>
          <div class="ri-num" :class="{ hot: stats.risk > 0 }">
            {{ stats.risk }}
          </div>
          <div class="ri-sub">{{ t('负载偏高或流量将超额') }}</div>
        </div>
      </div>
      <RouterLink class="ri-stat is-link" to="/instances">
        <img alt="" :src="iconUrl('icons-feature-3')" />
        <div>
          <div class="ri-label">{{ t('涉及实例') }}</div>
          <div class="ri-num">{{ stats.instances }}</div>
          <div class="ri-sub">{{ t('去实例列表处理') }}</div>
        </div>
      </RouterLink>
    </section>

    <section v-loading="loading" class="sc-card pg-sec">
      <h2 class="ri-h">
        {{ t('优化建议') }}
        <span>{{ t('基于近期实际利用率生成，每日更新') }}</span>
      </h2>

      <div v-if="advices.length > 0">
        <div v-for="a in advices" :key="a.id" class="ri-advice">
          <div class="ri-main">
            <div class="ri-title">
              <span
                class="sc-hint"
                :class="`sc-hint--${ADVICE_TYPE[a.type]?.kind ?? 'plain'}`"
              >
                {{
                  ADVICE_TYPE[a.type] ? t(ADVICE_TYPE[a.type]!.text) : a.type
                }}
              </span>
              <b>{{ a.title }}</b>
            </div>
            <p class="ri-detail">{{ a.detail }}</p>
            <div class="ri-money">
              <span v-if="Number(a.estimated_saving) > 0" class="ri-saving">
                {{
                  t('预计每月可省 ¥{amount}', { amount: a.estimated_saving })
                }}
              </span>
              <button class="sc-link" type="button" @click="showTrend(a)">
                {{ t('查看利用率趋势') }}
              </button>
            </div>
          </div>
          <div class="ri-ops">
            <RouterLink
              class="sc-btn sc-btn--sm"
              :class="{ 'sc-btn--pri': isRisk(a) }"
              :to="`/instances/${a.service_instance_id}`"
            >
              {{ isRisk(a) ? t('去升配') : t('查看实例') }}
            </RouterLink>
            <button
              class="sc-link"
              :disabled="ignoring === a.id"
              type="button"
              @click="ignore(a)"
            >
              {{ t('忽略') }}
            </button>
          </div>
        </div>
      </div>
      <div v-else-if="!loading" class="pg-empty">
        <img alt="" :src="iconUrl('icons-promo-6')" />
        <p>{{ t('暂无优化建议，资源配置合理') }}</p>
      </div>
    </section>

    <section v-if="trendOf" v-loading="trendLoading" class="sc-card pg-sec">
      <h2 class="ri-h">
        {{ t('{name} · 利用率趋势', { name: trendName }) }}
        <div class="ri-range" role="group">
          <button
            v-for="r in RANGES"
            :key="r.hours"
            :class="{ on: hours === r.hours }"
            type="button"
            @click="pickRange(r.hours)"
          >
            {{ t(r.text) }}
          </button>
        </div>
      </h2>

      <template v-if="points.length > 0">
        <div class="ri-charts">
          <div v-for="c in charts" :key="c.key" class="ri-chart">
            <div class="ri-chart-t">
              <span>{{ t(c.text) }}</span>
              <b>{{ fix2(c.last) }}%</b>
              <i>{{ t('峰值 {v}', { v: `${fix2(c.peak)}%` }) }}</i>
            </div>
            <div class="ri-chart-c">
              <!-- 悬浮看某一点的数值（旧页是 echarts 的提示框，第 4 批在折线组件上补回） -->
              <LineChart
                :digits="2"
                :labels="points.map((p) => p.at)"
                :max="100"
                unit="%"
                :values="c.values"
              />
            </div>
          </div>
        </div>
        <p class="ri-span">
          {{
            t('{from} 至 {to}，共 {n} 个采样点', {
              from: points[0]!.at,
              n: points.length,
              to: points[points.length - 1]!.at,
            })
          }}
        </p>
      </template>
      <div v-else-if="!trendLoading" class="pg-empty">
        <p>{{ t('该实例暂无采样数据（需已通过自动开通并等待采集）') }}</p>
      </div>
      <div v-else class="ri-hold"></div>
    </section>
  </div>
</template>

<style scoped>
.pg {
  font-variant-numeric: tabular-nums;
}

/* 一张白卡片里并排四个数字，统计块自己不带底色（照总览页、费用总览的做法） */
.ri-top {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  padding: 24px;
  margin-bottom: 16px;
}

.ri-stat {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 8px 12px;
  color: var(--sc-text);
}

.ri-stat.is-link {
  transition: background 0.2s;
}

.ri-stat.is-link:hover {
  background: hsl(var(--primary) / 6%);
}

.ri-stat img {
  flex: none;
  width: 52px;
  height: 52px;
  padding: 8px;
  object-fit: contain;
  border-radius: var(--sc-radius);
}

.ri-stat:nth-child(1) img {
  background: #e6f4ff;
}

.ri-stat:nth-child(2) img {
  background: #f6ffed;
}

.ri-stat:nth-child(3) img {
  background: #fff7e6;
}

.ri-stat:nth-child(4) img {
  background: #fff1f0;
}

.ri-label {
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.ri-num {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
}

.ri-num.ok {
  color: var(--sc-ok);
}

.ri-num.hot {
  color: var(--sc-warn);
}

.ri-sub {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ri-h {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  justify-content: space-between;
}

.ri-h > span {
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.ri-advice {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  padding: 16px 24px;
  border-top: 1px solid var(--sc-split);
}

.ri-advice:first-child {
  border-top: 0;
}

.ri-main {
  flex: 1;
  min-width: 0;
}

.ri-title {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.ri-title b {
  font-weight: 600;
}

.ri-detail {
  margin-top: 6px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--sc-text-2);
}

.ri-money {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  align-items: center;
  margin-top: 6px;
  font-size: 13px;
}

.ri-saving {
  font-weight: 600;
  color: var(--sc-ok);
}

/* 不缩：不然长建议会把按钮挤扁折行 */
.ri-ops {
  display: flex;
  flex: none;
  flex-direction: column;
  gap: 8px;
  align-items: center;
}

/* 时间段：连在一起的按钮组（和实例详情监控页签同一个样子） */
.ri-range {
  display: inline-flex;
  font-size: 14px;
  font-weight: 400;
}

.ri-range button {
  height: 28px;
  padding: 0 12px;
  margin-left: -1px;
  color: var(--sc-text);
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
}

.ri-range button:first-child {
  margin-left: 0;
  border-radius: var(--sc-radius) 0 0 var(--sc-radius);
}

.ri-range button:last-child {
  border-radius: 0 var(--sc-radius) var(--sc-radius) 0;
}

.ri-range button.on {
  position: relative;
  z-index: 1;
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.ri-charts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  padding: 16px 24px 0;
}

.ri-chart {
  padding: 12px 16px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.ri-chart-t {
  display: flex;
  gap: 8px;
  align-items: baseline;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.ri-chart-t b {
  font-size: 18px;
  font-weight: 600;
  color: var(--sc-text);
}

.ri-chart-t i {
  margin-left: auto;
  font-size: 12px;
  font-style: normal;
}

.ri-chart-c {
  height: 120px;
  margin-top: 8px;
}

.ri-span {
  padding: 12px 24px 16px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ri-hold {
  height: 200px;
}

@media (width <= 900px) {
  .ri-top {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .ri-charts {
    grid-template-columns: 1fr;
  }
}

@media (width <= 640px) {
  .ri-top {
    gap: 8px;
    padding: 12px;
  }

  .ri-stat {
    gap: 10px;
    padding: 6px;
  }

  .ri-stat img {
    width: 40px;
    height: 40px;
    padding: 6px;
  }

  .ri-num {
    font-size: 20px;
  }

  .ri-advice {
    flex-direction: column;
    gap: 10px;
    padding: 12px 16px;
  }

  .ri-ops {
    flex-direction: row;
    gap: 16px;
  }

  .ri-charts {
    padding: 12px 16px 0;
  }

  .ri-span {
    padding: 12px 16px;
  }
}
</style>

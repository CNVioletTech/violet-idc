<!--
  经营报表（管理端）

  由原「费用总览」(/finance/overview) 与「财务报表」(/finance/reports) 合并而来：
  两页的 KPI 高度重叠（本月收款≈本月现金流入、待付账单≈待收账款），拆两个菜单只会让人来回对数。

  口径全部由后端聚合，前端不再自己遍历求和：
  原 overview 用 listAdminPayments({limit:200}) 拉回明细在前端累加算本月收款/逐日趋势/支付方式，
  数据一超过 200 条就静默算错。现在统一走 /v1/admin/reports/* 的聚合接口。
-->
<template>
  <kit-page>
    <smart-stat-grid :items="statCards" :loading="loading" />

    <kit-card :body-style="{ paddingTop: '4px' }">
      <el-tabs v-model="tab">
        <!-- ============ 待办概览 ============ -->
        <el-tab-pane :label="$t('待办概览')" name="todo">
          <el-row :gutter="16">
            <el-col :lg="16" :md="24">
              <div class="rp-block" v-loading="loading">
                <div class="rp-sec">
                  <span class="rp-sec-title">{{ $t('近 30 日收款趋势') }}</span>
                </div>
                <v-chart
                  v-if="hasDaily"
                  :option="dailyOption"
                  style="height: 300px"
                  autoresize
                />
                <el-empty
                  v-else
                  :description="$t('近 30 日暂无收款记录')"
                  :image-size="80"
                  style="height: 300px"
                />
              </div>
            </el-col>
            <el-col :lg="8" :md="24">
              <div class="rp-block" v-loading="loading">
                <div class="rp-sec">
                  <span class="rp-sec-title">{{
                    $t('近 30 日支付方式构成')
                  }}</span>
                </div>
                <v-chart
                  v-if="hasPayMethods"
                  :option="pieOption"
                  style="height: 300px"
                  autoresize
                />
                <el-empty
                  v-else
                  :description="$t('近 30 日暂无收款记录')"
                  :image-size="80"
                  style="height: 300px"
                />
              </div>
            </el-col>
          </el-row>

          <div class="rp-block">
            <div class="rp-sec">
              <span class="rp-sec-title">{{ $t('最近账单') }}</span>
              <el-link
                type="primary"
                :underline="false"
                @click="router.push('/finance/invoices')"
              >
                {{ $t('查看全部账单') }}
              </el-link>
            </div>
            <el-table
              :data="recentInvoices"
              size="small"
              v-loading="loading"
              :empty-text="$t('暂无账单')"
            >
              <el-table-column
                prop="invoice_no"
                :label="$t('账单号')"
                min-width="190"
                show-overflow-tooltip
                class-name="num-cell"
              />
              <el-table-column
                prop="tenant_name"
                :label="$t('租户')"
                min-width="120"
                show-overflow-tooltip
              >
                <template #default="{ row }">{{
                  row.tenant_name || `#${row.tenant_id}`
                }}</template>
              </el-table-column>
              <el-table-column
                :label="$t('总额')"
                width="110"
                align="right"
                class-name="num-cell"
              >
                <template #default="{ row }"
                  >{{ curSymbol }}{{ fmtMoney(row.total_amount) }}</template
                >
              </el-table-column>
              <el-table-column
                :label="$t('应付')"
                width="110"
                align="right"
                class-name="num-cell num-cell-key"
              >
                <template #default="{ row }"
                  >{{ curSymbol }}{{ fmtMoney(row.payable_amount) }}</template
                >
              </el-table-column>
              <el-table-column :label="$t('状态')" width="90" align="center">
                <template #default="{ row }">
                  <el-tag
                    size="small"
                    :type="(INVOICE_STATUS[row.status]?.type as any) || 'info'"
                  >
                    {{ INVOICE_STATUS[row.status]?.text || row.status }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column
                :label="$t('生成时间')"
                width="165"
                class-name="num-cell"
              >
                <template #default="{ row }">{{
                  fmtTime(row.created_at)
                }}</template>
              </el-table-column>
            </el-table>
          </div>
        </el-tab-pane>

        <!-- ============ 收入趋势 ============ -->
        <el-tab-pane :label="$t('收入趋势')" name="trend">
          <div class="rp-block" v-loading="trendLoading">
            <div class="rp-sec">
              <span class="rp-sec-title">{{ $t('收入趋势') }}</span>
              <el-radio-group v-model="months" size="small" @change="loadTrend">
                <el-radio-button :value="6">{{ $t('6个月') }}</el-radio-button>
                <el-radio-button :value="12">{{
                  $t('12个月')
                }}</el-radio-button>
                <el-radio-button :value="24">{{
                  $t('24个月')
                }}</el-radio-button>
              </el-radio-group>
            </div>
            <v-chart
              v-if="trend.length"
              :option="trendOption"
              style="height: 340px"
              autoresize
            />
            <el-empty
              v-else
              :description="$t('所选区间内还没有收入数据')"
              :image-size="80"
              style="height: 340px"
            />
          </div>
        </el-tab-pane>

        <!-- ============ 月度明细 ============ -->
        <el-tab-pane :label="$t('月度明细')" name="month">
          <el-row :gutter="16">
            <el-col :md="10" :xs="24">
              <div class="rp-block" v-loading="loading">
                <div class="rp-sec">
                  <span class="rp-sec-title">{{
                    $t('MRR（月度经常性收入）')
                  }}</span>
                </div>
                <div class="rp-mrr">{{ curSymbol }}{{ fmtMoney(mrr) }}</div>
                <el-table
                  :data="byCycle"
                  size="small"
                  border
                  :empty-text="$t('暂无周期性计费的实例')"
                >
                  <el-table-column
                    :label="$t('计费周期')"
                    prop="cycle"
                    min-width="120"
                    :formatter="(r: any) => CYCLE_CODE_TEXT[r.cycle] || r.cycle"
                  />
                  <el-table-column
                    :label="$t('实例数')"
                    prop="count"
                    width="90"
                    align="center"
                    class-name="num-cell"
                  />
                  <el-table-column
                    :label="$t('周期金额')"
                    prop="amount"
                    width="110"
                    align="right"
                    class-name="num-cell"
                    :formatter="(r: any) => `${curSymbol}${fmtMoney(r.amount)}`"
                  />
                </el-table>
              </div>
            </el-col>
            <el-col :md="14" :xs="24">
              <div class="rp-block" v-loading="trendLoading">
                <div class="rp-sec">
                  <span class="rp-sec-title">{{ $t('月度明细') }}</span>
                </div>
                <el-table
                  :data="trend"
                  size="small"
                  border
                  max-height="420"
                  :empty-text="$t('暂无月度数据')"
                >
                  <el-table-column
                    prop="month"
                    :label="$t('月份')"
                    width="90"
                    class-name="num-cell"
                  />
                  <el-table-column
                    :label="$t('现金流入')"
                    min-width="110"
                    align="right"
                    class-name="num-cell num-cell-key"
                    :formatter="
                      (r: any) => `${curSymbol}${fmtMoney(r.payment_income)}`
                    "
                  />
                  <el-table-column
                    :label="$t('订单收入')"
                    min-width="110"
                    align="right"
                    class-name="num-cell"
                    :formatter="
                      (r: any) => `${curSymbol}${fmtMoney(r.order_income)}`
                    "
                  />
                  <el-table-column
                    :label="$t('账单收入')"
                    min-width="110"
                    align="right"
                    class-name="num-cell"
                    :formatter="
                      (r: any) => `${curSymbol}${fmtMoney(r.invoice_income)}`
                    "
                  />
                  <el-table-column
                    prop="paid_orders"
                    :label="$t('成交订单')"
                    width="90"
                    align="center"
                    class-name="num-cell"
                  />
                  <el-table-column
                    prop="new_tenants"
                    :label="$t('新增租户')"
                    width="90"
                    align="center"
                    class-name="num-cell"
                  />
                </el-table>
              </div>
            </el-col>
          </el-row>
        </el-tab-pane>
      </el-tabs>
    </kit-card>
  </kit-page>
</template>

<script lang="ts" setup>
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { useRouter } from 'vue-router';
  import { use } from 'echarts/core';
  import type { EChartsCoreOption } from 'echarts/core';
  import { CanvasRenderer } from 'echarts/renderers';
  import { LineChart, PieChart } from 'echarts/charts';
  import {
    TooltipComponent,
    LegendComponent,
    GridComponent
  } from 'echarts/components';
  import VChart from 'vue-echarts';
  import {
    Wallet,
    Coin,
    Tickets,
    WarnTriangleFilled,
    RefreshLeft,
    TrendCharts,
    OfficeBuilding,
    Monitor
  } from '@element-plus/icons-vue';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import {
    listAdminInvoices,
    fmtMoney,
    fmtTime,
    INVOICE_STATUS,
    CYCLE_CODE_TEXT
  } from '@/api/smart/finance';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'AnalyticsReports' });

  const { t } = useI18n();

  use([
    CanvasRenderer,
    LineChart,
    PieChart,
    TooltipComponent,
    LegendComponent,
    GridComponent
  ]);

  const router = useRouter();

  /** 近 30 日：逐日收款与支付方式构成共用同一区间，两张图才能互相印证 */
  const RANGE_DAYS = 30;

  // 与「支付记录」页保持同一套渠道文案；漏一个 code 饼图图例就会露出后端的英文原值
  const PAY_METHOD: Record<string, string> = {
    balance: '余额',
    alipay: '支付宝',
    wechat: '微信',
    offline: '对公转账',
    bank: '银行转账',
    usdt: 'USDT'
  };

  interface DailyItem {
    date: string;
    amount: string;
  }

  interface PayMethodItem {
    method: string;
    amount: string;
    count: number;
  }

  const tab = ref('todo');
  // 初值为 true：首屏在请求发出前就该是加载态，否则会先闪一下 0 / ¥0.00 再跳成真实值
  const loading = ref(true);
  const trendLoading = ref(true);

  const summary = ref<Record<string, any>>({});
  const daily = ref<DailyItem[]>([]);
  const payMethods = ref<PayMethodItem[]>([]);
  const recentInvoices = ref<any[]>([]);
  const mrr = ref('0.00');
  const byCycle = ref<any[]>([]);
  const trend = ref<any[]>([]);
  const months = ref(12);

  // 钱=primary、要人去处理的=warning、有风险的=danger、规模计数=info
  const statCards = computed<StatItem[]>(() => {
    const s = summary.value;
    return [
      {
        label: t('本月现金流入'),
        value: `${curSymbol.value}${fmtMoney(s.month_income)}`,
        icon: Wallet,
        tone: 'primary',
        emphasis: true,
        sub: t('上月 {cur}{v1} · 成功 {v2} 笔', {
          cur: curSymbol.value,
          v1: fmtMoney(s.last_month_income),
          v2: s.month_payment_count ?? 0
        })
      },
      {
        label: t('本月充值(预收)'),
        value: `${curSymbol.value}${fmtMoney(s.month_recharge)}`,
        icon: Coin,
        tone: 'primary',
        sub: t('预存至账户余额')
      },
      {
        label: t('待付账单'),
        value: `${curSymbol.value}${fmtMoney(s.pending_invoice_amount)}`,
        icon: Tickets,
        tone: 'warning',
        emphasis: true,
        sub: t('共 {v1} 张', { v1: s.pending_invoice_count ?? 0 }),
        to: '/finance/invoices'
      },
      {
        label: t('逾期账单'),
        value: `${curSymbol.value}${fmtMoney(s.overdue_invoice_amount)}`,
        icon: WarnTriangleFilled,
        tone: 'danger',
        emphasis: true,
        sub: t('共 {v1} 张', { v1: s.overdue_invoice_count ?? 0 }),
        to: '/finance/invoices'
      },
      {
        label: t('待审退款'),
        value: s.refund_pending_count ?? '0',
        unit: t('笔'),
        icon: RefreshLeft,
        tone: 'warning',
        sub: t('退款申请待处理'),
        // 退款审批并进了审批中心：直达审批中心的退款这一类
        to: '/finance/approvals?type=refund'
      },
      {
        label: 'MRR',
        value: `${curSymbol.value}${fmtMoney(mrr.value)}`,
        icon: TrendCharts,
        tone: 'primary',
        emphasis: true,
        sub: t('月度经常性收入')
      },
      {
        label: t('租户总数'),
        value: s.total_tenants ?? '0',
        icon: OfficeBuilding,
        tone: 'info',
        sub: t('本月新增 {v1}', { v1: s.month_new_tenants ?? 0 })
      },
      {
        label: t('活跃实例'),
        value: s.active_instances ?? '0',
        unit: t('台'),
        icon: Monitor,
        tone: 'info',
        sub: t('本月续费 {v1} 单', { v1: s.month_renew_orders ?? 0 })
      }
    ];
  });

  /** 2026-07-01 → 7/1（后端已按区间补齐每一天，这里只负责好看） */
  const mdLabel = (v: string) => {
    const p = String(v ?? '').split('-');
    return p.length === 3 ? `${Number(p[1])}/${Number(p[2])}` : v;
  };

  // 后端已补零，整段区间一笔收款都没有时折线会是条贴底的直线，没有信息量，改给空态
  const hasDaily = computed(() =>
    daily.value.some((d) => Number(d.amount) > 0)
  );
  const hasPayMethods = computed(() => payMethods.value.length > 0);

  const dailyOption = computed<EChartsCoreOption>(() => ({
    grid: { top: 24, right: 16, bottom: 28, left: 56 },
    tooltip: {
      trigger: 'axis',
      formatter: (ps: any) =>
        t('{v1}<br/>收款：<b>{cur}{v2}</b>', {
          cur: curSymbol.value,
          v1: ps?.[0]?.name ?? '',
          v2: fmtMoney(ps?.[0]?.value ?? 0)
        })
    },
    xAxis: {
      type: 'category',
      data: daily.value.map((d) => mdLabel(d.date)),
      axisTick: { show: false }
    },
    yAxis: { type: 'value', splitLine: { lineStyle: { type: 'dashed' } } },
    series: [
      {
        type: 'line',
        smooth: true,
        symbol: 'circle',
        symbolSize: 5,
        lineStyle: { width: 2 },
        areaStyle: { opacity: 0.12 },
        data: daily.value.map((d) => Number(d.amount) || 0)
      }
    ]
  }));

  const pieOption = computed<EChartsCoreOption>(() => ({
    tooltip: {
      trigger: 'item',
      formatter: (p: any) =>
        t('{v1}<br/>金额：<b>{cur}{v2}</b>（{v3}%）<br/>笔数：{v4}', {
          cur: curSymbol.value,
          v1: p.name,
          v2: fmtMoney(p.value),
          v3: p.percent,
          v4: p.data?.count ?? 0
        })
    },
    legend: { bottom: 0 },
    series: [
      {
        type: 'pie',
        radius: ['42%', '68%'],
        center: ['50%', '45%'],
        label: { show: false },
        data: payMethods.value.map((m) => ({
          name: PAY_METHOD[m.method] || m.method || t('其他'),
          value: Number(m.amount) || 0,
          count: m.count
        }))
      }
    ]
  }));

  const trendOption = computed<EChartsCoreOption>(() => ({
    tooltip: { trigger: 'axis' },
    legend: { data: ['现金流入', '订单收入', '账单收入'] },
    grid: { left: 60, right: 20, top: 40, bottom: 30 },
    xAxis: { type: 'category', data: trend.value.map((r) => r.month) },
    yAxis: { type: 'value' },
    series: [
      {
        name: t('现金流入'),
        type: 'line',
        smooth: true,
        data: trend.value.map((r) => Number(r.payment_income))
      },
      {
        name: t('订单收入'),
        type: 'line',
        smooth: true,
        data: trend.value.map((r) => Number(r.order_income))
      },
      {
        name: t('账单收入'),
        type: 'line',
        smooth: true,
        data: trend.value.map((r) => Number(r.invoice_income))
      }
    ]
  }));

  const getData = async <T = any,>(
    url: string,
    params?: Record<string, unknown>
  ): Promise<T | null> => {
    try {
      const r = await request.get<ApiResult<T>>(url, { params });
      return r.data.code === 0 ? (r.data.data as T) : null;
    } catch {
      return null;
    }
  };

  const loadTrend = async () => {
    trendLoading.value = true;
    const d = await getData<{ list: any[] }>('/v1/admin/reports/trend', {
      months: months.value
    });
    trend.value = d?.list ?? [];
    trendLoading.value = false;
  };

  const load = async () => {
    loading.value = true;
    const [s, m, d, pm, inv] = await Promise.all([
      getData<Record<string, any>>('/v1/admin/reports/summary'),
      getData<{ mrr: string; by_cycle: any[] }>('/v1/admin/reports/mrr'),
      getData<{ list: DailyItem[] }>('/v1/admin/reports/daily', {
        days: RANGE_DAYS
      }),
      getData<{ list: PayMethodItem[] }>('/v1/admin/reports/pay-methods', {
        days: RANGE_DAYS
      }),
      // 本来就只取前 10 条做展示，不参与任何求和，保留分页接口即可
      listAdminInvoices({ page: 1, limit: 10 }).catch(() => null)
    ]);
    summary.value = s ?? {};
    mrr.value = m?.mrr ?? '0.00';
    byCycle.value = m?.by_cycle ?? [];
    daily.value = d?.list ?? [];
    payMethods.value = pm?.list ?? [];
    recentInvoices.value = inv?.list ?? [];
    loading.value = false;
  };

  onMounted(() => {
    load();
    loadTrend();
  });
</script>

<style lang="scss" scoped>
  // 分页签内不再套 kit-card：外层已经是一张卡，再套一层会出现双重边框。
  // 间距统一压在 margin-bottom 上而不是 el-row 的 gap：flex 的 gap 要 Chrome 84，
  // 本项目 build.target 是 chrome63，两列换行时会直接粘在一起。
  .rp-block {
    margin-bottom: 18px;
  }

  .rp-sec {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 30px;
    margin-bottom: 10px;
  }

  .rp-sec-title {
    font-size: 14px;
    font-weight: 600;
    line-height: 22px;
    color: var(--el-text-color-primary);
  }

  .rp-mrr {
    margin-bottom: 12px;
    font-size: 26px;
    font-weight: 700;
    color: var(--el-color-primary);
    font-variant-numeric: tabular-nums;
  }
</style>

<!-- 推广返佣（用户端） -->
<template>
  <kit-page :flex-table="true">
    <!-- 推广链接卡 -->
    <kit-card>
      <template #header>{{ $t('我的推广') }}</template>
      <div class="rf-link-row">
        <div class="rf-stat">
          <div class="rf-label">{{ $t('专属推广码') }}</div>
          <div class="rf-code">{{ my.code || '-' }}</div>
        </div>
        <div class="rf-linkbox">
          <div class="rf-label">{{
            $t('推广链接（好友注册即绑定，其消费你得佣金）')
          }}</div>
          <el-input :model-value="link" readonly>
            <template #append>
              <el-button @click="copyLink">{{ $t('复制') }}</el-button>
            </template>
          </el-input>
        </div>
      </div>
    </kit-card>

    <smart-stat-grid
      :items="statCards"
      :loading="loading"
      min-width="180px"
      class="rf-grid"
    />

    <!-- 佣金明细 -->
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <template #header>{{ $t('佣金明细') }}</template>
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="MyCommissionsTable"
      >
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(COMM_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ COMM_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    UserFilled,
    Wallet,
    Clock,
    CircleCheck
  } from '@element-plus/icons-vue';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import {
    pageList,
    fmtMoney,
    fmtTime,
    COMM_STATUS
  } from '@/api/smart/finance';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'MyReferral' });

  const { t } = useI18n();

  const my = ref<any>({});
  const loading = ref(true);
  const tableRef = ref<any>(null);

  const link = computed(() =>
    my.value.code ? `${location.origin}${import.meta.env.BASE_URL}login?ref=${my.value.code}` : ''
  );

  const statCards = computed<StatItem[]>(() => [
    {
      label: t('邀请人数'),
      value: my.value.invited_count ?? 0,
      unit: t('人'),
      icon: UserFilled,
      tone: 'info',
      sub: t('通过我的链接注册')
    },
    {
      label: t('累计佣金'),
      value: `${curSymbol.value}${fmtMoney(my.value.total_amount)}`,
      icon: Wallet,
      tone: 'primary',
      emphasis: true,
      sub: t('待结算 + 已结算')
    },
    {
      // 用户最关心的是"还没到手的钱"，用告警色顶起来
      label: t('待结算'),
      value: `${curSymbol.value}${fmtMoney(my.value.pending_amount)}`,
      icon: Clock,
      tone: 'warning',
      emphasis: true,
      sub: t('订单确认后自动结算')
    },
    {
      label: t('已结算'),
      value: `${curSymbol.value}${fmtMoney(my.value.settled_amount)}`,
      icon: CircleCheck,
      tone: 'success',
      sub: t('已转入账户余额')
    }
  ]);

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(link.value);
      KitMessage.success(t('链接已复制'));
    } catch {
      KitMessage.error(t('复制失败，请手动复制'));
    }
  };

  const columns = computed<Columns>(() => [
    { prop: 'commission_no', label: t('佣金单号'), width: 165 },
    {
      prop: 'referee_tenant',
      label: t('来源客户'),
      minWidth: 130,
      formatter: (r: any) => r.referee_tenant || '-'
    },
    {
      prop: 'order_amount',
      label: t('订单金额'),
      width: 110,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => `${curSymbol.value}${fmtMoney(r.order_amount)}`
    },
    {
      prop: 'rate',
      label: t('比例'),
      width: 80,
      align: 'center',
      formatter: (r: any) => `${(Number(r.rate) * 100).toFixed(0)}%`
    },
    {
      prop: 'amount',
      label: t('佣金'),
      width: 100,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => `${curSymbol.value}${fmtMoney(r.amount)}`
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 88,
      align: 'center'
    },
    {
      prop: 'settled_at',
      label: t('结算时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.settled_at)
    },
    {
      prop: 'created_at',
      label: t('产生时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await pageList('/v1/referral/commissions', { page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };

  onMounted(async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/referral/my');
      if (r.data.code === 0 && r.data.data) my.value = r.data.data;
    } catch {
      /* 忽略 */
    } finally {
      loading.value = false;
    }
  });
</script>

<style lang="scss" scoped>
  .rf-link-row {
    display: flex;
    gap: 24px;
    align-items: flex-end;
    flex-wrap: wrap;
  }
  .rf-label {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    margin-bottom: 4px;
  }
  .rf-code {
    font-size: 26px;
    font-weight: 700;
    line-height: 34px;
    letter-spacing: 2px;
    color: var(--el-color-primary);
    font-variant-numeric: tabular-nums;
  }
  .rf-linkbox {
    // 窄屏时换行而不是把输入框压扁；min-width: 0 允许窄于 320px 时继续收缩
    flex: 1 1 320px;
    min-width: 0;
  }
  .rf-grid {
    margin-top: 12px;
  }
</style>

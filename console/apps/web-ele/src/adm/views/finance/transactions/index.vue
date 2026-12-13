<!-- 交易流水（管理端，全租户） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'maximized']"
        cache-key="FinanceTransactionsTable"
      >
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.transaction_type"
              :placeholder="$t('类型')"
              clearable
              style="width: 130px"
              @change="reload"
            >
              <el-option
                v-for="(txt, k) in TX_TYPE"
                :key="k"
                :label="t(txt)"
                :value="Number(k)"
              />
            </el-select>
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <!-- 金额符号是平台视角，不写清楚运营会按"客户余额增减"去读，正好读反 -->
            <kit-text type="placeholder" size="sm">
              {{ $t('金额为平台视角：正数为平台收款，负数为平台出款') }}
            </kit-text>
          </el-space>
        </template>
        <template #type="{ row }">
          <el-tag
            size="small"
            effect="plain"
            :type="(TX_TAG[row.transaction_type] as any) || 'info'"
          >
            {{ txType(row) }}
          </el-tag>
        </template>
        <template #amount="{ row }">
          <span
            class="tx-amount"
            :class="`is-${TX_TAG[row.transaction_type] || 'info'}`"
          >
            {{ fmtMoney(row.amount) }}
          </span>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listAdminTransactions,
    fmtMoney,
    fmtTime,
    txDescText
  } from '@/api/smart/finance';

  defineOptions({ name: 'FinanceTransactions' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  // 接口收的是 transaction_type 数值枚举；此前这里发的是 type=payment 这种字符串，
  // 后端根本没有这个参数名，筛选被静默忽略并返回全量
  const where = reactive<{ transaction_type?: number }>({});

  // 与后端 payment_service/init.go 的 transactionTypeName 一一对应，加减类型两边要同步
  const TX_TYPE: Record<number, string> = {
    1: '支付',
    2: '退款',
    3: '充值',
    4: '扣款',
    5: '调整',
    6: '提现',
    7: '佣金'
  };

  // 以平台现金方向着色：收款绿、付出红；扣款/调整不涉及现金进出，保持中性
  const TX_TAG: Record<number, string> = {
    1: 'success',
    3: 'success',
    2: 'danger',
    6: 'danger',
    7: 'danger',
    4: 'info',
    5: 'info'
  };

  // 后端 related_type 是英文枚举，直接显示等于把系统术语丢给用户
  const RELATED_TYPE: Record<string, string> = {
    order: '单据:订单',
    invoice: '账单',
    payment: '支付单',
    refund: '退款单',
    recharge: '充值',
    withdrawal: '提现',
    commission: '佣金',
    transfer: '转账',
    service_instance: '服务实例',
    manual: '手工处理'
  };

  const txType = (r: any) => t(TX_TYPE[r.transaction_type] || '-');

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 80, align: 'center' },
    {
      prop: 'tenant_id',
      label: t('租户'),
      minWidth: 120,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    {
      columnKey: 'type',
      label: t('类型'),
      slot: 'type',
      width: 90,
      align: 'center'
    },
    {
      columnKey: 'amount',
      prop: 'amount',
      label: t('金额(元)'),
      width: 110,
      align: 'right',
      slot: 'amount'
    },
    {
      prop: 'related_type',
      label: t('关联业务'),
      minWidth: 140,
      formatter: (r: any) =>
        r.related_type
          ? `${t(RELATED_TYPE[r.related_type] || r.related_type)} #${r.related_id}`
          : '-'
    },
    {
      prop: 'description',
      label: t('说明'),
      minWidth: 200,
      formatter: (r: any) => txDescText(r.description)
    },
    {
      prop: 'created_at',
      label: t('时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminTransactions({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
</script>

<style lang="scss" scoped>
  .tx-amount {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    &.is-success {
      color: var(--el-color-success);
    }
    &.is-danger {
      color: var(--el-color-danger);
    }
    &.is-warning {
      color: var(--el-color-warning);
    }
  }
</style>

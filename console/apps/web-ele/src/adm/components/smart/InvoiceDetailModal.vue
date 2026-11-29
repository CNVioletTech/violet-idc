<!-- 账单详情弹窗（用户端/管理端共用，含明细行） -->
<template>
  <kit-modal
    :model-value="modelValue"
    title="账单详情"
    width="720px"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <template v-if="invoice">
      <el-descriptions
        :column="2"
        border
        size="small"
        style="margin-bottom: 12px"
      >
        <el-descriptions-item label="账单号" :span="2">{{
          invoice.invoice_no
        }}</el-descriptions-item>
        <el-descriptions-item label="账期" :span="2">
          {{ fmtTime(invoice.billing_period_start) }} ~
          {{ fmtTime(invoice.billing_period_end) }}
        </el-descriptions-item>
        <el-descriptions-item label="总额"
          >{{ curSymbol
          }}{{ fmtMoney(invoice.total_amount) }}</el-descriptions-item
        >
        <el-descriptions-item label="已付"
          >{{ curSymbol
          }}{{ fmtMoney(invoice.paid_amount) }}</el-descriptions-item
        >
        <el-descriptions-item label="应付">
          <b style="color: var(--el-color-danger)"
            >{{ curSymbol }}{{ fmtMoney(invoice.payable_amount) }}</b
          >
        </el-descriptions-item>
        <el-descriptions-item label="状态">
          <el-tag
            size="small"
            :type="(INVOICE_STATUS[invoice.status]?.type as any) || 'info'"
          >
            {{ INVOICE_STATUS[invoice.status]?.text || invoice.status }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="租户" v-if="invoice.tenant_name">{{
          invoice.tenant_name
        }}</el-descriptions-item>
        <el-descriptions-item label="到期日">{{
          fmtTime(invoice.due_date)
        }}</el-descriptions-item>
      </el-descriptions>
      <el-table
        :data="invoice.items || []"
        size="small"
        border
        empty-text="无明细行"
      >
        <el-table-column prop="product_name" label="商品/项目" min-width="140">
          <template #default="{ row }">{{
            row.product_name || row.description || '-'
          }}</template>
        </el-table-column>
        <el-table-column
          prop="service_instance_name"
          label="实例"
          min-width="130"
        >
          <template #default="{ row }">{{
            row.service_instance_name || '-'
          }}</template>
        </el-table-column>
        <el-table-column
          prop="quantity"
          label="数量"
          width="80"
          align="right"
        />
        <el-table-column
          prop="unit_price"
          label="单价"
          width="100"
          align="right"
        >
          <template #default="{ row }"
            >{{ curSymbol }}{{ fmtMoney(row.unit_price) }}</template
          >
        </el-table-column>
        <el-table-column prop="amount" label="金额" width="100" align="right">
          <template #default="{ row }"
            >{{ curSymbol }}{{ fmtMoney(row.amount) }}</template
          >
        </el-table-column>
      </el-table>
    </template>
    <el-empty v-else-if="!loading" description="加载失败" />
    <div v-if="loading" v-loading="true" style="height: 120px"></div>
  </kit-modal>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { fmtMoney, fmtTime, INVOICE_STATUS } from '@/api/smart/finance';

  defineProps<{ modelValue: boolean; invoice: any; loading?: boolean }>();
  const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>();
</script>

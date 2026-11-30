<!-- 账单打印视图：A4 版式，浏览器打印/另存为 PDF。
     管理端与租户端共用（按登录模式取对应 API）。 -->
<template>
  <div class="inv-print" v-loading="loading">
    <div class="inv-toolbar no-print">
      <el-button type="primary" @click="doPrint">{{
        $t('打印 / 导出 PDF')
      }}</el-button>
      <el-button @click="close">{{ $t('关闭') }}</el-button>
    </div>
    <div v-if="inv" class="inv-sheet">
      <div class="inv-head">
        <div>
          <h1>{{ $t('账单') }}</h1>
          <div class="inv-no">{{ inv.invoice_no }}</div>
        </div>
        <!-- 开单的是运营商：写它自己的站名，没配站名用公司名，都没配就不写 -->
        <div v-if="brand" class="inv-brand">{{ brand }}</div>
      </div>
      <div class="inv-meta">
        <div>
          <span class="k">{{ $t('客户') }}</span
          >{{ inv.tenant_name || `#${inv.tenant_id}` }}
        </div>
        <div>
          <span class="k">{{ $t('账期') }}</span
          >{{ day(inv.billing_period_start) }} ~
          {{ day(inv.billing_period_end) }}
        </div>
        <div
          ><span class="k">{{ $t('出账日期') }}</span
          >{{ day(inv.created_at) }}</div
        >
        <div
          ><span class="k">{{ $t('到期日') }}</span
          >{{ day(inv.due_at) }}</div
        >
        <div>
          <span class="k">{{ $t('状态') }}</span
          >{{ t(STATUS[inv.status]) || inv.status }}
        </div>
      </div>
      <table class="inv-table">
        <thead>
          <tr>
            <th>{{ $t('项目') }}</th>
            <th class="num">{{ $t('数量') }}</th>
            <th class="num">{{ $t('单价(元)') }}</th>
            <th class="num">{{ $t('金额(元)') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(it, i) in inv.items || []" :key="i">
            <td>{{ it.description || it.product_name || '服务费' }}</td>
            <td class="num">{{ it.quantity ?? 1 }}</td>
            <td class="num">{{ fmtMoney(it.unit_price ?? it.amount) }}</td>
            <td class="num">{{ fmtMoney(it.amount) }}</td>
          </tr>
          <tr v-if="!(inv.items || []).length">
            <td>{{ $t('服务费') }}</td>
            <td class="num">1</td>
            <td class="num">{{ fmtMoney(inv.subtotal) }}</td>
            <td class="num">{{ fmtMoney(inv.subtotal) }}</td>
          </tr>
        </tbody>
      </table>
      <div class="inv-total">
        <div
          ><span>{{ $t('小计') }}</span
          ><b>{{ curSymbol }}{{ fmtMoney(inv.subtotal) }}</b></div
        >
        <div
          ><span>{{ $t('税额') }}</span
          ><b>{{ curSymbol }}{{ fmtMoney(inv.tax_amount) }}</b></div
        >
        <div v-if="Number(inv.adjustment_amount)">
          <span
            >调整{{
              lateFee ? '（含滞纳金 ' + curSymbol + lateFee + '）' : ''
            }}</span
          >
          <b>{{ curSymbol }}{{ fmtMoney(inv.adjustment_amount) }}</b>
        </div>
        <div class="grand">
          <span>{{ $t('应付合计') }}</span
          ><b>{{ curSymbol }}{{ fmtMoney(inv.total_amount) }}</b>
        </div>
        <div v-if="Number(inv.paid_amount)">
          <span>{{ $t('已付') }}</span
          ><b>{{ curSymbol }}{{ fmtMoney(inv.paid_amount) }}</b>
        </div>
      </div>
      <div class="inv-foot">
        {{
          $t(
            '本单据由系统生成，用于对账参考；如需增值税发票请在「发票管理」中申请。'
          )
        }}
      </div>
    </div>
    <el-empty v-else-if="!loading" :description="$t('账单不存在或无权查看')" />
  </div>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { getLoginMode } from '@/utils/login-mode';
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { useRoute } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import { adminGetInvoice, fmtMoney } from '@/api/smart/finance';
  import { getMyInvoice } from '@/api/smart/market';
  import { loadSite, site } from '#/console/site';

  defineOptions({ name: 'PrintInvoice' });

  const { t } = useI18n();

  const route = useRoute();
  const loading = ref(false);
  const inv = ref<any>(null);

  const STATUS: Record<number, string> = {
    0: '待支付',
    1: '已支付',
    2: '已逾期',
    3: '已作废'
  };

  const day = (t: any) => (t ? String(t).slice(0, 10) : '-');
  const lateFee = computed(() => inv.value?.extra?.late_fee || '');
  /** 账单抬头上的开单方：运营商自己的站名，退而用公司名（和登录页一样取站点信息） */
  const brand = computed(() => site.name || site.company);

  const doPrint = () => window.print();
  const close = () => window.close();

  onMounted(() => {
    loadSite();
    const id = Number(route.params.id);
    if (!id) return;
    loading.value = true;
    const isAdmin = getLoginMode() !== 'user';
    (isAdmin ? adminGetInvoice(id) : getMyInvoice(id))
      .then((d: any) => (inv.value = d))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (loading.value = false));
  });
</script>

<style scoped>
  .inv-print {
    min-height: 100vh;
    background: var(--el-fill-color-light);
    padding: 20px;
  }
  .inv-toolbar {
    max-width: 794px;
    margin: 0 auto 14px;
    display: flex;
    gap: 10px;
  }
  .inv-sheet {
    max-width: 794px; /* A4 宽 @96dpi */
    margin: 0 auto;
    background: #fff;
    color: #1c2733;
    padding: 48px 56px;
    box-shadow: 0 2px 12px rgba(0, 0, 0, 0.08);
  }
  .inv-head {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    border-bottom: 2px solid #1c2733;
    padding-bottom: 14px;
  }
  .inv-head h1 {
    margin: 0;
    font-size: 26px;
    letter-spacing: 8px;
  }
  .inv-no {
    color: #666;
    font-size: 13px;
    margin-top: 4px;
  }
  .inv-brand {
    font-size: 18px;
    font-weight: 700;
  }
  .inv-meta {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px 24px;
    margin: 18px 0;
    font-size: 14px;
  }
  .inv-meta .k {
    color: #888;
    margin-right: 10px;
  }
  .inv-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 14px;
    margin: 10px 0 16px;
  }
  .inv-table th,
  .inv-table td {
    border: 1px solid #d8dde5;
    padding: 8px 10px;
    text-align: left;
  }
  .inv-table th {
    background: #f4f6f9;
    font-weight: 600;
  }
  .inv-table .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .inv-total {
    margin-left: auto;
    width: 260px;
    font-size: 14px;
  }
  .inv-total > div {
    display: flex;
    justify-content: space-between;
    padding: 4px 0;
  }
  .inv-total .grand {
    border-top: 1px solid #1c2733;
    margin-top: 6px;
    padding-top: 8px;
    font-size: 16px;
  }
  .inv-foot {
    margin-top: 36px;
    color: #999;
    font-size: 12px;
    border-top: 1px dashed #d8dde5;
    padding-top: 10px;
  }
  @media print {
    .no-print {
      display: none !important;
    }
    .inv-print {
      background: #fff;
      padding: 0;
    }
    .inv-sheet {
      box-shadow: none;
      max-width: none;
      padding: 0;
    }
  }
</style>

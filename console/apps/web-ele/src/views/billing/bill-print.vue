<script lang="ts" setup>
import type { BillDetail } from '#/api/usage';

import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { BILL_STATUS } from '#/api/billing';
import { getBillDetail } from '#/api/usage';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { loadSite, site } from '#/console/site';

/**
 * 账单打印：A4 版式的一张账单，用浏览器的打印 / 另存为 PDF。
 * 2026-12 从旧后台页（adm/views/print/invoice，后台还在用那一份）改写成用户端写法，单据的版式和内容一样；
 * 这页开在控制台外壳里，打印时只出单据本身（侧栏、顶栏、页签都不打）。
 */
const route = useRoute();
const router = useRouter();
const loading = ref(true);
const bill = ref<BillDetail | null>(null);

const day = (v?: string) => (v ? String(v).slice(0, 10) : '-');
const amount = (v?: number | string) => {
  const n = Number(v ?? 0);
  return Number.isNaN(n) ? String(v ?? '-') : n.toFixed(2);
};
const lateFee = computed(() => bill.value?.extra?.late_fee || '');
/** 单据抬头上的开单方：运营商自己的站名，没配用公司名，都没配就不写 */
const brand = computed(() => site.name || site.company);

const print = () => window.print();

/** 从新窗口打开的直接关掉；在控制台里点进来的关不掉，回账单管理 */
function close() {
  window.close();
  setTimeout(() => {
    if (!window.closed) router.push('/billing/bills');
  }, 150);
}

onMounted(async () => {
  loadSite();
  const id = Number(route.params.id);
  if (id) {
    try {
      // 取不到（不存在、不是自己的）时请求层已经提示过原因，页面上写「不存在或无权查看」
      bill.value = (await getBillDetail(id)) ?? null;
    } catch {
      bill.value = null;
    }
  }
  loading.value = false;
});
</script>

<template>
  <div v-loading="loading" class="bp-print">
    <div class="bp-toolbar">
      <button
        class="sc-btn sc-btn--pri"
        :disabled="!bill"
        type="button"
        @click="print"
      >
        {{ t('打印 / 导出 PDF') }}
      </button>
      <button class="sc-btn" type="button" @click="close">
        {{ t('关闭') }}
      </button>
    </div>

    <div v-if="bill" class="bp-sheet">
      <div class="bp-head">
        <div>
          <h1 :class="{ wide: t('账单') === '账单' }">{{ t('账单') }}</h1>
          <div class="bp-no">{{ bill.invoice_no }}</div>
        </div>
        <div v-if="brand" class="bp-brand">{{ brand }}</div>
      </div>

      <div class="bp-meta">
        <div>
          <span class="k">{{ t('客户') }}</span
          >{{ bill.tenant_name || `#${bill.tenant_id}` }}
        </div>
        <div>
          <span class="k">{{ t('账期') }}</span
          >{{ day(bill.billing_period_start) }} ~
          {{ day(bill.billing_period_end) }}
        </div>
        <div>
          <span class="k">{{ t('出账日期') }}</span
          >{{ day(bill.created_at) }}
        </div>
        <div>
          <span class="k">{{ t('到期日') }}</span
          >{{ day(bill.due_at) }}
        </div>
        <div>
          <span class="k">{{ t('状态') }}</span
          >{{
            BILL_STATUS[bill.status]
              ? t(BILL_STATUS[bill.status]!.text)
              : bill.status
          }}
        </div>
      </div>

      <table class="bp-table">
        <thead>
          <tr>
            <th>{{ t('项目') }}</th>
            <th class="num">{{ t('数量') }}</th>
            <th class="num">{{ t('单价(元)') }}</th>
            <th class="num">{{ t('金额(元)') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(it, i) in bill.items || []" :key="i">
            <td>{{ it.description || it.product_name || t('服务费') }}</td>
            <td class="num">{{ it.quantity ?? 1 }}</td>
            <td class="num">{{ amount(it.unit_price ?? it.amount) }}</td>
            <td class="num">{{ amount(it.amount) }}</td>
          </tr>
          <tr v-if="(bill.items || []).length === 0">
            <td>{{ t('服务费') }}</td>
            <td class="num">1</td>
            <td class="num">{{ amount(bill.subtotal) }}</td>
            <td class="num">{{ amount(bill.subtotal) }}</td>
          </tr>
        </tbody>
      </table>

      <div class="bp-total">
        <div>
          <span>{{ t('小计') }}</span
          ><b>¥{{ amount(bill.subtotal) }}</b>
        </div>
        <div>
          <span>{{ t('税额') }}</span
          ><b>¥{{ amount(bill.tax_amount) }}</b>
        </div>
        <div v-if="Number(bill.adjustment_amount)">
          <span>{{
            lateFee ? t('调整（含滞纳金 ¥{fee}）', { fee: lateFee }) : t('调整')
          }}</span>
          <b>¥{{ amount(bill.adjustment_amount) }}</b>
        </div>
        <div class="grand">
          <span>{{ t('应付合计') }}</span
          ><b>¥{{ amount(bill.total_amount) }}</b>
        </div>
        <div v-if="Number(bill.paid_amount)">
          <span>{{ t('已付') }}</span
          ><b>¥{{ amount(bill.paid_amount) }}</b>
        </div>
      </div>

      <div class="bp-foot">
        {{
          t(
            '本单据由系统生成，用于对账参考；如需增值税发票请在「发票管理」中申请。',
          )
        }}
      </div>
    </div>

    <div v-else-if="!loading" class="sc-card pg-empty bp-none">
      <img alt="" :src="iconUrl('icons-promo-6')" />
      <p>{{ t('账单不存在或无权查看') }}</p>
      <RouterLink class="sc-btn" to="/billing/bills">
        {{ t('账单管理') }}
      </RouterLink>
    </div>
  </div>
</template>

<style scoped>
.bp-print {
  min-height: 60vh;
  padding: 16px;
}

.bp-toolbar,
.bp-none {
  max-width: 794px;
  margin: 0 auto 16px;
}

.bp-toolbar {
  display: flex;
  gap: 8px;
}

/* 单据：A4 宽（96dpi 下 794px），白纸黑字，不跟主题走 */
.bp-sheet {
  max-width: 794px;
  padding: 48px 56px;
  margin: 0 auto;
  font-variant-numeric: tabular-nums;
  color: #1c2733;
  background: #fff;
  border-radius: var(--sc-radius);
}

.bp-head {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  justify-content: space-between;
  padding-bottom: 14px;
  border-bottom: 2px solid #1c2733;
}

.bp-head h1 {
  margin: 0;
  font-size: 26px;
  font-weight: 700;
}

/* 中文「账单」两个字拉开字距（英文不拉） */
.bp-head h1.wide {
  letter-spacing: 8px;
}

.bp-no {
  margin-top: 4px;
  font-size: 13px;
  color: #666;
}

.bp-brand {
  font-size: 18px;
  font-weight: 700;
  text-align: right;
}

.bp-meta {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px 24px;
  margin: 18px 0;
  font-size: 14px;
}

.bp-meta .k {
  margin-right: 10px;
  color: #888;
}

.bp-table {
  width: 100%;
  margin: 10px 0 16px;
  font-size: 14px;
  border-collapse: collapse;
}

.bp-table th,
.bp-table td {
  padding: 8px 10px;
  text-align: left;
  border: 1px solid #d8dde5;
}

.bp-table th {
  font-weight: 600;
  background: #f4f6f9;
}

.bp-table .num {
  text-align: right;
}

.bp-total {
  width: 260px;
  max-width: 100%;
  margin-left: auto;
  font-size: 14px;
}

.bp-total > div {
  display: flex;
  gap: 12px;
  justify-content: space-between;
  padding: 4px 0;
}

.bp-total .grand {
  padding-top: 8px;
  margin-top: 6px;
  font-size: 16px;
  border-top: 1px solid #1c2733;
}

.bp-foot {
  padding-top: 10px;
  margin-top: 36px;
  font-size: 12px;
  color: #999;
  border-top: 1px dashed #d8dde5;
}

@media (width <= 640px) {
  .bp-print {
    padding: 8px;
  }

  .bp-sheet {
    padding: 24px 16px;
  }

  .bp-meta {
    grid-template-columns: 1fr;
  }

  .bp-table th,
  .bp-table td {
    padding: 6px;
  }
}

@media print {
  .bp-toolbar {
    display: none !important;
  }

  .bp-print {
    padding: 0;
  }

  .bp-sheet {
    max-width: none;
    padding: 0;
  }
}
</style>

<!-- 打印时只出单据：这一页开在控制台外壳里，侧栏、顶栏、页签栏都不打。
     用 :has() 认「页面上有这张单据」，别的页面打印不受影响 -->
<style>
@media print {
  body:has(.bp-sheet) * {
    visibility: hidden;
  }

  body:has(.bp-sheet) .bp-sheet,
  body:has(.bp-sheet) .bp-sheet * {
    visibility: visible;
  }

  /* 单据外面的每一层（外壳的内容区有留白、有定位）都摆平，单据才能顶到纸的左上角、长单据才能接着往下一页排 */
  body:has(.bp-sheet) :has(.bp-sheet) {
    position: static !important;
    width: auto !important;
    height: auto !important;
    padding: 0 !important;
    margin: 0 !important;
    overflow: visible !important;
    transform: none !important;
  }

  body:has(.bp-sheet) .bp-sheet {
    position: absolute;
    top: 0;
    left: 0;
    width: 100%;
  }
}
</style>

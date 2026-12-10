<!-- 账单管理（smart 计费后端） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button type="success" @click="openManual">{{
        $t('手工出账')
      }}</el-button>
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'columns', 'maximized']"
        cache-key="FinanceInvoicesTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="INVOICE_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.invoice_no"
              :placeholder="$t('账单号')"
              clearable
              style="width: 240px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
          </el-space>
        </template>
        <template #period="{ row }">
          <span class="inv-period"
            >{{ fmtDate(row.billing_period_start) }} ~
            {{ fmtDate(row.billing_period_end) }}</span
          >
        </template>
        <template #payable="{ row }">
          <!-- 只有仍需收款的账单才标红，已作废的残留金额不算欠款 -->
          <span
            class="inv-payable"
            :class="{
              'is-due':
                (row.status === 0 || row.status === 2) &&
                Number(row.payable_amount) > 0
            }"
          >
            {{ fmtMoney(row.payable_amount) }}
          </span>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(INVOICE_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ INVOICE_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="info" :underline="false" @click="openDetail(row)">{{
            $t('明细')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-link type="info" :underline="false" @click="openPrint(row)">{{
            $t('打印')
          }}</el-link>
          <el-divider direction="vertical" />
          <!-- 已支付/已作废的账单不可再调整或作废 -->
          <template v-if="row.status === 0 || row.status === 2">
            <el-link
              type="primary"
              :underline="false"
              @click="openAdjust(row)"
              >{{ $t('调整') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link type="danger" :underline="false" @click="openVoid(row)">{{
              $t('作废')
            }}</el-link>
          </template>
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
      </kit-pro-table>
    </kit-card>

    <InvoiceDetailModal
      v-model="detailVisible"
      :invoice="detailData"
      :loading="detailLoading"
    />

    <!-- 账单调整弹窗 -->
    <kit-modal
      v-model="adjustVisible"
      :title="'调整账单 ' + (currentRow?.invoice_no || '')"
      width="440px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('当前应付')">
          <span class="inv-payable is-due"
            >{{ curSymbol }}{{ fmtMoney(currentRow?.payable_amount) }}</span
          >
        </el-form-item>
        <el-form-item :label="$t('调整金额')">
          <el-input
            v-model="adjustForm.amount"
            :placeholder="$t('正数加收，负数减免')"
            style="width: 200px"
          >
            <template #prefix>{{ curSymbol }}</template>
          </el-input>
        </el-form-item>
        <el-form-item :label="$t('调整原因')">
          <el-input
            v-model="adjustForm.reason"
            type="textarea"
            :rows="2"
            maxlength="200"
            :placeholder="$t('必填')"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="adjustVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="acting" @click="submitAdjust">{{
          $t('确认调整')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 账单作废弹窗 -->
    <kit-modal
      v-model="voidVisible"
      :title="'作废账单 ' + (currentRow?.invoice_no || '')"
      width="440px"
    >
      <el-alert
        type="warning"
        :closable="false"
        :title="$t('作废后账单不再计入应收，且不可恢复')"
        style="margin-bottom: 12px"
      />
      <el-input
        v-model="voidReason"
        type="textarea"
        :rows="2"
        maxlength="200"
        :placeholder="$t('作废原因（选填）')"
      />
      <template #footer>
        <el-button @click="voidVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="danger" :loading="acting" @click="submitVoid">{{
          $t('确认作废')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 手工出账：线下服务 / 调整 / 补收，不必等定时任务 -->
    <kit-modal v-model="manualVisible" :title="$t('手工出账')" width="640px">
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 12px"
        :title="
          $t(
            '出账后按当前生效税率拆分税额（与定时出账同一套），账单立即进入待支付、并接入欠费与催缴流程'
          )
        "
      />
      <el-form label-width="90px">
        <el-form-item :label="$t('租户 ID')" required>
          <el-input-number
            v-model="manualForm.tenant_id"
            :min="0"
            :controls="false"
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item :label="$t('账期天数')">
          <el-input-number
            v-model="manualForm.due_days"
            :min="1"
            :max="365"
            style="width: 180px"
          />
          <kit-text type="placeholder" size="xs" style="margin-left: 10px">{{
            $t('到期时间 = 现在 + 该天数')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="manualForm.remark"
            maxlength="200"
            :placeholder="$t('如「线下迁移服务费」')"
          />
        </el-form-item>
        <el-form-item :label="$t('明细')">
          <el-table :data="manualForm.items" size="small" border>
            <el-table-column :label="$t('说明')" min-width="180">
              <template #default="{ row }"
                ><el-input
                  v-model="row.description"
                  size="small"
                  :placeholder="$t('必填')" /></template
            ></el-table-column>
            <el-table-column :label="$t('金额')" width="130">
              <template #default="{ row }"
                ><el-input v-model="row.amount" size="small" placeholder="0.00"
                  ><template #prefix>{{ curSymbol }}</template></el-input
                ></template
              >
            </el-table-column>
            <el-table-column :label="$t('实例ID')" width="110">
              <template #default="{ row }"
                ><el-input
                  v-model="row.service_instance_id"
                  size="small"
                  :placeholder="$t('选填')" /></template
            ></el-table-column>
            <el-table-column :label="$t('操作')" width="70" align="center">
              <template #default="{ $index }">
                <el-button
                  link
                  type="danger"
                  :disabled="manualForm.items.length <= 1"
                  @click="manualForm.items.splice($index, 1)"
                  >{{ $t('删除') }}</el-button
                >
              </template>
            </el-table-column>
          </el-table>
          <el-button
            size="small"
            style="margin-top: 8px"
            @click="addManualItem"
            >{{ $t('+ 添加明细') }}</el-button
          >
          <div class="manual-total">
            {{ $t('合计') }} <b>{{ curSymbol }}{{ manualTotal }}</b>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="manualVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="acting" @click="submitManual">{{
          $t('确认出账')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { useRouter } from 'vue-router';
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import InvoiceDetailModal from '@/components/smart/InvoiceDetailModal.vue';
  import {
    listAdminInvoices,
    adminGetInvoice,
    adminAdjustInvoice,
    adminVoidInvoice,
    adminCreateInvoice,
    type ManualInvoiceItem,
    fmtMoney,
    fmtTime,
    INVOICE_STATUS
  } from '@/api/smart/finance';

  defineOptions({ name: 'FinanceInvoices' });

  const { t } = useI18n();

  const router = useRouter();

  const tableRef = ref<any>(null);
  const where = reactive<{ invoice_no?: string; status?: number }>({});

  const fmtDate = (v?: string) => {
    if (!v) return '-';
    const d = new Date(v);
    return isNaN(d.getTime()) ? v : d.toLocaleDateString('zh-CN');
  };

  const columns = computed<Columns>(() => [
    { prop: 'invoice_no', label: t('账单号'), minWidth: 190 },
    {
      prop: 'tenant_name',
      label: t('租户'),
      minWidth: 110,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    { columnKey: 'period', label: t('账期'), slot: 'period', minWidth: 170 },
    {
      prop: 'total_amount',
      label: t('总额(元)'),
      width: 105,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtMoney(r.total_amount)
    },
    {
      prop: 'paid_amount',
      label: t('已付(元)'),
      width: 105,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtMoney(r.paid_amount)
    },
    {
      columnKey: 'payable',
      prop: 'payable_amount',
      label: t('应付(元)'),
      width: 105,
      align: 'right',
      slot: 'payable'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'due_date',
      label: t('到期日'),
      width: 110,
      formatter: (r: any) => fmtDate(r.due_date)
    },
    {
      prop: 'created_at',
      label: t('生成时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 最多四个：明细、打印、调整、作废
      width: 196,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminInvoices({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  // ==================== 明细 ====================
  const detailVisible = ref(false);
  const detailLoading = ref(false);
  const detailData = ref<any>(null);
  // 打印视图新窗口打开（浏览器打印即导出 PDF）
  const openPrint = (row: any) => {
    const href = router.resolve('/finance/invoices/print/' + row.id).href;
    window.open(href, '_blank');
  };

  const openDetail = async (row: any) => {
    detailData.value = null;
    detailVisible.value = true;
    detailLoading.value = true;
    try {
      detailData.value = await adminGetInvoice(row.id);
    } catch (e: any) {
      KitMessage.error(e.message || t('加载明细失败'));
    } finally {
      detailLoading.value = false;
    }
  };

  // ==================== 调整 / 作废 ====================
  const currentRow = ref<any>(null);
  const acting = ref(false);
  const adjustVisible = ref(false);
  const adjustForm = reactive({ amount: '', reason: '' });
  const voidVisible = ref(false);
  const voidReason = ref('');

  const openAdjust = (row: any) => {
    currentRow.value = row;
    adjustForm.amount = '';
    adjustForm.reason = '';
    adjustVisible.value = true;
  };

  const submitAdjust = () => {
    if (!currentRow.value) return;
    const amt = Number(adjustForm.amount);
    if (!adjustForm.amount || isNaN(amt) || amt === 0) {
      KitMessage.warning(t('请输入非零的调整金额'));
      return;
    }
    if (!adjustForm.reason.trim()) {
      KitMessage.warning(t('请填写调整原因'));
      return;
    }
    acting.value = true;
    adminAdjustInvoice(
      currentRow.value.id,
      amt.toFixed(2),
      adjustForm.reason.trim()
    )
      .then(() => {
        adjustVisible.value = false;
        KitMessage.success(t('已调整'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('调整失败')))
      .finally(() => (acting.value = false));
  };

  const openVoid = (row: any) => {
    currentRow.value = row;
    voidReason.value = '';
    voidVisible.value = true;
  };

  const submitVoid = () => {
    if (!currentRow.value) return;
    acting.value = true;
    adminVoidInvoice(currentRow.value.id, voidReason.value.trim() || undefined)
      .then(() => {
        voidVisible.value = false;
        KitMessage.success(t('已作废'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('作废失败')))
      .finally(() => (acting.value = false));
  };

  // ===== 手工出账 =====
  const manualVisible = ref(false);
  const manualForm = reactive<{
    tenant_id: number;
    due_days: number;
    remark: string;
    items: {
      description: string;
      amount: string;
      service_instance_id: string;
    }[];
  }>({ tenant_id: 0, due_days: 7, remark: '', items: [] });

  const addManualItem = () =>
    manualForm.items.push({
      description: '',
      amount: '',
      service_instance_id: ''
    });

  const manualTotal = computed(() =>
    manualForm.items
      .reduce((sum, it) => sum + (Number(it.amount) || 0), 0)
      .toFixed(2)
  );

  const openManual = () => {
    manualForm.tenant_id = 0;
    manualForm.due_days = 7;
    manualForm.remark = '';
    manualForm.items = [];
    addManualItem();
    manualVisible.value = true;
  };

  const submitManual = () => {
    if (!manualForm.tenant_id || manualForm.tenant_id <= 0) {
      KitMessage.warning(t('请填写租户 ID'));
      return;
    }
    const items: ManualInvoiceItem[] = [];
    for (const it of manualForm.items) {
      const desc = it.description.trim();
      const amt = Number(it.amount);
      // 后端同样会拒，但在这里先拦一道：让运营当场知道是哪一行有问题，
      // 而不是拿到一句笼统的“账单创建失败”
      if (!desc) {
        KitMessage.warning(t('每条明细都要填说明'));
        return;
      }
      if (!isFinite(amt) || amt <= 0) {
        KitMessage.warning(t('明细「{v1}」的金额必须是正数', { v1: desc }));
        return;
      }
      const si = Number(it.service_instance_id);
      items.push({
        description: desc,
        amount: amt.toFixed(2),
        ...(si > 0 ? { service_instance_id: si } : {})
      });
    }
    acting.value = true;
    adminCreateInvoice({
      tenant_id: manualForm.tenant_id,
      due_days: manualForm.due_days,
      remark: manualForm.remark.trim(),
      items
    })
      .then((r) => {
        manualVisible.value = false;
        KitMessage.success(
          t('已出账 {v1}（含税 {cur}{v2}，税额 {cur}{v3}）', {
            cur: curSymbol.value,
            v1: r.invoice_no,
            v2: r.total_amount,
            v3: r.tax_amount
          })
        );
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('出账失败')))
      .finally(() => (acting.value = false));
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.invoice_no = undefined;
    where.status = undefined;
    reload();
  };
</script>

<style lang="scss" scoped>
  .inv-period {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }
  .manual-total {
    margin-top: 8px;
    text-align: right;
  }
  .manual-total b {
    font-size: 18px;
    color: var(--el-color-danger);
    font-variant-numeric: tabular-nums;
  }
  // 应付是这张表最该被看见的数，未结清时加重
  .inv-payable {
    font-variant-numeric: tabular-nums;
    &.is-due {
      font-weight: 600;
      color: var(--el-color-danger);
    }
  }
</style>

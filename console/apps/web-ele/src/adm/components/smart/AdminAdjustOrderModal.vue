<!--
  管理端改价弹窗：只对待支付(status=0)订单开放。
  金额与周期都可空 = 不改；原因必填，进管理员备注与审计。
-->
<template>
  <kit-modal
    :model-value="modelValue"
    :title="$t('改价')"
    width="480px"
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
    @open="onOpen"
  >
    <el-form label-width="96px" @submit.prevent>
      <el-form-item :label="$t('订单号')">
        <span>{{ order?.order_no || '-' }}</span>
      </el-form-item>
      <el-form-item :label="$t('当前应付')">
        <b class="aao-payable"
          >{{ curSymbol }}{{ fmtMoney(order?.payable_amount) }}</b
        >
      </el-form-item>
      <el-form-item :label="$t('当前周期')">
        <span>{{ currentCycleText }}</span>
      </el-form-item>
      <el-form-item :label="$t('新应付金额')">
        <el-input
          v-model="form.payable_amount"
          clearable
          style="width: 200px"
          :placeholder="$t('留空不改')"
        >
          <template #prefix>{{ curSymbol }}</template>
        </el-input>
      </el-form-item>
      <el-form-item v-if="showCycle" :label="$t('新周期')">
        <!-- 续费、升降配按机器现在的配置和剩余时间算价，周期不能在一张单上单独改（后端回 60756） -->
        <kit-text v-if="!canChangeCycle" type="placeholder">{{
          $t('续费单、升降配单不能改周期')
        }}</kit-text>
        <el-select
          v-else
          v-model="form.billing_cycle"
          clearable
          :loading="cyclesLoading"
          style="width: 200px"
          :placeholder="$t('留空不改')"
        >
          <el-option
            v-for="c in cycleOptions"
            :key="c.code"
            :label="c.label"
            :value="c.code"
          />
        </el-select>
      </el-form-item>
      <el-form-item :label="$t('原因')" required>
        <el-input
          v-model="form.reason"
          type="textarea"
          :rows="2"
          maxlength="200"
          :placeholder="$t('必填')"
        />
      </el-form-item>
      <el-form-item :label="$t('备注')">
        <el-input
          v-model="form.remark"
          type="textarea"
          :rows="2"
          maxlength="500"
          :placeholder="$t('管理员备注，客户不可见')"
        />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">{{
        $t('取消')
      }}</el-button>
      <el-button type="primary" :loading="submitting" @click="submit">{{
        $t('确认改价')
      }}</el-button>
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { orderPayCheckFailed } from '#/admin/order-pay-check';
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  import {
    adminAdjustOrder,
    fmtMoney,
    CYCLE_TEXT,
    type OrderInfo
  } from '@/api/smart/finance';
  import { adminGetProductDetail } from '@/api/smart/admin-catalog';
  import type { ProductPricingPlan } from '@/api/smart/market';

  loadCurrencies();

  const props = defineProps<{
    modelValue: boolean;
    order: OrderInfo | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'done', order: OrderInfo): void;
  }>();

  const { t } = useI18n();

  const form = reactive({
    payable_amount: '',
    billing_cycle: '',
    reason: '',
    remark: ''
  });
  const submitting = ref(false);

  /** 周期全集：编码与后端 cycleNames 对齐，改价接口收的是编码字符串 */
  const CYCLE_DEFS = [
    { value: 1, code: 'monthly' },
    { value: 2, code: 'quarterly' },
    { value: 3, code: 'semi_annually' },
    { value: 4, code: 'annually' }
  ].map((c) => ({ ...c, label: CYCLE_TEXT[c.value] }));

  const currentCycleText = computed(() => {
    const o = props.order;
    if (!o) return '-';
    if (Number(o.billing_type) === 2) return t('按量');
    return CYCLE_TEXT[Number(o.billing_cycle)] || '-';
  });
  /** 按量订单没有周期可改 */
  const showCycle = computed(() => Number(props.order?.billing_type) !== 2);

  /** 只有新购单能换周期；类型有的接口回数字（1 新购）、有的回 new */
  const canChangeCycle = computed(() =>
    ['1', 'new'].includes(String(props.order?.order_type ?? 'new'))
  );

  // 新周期只能选该订单商品真的在卖的档；商品详情拿不到时退回全集，交给后端把关
  const cyclesLoading = ref(false);
  const cycleOptions = ref(CYCLE_DEFS);
  const loadCycles = async () => {
    cycleOptions.value = CYCLE_DEFS;
    const pid = Number(props.order?.product_id || 0);
    if (!pid || !canChangeCycle.value) return;
    cyclesLoading.value = true;
    try {
      const detail = await adminGetProductDetail(pid);
      const plans: ProductPricingPlan[] = detail?.pricing_plans || [];
      const cyclePlans = plans.filter((p) => {
        const bt = Number(p.billing_type);
        return bt === 1 || bt === 3;
      });
      if (!plans.length) return;
      const codes = new Set(
        cyclePlans.map(
          (p) => (p.billing_cycle || '').trim().toLowerCase() || 'monthly'
        )
      );
      cycleOptions.value = CYCLE_DEFS.filter((c) => codes.has(c.code));
    } catch {
      /* 退回全集 */
    } finally {
      cyclesLoading.value = false;
    }
  };

  const onOpen = () => {
    form.payable_amount = '';
    form.billing_cycle = '';
    form.reason = '';
    form.remark = '';
    loadCycles();
  };

  const submit = async () => {
    if (!props.order) return;
    const amount = form.payable_amount.trim();
    if (amount) {
      const n = Number(amount);
      if (isNaN(n) || n < 0) {
        KitMessage.warning(t('金额必须是不小于 0 的数字'));
        return;
      }
    }
    if (!amount && !form.billing_cycle) {
      KitMessage.warning(
        canChangeCycle.value
          ? t('金额和周期至少改一项')
          : t('请填写新应付金额')
      );
      return;
    }
    if (!form.reason.trim()) {
      KitMessage.warning(t('请填写原因'));
      return;
    }
    submitting.value = true;
    try {
      const res = await adminAdjustOrder(props.order.id, {
        payable_amount: amount || undefined,
        billing_cycle: form.billing_cycle || undefined,
        reason: form.reason.trim(),
        remark: form.remark.trim() || undefined
      });
      KitMessage.success(t('改价成功'));
      if (res?.warning) KitMessage.warning(res.warning);
      emit('done', res?.order);
      emit('update:modelValue', false);
    } catch (e: any) {
      // 2.6.3.1：其实已经付了（110007，关掉弹窗、刷新列表）/ 付款还在确认中（60712，弹窗留着），见 admin/order-pay-check.ts
      const handled = orderPayCheckFailed(e, () => {
        if (props.order) emit('done', props.order);
        emit('update:modelValue', false);
      });
      if (!handled) KitMessage.error(e?.message || t('改价失败'));
    } finally {
      submitting.value = false;
    }
  };
</script>

<style lang="scss" scoped>
  .aao-payable {
    color: var(--el-color-danger);
    font-variant-numeric: tabular-nums;
  }
</style>

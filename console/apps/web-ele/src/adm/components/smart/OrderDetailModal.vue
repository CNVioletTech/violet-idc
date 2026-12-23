<!-- 订单详情弹窗（用户端/管理端共用，纯展示） -->
<template>
  <kit-modal
    :model-value="modelValue"
    title="订单详情"
    width="640px"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <!-- 线下付款（对公转账 / USDT）被驳回：订单为什么还没付上，写在最上面（2.6.0.0） -->
    <el-alert
      v-if="order && rejected"
      class="od-rejected"
      :closable="false"
      show-icon
      type="warning"
      :title="rejected.title"
      :description="rejected.detail"
    />
    <!-- 客户传过付款凭证、在等财务确认：订单先留着，最多留到什么时候 -->
    <el-alert
      v-if="order && hold"
      class="od-hold"
      :closable="false"
      show-icon
      type="info"
      :title="hold.text"
    />
    <el-descriptions v-if="order" :column="2" border size="small">
      <el-descriptions-item label="订单号" :span="2">{{
        order.order_no
      }}</el-descriptions-item>
      <el-descriptions-item label="商品">{{
        order.product_name || '-'
      }}</el-descriptions-item>
      <el-descriptions-item label="类型">{{
        ORDER_TYPE[order.order_type] || order.order_type
      }}</el-descriptions-item>
      <el-descriptions-item label="规格" :span="2">
        <span v-if="specsText">{{ specsText }}</span>
        <span v-else style="color: var(--el-text-color-placeholder)">-</span>
      </el-descriptions-item>
      <el-descriptions-item label="计费"
        >{{ BILLING_TYPE[order.billing_type] || '-' }} ×
        {{ order.quantity || 1 }}</el-descriptions-item
      >
      <!-- 勾了线路的商品（第三步一期）：地域 › 可用区、线路；没线路的订单照旧只写资源域 -->
      <template v-if="order.route_name">
        <el-descriptions-item :label="$t('地域 / 可用区')">{{
          [order.region_name, order.domain_name]
            .filter((x: string, i: number, all: string[]) => x && all.indexOf(x) === i)
            .join(' › ') || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('线路')">{{
          order.route_name
        }}</el-descriptions-item>
      </template>
      <el-descriptions-item v-else label="资源域">{{
        order.domain_name || '-'
      }}</el-descriptions-item>
      <el-descriptions-item label="原价"
        >{{ curSymbol
        }}{{ fmtMoney(order.original_amount) }}</el-descriptions-item
      >
      <el-descriptions-item label="优惠">
        -{{ curSymbol }}{{ fmtMoney(order.discount_amount) }}
        <el-tag
          v-if="order.coupon_code"
          size="small"
          effect="plain"
          style="margin-left: 6px"
          >{{ order.coupon_code }}</el-tag
        >
      </el-descriptions-item>
      <!-- 管理员改过价才有这一行：客户端也显示，让客户知道应付为什么和原价对不上 -->
      <el-descriptions-item v-if="hasAdjustment" :label="$t('管理员调整')">
        <span
          :style="{
            color: adjustmentNegative
              ? 'var(--el-color-success)'
              : 'var(--el-color-warning)'
          }"
          >{{ adjustmentNegative ? '-' : '+' }}{{ curSymbol
          }}{{ fmtMoney(Math.abs(Number(order.adjustment_amount))) }}</span
        >
      </el-descriptions-item>
      <el-descriptions-item label="应付">
        <b style="color: var(--el-color-danger)"
          >{{ curSymbol }}{{ fmtMoney(order.payable_amount) }}</b
        >
      </el-descriptions-item>
      <el-descriptions-item label="已付"
        >{{ curSymbol }}{{ fmtMoney(order.paid_amount) }}</el-descriptions-item
      >
      <el-descriptions-item label="状态">
        <el-tag
          size="small"
          :type="(ORDER_STATUS[order.status]?.type as any) || 'info'"
        >
          {{ ORDER_STATUS[order.status]?.text || order.status }}
        </el-tag>
        <el-tag
          v-if="fulfillmentOf(order)"
          size="small"
          effect="plain"
          style="margin-left: 4px"
          :type="fulfillmentOf(order)!.type as any"
        >
          {{ fulfillmentOf(order)!.text }}
        </el-tag>
      </el-descriptions-item>
      <el-descriptions-item label="租户" v-if="order.tenant_name">{{
        order.tenant_name
      }}</el-descriptions-item>
      <el-descriptions-item label="创建时间">{{
        fmtTime(order.created_at)
      }}</el-descriptions-item>
      <el-descriptions-item label="支付时间">{{
        fmtTime(order.paid_at)
      }}</el-descriptions-item>
      <el-descriptions-item label="备注" :span="2">{{
        order.remark || '-'
      }}</el-descriptions-item>
      <!-- 管理员备注是内部信息，用户端不显示 -->
      <el-descriptions-item
        v-if="isAdmin && order.admin_notes"
        :label="$t('管理员备注')"
        :span="2"
        >{{ order.admin_notes }}</el-descriptions-item
      >
      <el-descriptions-item v-if="instanceId" label="服务实例" :span="2">
        <el-link type="primary" :underline="false" @click="goInstance">
          #{{ instanceId }} · 查看实例
        </el-link>
      </el-descriptions-item>
    </el-descriptions>
    <el-empty v-else-if="!loading" description="加载失败" />
    <div v-if="loading" v-loading="true" style="height: 120px"></div>
  </kit-modal>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { computed, ref, watch } from 'vue';
  import { useRouter } from 'vue-router';
  import {
    fmtMoney,
    fmtTime,
    fulfillmentOf,
    ORDER_STATUS,
    ORDER_TYPE
  } from '@/api/smart/finance';
  import {
    specsTextWith,
    loadSpecLabels,
    type SpecLabelMap
  } from '@/utils/spec-label';
  import { getLoginMode } from '@/utils/login-mode';
  import { useI18n } from '#/admin/kit';
  import { voucherHold } from '#/console/voucher-hold';

  const { t } = useI18n();

  const props = defineProps<{
    modelValue: boolean;
    order: any;
    loading?: boolean;
    /** 管理端视角：显示管理员备注等内部字段。不传则按当前登录态判断 */
    admin?: boolean;
  }>();
  const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>();

  const isAdmin = computed(() =>
    props.admin === undefined ? getLoginMode() === 'admin' : props.admin
  );
  // 后端没调过价时给 "0"/空，这一行不出现
  const hasAdjustment = computed(() => {
    const n = Number(props.order?.adjustment_amount);
    return Number.isFinite(n) && n !== 0;
  });
  const adjustmentNegative = computed(
    () => Number(props.order?.adjustment_amount) < 0
  );

  /**
   * 线下付款被驳回（后端 2.6.0.0，对接说明 finance-frontend-api.md 2.4）：订单详情的 offline_payment_rejected，
   * 这张订单最近的一张支付单是被驳回关闭的线下付款单（对公转账 / USDT）时非空；客户之后又发起了付款、
   * 订单已经付了都是 null。老后端没有这个字段，不显示。
   */
  const REJECTED_METHOD: Record<string, string> = {
    offline: '对公转账',
    usdt: 'USDT'
  };
  const rejected = computed(() => {
    const r = props.order?.offline_payment_rejected;
    if (!r || typeof r !== 'object') return null;
    const method = REJECTED_METHOD[String(r.payment_method ?? '')];
    const name = [method ? t(method) : '', String(r.payment_no ?? '')]
      .filter(Boolean)
      .join(' · ');
    return {
      title: name
        ? t('线下付款被驳回（{v1}）', { v1: name })
        : t('线下付款被驳回'),
      detail: [
        r.reason ? t('驳回原因：{v1}', { v1: r.reason }) : '',
        r.rejected_at ? t('驳回时间：{v1}', { v1: r.rejected_at }) : ''
      ]
        .filter(Boolean)
        .join('　')
    };
  });

  /** 传过付款凭证、在等财务确认的（extra.voucher_hold_until 有值） */
  const hold = computed(() => voucherHold(props.order, t));

  const BILLING_TYPE: Record<number, string> = {
    1: '包周期',
    2: '按量',
    3: '一次性'
  };

  // 与实例详情同一套规格口径（"内存 4 GB"），不再裸拼 memory_gb=4
  // 规格翻译表按订单商品取（魔方 V10 通用产品的规格键/值是上游 id，查表翻不出来）
  const specLabels = ref<SpecLabelMap | null>(null);
  watch(
    () => props.order?.product_id,
    (pid) => {
      specLabels.value = null;
      if (pid) {
        loadSpecLabels(pid).then((m) => {
          if (props.order?.product_id === pid) specLabels.value = m;
        });
      }
    },
    { immediate: true }
  );
  const specsText = computed(() => {
    const specs = props.order?.specs;
    if (!specs || typeof specs !== 'object') return '';
    return specsTextWith(specs, specLabels.value);
  });

  // 订单开通出的实例：明细回填了 service_instance_id 才有
  const instanceId = computed<number>(() => {
    const o = props.order;
    if (!o) return 0;
    const direct = Number(o.service_instance_id || 0);
    if (direct) return direct;
    const items: any[] = Array.isArray(o.items) ? o.items : [];
    for (const it of items) {
      const id = Number(it?.service_instance_id || 0);
      if (id) return id;
    }
    return 0;
  });
  const router = useRouter();
  const goInstance = () => {
    const id = instanceId.value;
    if (!id) return;
    emit('update:modelValue', false);
    router.push(
      getLoginMode() === 'admin'
        ? `/res/instances/${id}`
        : `/resource/instances/${id}`
    );
  };
</script>

<style lang="scss" scoped>
  .od-hold,
  .od-rejected {
    margin-bottom: 12px;
  }
</style>

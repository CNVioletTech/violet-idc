<!--
  管理端代客下单弹窗。
  tenantId 传了就锁定客户（租户详情页进来），不传则显示租户远程搜索（订单列表进来）。
  商品/规格/周期的口径与用户端选购页（views/market/buy）保持一致：
  周期只出该商品真的在卖的档，规格按 spec_templates 渲染、带 when 条件的只在命中时显示。
  商品勾了线路时（第三步一期）选线路、不再选资源域（可用区由线路推出来）；代客下单不受线路的新购开关、停用、
  可见范围、可用区售罄限制，下单前二次确认，后端回 route_notice 时把越过了哪几条显示出来（不当成报错）。
-->
<template>
  <kit-modal
    :model-value="modelValue"
    :title="$t('新建订单')"
    width="680px"
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
    @open="onOpen"
  >
    <el-form label-width="96px" @submit.prevent>
      <!-- 客户 -->
      <el-form-item :label="$t('客户')" required>
        <template v-if="tenantId">
          <span>{{ lockedTenantLabel }}</span>
        </template>
        <el-select
          v-else
          v-model="form.tenant_id"
          filterable
          remote
          clearable
          :remote-method="searchTenants"
          :loading="tenantLoading"
          :placeholder="$t('输入客户名称搜索')"
          style="width: 100%"
        >
          <el-option
            v-for="tn in tenantOptions"
            :key="tn.id"
            :label="tenantLabel(tn)"
            :value="tn.id"
          />
        </el-select>
      </el-form-item>

      <!-- 商品 -->
      <el-form-item :label="$t('商品')" required>
        <el-select
          v-model="form.product_id"
          filterable
          remote
          clearable
          :remote-method="searchProducts"
          :loading="productLoading"
          :placeholder="$t('输入商品名称搜索')"
          style="width: 100%"
          @change="onProductChange"
        >
          <el-option
            v-for="p in productOptions"
            :key="p.id"
            :label="p.name"
            :value="p.id"
          >
            <span>{{ p.name }}</span>
            <el-tag
              v-if="p.status !== 1"
              size="small"
              effect="plain"
              :type="(PRODUCT_STATUS[p.status]?.type as any) || 'info'"
              style="margin-left: 8px"
              >{{ PRODUCT_STATUS[p.status]?.text || p.status }}</el-tag
            >
          </el-option>
        </el-select>
      </el-form-item>

      <div v-loading="detailLoading">
        <template v-if="form.product_id && !detailLoading">
          <!-- 计费方式 -->
          <el-form-item :label="$t('计费方式')">
            <el-radio-group v-model="form.billing_type">
              <el-radio-button v-if="hasPrepaid" :value="1">{{
                $t('包周期')
              }}</el-radio-button>
              <el-radio-button v-if="hasPostpaid" :value="2">{{
                $t('按量')
              }}</el-radio-button>
            </el-radio-group>
          </el-form-item>
          <!-- 周期 -->
          <el-form-item v-if="form.billing_type === 1" :label="$t('周期')">
            <el-select
              v-model="form.billing_cycle"
              style="width: 200px"
              :placeholder="$t('选择周期')"
            >
              <el-option
                v-for="c in cycles"
                :key="c.value"
                :label="c.label"
                :value="c.value"
              />
            </el-select>
            <kit-text
              v-if="!cycles.length"
              type="danger"
              size="sm"
              style="margin-left: 8px"
              >{{ $t('该商品没有在售的包周期方案') }}</kit-text
            >
          </el-form-item>

          <!-- 线路（商品勾了线路时必选，第三步一期；放在规格前面：魔方 V10 按线路拆开的带宽档跟着线路变）：代客下单也会被拒的置灰写原因；客户自己买会被拦的能选，先标出来 -->
          <el-form-item v-if="routesEnabled" :label="$t('线路')" required>
            <el-select
              v-model="form.route_id"
              filterable
              style="width: 100%"
              :placeholder="routeOptions.length ? $t('选线路') : $t('这个商品勾的线路都删了')"
            >
              <el-option
                v-for="r in routeOptions"
                :key="r.id"
                class="aco-route-item"
                :disabled="!r.admin_allowed"
                :label="`${r.region_name} › ${r.zone_name} › ${r.name}`"
                :value="r.id"
              >
                <div class="aco-route-opt">
                  <span>{{ r.region_name }} › {{ r.zone_name }} › {{ r.name }}</span>
                  <el-tag
                    v-if="!r.admin_allowed"
                    size="small"
                    effect="plain"
                    type="danger"
                    >{{ $t('代客下单也会被拒') }}</el-tag
                  >
                  <el-tag
                    v-else-if="r.customer_blocked"
                    size="small"
                    effect="plain"
                    type="warning"
                    >{{ $t('客户自己买会被拦') }}</el-tag
                  >
                </div>
                <div
                  v-if="!r.admin_allowed || r.customer_blocked"
                  class="aco-route-why"
                  :class="{ 'is-bad': !r.admin_allowed }"
                >
                  {{ r.admin_allowed ? r.customer_block_reason : r.admin_reason }}
                </div>
              </el-option>
            </el-select>
            <div v-if="pickedRoute?.customer_blocked" class="aco-route-hint">
              {{
                t(
                  '客户自己买会被拦：{v1}。代客下单不受这个限制，提交前会再确认一次。',
                  { v1: pickedRoute.customer_block_reason }
                )
              }}
            </div>
          </el-form-item>

          <!-- 规格 -->
          <el-form-item
            v-for="tpl in visibleSpecTemplates"
            :key="tpl.code"
            :label="tpl.name"
          >
            <el-select
              v-if="tpl.options && tpl.options.length"
              v-model="specs[tpl.code]"
              :placeholder="tpl.name"
              style="min-width: 200px"
            >
              <el-option
                v-for="o in optionsOf(tpl)"
                :key="o.id"
                :label="o.label"
                :value="o.value"
              />
            </el-select>
            <template v-else>
              <el-input-number
                v-model="specs[tpl.code]"
                :min="numMin(tpl)"
                :max="numMax(tpl, 9999)"
                :step="Number(tpl.step) || 1"
              />
              <span v-if="tpl.unit" class="aco-unit">{{ tpl.unit }}</span>
            </template>
          </el-form-item>
          <el-form-item v-if="!specTemplates.length" :label="$t('规格')">
            <kit-text type="placeholder" size="sm">{{
              $t('该商品未配置规格模板')
            }}</kit-text>
          </el-form-item>

          <!-- 资源域（云商品选部署区域；不选由后端按默认分配）。勾了线路的商品由线路推出来，不选 -->
          <el-form-item
            v-if="domainOptions.length && !routesEnabled"
            :label="$t('资源域')"
          >
            <el-select
              v-model="form.domain_id"
              clearable
              style="width: 200px"
              :placeholder="$t('默认')"
            >
              <el-option
                v-for="d in domainOptions"
                :key="d.id"
                :label="d.name"
                :value="d.id"
              />
            </el-select>
          </el-form-item>
        </template>
      </div>

      <el-form-item :label="$t('数量')">
        <el-input-number v-model="form.quantity" :min="1" :max="999" />
      </el-form-item>
      <el-form-item :label="$t('优惠券码')">
        <el-input
          v-model="form.coupon_code"
          clearable
          style="width: 240px"
          :placeholder="$t('可选')"
        />
      </el-form-item>
      <el-form-item :label="$t('成交价')">
        <el-input
          v-model="form.override_amount"
          clearable
          style="width: 200px"
          :placeholder="$t('可选')"
        >
          <template #prefix>{{ curSymbol }}</template>
        </el-input>
        <kit-text type="placeholder" size="sm" style="margin-left: 8px">{{
          $t('填写后直接作为应付金额')
        }}</kit-text>
      </el-form-item>
      <el-form-item :label="$t('预估价')">
        <template v-if="quoting">
          <kit-text type="placeholder" size="sm">{{ $t('计算中…') }}</kit-text>
        </template>
        <template v-else-if="preview">
          <b class="aco-price"
            >{{ curSymbol }}{{ fmtMoney(preview.final_price) }}</b
          >
          <kit-text
            v-if="Number(preview.discount_amount) > 0"
            type="placeholder"
            size="sm"
            style="margin-left: 8px"
          >
            {{ $t('原价') }} {{ curSymbol
            }}{{ fmtMoney(preview.original_price) }}
          </kit-text>
          <div class="aco-price-hint">
            {{
              $t(
                '按公开牌价试算，不含该客户的专属折扣与券；以提交后返回的应付为准'
              )
            }}
          </div>
        </template>
        <kit-text v-else type="placeholder" size="sm">-</kit-text>
      </el-form-item>
      <!-- 客户级开通参数（开通插件声明，如 SSL 的证书域名）：代客下单时由管理员代填。
           后端下单时会校验必填项，这里不渲染的话这类商品根本建不了单 -->
      <el-form-item
        v-for="f in customerFields"
        :key="f.key"
        :label="f.label"
        :required="f.required"
      >
        <el-select
          v-if="f.type === 'select'"
          v-model="customerParams[f.key]"
          clearable
          :placeholder="f.help || f.label"
          style="width: 100%"
        >
          <el-option
            v-for="o in f.options || []"
            :key="o.value"
            :label="o.label"
            :value="o.value"
          />
        </el-select>
        <el-switch
          v-else-if="f.type === 'switch'"
          :model-value="customerParams[f.key] === 'true'"
          @update:model-value="
            (v: any) => (customerParams[f.key] = v ? 'true' : 'false')
          "
        />
        <el-input
          v-else
          v-model="customerParams[f.key]"
          :type="f.type === 'textarea' || f.type === 'number' ? f.type : 'text'"
          :rows="3"
          :placeholder="f.type === 'password' ? $t('留空则自动生成') : ''"
        />
        <div v-if="f.help && f.type !== 'select'" class="aco-price-hint">
          {{ f.help }}
        </div>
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
        $t('创建订单')
      }}</el-button>
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, watch, onBeforeUnmount } from 'vue';
  import { ElMessageBox } from 'element-plus';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    getOrderRouteOptions,
    type OrderRouteOption
  } from '#/api/admin-routes';
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  import {
    adminCreateOrder,
    adminListTenants,
    adminGetTenant,
    fmtMoney,
    CYCLE_TEXT,
    type OrderInfo
  } from '@/api/smart/finance';
  import {
    adminListProducts,
    adminGetProductDetail,
    adminListSpecRules,
    PRODUCT_STATUS
  } from '@/api/smart/admin-catalog';
  import { selectionOf, toRuleSpecs, visibleMap } from '@/utils/spec-rules';
  import { useSpecRules } from '@/utils/use-spec-rules';
  import { listResourceDomains } from '@/api/smart/admin-resource';
  import {
    calculatePrice,
    initSpecs,
    getProductCustomerParams,
    type CustomerParamField,
    type SpecTemplate,
    type ProductPricingPlan,
    specMin
  } from '@/api/smart/market';

  loadCurrencies();

  const props = defineProps<{
    modelValue: boolean;
    /** 传了就锁定客户，不再显示租户搜索 */
    tenantId?: number;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'done', order: OrderInfo): void;
  }>();

  const { t } = useI18n();

  // ==================== 表单 ====================
  const form = reactive<{
    tenant_id?: number;
    product_id?: number;
    domain_id?: number;
    route_id?: number;
    billing_type: number;
    billing_cycle?: number;
    quantity: number;
    coupon_code: string;
    override_amount: string;
    remark: string;
  }>({
    tenant_id: undefined,
    product_id: undefined,
    domain_id: undefined,
    route_id: undefined,
    billing_type: 1,
    billing_cycle: 1,
    quantity: 1,
    coupon_code: '',
    override_amount: '',
    remark: ''
  });
  // 枚举型规格是字符串、数值型是 number，同一个键分别绑到 el-select / el-input-number，用 any
  const specs = reactive<Record<string, any>>({});
  const submitting = ref(false);

  const resetForm = () => {
    form.tenant_id = props.tenantId || undefined;
    form.product_id = undefined;
    form.domain_id = undefined;
    resetRoutes();
    form.billing_type = 1;
    form.billing_cycle = 1;
    form.quantity = 1;
    form.coupon_code = '';
    form.override_amount = '';
    form.remark = '';
    Object.keys(specs).forEach((k) => delete specs[k]);
    specTemplates.value = [];
    pricingPlans.value = [];
    preview.value = null;
    // 客户级参数（如证书域名）渲染在商品区块外面，不清的话再次打开会留着上一单的字段和值
    resetCustomerParams();
  };

  // ==================== 客户 ====================
  const tenantOptions = ref<any[]>([]);
  const tenantLoading = ref(false);
  const tenantLabel = (tn: any) =>
    `${tn.name || tn.contact_name || '-'} (#${tn.id})`;
  const searchTenants = async (q: string) => {
    tenantLoading.value = true;
    try {
      const res = await adminListTenants({
        page: 1,
        limit: 20,
        name: (q || '').trim() || undefined
      });
      tenantOptions.value = res.list;
    } catch {
      tenantOptions.value = [];
    } finally {
      tenantLoading.value = false;
    }
  };
  // 锁定客户时只显示个名字；拉不到就退回 #id
  const lockedTenant = ref<any>(null);
  const lockedTenantLabel = computed(() =>
    lockedTenant.value
      ? tenantLabel(lockedTenant.value)
      : `#${props.tenantId || '-'}`
  );

  // ==================== 商品 ====================
  const productOptions = ref<any[]>([]);
  const productLoading = ref(false);
  const searchProducts = async (q: string) => {
    productLoading.value = true;
    try {
      const res = await adminListProducts({
        page: 1,
        limit: 20,
        name: (q || '').trim() || undefined
      });
      productOptions.value = res.list;
    } catch {
      productOptions.value = [];
    } finally {
      productLoading.value = false;
    }
  };

  const detailLoading = ref(false);
  const specTemplates = ref<SpecTemplate[]>([]);
  const pricingPlans = ref<ProductPricingPlan[]>([]);
  const domainOptions = ref<any[]>([]);

  /** billing_type：1 包周期(prepaid) 2 按量(postpaid) 3 一次性(one_time)；口径同选购页 */
  const hasPlan = (bt: number) =>
    pricingPlans.value.some((p) => Number(p.billing_type) === bt);
  const hasPrepaid = computed(
    () => !pricingPlans.value.length || hasPlan(1) || hasPlan(3)
  );
  const hasPostpaid = computed(() => hasPlan(2));

  /**
   * 周期全集，编码与后端 pricing_service/billing_cycle.go cycleNames 对齐：
   * 1 monthly / 2 quarterly / 3 semi_annually / 4 annually（5 是 hourly，不是周期）。
   */
  const CYCLE_DEFS = [
    { value: 1, code: 'monthly' },
    { value: 2, code: 'quarterly' },
    { value: 3, code: 'semi_annually' },
    { value: 4, code: 'annually' }
  ].map((c) => ({ ...c, label: CYCLE_TEXT[c.value] }));
  /** 只出该商品真的在卖的周期；billing_cycle 为空的方案是隐式月付 */
  const cycles = computed(() => {
    if (!pricingPlans.value.length) return CYCLE_DEFS;
    const cyclePlans = pricingPlans.value.filter((p) => {
      const bt = Number(p.billing_type);
      return bt === 1 || bt === 3;
    });
    if (!cyclePlans.length) return [];
    const codes = new Set(
      cyclePlans.map(
        (p) => (p.billing_cycle || '').trim().toLowerCase() || 'monthly'
      )
    );
    return CYCLE_DEFS.filter((c) => codes.has(c.code));
  });
  const snapCycle = () => {
    const list = cycles.value;
    if (!list.length) {
      form.billing_cycle = undefined;
      return;
    }
    if (!list.some((c) => c.value === form.billing_cycle)) {
      form.billing_cycle = list[0].value;
    }
  };

  // ==================== 线路（第三步一期） ====================
  /**
   * 商品勾的线路：GET /admin/orders/route-options（后端 6524a75 起，有代客下单权限就能取，不用可售范围的查看权限）。
   * routesEnabled=false（商品没勾线路）时照旧选资源域。
   */
  const routesEnabled = ref(false);
  const routeOptions = ref<OrderRouteOption[]>([]);
  /** 由线路决定、不再让操作员选的规格 code（同选购页的 hidden_specs） */
  const routeHidden = ref<Set<string>>(new Set());
  const pickedRoute = computed(() =>
    routeOptions.value.find((r) => r.id === form.route_id)
  );
  let routeSeq = 0;
  /** 线路还在取（最后发的那次还没回来） */
  let routesLoading = false;
  /** 取这个商品的线路；客户变了要重取（可见范围按客户算，「客户自己买会不会被拦」跟着变） */
  const loadRoutes = async (productId: number) => {
    const mine = ++routeSeq;
    routesLoading = true;
    try {
      const d = await getOrderRouteOptions(productId, form.tenant_id);
      if (mine !== routeSeq || form.product_id !== productId) return;
      routesEnabled.value = d.enabled;
      routeOptions.value = d.list ?? [];
      routeHidden.value = new Set(d.enabled ? (d.hidden_specs ?? []) : []);
      // 原来选的还在、还能选就留着；否则默认第一条客户自己也能买的，再不行第一条能选的
      if (!pickedRoute.value?.admin_allowed) {
        form.route_id =
          routeOptions.value.find((r) => r.admin_allowed && !r.customer_blocked)
            ?.id ?? routeOptions.value.find((r) => r.admin_allowed)?.id;
      }
    } catch {
      if (mine !== routeSeq) return;
      // 取不到就不选线路：提交时后端按规格推断，推断不了回「请选择线路」
      routesEnabled.value = false;
      routeOptions.value = [];
      routeHidden.value = new Set();
    } finally {
      if (mine === routeSeq) routesLoading = false;
    }
  };
  const resetRoutes = () => {
    routeSeq++;
    routesLoading = false;
    routesEnabled.value = false;
    routeOptions.value = [];
    routeHidden.value = new Set();
    form.route_id = undefined;
  };
  /**
   * 所选线路决定的规格值（spec_values，如 line_id）写进规格：显示条件和组合规则按它算（魔方 V10 按线路拆开的带宽档），
   * 这些规格不出现、也不提交，由后端按线路注入。
   * routeHidden 是商品所有线路决定的规格的并集：所选线路没给值的回到规格模板的默认值，不沿用上一条线路的
   * （同选购页 use-configure.ts 的 applyRouteSpecs）。
   */
  const applyRouteSpecs = () => {
    const sv = pickedRoute.value?.spec_values ?? {};
    for (const k of routeHidden.value) {
      const tpl = specTemplates.value.find((x) => x.code === k);
      if (!tpl) continue;
      const raw = sv[k];
      let v: number | string;
      if (raw === undefined || raw === null || raw === '') {
        v = initSpecs([tpl])[k]!;
      } else {
        v =
          !(tpl.options && tpl.options.length) && !isNaN(Number(raw))
            ? Number(raw)
            : String(raw);
      }
      if (String(specs[k] ?? '') !== String(v)) specs[k] = v;
    }
  };
  watch(
    () =>
      [
        form.route_id,
        specTemplates.value.length,
        ...[...routeHidden.value].map((k) => String(specs[k] ?? ''))
      ].join('|'),
    applyRouteSpecs
  );
  watch(
    () => form.tenant_id,
    () => {
      // 线路还在取的时候换了客户也要重取：在途的那次是按上一个客户算的（序号保护会丢掉它的响应）。
      // 已经取到、商品没勾线路的不用重取（勾没勾线路和客户无关）
      if (
        props.modelValue &&
        form.product_id &&
        (routesEnabled.value || routesLoading)
      )
        loadRoutes(form.product_id);
    }
  );

  /**
   * 带 when 条件的规格只在其它规格取到指定值时显示（如选了 2 号线路才显示那档带宽）；
   * 条件引用的规格自己也藏着时，跟着一起藏（visibleMap）
   */
  const visibleSpecTemplates = computed(() => {
    const shown = visibleMap(
      toRuleSpecs(specTemplates.value),
      selectionOf(specs)
    );
    return specTemplates.value.filter(
      (tpl) => !routeHidden.value.has(tpl.code) && shown[tpl.code]
    );
  });
  /** 只带当前显示的规格去询价/下单 */
  // 组合规则联动：与购买页同一套（代客下单后端同样硬拦，这里让操作员选不出下不了单的组合）
  const {
    optionsOf,
    numMin,
    numMax,
    load: loadSpecRules
  } = useSpecRules(specTemplates, specs, specMin, (list) =>
    KitMessage.info({
      message: t('已按商品的配置组合规则调整：{list}', { list }),
      plain: true
    })
  );

  // 客户级开通参数：提交时并入 specs（空值不带），与用户端购买页同一口径
  const customerFields = ref<CustomerParamField[]>([]);
  const customerParams = reactive<Record<string, string>>({});
  const resetCustomerParams = () => {
    customerFields.value = [];
    Object.keys(customerParams).forEach((k) => delete customerParams[k]);
  };

  const activeSpecs = () => {
    const out: Record<string, any> = {};
    for (const tpl of visibleSpecTemplates.value) {
      if (specs[tpl.code] !== undefined) out[tpl.code] = specs[tpl.code];
    }
    return out;
  };

  /**
   * 试算用的 specs = 操作员选的规格 + 所选线路决定的规格值（spec_values，魔方 V10 的 line_id 等）。
   * 试算不带 route_id：公开的试算接口不认管理端令牌、按访客算，后端 cad6e814 起带了 route_id 就按调用方身份走和下单
   * 同一个线路判定——「仅会员 / 仅代理商」、停用、停止新购、可用区暂不能买的线路会被拒，弹窗上就没有参考价了
   * （代客下单本身不受这些限制）。把 spec_values 并进 specs 和后端按 route_id 注入是同一个效果（对接说明 3.2）；
   * 线路没给值的规格不带，后端注入时也不会有它。
   */
  const quoteSpecs = () => ({
    ...activeSpecs(),
    ...(pickedRoute.value?.spec_values ?? {})
  });

  /** 下单用的 specs = 规格 + 已填的客户级参数；试算只用规格，这些字段不影响价格 */
  const orderSpecs = () => {
    const out = activeSpecs();
    for (const f of customerFields.value) {
      const v = (customerParams[f.key] ?? '').toString().trim();
      if (v) out[f.key] = v;
    }
    return out;
  };

  const onProductChange = async (id?: number) => {
    Object.keys(specs).forEach((k) => delete specs[k]);
    specTemplates.value = [];
    pricingPlans.value = [];
    preview.value = null;
    loadSpecRules([]);
    resetCustomerParams();
    resetRoutes();
    if (!id) return;
    loadRoutes(id);
    // 读不到就不显示这一段；后端仍会校验必填项并给出具体提示
    getProductCustomerParams(id)
      .then((fields) => {
        if (form.product_id !== id) return;
        customerFields.value = fields;
        for (const f of fields) {
          if (f.default !== undefined) customerParams[f.key] = f.default;
        }
      })
      .catch(() => {});
    detailLoading.value = true;
    try {
      const detail = await adminGetProductDetail(id);
      const templates: SpecTemplate[] = (detail?.spec_templates || []).slice();
      templates.sort(
        (a: SpecTemplate, b: SpecTemplate) =>
          (a.sort_order ?? 0) - (b.sort_order ?? 0)
      );
      specTemplates.value = templates;
      pricingPlans.value = detail?.pricing_plans || [];
      Object.assign(specs, initSpecs(templates));
      // 只取启用中的规则；读不到就不联动（提交时后端照样校验）
      const rules = await adminListSpecRules(id).catch(() => null);
      loadSpecRules(
        (rules?.list || [])
          .filter((r) => r.status === 1)
          .map((r) => ({ when: r.when, then: r.then }))
      );
      // 只配了按量的商品，默认的包周期是个点不了的死档；反过来同理
      if (!hasPrepaid.value && hasPostpaid.value) form.billing_type = 2;
      else if (!hasPostpaid.value) form.billing_type = 1;
      snapCycle();
    } catch (e: any) {
      KitMessage.error(e?.message || t('加载商品失败'));
    } finally {
      detailLoading.value = false;
    }
  };

  // ==================== 试算 ====================
  // /v1/pricing/calculate 是可选登录的公开试算；管理端令牌会被当作匿名，
  // 算出来的是公开牌价，仅供参考——真正的应付以提交后后端返回为准。
  // 因为按匿名算，试算不能带 route_id（匿名看不到、买不了的线路会被拒），见 quoteSpecs。
  const quoting = ref(false);
  const preview = ref<{
    original_price: string;
    discount_amount: string;
    final_price: string;
  } | null>(null);
  let quoteSeq = 0;
  const quote = async () => {
    if (!form.product_id || detailLoading.value) return;
    if (form.billing_type === 1 && !form.billing_cycle) {
      preview.value = null;
      return;
    }
    const seq = ++quoteSeq;
    quoting.value = true;
    try {
      const d = await calculatePrice({
        product_id: form.product_id,
        // 不带 route_id，线路决定的规格值并在 specs 里（见 quoteSpecs）
        specs: quoteSpecs(),
        billing_type: form.billing_type,
        billing_cycle: form.billing_type === 1 ? form.billing_cycle : undefined,
        quantity: form.quantity
      });
      if (seq !== quoteSeq) return;
      preview.value = d;
    } catch {
      // 下架商品 / 未配方案等试算不了的情形不打扰操作员，提交后由后端定夺
      if (seq !== quoteSeq) return;
      preview.value = null;
    } finally {
      if (seq === quoteSeq) quoting.value = false;
    }
  };
  let quoteTimer: ReturnType<typeof setTimeout> | undefined;
  const quoteDebounced = () => {
    clearTimeout(quoteTimer);
    quoteTimer = setTimeout(quote, 300);
  };
  onBeforeUnmount(() => clearTimeout(quoteTimer));
  watch(
    () => [
      form.product_id,
      form.billing_type,
      form.billing_cycle,
      form.quantity,
      form.route_id,
      { ...specs }
    ],
    () => {
      if (props.modelValue) quoteDebounced();
    },
    { deep: true }
  );
  watch(
    () => form.billing_type,
    (bt) => {
      if (bt === 1) snapCycle();
    }
  );

  // ==================== 打开/提交 ====================
  const onOpen = () => {
    resetForm();
    searchProducts('');
    if (props.tenantId) {
      lockedTenant.value = null;
      adminGetTenant(props.tenantId)
        .then((tn) => (lockedTenant.value = tn))
        .catch(() => void 0);
    } else {
      searchTenants('');
    }
    if (!domainOptions.value.length) {
      listResourceDomains()
        .then((list: any) => {
          domainOptions.value = Array.isArray(list) ? list : [];
        })
        .catch(() => void 0);
    }
  };

  const submit = async () => {
    const tenantId = Number(form.tenant_id || 0);
    if (!tenantId) {
      KitMessage.warning(t('请选择客户'));
      return;
    }
    if (!form.product_id) {
      KitMessage.warning(t('请选择商品'));
      return;
    }
    if (form.billing_type === 1 && !form.billing_cycle) {
      KitMessage.warning(t('该商品没有在售的包周期方案'));
      return;
    }
    const override = form.override_amount.trim();
    if (override) {
      const n = Number(override);
      if (isNaN(n) || n < 0) {
        KitMessage.warning(t('成交价必须是不小于 0 的数字'));
        return;
      }
    }
    for (const tpl of visibleSpecTemplates.value) {
      if (
        tpl.required &&
        (specs[tpl.code] === undefined || specs[tpl.code] === '')
      ) {
        KitMessage.warning(t('请填写 {name}', { name: tpl.name }));
        return;
      }
    }
    for (const f of customerFields.value) {
      if (f.required && !(customerParams[f.key] ?? '').toString().trim()) {
        KitMessage.warning(t('请填写 {name}', { name: f.label }));
        return;
      }
    }
    if (routesEnabled.value && !form.route_id) {
      KitMessage.warning(t('请选择线路'));
      return;
    }
    // 客户自己买会被拦（停用、停止新购、可见范围、可用区不能买）：代客下单不受限，先确认一次
    if (pickedRoute.value?.customer_blocked) {
      try {
        await ElMessageBox.confirm(
          t(
            '线路「{v1}」客户自己买会被拦：{v2}。代客下单不受这些限制，订单照常创建，并在订单的管理员备注里留一行记录。确定下单？',
            {
              v1: pickedRoute.value.name,
              v2: pickedRoute.value.customer_block_reason
            }
          ),
          t('代客下单越过线路限制'),
          {
            type: 'warning',
            confirmButtonText: t('确定下单'),
            cancelButtonText: t('取消')
          }
        );
      } catch {
        return;
      }
    }
    submitting.value = true;
    try {
      const order = await adminCreateOrder({
        tenant_id: tenantId,
        product_id: form.product_id,
        // 勾了线路的商品：可用区由线路推出来，不传资源域
        ...(form.route_id
          ? { route_id: form.route_id }
          : { domain_id: form.domain_id || undefined }),
        specs: orderSpecs(),
        billing_type: form.billing_type,
        billing_cycle: form.billing_type === 1 ? form.billing_cycle : undefined,
        quantity: form.quantity || 1,
        coupon_code: form.coupon_code.trim() || undefined,
        override_amount: override || undefined,
        remark: form.remark.trim() || undefined
      });
      KitMessage.success(
        order?.order_no
          ? t('订单已创建：{v1}', { v1: order.order_no })
          : t('订单已创建')
      );
      // 越过了线路的限制：后端回 route_notice（固定 73133）说明越过了哪几条，这是提示不是报错
      const notice = (order as any)?.route_notice;
      if (notice?.message) {
        ElMessageBox.alert(notice.message, t('订单已创建'), {
          type: 'warning',
          confirmButtonText: t('知道了')
        }).catch(() => {});
      }
      emit('done', order);
      emit('update:modelValue', false);
    } catch (e: any) {
      KitMessage.error(e?.message || t('创建失败'));
    } finally {
      submitting.value = false;
    }
  };
</script>

<style lang="scss" scoped>
  .aco-unit {
    margin-left: 6px;
    color: var(--el-text-color-secondary);
    font-size: 12px;
  }
  .aco-price {
    color: var(--el-color-danger);
    font-size: 16px;
    font-variant-numeric: tabular-nums;
  }
  .aco-route-opt {
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .aco-route-item {
    height: auto;
    padding-top: 6px;
    padding-bottom: 6px;
    line-height: 1.6;
  }
  .aco-route-why {
    font-size: 12px;
    line-height: 1.4;
    color: var(--el-color-warning);
    white-space: normal;
  }
  .aco-route-why.is-bad {
    color: var(--el-color-danger);
  }
  .aco-route-hint {
    width: 100%;
    font-size: 12px;
    line-height: 1.5;
    color: var(--el-color-warning);
  }
  .aco-price-hint {
    width: 100%;
    font-size: 12px;
    line-height: 1.4;
    color: var(--el-text-color-placeholder);
  }
</style>

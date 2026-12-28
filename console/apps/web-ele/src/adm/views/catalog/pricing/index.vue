<!-- 计价方案管理（管理端，按商品） -->
<template>
  <kit-page
    :flex-table="true"
    :title="$t('商品 #{v1} 的计价方案', { v1: productId })"
  >
    <template #crumb>
      <RouterLink to="/catalog/products">{{ $t('商品管理') }}</RouterLink>
      <span>/</span>
      <b>{{ $t('计价方案') }}</b>
    </template>
    <template #actions>
      <el-button type="success" @click="openEdit()">{{
        $t('新建计价方案')
      }}</el-button>
    </template>
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        :cache-key="'AdminPricing_' + productId"
      >
        <template #status="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">{{
            row.status === 1 ? t('启用') : t('停用')
          }}</el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{
            $t('编辑')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-link type="warning" :underline="false" @click="openItems(row)">{{
            $t('计价项')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm
            :title="$t('确认删除该方案？')"
            @confirm="doDelete(row)"
          >
            <template #reference
              ><el-link type="danger" :underline="false">{{
                $t('删除')
              }}</el-link></template
            >
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 方案编辑 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑方案') : t('新建方案')"
      width="500px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="90px">
        <el-form-item :label="$t('方案名称')" prop="name"
          ><el-input v-model="form.name"
        /></el-form-item>
        <el-form-item :label="$t('计费类型')" prop="billing_type">
          <!-- value 必须是整数：列表接口出参是整数，写字符串会导致回显选不中 -->
          <el-radio-group v-model="form.billing_type">
            <el-radio-button :value="1">{{ $t('预付费') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('后付费') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('一次性') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('计费周期')">
          <el-select
            v-model="form.billing_cycle"
            clearable
            style="width: 160px"
          >
            <el-option :value="1" :label="$t('月付')" />
            <el-option :value="2" :label="$t('季付')" />
            <el-option :value="3" :label="$t('半年付')" />
            <el-option :value="4" :label="$t('年付')" />
            <el-option :value="5" :label="$t('按小时')" />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('标价币种')">
          <el-select v-model="form.currency" style="width: 100%">
            <el-option
              v-for="c in currencies"
              :key="c.code"
              :label="
                t('{v1} {v2}{v3}', {
                  v1: c.code,
                  v2: c.name,
                  v3: c.is_base ? '（本位币）' : ''
                })
              "
              :value="c.code"
            />
          </el-select>
          <kit-text v-if="!isBaseCurrency" type="placeholder" size="xs">
            {{
              $t(
                '以 {cur} 标价，下单时按当时汇率折算成本位币（{base}）入账；该币种没有汇率时下不了单。',
                { cur: form.currency, base: currencyState.base }
              )
            }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('基础价格')" prop="base_price"
          ><el-input-number v-model="form.base_price" :min="0" :precision="2"
        /></el-form-item>
        <el-form-item :label="$t('续费价格')">
          <el-input
            v-model="form.renewal_price"
            :placeholder="$t('留空 = 续费沿用现价')"
            clearable
            style="width: 180px"
          />
          <kit-text type="placeholder" size="xs" style="margin-left: 10px">
            {{ $t('填了则续费按它算，用于「首年优惠价 + 续费恢复原价」') }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('优先级')"
          ><el-input-number v-model="form.priority" :min="0"
        /></el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('启用') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('停用') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 计价项 -->
    <kit-modal
      v-model="itemsVisible"
      :title="'计价项 — ' + (itemPlan?.name || '')"
      width="800px"
    >
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
        :title="
          $t(
            '规格编码从商品规格里选（也可手填），客户选配后才会按此计费：档位型规格（如 2/4/8 核）选「阶梯」给每一档填价；数值型规格选「按量」按数量 × 单价'
          )
        "
      />
      <load-gate-notice
        :failed="itemsGate.failed.value"
        :reason="itemsGate.error.value"
        @retry="loadItems"
      />
      <el-table
        :data="items"
        size="small"
        border
        v-loading="itemsGate.loading.value"
      >
        <template #empty>
          <!-- 没取到时不能写「还没有计价项」：会让人以为没配过，自己加一条再保存，原来的就全没了 -->
          <el-empty
            :image-size="60"
            :description="
              itemsGate.ready.value
                ? $t('还没有计价项，点下方“添加计价项”开始配置')
                : $t('计价项还没取到')
            "
          />
        </template>
        <el-table-column :label="$t('规格编码')" min-width="150"
          ><template #default="{ row }"
            ><el-select
              v-model="row.spec_code"
              size="small"
              filterable
              allow-create
              default-first-option
              style="width: 100%"
              :placeholder="$t('如 cpu')"
              @change="onSpecCodeChange(row)"
            >
              <el-option
                v-for="tpl in specTpls"
                :key="tpl.code"
                :value="tpl.code"
                :label="`${tpl.name}（${tpl.code}）`"
              /> </el-select></template
        ></el-table-column>
        <el-table-column :label="$t('规格名称')" min-width="100"
          ><template #default="{ row }"
            ><el-input v-model="row.spec_value" size="small" /></template
        ></el-table-column>
        <el-table-column :label="$t('计价方式')" width="118"
          ><template #default="{ row }">
            <el-select
              v-model="row.price_type"
              size="small"
              style="width: 100%"
            >
              <el-option value="fixed" :label="$t('固定')" /><el-option
                value="per_unit"
                :label="$t('按量')"
              /><el-option
                value="tiered"
                :label="$t('阶梯')"
              /> </el-select></template
        ></el-table-column>
        <el-table-column :label="$t('单价')" width="118"
          ><template #default="{ row }"
            ><el-input-number
              v-model="row.unit_price"
              :min="0"
              :precision="4"
              size="small"
              controls-position="right"
              style="width: 100%" /></template
        ></el-table-column>
        <el-table-column :label="$t('免费额度')" width="118"
          ><template #default="{ row }"
            ><el-input-number
              v-model="row.free_quota"
              :min="0"
              size="small"
              controls-position="right"
              style="width: 100%" /></template
        ></el-table-column>
        <el-table-column :label="$t('单位')" width="76"
          ><template #default="{ row }"
            ><el-input v-model="row.unit" size="small" /></template
        ></el-table-column>
        <el-table-column :label="$t('操作')" width="110" align="center"
          ><template #default="{ row, $index }">
            <!-- 阶梯只对已保存(有 id)的 tiered 计价项开放 -->
            <el-button
              v-if="row.price_type === 'tiered'"
              link
              type="primary"
              :disabled="!row.id"
              :title="row.id ? '' : '先保存计价项'"
              @click="openTiers(row)"
              >{{ $t('阶梯') }}</el-button
            >
            <el-button link type="danger" @click="items.splice($index, 1)">{{
              $t('删除')
            }}</el-button>
          </template></el-table-column
        >
      </el-table>
      <el-button
        size="small"
        style="margin-top: 8px"
        :disabled="!itemsGate.canSave.value"
        @click="
          items.push({
            spec_code: '',
            spec_value: '',
            price_type: 'per_unit',
            unit_price: 0,
            free_quota: 0,
            unit: '',
            min_quantity: 1,
            setup_fee: 0
          })
        "
        >{{ $t('+ 添加计价项') }}</el-button
      >
      <template #footer>
        <el-button @click="itemsVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="savingItems"
          :disabled="!itemsGate.canSave.value"
          @click="submitItems"
          >{{ $t('保存计价项') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 阶梯定价 -->
    <kit-modal
      v-model="tiersVisible"
      :title="'阶梯定价 — ' + (tierItem?.spec_code || '')"
      width="620px"
    >
      <el-alert
        type="info"
        :closable="false"
        :title="
          tierOptions.length
            ? $t(
                '该规格是档位型：已按每一档生成一行，把该档的价格填在「固定费」即可（单价留 0）'
              )
            : $t('按用量区间取价：[起始, 结束)；结束留空表示无上限')
        "
        style="margin-bottom: 10px"
      />
      <load-gate-notice
        :failed="tiersGate.failed.value"
        :reason="tiersGate.error.value"
        @retry="loadTiers"
      />
      <el-table
        :data="tiers"
        size="small"
        border
        v-loading="tiersGate.loading.value"
      >
        <template #empty>
          <el-empty
            :image-size="60"
            :description="
              tiersGate.ready.value
                ? $t('还没有阶梯，点下方“添加阶梯”开始配置')
                : $t('阶梯还没取到')
            "
          />
        </template>
        <el-table-column
          v-if="tierOptions.length"
          :label="$t('档位')"
          width="110"
        >
          <template #default="{ row }">{{
            tierLabel(row.start_quantity)
          }}</template>
        </el-table-column>
        <!-- 档位型规格的区间就是「本档值 ~ 下一档值」（老财务是子项 id），对得上档位的行只读：
             改了就落不进那一档，客户选它等于白送；要调档位点「按档位重新生成」 -->
        <el-table-column :label="$t('起始数量')" min-width="120"
          ><template #default="{ row }"
            ><el-input-number
              v-model="row.start_quantity"
              :min="0"
              :disabled="!!tierLabel(row.start_quantity)"
              size="small"
              controls-position="right"
              style="width: 100%" /></template
        ></el-table-column>
        <el-table-column :label="$t('结束数量')" min-width="120"
          ><template #default="{ row }"
            ><el-input-number
              v-model="row.end_quantity"
              :min="0"
              :disabled="!!tierLabel(row.start_quantity)"
              size="small"
              controls-position="right"
              style="width: 100%" /></template
        ></el-table-column>
        <el-table-column :label="$t('单价')" width="120"
          ><template #default="{ row }"
            ><el-input-number
              v-model="row.unit_price"
              :min="0"
              :precision="4"
              size="small"
              controls-position="right"
              style="width: 100%" /></template
        ></el-table-column>
        <!-- 固定费可以是负数：跟随上游的必填按量项（带宽、IP 数量）把默认量的价并进了基础价，
             阶梯固定费是「减掉默认量」的差价。设下限 0 会在打开时被夹成 0、保存后多收钱 -->
        <el-table-column :label="$t('固定费')" width="120"
          ><template #default="{ row }"
            ><el-input-number
              v-model="row.flat_price"
              :precision="2"
              size="small"
              controls-position="right"
              style="width: 100%" /></template
        ></el-table-column>
        <el-table-column :label="$t('操作')" width="70" align="center"
          ><template #default="{ $index }"
            ><el-button link type="danger" @click="tiers.splice($index, 1)">{{
              $t('删除')
            }}</el-button></template
          ></el-table-column
        >
      </el-table>
      <el-button
        size="small"
        style="margin-top: 8px"
        :disabled="!tiersGate.canSave.value"
        @click="
          tiers.push({
            start_quantity: 0,
            end_quantity: undefined,
            unit_price: 0,
            flat_price: 0
          })
        "
        >{{ $t('+ 添加阶梯') }}</el-button
      >
      <el-button
        v-if="tierOptions.length"
        size="small"
        style="margin-top: 8px"
        :disabled="!tiersGate.canSave.value"
        @click="fillTiersByOptions"
        >{{ $t('按档位重新生成') }}</el-button
      >
      <template #footer>
        <el-button @click="tiersVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="savingTiers"
          :disabled="!tiersGate.canSave.value"
          @click="submitTiers"
          >{{ $t('保存阶梯') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, currencyState, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { useRoute } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListPricingPlans,
    adminCreatePricingPlan,
    adminUpdatePricingPlan,
    adminDeletePricingPlan,
    adminListPricingItems,
    adminBatchSavePricingItems,
    adminListPricingTiers,
    adminBatchSavePricingTiers,
    adminListSpecTemplates,
    adminListSpecOptions
  } from '@/api/smart/admin-catalog';
  import { listCurrencies, type CurrencyRow } from '@/api/smart/currency';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { confirmEmptyReplace } from '#/utils/confirm-empty';
  import { createLoadGate } from '#/utils/load-gate';
  // 计费类型/周期的中文映射统一走后端 enumgen 生成的表，
  // 页面里再抄一份迟早和后端对不上（hourly 这一档就是这么漏掉的）
  import {
    billingTypeText,
    billingCycleText
  } from '@/api/smart/enums.generated';

  defineOptions({ name: 'AdminPricing' });

  const { t } = useI18n();

  // 只列启用的币种：停用的币种没有汇率保障，标了价也下不了单。
  // 拉不到就退化成只有本位币，不阻断计价方案的编辑。
  const currencies = ref<CurrencyRow[]>([
    {
      code: currencyState.base,
      name: '',
      symbol: currencyState.symbol,
      is_base: true
    } as CurrencyRow
  ]);
  listCurrencies()
    .then((d) => {
      const enabled = d.list.filter((c) => c.enabled);
      if (enabled.length) currencies.value = enabled;
    })
    .catch(() => void 0);

  /** 列表里的价格要带币种，否则 USD 标价的方案看着像人民币 */
  const fmtPlanPrice = (v: any, code?: string) => {
    const cur = code || currencyState.base;
    const c = currencies.value.find((x) => x.code === cur);
    const n = Number(v || 0).toFixed(c?.decimals ?? 2);
    return c?.symbol ? `${c.symbol}${n}` : `${n} ${cur}`;
  };

  const route = useRoute();
  const productId = Number(
    route.params.productId || route.query.productId || 0
  );
  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const editVisible = ref(false);
  const saving = ref(false);

  const form = reactive<any>({
    id: 0,
    name: '',
    billing_type: 1,
    billing_cycle: 1,
    base_price: 0,
    currency: currencyState.base,
    // 字符串而不是数字：空串要能表达「没配续费价」，0 表达不了
    renewal_price: '',
    priority: 0,
    status: 1
  });

  const isBaseCurrency = computed(
    () => (form.currency || currencyState.base) === currencyState.base
  );
  const rules: FormRules = {
    name: [{ required: true, message: t('请输入方案名称'), trigger: 'blur' }],
    billing_type: [
      { required: true, message: t('请选择计费类型'), trigger: 'change' }
    ]
  };

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'name', label: t('方案名称'), minWidth: 140 },
    {
      prop: 'billing_type',
      label: t('计费类型'),
      width: 100,
      align: 'center',
      formatter: (r: any) => billingTypeText(r.billing_type)
    },
    {
      prop: 'billing_cycle',
      label: t('周期'),
      width: 110,
      align: 'center',
      formatter: (r: any) =>
        r.billing_cycle ? billingCycleText(r.billing_cycle) : '-'
    },
    {
      prop: 'base_price',
      label: t('基础价'),
      width: 110,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtPlanPrice(r.base_price, r.currency)
    },
    {
      prop: 'renewal_price',
      label: t('续费价'),
      width: 120,
      align: 'right',
      className: 'num-cell',
      // 空 ≠ 0：空表示「续费沿用现价」，显示 ¥0.00 会被读成免费续费
      formatter: (r: any) =>
        r.renewal_price
          ? `${curSymbol.value}${Number(r.renewal_price).toFixed(2)}`
          : '沿用现价'
    },
    { prop: 'priority', label: t('优先级'), width: 80, align: 'center' },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 80,
      align: 'center'
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 160,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListPricingPlans(productId, { page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openEdit = (row?: any) => {
    if (row)
      Object.assign(form, {
        id: row.id,
        name: row.name,
        billing_type: row.billing_type,
        billing_cycle: row.billing_cycle || '',
        base_price: Number(row.base_price || 0),
        currency: row.currency || currencyState.base,
        renewal_price: row.renewal_price ? String(row.renewal_price) : '',
        priority: row.priority || 0,
        status: row.status
      });
    else
      Object.assign(form, {
        id: 0,
        name: '',
        billing_type: 1,
        billing_cycle: 1,
        base_price: 0,
        currency: currencyState.base,
        renewal_price: '',
        priority: 0,
        status: 1
      });
    editVisible.value = true;
  };
  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      const body: any = {
        name: form.name,
        billing_type: form.billing_type,
        base_price: String(form.base_price),
        currency: form.currency || currencyState.base,
        // 空串 = 清空续费价（后端写 NULL），非空则必须是正数，否则后端报错
        renewal_price: String(form.renewal_price ?? '').trim(),
        priority: form.priority,
        status: form.status
      };
      if (form.billing_cycle) body.billing_cycle = form.billing_cycle;
      const p = form.id
        ? adminUpdatePricingPlan(form.id, body)
        : adminCreatePricingPlan(productId, body);
      p.then(() => {
        KitMessage.success(t('已保存'));
        editVisible.value = false;
        reload();
      })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (saving.value = false));
    });
  };
  const doDelete = (row: any) =>
    adminDeletePricingPlan(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  // 计价项
  const itemsVisible = ref(false);
  const savingItems = ref(false);
  const itemPlan = ref<any>(null);
  const items = ref<any[]>([]);
  /*
   * 保存是整份替换：没交上来的计价项会被删掉，连同挂在上面的阶梯。
   * 所以一定要先取到才让存（闸门）：以前取失败时不报错、按「还没有计价项」打开，一点保存原来的就全没了。
   * 闸门里留着的是取回来的那份，保存时拿它判断「是不是从有到空」。
   */
  const blockedTip = (why: string) =>
    KitMessage.error(why || t('数据没取到，不能保存'));
  const itemsGate = createLoadGate<any[]>({ onBlocked: blockedTip });
  const loadItems = async () => {
    const plan = itemPlan.value;
    if (!plan) return;
    // 先清空：取不到时表格里不能还摆着上一个方案的计价项
    items.value = [];
    const r = await itemsGate.load(async () => {
      const d = await adminListPricingItems(plan.id, { page: 1, limit: 100 });
      return d.list || [];
    });
    if (r.status !== 'ok') return;
    items.value = r.data.map((it: any) => ({
      id: it.id,
      spec_code: it.spec_code,
      // 库里这一列叫 spec_value，接口出参把它命名为 name（写入侧也是按 name 提交的），
      // 照着库名读会让"规格名称"每次打开都是空的
      spec_value: it.name,
      price_type: it.price_type,
      unit_price: Number(it.unit_price || 0),
      free_quota: Number(it.free_quota || 0),
      unit: it.unit || '',
      min_quantity: it.min_quantity || 1,
      setup_fee: Number(it.setup_fee || 0)
    }));
  };
  const openItems = (row: any) => {
    itemPlan.value = row;
    itemsVisible.value = true;
    loadItems();
  };
  // ---------- 商品规格：计价项的规格编码从这里选，档位型规格按档位预填阶梯 ----------
  // 内测客户的商品同步完上游规格后，购买页能选 2～32 核，计价项却一条没有，选 16 核价格不变；
  // 他到这页也不知道编码该填什么、档位价往哪填。编码给下拉，档位型规格打开「阶梯」就是一档一行。
  type SpecTpl = {
    id: number;
    name: string;
    code: string;
    input_type: string;
    unit: string;
    options: { label: string; value: string }[];
  };
  const specTpls = ref<SpecTpl[]>([]);
  const loadSpecTpls = async () => {
    try {
      const d: any = await adminListSpecTemplates(productId);
      const out: SpecTpl[] = [];
      for (const tpl of (d?.list || []) as any[]) {
        let options: { label: string; value: string }[] = [];
        if (tpl.input_type === 'select' || tpl.input_type === 'radio') {
          try {
            const o: any = await adminListSpecOptions(tpl.id);
            options = ((o?.list || []) as any[])
              .filter((x) => Number(x.status ?? 1) !== 2)
              .map((x) => ({ label: x.label, value: String(x.value) }));
          } catch {
            // 选项拉不到只影响档位预填，编码照样能选
          }
        }
        out.push({
          id: tpl.id,
          name: tpl.name,
          code: tpl.code,
          input_type: tpl.input_type,
          unit: tpl.unit || '',
          options
        });
      }
      specTpls.value = out;
    } catch {
      specTpls.value = [];
    }
  };
  if (productId) loadSpecTpls();
  const tplOf = (code: string) => specTpls.value.find((x) => x.code === code);
  /** 档位型规格：下拉且每个选项值都是数字（2/4/8 核），才能按档位单独定价 */
  const numericOptions = (tpl?: SpecTpl) => {
    const opts = tpl?.options || [];
    if (
      !opts.length ||
      opts.some((o) => o.value === '' || isNaN(Number(o.value)))
    ) {
      return [];
    }
    return [...opts].sort((a, b) => Number(a.value) - Number(b.value));
  };
  /** 选了规格编码：带出名称/单位；档位型规格默认按阶梯（每档一个价） */
  const onSpecCodeChange = (row: any) => {
    const tpl = tplOf(row.spec_code);
    if (!tpl) return;
    if (!row.spec_value) row.spec_value = tpl.name;
    if (!row.unit && tpl.unit) row.unit = tpl.unit;
    if (!row.id && numericOptions(tpl).length) row.price_type = 'tiered';
  };

  // 阶梯定价
  const tiersVisible = ref(false);
  const savingTiers = ref(false);
  /** 阶梯也是整份替换，同样先取到才让存 */
  const tiersGate = createLoadGate<any[]>({ onBlocked: blockedTip });
  const tierItem = ref<any>(null);
  const tiers = ref<any[]>([]);
  const tierOptions = computed(() =>
    numericOptions(tplOf(tierItem.value?.spec_code || ''))
  );
  const tierLabel = (start: any) =>
    tierOptions.value.find((o) => Number(o.value) === Number(start))?.label ||
    '';
  /** 按规格档位生成阶梯：区间 [本档, 下一档)，该档价填在「固定费」；已填过的价按档位保留 */
  const fillTiersByOptions = () => {
    const opts = tierOptions.value;
    const old = new Map(tiers.value.map((t) => [Number(t.start_quantity), t]));
    tiers.value = opts.map((o, i) => ({
      start_quantity: Number(o.value),
      end_quantity: i + 1 < opts.length ? Number(opts[i + 1].value) : undefined,
      unit_price: Number(old.get(Number(o.value))?.unit_price ?? 0),
      flat_price: Number(old.get(Number(o.value))?.flat_price ?? 0)
    }));
  };
  const loadTiers = async () => {
    const item = tierItem.value;
    if (!item) return;
    tiers.value = [];
    const r = await tiersGate.load(async () => {
      const d = await adminListPricingTiers(item.id);
      return d.list || [];
    });
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载阶梯失败'));
      return;
    }
    if (r.status !== 'ok') return;
    tiers.value = r.data.map((t: any) => ({
      start_quantity: Number(t.start_quantity || 0),
      end_quantity:
        t.end_quantity === '' || t.end_quantity == null
          ? undefined
          : Number(t.end_quantity),
      unit_price: Number(t.unit_price || 0),
      flat_price: Number(t.flat_price || 0)
    }));
    // 档位型规格第一次打开：直接一档一行，运营只管填价
    if (!tiers.value.length && tierOptions.value.length) fillTiersByOptions();
  };
  const openTiers = (row: any) => {
    tierItem.value = row;
    tiersVisible.value = true;
    loadTiers();
  };
  const submitTiers = async () => {
    if (!tiersGate.assertReady()) return;
    const payload = tiers.value.map((t, i) => ({
      start_quantity: String(t.start_quantity ?? 0),
      ...(t.end_quantity != null
        ? { end_quantity: String(t.end_quantity) }
        : {}),
      unit_price: String(t.unit_price ?? 0),
      flat_price: String(t.flat_price ?? 0),
      sort_order: i
    }));
    // 取回来有、现在一档都不剩：是真要清空还是手滑，先问一次；确认了才带清空标记
    const loaded = tiersGate.data.value?.length ?? 0;
    const sure = await confirmEmptyReplace(
      loaded,
      payload.length,
      t(
        '这次保存会把这一项现有的 {v1} 档阶梯全部删掉，之后这一项不再按阶梯计价。确定要清空吗？',
        { v1: loaded }
      )
    );
    if (sure === null) return;
    savingTiers.value = true;
    adminBatchSavePricingTiers(tierItem.value.id, payload, sure)
      .then(() => {
        KitMessage.success(t('已保存阶梯'));
        tiersVisible.value = false;
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (savingTiers.value = false));
  };

  const submitItems = async () => {
    if (!itemsGate.assertReady()) return;
    const payload = items.value.map((it) => ({
      ...it,
      unit_price: String(it.unit_price),
      free_quota: String(it.free_quota),
      setup_fee: String(it.setup_fee)
    }));
    // 取回来有、现在一条都不剩：是真要清空还是手滑，先问一次；确认了才带清空标记
    const loaded = itemsGate.data.value?.length ?? 0;
    const sure = await confirmEmptyReplace(
      loaded,
      payload.length,
      t(
        '这次保存会把方案「{v2}」现有的 {v1} 条计价项全部删掉，挂在上面的阶梯价也一起删。确定要清空吗？',
        { v1: loaded, v2: itemPlan.value?.name || '' }
      )
    );
    if (sure === null) return;
    savingItems.value = true;
    adminBatchSavePricingItems(itemPlan.value.id, payload, sure)
      .then(() => {
        KitMessage.success(t('已保存计价项'));
        itemsVisible.value = false;
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (savingItems.value = false));
  };
</script>

<style lang="scss" scoped>
  .pricing-title {
    font-weight: 600;
    color: var(--el-text-color-primary);
  }
</style>

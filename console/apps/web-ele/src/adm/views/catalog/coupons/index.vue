<!-- 优惠券管理（管理端：模板 + 已发券） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <el-tabs v-model="tab" @tab-change="reload">
        <el-tab-pane :label="$t('优惠券模板')" name="tpl" />
        <el-tab-pane :label="$t('已发券')" name="coupon" />
      </el-tabs>
      <kit-pro-table
        v-if="tab === 'tpl'"
        ref="tplRef"
        row-key="id"
        :columns="tplColumns"
        :datasource="tplDatasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminCouponTpl"
      >
        <template #toolbar
          ><el-button type="success" @click="openEdit()">{{
            $t('新建模板')
          }}</el-button></template
        >
        <template #type="{ row }">
          <el-tag size="small" effect="plain">{{
            COUPON_TYPE[row.coupon_type || row.type] ||
            row.coupon_type ||
            row.type
          }}</el-tag>
        </template>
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
          <el-link
            type="primary"
            :underline="false"
            @click="openGenerate(row)"
            >{{ $t('发券') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-link type="warning" :underline="false" @click="openIssue(row)">{{
            $t('定向发放')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm
            :title="$t('确认删除该模板？')"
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
      <kit-pro-table
        v-else
        ref="couponRef"
        row-key="id"
        :columns="couponColumns"
        :datasource="couponDatasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminCoupons"
      >
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(COUPON_ST[row.status]?.type as any) || 'info'"
            >{{ COUPON_ST[row.status]?.text || row.status }}</el-tag
          >
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 模板编辑 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑模板') : t('新建模板')"
      width="560px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px">
        <el-form-item :label="$t('名称')" prop="name"
          ><el-input v-model="form.name"
        /></el-form-item>
        <el-form-item :label="$t('编码')" prop="code"
          ><el-input v-model="form.code" :disabled="!!form.id"
        /></el-form-item>
        <el-form-item :label="$t('类型')" prop="coupon_type">
          <el-select v-model="form.coupon_type" style="width: 100%">
            <el-option
              v-for="(v, k) in COUPON_TYPE"
              :key="k"
              :label="v"
              :value="k"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('优惠值')" prop="discount_value">
          <el-input-number
            v-model="form.discount_value"
            :min="0"
            :precision="2"
          />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('满减/充值填金额；折扣填减免百分比，如 10 = 减 10%（九折）')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('最低订单金额')"
          ><el-input-number
            v-model="form.min_order_amount"
            :min="0"
            :precision="2"
        /></el-form-item>
        <!-- 百分比折扣不封顶时，大额订单的抵扣会按比例放大成超预期损失 -->
        <el-form-item
          v-if="form.coupon_type === 'discount_rate'"
          :label="$t('最大抵扣金额')"
          prop="max_discount_amount"
          required
        >
          <el-input-number
            v-model="form.max_discount_amount"
            :min="0.01"
            :precision="2"
          />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('折扣是按比例放大的，封顶是填错时的最后一道闸')
          }}</kit-text>
        </el-form-item>
        <!-- 域名行、企业邮箱行默认不享受优惠券，这里勾了才适用 -->
        <el-form-item
          v-if="lineInstalled('domain') || lineInstalled('mail')"
          :label="$t('适用范围')"
        >
          <el-checkbox v-if="lineInstalled('domain')" v-model="form.ext_domain">{{
            $t('域名')
          }}</el-checkbox>
          <el-checkbox v-if="lineInstalled('mail')" v-model="form.ext_mail">{{
            $t('企业邮箱')
          }}</el-checkbox>
          <el-checkbox
            v-model="form.ext_only"
            :disabled="!form.ext_domain && !form.ext_mail"
            >{{ $t('只用于勾选的业务，商品不参与') }}</el-checkbox
          >
          <kit-text type="placeholder" size="xs" style="width: 100%">{{
            $t('没勾的业务不参与抵扣；都不勾时，这张券只抵扣商品')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('描述')"
          ><el-input
            v-model="form.description"
            type="textarea"
            :rows="2"
            maxlength="200"
            show-word-limit
        /></el-form-item>
        <el-form-item :label="$t('有效期类型')" prop="validity_type">
          <el-radio-group v-model="form.validity_type">
            <el-radio-button :value="1">{{ $t('固定区间') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('领取后N天') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="form.validity_type === 2" :label="$t('有效天数')"
          ><el-input-number v-model="form.validity_days" :min="1"
        /></el-form-item>
        <el-form-item v-else :label="$t('有效区间')">
          <el-date-picker
            v-model="validRange"
            type="daterange"
            value-format="YYYY-MM-DD HH:mm:ss"
          />
        </el-form-item>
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

    <!-- 定向发放弹窗 -->
    <kit-modal v-model="issueVisible" :title="$t('定向发放')" width="440px">
      <el-form label-width="100px">
        <el-form-item :label="$t('用户 ID')">
          <el-input
            v-model="issueUserIds"
            :placeholder="$t('多个用逗号分隔，如 1,2,3')"
          />
        </el-form-item>
        <el-form-item :label="$t('每人张数')">
          <el-input-number v-model="issueCount" :min="1" :max="20" />
        </el-form-item>
      </el-form>
      <el-alert
        type="info"
        :closable="false"
        :title="$t('按用户所属租户入券包，用户端「我的优惠券」可见')"
      />
      <template #footer>
        <el-button @click="issueVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="issuing" @click="submitIssue">{{
          $t('发放')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 批量生成券码（不指定用户，生成后由客户自行兑换） -->
    <kit-modal v-model="genVisible" :title="$t('批量发券')" width="400px">
      <el-form label-width="90px">
        <el-form-item :label="$t('生成数量')"
          ><el-input-number v-model="genCount" :min="1" :max="10000"
        /></el-form-item>
        <el-form-item :label="$t('券码前缀')"
          ><el-input
            v-model="genPrefix"
            :placeholder="$t('选填')"
            style="width: 180px"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="genVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="generating"
          @click="submitGenerate"
          >{{ $t('生成') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListCouponTemplates,
    adminCreateCouponTemplate,
    adminUpdateCouponTemplate,
    adminDeleteCouponTemplate,
    adminGenerateCoupon,
    adminIssueCoupon,
    adminListCoupons,
    COUPON_TYPE
  } from '@/api/smart/admin-catalog';
  import { fmtTime } from '@/api/smart/finance';
  import { lineInstalled } from '#/console/lines';

  defineOptions({ name: 'AdminCoupons' });

  const { t } = useI18n();

  const tab = ref('tpl');
  const tplRef = ref<any>(null);
  const couponRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const editVisible = ref(false);
  const saving = ref(false);
  const genVisible = ref(false);
  const generating = ref(false);
  const genCount = ref(10);
  const genPrefix = ref('');
  const genTplId = ref(0);
  const validRange = ref<string[]>([]);

  const COUPON_ST: Record<number, { text: string; type: string }> = {
    1: { text: '可用', type: 'success' },
    2: { text: '已使用', type: 'info' },
    3: { text: '已过期', type: 'warning' },
    4: { text: '已作废', type: 'danger' }
  };

  const form = reactive<any>({
    id: 0,
    name: '',
    code: '',
    coupon_type: 'discount_amount',
    discount_value: 10,
    min_order_amount: 0,
    max_discount_amount: undefined,
    description: '',
    validity_type: 2,
    validity_days: 30,
    status: 1,
    // 适用范围：域名、企业邮箱（存在模板的 extra.ext_scopes / ext_only 里）
    ext_domain: false,
    ext_mail: false,
    ext_only: false,
    extra: {}
  });
  const rules: FormRules = {
    name: [{ required: true, message: t('请输入名称'), trigger: 'blur' }],
    code: [{ required: true, message: t('请输入编码'), trigger: 'blur' }],
    coupon_type: [
      { required: true, message: t('请选择类型'), trigger: 'change' }
    ],
    // 折扣券必须封顶：抵扣按订单金额比例放大，填错一个数就可能在大额订单上击穿。
    // 只对 discount_rate 生效，满减/充值券本身就是固定额度，不需要。
    max_discount_amount: [
      {
        validator: (_r: any, v: any, cb: (e?: Error) => void) => {
          if (form.coupon_type !== 'discount_rate') return cb();
          if (v === undefined || v === null || v === '' || Number(v) <= 0) {
            return cb(new Error('折扣券必须设置最大抵扣金额'));
          }
          cb();
        },
        trigger: 'blur'
      }
    ]
  };

  // 同一个 discount_value 字段在不同券型下含义不同，列表里必须带单位才读得懂
  const fmtCouponValue = (r: any) => {
    const v = Number(r.discount_value ?? r.value ?? 0);
    const type = r.coupon_type || r.type;
    if (type === 'discount_rate') {
      // 只写 "10 %" 分不清是"减10%"还是"打1折"，把两种说法都给出来
      const off = Number(v);
      const zhe = Number.isFinite(off) ? (100 - off) / 10 : NaN;
      return Number.isFinite(zhe)
        ? t('减 {v1}%（{v2} 折）', { v1: v, v2: Number(zhe.toFixed(2)) })
        : t('减 {v1}%', { v1: v });
    }
    if (type === 'free_trial') return `${v}`;
    return `${curSymbol.value}${v.toFixed(2)}`;
  };

  const tplColumns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'name', label: t('名称'), minWidth: 150 },
    {
      columnKey: 'type',
      label: t('类型'),
      slot: 'type',
      width: 80,
      align: 'center'
    },
    {
      prop: 'discount_value',
      label: t('优惠值'),
      width: 110,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtCouponValue(r)
    },
    {
      prop: 'min_order_amount',
      label: t('使用门槛'),
      width: 110,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) =>
        Number(r.min_order_amount) > 0
          ? t('满 {cur}{v1}', {
              cur: curSymbol.value,
              v1: Number(r.min_order_amount).toFixed(2)
            })
          : '无门槛'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 80,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 编辑 / 发券 / 定向发放 / 删除 四个动作排一行（简洁皮肤的格子左右留白比经典版多 2px，200 会把「删除」挤到第二行）
      width: 232,
      align: 'center',
      slot: 'action'
    }
  ]);
  const couponColumns = computed<Columns>(() => [
    {
      prop: 'coupon_code',
      label: t('券码'),
      minWidth: 160,
      className: 'num-cell',
      formatter: (r: any) => r.coupon_code || r.code || '-'
    },
    {
      prop: 'template_id',
      label: t('所属模板'),
      width: 100,
      align: 'center',
      formatter: (r: any) => (r.template_id ? `#${r.template_id}` : '-')
    },
    {
      prop: 'tenant_id',
      label: t('归属客户'),
      width: 100,
      align: 'center',
      formatter: (r: any) => (r.tenant_id ? `#${r.tenant_id}` : '未领取')
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('发放时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    }
  ]);

  const tplDatasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListCouponTemplates({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const couponDatasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListCoupons({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => {
    tplRef.value?.reload?.({ page: 1 });
    couponRef.value?.reload?.({ page: 1 });
  };

  const openEdit = (row?: any) => {
    if (row)
      Object.assign(form, {
        id: row.id,
        name: row.name,
        code: row.code,
        coupon_type: row.coupon_type || row.type,
        discount_value: Number(row.discount_value ?? row.value ?? 0),
        min_order_amount: Number(row.min_order_amount ?? 0),
        max_discount_amount: row.max_discount_amount
          ? Number(row.max_discount_amount)
          : undefined,
        description: row.description ?? '',
        validity_type: row.validity_type || 2,
        validity_days: row.validity_days || 30,
        status: row.status,
        ext_domain: (row.extra?.ext_scopes ?? []).includes('domain'),
        ext_mail: (row.extra?.ext_scopes ?? []).includes('mail'),
        ext_only: row.extra?.ext_only === true,
        extra: row.extra ?? {}
      });
    else
      Object.assign(form, {
        id: 0,
        name: '',
        code: '',
        coupon_type: 'discount_amount',
        discount_value: 10,
        min_order_amount: 0,
        max_discount_amount: undefined,
        description: '',
        validity_type: 2,
        validity_days: 30,
        status: 1,
        ext_domain: false,
        ext_mail: false,
        ext_only: false,
        extra: {}
      });
    // 编辑固定区间的模板时回填原区间，否则保存会因为"选了固定区间却没给区间"被后端拒绝
    validRange.value =
      row?.valid_start && row?.valid_end
        ? [row.valid_start, row.valid_end]
        : [];
    editVisible.value = true;
    // 上一次保存失败留下的红字会跟着弹窗一起回来，重开时清掉
    formRef.value?.clearValidate?.();
  };
  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      // 后端要求固定区间必须带区间：不拦在这里的话，用户看到的是一句笼统的"配置不合法"
      if (form.validity_type === 1 && validRange.value?.length !== 2) {
        KitMessage.warning(t('请选择有效区间'));
        return;
      }
      saving.value = true;
      const body: any = {
        name: form.name,
        code: form.code,
        coupon_type: form.coupon_type,
        discount_value: form.discount_value,
        min_order_amount: form.min_order_amount,
        description: form.description,
        validity_type: form.validity_type,
        status: form.status
      };
      // 适用范围：后端收到 extra 是整个覆盖，所以带上原来的；
      // 只动这里管得着的业务（装了哪个模块就管哪个），别的业务勾过的不动。
      // 域名、企业邮箱两个模块都没有时这一项不显示，也不提交 extra，后端保持原样
      const managed = ['domain', 'mail'].filter((k) => lineInstalled(k));
      if (managed.length > 0) {
        const scopes = (form.extra?.ext_scopes ?? []).filter(
          (s: string) => !managed.includes(s)
        );
        if (form.ext_domain && managed.includes('domain')) scopes.push('domain');
        if (form.ext_mail && managed.includes('mail')) scopes.push('mail');
        body.extra = {
          ...form.extra,
          ext_scopes: scopes,
          ext_only: scopes.length > 0 && form.ext_only
        };
      }
      // 封顶只对折扣券有意义，其它类型不提交，免得在 extra 里留一个永远不生效的值。
      // 折扣券即使清空也要显式提交空串：不提交等于"不改"，运营就再也删不掉已设的封顶
      if (form.coupon_type === 'discount_rate')
        body.max_discount_amount = form.max_discount_amount ?? '';
      if (form.validity_type === 2) body.validity_days = form.validity_days;
      else if (validRange.value?.length === 2) {
        body.valid_start = validRange.value[0];
        body.valid_end = validRange.value[1];
      }
      const p = form.id
        ? adminUpdateCouponTemplate(form.id, body)
        : adminCreateCouponTemplate(body);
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
    adminDeleteCouponTemplate(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  // 定向发放
  const issueVisible = ref(false);
  const issuing = ref(false);
  const issueTplId = ref(0);
  const issueUserIds = ref('');
  const issueCount = ref(1);
  const openIssue = (row: any) => {
    issueTplId.value = row.id;
    issueUserIds.value = '';
    issueCount.value = 1;
    issueVisible.value = true;
  };
  const submitIssue = () => {
    const ids = issueUserIds.value
      .split(/[,，\s]+/)
      .map((v) => Number(v))
      .filter((n) => n > 0);
    if (!ids.length) {
      KitMessage.warning(t('请输入有效的用户 ID'));
      return;
    }
    issuing.value = true;
    adminIssueCoupon(issueTplId.value, ids, issueCount.value)
      .then(() => {
        issueVisible.value = false;
        KitMessage.success(t('已发放'));
      })
      .catch((e: Error) => KitMessage.error(e.message || t('发放失败')))
      .finally(() => (issuing.value = false));
  };

  const openGenerate = (row: any) => {
    genTplId.value = row.id;
    genCount.value = 10;
    genPrefix.value = '';
    genVisible.value = true;
  };
  const submitGenerate = () => {
    generating.value = true;
    adminGenerateCoupon(
      genTplId.value,
      genCount.value,
      genPrefix.value || undefined
    )
      .then(() => {
        KitMessage.success(t('发券成功'));
        genVisible.value = false;
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (generating.value = false));
  };
</script>

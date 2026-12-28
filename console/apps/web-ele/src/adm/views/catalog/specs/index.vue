<!-- 规格模板管理（管理端，按商品）：驱动用户端购买/升降配表单 -->
<template>
  <kit-page
    :flex-table="true"
    :title="$t('商品 #{v1} 的规格模板', { v1: productId })"
  >
    <template #crumb>
      <RouterLink to="/catalog/products">{{ $t('商品管理') }}</RouterLink>
      <span>/</span>
      <b>{{ $t('规格模板') }}</b>
    </template>
    <template #actions>
      <!-- 组合规则：「CPU 为 4核 时内存只能选 4GB、8GB」，引用的都是这里的规格，放在一页切换 -->
      <el-radio-group v-model="tab">
        <el-radio-button value="specs">{{ $t('规格') }}</el-radio-button>
        <el-radio-button value="rules">{{ $t('组合规则') }}</el-radio-button>
      </el-radio-group>
      <el-button type="success" v-if="tab === 'specs'" @click="openEdit()">{{
        $t('新建规格')
      }}</el-button>
    </template>
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <spec-rules-panel v-if="tab === 'rules'" :product-id="productId" />
      <kit-pro-table
        v-show="tab === 'specs'"
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        :cache-key="'AdminSpecs_' + productId"
      >
        <template #toolbar>
          <kit-text type="secondary" size="sm" style="line-height: 32px">
            {{ $t('规格编码需与计价项的规格编码一致，否则该规格不参与计价') }}
          </kit-text>
        </template>
        <template #inputType="{ row }">
          <el-tag size="small" effect="plain">{{
            INPUT_TYPE[row.input_type]
              ? t(INPUT_TYPE[row.input_type])
              : row.input_type
          }}</el-tag>
        </template>
        <template #range="{ row }">
          <span v-if="row.min_value || row.max_value">
            {{ fmtNum(row.min_value) || '0' }} ~
            {{ fmtNum(row.max_value) || '∞' }}
            <span
              v-if="row.step && Number(row.step) !== 1"
              style="color: var(--el-text-color-placeholder)"
              >{{ $t('步长') }} {{ fmtNum(row.step) }}</span
            >
          </span>
          <!-- 下拉型的取值就是它的选项：直接列出来，不用逐行点「选项」才知道有没有值 -->
          <el-tooltip
            v-else-if="row.options?.length"
            :content="optionsText(row, true)"
            placement="top"
            :show-after="300"
            :popper-style="{ maxWidth: '420px' }"
          >
            <span class="spec-range-opts">{{ optionsText(row) }}</span>
          </el-tooltip>
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">
            {{ row.status === 1 ? t('启用') : t('禁用') }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{
            $t('编辑')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-link
            type="warning"
            :underline="false"
            :disabled="row.input_type !== 'select'"
            @click="openOptions(row)"
          >
            {{ $t('选项') }}
          </el-link>
          <el-divider direction="vertical" />
          <el-popconfirm
            :title="$t('确认删除该规格模板？')"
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

    <!-- 规格编辑 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑规格') : t('新建规格')"
      width="520px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="90px">
        <el-form-item :label="$t('规格名称')" prop="name"
          ><el-input v-model="form.name" :placeholder="$t('如 CPU')"
        /></el-form-item>
        <el-form-item :label="$t('规格编码')" prop="code">
          <el-input
            v-model="form.code"
            :placeholder="$t('如 cpu（与计价项编码一致）')"
            :disabled="!!form.id"
          />
        </el-form-item>
        <el-form-item :label="$t('输入类型')" prop="input_type">
          <el-radio-group v-model="form.input_type">
            <el-radio-button value="input">{{
              $t('数值输入')
            }}</el-radio-button>
            <el-radio-button value="slider">{{ $t('滑块') }}</el-radio-button>
            <el-radio-button value="select">{{
              $t('下拉选项')
            }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('单位')"
          ><el-input
            v-model="form.unit"
            :placeholder="$t('如 核 / GB')"
            style="width: 140px"
        /></el-form-item>
        <template v-if="form.input_type !== 'select'">
          <el-form-item :label="$t('取值范围')">
            <el-input-number
              v-model="form.min_value"
              :min="0"
              controls-position="right"
              style="width: 120px"
            />
            <span style="margin: 0 8px">~</span>
            <el-input-number
              v-model="form.max_value"
              :min="0"
              controls-position="right"
              style="width: 120px"
            />
          </el-form-item>
          <el-form-item :label="$t('步长')">
            <el-input-number
              v-model="form.step"
              :min="0"
              controls-position="right"
              style="width: 120px"
            />
          </el-form-item>
        </template>
        <el-form-item :label="$t('默认值')"
          ><el-input v-model="form.default_value" style="width: 140px"
        /></el-form-item>
        <el-form-item :label="$t('排序')"
          ><el-input-number v-model="form.sort_order" :min="0"
        /></el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('启用') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('禁用') }}</el-radio-button>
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

    <!-- 选项编辑（select 类型） -->
    <kit-modal
      v-model="optionsVisible"
      :title="'规格选项 — ' + (optionTpl?.name || '')"
      width="640px"
    >
      <load-gate-notice
        :failed="optionsGate.failed.value"
        :reason="optionsGate.error.value"
        @retry="loadOptions"
      />
      <el-table
        :data="options"
        size="small"
        border
        v-loading="optionsGate.loading.value"
      >
        <template #empty>
          <!-- 没取到时不能写「还没有选项」：会让人以为没配过 -->
          <el-empty
            :image-size="60"
            :description="
              optionsGate.ready.value
                ? $t('还没有选项，点下方“添加选项”开始配置')
                : $t('选项还没取到')
            "
          />
        </template>
        <el-table-column :label="$t('显示名称')" min-width="130"
          ><template #default="{ row }"
            ><el-input
              v-model="row.label"
              size="small"
              :placeholder="$t('客户看到的名称')" /></template
        ></el-table-column>
        <el-table-column :label="$t('选项值')" min-width="110"
          ><template #default="{ row }"
            ><el-input
              v-model="row.value"
              size="small"
              :placeholder="$t('提交给计价的值')" /></template
        ></el-table-column>
        <el-table-column :label="$t('价格系数')" width="110"
          ><template #default="{ row }"
            ><el-input
              v-model="row.price_factor"
              size="small"
              :placeholder="$t('选填')" /></template
        ></el-table-column>
        <!-- 停用的选项（包括从老系统迁来的隐藏项）在这里看得到、也能再停回去 -->
        <el-table-column :label="$t('启用')" width="70" align="center"
          ><template #default="{ row }"
            ><el-switch
              size="small"
              :model-value="optionOn(row)"
              @update:model-value="(v) => setOptionOn(row, !!v)" /></template
        ></el-table-column>
        <el-table-column :label="$t('操作')" width="70" align="center"
          ><template #default="{ $index }"
            ><el-button link type="danger" @click="options.splice($index, 1)">{{
              $t('删除')
            }}</el-button></template
          ></el-table-column
        >
      </el-table>
      <el-button
        size="small"
        style="margin-top: 8px"
        :disabled="!optionsGate.canSave.value"
        @click="
          options.push({ label: '', value: '', price_factor: '', status: 1 })
        "
        >{{ $t('+ 添加选项') }}</el-button
      >
      <div class="option-hint">
        {{
          $t('停用的选项在购买页不显示，客户选不了；需要时可以随时再启用。')
        }}
      </div>
      <template #footer>
        <el-button @click="optionsVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="savingOptions"
          :disabled="!optionsGate.canSave.value"
          @click="submitOptions"
          >{{ $t('保存选项') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { useRoute } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import SpecRulesPanel from './components/spec-rules-panel.vue';
  import {
    adminListSpecTemplates,
    adminCreateSpecTemplate,
    adminUpdateSpecTemplate,
    adminDeleteSpecTemplate,
    adminListSpecOptions,
    adminBatchSaveSpecOptions
  } from '@/api/smart/admin-catalog';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { confirmEmptyReplace } from '#/utils/confirm-empty';
  import { createLoadGate } from '#/utils/load-gate';

  defineOptions({ name: 'AdminSpecs' });

  const { t } = useI18n();

  const route = useRoute();
  const productId = Number(
    route.params.productId || route.query.productId || 0
  );
  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  /** 规格 / 组合规则 两个页签；?tab=rules 直达组合规则 */
  const tab = ref(route.query.tab === 'rules' ? 'rules' : 'specs');

  /** 「12.00」→「12」：库里 numeric(12,2) 原样显示太啰嗦 */
  const fmtNum = (v: any) =>
    v == null || v === '' ? '' : String(Number(v)).replace(/^NaN$/, String(v));

  /** 下拉型的取值摘要：启用的选项按顺序列出（简短版只列前 4 个），停用的只报个数 */
  const optionsText = (row: any, full = false) => {
    const opts: any[] = row.options || [];
    const on = opts.filter((o) => Number(o.status) === 1);
    const labels = on.map((o) => o.label || o.value);
    let text =
      full || labels.length <= 4
        ? labels.join('、')
        : labels.slice(0, 4).join('、') +
          ' ' +
          t('等 {n} 项', { n: labels.length });
    const off = opts.length - on.length;
    if (off > 0) text += (text ? ' ' : '') + t('（{n} 项停用）', { n: off });
    return text;
  };

  // number 是从上游同步来的数值规格（魔方云区间型的系统盘 / 数据盘等）。
  // 不在表里的类型以前直接 t(undefined)，vue-i18n 抛 Invalid arguments，整列渲染报错。
  const INPUT_TYPE: Record<string, string> = {
    input: '数值',
    number: '数值',
    slider: '滑块',
    select: '下拉'
  };

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'name', label: t('规格名称'), minWidth: 110 },
    { prop: 'code', label: t('编码'), minWidth: 110 },
    {
      columnKey: 'inputType',
      label: t('类型'),
      slot: 'inputType',
      width: 80,
      align: 'center'
    },
    {
      prop: 'unit',
      label: t('单位'),
      width: 70,
      align: 'center',
      formatter: (r: any) => r.unit || '-'
    },
    { columnKey: 'range', label: t('取值范围'), slot: 'range', minWidth: 220 },
    {
      prop: 'when',
      label: t('显示条件'),
      minWidth: 120,
      formatter: (r: any) => {
        const w = r.when ?? r.depends_on;
        if (!w || typeof w !== 'object') return '-';
        return Object.keys(w)
          .map((k) => `${k} = ${w[k]}`)
          .join(', ');
      }
    },
    {
      prop: 'default_value',
      label: t('默认值'),
      width: 80,
      align: 'center',
      formatter: (r: any) => r.default_value || '-'
    },
    { prop: 'sort_order', label: t('排序'), width: 70, align: 'center' },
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

  const datasource: DatasourceFunction = async () => {
    try {
      return await adminListSpecTemplates(productId);
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  // ==================== 编辑 ====================
  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive<any>({
    id: 0,
    name: '',
    code: '',
    input_type: 'input',
    unit: '',
    min_value: undefined,
    max_value: undefined,
    step: undefined,
    default_value: '',
    sort_order: 0,
    status: 1
  });
  const rules: FormRules = {
    name: [{ required: true, message: t('请输入规格名称'), trigger: 'blur' }],
    code: [{ required: true, message: t('请输入规格编码'), trigger: 'blur' }],
    input_type: [
      { required: true, message: t('请选择输入类型'), trigger: 'change' }
    ]
  };

  const openEdit = (row?: any) => {
    if (row) {
      Object.assign(form, {
        id: row.id,
        name: row.name,
        code: row.code,
        input_type: row.input_type,
        unit: row.unit || '',
        min_value: row.min_value ? Number(row.min_value) : undefined,
        max_value: row.max_value ? Number(row.max_value) : undefined,
        step: row.step ? Number(row.step) : undefined,
        default_value: row.default_value || '',
        sort_order: row.sort_order || 0,
        status: row.status
      });
    } else {
      Object.assign(form, {
        id: 0,
        name: '',
        code: '',
        input_type: 'input',
        unit: '',
        min_value: 1,
        max_value: undefined,
        step: 1,
        default_value: '',
        sort_order: 0,
        status: 1
      });
    }
    editVisible.value = true;
  };

  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      const body: any = {
        name: form.name,
        code: form.code,
        input_type: form.input_type,
        unit: form.unit || undefined,
        default_value: form.default_value || undefined,
        sort_order: form.sort_order,
        status: form.status
      };
      if (form.input_type !== 'select') {
        if (form.min_value != null) body.min_value = String(form.min_value);
        if (form.max_value != null) body.max_value = String(form.max_value);
        if (form.step != null) body.step = String(form.step);
      }
      const p = form.id
        ? adminUpdateSpecTemplate(form.id, body)
        : adminCreateSpecTemplate(productId, body);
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
    adminDeleteSpecTemplate(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  // ==================== 选项（select 类型） ====================
  const optionsVisible = ref(false);
  const savingOptions = ref(false);
  const optionTpl = ref<any>(null);
  const options = ref<any[]>([]);
  /*
   * 保存是整份替换：没交上来的选项会被删掉。所以一定要先取到才让存（闸门），
   * 取不到时表格是空的，照样让存就把这项规格的选项全删了。
   */
  const optionsGate = createLoadGate<any[]>({
    onBlocked: (why) => KitMessage.error(why || t('数据没取到，不能保存'))
  });

  /*
   * 选项的状态：1 启用；0 和 2 都是停用（0 是从老系统迁来的隐藏项，2 是在这一页停用的）。
   * 读回来是几就留着几，不动它就原样交回去；在这里新停用的存成 2，和规格本身的停用一致。
   */
  const optionOn = (row: any) => Number(row.status ?? 1) === 1;
  const setOptionOn = (row: any, on: boolean) => {
    row.status = on ? 1 : 2;
  };

  const loadOptions = async () => {
    const tpl = optionTpl.value;
    if (!tpl) return;
    // 先清空：取不到时表格里不能还摆着上一项规格的选项
    options.value = [];
    const r = await optionsGate.load(async () => {
      const d = await adminListSpecOptions(tpl.id);
      return d.list || [];
    });
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载选项失败'));
      return;
    }
    if (r.status !== 'ok') return;
    options.value = r.data.map((o: any) => ({
      // 编号要留着：改了取值后端才认得出是原来那一项（认不出会当成新加的，默认启用）
      id: o.id,
      label: o.label,
      value: o.value,
      price_factor: o.price_factor || '',
      status: Number(o.status ?? 1)
    }));
  };
  const openOptions = (row: any) => {
    optionTpl.value = row;
    optionsVisible.value = true;
    loadOptions();
  };

  const submitOptions = async () => {
    if (!optionsGate.assertReady()) return;
    const payload = options.value
      .filter((o) => o.label && o.value)
      .map((o, i) => ({
        ...(o.id ? { id: o.id } : {}),
        label: o.label,
        value: o.value,
        ...(o.price_factor ? { price_factor: String(o.price_factor) } : {}),
        sort_order: i,
        status: Number(o.status ?? 1)
      }));
    // 取回来有、现在一项都不剩：是真要清空还是手滑，先问一次；确认了才带清空标记
    const loaded = optionsGate.data.value?.length ?? 0;
    const sure = await confirmEmptyReplace(
      loaded,
      payload.length,
      t(
        '这次保存会把「{v2}」现有的 {v1} 个选项全部删掉，购买页上这一项就没得选了。确定要清空吗？',
        { v1: loaded, v2: optionTpl.value?.name || '' }
      )
    );
    if (sure === null) return;
    savingOptions.value = true;
    adminBatchSaveSpecOptions(optionTpl.value.id, payload, sure)
      .then(() => {
        KitMessage.success(t('已保存选项'));
        optionsVisible.value = false;
        reload(); // 「取值范围」列显示的就是选项
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (savingOptions.value = false));
  };
</script>

<style lang="scss" scoped>
  // 选项弹窗里「启用」开关的说明
  .option-hint {
    margin-top: 8px;
    font-size: 12px;
    line-height: 1.6;
    color: var(--el-text-color-secondary);
  }

  // 「组合规则」面板和规格表格放在同一张卡里；卡片对表格是贴边的，面板自己留白
  .srp {
    padding: 16px;
  }
  .spec-title {
    font-weight: 600;
    color: var(--el-text-color-primary);
  }
  .spec-range-opts {
    display: inline-block;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
</style>

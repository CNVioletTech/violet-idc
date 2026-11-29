<!--
  规格组合规则（后台「组合规则」，魔方云叫「高级规则」）：
  当条件全部满足时，限制某些规格只能 / 不能选哪些值，例：当 CPU 为 4核 时，内存 只能选 4GB、8GB。
  购买页与代客下单按规则隐藏不可选的档位、自动切档，下单与升降配时后端再校验一遍。
  从上游同步来的规则只读（每次同步整批覆盖）；想更严格就另加手配规则，规则之间取交集。
-->
<template>
  <div v-loading="loading" class="srp">
    <div class="srp-toolbar">
      <el-button
        type="success"
        :disabled="!editableSpecs.length"
        @click="openEdit()"
      >
        {{ $t('新增规则') }}
      </el-button>
      <kit-text type="placeholder" size="sm">
        {{
          $t(
            '条件全部满足时，限制对应规格只能 / 不能选哪些值；购买页会隐藏不可选的档位，下单时再校验。上游同步来的规则只读。'
          )
        }}
      </kit-text>
    </div>

    <el-alert
      v-if="data.issues.length"
      type="warning"
      :closable="false"
      show-icon
      class="srp-alert"
      :title="$t('检查提示')"
    >
      <div v-for="(m, i) in data.issues" :key="i">{{ m }}</div>
    </el-alert>

    <el-table :data="data.list" row-key="id" :empty-text="$t('还没有组合规则')">
      <el-table-column :label="$t('来源')" width="120" align="center">
        <template #default="{ row }">
          <el-tag
            v-if="row.source === 'upstream'"
            size="small"
            type="warning"
            effect="plain"
          >
            {{ $t('上游')
            }}{{ row.upstream_ref ? ' #' + row.upstream_ref : '' }}
          </el-tag>
          <el-tag v-else size="small" effect="plain">{{ $t('手配') }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column :label="$t('规则')" min-width="360">
        <template #default="{ row }">
          <div>{{ row.text }}</div>
          <div v-for="(m, i) in row.issues" :key="i" class="srp-issue">
            {{ m }}
          </div>
        </template>
      </el-table-column>
      <el-table-column :label="$t('备注')" min-width="120">
        <template #default="{ row }">{{ row.remark || '-' }}</template>
      </el-table-column>
      <el-table-column :label="$t('状态')" width="90" align="center">
        <template #default="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">
            {{ row.status === 1 ? $t('启用') : $t('停用') }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="130" align="center">
        <template #default="{ row }">
          <template v-if="row.source === 'manual'">
            <el-link type="primary" :underline="false" @click="openEdit(row)">
              {{ $t('编辑') }}
            </el-link>
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="$t('确认删除这条规则？')"
              @confirm="doDelete(row)"
            >
              <template #reference>
                <el-link type="danger" :underline="false">{{
                  $t('删除')
                }}</el-link>
              </template>
            </el-popconfirm>
          </template>
          <kit-text v-else type="placeholder" size="sm">{{
            $t('随上游同步')
          }}</kit-text>
        </template>
      </el-table-column>
    </el-table>

    <!-- 编辑 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? $t('编辑组合规则') : $t('新增组合规则')"
      width="760px"
    >
      <div class="srp-section">
        <div class="srp-section__title">
          {{ $t('当（条件全部满足时）') }}
          <kit-text type="placeholder" size="sm">{{
            $t('不加条件 = 始终生效')
          }}</kit-text>
        </div>
        <div v-for="(c, i) in form.when" :key="'w' + i" class="srp-clause">
          <el-select
            v-model="c.code"
            :placeholder="$t('规格')"
            class="srp-code"
            @change="resetValues(c)"
          >
            <el-option
              v-for="sp in editableSpecs"
              :key="sp.code"
              :label="specLabel(sp)"
              :value="sp.code"
            />
          </el-select>
          <el-select v-model="c.op" class="srp-op">
            <el-option :label="$t('为')" value="in" />
            <el-option :label="$t('不为')" value="not_in" />
          </el-select>
          <clause-values :clause="c" :spec="specOf(c.code)" />
          <el-button link type="danger" @click="form.when.splice(i, 1)">{{
            $t('移除')
          }}</el-button>
        </div>
        <el-button size="small" @click="form.when.push(newClause())">{{
          $t('+ 添加条件')
        }}</el-button>
      </div>

      <div class="srp-section">
        <div class="srp-section__title">{{ $t('则（限制）') }}</div>
        <div v-for="(c, i) in form.then" :key="'t' + i" class="srp-clause">
          <el-select
            v-model="c.code"
            :placeholder="$t('规格')"
            class="srp-code"
            @change="resetValues(c)"
          >
            <el-option
              v-for="sp in editableSpecs"
              :key="sp.code"
              :label="specLabel(sp)"
              :value="sp.code"
            />
          </el-select>
          <el-select v-model="c.op" class="srp-op">
            <el-option :label="$t('只能选')" value="in" />
            <el-option :label="$t('不能选')" value="not_in" />
          </el-select>
          <clause-values :clause="c" :spec="specOf(c.code)" />
          <el-button link type="danger" @click="form.then.splice(i, 1)">{{
            $t('移除')
          }}</el-button>
        </div>
        <el-button size="small" @click="form.then.push(newClause())">{{
          $t('+ 添加限制')
        }}</el-button>
      </div>

      <el-form label-width="60px" class="srp-form">
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="form.remark"
            maxlength="255"
            :placeholder="$t('选填，给自己看的说明')"
          />
        </el-form-item>
        <el-form-item :label="$t('启用')">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>

      <div class="srp-preview">
        <b>{{ $t('预览') }}：</b>{{ preview || $t('（还没填完）') }}
      </div>

      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>
  </div>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted, defineComponent, h } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    ElMessageBox,
    ElSelect,
    ElOption,
    ElInputNumber
  } from 'element-plus';
  import {
    adminListSpecRules,
    adminCreateSpecRule,
    adminUpdateSpecRule,
    adminDeleteSpecRule,
    type AdminSpecRule,
    type AdminSpecRuleList
  } from '@/api/smart/admin-catalog';
  import { ruleText, type RuleClause, type RuleSpec } from '@/utils/spec-rules';

  const props = defineProps<{ productId: number }>();
  const { t } = useI18n();

  const loading = ref(false);
  const data = reactive<AdminSpecRuleList>({ list: [], specs: [], issues: [] });

  const load = async () => {
    loading.value = true;
    try {
      const d = await adminListSpecRules(props.productId);
      data.list = d.list || [];
      data.specs = d.specs || [];
      data.issues = d.issues || [];
    } catch (e: any) {
      KitMessage.error(e?.message || t('加载失败'));
    } finally {
      loading.value = false;
    }
  };
  onMounted(load);
  defineExpose({ reload: load });

  /** 能用在规则里的规格：有档位的下拉，或数值输入（文本之类的自由输入不行） */
  const editableSpecs = computed(() => data.specs.filter((s) => !s.free));
  const specOf = (code: string) => data.specs.find((s) => s.code === code);
  const specLabel = (sp: RuleSpec) => {
    // 按线路拆开的带宽同名，带上显示条件区分
    const w = sp.when
      ? Object.entries(sp.when)
          .map(([k, v]) => `${k}=${v}`)
          .join(',')
      : '';
    return w ? `${sp.name}（${w}）` : `${sp.name}（${sp.code}）`;
  };

  type EditClause = RuleClause & { values: string[] };
  const newClause = (): EditClause => ({
    code: '',
    op: 'in',
    values: [],
    min: null,
    max: null
  });
  const resetValues = (c: EditClause) => {
    c.values = [];
    c.min = null;
    c.max = null;
  };

  /** 子句的取值：有档位的多选档位，数值型填区间（留空 = 不限） */
  const ClauseValues = defineComponent({
    props: {
      clause: { type: Object, required: true },
      spec: { type: Object, default: undefined }
    },
    setup(p) {
      return () => {
        const c = p.clause as EditClause;
        const sp = p.spec as RuleSpec | undefined;
        if (!sp)
          return h('span', { class: 'srp-vals srp-muted' }, t('先选规格'));
        if (sp.options && sp.options.length) {
          return h(
            ElSelect,
            {
              modelValue: c.values,
              'onUpdate:modelValue': (v: string[]) => (c.values = v),
              multiple: true,
              collapseTags: false,
              placeholder: t('选择档位'),
              class: 'srp-vals'
            },
            () =>
              sp.options!.map((o) =>
                h(ElOption, { key: o.value, label: o.label, value: o.value })
              )
          );
        }
        const num = (key: 'min' | 'max', ph: string) =>
          h(ElInputNumber, {
            modelValue: c[key] ?? undefined,
            'onUpdate:modelValue': (v: number | undefined | null) =>
              (c[key] = v ?? null),
            controlsPosition: 'right',
            placeholder: ph,
            valueOnClear: null,
            style: 'width: 130px'
          });
        return h('span', { class: 'srp-vals srp-range' }, [
          num('min', t('不限')),
          h('span', ' ~ '),
          num('max', t('不限')),
          h('span', { class: 'srp-muted' }, ' ' + (sp.unit || ''))
        ]);
      };
    }
  });

  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive<{
    id: number;
    when: EditClause[];
    then: EditClause[];
    remark: string;
    enabled: boolean;
    sort_order: number;
  }>({ id: 0, when: [], then: [], remark: '', enabled: true, sort_order: 0 });

  const toEdit = (cs: RuleClause[]): EditClause[] =>
    (cs || []).map((c) => ({
      ...c,
      values: [...(c.values || [])],
      min: c.min ?? null,
      max: c.max ?? null
    }));

  const openEdit = (row?: AdminSpecRule) => {
    form.id = row?.id || 0;
    form.when = row ? toEdit(row.when) : [newClause()];
    form.then = row ? toEdit(row.then) : [newClause()];
    form.remark = row?.remark || '';
    form.enabled = row ? row.status === 1 : true;
    form.sort_order = row?.sort_order || 0;
    editVisible.value = true;
  };

  /** 去掉没填完的行；有档位的规格只留取值，数值型只留区间 */
  const clean = (cs: EditClause[]): RuleClause[] =>
    cs
      .filter((c) => c.code)
      .map((c) => {
        const sp = specOf(c.code);
        if (sp?.options?.length)
          return { code: c.code, op: c.op, values: c.values };
        return {
          code: c.code,
          op: c.op,
          min: c.min ?? null,
          max: c.max ?? null
        };
      })
      .filter(
        (c) => (c.values && c.values.length) || c.min != null || c.max != null
      );

  const preview = computed(() => {
    const then = clean(form.then);
    if (!then.length) return '';
    return ruleText(data.specs, { when: clean(form.when), then });
  });

  const submit = async () => {
    const body = {
      when: clean(form.when),
      then: clean(form.then),
      remark: form.remark.trim(),
      status: form.enabled ? 1 : 2,
      sort_order: form.sort_order
    };
    if (!body.then.length) {
      KitMessage.warning(t('至少要有一条填完整的限制'));
      return;
    }
    saving.value = true;
    try {
      const res = form.id
        ? await adminUpdateSpecRule(form.id, body)
        : await adminCreateSpecRule(props.productId, body);
      editVisible.value = false;
      KitMessage.success(t('已保存'));
      await load();
      const warns = res?.warnings || [];
      if (warns.length) {
        ElMessageBox.alert(warns.join('\n'), t('规则已保存，有几处需要留意'), {
          type: 'warning',
          customStyle: { maxWidth: '640px', whiteSpace: 'pre-line' }
        });
      }
    } catch (e: any) {
      KitMessage.error(e?.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  };

  const doDelete = async (row: AdminSpecRule) => {
    try {
      await adminDeleteSpecRule(row.id);
      KitMessage.success(t('已删除'));
      await load();
    } catch (e: any) {
      KitMessage.error(e?.message || t('删除失败'));
    }
  };
</script>

<style lang="scss" scoped>
  .srp-toolbar {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 12px;
  }
  .srp-alert {
    margin-bottom: 12px;
  }
  .srp-issue {
    margin-top: 2px;
    font-size: 12px;
    color: var(--el-color-warning);
  }
  .srp-section {
    margin-bottom: 16px;
    &__title {
      display: flex;
      gap: 8px;
      align-items: baseline;
      margin-bottom: 8px;
      font-weight: 600;
    }
  }
  .srp-clause {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 8px;
  }
  .srp-code {
    width: 200px;
  }
  .srp-op {
    width: 100px;
  }
  :deep(.srp-vals) {
    flex: 1;
    min-width: 0;
  }
  :deep(.srp-range) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  :deep(.srp-muted) {
    color: var(--el-text-color-placeholder);
  }
  .srp-form {
    margin-top: 8px;
  }
  .srp-preview {
    padding: 8px 12px;
    font-size: 13px;
    background: var(--el-fill-color-light);
    border-radius: 4px;
  }
</style>

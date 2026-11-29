<!-- 商品级开通参数：按所选资源类型绑定的 provisioner 声明动态渲染（接入点 / 区域 / 节点 / 镜像同步）。
     从商品编辑弹窗里抽出来，给「快速新建」向导复用。放在父级 <el-form> 里使用；
     params 由父级持有（reactive 对象），本组件直接读写它的键。 -->
<template>
  <template v-if="provisionSchema.length">
    <el-divider content-position="left">
      <kit-text size="sm" type="placeholder"
        >开通参数（{{ provisionerTitle }}）</kit-text
      >
    </el-divider>
    <!-- 接入点：同一插件多集群/多上游时选择用哪个；无接入点时不显示（用全局配置） -->
    <el-form-item v-if="endpointList.length" :label="$t('接入点')">
      <el-select
        v-model="params.endpoint_id"
        :placeholder="$t('默认（插件全局配置）')"
        clearable
        style="width: 100%"
        @change="onEndpointChange"
      >
        <el-option
          v-for="ep in endpointList"
          :key="ep.id"
          :value="String(ep.id)"
          :label="ep.title"
          :disabled="!ep.enabled"
        />
      </el-select>
      <kit-text type="placeholder" size="xs" style="display: block">
        {{ $t('节点/模板等下拉与镜像同步都取自所选接入点') }}
      </kit-text>
    </el-form-item>
    <template v-for="f in provisionSchema" :key="f.key">
    <!-- 转售类渠道的三个 JSON 参数改成可视化：
         固定配置项 = 从上游拉可配置项做下拉；规格映射由「同步上游规格」自动生成，只读提示；
         自定义字段收进「高级」折叠。JSON 仍是最终存储格式，后端契约不变。 -->
    <el-form-item v-if="f.key === fixedKey" :label="$t('上游配置项')">
      <div style="width: 100%">
        <div v-if="!upstreamPid" class="pp-hint">{{ $t('先选择上游商品，这里会列出它的可配置项') }}</div>
        <template v-else>
          <el-table :data="specRows" size="small" border v-loading="specLoading" :empty-text="specError || $t('上游没有可配置项，或渠道不支持预览')">
            <el-table-column :label="$t('配置项')" min-width="140">
              <template #default="{ row }">{{ row.spec.name }}<span v-if="row.spec.unit" class="pp-unit">（{{ row.spec.unit }}）</span></template>
            </el-table-column>
            <el-table-column :label="$t('方式')" width="170">
              <template #default="{ row }">
                <el-select v-model="row.mode" size="small" @change="syncFixed">
                  <el-option :label="$t('客户下单时自选')" value="customer" />
                  <el-option :label="$t('固定为…')" value="fixed" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column :label="$t('固定值')" min-width="200">
              <template #default="{ row }">
                <el-select v-if="row.mode === 'fixed' && row.spec.type === 'select'" v-model="row.value" size="small" filterable style="width: 100%" @change="syncFixed">
                  <el-option v-for="o in row.spec.options || []" :key="o.value" :label="o.label" :value="o.value" />
                </el-select>
                <el-input v-else-if="row.mode === 'fixed'" v-model="row.value" size="small" :placeholder="numberHint(row.spec)" @input="syncFixed" />
                <span v-else class="pp-hint">{{ $t('点「同步上游规格」后出现在购买页供客户选择') }}</span>
              </template>
            </el-table-column>
          </el-table>
          <div class="pp-hint" style="margin-top: 4px">
            {{ $t('「固定为…」的配置项每次开通都按此值提交上游，客户不可选；其余配置项保存商品后点「同步上游规格」，客户在购买页自选。') }}
            <el-link type="primary" underline="never" @click="showRawFixed = !showRawFixed">{{ showRawFixed ? $t('收起 JSON') : $t('查看 JSON') }}</el-link>
          </div>
          <el-input v-if="showRawFixed" v-model="params[f.key]" type="textarea" :rows="2" size="small" style="margin-top: 4px" @input="loadSpecs(false)" />
        </template>
      </div>
    </el-form-item>
    <el-form-item v-else-if="f.key === 'spec_map'" :label="$t('规格映射')">
      <div class="pp-hint" style="width: 100%">
        {{ params[f.key] ? $t('已生成（由「同步上游规格」维护，无需手改）') : $t('保存商品后点「同步上游规格」自动生成，无需手填') }}
        <el-link type="primary" underline="never" @click="showRawMap = !showRawMap">{{ showRawMap ? $t('收起') : $t('查看') }}</el-link>
      </div>
      <el-input v-if="showRawMap" v-model="params[f.key]" type="textarea" :rows="2" size="small" />
    </el-form-item>
    <el-form-item v-else-if="f.key === customKey" :label="$t('自定义字段')">
      <div style="width: 100%">
        <el-link type="primary" underline="never" @click="showCustom = !showCustom">{{ showCustom ? $t('收起') : $t('高级：上游商品的自定义字段（一般不用填）') }}</el-link>
        <el-input v-if="showCustom" v-model="params[f.key]" type="textarea" :rows="2" size="small" :placeholder="f.help" style="margin-top: 4px" />
      </div>
    </el-form-item>
    <el-form-item
      v-else
      :label="f.label"
      :required="f.required"
    >
      <el-select
        v-if="f.remote || f.type === 'select'"
        v-model="params[f.key]"
        :placeholder="optionPlaceholder(f)"
        :loading="optionLoading[f.key]"
        :disabled="(f.depends_on || []).some((d) => !params[d])"
        filterable
        clearable
        style="width: 100%"
        @visible-change="(v: boolean) => v && loadOptions(f)"
      >
        <el-option
          v-for="o in fieldOptions[f.key] || f.options || []"
          :key="o.value"
          :label="o.label"
          :value="o.value"
        />
      </el-select>
      <el-input
        v-else
        v-model="params[f.key]"
        :placeholder="f.help || (f.required ? t('必填') : t('选填'))"
      />
      <kit-text
        v-if="f.help"
        type="placeholder"
        size="xs"
        style="display: block"
        >{{ f.help }}</kit-text
      >
    </el-form-item>

    </template>
    <!-- 镜像同步：选好区域+节点后，把该节点全部镜像同步入库，客户下单时选系统 -->
    <el-form-item v-if="hasNodeField" :label="$t('镜像')">
      <el-space>
        <el-button
          :loading="syncingImages"
          :disabled="!params.node"
          @click="doSyncImages"
        >
          {{ $t('同步该节点镜像') }}
        </el-button>
        <kit-text v-if="imageSyncMsg" type="success" size="sm">{{
          imageSyncMsg
        }}</kit-text>
      </el-space>
      <kit-text type="placeholder" size="xs" style="display: block">
        {{ $t('镜像不在商品里勾选；选好区域和节点后点此，把该节点全部镜像同步进库，客户下单时选系统') }}
      </kit-text>
    </el-form-item>
  </template>
</template>
<script setup lang="ts">
  import { reactive, computed, ref, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { listProvEndpoints, type ProvEndpoint } from '@/api/smart/admin-ops';
  import {
    getPluginOptions,
    syncPluginImages,
    getPluginProductSpecs,
    type PluginItem,
    type PluginConfigField,
    type UpstreamSpec
  } from '@/api/smart/admin-system';

  const props = defineProps<{
    resourceTypeId?: number;
    resourceTypes: any[];
    provisioners: PluginItem[];
    /** 父级持有的参数对象（reactive），这里原地读写 */
    params: Record<string, string>;
    /** 不渲染的字段 key（向导里由规格步骤接管的兜底字段，避免同一件事填两处） */
    hiddenKeys?: string[];
  }>();
  const { t } = useI18n();
  const params = props.params;
  /** 所选资源类型绑定的 provisioner_type */
  const selectedProvisioner = computed(() => {
    const rt = props.resourceTypes.find((r) => r.id === props.resourceTypeId);
    const pt = rt?.provisioner_type;
    if (!pt || pt === 'manual') return null;
    return props.provisioners.find((p) => p.name === pt) || null;
  });
  const provisionSchema = computed<PluginConfigField[]>(() =>
    (selectedProvisioner.value?.product_param_schema || []).filter(
      (f: PluginConfigField) => !(props.hiddenKeys || []).includes(f.key)
    )
  );
  const provisionerTitle = computed(
    () => selectedProvisioner.value?.title || ''
  );

  // 动态字段（Remote）的选项与加载态：字段 key → 选项列表 / 是否加载中
  const fieldOptions = reactive<
    Record<string, { label: string; value: string }[]>
  >({});
  const optionLoading = reactive<Record<string, boolean>>({});

  const depLabel = (key: string) =>
    provisionSchema.value.find((x) => x.key === key)?.label || key;
  const optionPlaceholder = (f: PluginConfigField) => {
    const miss = (f.depends_on || []).filter((d) => !params[d]);
    if (miss.length) return t('请先选择{v1}', { v1: miss.map(depLabel).join('、') });
    return f.help || (f.required ? t('必填') : t('选填'));
  };

  // 接入点列表（当前 provisioner 的），空 = 该插件未配接入点
  const endpointList = ref<ProvEndpoint[]>([]);
  const loadEndpoints = () => {
    const name = selectedProvisioner.value?.name;
    if (!name) {
      endpointList.value = [];
      return;
    }
    listProvEndpoints(name)
      .then((d) => {
        if (selectedProvisioner.value?.name !== name) return; // 已切到别的插件，这份作废
        endpointList.value = d.list;
        // 接入点按插件分：换了插件后原来的接入点不属于新插件，清掉（接口不分页，拿到的是全量）
        const cur = params.endpoint_id;
        if (cur && !d.list.some((ep) => String(ep.id) === String(cur))) {
          delete params.endpoint_id;
        }
      })
      .catch(() => (endpointList.value = []));
  };
  /** 接入点变化：所有 Remote 下拉的数据源都变了，级联清空重拉 */
  const onEndpointChange = () => {
    for (const f of provisionSchema.value) {
      if (f.remote) {
        params[f.key] = '';
        fieldOptions[f.key] = [];
      }
    }
    preloadRemoteOptions();
  };

  /** 拉取某动态字段的选项：上游依赖齐全才请求，否则清空 */
  const loadOptions = (f: PluginConfigField) => {
    const name = selectedProvisioner.value?.name;
    if (!name || !f.remote) return;
    if ((f.depends_on || []).some((d) => !params[d])) {
      fieldOptions[f.key] = [];
      return;
    }
    // 查询参数用独立变量名：和外层 params 同名会把它遮住，且函数开头就读 params 会撞 TDZ 抛错
    const query: Record<string, string> = {};
    (f.depends_on || []).forEach((d) => (query[d] = params[d]));
    if (params.endpoint_id) {
      query.endpoint_id = params.endpoint_id;
    }
    optionLoading[f.key] = true;
    getPluginOptions(name, f.key, query)
      .then((list) => (fieldOptions[f.key] = list))
      .catch(() => (fieldOptions[f.key] = []))
      .finally(() => (optionLoading[f.key] = false));
  };

  /** 上游字段变化：级联清空并重拉所有直接/间接依赖它的下游字段。
   *  不挂在 el-select 的 change 事件上，而是监听参数值本身：不管值是用户选的、
   *  回填的还是程序设的，下游都会跟着重拉。 */
  watch(
    () => provisionSchema.value.map((f) => params[f.key]),
    (nv, ov) => {
      provisionSchema.value.forEach((f, i) => {
        if (ov && nv[i] !== ov[i]) onParamChange(f.key);
      });
    }
  );
  const onParamChange = (changedKey: string) => {
    for (const f of provisionSchema.value) {
      if ((f.depends_on || []).includes(changedKey)) {
        params[f.key] = '';
        fieldOptions[f.key] = [];
        loadOptions(f);
      }
    }
  };

  /** 预拉所有 Remote 字段选项（依赖满足者才会真正请求）——打开弹窗/切资源类型时调用 */
  const preloadRemoteOptions = () => {
    for (const f of provisionSchema.value) if (f.remote) loadOptions(f);
  };

  /* ---------- 转售渠道：固定配置项可视化 ----------
   * mofang_finance: upstream_pid / configoption / spec_map / customfield
   * zjmf:           upstream_product_id / config_options / spec_map / self_defined_field */
  const keyOf = (cands: string[]) =>
    provisionSchema.value.find((f) => cands.includes(f.key))?.key || '';
  const pidKey = computed(() => keyOf(['upstream_pid', 'upstream_product_id']));
  const fixedKey = computed(() => keyOf(['configoption', 'config_options']));
  const customKey = computed(() => keyOf(['customfield', 'self_defined_field']));
  const upstreamPid = computed(() => (pidKey.value ? params[pidKey.value] : ''));
  type SpecRow = { spec: UpstreamSpec; mode: 'customer' | 'fixed'; value: string };
  const specRows = ref<SpecRow[]>([]);
  const specLoading = ref(false);
  const specError = ref('');
  const showRawFixed = ref(false);
  const showRawMap = ref(false);
  const showCustom = ref(false);
  const numberHint = (sp: UpstreamSpec) =>
    sp.type === 'number' && (sp.min || sp.max) ? `${sp.min ?? ''} ~ ${sp.max ?? ''}` : t('固定值');
  const parseFixed = (): Record<string, string> => {
    try {
      const v = JSON.parse(params[fixedKey.value] || '{}');
      return v && typeof v === 'object' && !Array.isArray(v) ? v : {};
    } catch {
      return {};
    }
  };
  /** 拉上游配置项；refetch=false 时只按当前 JSON 重算各行的方式/值 */
  let specSeq = 0;
  const loadSpecs = async (refetch = true) => {
    const name = selectedProvisioner.value?.name;
    if (!name || !fixedKey.value || !upstreamPid.value) {
      specRows.value = [];
      return;
    }
    const fixed = parseFixed();
    if (!refetch) {
      specRows.value.forEach((r) => {
        const k = r.spec.upstream_key || r.spec.code;
        if (fixed[k] !== undefined) {
          r.mode = 'fixed';
          r.value = String(fixed[k]);
        } else {
          r.mode = 'customer';
        }
      });
      return;
    }
    const seq = ++specSeq;
    specLoading.value = true;
    specError.value = '';
    try {
      const query: Record<string, string> = { [pidKey.value]: upstreamPid.value };
      if (params.endpoint_id) query.endpoint_id = params.endpoint_id;
      const r = await getPluginProductSpecs(name, query);
      if (seq !== specSeq) return;
      specRows.value = (r.list || []).map((sp) => {
        const k = sp.upstream_key || sp.code;
        const has = fixed[k] !== undefined;
        return { spec: sp, mode: has ? 'fixed' : 'customer', value: has ? String(fixed[k]) : sp.default || '' };
      });
    } catch (e: any) {
      if (seq !== specSeq) return;
      specRows.value = [];
      specError.value = e?.message || t('读取上游配置项失败');
    } finally {
      if (seq === specSeq) specLoading.value = false;
    }
  };
  /** 表格 → JSON：只写「固定为…」的项，其余交给规格同步 */
  const syncFixed = () => {
    if (!fixedKey.value) return;
    const out: Record<string, string> = {};
    specRows.value.forEach((r) => {
      if (r.mode === 'fixed' && String(r.value).trim() !== '') out[r.spec.upstream_key || r.spec.code] = String(r.value).trim();
    });
    params[fixedKey.value] = Object.keys(out).length ? JSON.stringify(out) : '';
  };
  watch(upstreamPid, () => loadSpecs(true), { immediate: true });

  // 镜像同步（按节点）
  const hasNodeField = computed(() =>
    provisionSchema.value.some((f) => f.key === 'node')
  );
  const syncingImages = ref(false);
  const imageSyncMsg = ref('');
  const doSyncImages = () => {
    const name = selectedProvisioner.value?.name;
    if (!name || !params.node) return;
    syncingImages.value = true;
    imageSyncMsg.value = '';
    syncPluginImages(
      name,
      params.region || '',
      params.node,
      Number(params.endpoint_id) || 0
    )
      .then((count) => {
        imageSyncMsg.value = t('已同步 {v1} 个镜像', { v1: count });
        KitMessage.success(t('已同步 {v1} 个镜像', { v1: count }));
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (syncingImages.value = false));
  };

  // 切换资源类型时，按新 schema 重置参数键（保留同名已填值），并预拉动态选项
  watch(
    () => props.resourceTypeId,
    () => {
      const keys = provisionSchema.value.map((f) => f.key);
      // endpoint_id 不在 schema 里（上面单独渲染），不能在这里删：打开编辑时这个 watch 紧跟在回填之后跑，
      // 删了接入点就显示「默认」，一保存库里的接入点也跟着没了。属不属于新插件由 loadEndpoints 判断
      Object.keys(params).forEach((k) => {
        if (k !== 'endpoint_id' && !keys.includes(k)) delete params[k];
      });
      Object.keys(fieldOptions).forEach((k) => {
        if (!keys.includes(k)) delete fieldOptions[k];
      });
      for (const f of provisionSchema.value) {
        if (params[f.key] === undefined)
          params[f.key] = f.default ?? '';
      }
      loadEndpoints();
      preloadRemoteOptions();
    },
    // immediate：向导里组件是在资源类型已选定之后才挂载的，不 immediate 的话
    // 这段初始化（补默认键、拉接入点、预拉区域）一次都不会跑，级联下拉就是空的
    { immediate: true }
  );
  /** 父级用：当前资源类型是否有开通参数（决定提交时要不要带 provision_params） */
  const hasSchema = computed(() => provisionSchema.value.length > 0);
  /** 父级用：把已填的、在 schema 内的参数收集成提交体 */
  const collect = () => {
    const out: Record<string, string> = {};
    for (const f of provisionSchema.value) {
      if (params[f.key]) out[f.key] = params[f.key];
    }
    if (params.endpoint_id) out.endpoint_id = params.endpoint_id;
    return out;
  };
  defineExpose({ hasSchema, collect, preload: preloadRemoteOptions });
</script>

<style lang="scss" scoped>
  .pp-hint {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    line-height: 1.6;
  }
  .pp-unit {
    color: var(--el-text-color-secondary);
    font-size: 12px;
  }
</style>

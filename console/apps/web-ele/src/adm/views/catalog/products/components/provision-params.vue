<!-- 商品级开通参数：按所选资源类型绑定的 provisioner 声明动态渲染（接入点 / 区域 / 节点 / 镜像同步）。
     从商品编辑弹窗里抽出来，给「快速新建」向导复用。放在父级 <el-form> 里使用；
     params 由父级持有（reactive 对象），本组件直接读写它的键。
     编辑已有商品时父级另给 saved（库里原样的开通参数）：字段表以外的键列成「固定配置」，能改能删，保存时带回。 -->
<template>
  <template v-if="isReady && provisionSchema.length">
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
  <!-- 固定配置：库里有、开通渠道的字段表里没有的键（新建向导把规格设成「固定值」时写的 cpu / memory_gb / system_disk / bw……，
       数据迁移带来的键）。以前页面上看不到也改不了，保存一次还会丢。资源类型没有开通器时也照样列出来。 -->
  <template v-if="isReady && extraRows.length">
    <el-divider content-position="left">
      <kit-text size="sm" type="placeholder">{{ $t('固定配置') }}</kit-text>
    </el-divider>
    <div class="pp-hint pp-fixed-intro">
      {{ $t('新建商品时设成「固定值」的规格（或数据迁移带来的参数）。每次开通都按这里的值交给开通渠道，客户选不了。改完保存就生效；删掉以后这一项不再固定。') }}
    </div>
    <el-alert
      v-if="typeChanged"
      data-fixed-type-changed
      class="pp-fixed-alert"
      type="warning"
      :closable="false"
      show-icon
      :title="$t('资源类型换了。下面的固定配置会原样留在商品上，新的开通渠道不一定认；用不上的请点「删除」。')"
    />
    <el-form-item
      v-for="row in extraRows"
      :key="row.key"
      :label="fixedLabel(row.key)"
      :data-fixed-key="row.key"
    >
      <div class="pp-fixed-row">
        <el-input
          v-model="row.value"
          :disabled="row.removed"
          :class="{ 'pp-fixed-removed': row.removed }"
        >
          <template v-if="fixedUnit(row.key)" #append>{{ fixedUnit(row.key) }}</template>
        </el-input>
        <el-button
          v-if="!row.removed"
          data-fixed-remove
          link
          type="danger"
          @click="row.removed = true"
        >{{ $t('删除') }}</el-button>
        <el-button
          v-else
          data-fixed-restore
          link
          type="primary"
          @click="restoreExtra(row)"
        >{{ $t('恢复') }}</el-button>
      </div>
      <div class="pp-hint">
        {{ $t('参数名 {v1}', { v1: row.key }) }}
        <span v-if="row.removed" class="pp-fixed-warn">{{ $t('· 保存后删掉这一项') }}</span>
        <span v-else-if="row.value.trim() === ''" class="pp-fixed-warn">{{ $t('· 留空保存就是删掉这一项') }}</span>
        <span v-else-if="row.value !== row.original" class="pp-fixed-warn">{{ $t('· 原来是 {v1}', { v1: row.original }) }}</span>
      </div>
    </el-form-item>
  </template>
</template>
<script setup lang="ts">
  import { reactive, computed, nextTick, ref, watch } from 'vue';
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
  import { SPEC_PRESETS } from '../../spec-presets';

  const props = defineProps<{
    resourceTypeId?: number;
    resourceTypes: any[];
    provisioners: PluginItem[];
    /** 父级持有的参数对象（reactive），这里原地读写 */
    params: Record<string, string>;
    /** 不渲染的字段 key（向导里由规格步骤接管的兜底字段，避免同一件事填两处） */
    hiddenKeys?: string[];
    /**
     * 编辑已有商品时：打开弹窗那一刻库里的开通参数，原样给过来（每次打开给一个新对象）。
     * 给了它，字段表以外的键会列成「固定配置」，collect() 里带回。向导不用给。
     */
    saved?: Record<string, unknown>;
    /** 打开弹窗时商品原来的资源类型：换了类型时，旧渠道字段表里的键不算固定配置、也不带过去 */
    savedResourceTypeId?: number;
    /**
     * 资源类型和开通器列表取到没有。没取到时字段表是什么不知道：什么都不显示、什么都不清，
     * 等取到了再按库里的值回填。不传当作取到了（向导是列表取到以后才挂这个组件的）。
     */
    ready?: boolean;
  }>();
  const { t } = useI18n();
  const params = props.params;
  const isReady = computed(() => props.ready !== false);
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
  /**
   * 重新打开弹窗（父级把整份参数换成另一个商品的）那一下不级联：
   * 那是回填，不是谁把区域改了；照级联清空的话，换一个区域不同的商品打开，节点就被清成空的，一保存库里的节点也没了。
   */
  let refilling = false;
  watch(
    () => props.saved,
    () => {
      refilling = true;
      nextTick(() => (refilling = false));
    },
    { flush: 'sync' }
  );
  watch(
    () => provisionSchema.value.map((f) => [f.key, params[f.key]] as const),
    (nv, ov) => {
      if (refilling || !isReady.value || !ov) return;
      // 字段表本身变了（换了资源类型、开通器列表才取回来）：不是谁改了值，不级联清空
      if (nv.length !== ov.length || nv.some(([k], i) => k !== ov[i]?.[0])) return;
      nv.forEach(([k, v], i) => {
        if (v !== ov[i]?.[1]) onParamChange(k);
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

  // 切换资源类型时，按新 schema 重置参数键（保留同名已填值），并预拉动态选项。
  // 开通器列表晚到（打开弹窗时还没取回来）也要重跑一遍：以前只盯资源类型，列表后到时这段不会再跑，
  // 而前一次是按「没有字段表」跑的，区域、节点已经全被删掉，保存就把它们清空了。所以没就绪时什么都不清。
  watch(
    () =>
      [
        props.resourceTypeId,
        isReady.value,
        selectedProvisioner.value?.name
      ] as const,
    () => {
      if (!isReady.value) return;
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

  /* ---------- 固定配置：库里有、字段表里没有的键 ---------- */
  type ExtraRow = {
    key: string;
    /** 打开弹窗时库里的值（后端给的都是字符串） */
    original: string;
    value: string;
    removed: boolean;
  };
  const extraRows = ref<ExtraRow[]>([]);
  /** 某个资源类型绑的开通器，字段表里有哪些键（不管向导隐藏了哪些） */
  const schemaKeysOf = (typeId?: number) => {
    const pt = props.resourceTypes.find((r) => r.id === typeId)
      ?.provisioner_type;
    if (!pt || pt === 'manual') return [] as string[];
    const plugin = props.provisioners.find((p) => p.name === pt);
    return (plugin?.product_param_schema || []).map(
      (f: PluginConfigField) => f.key
    );
  };
  /**
   * 重新整理固定配置的行。新旧两个渠道字段表里的键都不算（换资源类型时旧渠道的键不带过去），接入点也不算。
   * fresh = 重新打开了弹窗，上一次没保存的改动不留；否则（换了资源类型、列表才到）已经改的留着。
   */
  const rebuildExtras = (fresh: boolean) => {
    if (!isReady.value || !props.saved) {
      extraRows.value = [];
      return;
    }
    const known = new Set([
      'endpoint_id',
      ...schemaKeysOf(props.savedResourceTypeId),
      ...schemaKeysOf(props.resourceTypeId)
    ]);
    const before = new Map(
      fresh ? [] : extraRows.value.map((r) => [r.key, r] as const)
    );
    extraRows.value = Object.keys(props.saved)
      .filter((k) => !known.has(k))
      .map((k) => {
        const original = String(props.saved?.[k] ?? '');
        const old = before.get(k);
        return old && old.original === original
          ? old
          : { key: k, original, value: original, removed: false };
      });
  };
  watch(() => props.saved, () => rebuildExtras(true), { immediate: true });
  watch(
    () =>
      [
        isReady.value,
        props.resourceTypeId,
        props.savedResourceTypeId,
        props.provisioners,
        props.resourceTypes
      ] as const,
    () => rebuildExtras(false)
  );
  const restoreExtra = (row: ExtraRow) => {
    row.removed = false;
    row.value = row.original;
  };
  /** 规格编码对应的名字和单位（新建向导的规格预设里有的才认得），认不得的就只写参数名 */
  const presetOf = (key: string) => {
    for (const p of SPEC_PRESETS) {
      const hit = p.items.find((it) => it.code === key);
      if (hit) return hit;
    }
    return undefined;
  };
  const fixedLabel = (key: string) => {
    const name = presetOf(key)?.name;
    return name ? t(name) : key;
  };
  const fixedUnit = (key: string) => presetOf(key)?.unit || '';
  /** 换了资源类型：固定配置会跟着留下，给一句提示让站长自己定 */
  const typeChanged = computed(
    () =>
      !!props.savedResourceTypeId &&
      props.resourceTypeId !== props.savedResourceTypeId
  );
  /** 父级用：固定配置有没有改过（资源类型没有开通器时，靠它决定要不要带 provision_params） */
  const extrasChanged = computed(() =>
    extraRows.value.some((r) => r.removed || r.value !== r.original)
  );

  /** 父级用：当前资源类型是否有开通参数（决定提交时要不要带 provision_params） */
  const hasSchema = computed(() => provisionSchema.value.length > 0);
  /** 父级用：把已填的、在 schema 内的参数收集成提交体 */
  /**
   * 父级用：把要交的开通参数收集起来。
   *  - 字段表里的键、接入点：填了才带；清掉的不带（后端按「没带 = 清空」）；
   *  - 固定配置：没动的把读到的值原样带回（后端连原来的类型一起留着），改了的带新值，删掉的带空字符串。
   */
  const collect = () => {
    const out: Record<string, string> = {};
    for (const f of provisionSchema.value) {
      if (params[f.key]) out[f.key] = params[f.key];
    }
    if (selectedProvisioner.value && params.endpoint_id) {
      out.endpoint_id = params.endpoint_id;
    }
    for (const r of extraRows.value) {
      if (!r.removed && r.value === r.original) {
        // 原来就是空值的不带：带空字符串在后端是「删掉」，不带才是原样
        if (r.original !== '') out[r.key] = r.original;
        continue;
      }
      out[r.key] = r.removed ? '' : r.value.trim();
    }
    return out;
  };
  defineExpose({
    hasSchema,
    extrasChanged,
    collect,
    preload: preloadRemoteOptions
  });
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
  .pp-fixed-intro {
    margin: -4px 0 10px;
  }
  .pp-fixed-alert {
    margin-bottom: 12px;
  }
  .pp-fixed-row {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
  }
  .pp-fixed-removed :deep(.el-input__inner) {
    text-decoration: line-through;
  }
  .pp-fixed-warn {
    color: var(--el-color-warning);
  }
</style>

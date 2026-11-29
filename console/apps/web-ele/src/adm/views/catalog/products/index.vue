<!-- 商品管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button @click="openEdit()">{{ $t('新建商品') }}</el-button>
      <el-button type="primary" @click="quickVisible = true">{{
        $t('快速新建')
      }}</el-button>
    </template>
    <div class="prod-layout">
      <!-- 左：分类树 -->
      <kit-card class="prod-cat" :body-style="{ padding: '6px 4px' }">
        <div class="prod-cat-title">{{ $t('商品分类') }}</div>
        <el-scrollbar class="prod-cat-scroll">
          <el-tree
            :data="treeData"
            node-key="id"
            :props="{ label: 'name', children: 'children' }"
            :current-node-key="currentCat"
            :expand-on-click-node="false"
            default-expand-all
            highlight-current
            @node-click="onCatClick"
          />
        </el-scrollbar>
      </kit-card>

      <!-- 右：商品列表 -->
      <kit-card
        class="prod-main"
        :body-style="{ paddingTop: '8px' }"
        :flex-table="true"
      >
        <!-- 渠道插件升级后要重新同步的商品（老财务数量型配置项）：提示 + 一键同步 -->
        <UpstreamResyncBanner v-if="hasUpstream" @synced="reload" />
        <kit-pro-table
          ref="tableRef"
          row-key="id"
          :columns="columns"
          :datasource="datasource"
          :show-overflow-tooltip="true"
          :tools="['size', 'maximized']"
          :pagination="{ pageSize: 20 }"
          cache-key="AdminProductsTable"
        >
          <template #tabs>
            <kit-status-tabs
              v-model="where.status"
              :options="PRODUCT_STATUS"
              @change="reload"
            />
          </template>
          <template #toolbar>
            <el-space wrap>
              <span v-if="currentCatName" class="prod-cur-cat"
                >分类：{{ currentCatName }}</span
              >
              <el-input
                v-model="where.name"
                :placeholder="$t('商品名称')"
                clearable
                style="width: 180px"
                @keyup.enter="reload"
                @clear="reload"
              />
              <el-button type="primary" @click="reload">{{
                $t('查询')
              }}</el-button>
            </el-space>
          </template>
          <template #status="{ row }">
            <el-tag
              size="small"
              :type="(PRODUCT_STATUS[row.status]?.type as any) || 'info'"
            >
              {{
                PRODUCT_STATUS[row.status]?.text ||
                t('未知({v1})', { v1: row.status })
              }}
            </el-tag>
          </template>
          <template #name="{ row }">
            <span>{{ row.name }}</span>
            <el-tag
              v-if="isFollowProduct(row)"
              size="small"
              type="success"
              style="margin-left: 6px"
              >{{ $t('跟随上游') }}</el-tag
            >
          </template>
          <template #action="{ row }">
            <el-link type="primary" :underline="false" @click="openEdit(row)">{{
              $t('编辑')
            }}</el-link>
            <el-divider direction="vertical" />
            <router-link
              class="prod-link"
              :to="'/catalog/products/' + row.id + '/pricing'"
              >{{ $t('计价') }}</router-link
            >
            <el-divider direction="vertical" />
            <router-link
              class="prod-link"
              :to="'/catalog/products/' + row.id + '/specs'"
              >{{ $t('规格') }}</router-link
            >
            <el-divider direction="vertical" />
            <template v-if="isFollowProduct(row)">
              <el-link
                type="primary"
                :underline="false"
                :disabled="syncingSpecs === row.id"
                @click="doResync(row)"
                >{{ $t('同步上游') }}</el-link
              >
              <el-divider direction="vertical" />
            </template>
            <template v-else-if="isUpstreamProduct(row)">
              <el-link
                type="primary"
                :underline="false"
                :disabled="syncingSpecs === row.id"
                @click="doSyncSpecs(row)"
                >{{ $t('同步上游规格') }}</el-link
              >
              <el-divider direction="vertical" />
            </template>
            <!-- 次要操作收进「更多」：一行塞八个链接会被表格截掉，内测客户找不到「删除」 -->
            <el-dropdown @command="(cmd: string) => onRowCommand(cmd, row)">
              <el-link type="primary" :underline="false">{{
                $t('更多')
              }}</el-link>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="addons">{{
                    $t('增值服务')
                  }}</el-dropdown-item>
                  <el-dropdown-item
                    v-if="isFollowProduct(row)"
                    command="markup"
                    >{{ $t('加价规则') }}</el-dropdown-item
                  >
                  <el-dropdown-item command="clone">{{
                    $t('复制')
                  }}</el-dropdown-item>
                  <el-dropdown-item command="delete" divided>
                    <span style="color: var(--el-color-danger)">{{
                      $t('删除')
                    }}</span>
                  </el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </template>
        </kit-pro-table>
      </kit-card>
    </div>

    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑商品') : t('新建商品')"
      width="560px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item :label="$t('商品名称')" prop="name"
          ><el-input v-model="form.name"
        /></el-form-item>
        <el-form-item :label="$t('商品编码')"
          ><el-input
            v-model="form.code"
            :disabled="!!form.id"
            :placeholder="$t('留空自动生成')"
        /></el-form-item>
        <el-form-item :label="$t('分类')" prop="category_id">
          <CategorySelect v-model="form.category_id" :data="categories" />
        </el-form-item>
        <el-form-item :label="$t('资源类型')" prop="resource_type_id">
          <el-select v-model="form.resource_type_id" style="width: 100%">
            <el-option
              v-for="r in resourceTypes"
              :key="r.id"
              :label="r.name"
              :value="r.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('计费类型')" prop="billing_type">
          <el-radio-group v-model="form.billing_type">
            <el-radio-button :value="1">{{ $t('包周期') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('按量') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('一次性') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('上架') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('下架') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('草稿') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('描述')"
          ><el-input v-model="form.description" type="textarea" :rows="2"
        /></el-form-item>

        <!-- 开通参数：按资源类型绑定的 provisioner 动态渲染（组件与快速新建向导共用） -->
        <ProvisionParams
          ref="ppRef"
          :resource-type-id="form.resource_type_id"
          :resource-types="resourceTypes"
          :provisioners="provisioners"
          :params="provisionParams"
        />
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>
    <!-- 快速新建向导：一个弹窗走完 分类/资源类型 → 商品 → 开通参数 → 定价 → 规格 -->
    <!-- 跟随上游：改加价规则 / 转自定价 -->
    <kit-modal
      v-model="markupVisible"
      :title="$t('加价规则') + ' — ' + (markupRow?.name || '')"
      width="560px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('定价基准')">
          <el-radio-group v-model="markupForm.basis">
            <el-radio value="cost">{{ $t('成本价（进货价）') }}</el-radio>
            <el-radio value="standard">{{
              $t('上游标准价（官网价）')
            }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('加价方式')">
          <el-radio-group v-model="markupForm.type">
            <el-radio value="fixed">{{ $t('固定加价') }}</el-radio>
            <el-radio value="percent">{{ $t('比例加价') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('数值')">
          <el-input v-model="markupForm.value" style="width: 160px">
            <template #append>{{
              markupForm.type === 'percent' ? '%' : currencyState.base
            }}</template>
          </el-input>
        </el-form-item>
        <el-form-item :label="$t('取整')">
          <el-select v-model="markupForm.rounding" style="width: 160px">
            <el-option value="cent" :label="$t('保留两位小数')" />
            <el-option value="dime_up" :label="$t('向上取到 0.1')" />
            <el-option value="yuan_up" :label="$t('向上取到整数')" />
          </el-select>
        </el-form-item>
        <kit-text type="placeholder" size="xs">
          {{
            $t(
              '固定加价只加在每个周期的整机价上；比例加价整机价和每个档位的差价都加。保存后按上次同步到的上游价重算，不会去打上游。'
            )
          }}
          <template v-if="markupForm.basis === 'standard'">
            {{
              $t(
                '按上游标准价定价时数值可以是负数表示折扣（如 -10 = 标准价九折）；若上游这次没给标准价会保存失败，先点「同步上游」重新拉一次价。'
              )
            }}
          </template>
        </kit-text>
      </el-form>
      <template #footer>
        <el-popconfirm
          :title="
            $t('转成自定价后价格保留，但不再跟随上游变动，也不能转回来。确定？')
          "
          @confirm="doFollowOff"
        >
          <template #reference>
            <el-button style="float: left" :loading="followOffLoading">{{
              $t('转为自定价')
            }}</el-button>
          </template>
        </el-popconfirm>
        <el-button @click="markupVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="markupSaving" @click="saveMarkup">{{
          $t('保存并重算')
        }}</el-button>
      </template>
    </kit-modal>
    <QuickCreate
      v-model="quickVisible"
      :categories="categoryFlat"
      :resource-types="resourceTypes"
      :provisioners="provisioners"
      @created="onQuickCreated"
    />
    <!-- 增值服务管理 -->
    <kit-modal
      v-model="addonVisible"
      :title="t('增值服务 - {v1}', { v1: addonProduct?.name || '' })"
      width="640px"
    >
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
        :title="
          $t(
            '客户下单时可勾选；随周期项按购买周期数计费，一次性项只收一次；必选项自动计入价格'
          )
        "
      />
      <el-space style="margin-bottom: 10px" wrap>
        <el-input
          v-model="addonForm.name"
          :placeholder="$t('名称')"
          style="width: 150px"
          size="small"
        />
        <el-input
          v-model="addonForm.price"
          :placeholder="$t('价格')"
          style="width: 100px"
          size="small"
        />
        <el-select
          v-model="addonForm.billing_type"
          style="width: 120px"
          size="small"
        >
          <el-option :label="$t('随周期')" :value="1" />
          <el-option :label="$t('一次性')" :value="3" />
        </el-select>
        <el-checkbox v-model="addonForm.required">{{ $t('必选') }}</el-checkbox>
        <el-button
          type="primary"
          size="small"
          :disabled="!addonForm.name.trim() || !addonForm.price"
          @click="saveAddon"
        >
          {{ addonForm.id ? t('保存') : t('添加') }}
        </el-button>
        <el-button v-if="addonForm.id" size="small" @click="resetAddonForm">{{
          $t('取消编辑')
        }}</el-button>
      </el-space>
      <el-table :data="addons" size="small" border>
        <template #empty>
          <el-empty
            :image-size="60"
            :description="$t('该商品还没有增值服务，在上方填写后点“添加”')"
          />
        </template>
        <el-table-column
          prop="name"
          :label="$t('名称')"
          min-width="140"
          show-overflow-tooltip
        />
        <el-table-column
          :label="$t('价格')"
          width="100"
          align="right"
          class-name="num-cell"
        >
          <template #default="{ row }"
            >{{ curSymbol }}{{ fmtMoney(row.price) }}</template
          >
        </el-table-column>
        <el-table-column :label="$t('计费')" width="90" align="center">
          <template #default="{ row }">{{
            row.billing_type === 3 ? t('一次性') : t('随周期')
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('必选')" width="70" align="center">
          <template #default="{ row }"
            ><el-tag v-if="row.required" size="small" type="warning">{{
              $t('必选')
            }}</el-tag
            ><span v-else>-</span></template
          >
        </el-table-column>
        <el-table-column :label="$t('状态')" width="80" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.status === 1"
              @change="(v: any) => toggleAddon(row, !!v)"
            />
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="110" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              @click="editAddon(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="$t('确认删除？')"
              @confirm="removeAddon(row)"
            >
              <template #reference
                ><el-link type="danger" :underline="false">{{
                  $t('删除')
                }}</el-link></template
              >
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, currencyState, loadCurrencies } from '@/utils/currency';
  import { escapeHtml } from '@/utils/markdown';
  loadCurrencies();
  import {
    ref,
    reactive,
    computed,
    onMounted,
    onActivated,
    nextTick
  } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { editionHas } from '#/console/edition';
  // 这两个符号一直被用但从来没 import 过（TS 之前没检查到这个文件）
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListProducts,
    adminCreateProduct,
    adminUpdateProduct,
    adminDeleteProduct,
    adminCloneProduct,
    adminSyncUpstreamSpecs,
    adminResyncUpstream,
    adminSetProductMarkup,
    adminFollowOff,
    type MarkupRule,
    adminListCategories,
    categoryPathList,
    type AdminCategoryNode,
    adminListResourceTypes,
    PRODUCT_STATUS,
    adminListAddons,
    adminSaveAddon,
    adminDeleteAddon
  } from '@/api/smart/admin-catalog';
  import { listPlugins, type PluginItem } from '@/api/smart/admin-system';
  import ProvisionParams from './components/provision-params.vue';
  import QuickCreate from './components/quick-create.vue';
  import UpstreamResyncBanner from './components/upstream-resync-banner.vue';
  import CategorySelect from '@/views/catalog/categories/components/category-select.vue';
  import { fmtTime, fmtMoney } from '@/api/smart/finance';

  defineOptions({ name: 'AdminProducts' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const where = reactive<{
    name?: string;
    status?: number;
    category_id?: number;
  }>({});
  const editVisible = ref(false);
  const saving = ref(false);
  const categories = ref<AdminCategoryNode[]>([]); // 分类树（一级带 children，最多两级）

  // 左侧树数据：置顶“全部商品”虚拟根 + 分类树
  const treeData = computed(() => [
    { id: 0, name: t('全部商品'), children: [] },
    ...categories.value
  ]);
  const currentCat = ref<number>(0);
  // 扁平化分类树（子分类名称为「父 / 子」），供快速创建的下拉与当前分类提示
  const categoryFlat = computed(() => categoryPathList(categories.value));
  const currentCatName = computed(() =>
    currentCat.value
      ? categoryFlat.value.find((c) => c.id === currentCat.value)?.name || ''
      : ''
  );
  // 点击分类节点：过滤右侧商品（“全部商品” id=0 → 清空过滤）。
  // 点一级分类时后端连子分类的商品一起返回，看到的是整组
  const onCatClick = (node: any) => {
    currentCat.value = node.id;
    where.category_id = node.id > 0 ? node.id : undefined;
    reload();
  };
  const resourceTypes = ref<any[]>([]);

  const form = reactive<any>({
    id: 0,
    name: '',
    code: '',
    category_id: undefined,
    resource_type_id: undefined,
    billing_type: 1,
    status: 3,
    description: ''
  });

  // 开通器与商品级开通参数
  const provisioners = ref<PluginItem[]>([]);

  // 增值服务
  const addonVisible = ref(false);
  const addonProduct = ref<any>(null);
  const addons = ref<any[]>([]);
  const addonForm = reactive<any>({
    id: 0,
    name: '',
    price: '',
    billing_type: 1,
    required: false
  });
  const resetAddonForm = () =>
    Object.assign(addonForm, {
      id: 0,
      name: '',
      price: '',
      billing_type: 1,
      required: false
    });
  const loadAddons = async () => {
    if (!addonProduct.value) return;
    addons.value = await adminListAddons(addonProduct.value.id);
  };
  const openAddons = async (row: any) => {
    addonProduct.value = row;
    resetAddonForm();
    addonVisible.value = true;
    loadAddons();
  };
  const saveAddon = () => {
    adminSaveAddon({
      id: addonForm.id || undefined,
      product_id: addonProduct.value?.id,
      name: addonForm.name,
      price: addonForm.price,
      billing_type: addonForm.billing_type,
      required: addonForm.required
    })
      .then(() => {
        KitMessage.success(t('已保存'));
        resetAddonForm();
        loadAddons();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };
  const editAddon = (row: any) =>
    Object.assign(addonForm, {
      id: row.id,
      name: row.name,
      price: row.price,
      billing_type: row.billing_type,
      required: row.required
    });
  const toggleAddon = (row: any, on: boolean) =>
    adminSaveAddon({
      id: row.id,
      name: row.name,
      price: row.price,
      billing_type: row.billing_type,
      required: row.required,
      status: on ? 1 : 2
    })
      .then(loadAddons)
      .catch((e: Error) => KitMessage.error(e.message));
  const removeAddon = (row: any) =>
    adminDeleteAddon(row.id)
      .then(loadAddons)
      .catch((e: Error) => KitMessage.error(e.message));
  const provisionParams = reactive<Record<string, string>>({});
  const ppRef = ref<any>(null);
  /** 商品编码自动生成：名称里的字母数字 + 时间戳 36 进制，保证唯一且可读 */
  const autoProductCode = (name: string) => {
    const base =
      (name || 'p')
        .replace(/[^a-zA-Z0-9]+/g, '')
        .toLowerCase()
        .slice(0, 20) || 'p';
    return `${base}_${Date.now().toString(36)}`;
  };
  const rules: FormRules = {
    name: [{ required: true, message: t('请输入名称'), trigger: 'blur' }],
    category_id: [
      { required: true, message: t('请选择分类'), trigger: 'change' }
    ],
    resource_type_id: [
      { required: true, message: t('请选择资源类型'), trigger: 'change' }
    ]
  };

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    {
      prop: 'name',
      label: t('名称'),
      minWidth: 150,
      showOverflowTooltip: true,
      slot: 'name'
    },
    {
      prop: 'code',
      label: t('编码'),
      minWidth: 110,
      showOverflowTooltip: true
    },
    {
      prop: 'category_name',
      label: t('分类'),
      minWidth: 180,
      showOverflowTooltip: true,
      formatter: (r: any) => r.category_name || '-'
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
      label: t('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 次要动作已经收进「更多」，一行最多五个（上游商品多一个「同步上游规格」），280 够放。
      // 固定在右侧，窗口再窄也不会被横向滚动条带走。
      width: 280,
      align: 'center',
      fixed: 'right',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListProducts({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const quickVisible = ref(false);
  const onQuickCreated = () => {
    reloadOptions();
    reload();
  };
  /**
   * 上游对接（转售、跟随定价、同步上游）只进商业版：社区版里这些按钮、标签和提示都不出现
   * （isUpstreamProduct / isFollowProduct 在社区版里恒为假）
   */
  const hasUpstream = editionHas('upstream');
  /** 转售商品才有「同步上游规格」：本地商品的配置是自己配的，没有上游可拉 */
  const isUpstreamProduct = (row: any) => {
    if (!hasUpstream) return false;
    const p = row?.provision_params || {};
    return !!(p.upstream_product_id || p.upstream_pid);
  };
  const syncingSpecs = ref(0);
  /** 从上游拉可选配置项重建本地规格，并写回 spec_map；覆盖式，已下单实例的快照不受影响 */
  const doSyncSpecs = (row: any) => {
    syncingSpecs.value = row.id;
    adminSyncUpstreamSpecs(row.id)
      .then((d: any) => {
        // 规格之外还会按上游价把档位写成计价项（成本价）；没写成的原因在 warnings 里，
        // 不给运营看到的话，购买页选 16 核价格不变，他只会觉得计价坏了
        const priced = Number(d?.priced ?? 0);
        const warnings: string[] = Array.isArray(d?.warnings) ? d.warnings : [];
        let msg = t('已从上游同步 {v1} 项规格', { v1: d?.synced ?? 0 });
        // 上游的组合规则（魔方云「高级规则」）一并同步，在「规格」页的「组合规则」页签里看
        if (Number(d?.rules ?? 0) > 0) {
          msg += t('、{n} 条组合规则', { n: d.rules });
        }
        if (priced > 0) {
          msg += t(
            '，并按上游价生成 {n} 项档位计价（成本价）。改售价：在本列表点该商品的「计价」→ 打开方案 → 「计价项」；下面提示里「需手填」的项也在那里填单价。',
            {
              n: priced
            }
          );
        }
        if (warnings.length) {
          ElMessageBox.alert(
            `<div style="line-height:1.7">${msg}<ul style="margin:8px 0 0;padding-left:18px">${warnings
              .map((w) => `<li>${escapeHtml(w)}</li>`)
              .join('')}</ul></div>`,
            t('同步上游规格'),
            { dangerouslyUseHTMLString: true, type: 'warning' }
          );
        } else {
          KitMessage.success(msg);
        }
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (syncingSpecs.value = 0));
  };

  // ---------- 跟随上游 ----------
  const followStateOf = (row: any) => row?.extra?.upstream_follow;
  const isFollowProduct = (row: any) =>
    hasUpstream && followStateOf(row)?.mode === 'follow';

  const describeChange = (c: any) => {
    const where =
      c.kind === 'cycle'
        ? t('基础价')
        : `${c.spec_name}${c.value ? ' ' + c.value : ''}`;
    return `${c.cycle_name} · ${where}：${c.old || '-'} → ${c.new}`;
  };

  /** 重同步：先拿差异清单给运营看，确认了才写。没有差异也要问一句——规格是要刷新的 */
  const doResync = async (row: any) => {
    syncingSpecs.value = row.id;
    try {
      const d: any = await adminResyncUpstream(row.id, false);
      const changes: any[] = d?.changes || [];
      const lines = changes.slice(0, 30).map(describeChange);
      if (changes.length > 30)
        lines.push(t('…共 {n} 处变化', { n: changes.length }));
      const warnings: string[] = d?.warnings || [];
      // 上游组合规则的变化（null = 这次没读到规则，原有规则不动）
      const ruleDiff = d?.rules;
      const ruleLines: string[] = ruleDiff
        ? [
            ...(ruleDiff.added || []).map((x: string) =>
              t('新增规则：{r}', { r: x })
            ),
            ...(ruleDiff.removed || []).map((x: string) =>
              t('删除规则：{r}', { r: x })
            )
          ]
        : [];
      // 规格名/档位名/警告都是上游返回的文本，拼 HTML 前必须转义
      const html = [
        changes.length
          ? `<div style="margin-bottom:6px">${escapeHtml(t('售价将有 {n} 处变化：', { n: changes.length }))}</div>`
          : `<div style="margin-bottom:6px">${escapeHtml(t('价格与上游一致，将只刷新规格档位。'))}</div>`,
        lines.length
          ? `<div style="max-height:260px;overflow:auto;font-size:13px">${lines.map((l) => `<div>${escapeHtml(String(l))}</div>`).join('')}</div>`
          : '',
        ruleLines.length
          ? `<div style="margin:8px 0 4px">${escapeHtml(t('组合规则有 {n} 处变化：', { n: ruleLines.length }))}</div><div style="max-height:200px;overflow:auto;font-size:13px">${ruleLines.map((l) => `<div>${escapeHtml(l)}</div>`).join('')}</div>`
          : '',
        warnings.length
          ? `<div style="margin-top:8px;color:var(--el-color-warning)">${warnings.map((w) => `<div>${escapeHtml(String(w))}</div>`).join('')}</div>`
          : ''
      ].join('');
      await ElMessageBox.confirm(html, t('同步上游'), {
        dangerouslyUseHTMLString: true,
        confirmButtonText: t('确认写入'),
        cancelButtonText: t('取消')
      });
      const r: any = await adminResyncUpstream(row.id, true);
      KitMessage.success(
        t('已同步：{s} 项规格，{n} 处价格更新', {
          s: r?.specs ?? 0,
          n: (r?.changes || []).length
        }) +
          (r?.rules
            ? t('，组合规则 {n} 处变化', {
                n: (r.rules.added || []).length + (r.rules.removed || []).length
              })
            : '')
      );
      reload();
    } catch (e: any) {
      if (e !== 'cancel' && e?.message) KitMessage.error(e.message);
    } finally {
      syncingSpecs.value = 0;
    }
  };

  const markupVisible = ref(false);
  const markupSaving = ref(false);
  const markupRow = ref<any>(null);
  const markupForm = reactive<MarkupRule>({
    type: 'fixed',
    value: '0',
    rounding: 'cent',
    basis: 'cost'
  });
  const openMarkup = (row: any) => {
    markupRow.value = row;
    const m = followStateOf(row)?.markup || {};
    Object.assign(markupForm, {
      type: m.type || 'fixed',
      value: String(m.value ?? '0'),
      rounding: m.rounding || 'cent',
      // 基准要原样回填：丢了它，保存一次就把"按官网价九折"悄悄改回"按进货价加价"
      basis: m.basis === 'standard' ? 'standard' : 'cost'
    });
    markupVisible.value = true;
  };
  const saveMarkup = () => {
    if (!markupRow.value) return;
    if (!Number.isFinite(Number(markupForm.value))) {
      KitMessage.error(t('加价数值不是数字'));
      return;
    }
    if (markupForm.basis !== 'standard' && !(Number(markupForm.value) >= 0)) {
      KitMessage.error(t('加价数值须为非负数'));
      return;
    }
    markupSaving.value = true;
    adminSetProductMarkup(markupRow.value.id, { ...markupForm })
      .then((r: any) => {
        KitMessage.success(
          t('已重算：{n} 处价格更新', { n: (r?.changes || []).length })
        );
        markupVisible.value = false;
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (markupSaving.value = false));
  };
  const followOffLoading = ref(false);
  const doFollowOff = () => {
    if (!markupRow.value || followOffLoading.value) return;
    followOffLoading.value = true;
    adminFollowOff(markupRow.value.id)
      .then(() => {
        KitMessage.success(t('已转为自定价'));
        markupVisible.value = false;
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (followOffLoading.value = false));
  };

  /** 「更多」下拉的命令分发 */
  const onRowCommand = (cmd: string, row: any) => {
    if (cmd === 'addons') openAddons(row);
    else if (cmd === 'markup') openMarkup(row);
    else if (cmd === 'clone') doClone(row);
    else if (cmd === 'delete') {
      ElMessageBox.confirm(t('确认删除该商品？'), t('提示'), {
        type: 'warning',
        confirmButtonText: t('删除'),
        cancelButtonText: t('取消')
      })
        .then(() => doDelete(row))
        .catch(() => {});
    }
  };

  /** 复制商品：连定价方案、规格模板、开通参数一起拷，副本下架；复制完直接打开编辑改名改价 */
  const doClone = (row: any) => {
    adminCloneProduct(row.id)
      .then((d: any) => {
        KitMessage.success(
          t('已复制为「{v1}（副本）」，默认下架', { v1: row.name })
        );
        reload();
        const id = Number(d?.id);
        if (id) {
          adminListProducts({ page: 1, limit: 1, id })
            .then((r: any) => r.list?.[0] && openEdit(r.list[0]))
            .catch(() => {});
        }
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };

  const openEdit = (row?: any) => {
    reloadOptions();
    // 先清空旧参数
    Object.keys(provisionParams).forEach((k) => delete provisionParams[k]);
    if (row) {
      Object.assign(form, {
        id: row.id,
        name: row.name,
        code: row.code,
        category_id: row.category_id,
        resource_type_id: row.resource_type_id,
        billing_type: row.billing_type || 1,
        status: row.status,
        description: row.description || ''
      });
      // 回填已存的开通参数
      const saved = row.provision_params || {};
      Object.keys(saved).forEach(
        (k) => (provisionParams[k] = String(saved[k]))
      );
    } else {
      Object.assign(form, {
        id: 0,
        name: '',
        code: '',
        category_id: undefined,
        resource_type_id: undefined,
        billing_type: 1,
        status: 3,
        description: ''
      });
    }
    editVisible.value = true;
    // 预拉动态选项（编辑同一资源类型时 watch 不触发，这里兜底回显标签）
    nextTick(() => ppRef.value?.preload?.());
  };

  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      // 编码可不填：按名称拼一个（去空格的名称 + 短随机），客户看不到，只要唯一
      if (!form.code) form.code = autoProductCode(form.name);
      const body: any = {
        name: form.name,
        code: form.code,
        category_id: form.category_id,
        resource_type_id: form.resource_type_id,
        billing_type: form.billing_type,
        status: form.status,
        description: form.description || undefined
      };
      // 仅当所选资源类型有开通器时提交开通参数
      if (ppRef.value?.hasSchema) {
        body.provision_params = ppRef.value.collect();
      }
      const p = form.id
        ? adminUpdateProduct(form.id, body)
        : adminCreateProduct(body);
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
    adminDeleteProduct(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  // 分类 / 资源类型 / 开通插件的选项。页签是 keep-alive 的：去分类页新建一个分类
  // 再切回来，onMounted 不会再跑，下拉里就永远没有新分类——所以每次页签重新激活
  // 和每次打开编辑弹窗都重新拉一遍（都是 ≤100 条的小列表）。
  const reloadOptions = () => {
    adminListCategories({ page: 1, limit: 100 })
      .then((d) => (categories.value = d.list))
      .catch(() => {});
    adminListResourceTypes({ page: 1, limit: 100 })
      .then((d) => (resourceTypes.value = d.list))
      .catch(() => {});
    listPlugins('provisioner')
      .then((l) => (provisioners.value = l))
      .catch(() => {});
  };
  onMounted(reloadOptions);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) reloadOptions();
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  .prod-layout {
    display: flex;
    gap: 12px;
    height: 100%;
    align-items: stretch;
  }
  .prod-cat {
    flex: 0 0 220px;
    width: 220px;
    max-width: 220px;
    display: flex;
    flex-direction: column;
    overflow: hidden;

    // kit-card 的 body 默认不是 flex 容器，不给它撑高就限不住 el-scrollbar，
    // 分类多的时候整棵树会直接画到卡片外面去
    :deep(.kit-card__body) {
      flex: 1;
      min-height: 0;
      display: flex;
      flex-direction: column;
      overflow: hidden;
    }
  }
  .prod-cat-title {
    padding: 8px 12px 10px;
    font-size: 14px;
    font-weight: 600;
  }
  .prod-cat-scroll {
    flex: 1;
    min-height: 0;
  }
  .prod-main {
    flex: 1;
    min-width: 0;
  }
  // 窄屏下 220px 固定侧栏会把表格压到一百多像素，改为上下堆叠（同 market/buy）
  @media (max-width: 900px) {
    .prod-layout {
      flex-direction: column;
    }
    .prod-cat {
      flex: none;
      width: 100%;
      max-width: none;

      :deep(.kit-card__body) {
        flex: none;
      }
    }
    .prod-cat-scroll {
      flex: none;
      max-height: 180px;
    }
  }
  .prod-cur-cat {
    margin-right: 4px;
    font-size: 13px;
    color: #6a7181;
  }
  // 操作列里的 router-link 要和同排的 el-link 视觉一致（含 hover 反馈）
  .prod-link {
    color: var(--el-color-primary);
    transition: color 0.2s;

    &:hover {
      text-decoration: underline;
    }
  }
</style>

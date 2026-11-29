<!-- 商品分类 / 云资源类型（管理端） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <!-- 两张表用 v-if 切换，切过去时新表自己会加载，不用再手动 reload -->
      <el-tabs v-model="tab">
        <el-tab-pane :label="$t('商品分类')" name="category" />
        <el-tab-pane :label="$t('云资源类型')" name="restype" />
      </el-tabs>
      <!-- 商品分类：最多两级的树表，整棵树一次拉完不分页 -->
      <kit-pro-table
        v-if="tab === 'category'"
        ref="tableRef"
        row-key="id"
        :columns="catColumns"
        :datasource="catDatasource"
        :pagination="false"
        :default-expand-all="true"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminCat_category"
      >
        <template #toolbar>
          <el-button type="success" @click="openEdit()">{{
            $t('新建分类')
          }}</el-button>
          <kit-text type="placeholder" size="sm" style="margin-left: 10px">
            {{ $t('分类最多两级，商品可挂在任一级；排序数字越小越靠前') }}
          </kit-text>
        </template>
        <template #catName="{ row }">
          <span class="cat-name">
            <img
              v-if="isImg(row.icon)"
              :src="row.icon"
              class="cat-icon"
              alt=""
            />
            <span>{{ row.name }}</span>
            <el-tag
              v-if="row.badge"
              size="small"
              effect="plain"
              round
              :disable-transitions="true"
              >{{ row.badge }}</el-tag
            >
          </span>
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">{{
            row.status === 1 ? t('启用') : t('停用')
          }}</el-tag>
        </template>
        <template #action="{ row }">
          <template v-if="!row.parent_id">
            <el-link
              type="primary"
              :underline="false"
              @click="openEdit(undefined, row)"
              >{{ $t('添加子分类') }}</el-link
            >
            <el-divider direction="vertical" />
          </template>
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{
            $t('编辑')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm :title="$t('确认删除？')" @confirm="doDelete(row)">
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
        ref="tableRef"
        row-key="id"
        :columns="rtColumns"
        :datasource="rtDatasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminCat_restype"
      >
        <template #toolbar>
          <el-button type="success" @click="openEdit()">{{
            $t('新建资源类型')
          }}</el-button>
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
          <el-popconfirm :title="$t('确认删除？')" @confirm="doDelete(row)">
            <template #reference
              ><el-link type="danger" :underline="false">{{
                $t('删除')
              }}</el-link></template
            >
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>

    <kit-modal
      v-model="editVisible"
      :title="
        (form.id ? t('编辑') : t('新建')) +
        (isCat() ? t('分类') : t('资源类型'))
      "
      width="520px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="90px">
        <el-form-item v-if="isCat()" :label="$t('上级分类')">
          <el-select
            v-model="form.parent_id"
            clearable
            :disabled="form.hasChildren"
            :placeholder="$t('无（作为一级分类）')"
            style="width: 100%"
          >
            <el-option
              v-for="c in parentOptions"
              :key="c.id"
              :label="c.name"
              :value="c.id"
            />
          </el-select>
          <kit-text type="placeholder" size="xs" style="display: block">
            {{
              form.hasChildren
                ? $t('该分类下已有子分类，不能再挂到其它分类下')
                : $t('只能选一级分类：分类最多两级')
            }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('名称')" prop="name"
          ><el-input v-model="form.name"
        /></el-form-item>
        <el-form-item :label="$t('编码')"
          ><el-input
            v-model="form.code"
            :disabled="!!form.id"
            :placeholder="$t('留空自动生成')"
        /></el-form-item>
        <template v-if="isCat()">
          <el-form-item :label="$t('角标')">
            <el-input
              v-model="form.badge"
              :maxlength="8"
              show-word-limit
              clearable
              :placeholder="$t('如：不限流、高防护（选填）')"
            />
            <kit-text type="placeholder" size="xs" style="display: block">
              {{ $t('显示在购买页分类名称后面的小标签') }}
            </kit-text>
          </el-form-item>
          <el-form-item :label="$t('图标')">
            <SiteImageField
              v-model="form.icon"
              :height="72"
              :placeholder="$t('上传图标（如地区旗帜，选填）')"
              style="width: 100%"
            />
          </el-form-item>
        </template>
        <el-form-item :label="$t('排序')">
          <el-input-number v-model="form.sort_order" />
          <kit-text
            type="placeholder"
            size="xs"
            style="display: block; width: 100%"
          >
            {{ $t('数字越小越靠前') }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('启用') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('停用') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="!isCat()" :label="$t('开通器')">
          <el-select v-model="form.provisioner_type" style="width: 100%">
            <el-option
              value="manual"
              :label="$t('手动 / 状态流转（不自动创建资源）')"
            />
            <el-option
              v-for="p in provisioners"
              :key="p.name"
              :value="p.name"
              :label="`${p.title}（${p.name}）`"
            />
          </el-select>
          <kit-text type="placeholder" size="xs" style="display: block">
            {{ $t('该资源类型的商品，支付成功后用哪个开通器真实创建资源') }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('描述')"
          ><el-input v-model="form.description" type="textarea" :rows="2" />
          <kit-text
            v-if="isCat()"
            type="placeholder"
            size="xs"
            style="display: block"
          >
            {{ $t('显示在购买页分类标题下方的一句话介绍') }}
          </kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListCategories,
    adminCreateCategory,
    adminUpdateCategory,
    adminDeleteCategory,
    adminListResourceTypes,
    adminCreateResourceType,
    adminUpdateResourceType,
    adminDeleteResourceType,
    type AdminCategoryNode
  } from '@/api/smart/admin-catalog';
  import { fmtTime } from '@/api/smart/finance';
  import { listPlugins } from '@/api/smart/admin-system';
  import SiteImageField from '@/views/site/design/components/image-field.vue';

  defineOptions({ name: 'AdminCategories' });

  const { t } = useI18n();

  const tab = ref('category');
  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const editVisible = ref(false);
  const saving = ref(false);
  const emptyForm = () => ({
    id: 0,
    parent_id: undefined as number | undefined,
    /** 编辑的分类下已有子分类：不能再改上级（否则成了三级） */
    hasChildren: false,
    name: '',
    code: '',
    badge: '',
    icon: '',
    sort_order: 0,
    status: 1,
    description: '',
    provisioner_type: 'manual'
  });
  const form = reactive(emptyForm());
  const provisioners = ref<any[]>([]);
  /** 当前分类树（一级带 children），给「上级分类」下拉用 */
  const catTree = ref<AdminCategoryNode[]>([]);
  const rules: FormRules = {
    name: [{ required: true, message: t('请输入名称'), trigger: 'blur' }]
  };

  const isImg = (v?: string) => !!v && /^(https?:\/\/|\/)/i.test(v);

  /** 两张表共用的尾部列：状态 / 创建时间 / 操作 */
  const tailColumns = (actionWidth: number): Columns => [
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
      width: actionWidth,
      align: 'center',
      slot: 'action'
    }
  ];
  const catColumns = computed<Columns>(() => [
    { columnKey: 'name', label: t('名称'), minWidth: 220, slot: 'catName' },
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'code', label: t('编码'), minWidth: 140 },
    { prop: 'description', label: t('描述'), minWidth: 180 },
    { prop: 'sort_order', label: t('排序'), width: 80, align: 'center' },
    ...tailColumns(200)
  ]);
  const rtColumns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'name', label: t('名称'), minWidth: 160 },
    { prop: 'code', label: t('编码'), minWidth: 140 },
    { prop: 'sort_order', label: t('排序'), width: 80, align: 'center' },
    ...tailColumns(130)
  ]);

  const isCat = () => tab.value === 'category';
  const catDatasource: DatasourceFunction = async () => {
    try {
      const d = await adminListCategories({});
      catTree.value = d.list;
      return d.list;
    } catch (e: any) {
      KitMessage.error(e.message);
      return [];
    }
  };
  const rtDatasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListResourceTypes({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  /** 上级分类候选：只有一级分类（最多两级），不含自己 */
  const parentOptions = computed(() =>
    catTree.value.filter((c) => !c.parent_id && c.id !== form.id)
  );

  const loadProvisioners = () =>
    listPlugins('provisioner')
      .then((l) => (provisioners.value = l))
      .catch(() => {});
  /** row = 编辑；parent = 在该一级分类下「添加子分类」 */
  const openEdit = (row?: any, parent?: AdminCategoryNode) => {
    if (!isCat() && !provisioners.value.length) loadProvisioners();
    Object.assign(form, emptyForm());
    if (row)
      Object.assign(form, {
        id: row.id,
        parent_id: row.parent_id || undefined,
        hasChildren: !!row.children?.length,
        name: row.name,
        code: row.code,
        badge: row.badge || '',
        icon: row.icon || '',
        sort_order: row.sort_order || 0,
        status: row.status,
        description: row.description || '',
        provisioner_type: row.provisioner_type || 'manual'
      });
    else if (parent) form.parent_id = parent.id;
    editVisible.value = true;
  };
  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      let body: Record<string, unknown>;
      if (isCat()) {
        // 描述/角标/图标都带上（空串 = 清空），否则清掉的值存不回去
        body = {
          name: form.name,
          code: form.code,
          parent_id: form.parent_id || 0,
          badge: form.badge.trim(),
          icon: form.icon || '',
          sort_order: form.sort_order,
          status: form.status,
          description: form.description || ''
        };
      } else {
        body = {
          name: form.name,
          code: form.code,
          sort_order: form.sort_order,
          status: form.status,
          description: form.description || undefined,
          provisioner_type: form.provisioner_type || 'manual'
        };
      }
      const create = isCat() ? adminCreateCategory : adminCreateResourceType;
      const update = isCat() ? adminUpdateCategory : adminUpdateResourceType;
      const p = form.id ? update(form.id, body) : create(body);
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
    (isCat() ? adminDeleteCategory : adminDeleteResourceType)(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
</script>

<style lang="scss" scoped>
  .cat-name {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    vertical-align: middle;
  }
  .cat-icon {
    width: 20px;
    height: 20px;
    object-fit: contain;
    border-radius: 3px;
  }
</style>

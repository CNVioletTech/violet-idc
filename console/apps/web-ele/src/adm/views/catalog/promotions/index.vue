<!-- 营销活动（管理端）：限时折扣，与会员/代理折扣取更优 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
        :title="$t('活动价与会员/代理折扣取更优（不叠乘）；是否生效由“启用 + 时间窗”共同决定；商品范围留空=全场')"
      />
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminPromotionsTable"
      >
        <template #toolbar>
          <el-button type="success" @click="openEdit()">{{ $t('新建活动') }}</el-button>
        </template>
        <template #discount="{ row }">
          <span class="promo-discount">{{
            (Number(row.discount) * 10).toFixed(1)
          }}</span>
          <span class="promo-discount-unit">{{ $t('折') }}</span>
        </template>
        <template #active="{ row }">
          <el-tag size="small" :type="row.active ? 'success' : 'info'">{{
            row.active
              ? '生效中'
              : row.status === 1
                ? t('未开始或已结束') : t('已停用')
          }}</el-tag>
        </template>
        <template #scope="{ row }">
          <el-tag
            v-if="!row.product_ids?.length"
            size="small"
            type="warning"
            effect="plain"
            >{{ $t('全场') }}</el-tag
          >
          <span v-else>{{ row.product_ids.length }} 个商品</span>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)"
            >{{ $t('编辑') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm :title="$t('确认删除该活动？')" @confirm="doDelete(row)">
            <template #reference
              ><el-link type="danger" :underline="false"
                >{{ $t('删除') }}</el-link
              ></template
            >
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>

    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑活动') : t('新建活动')"
      width="560px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('活动名称')" required
          ><el-input v-model="form.name"
        /></el-form-item>
        <el-form-item :label="$t('折扣(折)')" required>
          <el-input-number
            v-model="form.discountZhe"
            :min="0.1"
            :max="9.9"
            :precision="1"
            :step="0.5"
          />
        </el-form-item>
        <el-form-item :label="$t('活动时间')" required>
          <el-date-picker
            v-model="form.range"
            type="datetimerange"
            range-separator="至"
            start-placeholder="开始"
            end-placeholder="结束"
            value-format="YYYY-MM-DD HH:mm:ss"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item :label="$t('适用商品')">
          <el-select
            v-model="form.product_ids"
            multiple
            filterable
            clearable
            :placeholder="$t('留空=全场')"
            style="width: 100%"
          >
            <el-option
              v-for="p in products"
              :key="p.id"
              :label="p.name"
              :value="p.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('活动文案')"
          ><el-input
            v-model="form.banner_text"
            :placeholder="$t('如: 限时8折')"
            maxlength="40"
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
        <el-button type="primary" :disabled="!canSave" @click="submit"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import { adminListProducts } from '@/api/smart/admin-catalog';

  defineOptions({ name: 'AdminPromotions' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const products = ref<any[]>([]);
  const editVisible = ref(false);
  const form = reactive<any>({
    id: 0,
    name: '',
    discountZhe: 8,
    range: [],
    product_ids: [],
    banner_text: '',
    status: 1
  });

  const canSave = computed(() => form.name.trim() && form.range?.length === 2);

  const columns = computed<Columns>(() => [
    { prop: 'name', label: t('活动名称'), minWidth: 150 },
    {
      columnKey: 'discount',
      label: t('折扣'),
      slot: 'discount',
      width: 90,
      align: 'center'
    },
    {
      columnKey: 'scope',
      label: t('适用范围'),
      width: 100,
      align: 'center',
      slot: 'scope'
    },
    { prop: 'starts_at', label: t('开始时间'), width: 160, className: 'num-cell' },
    { prop: 'ends_at', label: t('结束时间'), width: 160, className: 'num-cell' },
    {
      columnKey: 'active',
      label: t('状态'),
      slot: 'active',
      width: 130,
      align: 'center'
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 110,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/promotions');
      const list =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
      return { list, count: list.length };
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.();

  const openEdit = (row?: any) => {
    if (row)
      Object.assign(form, {
        id: row.id,
        name: row.name,
        discountZhe: Number(row.discount) * 10,
        range: [row.starts_at, row.ends_at],
        product_ids: row.product_ids || [],
        banner_text: row.banner_text,
        status: row.status
      });
    else
      Object.assign(form, {
        id: 0,
        name: '',
        discountZhe: 8,
        range: [],
        product_ids: [],
        banner_text: '',
        status: 1
      });
    editVisible.value = true;
  };

  const submit = async () => {
    const body = {
      id: form.id || undefined,
      name: form.name,
      discount: (form.discountZhe / 10).toFixed(4),
      product_ids: form.product_ids,
      starts_at: form.range[0],
      ends_at: form.range[1],
      banner_text: form.banner_text,
      status: form.status
    };
    const r = await request.post<ApiResult<any>>('/v1/admin/promotions', body);
    if (r.data.code === 0) {
      KitMessage.success(t('已保存'));
      editVisible.value = false;
      reload();
    } else KitMessage.error(r.data.message);
  };
  const doDelete = async (row: any) => {
    const r = await request.delete<ApiResult<any>>(
      `/v1/admin/promotions/${row.id}`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已删除'));
      reload();
    } else KitMessage.error(r.data.message);
  };

  // 页签 keep-alive：新建商品后切回来 onMounted 不再跑，下拉里没有新商品 → 重新激活时再拉
  const loadProducts = () =>
    adminListProducts({ page: 1, limit: 200 })
      .then((d: any) => (products.value = d.list || []))
      .catch(() => {});
  onMounted(loadProducts);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) loadProducts();
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  // 折扣是这张表最该被一眼看到的数
  .promo-discount {
    font-size: 15px;
    font-weight: 600;
    color: var(--el-color-danger);
    font-variant-numeric: tabular-nums;
  }
  .promo-discount-unit {
    margin-left: 2px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
</style>

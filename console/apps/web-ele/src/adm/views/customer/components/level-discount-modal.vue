<!-- 等级的商品/分类专属折扣：会员等级与代理等级共用 -->
<template>
  <kit-modal
    :model-value="modelValue"
    :title="t('「{v1}」商品折扣', { v1: level?.name || '' })"
    width="760px"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-alert
      type="info"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    >
      {{ $t('未单独设置的商品按等级默认折扣') }}
      <b>{{ zhe(level?.discount) }}</b>
      {{
        $t(
          '计算。取值优先级：商品专属 > 所属分类 > 等级默认；折扣填 10 折表示该商品不参与折扣。'
        )
      }}
      {{
        $t(
          '给一级分类设的折扣对其子分类同样生效，子分类单独设了的以子分类为准。'
        )
      }}
    </el-alert>
    <el-table :data="rows" v-loading="loading" size="small" border>
      <el-table-column :label="$t('类型')" width="110">
        <template #default="{ row }">
          <el-select
            v-model="row.target_type"
            @change="row.target_id = undefined"
          >
            <el-option :label="$t('商品')" :value="1" />
            <el-option :label="$t('分类')" :value="2" />
          </el-select>
        </template>
      </el-table-column>
      <el-table-column :label="$t('商品 / 分类')" min-width="260">
        <template #default="{ row }">
          <el-select
            v-if="row.target_type === 1"
            v-model="row.target_id"
            filterable
            :placeholder="t('选择商品')"
            style="width: 100%"
          >
            <el-option
              v-for="o in products"
              :key="o.id"
              :label="o.name"
              :value="o.id"
            />
          </el-select>
          <!-- 分类最多两级：选一级分类 = 连同它的子分类；子分类单独设了的以子分类为准 -->
          <CategorySelect
            v-else
            v-model="row.target_id"
            :data="categories"
            :placeholder="t('选择分类')"
          />
        </template>
      </el-table-column>
      <el-table-column :label="$t('折扣(折)')" width="170">
        <template #default="{ row }">
          <el-input-number
            v-model="row.zhe"
            :min="0.1"
            :max="10"
            :step="0.5"
            :precision="2"
            controls-position="right"
            style="width: 100%"
          />
        </template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="70" align="center">
        <template #default="{ $index }">
          <el-link
            type="danger"
            :underline="false"
            @click="rows.splice($index, 1)"
            >{{ $t('删除') }}</el-link
          >
        </template>
      </el-table-column>
      <template #empty>
        <el-empty
          :image-size="50"
          :description="$t('还没有专属折扣，全部按等级默认折扣')"
        />
      </template>
    </el-table>
    <div style="margin-top: 10px">
      <el-button size="small" @click="addRow(1)">{{
        $t('添加商品')
      }}</el-button>
      <el-button size="small" @click="addRow(2)">{{
        $t('添加分类')
      }}</el-button>
    </div>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">{{
        $t('取消')
      }}</el-button>
      <el-button type="primary" :loading="saving" @click="save">{{
        $t('保存')
      }}</el-button>
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { ref, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    listLevelDiscounts,
    saveLevelDiscounts,
    type LevelKind,
    type LevelDiscountItem
  } from '@/api/smart/level-discounts';
  import {
    adminListProducts,
    adminListCategories,
    type AdminCategoryNode
  } from '@/api/smart/admin-catalog';
  import CategorySelect from '@/views/catalog/categories/components/category-select.vue';

  const props = defineProps<{
    modelValue: boolean;
    kind: LevelKind;
    level?: { id: number; name: string; discount?: string } | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'saved'): void;
  }>();
  const { t } = useI18n();

  interface Row {
    target_type: 1 | 2;
    target_id?: number;
    zhe: number;
  }
  const rows = ref<Row[]>([]);
  const loading = ref(false);
  const saving = ref(false);
  const products = ref<{ id: number; name: string }[]>([]);
  /** 分类树（一级带 children），选择器里一级、二级都能选 */
  const categories = ref<AdminCategoryNode[]>([]);

  /** 折扣率 → 折（0.85 → 8.5） */
  const zhe = (rate?: string) => {
    const r = Number(rate);
    return !r || r >= 1
      ? t('不打折')
      : (r * 10).toFixed(2).replace(/\.?0+$/, '') + ' ' + t('折');
  };

  const addRow = (type: 1 | 2) =>
    rows.value.push({ target_type: type, zhe: 10 });

  const loadOptions = async () => {
    if (products.value.length && categories.value.length) return;
    // 商品和分类量都不大（几百级），一次拉完在前端筛选，不做远程搜索
    const [p, c] = await Promise.all([
      adminListProducts({ page: 1, limit: 1000 }),
      adminListCategories({ page: 1, limit: 500 })
    ]);
    products.value = (p.list || []).map((x: any) => ({
      id: x.id,
      name: x.name
    }));
    categories.value = c.list || [];
  };

  const load = async () => {
    if (!props.level) return;
    loading.value = true;
    try {
      await loadOptions();
      const list = await listLevelDiscounts(props.kind, props.level.id);
      rows.value = list.map((i) => ({
        target_type: i.target_type,
        target_id: i.target_id,
        zhe: Math.round(Number(i.discount) * 1000) / 100
      }));
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };

  const save = async () => {
    if (!props.level) return;
    const items: LevelDiscountItem[] = [];
    for (const r of rows.value) {
      if (!r.target_id) {
        KitMessage.warning(t('有一行还没选择商品或分类'));
        return;
      }
      items.push({
        target_type: r.target_type,
        target_id: r.target_id,
        discount: (r.zhe / 10).toFixed(4)
      });
    }
    saving.value = true;
    try {
      await saveLevelDiscounts(props.kind, props.level.id, items);
      KitMessage.success(t('已保存'));
      emit('saved');
      emit('update:modelValue', false);
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };

  watch(
    () => props.modelValue,
    (v) => {
      if (v) load();
    }
  );
</script>

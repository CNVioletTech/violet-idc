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
    <load-gate-notice
      :failed="gate.failed.value"
      :reason="gate.error.value"
      @retry="load"
    />
    <!-- 商品、分类目录取不到只影响下拉：折扣照常显示、能改能删，只是加不了新的 -->
    <el-alert
      v-if="catalogError"
      type="warning"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    >
      {{ catalogError }}
      <el-button link type="primary" @click="loadOptions">{{
        $t('重试')
      }}</el-button>
    </el-alert>
    <el-table :data="rows" v-loading="gate.loading.value" size="small" border>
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
              v-for="o in productOptions"
              :key="o.id"
              :label="o.name"
              :value="o.id"
            />
          </el-select>
          <!-- 分类最多两级：选一级分类 = 连同它的子分类；子分类单独设了的以子分类为准 -->
          <CategorySelect
            v-else
            v-model="row.target_id"
            :data="categoryOptions"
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
        <!-- 没取到时不能写「还没有专属折扣」：会让人以为没配过 -->
        <el-empty
          :image-size="50"
          :description="
            gate.ready.value
              ? $t('还没有专属折扣，全部按等级默认折扣')
              : $t('折扣还没取到')
          "
        />
      </template>
    </el-table>
    <div style="margin-top: 10px">
      <el-button
        size="small"
        :disabled="!gate.canSave.value"
        @click="addRow(1)"
        >{{ $t('添加商品') }}</el-button
      >
      <el-button
        size="small"
        :disabled="!gate.canSave.value"
        @click="addRow(2)"
        >{{ $t('添加分类') }}</el-button
      >
    </div>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">{{
        $t('取消')
      }}</el-button>
      <el-button
        type="primary"
        :loading="saving"
        :disabled="!gate.canSave.value"
        @click="save"
        >{{ $t('保存') }}</el-button
      >
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { confirmEmptyReplace } from '#/utils/confirm-empty';
  import { createLoadGate } from '#/utils/load-gate';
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
  const saving = ref(false);
  const products = ref<{ id: number; name: string }[]>([]);
  /** 分类树（一级带 children），选择器里一级、二级都能选 */
  const categories = ref<AdminCategoryNode[]>([]);
  /** 商品、分类目录没取到时的说明（空 = 都取到了）。只影响下拉，不拦保存 */
  const catalogError = ref('');

  /*
   * 保存是整份替换：交上去什么，这个等级就只剩什么。所以折扣一定要先取到才让存（闸门）。
   * 以前取之前不清表格：先看过「钻石」、再打开「普通」时没取到，表格里还是钻石的折扣，
   * 一点保存就按普通等级存进去了。闸门里留着的是这个等级取回来的那份。
   */
  const gate = createLoadGate<LevelDiscountItem[]>({
    onBlocked: (why) => KitMessage.error(why || t('数据没取到，不能保存'))
  });

  /** 目录没取到时，已有的折扣行用接口带回来的名字顶上，不至于只显示一个编号 */
  const loadedOf = (type: 1 | 2) =>
    (gate.data.value || [])
      .filter((i) => i.target_type === type)
      .map((i) => ({
        id: i.target_id,
        name: i.target_name || `#${i.target_id}`
      }));
  const productOptions = computed(() =>
    products.value.length ? products.value : loadedOf(1)
  );
  const categoryOptions = computed<AdminCategoryNode[]>(() =>
    categories.value.length
      ? categories.value
      : loadedOf(2).map((c) => ({
          ...c,
          parent_id: 0,
          code: '',
          sort_order: 0,
          status: 1
        }))
  );

  /** 折扣率 → 折（0.85 → 8.5） */
  const zhe = (rate?: string) => {
    const r = Number(rate);
    return !r || r >= 1
      ? t('不打折')
      : (r * 10).toFixed(2).replace(/\.?0+$/, '') + ' ' + t('折');
  };

  const addRow = (type: 1 | 2) =>
    rows.value.push({ target_type: type, zhe: 10 });

  /*
   * 商品、分类目录各取各的，取不到的那个只影响它自己的下拉，不连累折扣取数：
   * 以前和取折扣写在同一段里，角色没有商品查看权限时折扣永远取不到。
   */
  const loadOptions = async () => {
    // 商品和分类量都不大（几百级），一次拉完在前端筛选，不做远程搜索
    const [p, c] = await Promise.allSettled([
      products.value.length
        ? null
        : adminListProducts({ page: 1, limit: 1000 }),
      categories.value.length
        ? null
        : adminListCategories({ page: 1, limit: 500 })
    ]);
    const failed: string[] = [];
    if (p.status === 'fulfilled') {
      if (p.value) {
        products.value = (p.value.list || []).map((x: any) => ({
          id: x.id,
          name: x.name
        }));
      }
    } else {
      failed.push(
        t('商品列表没取到（{v1}），下拉里选不到商品', {
          v1: p.reason?.message || t('加载失败')
        })
      );
    }
    if (c.status === 'fulfilled') {
      if (c.value) categories.value = c.value.list || [];
    } else {
      failed.push(
        t('分类列表没取到（{v1}），下拉里选不到分类', {
          v1: c.reason?.message || t('加载失败')
        })
      );
    }
    catalogError.value = failed.length
      ? failed.join('；') + '。' + t('已有的折扣照常能改、能删。')
      : '';
  };

  const load = async () => {
    const level = props.level;
    if (!level) return;
    // 先清空：取不到时表格里不能还摆着上一个等级的折扣
    rows.value = [];
    loadOptions();
    const r = await gate.load(() => listLevelDiscounts(props.kind, level.id));
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    if (r.status !== 'ok') return;
    rows.value = r.data.map((i) => ({
      target_type: i.target_type,
      target_id: i.target_id,
      zhe: Math.round(Number(i.discount) * 1000) / 100
    }));
  };

  const save = async () => {
    if (!props.level) return;
    if (!gate.assertReady()) return;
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
    // 取回来有、现在一条都不剩：是真要清空还是手滑，先问一次；确认了才带清空标记
    const loaded = gate.data.value?.length ?? 0;
    const sure = await confirmEmptyReplace(
      loaded,
      items.length,
      t(
        '这次保存会把「{v2}」现有的 {v1} 条商品折扣全部删掉，之后这些商品都按这个等级的默认折扣算。确定要清空吗？',
        { v1: loaded, v2: props.level.name || '' }
      )
    );
    if (sure === null) return;
    saving.value = true;
    try {
      await saveLevelDiscounts(props.kind, props.level.id, items, sure);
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
      if (v) {
        load();
      } else {
        // 关掉以后：没回来的请求回来也不算数，表格清掉
        gate.reset();
        rows.value = [];
      }
    }
  );
</script>

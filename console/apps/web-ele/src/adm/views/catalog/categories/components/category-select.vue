<!--
  商品分类选择（分类最多两级）：下拉里按树展示，选中后输入框显示「父 / 子」全称，
  搜索也按全称匹配（搜「十堰」能找到「大陆云 / 十堰」）。
  一级、二级都能选：商品可以直接挂在一级分类上。
-->
<template>
  <el-tree-select
    :model-value="modelValue ?? undefined"
    :data="options"
    node-key="id"
    :props="{ label: 'path', children: 'children' }"
    check-strictly
    default-expand-all
    filterable
    :multiple="multiple"
    :collapse-tags="multiple"
    :collapse-tags-tooltip="multiple"
    :clearable="clearable"
    :placeholder="placeholder ?? t('选择分类')"
    class="ele-fluid"
    :popper-options="{ strategy: 'fixed' }"
    @update:model-value="onUpdate"
  >
    <template #default="{ data: node }">{{ node.name }}</template>
  </el-tree-select>
</template>

<script lang="ts" setup>
  import { computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import {
    categoryTreeOptions,
    type AdminCategoryNode
  } from '@/api/smart/admin-catalog';

  defineOptions({ name: 'CategorySelect' });

  const props = withDefaults(
    defineProps<{
      modelValue?: number | number[] | null;
      /** 分类树（adminListCategories 的 list） */
      data: AdminCategoryNode[];
      multiple?: boolean;
      clearable?: boolean;
      placeholder?: string;
    }>(),
    { multiple: false, clearable: false }
  );

  const emit = defineEmits<{
    (e: 'update:modelValue', value: number | number[] | undefined): void;
    (e: 'change', value: number | number[] | undefined): void;
  }>();

  const { t } = useI18n();
  const options = computed(() => categoryTreeOptions(props.data));

  const onUpdate = (v: number | number[] | undefined) => {
    emit('update:modelValue', v);
    emit('change', v);
  };
</script>

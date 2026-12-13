<script lang="ts" setup>
import { computed } from 'vue';

import { t } from '#/console/i18n';

/** 列表底部的翻页条：共几条、上一页、下一页 */
const props = defineProps<{ limit: number; page: number; total: number }>();
const emit = defineEmits<{ 'update:page': [number] }>();

const pages = computed(() => Math.max(1, Math.ceil(props.total / props.limit)));
</script>

<template>
  <footer class="pgr">
    <span>{{ t('共 {n} 条', { n: total }) }}</span>
    <span class="sp"></span>
    <template v-if="pages > 1">
      <button
        class="sc-btn sc-btn--sm"
        :disabled="page <= 1"
        type="button"
        @click="emit('update:page', page - 1)"
      >
        {{ t('上一页') }}
      </button>
      <span>{{ t('第 {page} / {pages} 页', { page, pages }) }}</span>
      <button
        class="sc-btn sc-btn--sm"
        :disabled="page >= pages"
        type="button"
        @click="emit('update:page', page + 1)"
      >
        {{ t('下一页') }}
      </button>
    </template>
  </footer>
</template>

<style scoped>
.pgr {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  padding: 12px 16px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
  border-top: 1px solid var(--sc-split);
}

.sp {
  flex: 1;
}
</style>

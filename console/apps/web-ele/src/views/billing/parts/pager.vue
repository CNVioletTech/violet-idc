<script lang="ts" setup>
import { computed } from 'vue';

/** 列表底部的翻页条：共几条、上一页、下一页 */
const props = defineProps<{ limit: number; page: number; total: number }>();
const emit = defineEmits<{ 'update:page': [number] }>();

const pages = computed(() => Math.max(1, Math.ceil(props.total / props.limit)));
</script>

<template>
  <footer class="pgr">
    <span>共 {{ total }} 条</span>
    <span class="sp"></span>
    <template v-if="pages > 1">
      <button
        class="sc-btn sc-btn--sm"
        :disabled="page <= 1"
        type="button"
        @click="emit('update:page', page - 1)"
      >
        上一页
      </button>
      <span>第 {{ page }} / {{ pages }} 页</span>
      <button
        class="sc-btn sc-btn--sm"
        :disabled="page >= pages"
        type="button"
        @click="emit('update:page', page + 1)"
      >
        下一页
      </button>
    </template>
  </footer>
</template>

<style scoped>
.pgr {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 10px 12px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  border-top: 1px solid hsl(var(--border));
}

.sp {
  flex: 1;
}
</style>

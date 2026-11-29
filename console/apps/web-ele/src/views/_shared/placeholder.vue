<script lang="ts" setup>
import { computed } from 'vue';
import { useRoute } from 'vue-router';

import { Page } from '@vben/common-ui';

/** 还没从旧控制台迁过来的页面先用它占位，保证菜单和九宫格里的每一项都点得开 */
const route = useRoute();
const title = computed(() => String(route.meta.title ?? ''));
</script>

<template>
  <Page :title="title">
    <div class="placeholder">
      <p class="placeholder-title">「{{ title }}」还在迁移</p>
      <p>这一页暂时请到旧版控制台使用，迁移完成后这里会直接可用。</p>
    </div>
  </Page>
</template>

<style scoped>
.placeholder {
  padding: 56px 16px;
  color: hsl(var(--muted-foreground));
  text-align: center;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.placeholder-title {
  margin-bottom: 6px;
  font-size: 16px;
  font-weight: 600;
  color: hsl(var(--foreground));
}
</style>

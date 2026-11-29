<script lang="ts" setup>
import { useRoute } from 'vue-router';

/**
 * 客户端里沿用旧页面的那几页（用量记录、推广返佣、我的合同等）的外框：
 * 补上和其它页面一样的标题栏，里面放旧页面本身。
 */
const route = useRoute();
</script>

<template>
  <div class="lg">
    <header class="pg-head lg-head">
      <h1>{{ route.meta.title }}</h1>
    </header>
    <slot></slot>
  </div>
</template>

<style scoped>
/* 旧页面自己带 16px 的四周留白，标题栏对齐到同一条线上 */
.lg-head {
  padding: 16px 16px 0;
  margin-bottom: -4px;
}
</style>

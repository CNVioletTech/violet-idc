<script lang="ts" setup>
import { useRoute } from 'vue-router';

/** 还没迁到新版的管理后台页面。迁一个少一个，全部迁完后删掉这个文件 */
const route = useRoute();
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ route.meta.title }}</h1>
    </header>
    <section class="sc-card pg-empty">
      <p>这个页面还在迁移中</p>
      <p class="sc-small">
        新版管理后台正在逐页迁移，这一页暂时请到旧版后台操作。
      </p>
    </section>
  </div>
</template>

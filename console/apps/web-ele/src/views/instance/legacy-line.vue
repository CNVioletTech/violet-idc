<script lang="ts" setup>
import { onMounted } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { legacyLinePath, loadLines } from '#/console/lines';

/**
 * 2.5 时的旧地址 /rt-<资源类型ID>/…（收藏的链接、旧的站内信、操作记录里的跳转）：
 * 那时一个开通渠道（资源类型）一条线，现在按业务分了，换成这个渠道现在所在业务线的地址，
 * 后面的部分（/instances/123、/activities?instance=…）原样带上。
 * 找不到对应的业务线时：实例详情交给 /instances/:id 去查，其余回总览。
 */
const route = useRoute();
const router = useRouter();

onMounted(async () => {
  await loadLines();
  const to = legacyLinePath(route.path) ?? '/overview';
  router.replace({ hash: route.hash, path: to, query: route.query });
});
</script>

<template>
  <div v-loading="true" class="pg"></div>
</template>

<style scoped>
.pg {
  min-height: 240px;
}
</style>

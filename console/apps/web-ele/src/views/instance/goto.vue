<script lang="ts" setup>
import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { listHostBriefs } from '#/api/instance';
import { firstLine, lineGroups, loadLines } from '#/console/lines';

/**
 * 只知道实例 ID、不知道它在哪条产品线时的入口（/instances/:id）：
 * 查出这台实例的资源类型，跳到那条产品线下面的详情页。
 * 续费管理、支付完成这些页面只有实例 ID，链接都指到这里。
 * 不带 ID（/instances）就去第一条产品线的实例列表。
 *
 * 查不出产品线（主机信息取不到，或者那条线被后台设成不显示）时落到第一条产品线下面：
 * 详情页是按 ID 取数的，挂在哪条线下面都能看，只是菜单高亮的位置不对。
 */
const route = useRoute();
const router = useRouter();
const stuck = ref(false);

onMounted(async () => {
  await loadLines();
  const id = Number(route.params.id) || 0;
  const fallback = firstLine('vm') ?? firstLine();
  if (!id) {
    if (fallback) router.replace(`/${fallback.key}/instances`);
    else stuck.value = true;
    return;
  }
  let key = '';
  try {
    const [brief] = await listHostBriefs([id]);
    const rt = brief?.resource_type_id;
    key =
      lineGroups.value.find((g) => rt && g.resourceTypeId === rt)?.key ?? '';
  } catch {
    /* 用兜底的那条线 */
  }
  key ||= fallback?.key ?? '';
  if (key) router.replace(`/${key}/instances/${id}`);
  else stuck.value = true;
});
</script>

<template>
  <div v-loading="!stuck" class="pg">
    <section v-if="stuck" class="sc-card pg-empty">
      <p>没有可以查看实例的产品线</p>
      <p class="sc-small">可能还没有购买过产品，或者对应的产品线已经下线。</p>
      <RouterLink class="sc-btn" to="/overview">回到总览</RouterLink>
    </section>
  </div>
</template>

<style scoped>
.pg {
  min-height: 240px;
}
</style>

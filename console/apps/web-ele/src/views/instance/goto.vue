<script lang="ts" setup>
import type { HostBrief } from '#/api/instance';

import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { listHostBriefs, listInstances } from '#/api/instance';
import { t } from '#/console/i18n';
import { firstLine, lineByKey, lineGroups, loadLines } from '#/console/lines';

/**
 * 只知道实例 ID、不知道它在哪条业务线时的入口（/instances/:id）：
 * 查出这台实例归哪条业务线，跳到那条线下面的详情页。
 * 续费管理、开通结果页这些页面只有实例 ID，链接都指到这里。
 *
 * 不带 ID（/instances）：去客户最近买的那台所在的业务线的实例列表；
 * 一台都没有时去第一条有东西的线，再没有就去第一条云服务器类的线。
 *
 * 查不出业务线（主机信息取不到，或者那条线被后台设成不显示）时落到兜底的那条线下面：
 * 详情页是按 ID 取数的，挂在哪条线下面都能看，只是菜单高亮的位置不对。
 */
const route = useRoute();
const router = useRouter();
const stuck = ref(false);

/** 主机信息里的业务线：新后端直接给 key；2.5 的后端只给资源类型 ID，按旧 key 找 */
function lineOfBrief(b?: HostBrief) {
  const g =
    lineByKey(b?.product_line) ??
    (b?.resource_type_id ? lineByKey(`rt-${b.resource_type_id}`) : undefined);
  return g?.instanceLine ? g : undefined;
}

/** 不带 ID 时去哪条线：最近买的那台所在的线 */
async function defaultLine() {
  try {
    const { list } = await listInstances({
      exclude_terminated: true,
      limit: 1,
      page: 1,
    });
    const it = list[0];
    if (it) {
      const own = lineByKey(it.product_line);
      if (own?.instanceLine) return own;
      const [brief] = await listHostBriefs([it.id]);
      const found = lineOfBrief(brief);
      if (found) return found;
    }
  } catch {
    /* 用下面的兜底 */
  }
  return (
    lineGroups.value.find((g) => g.instanceLine && (g.count ?? 0) > 0) ??
    firstLine('vm') ??
    firstLine()
  );
}

onMounted(async () => {
  await loadLines();
  const id = Number(route.params.id) || 0;
  if (!id) {
    const line = await defaultLine();
    if (line) router.replace(`/${line.key}/instances`);
    else stuck.value = true;
    return;
  }
  let key = '';
  try {
    const [brief] = await listHostBriefs([id]);
    key = lineOfBrief(brief)?.key ?? '';
  } catch {
    /* 用兜底的那条线 */
  }
  key ||= (firstLine('vm') ?? firstLine())?.key ?? '';
  if (key) router.replace(`/${key}/instances/${id}`);
  else stuck.value = true;
});
</script>

<template>
  <div v-loading="!stuck" class="pg">
    <section v-if="stuck" class="sc-card pg-empty">
      <p>{{ t('没有可以查看实例的业务') }}</p>
      <p class="sc-small">
        {{ t('可能还没有购买过产品，或者对应的业务已经下线。') }}
      </p>
      <RouterLink class="sc-btn" to="/overview">
        {{ t('回到总览') }}
      </RouterLink>
    </section>
  </div>
</template>

<style scoped>
.pg {
  min-height: 240px;
}
</style>

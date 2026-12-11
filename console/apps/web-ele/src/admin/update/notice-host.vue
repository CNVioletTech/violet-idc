<script setup lang="ts">
import type { UpdateCheck } from '#/adm/api/smart/update';

import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { checkUpdate, getUpdateBadge } from '#/adm/api/smart/update';
import { hasPermission } from '#/admin/kit';

import {
  NOTICE_AUTHORITIES,
  pickNotice,
  rememberLater,
  setUpdateIntent,
  UPDATE_PATH,
} from './notice';
import NoticeDialog from './notice-dialog.vue';

/**
 * 挂在管理后台外壳上（layouts/basic.vue）：外壳挂上时（登录后、整页刷新后）看一次要不要弹「新版本发布」，
 * 规则见 notice.ts。点了按钮：
 *  - 稍后处理 / 右上角关闭 / Esc：这个版本今天不再弹；
 *  - 查看完整更新日志：去在线更新页，完整的更新说明（含历史）直接展开；
 *  - 立即升级：去在线更新页并弹出原来的升级确认——升级会重启服务，确认这一步不能省。
 *  后两个也算今天看过，这个版本今天不再弹（不然确认框里点了取消，之后每次刷新都再弹一次）。
 * 要在线更新页做的事交代在 updateIntent 里（见 notice.ts），不放在地址上。
 */
const route = useRoute();
const router = useRouter();
const data = ref<null | UpdateCheck>(null);
const open = ref(false);

onMounted(async () => {
  const d = await pickNotice({
    badge: getUpdateBadge,
    can: () => hasPermission(NOTICE_AUTHORITIES),
    check: checkUpdate,
    path: route.path,
  });
  // 等结果的这几秒里管理员可能已经自己点进了在线更新页
  if (!d || route.path === UPDATE_PATH) return;
  data.value = d;
  open.value = true;
});

function later() {
  if (data.value?.info?.version) rememberLater(data.value.info.version);
  open.value = false;
}
function go(intent: 'log' | 'upgrade') {
  if (data.value?.info?.version) rememberLater(data.value.info.version);
  open.value = false;
  setUpdateIntent(intent);
  router.push(UPDATE_PATH);
}
</script>

<template>
  <NoticeDialog
    v-if="data"
    v-model="open"
    :data="data"
    @later="later"
    @log="go('log')"
    @upgrade="go('upgrade')"
  />
</template>

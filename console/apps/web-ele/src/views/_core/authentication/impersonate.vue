<script lang="ts" setup>
import { onMounted } from 'vue';
import { useRoute } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { COOKIE_SESSION_MARK } from '#/api/request';
import { forgetActor, markImpersonating } from '#/console/actor';
import { leaveGuestTab } from '#/console/guest';
import { t } from '#/console/i18n';
import { markSiteAuthed, setLoginModeForTab } from '#/console/mode';
import { appUrl } from '#/utils/app-url';

/**
 * 「以该客户登录」的落地页（管理后台 → 客户端）。
 *
 * 管理员在租户详情点「以该客户登录」后，后端已经把客户端的登录 Cookie 发下来了
 * （和管理员的 Cookie 是两份，可以并存）。这里只做两件事：
 * 把这个标签页的身份切成客户端，然后整页重新进入。
 *
 * 必须整页刷新：新标签页会复制来源标签页的会话存储，这一页加载时是按管理员身份
 * 生成的菜单和路由，不刷新的话进去的还是后台。
 * 身份只改这个标签页的，管理员回到后台标签页再开新页仍然是后台。
 */
const route = useRoute();
const username = String(route.query.u ?? '');

onMounted(() => {
  setLoginModeForTab('user');
  leaveGuestTab();
  // 后端发下的是客户的登录 Cookie：官网页头也按「客户登录着」画
  markSiteAuthed(true);
  // 清掉从来源后台标签页复制过来的身份与「刚切换账号」记录，避免 60 秒内新开代登录页误弹「账号已切换」
  forgetActor();
  // 记下这个浏览器里的客户登录是代登录来的：客户端外壳挂一条横幅写明现在是谁（layouts/widgets/actor-bar.vue）
  markImpersonating(username);
  useAccessStore().setAccessToken(COOKIE_SESSION_MARK);
  // 客户端的登录 Cookie 要是没发成功，重新进入后会被送去登录页
  const target = appUrl('/');
  window.location.replace(target);
  // 哈希路由下上面只改了 # 后面的部分，页面不会重新加载，要手动刷新
  if (target.includes('#')) window.location.reload();
});
</script>

<template>
  <div class="imp">
    <p>{{ t('正在以客户身份进入控制台…') }}</p>
    <p v-if="username" class="sc-muted">
      {{ t('客户账号：{name}', { name: username }) }}
    </p>
  </div>
</template>

<style scoped>
.imp {
  display: grid;
  place-content: center;
  min-height: 100vh;
  text-align: center;
}
</style>

import type { Recordable, UserInfo } from '@vben/types';

import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { preferences } from '@vben/preferences';
import { resetAllStores, useAccessStore, useUserStore } from '@vben/stores';

import { defineStore } from 'pinia';

import { getAccessCodesApi, getUserInfoApi, loginApi, logoutApi } from '#/api';
import { requestClient } from '#/api/request';
import { leaveGuestTab, mergeCartAfterLogin } from '#/console/guest';
import { cartEndpointOf } from '#/console/guest-cart';
import {
  isAdminMode,
  loginPathOf,
  markSiteAuthed,
  readRedirect,
} from '#/console/mode';

export const useAuthStore = defineStore('auth', () => {
  const accessStore = useAccessStore();
  const userStore = useUserStore();
  const router = useRouter();

  const loginLoading = ref(false);

  /**
   * 异步处理登录操作
   * Asynchronously handle the login process
   * @param params 登录表单数据
   */
  async function authLogin(
    params: Recordable<any>,
    onSuccess?: () => Promise<void> | void,
  ) {
    // 异步处理用户登录操作并获取 accessToken
    let userInfo: null | UserInfo = null;
    try {
      loginLoading.value = true;
      const { accessToken } = await loginApi(params);

      // 如果成功获取到 accessToken
      if (accessToken) {
        // 将 accessToken 存储到 accessStore 中
        accessStore.setAccessToken(accessToken);
        // 这个标签页之前要是按访客对待的，现在不是了
        leaveGuestTab();
        // 客户登录：官网页头下次直接按「登录着」画，不先闪一下访客样式
        if (!isAdminMode()) markSiteAuthed(true);

        // 获取用户信息并存储到 accessStore 中
        const [fetchUserInfoResult, accessCodes] = await Promise.all([
          fetchUserInfo(),
          getAccessCodesApi(),
        ]);

        userInfo = fetchUserInfoResult;

        userStore.setUserInfo(userInfo);
        accessStore.setAccessCodes(accessCodes);

        // 客户登录：登录前放进本地购物车的东西（商品、域名）并到服务端
        if (!isAdminMode()) {
          await mergeCartAfterLogin((line) =>
            requestClient.post(cartEndpointOf(line), line, {
              silent: true,
            } as any),
          );
        }

        if (accessStore.loginExpired) {
          accessStore.setLoginExpired(false);
        } else {
          onSuccess
            ? await onSuccess?.()
            : await router.push(
                userInfo.homePath || preferences.app.defaultHomePath,
              );
        }
      }
    } finally {
      loginLoading.value = false;
    }

    return {
      userInfo,
    };
  }

  async function logout(redirect: boolean = true) {
    // 先记下该回哪个登录页：管理后台回专属入口，客户端回登录页
    const loginPath = loginPathOf();
    const customer = !isAdminMode();
    try {
      await logoutApi();
    } catch {
      // 不做任何处理
    }
    // 客户退出（含登录失效被送回登录页）：官网页头的「登录着」记录一起删掉；管理员退出不动它
    if (customer) markSiteAuthed(false);
    try {
      resetAllStores();
    } catch (error) {
      // 有一个仓库清不掉（比如 setup 写法的仓库没带 $reset，开发模式下会抛错）：
      // 不能因此把人卡在页面上。登录标记和用户信息一定清掉，照常回登录页；错误留在控制台里
      console.error('退出登录时有仓库没清掉：', error);
      accessStore.$reset();
      userStore.$reset();
    }
    accessStore.setLoginExpired(false);

    // 回登录页带上当前路由地址。已经在登录页上（并发的请求接连报登录过期）就沿用它原来的，
    // 不把登录页自己套进 redirect 里
    const current = router.currentRoute.value;
    const back = readRedirect(current.fullPath);
    await router.replace({
      path: loginPath,
      query: redirect && back ? { redirect: back } : {},
    });
  }

  async function fetchUserInfo() {
    const userInfo = await getUserInfoApi();
    userStore.setUserInfo(userInfo);
    return userInfo;
  }

  function $reset() {
    loginLoading.value = false;
  }

  return {
    $reset,
    authLogin,
    fetchUserInfo,
    loginLoading,
    logout,
  };
});

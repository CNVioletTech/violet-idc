import { createApp, watchEffect } from 'vue';

import { registerAccessDirective } from '@vben/access';
import { registerLoadingDirective } from '@vben/common-ui';
import { preferences } from '@vben/preferences';
import { initStores } from '@vben/stores';
import '@vben/styles';
import '@vben/styles/ele';

import { useTitle } from '@vueuse/core';
import { ElLoading } from 'element-plus';

import { $t, setupI18n } from '#/locales';

import { initComponentAdapter } from './adapter/component';
import { initSetupVbenForm } from './adapter/form';
import { t } from './admin/kit/i18n';
import { rememberApp } from './admin/setup';
import App from './app.vue';
import { isAdminMode } from './console/mode';
import { router } from './router';

// 放在 Vben 的样式之后：同优先级的选择器靠先后顺序盖过去
import './styles/console.css';

async function bootstrap(namespace: string) {
  // 初始化组件适配器
  await initComponentAdapter();

  // 初始化表单组件
  await initSetupVbenForm();

  // // 设置弹窗的默认配置
  // setDefaultModalProps({
  //   fullscreenButton: false,
  // });
  // // 设置抽屉的默认配置
  // setDefaultDrawerProps({
  //   zIndex: 2000,
  // });
  const app = createApp(App);
  // 管理后台的全局组件按需安装（第一次进后台页面时），这里先记下应用实例
  rememberApp(app);

  // 注册Element Plus提供的v-loading指令
  app.directive('loading', ElLoading.directive);

  // 注册Vben提供的v-loading和v-spinning指令
  registerLoadingDirective(app, {
    loading: false, // Vben提供的v-loading指令和Element Plus提供的v-loading指令二选一即可，此处false表示不注册Vben提供的v-loading指令
    spinning: 'spinning',
  });

  // 国际化 i18n 配置
  await setupI18n(app);

  // 配置 pinia-tore
  await initStores(app, { namespace });

  // 安装权限指令
  registerAccessDirective(app);

  // 初始化 tippy
  const { initTippy } = await import('@vben/common-ui/es/tippy');
  initTippy(app);

  // 配置路由及路由守卫
  app.use(router);

  // 配置Motion插件
  const { MotionPlugin } = await import('@vben/plugins/motion');
  app.use(MotionPlugin);

  // 动态更新标题
  watchEffect(() => {
    if (preferences.app.dynamicTitle) {
      const routeTitle = router.currentRoute.value.meta?.title;
      // 客户端切成英文时，后面那截「控制台」也跟着换（后台的站名由 admin/shell/look.ts 管，不动）
      const appName = isAdminMode()
        ? preferences.app.name
        : t(preferences.app.name);
      // 页面名：登录后的路由生成菜单时已经换过语言；访客页的路由（console/guest.ts）没走那一步，这里再过一遍词表
      const pageName = routeTitle
        ? isAdminMode()
          ? $t(routeTitle)
          : t($t(routeTitle))
        : '';
      const pageTitle = (pageName ? `${pageName} - ` : '') + appName;
      useTitle(pageTitle);
    }
  });

  app.mount('#app');
}

export { bootstrap };

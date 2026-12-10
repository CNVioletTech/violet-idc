import { initPreferences } from '@vben/preferences';
import { unmountGlobalLoading } from '@vben/utils';

import { adminPreferences, startAdminLook } from './admin/shell/look';
import { isAdminMode } from './console/mode';
import { overridesPreferences } from './preferences';

/**
 * 应用初始化完成之后再进行页面加载渲染
 */
async function initApplication() {
  // name用于指定项目唯一标识
  // 用于区分不同项目的偏好设置以及存储数据的key前缀以及其他一些需要隔离的数据
  const env = import.meta.env.PROD ? 'prod' : 'dev';
  const appVersion = import.meta.env.VITE_APP_VERSION;
  const namespace = `${import.meta.env.VITE_APP_NAMESPACE}-${appVersion}-${env}`;

  // app偏好设置初始化。这个标签页是管理后台的话，用经典版样式的那套（admin/shell/look.ts），
  // 免得先按客户端的样子画出来再变
  const admin = isAdminMode();
  await initPreferences({
    namespace,
    overrides: admin ? adminPreferences() : overridesPreferences,
  });
  if (admin) startAdminLook();

  // 启动应用并挂载
  // vue应用主要逻辑及视图
  const { bootstrap } = await import('./bootstrap');
  await bootstrap(namespace);

  // 移除并销毁loading
  unmountGlobalLoading();
}

initApplication();

import type { RouteRecordRaw } from 'vue-router';

import { legacyPage } from '../core';

/**
 * 客户和管理员登录后都能进的页面。
 */
const routes: RouteRecordRaw[] = [
  // 第三方应用授权确认页：别的系统用本站账号登录时跳到这里，登录后确认授权。
  // 没登录的会先被送去登录，登录完回到这里
  {
    component: legacyPage('oauth/authorize'),
    meta: {
      hideInMenu: true,
      hideInTab: true,
      noBasicLayout: true,
      title: '授权确认',
    },
    name: 'OAuthAuthorize',
    path: '/oauth/authorize',
  },
];

export default routes;

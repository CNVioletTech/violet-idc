/**
 * 管理后台页面的基础组件和小工具。
 *
 * 旧管理后台是在一套商业组件库上写的，那套库不能随开源版分发；
 * 页面实际只用到其中十几个组件和几个函数，这里是自己写的替代实现。
 * 组件以 kit- 为前缀全局注册（见 install），页面模板里直接用。
 */
import type { App, Directive } from 'vue';

import { useUserStore } from '@vben/stores';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  KitAlert,
  KitAvatarGroup,
  KitCard,
  KitCountUp,
  KitDot,
  KitDrawer,
  KitDropdown,
  KitEllipsis,
  KitModal,
  KitPage,
  KitQrCodeSvg,
  KitStatusTabs,
  KitTable,
  KitTabs,
  KitText,
  KitTooltip,
} from './basic';
import { t } from './i18n';
import KitProTable from './pro-table.vue';

import './theme.css';
import './kit.css';

export * from './art';
export * from './chart-theme';
export * from './i18n';
export * from './icons';
export * from './tree';
export type * from './types';

/** 页面常把后端返回的 message 直接传进来，可能是空的 */
type MessageOption = Record<string, any> | string | undefined;

/** 旧页面常写 { message, plain: true }；这里统一成后台的提示样式 */
const normalize = (option: MessageOption) =>
  typeof option === 'object' && option !== null
    ? option
    : { message: option || t('操作失败') };

/** 页面顶部的轻提示 */
export const KitMessage = {
  closeAll: () => ElMessage.closeAll(),
  error: (o: MessageOption) =>
    ElMessage.error({ grouping: true, ...normalize(o) }),
  info: (o: MessageOption) => ElMessage.info(normalize(o)),
  /** 一直显示到手动关闭的「处理中」提示，返回的对象调 close() 关闭 */
  loading: (o: MessageOption) =>
    ElMessage.info({ duration: 0, icon: undefined, ...normalize(o) }),
  success: (o: MessageOption) => ElMessage.success(normalize(o)),
  warning: (o: MessageOption) => ElMessage.warning(normalize(o)),
};

export const useMessage = (_options?: unknown) => KitMessage;
export const useMessageBox = (_options?: unknown) => ElMessageBox;

/** 当前管理员有没有这些权限点（全部都有才算）。权限点在登录时放进了 roles */
export function hasPermission(value?: null | string | string[]): boolean {
  if (!value || value.length === 0) return true;
  const owned = useUserStore().userInfo?.roles ?? [];
  if (owned.includes('super_admin')) return true;
  return (Array.isArray(value) ? value : [value]).every((v) =>
    owned.includes(v),
  );
}

/** 当前管理员是不是超级管理员（角色编码 super_admin，登录时和权限点一起放进了 roles） */
export function isSuperAdmin(): boolean {
  return (useUserStore().userInfo?.roles ?? []).includes('super_admin');
}

/** v-permission="'admin:orders:post'"：没有这个权限点就不渲染这个元素 */
const permission: Directive<HTMLElement, string | string[] | undefined> = {
  mounted(el, binding) {
    if (!hasPermission(binding.value)) el.remove();
  },
};

const components = {
  KitAlert,
  KitAvatarGroup,
  KitCard,
  KitCountUp,
  KitDot,
  KitDrawer,
  KitDropdown,
  KitEllipsis,
  KitModal,
  KitPage,
  KitProTable,
  KitQrCodeSvg,
  KitStatusTabs,
  KitTable,
  KitTabs,
  KitText,
  KitTooltip,
};

export function installKit(app: App) {
  for (const [name, comp] of Object.entries(components))
    app.component(name, comp);
  app.directive('permission', permission);
}

export {
  KitAlert,
  KitAvatarGroup,
  KitCard,
  KitCountUp,
  KitDot,
  KitDrawer,
  KitDropdown,
  KitEllipsis,
  KitModal,
  KitPage,
  KitProTable,
  KitQrCodeSvg,
  KitStatusTabs,
  KitTable,
  KitTabs,
  KitText,
  KitTooltip,
};

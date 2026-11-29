import { addIcon, createIconifyIcon } from '@vben-core/icons';

export * from '@vben-core/icons';

/**
 * 全局搜索弹窗底部「Esc 关闭」的按键图标。
 * 原来用的是运行时去 Iconify 公共接口取的 mdi:keyboard-esc；这里画一个键帽加 ESC 字样，登记在本地。
 */
addIcon('svg:keyboard-esc', {
  body: '<g fill="none" stroke="currentColor" stroke-width="1.6"><rect x="2" y="5" width="20" height="14" rx="3"/></g><text x="12" y="15" fill="currentColor" font-family="system-ui,sans-serif" font-size="7" font-weight="700" text-anchor="middle">ESC</text>',
  height: 24,
  width: 24,
});

export const MdiKeyboardEsc = createIconifyIcon('svg:keyboard-esc');

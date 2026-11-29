import type { IconifyIcon, IconifyJSON } from '@iconify/vue/offline';

import {
  addCollection as addOfflineCollection,
  addIcon as addOfflineIcon,
} from '@iconify/vue/offline';

/**
 * 本地登记过的图标名（「前缀:名字」）。
 *
 * Iconify 的离线版没有 listIcons，图标选择器要列出某个前缀下有哪些图标，
 * 就在登记的时候顺手记一份名字。
 */
const registered = new Set<string>();

/** 登记一个图标，之后可以用 <IconifyIcon icon="前缀:名字" /> 渲染 */
function addIcon(name: string, data: IconifyIcon) {
  registered.add(name);
  addOfflineIcon(name, data);
}

/**
 * 登记一整套图标。prefix 不给时用图标集自己的前缀；
 * 给字符串时和 Iconify 一样直接拼在名字前面（要自己带上冒号）。
 */
function addCollection(data: IconifyJSON, prefix?: boolean | string) {
  let head = '';
  if (typeof prefix === 'string') head = prefix;
  else if (prefix !== false && data.prefix) head = `${data.prefix}:`;
  for (const name of [
    ...Object.keys(data.icons ?? {}),
    ...Object.keys(data.aliases ?? {}),
  ]) {
    registered.add(head + name);
  }
  addOfflineCollection(data, prefix);
}

/** 列出登记过的图标名；给了 prefix 只列这个前缀下的。provider 只为兼容旧签名，离线版不用 */
function listIcons(_provider?: string, prefix?: string): string[] {
  const all = [...registered];
  return prefix ? all.filter((n) => n.startsWith(`${prefix}:`)) : all;
}

export { addCollection, addIcon, listIcons };

import type { Component } from 'vue';
import type { RouteRecordRaw } from 'vue-router';

import { defineComponent, h } from 'vue';

/**
 * 侧栏收起成一列时，没有图标的菜单项显示菜单名的第一个字（后台页面大多没有自己的图标，
 * 收起后原来每一项都是同一个默认图标，分不出来）。
 *
 * 做法：给没有图标的页面配一个「字标」组件当图标。它平时不显示（admin/shell/shell.css 里
 * `.adm-text-icon` 默认 display: none），只在收起的菜单（.vben-menu.is-collapse）里显示；
 * 页签、面包屑这些也读路由图标的地方因此不受影响。已经有图标的（工作台、各菜单组）照用原来的。
 * 左侧一列的菜单收起时只剩菜单组的图标；混合菜单、双排菜单时侧栏上排的是页面，收起后靠它分辨。
 * 名字取菜单定制改过以后的（router/guard.ts 在套完菜单定制后调）。
 */
const cache = new Map<string, Component>();

export function textIcon(title: string): Component {
  const ch = [...title.trim()][0] ?? '·';
  let comp = cache.get(ch);
  if (!comp) {
    comp = defineComponent({
      name: 'AdmTextIcon',
      setup() {
        return () =>
          h('span', { 'aria-hidden': 'true', class: 'adm-text-icon' }, ch);
      },
    });
    cache.set(ch, comp);
  }
  return comp;
}

/** 菜单组下面没有图标的页面、自定义链接配上字标 */
export function withTextIcons(routes: RouteRecordRaw[]): RouteRecordRaw[] {
  return routes.map((r) => {
    if (!String(r.name ?? '').startsWith('admin-group:') || !r.children) {
      return r;
    }
    return {
      ...r,
      children: r.children.map((c) =>
        c.meta?.icon || c.meta?.hideInMenu
          ? c
          : ({
              ...c,
              meta: { ...c.meta, icon: textIcon(String(c.meta?.title ?? '')) },
            } as RouteRecordRaw),
      ),
    } as RouteRecordRaw;
  });
}

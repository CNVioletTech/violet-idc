import type { Router } from 'vue-router';

import { defineComponent, h } from 'vue';
import { RouterLink, useRouter } from 'vue-router';

import { routeVisitable } from '#/admin/can-visit';
import { hasPermission } from '#/admin/kit';

/** 当前管理员进不进得去后台的这个地址（tab：合并页里要进的那个页签）。规则见 admin/can-visit.ts */
export function canVisit(router: Router, path: string, tab?: string): boolean {
  return routeVisitable(router, path, tab, hasPermission);
}

/**
 * 链到后台另一页的文字（客户名、实例名……）：这个管理员进得去才是链接，进不去就只显示文字——
 * 不然受限的角色点了落到 404，看起来像页面坏了。
 *
 * 用法和 RouterLink 一样：<PageLink class="ap-link" :to="`/customer/tenants/${id}`">名字</PageLink>。
 * 进不去时渲染成不带 class、不带事件的 <span>（链接的颜色、「点了顺手关掉弹窗」这些都不要）。
 */
export const PageLink = defineComponent({
  name: 'AdminPageLink',
  inheritAttrs: false,
  props: {
    to: { required: true, type: String },
  },
  setup(props, { attrs, slots }) {
    const router = useRouter();
    return () =>
      canVisit(router, props.to)
        ? h(RouterLink, { ...attrs, to: props.to }, slots)
        : h('span', slots.default?.());
  },
});

import type { RouteRecordRaw } from 'vue-router';

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp, h } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';

import { describe, expect, it, vi } from 'vitest';

/**
 * 「这个管理员进不进得去后台的某一页」（admin/can-visit.ts、admin/page-link.ts）。
 * 前端复查「以后再说」第 6 条：审批中心、对账明细、开通任务里的客户 / 实例链接，接入点里的可用区链接和
 * 「导入镜像」按钮，受限的角色点了落到 404。现在进不去的只显示文字 / 置灰。
 *
 * 路由用真的：菜单表生成的后台路由，照守卫里的顺序按版本、按权限点裁完，加上 404 兜底页，建一个真的 router。
 */
// 这几个模块要发请求、读外壳，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));
/** 每条用例指定：这个管理员手里的权限点 */
let roles: string[] = [];
vi.mock('#/admin/kit', () => ({
  hasPermission: (a: string) =>
    roles.includes('super_admin') || roles.includes(a),
}));

const { default: adminRoutes } = await import('#/router/routes/modules/admin');
const { keepAdminRoutes, pruneAdminGroups } =
  await import('#/router/admin-access');
const { applyAdminMenuCustom } = await import('./menu-custom');
const { routeVisitable } = await import('./can-visit');
const { canVisit, PageLink } = await import('./page-link');

/** PRO：模块都开着；OFF：站点在配置文件里把能关的模块（访问密钥、实例过户、数据迁移）都关了 */
const PRO = { line: () => true, module: (_m?: string) => true };
const OFF = { line: () => true, module: (m?: string) => !m };

/** 和 router/routes/core.ts 的 fallbackNotFoundRoute 同名同地址 */
const FALLBACK: RouteRecordRaw = {
  component: { render: () => null },
  name: 'FallbackNotFound',
  path: '/:path(.*)*',
};

/** 这个管理员登录以后的 router：守卫里的顺序是先按模块开关裁、套菜单定制、再按权限点裁 */
function routerFor(who: string[], has = PRO) {
  roles = who;
  const routes = pruneAdminGroups(
    applyAdminMenuCustom(keepAdminRoutes(adminRoutes, has), null, who),
    who,
  );
  return createRouter({
    history: createMemoryHistory(),
    routes: [...routes, FALLBACK],
  });
}
const can = (a: string) => roles.includes('super_admin') || roles.includes(a);
/** 这次要问的几个地址：客户详情、实例详情、可用区页、镜像页 */
const PAGES = [
  '/customer/tenants/12',
  '/res/instances/7',
  '/deliver/zones',
  '/deliver/images',
];
/** 每个地址进不进得去 */
const visitableOf = (router: ReturnType<typeof routerFor>, paths: string[]) =>
  Object.fromEntries(
    paths.map((p) => [p, routeVisitable(router, p, undefined, can)]),
  );

describe('routeVisitable：没权限、模块被关掉的页面解析出来是 404 兜底页', () => {
  it('core.ts 里兜底页的名字没改（can-visit.ts 按这个名字认）', () => {
    const src = fs.readFileSync(
      path.join(
        path.dirname(fileURLToPath(import.meta.url)),
        '../router/routes/core.ts',
      ),
      'utf8',
    );
    expect(src).toContain("name: 'FallbackNotFound'");
  });

  it('超级管理员：客户详情、实例详情、可用区页、镜像页都进得去', () => {
    const router = routerFor(['super_admin']);
    expect(visitableOf(router, PAGES)).toEqual({
      '/customer/tenants/12': true,
      '/deliver/images': true,
      '/deliver/zones': true,
      '/res/instances/7': true,
    });
  });

  it('只管开通任务的角色：任务页进得去，客户详情、实例详情、可用区页进不去', () => {
    const router = routerFor(['admin', 'admin:provision-tasks:get']);
    expect(routeVisitable(router, '/deliver/tasks', undefined, can)).toBe(true);
    expect(visitableOf(router, PAGES)).toEqual({
      '/customer/tenants/12': false,
      '/deliver/images': false,
      '/deliver/zones': false,
      '/res/instances/7': false,
    });
  });

  it('有「租户-查看」就进得去客户详情，有「服务实例-查看」才进得去实例详情', () => {
    const router = routerFor([
      'admin',
      'admin:approvals:get',
      'admin:tenants:get',
    ]);
    expect(routeVisitable(router, '/customer/tenants/12', undefined, can)).toBe(
      true,
    );
    expect(routeVisitable(router, '/res/instances/7', undefined, can)).toBe(
      false,
    );
  });

  it('合并页要进的是某个页签：只有「系统类别」的角色进得去镜像页，但进不去「镜像版本」页签', () => {
    const router = routerFor([
      'admin',
      'admin:os-image-categories:get',
      'admin:os-images:import:post',
    ]);
    expect(routeVisitable(router, '/deliver/images', undefined, can)).toBe(
      true,
    );
    expect(routeVisitable(router, '/deliver/images', 'images', can)).toBe(
      false,
    );
    expect(routeVisitable(router, '/deliver/images', 'categories', can)).toBe(
      true,
    );
    // 有「镜像-查看」的进得去「镜像版本」页签
    const viewer = routerFor(['admin', 'admin:os-images:get']);
    expect(routeVisitable(viewer, '/deliver/images', 'images', can)).toBe(true);
  });

  it('站点关掉的模块的页面（数据迁移）：超级管理员也进不去；审批流程这类原来只在商业版的页面人人进得去', () => {
    const off = routerFor(['super_admin'], OFF);
    expect(
      routeVisitable(off, '/platform/data-migration', undefined, can),
      '模块关了',
    ).toBe(false);
    expect(routeVisitable(off, '/finance/approval-flows', undefined, can)).toBe(
      true,
    );
    const pro = routerFor(['super_admin'], PRO);
    expect(
      routeVisitable(pro, '/platform/data-migration', undefined, can),
      '模块开着',
    ).toBe(true);
    expect(routeVisitable(pro, '/finance/approval-flows', undefined, can)).toBe(
      true,
    );
  });

  it('根本没有的地址、解析不了的地址：进不去', () => {
    const router = routerFor(['super_admin']);
    expect(routeVisitable(router, '/no/such/page', undefined, can)).toBe(false);
    const broken = {
      resolve: () => {
        throw new Error('bad');
      },
    };
    expect(routeVisitable(broken as any, '/x', undefined, can)).toBe(false);
  });
});

describe('链接组件 PageLink：进得去才是链接，进不去只显示文字', () => {
  async function render(who: string[], to: string, onClick?: () => void) {
    const router = routerFor(who);
    const el = document.createElement('div');
    document.body.append(el);
    const app = createApp({
      render: () =>
        h(PageLink, { class: 'ap-link', onClick, to }, () => '示例客户'),
    });
    app.use(router);
    app.mount(el);
    await router.isReady().catch(() => {});
    return { el, router, unmount: () => app.unmount() };
  }

  it('有「租户-查看」：渲染成带 class 的链接，地址是客户详情', async () => {
    const { el, router, unmount } = await render(
      ['admin', 'admin:tenants:get'],
      '/customer/tenants/12',
    );
    expect(canVisit(router, '/customer/tenants/12')).toBe(true);
    const a = el.querySelector('a.ap-link');
    expect(a, '没有渲染成链接').toBeTruthy();
    expect(a!.getAttribute('href')).toBe('/customer/tenants/12');
    expect(a!.textContent).toBe('示例客户');
    unmount();
  });

  it('没有「租户-查看」：只是一段文字，不带链接的 class，也不带点击事件', async () => {
    const clicked = vi.fn();
    const { el, router, unmount } = await render(
      ['admin', 'admin:approvals:get'],
      '/customer/tenants/12',
      clicked,
    );
    expect(canVisit(router, '/customer/tenants/12')).toBe(false);
    expect(el.querySelector('a')).toBeNull();
    const span = el.querySelector('span')!;
    expect(span.textContent).toBe('示例客户');
    expect(span.className).toBe('');
    span.click();
    expect(clicked).not.toHaveBeenCalled();
    unmount();
  });
});

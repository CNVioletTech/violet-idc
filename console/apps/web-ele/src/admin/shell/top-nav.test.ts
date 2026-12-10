import { createMemoryHistory, createRouter } from 'vue-router';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 点顶栏入口回到「上次看的那一页」时，不把「打开某一条的详情」带回来（前端复查「以后再说」第 7 条）：
 * 从实例操作的提示点进某条任务（/deliver/tasks?task=N）以后，再点顶栏「交付」不该又弹出这条任务的详情。
 * 审批中心直达单据的 ?id= 同理。筛选、选中了哪一项（?tab=、?zone=、?type=）照记。
 */
const prefs = vi.hoisted(() => ({
  app: { layout: 'mixed-nav' },
  navigation: { split: true },
}));
vi.mock('@vben/preferences', () => ({ preferences: prefs }));

const { installTopNav, pathToRemember } = await import('./top-nav');

const page = { render: () => null };
function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { component: page, path: '/dashboard' },
      {
        children: [
          { component: page, path: '/deliver/endpoints' },
          { component: page, path: '/deliver/tasks' },
          { component: page, path: '/deliver/zones' },
          {
            component: page,
            meta: { activePath: '/res/instances', title: '实例详情' },
            path: String.raw`/res/instances/:id(\d+)`,
          },
        ],
        name: 'admin-group:deliver',
        path: '/deliver',
        redirect: '/deliver/endpoints',
      },
      {
        children: [
          { component: page, path: '/finance/orders' },
          { component: page, path: '/finance/approvals' },
        ],
        name: 'admin-group:fin',
        path: '/fin',
        redirect: '/finance/orders',
      },
    ],
  });
}

describe('pathToRemember：顶栏入口记哪个地址', () => {
  const router = makeRouter();
  const remember = (to: string) =>
    pathToRemember(router, router.resolve(to) as any);

  it('开通任务页带着任务号：记的时候去掉 task，别的参数留着', () => {
    expect(remember('/deliver/tasks?task=123')).toBe('/deliver/tasks');
    expect(remember('/deliver/tasks?stage=manual&task=123')).toBe(
      '/deliver/tasks?stage=manual',
    );
  });

  it('审批中心带着单据 ID：去掉 id，选的类型（type）留着', () => {
    expect(remember('/finance/approvals?type=offline_payment&id=88')).toBe(
      '/finance/approvals?type=offline_payment',
    );
  });

  it('没有一次性参数的地址原样记：选中的可用区、别的页面上同名的参数都不动', () => {
    expect(remember('/deliver/zones?zone=5')).toBe('/deliver/zones?zone=5');
    expect(remember('/deliver/tasks?stage=manual')).toBe(
      '/deliver/tasks?stage=manual',
    );
    // task、id 只在那两页上是「打开某一条」，别的页面上的不去
    expect(remember('/finance/orders?id=9&task=1')).toBe(
      '/finance/orders?id=9&task=1',
    );
  });

  it('详情页记它在菜单里对应的那一项', () => {
    expect(remember('/res/instances/7')).toBe('/res/instances');
  });
});

describe('installTopNav：点顶栏「交付」回到上次那一页，但不带任务号', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
  });

  /** 顶栏上的入口：和 Vben 混合菜单画出来的结构一样（header 里横排菜单的一项） */
  function topItem(router: ReturnType<typeof makeRouter>, path: string) {
    const header = document.createElement('header');
    header.innerHTML = `<ul class="vben-menu is-horizontal"><a class="vben-menu-item" href="${
      router.resolve(path).href
    }">入口</a></ul>`;
    document.body.append(header);
    return header.querySelector('a') as HTMLElement;
  }

  it('从提示链进任务详情，去别的入口转一圈，再点「交付」：回到任务页，地址上没有 task', async () => {
    const router = makeRouter();
    await router.push('/dashboard');
    const uninstall = installTopNav(router);
    // 提示里的链接：/deliver/tasks?task=123（admin/sync-notice.ts）
    await router.push({ path: '/deliver/tasks', query: { task: '123' } });
    // 详情还开着就去了财务
    await router.push('/finance/orders');
    topItem(router, '/deliver').click();
    await new Promise((r) => setTimeout(r, 0));
    await router.isReady();
    expect(router.currentRoute.value.fullPath).toBe('/deliver/tasks');
    expect(router.currentRoute.value.query.task).toBeUndefined();
    uninstall();
  });

  it('筛选条件照旧带回来：在待人工那一页离开，点「交付」回到待人工', async () => {
    const router = makeRouter();
    await router.push('/dashboard');
    const uninstall = installTopNav(router);
    await router.push('/deliver/tasks?stage=manual&task=5');
    await router.push('/finance/approvals?type=refund&id=3');
    topItem(router, '/deliver').click();
    await new Promise((r) => setTimeout(r, 0));
    expect(router.currentRoute.value.fullPath).toBe(
      '/deliver/tasks?stage=manual',
    );
    topItem(router, '/fin').click();
    await new Promise((r) => setTimeout(r, 0));
    expect(router.currentRoute.value.fullPath).toBe(
      '/finance/approvals?type=refund',
    );
    uninstall();
  });
});

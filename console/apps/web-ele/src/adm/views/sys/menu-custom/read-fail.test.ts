import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 菜单定制页：打开时「读已有定制」那一次请求失败（网络抖一下、后端正在重启，
 * 或者角色只有「站点配置-保存」没有「-查看」，读回 403），不能当成「没有定制」画一棵默认树还让人保存——
 * menu.custom 一个键里放着经典版（admin）、2.6.0.0（adminNav）、新后台（adminMenu）、用户端（user）几份，
 * 这时点保存会把它们整份盖掉（cr-1210 admin-fe-13a）。
 * 读失败要说出来，「保存」「恢复默认」点不了，刷新页面重试。
 *
 * 页面、换算（adm/utils/menu-util.ts、admin/menu-custom.ts）是真的；站点配置接口、角色接口、用户仓库、路由注册是假的。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
const tr = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  t: tr,
  useI18n: () => ({ t: tr }),
}));
vi.mock('#/api/request', () => ({
  requestClient: { get: async () => ({ list: [] }) },
}));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));
vi.mock('#/console/lines', async (original) => ({
  ...(await original<Record<string, unknown>>()),
  loadLinesForAdmin: async () => {},
}));
const site = vi.hoisted(() => ({
  listSiteConfigs: vi.fn(),
  saveSiteConfigs: vi.fn(),
}));
vi.mock('@/api/smart/site-cms', () => site);
vi.mock('@/api/smart/admin-system', () => ({
  listRoles: async () => ({ list: [{ roleCode: 'ops', roleName: '运维' }] }),
}));
vi.mock('@/utils/site-brand', () => ({ loadSiteBrand: async () => {} }));
vi.mock('@/store/modules/user', () => ({
  useUserStore: () => ({
    fetchUserInfo: async () => ({ homePath: '/', menus: [] }),
  }),
}));
vi.mock('@/router', () => ({ registerMenuRoutes: vi.fn() }));

const { default: MenuCustomPage } = await import('./index.vue');

/** 库里已有的定制：经典版那份藏了「系统管理」整组、改了一个名字；2.6.0.0 那份藏了「对账」；用户端加了一个链接 */
const STORED = {
  admin: {
    links: [],
    overrides: {
      '/finance/orders': { title: '全部订单' },
      '/sys': { hidden: true },
    },
  },
  adminNav: {
    links: [],
    overrides: {
      '/finance/orders': { title: '全部订单' },
      '/finance/reconcile': { hidden: true },
    },
  },
  user: {
    links: [
      {
        key: 'k1',
        mode: 'link',
        parent: '',
        title: '帮助文档',
        url: 'https://example.com/help',
      },
    ],
    overrides: {},
  },
};
const storedList = () => ({
  list: [
    {
      config_group: 'menu',
      config_key: 'menu.custom',
      config_value: JSON.stringify(STORED),
      value_type: 'json',
    },
  ],
});

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 10; i++) await nextTick();
};
const text = (el: Element | null | undefined) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());

let unmount: (() => void) | undefined;
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(MenuCustomPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitModal', () => null);
  (app.config.globalProperties as any).$t = tr;
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await tick();
  return el;
}
const button = (el: Element, label: string) =>
  [...el.querySelectorAll('button')].find((b) => text(b) === label) as
    | HTMLButtonElement
    | undefined;
/** 这次保存写进 menu.custom 的内容 */
function savedCustom(): any {
  const items = site.saveSiteConfigs.mock.calls.at(-1)?.[0] as
    | any[]
    | undefined;
  const item = items?.find((x) => x.config_key === 'menu.custom');
  return item ? JSON.parse(item.config_value) : undefined;
}

beforeEach(() => {
  document.body.innerHTML = '';
  for (const m of Object.values(kit)) m.mockClear();
  site.listSiteConfigs.mockReset();
  site.saveSiteConfigs.mockReset();
  site.saveSiteConfigs.mockResolvedValue({});
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('菜单定制页：读已有定制失败以后不能保存', () => {
  it('对照：读得到——直接点保存，经典版、2.6.0.0、用户端那几份都原样带回去', async () => {
    site.listSiteConfigs.mockResolvedValue(storedList());
    const el = await mountPage();
    expect(text(el)).not.toContain('读取已有的菜单定制失败');
    const save = button(el, '保存')!;
    expect(save.disabled).toBe(false);
    save.click();
    await tick();
    expect(kit.success).toHaveBeenCalledWith('已保存，菜单已刷新');
    const saved = savedCustom();
    expect(saved.admin).toEqual(STORED.admin);
    expect(saved.adminNav).toEqual(STORED.adminNav);
    expect(saved.user).toEqual(STORED.user);
    expect(saved.adminMenu.overrides['/finance/orders']).toEqual({
      title: '全部订单',
    });
    expect(saved.adminMenu.overrides['/finance/reconcile']).toEqual({
      hidden: true,
    });
  });

  it('读失败（网络抖了一下）：页面上说读取失败，「保存」「恢复默认」点不了，点了也不写库', async () => {
    site.listSiteConfigs.mockRejectedValue(
      new Error('网络连接失败，请检查网络'),
    );
    const el = await mountPage();
    expect(kit.error).toHaveBeenCalled();
    expect(text(el)).toContain('读取已有的菜单定制失败');
    expect(text(el)).toContain('网络连接失败，请检查网络');
    const save = button(el, '保存')!;
    expect(save).toBeTruthy();
    expect(save.disabled).toBe(true);
    expect(button(el, '恢复默认')!.disabled).toBe(true);
    save.click();
    await tick();
    expect(site.saveSiteConfigs).not.toHaveBeenCalled();
    expect(kit.success).not.toHaveBeenCalled();
  });

  it('只有「保存」没有「查看」权限的角色（读回 403）：同样不能保存，库里几份定制都还在', async () => {
    site.listSiteConfigs.mockRejectedValue(
      Object.assign(new Error('权限不足'), { code: 30_004 }),
    );
    const el = await mountPage();
    expect(text(el)).toContain('读取已有的菜单定制失败');
    expect(button(el, '保存')!.disabled).toBe(true);
    button(el, '保存')!.click();
    await tick();
    expect(site.saveSiteConfigs).not.toHaveBeenCalled();
  });
});

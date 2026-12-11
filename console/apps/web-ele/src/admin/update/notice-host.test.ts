import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 「新版本发布」弹窗（notice-host.vue + notice-dialog.vue），样式照主人给的截图：
 *  - 左上喇叭 + 「新版本发布」+ 副标题，右上关闭；安全补发时标题旁「安全更新」；
 *  - 浅蓝信息条：当前版本 → 最新版本、● 新版本发布时间；
 *  - 「更新内容」四块，编号连续；
 *  - 底部「稍后处理」「查看完整更新日志」「立即升级」。
 * 什么时候弹的细节在 notice.test.ts，这里挂真的组件（Element Plus 也是真的），接口和路由是假的。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const PRO = fs.readFileSync(
  path.join(here, 'release-notes-samples', '2.5.0.3-pro.txt'),
  'utf8',
);

const env = vi.hoisted(() => ({
  path: '/dashboard',
  perms: ['super_admin'] as string[],
  push: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({
    get path() {
      return env.path;
    },
    query: {},
  }),
  useRouter: () => ({ push: env.push, replace: vi.fn() }),
}));
vi.mock('#/admin/kit', () => ({
  hasPermission: (v: string | string[]) =>
    env.perms.includes('super_admin') ||
    (Array.isArray(v) ? v : [v]).every((a) => env.perms.includes(a)),
}));
const api = vi.hoisted(() => ({
  badge: vi.fn(),
  check: vi.fn(),
  start: vi.fn(),
}));
vi.mock('#/adm/api/smart/update', () => ({
  checkUpdate: api.check,
  getUpdateBadge: api.badge,
  startUpdate: api.start,
}));

const { default: NoticeHost } = await import('./notice-host.vue');
const { LATER_KEY, localDay, takeUpdateIntent } = await import('./notice');

const badge = (over = {}) => ({
  checked_at: '2026-12-05 09:00:00',
  latest_version: '2.5.0.3',
  plugin_updates: 0,
  product_update: true,
  version: '2.5.0.2',
  ...over,
});
const check = (info = {}, over = {}) => ({
  edition: 'pro',
  enabled: true,
  info: {
    blocked: false,
    channel: 'stable',
    edition: 'pro',
    has_update: true,
    min_version: '',
    notes: PRO,
    package: 'smart-pro-2.5.0.3',
    published_at: '2026-12-04 10:03:42',
    security: false,
    sha256: 'a'.repeat(64),
    url: 'https://auth.example.com/dl/x.tar.gz',
    version: '2.5.0.3',
    ...info,
  },
  running: false,
  switch_notice: '',
  version: '2.5.0.2',
  version_label: '2.5.0.2',
  ...over,
});

async function settle() {
  for (let i = 0; i < 10; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function enter() {
  unmount?.();
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(NoticeHost as any) });
  app.use(ElementPlus);
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  // el-dialog 挂到 body 上；关掉以后还在 DOM 里只是藏起来，按「看得见的那个」找
  return () =>
    [...document.querySelectorAll<HTMLElement>('.un-dialog')].find(
      (d) =>
        d.closest('.el-overlay')?.getAttribute('style')?.includes('none') !==
        true,
    ) ?? null;
}
const button = (dlg: HTMLElement, text: string) =>
  [...dlg.querySelectorAll<HTMLButtonElement>('.un-foot button')].find(
    (b) => b.textContent!.trim() === text,
  )!;
const text = (dlg: HTMLElement, sel: string) =>
  dlg.querySelector(sel)!.textContent!.replaceAll(/\s+/g, ' ').trim();

beforeEach(() => {
  env.path = '/dashboard';
  env.perms = ['super_admin'];
  env.push.mockReset();
  api.badge.mockReset();
  api.check.mockReset();
  api.start.mockReset();
  api.badge.mockImplementation(async () => badge());
  api.check.mockImplementation(async () => check());
  localStorage.clear();
  document.body.innerHTML = '';
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('「新版本发布」弹窗', () => {
  it('超管进后台、有新版本：弹出来，标题、版本、发布时间、四块更新内容、三个按钮都照样式', async () => {
    const dlg = (await enter())()!;
    expect(dlg).not.toBeNull();
    expect(dlg.querySelector('.un-head__icon')).not.toBeNull();
    expect(text(dlg, '.un-head__title')).toBe('新版本发布');
    expect(text(dlg, '.un-head__sub')).toBe('系统已发布新版本，请及时升级。');
    expect(dlg.querySelector('.un-head__close')).not.toBeNull();
    const vers = [...dlg.querySelectorAll('.un-bar__ver')].map((v) => [
      v.querySelector('.un-bar__label')!.textContent!.trim(),
      v.querySelector('.un-bar__num')!.textContent!.trim(),
    ]);
    expect(vers).toEqual([
      ['当前版本', '2.5.0.2'],
      ['最新版本', '2.5.0.3'],
    ]);
    expect(dlg.querySelector('.un-bar__num--new')!.textContent).toBe('2.5.0.3');
    expect(text(dlg, '.un-bar__time .un-bar__label')).toBe('新版本发布时间');
    expect(text(dlg, '.un-bar__when')).toBe('2026-12-04 10:03:42');
    expect(dlg.querySelector('.un-bar__dot')).not.toBeNull();
    expect(text(dlg, '.un-title')).toBe('更新内容');
    expect(
      [...dlg.querySelectorAll('.rn-block__name')].map((n) =>
        n.textContent!.trim(),
      ),
    ).toEqual(['问题修复', '升级注意事项']);
    expect(
      [...dlg.querySelectorAll('.rn-item__no')].map((n) =>
        n.textContent!.trim(),
      ),
    ).toEqual(['1.', '2.', '3.', '4.', '5.', '6.', '7.', '8.', '9.']);
    // 弹窗只放这一版的，历史不放
    expect(dlg.textContent).not.toContain('2.5.0.2 新增');
    expect(
      [...dlg.querySelectorAll('.un-foot button')].map((b) =>
        b.textContent!.trim(),
      ),
    ).toEqual(['稍后处理', '查看完整更新日志', '立即升级']);
    // 没有安全补发标记：标题旁没有标签
    expect(dlg.querySelector('.un-head__tag')).toBeNull();
  });

  it('跨版本升级（中间跳过了别的版本）：提示先看完整更新日志，点名跳过的版本', async () => {
    // 2.5.0.1 直接升 2.5.0.3：说明里分隔线后面的 2.5.0.2 是跳过的；2.5.0.0、2.5.0.1 不算（不比当前新）
    api.badge.mockImplementation(async () => badge({ version: '2.5.0.1' }));
    api.check.mockImplementation(async () =>
      check({}, { version: '2.5.0.1', version_label: '2.5.0.1' }),
    );
    const dlg = (await enter())()!;
    const hint = dlg.querySelector('.un-skip');
    expect(hint).not.toBeNull();
    const words = hint!.textContent!.replaceAll(/\s+/g, ' ');
    expect(words).toContain('2.5.0.2');
    expect(words).not.toContain('2.5.0.0');
    expect(words).toContain('查看完整更新日志');
  });

  it('从上一版升（没有跳过的版本）：不加这句提示', async () => {
    const dlg = (await enter())()!;
    expect(dlg.querySelector('.un-skip')).toBeNull();
  });

  it('安全补发：标题旁「安全更新」标签，副标题说明是安全更新', async () => {
    api.check.mockImplementation(async () => check({ security: true }));
    const dlg = (await enter())()!;
    expect(text(dlg, '.un-head__tag')).toBe('安全更新');
    expect(text(dlg, '.un-head__sub')).toBe(
      '这是一次安全更新，修复了安全问题，建议尽快升级。',
    );
  });

  it('点「稍后处理」：关掉，这个版本今天记下；再进后台不弹，也不再去问检查接口', async () => {
    const find = await enter();
    button(find()!, '稍后处理').click();
    await settle();
    expect(find()).toBeNull();
    expect(JSON.parse(localStorage.getItem(LATER_KEY)!)).toEqual({
      '2.5.0.3': localDay(),
    });
    expect(env.push).not.toHaveBeenCalled();

    api.check.mockClear();
    const again = await enter();
    expect(again()).toBeNull();
    expect(api.check).not.toHaveBeenCalled();
  });

  it('右上角关闭：和「稍后处理」一样', async () => {
    const find = await enter();
    (find()!.querySelector('.un-head__close') as HTMLElement).click();
    await settle();
    expect(find()).toBeNull();
    expect(JSON.parse(localStorage.getItem(LATER_KEY)!)).toEqual({
      '2.5.0.3': localDay(),
    });
  });

  it('「查看完整更新日志」：去在线更新页，交代它把完整日志展开；地址上不带参数；也算今天看过，再进后台不弹', async () => {
    const find = await enter();
    button(find()!, '查看完整更新日志').click();
    await settle();
    expect(find()).toBeNull();
    // 不带查询参数：后台按完整地址给页面组件当 key，带参数进去再拿掉页面会整个重新挂载
    expect(env.push).toHaveBeenCalledWith('/sys/update');
    expect(takeUpdateIntent()).toBe('log');
    // 看过了：和「稍后处理」一样记下这个版本今天看过，整页刷新、重新登录都不再弹，也不再去问检查接口
    expect(JSON.parse(localStorage.getItem(LATER_KEY)!)).toEqual({
      '2.5.0.3': localDay(),
    });
    api.check.mockClear();
    const again = await enter();
    expect(again()).toBeNull();
    expect(api.check).not.toHaveBeenCalled();
  });

  it('「立即升级」：不在这里升，去在线更新页弹原来的升级确认（交代在线更新页，地址上不带参数）', async () => {
    const find = await enter();
    button(find()!, '立即升级').click();
    await settle();
    expect(env.push).toHaveBeenCalledWith('/sys/update');
    expect(takeUpdateIntent()).toBe('upgrade');
    // 只交代一次：取过就没了
    expect(takeUpdateIntent()).toBe('');
    expect(api.start).not.toHaveBeenCalled();
  });

  it('「立即升级」以后在确认框里点了取消：也算今天看过，再进后台不弹', async () => {
    const find = await enter();
    button(find()!, '立即升级').click();
    await settle();
    expect(JSON.parse(localStorage.getItem(LATER_KEY)!)).toEqual({
      '2.5.0.3': localDay(),
    });
    const again = await enter();
    expect(again()).toBeNull();
  });

  it('只有「在线更新-查看」、没有「在线更新-开始」的管理员：不弹，也不去问', async () => {
    env.perms = ['admin:update:check:get'];
    const find = await enter();
    expect(find()).toBeNull();
    expect(api.badge).not.toHaveBeenCalled();
    expect(api.check).not.toHaveBeenCalled();
  });

  it('两个权限点都有的普通管理员：照弹', async () => {
    env.perms = ['admin:update:check:get', 'admin:update:start:post'];
    expect((await enter())()).not.toBeNull();
  });

  it('没有新版本、版本过低不能直升、正在升级：都不弹', async () => {
    api.badge.mockImplementation(async () => badge({ product_update: false }));
    expect((await enter())()).toBeNull();
    expect(api.check).not.toHaveBeenCalled();

    api.badge.mockImplementation(async () => badge());
    api.check.mockImplementation(async () => check({ blocked: true }));
    expect((await enter())()).toBeNull();

    api.check.mockImplementation(async () => check({}, { running: true }));
    expect((await enter())()).toBeNull();
  });

  it('进后台时就在在线更新页上：不弹', async () => {
    env.path = '/sys/update';
    expect((await enter())()).toBeNull();
    expect(api.badge).not.toHaveBeenCalled();
  });

  it('社区版：当前版本下面写「社区版」；换成商业版的包时最新版本下面写「商业版」，并说明会切换', async () => {
    api.check.mockImplementation(async () =>
      check(
        { edition: 'pro', switch_edition: true },
        {
          edition: 'community',
          switch_notice:
            '将切换到商业版（smart-pro-2.5.0.3）：替换后运行的是商业版程序，按商业授权使用',
        },
      ),
    );
    const dlg = (await enter())()!;
    const eds = [...dlg.querySelectorAll('.un-bar__ver')].map(
      (v) => v.querySelector('.un-bar__ed')?.textContent?.trim() ?? '',
    );
    expect(eds).toEqual(['社区版', '商业版']);
    expect(text(dlg, '.un-switch')).toContain('将切换到商业版');
  });

  it('更新说明是老格式：整段原文显示，不空白', async () => {
    api.check.mockImplementation(async () =>
      check({ notes: '【2.5.0.2 新增】\n- 侧栏按业务分类' }),
    );
    const dlg = (await enter())()!;
    expect(dlg.querySelector('.rn-raw')!.textContent).toBe(
      '【2.5.0.2 新增】\n- 侧栏按业务分类',
    );
  });
});

describe('挂在管理后台外壳上', () => {
  it('layouts/basic.vue 只在管理后台挂这个弹窗（客户端的打包不带它）', () => {
    const src = fs.readFileSync(
      path.join(here, '../../layouts/basic.vue'),
      'utf8',
    );
    expect(src).toContain("'../admin/update/notice-host.vue'");
    expect(src).toContain(
      "const UpdateNotice = adminPart('../admin/update/notice-host.vue');",
    );
    expect(src).toContain('<component :is="UpdateNotice" v-if="admin" />');
  });
});

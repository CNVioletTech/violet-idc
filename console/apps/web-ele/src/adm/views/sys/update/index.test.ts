import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 在线更新页（新控制台后台 › 系统 › 版本 › 在线更新）：
 *  - 显示更新说明的地方换成和「新版本发布」弹窗一样的四块样式（admin/update/release-notes.vue）；
 *    分隔线之后的历史在「更早版本的更新说明」里；
 *  - 从弹窗点「立即升级」进来：检查完直接弹出原来的「确认升级」——确认这一步不能省，
 *    能不能升照页面自己的判断（版本过低、正在升级时不弹）；
 *  - 从弹窗点「查看完整更新日志」进来：历史直接展开。
 *  弹窗交代的事放在 admin/update/notice.ts 的 updateIntent 里、取一次就清掉，不放在地址的查询参数上：
 *  后台按完整地址给页面组件当 key，带参数进来再拿掉，页面会整个重新挂载，刚弹出的确认框就没了；
 *  留着参数，刷新又会再弹一次。
 * 页面、Element Plus、四块组件都是真的，接口和路由是假的。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const PRO = fs.readFileSync(
  path.join(
    here,
    '../../../../admin/update/release-notes-samples/2.5.0.3-pro.txt',
  ),
  'utf8',
);

const env = vi.hoisted(() => ({
  replace: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({
    fullPath: '/sys/update',
    meta: {},
    path: '/sys/update',
    query: {},
  }),
  useRouter: () => ({ push: vi.fn(), replace: env.replace }),
}));
vi.mock('@vben/stores', () => ({
  getTabKey: () => '/sys/update',
  useAccessStore: () => ({}),
  useUserStore: () => ({ userInfo: { roles: ['super_admin'] } }),
}));
vi.mock('#/console/edition', () => ({
  edition: { versionLabel: '' },
  loadEdition: vi.fn(),
}));
vi.mock('@/store/modules/update', () => ({
  useUpdateStore: () => ({ refresh: vi.fn(), stale: false }),
}));
vi.mock('@/api/smart/backup', () => ({
  backupDownloadUrl: (n: string) => `/api/v1/admin/backups/${n}`,
  createBackup: vi.fn(),
  deleteBackup: vi.fn(),
  listBackups: vi.fn(async () => ({
    dir: '/opt/smart/data/backups',
    list: [],
    oss_available: false,
    pg_dump_available: true,
  })),
}));
const api = vi.hoisted(() => ({
  check: vi.fn(),
  start: vi.fn(async () => ({ started: true })),
}));
vi.mock('@/api/smart/update', () => ({
  CHANNEL_LABELS: { beta: '开发版', stable: '稳定版' },
  checkUpdate: api.check,
  getServerBuild: vi.fn(),
  getUpdateProgress: vi.fn(),
  humanSize: (n: number) => String(n),
  rollbackUpdate: vi.fn(),
  setUpdateChannel: vi.fn(),
  startUpdate: api.start,
}));

const { installKit, t } = await import('#/admin/kit');
const { setUpdateIntent, takeUpdateIntent } = await import(
  '#/admin/update/notice'
);
const { default: UpdatePage } = await import('./index.vue');

const release = (over = {}) => ({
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
  ...over,
});
const check = (info: any = release(), over = {}) => ({
  channel: 'stable',
  edition: 'pro',
  enabled: true,
  info,
  last: { at: '', backup: '', message: '', ok: false, version: '' },
  latest: info,
  running: false,
  switch_notice: '',
  version: '2.5.0.2',
  version_label: '2.5.0.2',
  ...over,
});

async function settle() {
  for (let i = 0; i < 12; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(UpdatePage as any) });
  app.use(ElementPlus);
  installKit(app);
  app.config.globalProperties.$t = ((key: string, params?: any) =>
    t(key, params)) as any;
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}
const names = (el: Element) =>
  [...el.querySelectorAll('.rn-block__name')].map((n) => n.textContent!.trim());
const confirmDialog = () =>
  [...document.querySelectorAll<HTMLElement>('.el-dialog')].find(
    (d) =>
      d.querySelector('.el-dialog__title')?.textContent?.trim() === '确认升级' &&
      d.closest<HTMLElement>('.el-overlay')?.style.display !== 'none',
  ) ?? null;

beforeEach(() => {
  takeUpdateIntent();
  env.replace.mockReset();
  api.check.mockReset();
  api.start.mockClear();
  api.check.mockImplementation(async () => check());
  document.body.innerHTML = '';
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('在线更新页的更新说明：和弹窗一样的四块', () => {
  it('有新版本：更新说明分成「问题修复」「升级注意事项」两块，编号 1–9；历史收在「更早版本的更新说明」里', async () => {
    const el = await open();
    const card = el.querySelector('#update-log')!;
    expect(card).not.toBeNull();
    expect(card.querySelector('.kit-card__title')!.textContent).toContain(
      '2.5.0.3',
    );
    expect(card.querySelector('.kit-card__extra')!.textContent).toContain(
      '2026-12-04 10:03:42',
    );
    expect(names(card)).toEqual(['问题修复', '升级注意事项']);
    expect(
      [...card.querySelectorAll('.rn-item__no')].map((n) => n.textContent),
    ).toEqual(['1.', '2.', '3.', '4.', '5.', '6.', '7.', '8.', '9.']);
    // 不再按 Markdown 渲染成一大段
    expect(el.querySelector('.update-notes')).toBeNull();
    expect(card.querySelector('.rn-history__toggle')!.textContent).toContain(
      '更早版本的更新说明',
    );
    expect(card.textContent).not.toContain('2.5.0.2 新增');
    // 版本信息里照旧有「发现新版本」和立即升级按钮
    expect(el.textContent).toContain('发现新版本');
  });

  it('已是最新：「更新日志」也是四块样式', async () => {
    api.check.mockImplementation(async () =>
      check(release({ has_update: false }), {
        info: { has_update: false },
        latest: release(),
        version: '2.5.0.3',
      }),
    );
    const el = await open();
    expect(el.textContent).toContain('已是最新版本');
    const card = el.querySelector('#update-log')!;
    expect(card.querySelector('.kit-card__title')!.textContent).toContain(
      '更新日志',
    );
    expect(names(card)).toEqual(['问题修复', '升级注意事项']);
  });

  it('老格式的更新说明：整段原文显示', async () => {
    api.check.mockImplementation(async () =>
      check(release({ notes: '【2.5.0.2 新增】\n- 侧栏按业务分类' })),
    );
    const el = await open();
    expect(el.querySelector('#update-log .rn-raw')!.textContent).toBe(
      '【2.5.0.2 新增】\n- 侧栏按业务分类',
    );
  });
});

describe('从「新版本发布」弹窗点进来', () => {
  it('点了「立即升级」：检查完直接弹出原来的「确认升级」，不直接升；不动地址（动了页面会重新挂载）', async () => {
    setUpdateIntent('upgrade');
    await open();
    const dlg = confirmDialog();
    expect(dlg).not.toBeNull();
    expect(dlg!.textContent).toContain('升级前自动备份数据库（推荐）');
    expect(api.start).not.toHaveBeenCalled();
    expect(env.replace).not.toHaveBeenCalled();
    // 点「开始升级」才真的升
    (
      [...dlg!.querySelectorAll('button')].find(
        (b) => b.textContent!.trim() === '开始升级',
      ) as HTMLElement
    ).click();
    await settle();
    expect(api.start).toHaveBeenCalledWith({ backup: true, upload_oss: false });
  });

  it('只弹一次：再打开（刷新）这一页不再弹确认', async () => {
    setUpdateIntent('upgrade');
    await open();
    expect(confirmDialog()).not.toBeNull();
    unmount?.();
    document.body.innerHTML = '';
    await open();
    expect(confirmDialog()).toBeNull();
  });

  it('点了「立即升级」但版本过低不能直升、或者正在升级：不弹确认', async () => {
    setUpdateIntent('upgrade');
    api.check.mockImplementation(async () =>
      check(release({ blocked: true, min_version: '2.5.0.0' })),
    );
    await open();
    expect(confirmDialog()).toBeNull();
    unmount?.();

    setUpdateIntent('upgrade');
    api.check.mockImplementation(async () => check(release(), { running: true }));
    await open();
    expect(confirmDialog()).toBeNull();
  });

  it('自己点进来（没从弹窗来）：不弹确认', async () => {
    await open();
    expect(confirmDialog()).toBeNull();
    expect(env.replace).not.toHaveBeenCalled();
  });

  it('点了「查看完整更新日志」：完整更新日志直接展开（含分隔线之后的历史）', async () => {
    setUpdateIntent('log');
    const el = await open();
    const card = el.querySelector('#update-log')!;
    expect(card.querySelectorAll('.rn-seg--history').length).toBe(2);
    expect(card.textContent).toContain('【2.5.0.2 新增】');
    expect(confirmDialog()).toBeNull();
  });
});

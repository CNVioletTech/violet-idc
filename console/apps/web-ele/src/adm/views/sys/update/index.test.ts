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
  edition: {
    packageName: 'smart-2.5.0.2',
    version: '2.5.0.2',
    versionLabel: '',
  },
  loadEdition: vi.fn(async () => {}),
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
  progress: vi.fn(),
  rollback: vi.fn(),
  start: vi.fn(async () => ({ started: true })),
}));
vi.mock('@/api/smart/update', () => ({
  CHANNEL_LABELS: { beta: '开发版', stable: '稳定版' },
  checkUpdate: api.check,
  getServerBuild: vi.fn(),
  getUpdateProgress: api.progress,
  humanSize: (n: number) => String(n),
  rollbackUpdate: api.rollback,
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
  has_update: true,
  min_version: '',
  notes: PRO,
  package: 'smart-2.5.0.3',
  published_at: '2026-12-04 10:03:42',
  security: false,
  sha256: 'a'.repeat(64),
  url: 'https://auth.example.com/dl/x.tar.gz',
  version: '2.5.0.3',
  ...over,
});
const check = (info: any = release(), over = {}) => ({
  channel: 'stable',
  enabled: true,
  info,
  last: { at: '', backup: '', message: '', ok: false, version: '' },
  latest: info,
  running: false,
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

  it('点了「立即升级」：更新日志里的历史也直接展开（跨版本升级时中间版本的升级注意事项要看得到）', async () => {
    setUpdateIntent('upgrade');
    const el = await open();
    expect(confirmDialog()).not.toBeNull();
    const card = el.querySelector('#update-log')!;
    expect(card.querySelectorAll('.rn-seg--history').length).toBe(2);
    expect(card.textContent).toContain('【2.5.0.2 新增】');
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

describe('检查更新失败（连不上更新 / 授权服务器时后端直接报错）', () => {
  const lastOk = {
    at: '2026-12-10 21:00:00',
    backup: '/opt/smart/smart.bak-2.5.0.1',
    message: '已升级到当前版本，可回滚到备份',
    ok: true,
    version: '2.5.0.2',
  };
  const buttons = (el: Element) =>
    [...el.querySelectorAll('button')].map((b) => b.textContent!.trim());

  it('页面不是一张空卡片：说明检查失败，「检查更新」能重试，上次升级（回滚）和数据库备份照常在', async () => {
    api.check.mockReset();
    api.check.mockRejectedValue(new Error('连接更新服务器失败'));
    api.progress.mockResolvedValue({
      last: lastOk,
      phase: '',
      progress: { downloaded: 0, message: '', stage: '', total: 0 },
      running: false,
    });
    const el = await open();
    const text = el.textContent!;
    expect(text).toContain('检查更新失败');
    expect(text).toContain('连接更新服务器失败');
    expect(text).not.toContain('已是最新版本');
    // 当前版本照样写出来（从 /site/version 来）
    expect(text).toContain('2.5.0.2');
    expect(buttons(el)).toContain('检查更新');
    // 上次升级、回滚
    expect(text).toContain('上次升级');
    expect(buttons(el)).toContain('回滚');
    // 当前跑的就是上次升到的版本：不该提示「需要重启」
    expect(text).not.toContain('需要重启服务才能生效');
    // 数据库备份
    expect(text).toContain('数据库备份');
    expect(buttons(el).some((b) => b.includes('立即备份'))).toBe(true);
  });

  it('点「检查更新」重试，这次成功了：照常显示新版本，失败的说明不见了', async () => {
    api.check.mockReset();
    api.check.mockRejectedValueOnce(new Error('连接更新服务器失败'));
    api.check.mockImplementation(async () => check());
    api.progress.mockResolvedValue({
      last: lastOk,
      phase: '',
      progress: { downloaded: 0, message: '', stage: '', total: 0 },
      running: false,
    });
    const el = await open();
    expect(el.textContent).toContain('检查更新失败');
    (
      [...el.querySelectorAll('button')].find(
        (b) => b.textContent!.trim() === '检查更新',
      ) as HTMLElement
    ).click();
    await settle();
    expect(el.textContent).not.toContain('检查更新失败');
    expect(el.textContent).toContain('发现新版本');
  });

  it('以前检查成功过、这次重试失败：照旧留着上次的结果，只弹一条错', async () => {
    const el = await open();
    expect(el.textContent).toContain('发现新版本');
    api.check.mockRejectedValueOnce(new Error('连接更新服务器失败'));
    (
      [...el.querySelectorAll('button')].find(
        (b) => b.textContent!.trim() === '检查更新',
      ) as HTMLElement
    ).click();
    await settle();
    expect(el.textContent).toContain('发现新版本');
    expect(el.textContent).not.toContain('检查更新失败');
  });
});

describe('回滚（上次升级卡片里）', () => {
  const withBackup = () =>
    api.check.mockImplementation(async () =>
      check(release({ has_update: false }), {
        info: { has_update: false },
        last: {
          at: '2026-12-10 21:00:00',
          backup: '/opt/smart/smart.bak-2.5.0.1',
          message: '已升级到当前版本，可回滚到备份',
          ok: true,
          version: '2.5.0.2',
        },
      }),
    );
  const rollbackButton = (el: Element) =>
    [...el.querySelectorAll('button')].find(
      (b) => b.textContent!.trim() === '回滚',
    ) as HTMLElement;
  /** 点「回滚」弹出的确认框（el-popconfirm 挂在 body 上） */
  const popconfirm = () =>
    [...document.querySelectorAll<HTMLElement>('.el-popconfirm')].find((p) =>
      p.textContent!.includes('确认回滚到升级前的版本'),
    ) ?? null;

  it('确认框写明：跨版本回滚要先照升级说明跑回滚 SQL', async () => {
    withBackup();
    const el = await open();
    rollbackButton(el).click();
    await settle();
    const box = popconfirm();
    expect(box).not.toBeNull();
    expect(box!.textContent).toContain('跨版本回滚');
    expect(box!.textContent).toContain('先照升级说明跑回滚 SQL');
  });

  it('后端拒绝（比如跨版本回滚）：后端的报错原样显示在弹框里，要点「知道了」才关，不是一闪而过', async () => {
    withBackup();
    const reason =
      '不能在线回滚到 2.5.0.1：跨版本回滚要先停服务、照升级说明跑回滚 SQL（docs/lifecycle_rollback.sql），再手工换回旧程序。';
    api.rollback.mockRejectedValue(new Error(reason));
    const el = await open();
    rollbackButton(el).click();
    await settle();
    (
      [...popconfirm()!.querySelectorAll('button')].find(
        (b) => b.textContent!.trim() === '确定' || b.textContent!.trim() === 'Yes',
      ) as HTMLElement
    ).click();
    await settle();
    expect(api.rollback).toHaveBeenCalledTimes(1);
    const box = document.querySelector('.el-message-box') as HTMLElement;
    expect(box).not.toBeNull();
    expect(box.querySelector('.el-message-box__message')!.textContent).toBe(
      reason,
    );
  });
});

describe('被更新服务器拒绝：2.6.3.0 起在线更新要带有效授权（接口约定 3.2 的错误码）', () => {
  const rejected = (error: Record<string, unknown>) =>
    check(null, { error, latest: null });
  const link = (el: Element, label: string) =>
    [...el.querySelectorAll<HTMLAnchorElement>('.up-reject a')].find(
      (a) => a.textContent!.trim() === label,
    );
  const SERVICE = {
    can_buy_plugin: false,
    can_update: false,
    license_service: 'expired',
    official_discount_bp: 10_000,
    renew_url: 'https://auth.example.com/user/service',
    sites_max: 0,
    sites_used: 0,
    tier: 'community',
    tier_name: '社区版',
    // 2026-11-30（本地时间）
    until: Math.floor(new Date(2026, 10, 30, 12).getTime() / 1000),
  };

  it('license_required（没激活）：不是故障，说清免费的社区授权码就行，给「去领免费授权码」和「去系统授权」', async () => {
    api.check.mockImplementation(async () =>
      rejected({
        claim_url: 'https://auth.example.com/community',
        code: 'license_required',
        message: '在线更新需要授权码',
        not_activated: true,
      }),
    );
    const el = await open();
    const card = el.querySelector('.up-reject')!;
    expect(card).not.toBeNull();
    expect(card.textContent).toContain(
      '在线更新需要授权码，免费的社区授权码就行',
    );
    expect(card.textContent).toContain('不是故障');
    expect(card.textContent).toContain('不领授权也能使用全部功能');
    expect(link(el, '去领免费授权码')!.getAttribute('href')).toBe(
      'https://auth.example.com/community',
    );
    expect(card.textContent).toContain('去系统授权');
    // 不出现两版的说法，也不当成「检查更新失败」
    expect(el.textContent).not.toMatch(/社区版|商业版/);
    expect(el.textContent).not.toContain('检查更新失败');
    expect(el.textContent).not.toContain('已是最新版本');
  });

  it('老叫法 community_license_required（更新服务器没升级完）：当 license_required 处理', async () => {
    api.check.mockImplementation(async () =>
      rejected({
        claim_url: 'https://auth.example.com/community',
        code: 'community_license_required',
        message: 'x',
      }),
    );
    const el = await open();
    expect(el.querySelector('.up-reject')!.textContent).toContain(
      '在线更新需要授权码，免费的社区授权码就行',
    );
    expect(link(el, '去领免费授权码')).toBeDefined();
  });

  it('service_expired（售后服务到期）：说清不能在线更新、不能新买插件、网站和已买插件照常用，给「去续费」', async () => {
    api.check.mockImplementation(async () =>
      rejected({
        claim_url: 'https://auth.example.com/community',
        code: 'service_expired',
        message: '售后服务已到期',
        renew_url: 'https://auth.example.com/user/service?renew=1',
        service: SERVICE,
      }),
    );
    const el = await open();
    const card = el.querySelector('.up-reject')!;
    expect(card.textContent).toContain('售后服务已到期');
    expect(card.textContent).toContain(
      '售后服务已于 2026-11-30 到期：不能在线更新、不能新买插件；网站和已买插件照常使用。',
    );
    expect(card.textContent).toContain('续费后自动恢复，不用重新激活。');
    expect(card.textContent).not.toContain('不是故障');
    // 续费地址用错误里直接给的；这时候不给「去领免费授权码」
    expect(link(el, '去续费')!.getAttribute('href')).toBe(
      'https://auth.example.com/user/service?renew=1',
    );
    expect(link(el, '去领免费授权码')).toBeUndefined();
  });

  it('service_expired 没单独给 renew_url：用 service 里的；连 service 都没有就只剩「去系统授权」', async () => {
    api.check.mockImplementation(async () =>
      rejected({ code: 'service_expired', message: 'x', service: SERVICE }),
    );
    let el = await open();
    expect(link(el, '去续费')!.getAttribute('href')).toBe(
      'https://auth.example.com/user/service',
    );
    unmount?.();
    api.check.mockImplementation(async () =>
      rejected({ code: 'service_expired', message: 'x' }),
    );
    el = await open();
    const card = el.querySelector('.up-reject')!;
    expect(card.textContent).toContain(
      '售后服务已到期：不能在线更新、不能新买插件；网站和已买插件照常使用。',
    );
    expect(link(el, '去续费')).toBeUndefined();
    expect(card.textContent).toContain('去系统授权');
  });

  it('domain_mismatch：写出授权绑定的域名，给「去换绑授权」', async () => {
    api.check.mockImplementation(async () =>
      rejected({
        claim_url: 'https://auth.example.com/community',
        code: 'domain_mismatch',
        licensed_domain: 'old.example.com',
        message: 'x',
      }),
    );
    const el = await open();
    expect(el.querySelector('.up-reject')!.textContent).toContain(
      '授权绑定的是 old.example.com',
    );
    expect(link(el, '去换绑授权')).toBeDefined();
  });

  it('别的错误码（被吊销、过期、机器不符）：通用说法，带上更新服务器的说明', async () => {
    api.check.mockImplementation(async () =>
      rejected({ code: 'license_revoked', message: '授权已被吊销' }),
    );
    const el = await open();
    const card = el.querySelector('.up-reject')!;
    expect(card.textContent).toContain('授权不可用，在线更新已关闭');
    expect(card.textContent).toContain('网站功能照常使用');
    expect(card.textContent).toContain('更新服务器的说明：授权已被吊销');
  });
});

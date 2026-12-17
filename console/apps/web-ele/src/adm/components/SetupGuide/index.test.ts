import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 工作台顶部的配置引导 + 部署自检（2.6.3.0 主人 Q72）：
 *  - 后端启动时查出数据库缺表（关了自动迁移、升级时没跑 smart migrate），
 *    GET /v1/admin/setup/status 的 deploy_issues 里多一条 level=error 的 db_missing_tables；
 *  - 工作台顶部用红色醒目显示它（标题「数据库缺表：请先运行 smart migrate」、缺哪几张、能复制的命令），
 *    配置引导全部做完也照样显示；
 *  - 没有这一条就不显示（别的都配好时整块不出现）；反代那几类照旧是黄色。
 * 组件、Element Plus 是真的，请求层是假的。
 */
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: http }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ fullPath: '/', meta: {}, query: {} }),
  useRouter: () => ({
    push: vi.fn(),
    replace: vi.fn(),
    resolve: () => ({ matched: [{}] }),
  }),
}));
vi.mock('@vben/stores', () => ({
  getTabKey: () => '/',
  useAccessStore: () => ({}),
  useUserStore: () => ({ userInfo: { roles: ['super_admin'] } }),
}));

const { installKit, t } = await import('#/admin/kit');
const { default: SetupGuide } = await import('./index.vue');

const missingTables = {
  key: 'db_missing_tables',
  level: 'error',
  count: 2,
  title: '数据库缺表：请先运行 smart migrate',
  detail:
    '数据库里缺 2 张表（domain_tasks、mail_tasks），多半是关了自动迁移（APP_DATABASE_AUTO_MIGRATE=false）、升级时没跑 smart migrate。站点照常运行，但用到这些表的功能会报错。怎么办：停掉服务，在程序目录执行 ./smart migrate……',
  fix: './smart migrate',
};
const proxyIssue = {
  key: 'forwarded_proto',
  count: 3,
  title: '反向代理没有传协议头（X-Forwarded-Proto）',
  detail: '24 小时内有 3 次请求……',
  fix: 'proxy_set_header X-Forwarded-Proto $scheme;',
};
const done = (over = {}) => ({
  steps: [{ key: 'site', title: '站点信息', desc: '', done: true, required: false, path: '/site/info' }],
  total: 1,
  done: 1,
  completed: true,
  blocked: false,
  deploy_issues: [],
  ...over,
});
let reply: any = done();

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}
let unmount: (() => void) | undefined;
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(SetupGuide as any) });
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
const clean = (s?: null | string) => (s ?? '').replaceAll(/\s+/g, ' ').trim();

beforeEach(() => {
  document.body.innerHTML = '';
  http.get.mockReset();
  http.get.mockImplementation(async () => ({ data: { code: 0, data: reply } }));
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('工作台顶部：数据库缺表的醒目提示', () => {
  it('后端给了缺表那一条：配置都做完了也显示，红色，写清缺哪几张，给能复制的 smart migrate', async () => {
    reply = done({ deploy_issues: [missingTables] });
    const el = await open();
    expect(http.get).toHaveBeenCalledWith('/v1/admin/setup/status');
    const alerts = [...el.querySelectorAll('.sg-issue')];
    expect(alerts).toHaveLength(1);
    const a = alerts[0]!;
    expect(a.classList.contains('el-alert--error')).toBe(true);
    expect(a.classList.contains('is-error')).toBe(true);
    expect(clean(a.querySelector('.sg-issue-title')?.textContent)).toBe(
      '数据库缺表：请先运行 smart migrate',
    );
    expect(clean(a.querySelector('.sg-issue-detail')?.textContent)).toContain(
      'domain_tasks、mail_tasks',
    );
    expect(clean(a.querySelector('.sg-issue-fix code')?.textContent)).toBe(
      './smart migrate',
    );
    // 配置引导已经全部做完：只显示提示，不出引导步骤
    expect(el.querySelector('.sg-steps')).toBeNull();
  });

  it('和反代那几类一起出现时：缺表是红色，反代照旧黄色', async () => {
    reply = done({ deploy_issues: [missingTables, proxyIssue] });
    const el = await open();
    const alerts = [...el.querySelectorAll('.sg-issue')];
    expect(alerts.map((a) => a.classList.contains('el-alert--error'))).toEqual([
      true,
      false,
    ]);
    expect(alerts[1]!.classList.contains('el-alert--warning')).toBe(true);
  });

  it('没有这一条（也没有别的问题、配置都做完）：整块不显示', async () => {
    reply = done();
    const el = await open();
    expect(el.querySelector('.setup-guide')).toBeNull();
    expect(el.querySelector('.sg-issue')).toBeNull();
  });
});

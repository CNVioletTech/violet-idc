import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it, vi } from 'vitest';

// 菜单表只放数据；它引的类型模块要发请求，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));

const { adminGroups } = await import('#/admin/menu');

/**
 * 2.6.3.0 起只有一个版本、前端全部开源：所有页面都打进包，不再有「社区版构建剔掉商业版页面」
 * 「开源导出时删掉商业版源码」这两件事。这份测试看着这几条不被改回去：
 *  - 构建不再认 VITE_SMART_EDITION，也没有 edition-strip.ts；
 *  - 原来只进商业版的页面源码都在这个仓库里（开源导出不再删前端源码）；
 *  - 菜单表上的每一页都有真的页面文件（不会落到占位页）。
 */
const repo = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../..',
);
const app = path.join(repo, 'apps/web-ele');
const src = path.join(app, 'src');

function sources(dir: string, out: string[] = []): string[] {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) sources(p, out);
    else if (/\.(?:ts|vue)$/.test(e.name)) out.push(p);
  }
  return out;
}

/** 原来只进商业版构建的页面（2.6.2.0 的 edition-strip.ts 里登记的，相对 src/）；经典版的「控制台版本」已经拿掉，不在这里 */
const ONCE_COMMERCIAL_PAGES = [
  'views/account/access-keys.vue',
  'views/admin/access-keys.vue',
  'views/billing/insight.vue',
  'adm/views/customer/health/index.vue',
  'adm/views/analytics/reports/index.vue',
  'adm/views/ops/insight/index.vue',
  'views/admin/finance/approval-flows.vue',
  'adm/views/catalog/channel-codes/index.vue',
  'adm/views/platform/platform-keys/index.vue',
  'views/account/contracts.vue',
  'adm/views/finance/contracts/index.vue',
  'views/domain/contact-edit.vue',
  'views/domain/contacts.vue',
  'views/domain/detail.vue',
  'views/domain/list.vue',
  'views/domain/overview.vue',
  'views/domain/register.vue',
  'views/domain/tasks.vue',
  'views/domain/transfer.vue',
  'views/admin/domain/contacts.vue',
  'views/admin/domain/domains.vue',
  'views/admin/domain/orders.vue',
  'views/admin/domain/suffixes.vue',
  'views/billing/invoices.vue',
  'adm/views/finance/fapiao/index.vue',
  'views/account/transfers.vue',
  'views/admin/instance-transfers.vue',
  'views/mail/buy.vue',
  'views/mail/detail.vue',
  'views/mail/list.vue',
  'views/mail/overview.vue',
  'views/mail/tasks.vue',
  'views/admin/mail/editions.vue',
  'views/admin/mail/mailboxes.vue',
  'views/admin/mail/orders.vue',
  'adm/views/customer/membership/index.vue',
  'adm/views/platform/data-migration/index.vue',
  'views/account/realname.vue',
  'adm/views/admin-tenant/real-name/index.vue',
  'views/admin/customer/realname-records.vue',
  'views/admin/catalog/parts/product-realname.vue',
  'views/billing/referral.vue',
  'adm/views/finance/referral/index.vue',
  'views/billing/reseller.vue',
  'adm/views/customer/reseller/index.vue',
  'adm/views/ops/openapi/index.vue',
  'adm/views/logs/api/index.vue',
  'adm/views/platform/risk/index.vue',
  'views/admin/delivery/parts/route-tools.vue',
  'views/admin/catalog/upstream-batch.vue',
  'views/admin/catalog/parts/batch-source.vue',
  'views/admin/catalog/parts/batch-catalog.vue',
  'views/admin/catalog/parts/batch-settings.vue',
  'views/admin/catalog/parts/batch-preview.vue',
  'views/admin/catalog/parts/batch-result.vue',
];

/** 原来开源导出时要额外删掉的商业版专用源码（接口封装、算法、英文词条，相对 src/）：现在都留着 */
const ONCE_EXPORT_EXCLUDED = [
  'api/admin-approval-flows.ts',
  'adm/i18n/lang/en-approval-flows.ts',
  'admin/realname-records.ts',
  'api/admin-realname-records.ts',
  'api/admin-product-realname.ts',
  'adm/i18n/lang/en-realname-pro.ts',
  'api/admin-route-tools.ts',
  'adm/i18n/lang/en-route-tools.ts',
  'api/admin-upstream-batch.ts',
  'admin/upstream-batch.ts',
  'admin/upstream-batch-samples',
  'adm/i18n/lang/en-upstream-batch.ts',
];

describe('只有一个版本：构建不再分社区版 / 商业版', () => {
  it('没有 edition-strip.ts，vite 配置、turbo 配置、源码里都不再认 VITE_SMART_EDITION', () => {
    expect(fs.existsSync(path.join(app, 'edition-strip.ts'))).toBe(false);
    const flag = ['VITE', 'SMART', 'EDITION'].join('_');
    const strip = ['edition', 'strip'].join('-');
    const files = [
      path.join(app, 'vite.config.ts'),
      path.join(app, 'tsconfig.node.json'),
      path.join(repo, 'turbo.json'),
      ...sources(src),
    ];
    const self = fileURLToPath(import.meta.url);
    const hits = files
      .filter((p) => p !== self)
      .filter((p) => {
        const text = fs.readFileSync(p, 'utf8');
        return text.includes(flag) || text.includes(strip);
      })
      .map((p) => path.relative(repo, p));
    expect(hits).toEqual([]);
  });

  it('版本信息模块里没有构建期的版本常量，也没有「商业版功能」清单', async () => {
    const edition =
      await vi.importActual<Record<string, unknown>>('#/console/edition');
    for (const gone of [
      'BUILD_EDITION',
      'COMMUNITY_BUILD',
      'COMMERCIAL_FEATURES',
      'editionHas',
      'isCommunity',
    ]) {
      expect([gone, gone in edition]).toEqual([gone, false]);
    }
    // 还按后端 features 藏的只有站点自己能关的这几个模块
    expect(edition.MODULE_SWITCHES).toEqual([
      'access_key',
      'domain',
      'instance_transfer',
      'mail',
      'migration',
    ]);
  });
});

describe('所有页面都打进包、都进开源源码', () => {
  it('原来只进商业版的页面源码都在', () => {
    expect(ONCE_COMMERCIAL_PAGES).toHaveLength(55);
    const missing = ONCE_COMMERCIAL_PAGES.filter(
      (f) => !fs.existsSync(path.join(src, f)),
    );
    expect(missing).toEqual([]);
  });

  it('原来开源导出要删的接口封装、算法、英文词条都在', () => {
    const missing = ONCE_EXPORT_EXCLUDED.filter(
      (f) => !fs.existsSync(path.join(src, f)),
    );
    expect(missing).toEqual([]);
  });

  it('后台菜单表上的每一页、每个页签都有真的页面文件（不会落到占位页）', () => {
    const file = (x: { legacy?: string; view?: string }) =>
      x.view
        ? `views/admin${x.view}.vue`
        : `adm/views${x.legacy ?? ''}/index.vue`;
    const wanted = adminGroups.flatMap((g) =>
      g.pages.flatMap((p) => (p.tabs ? p.tabs.map((t) => file(t)) : [file(p)])),
    );
    expect(wanted.length).toBeGreaterThan(90);
    const missing = wanted.filter((f) => !fs.existsSync(path.join(src, f)));
    expect(missing).toEqual([]);
  });
});

describe('会进开源导出的源码', () => {
  it('注释里不带旧控制台在开发机上的目录名', () => {
    // 目录名拼出来写，免得这份测试自己被扫到
    const old = ['code', 'eleadmim'].join('_');
    const hits = sources(src)
      .filter((p) => fs.readFileSync(p, 'utf8').includes(old))
      .map((p) => path.relative(repo, p));
    expect(hits).toEqual([]);
  });
});

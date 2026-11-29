import type { Plugin } from 'vite';

import path from 'node:path';
import { fileURLToPath } from 'node:url';

/**
 * 社区版构建（VITE_SMART_EDITION=community）不打包商业版的页面。
 *
 * 下面按功能键（和后端 pkg/edition、前端 src/console/edition.ts 的 COMMERCIAL_FEATURES 是同一套）
 * 列出各功能的页面文件（相对 src/）。社区版构建时，这些文件一律换成一个空组件：路由里的
 * () => import(...)、import.meta.glob 展开的都一样，它们自己引的组件、接口也就跟着不进包了。
 * 运行期这些页面的路由、菜单、入口本来就由 editionHas 去掉（社区版构建里恒为假），空组件不会被渲染。
 *
 * 只列「页面」：被核心代码静态引用的公共部分（如购物车用到的 views/domain/parts/shared.ts）剔不掉，
 * 照常打包，靠运行期隐藏。新增商业版页面时在这里登记，开源导出要删的目录也照这份清单。
 */
export const COMMERCIAL_PAGES: Record<string, string[]> = {
  access_key: ['views/account/access-keys.vue', 'views/admin/access-keys.vue'],
  analytics: [
    'adm/views/resource/insight/index.vue',
    'adm/views/customer/health/index.vue',
    'adm/views/analytics/reports/index.vue',
    'adm/views/ops/insight/index.vue',
  ],
  channel: [
    'adm/views/catalog/channel-codes/index.vue',
    'adm/views/platform/platform-keys/index.vue',
  ],
  classic_console: ['views/admin/sys/console-ui.vue'],
  contract: [
    'adm/views/account/contracts/index.vue',
    'adm/views/finance/contracts/index.vue',
  ],
  domain: [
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
  ],
  fapiao: ['views/billing/invoices.vue', 'adm/views/finance/fapiao/index.vue'],
  instance_transfer: [
    'views/account/transfers.vue',
    'views/admin/instance-transfers.vue',
  ],
  mail: [
    'views/mail/buy.vue',
    'views/mail/detail.vue',
    'views/mail/list.vue',
    'views/mail/overview.vue',
    'views/mail/tasks.vue',
    'views/admin/mail/editions.vue',
    'views/admin/mail/mailboxes.vue',
    'views/admin/mail/orders.vue',
  ],
  membership: ['adm/views/customer/membership/index.vue'],
  migration: ['adm/views/platform/data-migration/index.vue'],
  realname: [
    'views/account/realname.vue',
    'adm/views/admin-tenant/real-name/index.vue',
  ],
  referral: [
    'adm/views/market/referral/index.vue',
    'adm/views/finance/referral/index.vue',
  ],
  reseller: [
    'adm/views/market/reseller/index.vue',
    'adm/views/customer/reseller/index.vue',
    'adm/views/ops/openapi/index.vue',
    'adm/views/logs/api/index.vue',
  ],
  risk: ['adm/views/platform/risk/index.vue'],
};

const STUB = '\0smart-community-stub.js';

/** 社区版构建时把商业版页面换成空组件；其他构建不挂这个插件 */
export function editionStrip(edition?: string): Plugin | undefined {
  if (edition !== 'community') return undefined;
  const src = fileURLToPath(new URL('src/', import.meta.url));
  const pages = new Set(
    Object.values(COMMERCIAL_PAGES)
      .flat()
      .map((rel) => path.join(src, rel)),
  );
  return {
    apply: 'build',
    enforce: 'pre',
    async resolveId(source, importer, options) {
      if (source.startsWith('\0') || !importer) return null;
      const r = await this.resolve(source, importer, {
        ...options,
        skipSelf: true,
      });
      if (!r || r.external) return null;
      return pages.has(r.id.split('?')[0] ?? '') ? STUB : null;
    },
    load(id) {
      if (id !== STUB) return null;
      return [
        "import { defineComponent } from 'vue';",
        '// 社区版构建里剔掉的商业版页面（见 apps/web-ele/edition-strip.ts）',
        "export default defineComponent({ name: 'CommunityStripped', render: () => null });",
      ].join('\n');
    },
    name: 'smart:community-strip',
  };
}

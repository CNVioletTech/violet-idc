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
  // 审批中心的多步审核配置（后台改造批次 C）
  approval_flow: ['views/admin/finance/approval-flows.vue'],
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
    // 2.6.0.0 需求表 #12：「实名认证 › 全部记录」页签、商品编辑弹窗里的「实名要求」一项（商品管理页按 glob 取它）。
    // 「设置实名状态」弹窗和变更记录（views/admin/customer/parts/）两个版本都有，不在这里
    'views/admin/customer/realname-records.vue',
    'views/admin/catalog/parts/product-realname.vue',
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
  upstream: [
    // 线路的两个迁移小工具（从规格生成线路、把已有实例归到线路，后台改造第三步一期）：
    // 商品编辑「可售范围」页签按 glob 取它，社区版构建里换成空组件
    'views/admin/delivery/parts/route-tools.vue',
    // 从上游批量导入商品（需求表 #3）：页面和各步的组件。admin/pages.ts 的 glob 会把 views/admin 下的 .vue 都展开，
    // 所以每个都要登记，社区版构建里才不带它们（和它们引的接口封装、算法）
    'views/admin/catalog/upstream-batch.vue',
    'views/admin/catalog/parts/batch-source.vue',
    'views/admin/catalog/parts/batch-catalog.vue',
    'views/admin/catalog/parts/batch-settings.vue',
    'views/admin/catalog/parts/batch-preview.vue',
    'views/admin/catalog/parts/batch-result.vue',
  ],
};

/**
 * 开源社区版导出时除了上面的页面，还要删的商业版专用源码（相对 code_console 根目录）：只给某个商业版页面用的
 * 接口封装、英文词条。构建不靠这份（页面换成空组件后它们本来就不进包），开源导出（后端仓库
 * scripts/export-community.sh 按 scripts/export/console-exclude.txt 删）要照这份登记；删掉后两版都能构建、单测照样过。
 * 页面文件本身也一起登记在这里，导出清单照抄即可。
 */
export const COMMERCIAL_EXPORT_EXCLUDE: Record<string, string[]> = {
  // 审批中心的多步审核配置：流程配置页、它的接口封装、它的英文词条（2026-12 主人定：不进开源源码）
  approval_flow: [
    'apps/web-ele/src/views/admin/finance/approval-flows.vue',
    'apps/web-ele/src/api/admin-approval-flows.ts',
    'apps/web-ele/src/adm/i18n/lang/en-approval-flows.ts',
  ],
  // 2.6.0.0 需求表 #12 里只在商业版的两块：「实名认证 › 全部记录」页签、商品的「实名要求」。
  // 页面、接口封装、页面背后的算法、英文词条和它们的单测。菜单表按 view 取页面（取不到是占位页，这一版本来也不显示），
  // 商品管理页按 glob 取「实名要求」那一项，删掉后两版照样能构建。
  // 两个版本都有的「设置实名状态」（api/admin-realname.ts、admin/realname-status.ts、views/admin/customer/parts/）不删
  realname: [
    'apps/web-ele/src/views/admin/customer/realname-records.vue',
    'apps/web-ele/src/views/admin/customer/realname-records.test.ts',
    'apps/web-ele/src/admin/realname-records.ts',
    'apps/web-ele/src/admin/realname-records.test.ts',
    'apps/web-ele/src/api/admin-realname-records.ts',
    'apps/web-ele/src/views/admin/catalog/parts/product-realname.vue',
    'apps/web-ele/src/views/admin/catalog/parts/product-realname.test.ts',
    'apps/web-ele/src/api/admin-product-realname.ts',
    // 商品管理页（两个版本都有）和这一项怎么接起来的单测：页面按 glob 取这一项，这份单测直接用它
    'apps/web-ele/src/adm/views/catalog/products/realname.test.ts',
    'apps/web-ele/src/adm/i18n/lang/en-realname-pro.ts',
    'apps/web-ele/src/views/admin/customer/realname-pro-i18n.test.ts',
  ],
  // 线路的两个迁移小工具（第三步一期，只在商业版）：工具弹窗、它的接口封装、它的英文词条。
  // 可售范围页签（parts/product-scope.vue）按 glob 取工具弹窗，删掉后不出那两个按钮，两版照样能构建
  upstream: [
    'apps/web-ele/src/views/admin/delivery/parts/route-tools.vue',
    'apps/web-ele/src/api/admin-route-tools.ts',
    'apps/web-ele/src/adm/i18n/lang/en-route-tools.ts',
    // 从上游批量导入商品（需求表 #3，只在商业版）：接口封装、页面背后的算法、它们的单测，
    // 和单测用的后端接口样例（后端 CNVioletTech/upstream-batch-import 测试存下来的真实出参）
    'apps/web-ele/src/api/admin-upstream-batch.ts',
    'apps/web-ele/src/api/admin-upstream-batch.test.ts',
    'apps/web-ele/src/admin/upstream-batch.ts',
    'apps/web-ele/src/admin/upstream-batch.test.ts',
    'apps/web-ele/src/admin/upstream-batch-samples',
    // 英文词条和看着它的单测
    'apps/web-ele/src/adm/i18n/lang/en-upstream-batch.ts',
    'apps/web-ele/src/views/admin/catalog/upstream-batch-i18n.test.ts',
    // 页面、各步的组件和它们的单测
    'apps/web-ele/src/views/admin/catalog/upstream-batch.vue',
    'apps/web-ele/src/views/admin/catalog/upstream-batch.test.ts',
    'apps/web-ele/src/views/admin/catalog/parts/batch-source.vue',
    'apps/web-ele/src/views/admin/catalog/parts/batch-source.test.ts',
    'apps/web-ele/src/views/admin/catalog/parts/batch-catalog.vue',
    'apps/web-ele/src/views/admin/catalog/parts/batch-catalog.test.ts',
    'apps/web-ele/src/views/admin/catalog/parts/batch-settings.vue',
    'apps/web-ele/src/views/admin/catalog/parts/batch-settings.test.ts',
    'apps/web-ele/src/views/admin/catalog/parts/batch-preview.vue',
    'apps/web-ele/src/views/admin/catalog/parts/batch-preview.test.ts',
    'apps/web-ele/src/views/admin/catalog/parts/batch-result.vue',
    'apps/web-ele/src/views/admin/catalog/parts/batch-result.test.ts',
    'apps/web-ele/src/views/admin/catalog/parts/batch-test-kit.ts',
  ],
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

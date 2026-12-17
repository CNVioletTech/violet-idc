import { requestClient } from '#/api/request';

/**
 * 业务线（GET /v1/product-lines，访客也能调）。
 * 接口约定：smart/reports/ndy-upstream-2026-12-01/API.md 第 1.1 节（项目 23 起侧栏按业务分）。
 *
 * 业务线分三种：
 *  - 内置线（type=builtin）：key 就是面板种类 vm / dedicated / baremetal / ssl / generic；
 *  - 自建线（type=custom）：管理员在后台新建，key 是 cl-<数字>，页面样式选 vm / dedicated / generic；
 *  - 固定线（type=fixed）：域名 domain、企业邮箱 mail。
 * 开通渠道（资源类型）只在后台出现，客户端拿不到渠道的名称和插件名。
 *
 * 2.5.0.0 / 2.5.0.1 的后端还是「一个资源类型一条线」（type=resource_type、key=rt-<id>），
 * console/lines.ts 照样能显示，连那样的后端时也不会白屏。
 */

/** 面板种类：前端按它选内置的页面结构（见 console/lines.ts 的 KIND_PANELS） */
export type LineKind =
  | 'baremetal'
  | 'dedicated'
  | 'domain'
  | 'generic'
  | 'mail'
  | 'ssl'
  | 'vm'
  | (string & {});

export interface LineIcon {
  /** builtin：内置 3D 图标（src/assets/line 下的文件名）；image：管理员上传的图片地址 */
  type: 'builtin' | 'image';
  value: string;
}

export interface ProductLine {
  /** 内置 / 自建线：至少一个开通渠道启用中；固定线：对应模块报告能卖 */
  available: boolean;
  /**
   * 仅固定线：不能卖、但客户中心入口要留着（收费的注册商 / 邮箱服务商授权停了，已有域名、邮箱照常续费、改解析，
   * 主人 Q84）。菜单、「我的域名 / 邮箱」看 available || entry（lineOn），新购入口只看 available（lineSellable）
   */
  entry?: boolean;
  /** 仅固定线：业务自己的细节（域名的在售后缀数、能力开关等） */
  detail?: Record<string, unknown>;
  icon: LineIcon;
  /** 登录客户在这条线下的数量（各渠道相加）；访客为 0 */
  instance_count: number;
  /** vm / dedicated / … / cl-3 / domain / mail。路由和筛选都用它 */
  key: string;
  kind: LineKind;
  /**
   * 归到这条线的开通渠道的旧 key（rt-<资源类型ID>，只有编号）。
   * 旧链接 /rt-12/…、旧的菜单定制按它换成新的 key
   */
  legacy_keys?: string[];
  name: string;
  /** 仅固定线、不可用时：原因（给管理员看的） */
  reason?: string;
  /** 老后端（一个资源类型一条线）才有 */
  resource_type_id?: number;
  sort_order: number;
  /** 和 name 同值 */
  title: string;
  /** builtin 内置 / custom 自建 / fixed 固定；老后端是 resource_type */
  type: 'builtin' | 'custom' | 'fixed' | 'resource_type' | (string & {});
  visible: boolean;
}

/** 已按 sort_order 排好；固定线不可用时也会返回（available=false） */
export async function listProductLines(): Promise<ProductLine[]> {
  const d = await requestClient.get<{ list: ProductLine[] }>(
    '/v1/product-lines',
    { noExpire: true, silent: true } as any,
  );
  return d?.list ?? [];
}

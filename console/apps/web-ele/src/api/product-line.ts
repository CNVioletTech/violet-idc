import { requestClient } from '#/api/request';

/**
 * 产品线（GET /v1/product-lines，访客也能调）。
 * 接口文档：smart/docs/console-api-2026-12.md 第 6 节。
 */

/** 面板种类：前端按它选内置的页面结构（见 console/lines.ts 的 KIND_PAGES） */
export type LineKind =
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
  /** 资源类型线：资源类型启用中；固定线：对应模块报告可用 */
  available: boolean;
  code: string;
  /** 仅固定线：业务自己的细节（域名的在售后缀数、能力开关等） */
  detail?: Record<string, unknown>;
  icon: LineIcon;
  /** 登录客户在这条线下的数量；访客为 0 */
  instance_count: number;
  /** 资源类型线 rt-<资源类型ID>，固定线 domain / mail。路由和筛选都用它 */
  key: string;
  kind: LineKind;
  kind_source: 'auto' | 'fixed' | 'manual';
  name: string;
  /** 仅固定线、不可用时：原因（给管理员看的） */
  reason?: string;
  resource_type_id: number;
  sort_order: number;
  /** 和 name 同值 */
  title: string;
  type: 'fixed' | 'resource_type';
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

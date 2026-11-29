import { requestClient } from '#/api/request';

/**
 * 顶栏全局搜索。客户端 GET /v1/search，管理端 GET /v1/admin/search。
 * 接口文档：smart/docs/console-api-2026-12.md 第 3 节。
 */

export interface SearchItem {
  /** 跳转用的字段，随类型不同（instance_id / order_no / ticket_id …） */
  extra?: Record<string, unknown>;
  id: number;
  subtitle: string;
  title: string;
  type: string;
}

export interface SearchGroup {
  items: SearchItem[];
  /** 类型的中文名；以后新加的类型前端不认识时就显示它 */
  label: string;
  type: string;
}

/** 没结果的类型不出现；组的先后由后端定 */
export async function globalSearch(
  keyword: string,
  admin = false,
  limit = 5,
): Promise<SearchGroup[]> {
  const d = await requestClient.get<{ groups?: SearchGroup[] }>(
    admin ? '/v1/admin/search' : '/v1/search',
    { params: { keyword, limit }, silent: true } as any,
  );
  return (d?.groups ?? []).filter((g) => g?.items?.length > 0);
}

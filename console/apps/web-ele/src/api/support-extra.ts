import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';

/**
 * 支持与服务里从旧控制台搬过来的两页用的接口：帮助文档、服务状态（登录后菜单里的一页和公开的 /status 页共用一个接口）。
 * 地址、入参、出参和旧页面用的 adm/api/smart/ticket.ts、adm/views/status 一字不差，只是换成客户端的请求层。
 */

/* ---------- 帮助文档 ---------- */

export interface KbArticle {
  category: string;
  /** 纯文本正文 */
  content: string;
  created_at: string;
  id: number;
  title: string;
  updated_at: string;
  views: number;
}

export async function listKbArticles(
  page: number,
  limit: number,
  keyword?: string,
): Promise<Paged<KbArticle>> {
  const d = await requestClient.get<Paged<KbArticle>>('/v1/kb/articles', {
    params: { limit, page, ...(keyword ? { keyword } : {}) },
  });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

export async function getKbArticle(id: number) {
  const d = await requestClient.get<{ article: KbArticle }>(
    `/v1/kb/articles/${id}`,
  );
  return d.article;
}

/* ---------- 服务状态 ---------- */

/** 某一天受影响的程度：0 正常，1 轻微影响，2 及以上服务中断 */
export interface StatusDay {
  date: string;
  impact: number;
}

export interface StatusComponent {
  description?: string;
  /** 近 90 天每天一格 */
  history?: StatusDay[];
  id: number;
  name: string;
  /** 1 正常 2 性能下降 3 部分故障 4 重大故障 5 维护中 */
  status: number;
  uptime?: string;
}

export interface StatusIncident {
  content?: string;
  description?: string;
  id: number;
  /** 2 是计划维护，其余是故障 */
  incident_type?: number;
  resolved_at?: string;
  started_at?: string;
  /** 1 调查中 2 已定位 3 修复中 4 已恢复 */
  status: number;
  title: string;
  /** JSON 字符串：[{ at, status, content }]，按时间排的进展 */
  updates?: string;
}

export interface ServiceStatus {
  components?: StatusComponent[];
  incidents?: StatusIncident[];
  /** 整体状态：取所有组件里最差的一个，1 正常 */
  overall_status?: number;
  updated_at?: string;
  uptime_90d?: string;
}

/**
 * 服务状态。公开接口，不带登录凭证也能取。
 * silent：公开页每分钟自动取一次，取不到时留着上一次的内容，不弹提示打扰访客；
 * 没登录也不会被送去登录页（接口不要求登录，不会回 401）。
 */
export function getServiceStatus(silent = false) {
  return requestClient.get<ServiceStatus>(
    '/v1/status',
    silent ? ({ silent: true } as any) : undefined,
  );
}

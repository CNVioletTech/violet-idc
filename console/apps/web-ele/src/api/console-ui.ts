import request from '#/adm/utils/request';

/**
 * 控制台版本的全站切换（只有带经典版的商业版有）。照 smart 仓库 docs/editions.md 第 4 节「经典版控制台」写。
 *
 *   GET /api/v1/admin/console-ui            → 全站设置、本浏览器的临时选择、经典版在不在
 *   PUT /api/v1/admin/console-ui {ui}       → 改全站设置，返回 redirect（/console/ 或 /classic/），前端直接跳过去
 *
 * 某个浏览器临时用另一套：任意控制台地址带 ?ui=new / ?ui=classic（?ui=auto 恢复跟随全站），后端记在 Cookie。
 */
export type ConsoleUi = 'classic' | 'new';

export interface ConsoleUiState {
  /** 本浏览器用 ?ui= 选过的；空串表示跟随全站 */
  browser_ui: '' | ConsoleUi;
  /** 这个二进制里有没有经典版 */
  classic_available: boolean;
  /** 本浏览器实际在用的 */
  current_ui: ConsoleUi;
  /** 两套控制台的地址前缀，如 { new: '/console/', classic: '/classic/' } */
  paths?: Partial<Record<ConsoleUi, string>>;
  /** PUT 才有：切换后要跳去的地址 */
  redirect?: string;
  /** 开关页面的地址 */
  switch_page?: string;
  /** 全站设置 */
  ui: ConsoleUi;
}

async function call<T>(method: 'get' | 'put', data?: unknown): Promise<T> {
  const r = await request.request({
    data,
    method,
    url: '/v1/admin/console-ui',
  });
  const body = r.data;
  // 管理后台的请求客户端把成功的包统一成了 code 0
  if (body?.code === 0) return body.data as T;
  throw new Error(String(body?.message || '操作失败'));
}

export const getConsoleUi = () => call<ConsoleUiState>('get');

export const setConsoleUi = (ui: ConsoleUi) =>
  call<ConsoleUiState>('put', { ui });

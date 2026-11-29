/** 后端接口返回的包。请求层把成功的包统一成 code 为 0 */
export interface ApiResult<T> {
  code: number;
  data?: T;
  message?: string;
}

/** 分页列表 */
export interface PageResult<T> {
  count: number;
  list: T[];
}

/** 分页查询的公共参数 */
export interface PageParam {
  limit?: number;
  /** asc 升序，desc 降序 */
  order?: string;
  page?: number;
  sort?: string;
}

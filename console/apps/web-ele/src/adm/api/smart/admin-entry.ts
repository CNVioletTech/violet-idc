/**
 * smart 计费后端 — 管理后台入口码
 *
 * 后台不和用户共用 /console/login，而是走 /console/e/<入口码>。
 * 入口码安装时随机生成，这里可查看与修改。改了旧链接立刻失效。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

export interface EntryCode {
  code: string;
  path: string;
}

async function unwrap<T>(p: Promise<{ data: ApiResult<any> }>): Promise<T> {
  const res = await p;
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}

export const getEntryCode = () =>
  unwrap<EntryCode>(request.get<ApiResult<any>>('/v1/admin/entry-code'));

/** 传空串表示随机生成 */
export const setEntryCode = (code: string) =>
  unwrap<EntryCode>(
    request.put<ApiResult<any>>('/v1/admin/entry-code', { code })
  );

/** 管理员自助改资料（昵称/邮箱/手机/备注/头像）；传空串表示清空，昵称与头像空串保持原值 */
export const updateAdminProfile = (body: {
  nickname?: string;
  email?: string;
  phone?: string;
  introduction?: string;
  avatar?: string;
}) =>
  request.put<ApiResult<unknown>>('/v1/admin/profile', body).then((res) => {
    if (res.data.code === 0) return;
    return Promise.reject(new Error(res.data.message));
  });

/**
 * 查更新被更新服务器拒绝时，页面该按哪一类说话、给哪个按钮。
 * 错误码照《接口约定》3.2（3）的总表；单独一个文件、不发请求，好写单测。
 */
import type { UpdateCheckError } from './update';

/** 被拒的原因归成几类，页面按类说话、给按钮 */
export type UpdateRejectKind =
  | 'domain_mismatch'
  | 'license_required'
  | 'other'
  | 'service_expired';

export function updateRejectKind(e?: null | UpdateCheckError): UpdateRejectKind {
  if (!e) return 'other';
  if (e.code === 'service_expired') return 'service_expired';
  if (
    e.not_activated ||
    e.code === 'license_required' ||
    e.code === 'community_license_required'
  )
    return 'license_required';
  if (e.code === 'domain_mismatch') return 'domain_mismatch';
  return 'other';
}

/** 续费页的地址：错误里直接给的优先，没有就用 service 里的 */
export const updateRenewUrl = (e?: null | UpdateCheckError) =>
  e?.renew_url || e?.service?.renew_url || '';

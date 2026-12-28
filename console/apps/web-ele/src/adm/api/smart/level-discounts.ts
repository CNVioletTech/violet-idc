/**
 * 等级的商品/分类专属折扣（会员等级与代理等级共用，kind 区分）。
 * 取值优先级：商品专属 > 所属分类 > 等级默认；折扣率 1 表示该商品不参与折扣。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

/** 1=会员等级 2=代理等级 */
export type LevelKind = 1 | 2;

export interface LevelDiscountItem {
  /** 1商品 2分类 */
  target_type: 1 | 2;
  target_id: number;
  target_name?: string;
  /** 折扣率 (0,1]，字符串，如 "0.8500" */
  discount: string;
}

export async function listLevelDiscounts(
  kind: LevelKind,
  levelId: number
): Promise<LevelDiscountItem[]> {
  const res = await request.get<ApiResult<{ list: LevelDiscountItem[] }>>(
    '/v1/admin/level-discounts',
    { params: { kind, level_id: levelId } }
  );
  if (res.data.code === 0) return res.data.data?.list ?? [];
  return Promise.reject(new Error(res.data.message));
}

/**
 * 整体替换该等级的全部条目。
 * 原来有、这次交空的，后端要 confirm_empty 才清空，否则回 10024；confirmEmpty 只在用户确认过「就是要清空」时传 true。
 */
export async function saveLevelDiscounts(
  kind: LevelKind,
  levelId: number,
  items: LevelDiscountItem[],
  confirmEmpty = false
) {
  const res = await request.put<ApiResult<unknown>>(
    '/v1/admin/level-discounts',
    {
      ...(confirmEmpty ? { confirm_empty: true } : {}),
      kind,
      level_id: levelId,
      items: items.map((i) => ({
        target_type: i.target_type,
        target_id: i.target_id,
        discount: i.discount
      }))
    }
  );
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

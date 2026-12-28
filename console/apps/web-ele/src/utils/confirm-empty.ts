import { ElMessageBox } from 'element-plus';

import { t } from '#/admin/kit';

/**
 * 「整份替换」的保存（计价项、阶梯、规格选项、等级商品折扣、角色权限）：没交上来的就删掉，空列表等于清空。
 * 后端定了规矩：库里原来有、这次交空的，请求里要明确带 confirm_empty: true，否则拦下回 10024。
 *
 * 页面这边的配合：取回来不是空的、现在要交空的，先问用户一次，确认了才带标记；
 * 取回来本来就是空的（还没配过）不用问，也不带标记。配 utils/load-gate.ts 一起用——
 * 「取回来几条」必须是闸门里真取到的那份，没取到时根本走不到这里。
 *
 *   const sure = await confirmEmptyReplace(loaded.length, payload.length, t('这次保存会把…全部删掉。确定要清空吗？'));
 *   if (sure === null) return;            // 用户点了取消
 *   await save(id, payload, sure);        // sure 为 true 时带 confirm_empty
 *
 * @returns false 不是清空，照常保存、不带标记；true 用户确认了，带上标记；null 用户取消，不要保存
 */
export async function confirmEmptyReplace(
  loadedCount: number,
  savingCount: number,
  message: string,
): Promise<boolean | null> {
  if (savingCount > 0 || loadedCount <= 0) return false;
  try {
    await ElMessageBox.confirm(message, t('确认清空'), {
      cancelButtonText: t('取消'),
      confirmButtonText: t('清空并保存'),
      type: 'warning',
    });
    return true;
  } catch {
    return null;
  }
}

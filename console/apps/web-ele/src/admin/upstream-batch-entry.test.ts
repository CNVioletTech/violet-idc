import { describe, expect, it, vi } from 'vitest';

// menu.ts 只放数据；它引的类型模块要发请求，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));

const { adminGroups } = await import('./menu');
const {
  UPSTREAM_BATCH_AUTHORITY,
  UPSTREAM_BATCH_PATH,
  upstreamBatchEntryShown,
} = await import('./upstream-batch-entry');

/** 商品管理列表顶上「从上游批量导入」按钮的显示条件 */
describe('「从上游批量导入」的入口', () => {
  it('有「商品-批量导入上游目录」权限点就显示（2.6.3.0 起不再分版本）', () => {
    expect(
      upstreamBatchEntryShown(
        (a) => a === 'admin:products:upstream-batch:catalog:get',
      ),
    ).toBe(true);
    // 角色没有这个权限点（只有老的「商品-跟随上游导入」不算）
    expect(
      upstreamBatchEntryShown(
        (a) => a === 'admin:products:import-upstream:post',
      ),
    ).toBe(false);
  });

  it('和菜单表里那一页用的是同一个地址、权限点；那一页不占菜单、高亮落在商品管理', () => {
    const page = adminGroups
      .flatMap((g) => g.pages)
      .find((p) => p.path === UPSTREAM_BATCH_PATH);
    expect(page).toMatchObject({
      active: '/catalog/products',
      authority: UPSTREAM_BATCH_AUTHORITY,
      hide: true,
      title: '从上游批量导入',
      view: '/catalog/upstream-batch',
    });
  });
});

import { describe, expect, it, vi } from 'vitest';

// menu.ts 只放数据；它引的类型模块要发请求，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));

const { adminNav } = await import('./menu');
const {
  UPSTREAM_BATCH_AUTHORITY,
  UPSTREAM_BATCH_FEATURE,
  UPSTREAM_BATCH_PATH,
  upstreamBatchEntryShown,
} = await import('./upstream-batch-entry');

/** 商品管理列表顶上「从上游批量导入」按钮的显示条件 */
describe('「从上游批量导入」的入口', () => {
  it('商业版（有上游对接）且有「商品-批量导入上游目录」权限点才显示', () => {
    const pro = (f: string) => f === 'upstream';
    const ce = () => false;
    const has = (a: string) =>
      a === 'admin:products:upstream-batch:catalog:get';
    expect(upstreamBatchEntryShown(pro, has)).toBe(true);
    // 社区版：有权限点也不显示
    expect(upstreamBatchEntryShown(ce, has)).toBe(false);
    // 商业版但角色没有这个权限点（只有老的「商品-跟随上游导入」不算）
    expect(
      upstreamBatchEntryShown(
        pro,
        (a) => a === 'admin:products:import-upstream:post',
      ),
    ).toBe(false);
  });

  it('和菜单表里那一页用的是同一个地址、权限点、功能键；那一页不占菜单、高亮落在商品管理', () => {
    const page = adminNav
      .flatMap((top) => top.sections.flatMap((s) => s.pages))
      .find((p) => p.path === UPSTREAM_BATCH_PATH);
    expect(page).toMatchObject({
      active: '/catalog/products',
      authority: UPSTREAM_BATCH_AUTHORITY,
      edition: UPSTREAM_BATCH_FEATURE,
      hide: true,
      title: '从上游批量导入',
      view: '/catalog/upstream-batch',
    });
  });
});

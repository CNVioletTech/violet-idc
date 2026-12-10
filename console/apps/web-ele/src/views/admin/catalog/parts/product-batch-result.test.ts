import type { BatchResult } from '#/api/admin-products';

import { h, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import {
  button,
  click,
  links,
  mount,
  rowOf,
  text,
  tick,
} from './product-test-kit';

/**
 * 商品批量操作的结果弹窗（需求表 #16）。组件用真的，数据照后端《接口约定》第 4、5 条：
 *  - 批量删除：有实例在用的被跳过，列出是哪些、为什么；能一键把在用的改成下架，能点过去看是哪些实例；
 *  - 不存在的、写库失败的也列出来，但不算进「把在用的下架」；
 *  - 批量上下架的结果里没有「下架」按钮。
 */
vi.mock('#/admin/kit', async () => {
  const { kitStub } = await import('./product-test-kit');
  return kitStub({});
});

const { default: ProductBatchResult } =
  await import('./product-batch-result.vue');

const DELETED: BatchResult = {
  done: [{ id: 12, name: '香港 2C4G' }],
  skipped: [
    {
      id: 13,
      in_use_count: 2,
      name: '香港 4C8G',
      reason: 'in_use',
      reason_text: '还有 2 台在用',
    },
    {
      id: 14,
      in_use_count: 1,
      name: '十堰 E5',
      reason: 'in_use',
      reason_text: '还有 1 台在用',
    },
    {
      id: 99,
      in_use_count: 0,
      name: '',
      reason: 'not_found',
      reason_text: '商品不存在或已删除',
    },
  ],
};

async function open(props: Record<string, unknown>) {
  const state = reactive({ offline: [] as number[][], shown: true });
  const m = mount(() =>
    h(ProductBatchResult as any, {
      canOffline: true,
      canSeeInstances: true,
      kind: 'delete',
      result: DELETED,
      ...props,
      modelValue: state.shown,
      onOffline: (ids: number[]) => state.offline.push(ids),
      'onUpdate:modelValue': (v: boolean) => (state.shown = v),
    }),
  );
  await tick();
  return { ...m, state };
}

beforeEach(() => {
  document.body.innerHTML = '';
});

describe('商品批量操作的结果', () => {
  it('批量删除：一句话说完删了几个、跳过几个，列出跳过的和原因', async () => {
    const p = await open({});
    expect(text()).toContain('批量删除结果');
    expect(text()).toContain('已删除 1 个商品，跳过 3 个');
    expect(text()).toContain('有实例在用的商品不能删除');
    expect(text(rowOf('香港 4C8G')!)).toContain('还有 2 台在用');
    expect(text(rowOf('十堰 E5')!)).toContain('还有 1 台在用');
    // 后端查不到名字的写编号
    expect(text(rowOf('#99')!)).toContain('商品不存在或已删除');
    p.unmount();
  });

  it('有实例在用的能点过去看是哪些实例；别的原因没有这个链接', async () => {
    const p = await open({});
    const to = (id: number) =>
      JSON.stringify({
        path: '/res/instances',
        query: { product_id: String(id) },
      });
    expect(links()).toEqual([
      ['查看实例', to(13)],
      ['查看实例', to(14)],
    ]);
    p.unmount();
  });

  it('不能看实例列表的管理员：没有「查看实例」那一列', async () => {
    const p = await open({ canSeeInstances: false });
    expect(links()).toEqual([]);
    expect(text()).not.toContain('查看实例');
    p.unmount();
  });

  it('「把在用的 2 个下架」：只带有实例在用的那几个', async () => {
    const p = await open({});
    await click('把在用的 2 个下架');
    expect(p.state.offline).toEqual([[13, 14]]);
    p.unmount();
  });

  it('没有批量上下架权限点、或跳过的都不是因为在用：没有下架按钮', async () => {
    let p = await open({ canOffline: false });
    expect(button('把在用的 2 个下架')).toBeUndefined();
    p.unmount();
    p = await open({
      result: { done: [], skipped: [DELETED.skipped[2]!] },
    });
    expect(text()).toContain('已删除 0 个商品，跳过 1 个');
    expect(
      [...document.querySelectorAll('button')].map((b) => text(b).trim()),
    ).toEqual(['关闭']);
    p.unmount();
  });

  it('批量下架的结果：标题、说法跟着变，没有下架按钮', async () => {
    const p = await open({
      kind: 'offline',
      result: {
        done: [{ id: 13, name: '香港 4C8G' }],
        skipped: [DELETED.skipped[2]!],
      },
    });
    expect(text()).toContain('批量下架结果');
    expect(text()).toContain('已下架 1 个商品，跳过 1 个');
    expect(text()).toContain('下面这些没有处理');
    expect(text()).not.toContain('不能删除');
    expect(button('关闭')).toBeDefined();
    expect(
      [...document.querySelectorAll('button')].some((b) =>
        text(b).trim().endsWith('下架'),
      ),
    ).toBe(false);
    p.unmount();
  });

  it('点关闭：收起弹窗', async () => {
    const p = await open({});
    await click('关闭');
    expect(p.state.shown).toBe(false);
    p.unmount();
  });
});

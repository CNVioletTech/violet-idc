import type { BatchResult, UpstreamSource } from '#/api/admin-products';

import { describe, expect, it, vi } from 'vitest';

import {
  BATCH_STATUS,
  batchLabel,
  batchSummary,
  collectAllProducts,
  deleteBlocked,
  filterableSources,
  instancesOfProduct,
  inUseOf,
  PICK_ALL_MAX,
  pickedOf,
  skippedInUse,
  skippedName,
  skipReason,
  sourceFilter,
  sourceKey,
  sourceLabel,
} from './product-ops';

/**
 * 商品管理列表 2.6.0.0 新加的几样背后的算法（需求表 #13–#16）：
 * 「在用」的数字去哪、上游来源筛选带什么参数、「选中筛选出的全部」怎么取全、批量操作做完怎么说、删除被拦下怎么说。
 * 数据照后端《接口约定》里的样例写。
 */
const t = (s: string, p?: Record<string, unknown>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k: string) => String(p?.[k] ?? ''));

const SOURCES: UpstreamSource[] = [
  {
    batches: [
      {
        at: '2026-12-06T15:04:05+08:00',
        batch: 'bj1733650000123',
        product_count: 30,
      },
    ],
    endpoint_id: 2,
    endpoint_title: '上游 A',
    product_count: 35,
    provisioner: 'zjmf',
    provisioner_title: '智简魔方财务',
  },
  {
    batches: [],
    endpoint_id: 0,
    endpoint_title: '',
    product_count: 4,
    provisioner: 'manual',
    provisioner_title: '手动开通',
  },
];

describe('「在用」那一列', () => {
  it('点数字去实例列表，按商品筛（参数名 product_id）', () => {
    expect(instancesOfProduct(12)).toEqual({
      path: '/res/instances',
      query: { product_id: '12' },
    });
  });

  it('台数：没有这个字段、不是数字、负数都当 0', () => {
    expect(inUseOf({ in_use_count: 7 })).toBe(7);
    expect(inUseOf({ in_use_count: '3' })).toBe(3);
    expect(inUseOf({})).toBe(0);
    expect(inUseOf(undefined)).toBe(0);
    expect(inUseOf({ in_use_count: 'x' })).toBe(0);
    expect(inUseOf({ in_use_count: -1 })).toBe(0);
  });
});

describe('上游来源筛选', () => {
  it('选项的名字：对接平台 · 接入点（商品数）；没填接入点的写「全局配置 / 未填接入点」', () => {
    expect(sourceLabel(SOURCES[0]!, t)).toBe('智简魔方财务 · 上游 A（35）');
    expect(sourceLabel(SOURCES[1]!, t)).toBe(
      '手动开通 · 全局配置 / 未填接入点（4）',
    );
    // 插件没装时后端回退成模块名；接入点没名字的写编号
    expect(
      sourceLabel(
        { ...SOURCES[0]!, endpoint_title: '', provisioner_title: '' },
        t,
      ),
    ).toBe('zjmf · 接入点 #2（35）');
  });

  it('选中一个来源：列表带 provisioner + endpoint_id；接入点 0 也照带', () => {
    expect(sourceFilter(SOURCES, sourceKey(SOURCES[0]!))).toEqual({
      endpoint_id: 2,
      provisioner: 'zjmf',
    });
    expect(sourceFilter(SOURCES, 'manual|0')).toEqual({
      endpoint_id: 0,
      provisioner: 'manual',
    });
  });

  it('再选中一批批量导入：多带 import_batch；批次不是这个来源的不带', () => {
    expect(sourceFilter(SOURCES, 'zjmf|2', 'bj1733650000123')).toEqual({
      endpoint_id: 2,
      import_batch: 'bj1733650000123',
      provisioner: 'zjmf',
    });
    expect(sourceFilter(SOURCES, 'manual|0', 'bj1733650000123')).toEqual({
      endpoint_id: 0,
      provisioner: 'manual',
    });
  });

  it('没选、或选的来源已经不在选项里：不筛', () => {
    expect(sourceFilter(SOURCES, undefined)).toEqual({});
    expect(sourceFilter(SOURCES, '')).toEqual({});
    expect(sourceFilter(SOURCES, 'zjmf|9', 'bj1733650000123')).toEqual({});
  });

  it('没设对接模块、也没填接入点的那一组后端筛不出来：下拉里不给；只是没有对接模块、填了接入点的留着', () => {
    const none = { ...SOURCES[1]!, provisioner: '', provisioner_title: '' };
    const onlyEndpoint = { ...SOURCES[0]!, provisioner: '' };
    expect(filterableSources([...SOURCES, none, onlyEndpoint])).toEqual([
      ...SOURCES,
      onlyEndpoint,
    ]);
    expect(filterableSources([])).toEqual([]);
  });

  it('批次的名字：导入时间 + 个数；时间认不出来的原样写', () => {
    const at = new Date(2026, 11, 6, 15, 4, 5).toISOString();
    expect(batchLabel({ at, batch: 'b1', product_count: 30 }, t)).toBe(
      '2026-12-06 15:04 导入的 30 个',
    );
    expect(
      batchLabel({ at: '很久以前', batch: 'b2', product_count: 1 }, t),
    ).toBe('很久以前 导入的 1 个');
  });
});

describe('选中筛选出的全部', () => {
  const rows = (from: number, n: number) =>
    Array.from({ length: n }, (_, i) => ({
      id: from + i,
      in_use_count: (from + i) % 50 === 0 ? 2 : 0,
      name: `商品 ${from + i}`,
      status: 1,
    }));

  it('一页一页取到全：每页 100 个，取够总数就停', async () => {
    const fetchPage = vi.fn(async (page: number, limit: number) => ({
      count: 230,
      list: rows(
        (page - 1) * limit + 1,
        Math.min(limit, 230 - (page - 1) * limit),
      ),
    }));
    const r = await collectAllProducts(fetchPage);
    expect(fetchPage.mock.calls).toEqual([
      [1, 100],
      [2, 100],
      [3, 100],
    ]);
    expect(r.truncated).toBe(false);
    expect(r.list).toHaveLength(230);
    expect(r.list[0]).toEqual({
      id: 1,
      in_use_count: 0,
      name: '商品 1',
      status: 1,
    });
    expect(r.list[49]!.in_use_count).toBe(2);
    expect(r.list.at(-1)!.id).toBe(230);
  });

  it('取的过程中有商品被删了（后面的页是空的）：停，不转个没完', async () => {
    const fetchPage = vi.fn(async (page: number) => ({
      count: 150,
      list: page === 1 ? rows(1, 100) : [],
    }));
    const r = await collectAllProducts(fetchPage);
    expect(fetchPage).toHaveBeenCalledTimes(2);
    expect(r.list).toHaveLength(100);
    expect(r.truncated).toBe(false);
  });

  it('后端不认页码（每页都回同一批）：停', async () => {
    const fetchPage = vi.fn(async () => ({ count: 500, list: rows(1, 100) }));
    const r = await collectAllProducts(fetchPage);
    expect(fetchPage).toHaveBeenCalledTimes(2);
    expect(r.list).toHaveLength(100);
  });

  it(`超过 ${PICK_ALL_MAX} 个：只取这么多，告诉调用方没取全`, async () => {
    const fetchPage = vi.fn(async (page: number, limit: number) => ({
      count: PICK_ALL_MAX + 300,
      list: rows((page - 1) * limit + 1, limit),
    }));
    const r = await collectAllProducts(fetchPage);
    expect(r.list).toHaveLength(PICK_ALL_MAX);
    expect(r.truncated).toBe(true);
    expect(fetchPage).toHaveBeenCalledTimes(PICK_ALL_MAX / 100);
  });

  it('一个都没有', async () => {
    const r = await collectAllProducts(async () => ({ count: 0, list: [] }));
    expect(r).toEqual({ list: [], truncated: false });
  });

  it('勾中的行 → 批量操作要的那几样；没有编号的不要', () => {
    expect(
      pickedOf([
        { id: 12, in_use_count: 7, name: '香港 2C4G', status: 1, code: 'x' },
        { name: '没编号' },
      ]),
    ).toEqual([{ id: 12, in_use_count: 7, name: '香港 2C4G', status: 1 }]);
  });
});

describe('批量操作的结果', () => {
  const RESULT: BatchResult = {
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
        id: 99,
        in_use_count: 0,
        name: '',
        reason: 'not_found',
        reason_text: '商品不存在或已删除',
      },
    ],
  };

  it('一句话：做成几个、跳过几个', () => {
    expect(batchSummary('delete', RESULT, t)).toBe(
      '已删除 1 个商品，跳过 2 个',
    );
    expect(batchSummary('offline', { done: RESULT.done, skipped: [] }, t)).toBe(
      '已下架 1 个商品',
    );
    expect(batchSummary('online', { done: [], skipped: [] }, t)).toBe(
      '已上架 0 个商品',
    );
  });

  it('批量上架 / 下架对应的状态', () => {
    expect(BATCH_STATUS).toEqual({ offline: 2, online: 1 });
  });

  it('因为有实例在用才没删掉的那几个', () => {
    expect(skippedInUse(RESULT).map((s) => s.id)).toEqual([13]);
  });

  it('跳过的原因用后端拼好的那句；没给时按 reason 自己说', () => {
    expect(skipReason(RESULT.skipped[0]!, t)).toBe('还有 2 台在用');
    expect(
      skipReason(
        { ...RESULT.skipped[0]!, in_use_count: 5, reason_text: '' },
        t,
      ),
    ).toBe('还有 5 台在用');
    expect(skipReason({ ...RESULT.skipped[1]!, reason_text: '' }, t)).toBe(
      '商品不存在或已删除',
    );
    expect(
      skipReason({ id: 1, name: 'x', reason: 'failed', reason_text: '' }, t),
    ).toBe('没有做成，可以再试一次');
  });

  it('后端查不到名字的写编号', () => {
    expect(skippedName(RESULT.skipped[0]!)).toBe('香港 4C8G');
    expect(skippedName(RESULT.skipped[1]!)).toBe('#99');
  });
});

describe('删一个商品被拦下', () => {
  it('上架着的：说清几台在用，引导去下架', () => {
    const b = deleteBlocked({ name: '香港 2C4G', status: 1 }, 3, t);
    expect(b.title).toBe('不能删除');
    expect(b.canOffline).toBe(true);
    expect(b.message).toContain('「香港 2C4G」还有 3 台实例在用，不能删除。');
    expect(b.message).toContain('请先下架');
    expect(b.message).toContain('已有客户照常续费、升级降级');
  });

  it('草稿也能下架', () => {
    expect(deleteBlocked({ name: 'x', status: 3 }, 1, t).canOffline).toBe(true);
  });

  it('已经下架的：没有别的要做，等实例终止', () => {
    const b = deleteBlocked({ name: '老款 1C1G', status: 2 }, 1, t);
    expect(b.canOffline).toBe(false);
    expect(b.message).toContain('「老款 1C1G」还有 1 台实例在用，不能删除。');
    expect(b.message).toContain('已经下架');
    expect(b.message).not.toContain('请先下架');
  });
});

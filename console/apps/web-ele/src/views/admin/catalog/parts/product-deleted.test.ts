import type { DeletedProduct } from '#/api/admin-products';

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
 * 「已删除商品」弹窗（需求表 #13）。组件用真的，接口换成假的，数据照后端《接口约定》第 6、7 条：
 *  - 打开就列出删掉的商品：名字、分类（分类也被删了的标出来）、删除时间、在用台数（能点过去看实例）；
 *  - 一键恢复：原来上架的恢复成下架，说一声；分类 / 资源类型已被删的把后端的提醒弹出来；恢复完列表重新取、通知列表页；
 *  - 没有「商品-恢复」权限点的只能看。
 */
const msg = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', async () => {
  const { kitStub } = await import('./product-test-kit');
  return kitStub(msg);
});
const api = vi.hoisted(() => ({
  listDeletedProducts: vi.fn(),
  restoreProduct: vi.fn(),
}));
vi.mock('#/api/admin-products', () => api);

const { default: ProductDeleted } = await import('./product-deleted.vue');

const row = (over: Partial<DeletedProduct> = {}): DeletedProduct => ({
  category_id: 3,
  category_name: '香港云',
  code: 'prod-old',
  deleted_at: '2026-12-08 19:30:00',
  endpoint_id: 2,
  id: 8,
  in_use_count: 1,
  name: '老款 1C1G',
  provisioner: 'zjmf',
  status: 2,
  ...over,
});
/** 库里已删除的商品；接口照页码切 */
let deleted: DeletedProduct[] = [];

async function open(props: Record<string, unknown> = {}) {
  const state = reactive({ restored: [] as number[], shown: false });
  const m = mount(() =>
    h(ProductDeleted as any, {
      canRestore: true,
      canSeeInstances: true,
      ...props,
      modelValue: state.shown,
      onRestored: (id: number) => state.restored.push(id),
      'onUpdate:modelValue': (v: boolean) => (state.shown = v),
    }),
  );
  await tick();
  state.shown = true;
  await tick();
  return { ...m, state };
}
const asked = () => api.listDeletedProducts.mock.calls.map((c) => c[0]);

beforeEach(() => {
  document.body.innerHTML = '';
  for (const f of Object.values(msg)) f.mockClear();
  deleted = [
    row(),
    row({
      category_name: '',
      id: 9,
      in_use_count: 0,
      name: '十堰 E5',
      status: 1,
    }),
  ];
  api.listDeletedProducts.mockReset();
  api.listDeletedProducts.mockImplementation(
    async ({ limit, name, page }: any) => {
      const hit = deleted.filter((d) => !name || d.name.includes(name));
      return {
        count: hit.length,
        list: hit.slice((page - 1) * limit, page * limit),
      };
    },
  );
  api.restoreProduct.mockReset();
  api.restoreProduct.mockImplementation(async (id: number) => {
    const p = deleted.find((d) => d.id === id)!;
    deleted = deleted.filter((d) => d.id !== id);
    return {
      id,
      name: p.name,
      status: p.status === 1 ? 2 : p.status,
      warnings: [],
    };
  });
});

describe('已删除商品', () => {
  it('没打开时不取；打开就取第一页，列出名字、分类、删除时间、在用台数', async () => {
    const m = mount(() => h(ProductDeleted as any, { modelValue: false }));
    await tick();
    expect(api.listDeletedProducts).not.toHaveBeenCalled();
    m.unmount();

    const p = await open();
    expect(asked()).toEqual([{ limit: 10, name: undefined, page: 1 }]);
    const a = text(rowOf('老款 1C1G')!);
    expect(a).toContain('香港云');
    expect(a).toContain('2026-12-08 19:30:00');
    expect(a).toContain('1 台');
    // 分类也被删了的标出来；没人在用的写 0
    const b = text(rowOf('十堰 E5')!);
    expect(b).toContain('分类已删除');
    expect(rowOf('十堰 E5')!.querySelector('.pd-none')!.textContent).toBe('0');
    // 说明：恢复后是什么样
    expect(text()).toContain('原来上架的会先恢复成下架');
    p.unmount();
  });

  it('在用的台数点了去实例列表按这个商品筛；不能看实例列表的只显示数字', async () => {
    let p = await open();
    expect(links()).toEqual([
      [
        '1 台',
        JSON.stringify({ path: '/res/instances', query: { product_id: '8' } }),
      ],
    ]);
    p.unmount();
    p = await open({ canSeeInstances: false });
    expect(links()).toEqual([]);
    expect(text(rowOf('老款 1C1G')!)).toContain('1 台');
    p.unmount();
  });

  it('恢复一个下架的：调恢复接口，提示已恢复，列表重新取，通知列表页', async () => {
    const p = await open();
    await click('恢复', rowOf('老款 1C1G')!);
    expect(api.restoreProduct).toHaveBeenCalledWith(8);
    expect(msg.success).toHaveBeenCalledWith(
      '已恢复「老款 1C1G」，现在是下架，确认无误后再上架',
    );
    expect(p.state.restored).toEqual([8]);
    expect(asked()).toHaveLength(2);
    expect(rowOf('老款 1C1G')).toBeUndefined();
    expect(rowOf('十堰 E5')).toBeDefined();
    p.unmount();
  });

  it('原来上架的恢复成下架：同样说「现在是下架」；草稿恢复后还是草稿，不提下架', async () => {
    const p = await open();
    await click('恢复', rowOf('十堰 E5')!);
    expect(msg.success).toHaveBeenLastCalledWith(
      '已恢复「十堰 E5」，现在是下架，确认无误后再上架',
    );
    deleted = [row({ id: 10, name: '草稿商品', status: 3 })];
    await click('查询');
    await click('恢复', rowOf('草稿商品')!);
    expect(msg.success).toHaveBeenLastCalledWith('已恢复「草稿商品」');
    p.unmount();
  });

  it('分类 / 资源类型已被删：恢复成功，把后端的提醒弹出来让管理员接着处理', async () => {
    api.restoreProduct.mockResolvedValue({
      id: 9,
      name: '十堰 E5',
      status: 2,
      warnings: [
        '原来的分类已被删除，请编辑商品重新选分类',
        '原来的资源类型已被删除，请编辑商品重新选资源类型',
      ],
    });
    const p = await open();
    await click('恢复', rowOf('十堰 E5')!);
    const box = document.querySelector('.el-message-box') as HTMLElement;
    expect([...box.querySelectorAll('p')].map((x) => x.textContent)).toEqual([
      '已恢复「十堰 E5」，现在是下架，确认无误后再上架',
      '原来的分类已被删除，请编辑商品重新选分类',
      '原来的资源类型已被删除，请编辑商品重新选资源类型',
    ]);
    expect(msg.success).not.toHaveBeenCalled();
    expect(p.state.restored).toEqual([9]);
    await click('知道了', box);
    p.unmount();
  });

  it('恢复失败（别人已经恢复过了）：提示后端那句话，列表重新取，不通知列表页', async () => {
    api.restoreProduct.mockRejectedValue(new Error('商品没有被删除，不用恢复'));
    const p = await open();
    await click('恢复', rowOf('老款 1C1G')!);
    expect(msg.error).toHaveBeenCalledWith('商品没有被删除，不用恢复');
    expect(asked()).toHaveLength(2);
    expect(p.state.restored).toEqual([]);
    p.unmount();
  });

  it('没有「商品-恢复」权限点：只能看，没有恢复按钮', async () => {
    const p = await open({ canRestore: false });
    expect(rowOf('老款 1C1G')).toBeDefined();
    expect(button('恢复')).toBeUndefined();
    p.unmount();
  });

  it('按名称查：带上名称、回到第一页', async () => {
    const p = await open();
    const input = document.querySelector('.pd-kw input') as HTMLInputElement;
    input.value = ' 十堰 ';
    input.dispatchEvent(new Event('input'));
    await click('查询');
    expect(asked().at(-1)).toEqual({ limit: 10, name: '十堰', page: 1 });
    expect(rowOf('老款 1C1G')).toBeUndefined();
    expect(rowOf('十堰 E5')).toBeDefined();
    p.unmount();
  });

  it('超过一页才出翻页；恢复掉最后一页的最后一个：退回上一页', async () => {
    deleted = Array.from({ length: 11 }, (_, i) =>
      row({ id: 100 + i, in_use_count: 0, name: `批量删的 ${i + 1} 号` }),
    );
    const p = await open();
    expect(document.querySelector('.el-pagination')).toBeTruthy();
    const pages = [...document.querySelectorAll('.el-pager li')];
    (pages.at(-1) as HTMLElement).click();
    await tick();
    expect(asked().at(-1)).toEqual({ limit: 10, name: undefined, page: 2 });
    await click('恢复', rowOf('批量删的 11 号')!);
    // 第 2 页空了：重新取第 1 页
    expect(asked().at(-1)).toEqual({ limit: 10, name: undefined, page: 1 });
    expect(rowOf('批量删的 1 号')).toBeDefined();
    p.unmount();
  });

  it('一个删掉的都没有：写「没有已删除的商品」', async () => {
    deleted = [];
    const p = await open();
    expect(text()).toContain('没有已删除的商品');
    expect(document.querySelector('.el-pagination')).toBeFalsy();
    p.unmount();
  });

  it('取列表失败：提示后端那句话，表格是空的', async () => {
    api.listDeletedProducts.mockRejectedValue(new Error('没有权限'));
    const p = await open();
    expect(msg.error).toHaveBeenCalledWith('没有权限');
    expect(rowOf('老款 1C1G')).toBeUndefined();
    p.unmount();
  });

  it('每次打开都重新取（别处刚删掉的要能看到），名称框清空', async () => {
    const p = await open();
    const input = document.querySelector('.pd-kw input') as HTMLInputElement;
    input.value = '老款';
    input.dispatchEvent(new Event('input'));
    await click('关闭');
    expect(p.state.shown).toBe(false);
    p.state.shown = true;
    await tick();
    expect(asked().at(-1)).toEqual({ limit: 10, name: undefined, page: 1 });
    p.unmount();
  });
});

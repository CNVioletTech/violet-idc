import type { ItemOverrides } from '#/admin/upstream-batch';
import type { BatchCatalog } from '#/api/admin-upstream-batch';

import { h, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import catalogSample from '#/admin/upstream-batch-samples/catalog.json';

import {
  button,
  checkboxIn,
  click,
  fill,
  mount,
  rowOf,
  text,
  tick,
} from './batch-test-kit';

/**
 * 批量导入第二步：上游目录、勾选。组件用真的，目录是后端测试存下来的真实出参（upstream-batch-samples/catalog.json）：
 * 四个分组——香港 CN2（香港 A、香港 B、不支持的通用产品）、十堰物理（十堰物理机）、要失败的组（导入时失败）、
 * 未分组「上游商品」（早就导过的，对应本地商品 #228）。
 */
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (p: any, { slots }: any) =>
    hh('div', [
      p.header ?? slots.header?.(),
      slots.extra?.(),
      slots.default?.(),
    ]);
  return {
    KitCard: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});

const { default: BatchCatalogPart } = await import('./batch-catalog.vue');

const SUF = '1796436893156974000';
const id = (n: number) => `u${n}-${SUF}`;
const sample = () => structuredClone(catalogSample.data) as BatchCatalog;

async function open(catalog = sample(), selected: string[] = []) {
  const state = reactive({
    back: 0,
    catalog,
    next: 0,
    overrides: {} as ItemOverrides,
    refresh: 0,
    selected,
  });
  const m = mount(() =>
    h(BatchCatalogPart as any, {
      catalog: state.catalog,
      onBack: () => state.back++,
      onNext: () => state.next++,
      onRefresh: () => state.refresh++,
      'onUpdate:overrides': (v: ItemOverrides) => (state.overrides = v),
      'onUpdate:selected': (v: string[]) => (state.selected = v),
      overrides: state.overrides,
      selected: state.selected,
    }),
  );
  await tick();
  return { ...m, state };
}
/** 左边的分组行（第 0 个是「全部分组」） */
const groups = (el: HTMLElement) =>
  [...el.querySelectorAll('.ubc-group')] as HTMLElement[];
const groupOf = (el: HTMLElement, word: string) =>
  groups(el).find((g) => text(g).includes(word))!;
/** 右边表格里列出来的商品名 */
const listed = (el: HTMLElement) =>
  [...el.querySelectorAll('.el-table__body tr')].map((tr) =>
    text(tr.querySelector('td:nth-child(2)')!).trim(),
  );
async function check(box: HTMLInputElement | null) {
  if (!box) throw new Error('没找到勾选框');
  box.click();
  await tick();
}

beforeEach(() => {
  document.body.innerHTML = '';
});

describe('批量导入 · 上游目录', () => {
  it('按上游分组列出来：分组带上一级的名字和个数；标出不支持的（写原因、勾不了）和已导入的（列出本地商品）', async () => {
    const p = await open();
    expect(text(p.el)).toContain('BI 上游 · 全局配置 的商品');
    expect(text(p.el)).toContain('目录读取于 12-05 10:14');
    const g = groups(p.el);
    expect(g).toHaveLength(5);
    expect(text(g[0])).toContain('全部分组');
    expect(text(g[0])).toContain('共 6 个商品');
    expect(text(g[1])).toContain(`云服务器BI${SUF} / 香港CN2${SUF}`);
    expect(text(g[1])).toContain('共 3 个');
    expect(text(g[1])).toContain('不支持 1');
    expect(text(g[4])).toContain('已导入 1');

    const bad = rowOf('通用产品', p.el)!;
    expect(text(bad)).toContain('不支持');
    expect(text(bad)).toContain('通用产品不支持');
    expect(checkboxIn(bad)!.disabled).toBe(true);
    expect(button('改', bad)).toBeUndefined();

    const old = rowOf('早就导过的', p.el)!;
    expect(text(old)).toContain('已导入');
    expect(text(old)).toContain('#228 老商品');
    expect(text(old)).toContain('自定价 · 上架');
    expect(checkboxIn(old)!.disabled).toBe(false);
    // 点开是商品列表里的那个商品（新标签页）
    const link = old.querySelector('a')!;
    expect(link.dataset.to).toBe(
      JSON.stringify({
        path: '/catalog/products',
        query: { category_id: '354', name: '老商品' },
      }),
    );
    expect(link.getAttribute('target')).toBe('_blank');
    // 已导入的不能改名（更新不动名字）
    expect(button('改', old)).toBeUndefined();

    expect(text(rowOf('香港 A', p.el)!)).toContain('可导入');
    expect(text(rowOf('十堰物理机', p.el)!)).toContain('物理服务器');
    p.unmount();
  });

  it('单个勾、去掉', async () => {
    const p = await open();
    await check(checkboxIn(rowOf('香港 A', p.el)));
    expect(p.state.selected).toEqual([id(1)]);
    expect(text(p.el)).toContain('已选 1 个');
    expect(text(p.el)).toContain('（没导入过的 1 个，已导入过的 0 个）');
    await check(checkboxIn(rowOf('早就导过的', p.el)));
    expect(p.state.selected).toEqual([id(1), id(5)]);
    expect(text(p.el)).toContain('（没导入过的 1 个，已导入过的 1 个）');
    await check(checkboxIn(rowOf('香港 A', p.el)));
    expect(p.state.selected).toEqual([id(5)]);
    p.unmount();
  });

  it('整组勾：只勾这一组里能导的；勾了一部分时是半选，再点补全，再点去掉', async () => {
    const p = await open(sample(), [id(1)]);
    const hk = () => checkboxIn(groupOf(p.el, '香港CN2'))!;
    expect(
      groupOf(p.el, '香港CN2').querySelector('.is-indeterminate'),
    ).not.toBeNull();
    await check(hk());
    expect(p.state.selected).toEqual([id(1), id(2)]);
    expect(hk().checked).toBe(true);
    await check(hk());
    expect(p.state.selected).toEqual([]);
    p.unmount();
  });

  it('全选：能导的都勾上（不支持的不勾）；再点全去掉', async () => {
    const p = await open();
    const all = () => checkboxIn(groups(p.el)[0])!;
    await check(all());
    expect(p.state.selected).toEqual([id(1), id(2), id(3), id(5), id(6)]);
    expect(text(p.el)).toContain('已选 5 个');
    expect(all().checked).toBe(true);
    await check(all());
    expect(p.state.selected).toEqual([]);
    p.unmount();
  });

  it('「只选没导入过的」「清空」', async () => {
    const p = await open(sample(), [id(5)]);
    await click('只选没导入过的');
    expect(p.state.selected).toEqual([id(1), id(2), id(3), id(6)]);
    await click('清空');
    expect(p.state.selected).toEqual([]);
    p.unmount();
  });

  it('点分组只看这一组；表头的框只管当前列出来的；按名称找', async () => {
    const p = await open();
    expect(listed(p.el)).toHaveLength(6);
    groupOf(p.el, '十堰物理').click();
    await tick();
    expect(listed(p.el).map((s) => s.replace(/\s*改$/, ''))).toEqual([
      '十堰物理机',
    ]);
    await check(checkboxIn(p.el.querySelector('.el-table__header') as any));
    expect(p.state.selected).toEqual([id(3)]);
    groups(p.el)[0]!.click();
    await tick();
    await fill(p.el.querySelector('.ubc-bar input'), '香港');
    expect(listed(p.el)).toHaveLength(2);
    p.unmount();
  });

  it('没勾不能往下走；勾了才能；超过 500 个提示分批', async () => {
    const p = await open();
    expect(button('下一步：设置')).toBeUndefined();
    expect(text(p.el)).toContain('先勾上要导的商品');
    await check(checkboxIn(rowOf('香港 A', p.el)));
    await click('下一步：设置');
    expect(p.state.next).toBe(1);
    await click('上一步');
    expect(p.state.back).toBe(1);
    p.unmount();

    const big = sample();
    const one = big.items[0]!;
    big.items = Array.from({ length: 501 }, (_, i) => ({
      ...one,
      id: `x${i}`,
      name: `商品 ${i}`,
    }));
    const q = await open(
      big,
      big.items.map((it) => it.id),
    );
    expect(text(q.el)).toContain(
      '一次最多导入 500 个商品，现在勾了 501 个，请分批',
    );
    expect(button('下一步：设置')).toBeUndefined();
    q.unmount();
  });

  it('改单个商品导入后的名字、业务线；改回和上游一样就不算改', async () => {
    const p = await open();
    await click('改', rowOf('十堰物理机', p.el)!);
    const dlg = document.querySelector('.el-dialog') as HTMLElement;
    expect(text(dlg)).toContain('上游把它归在「物理服务器」');
    await fill(dlg.querySelector('input'), ' 十堰 E5 ');
    await click('确定', dlg);
    expect(p.state.overrides).toEqual({ [id(3)]: { name: '十堰 E5' } });
    const row = rowOf('十堰 E5', p.el)!;
    expect(text(row)).toContain('上游叫「十堰物理机」');

    await click('改', row);
    await fill(document.querySelector('.el-dialog input'), '十堰物理机');
    await click('确定', document.querySelector('.el-dialog')!);
    expect(p.state.overrides).toEqual({});
    p.unmount();
  });

  it('刷新目录；目录读得不全的提示（后端的原话）照样显示', async () => {
    const c = sample();
    c.warnings = [
      '上游没有按分组列商品的接口（GET /api/v1/group/product，较老的 V10 版本没有），分组按目录里带的信息归，拿不到的归到「未分组」',
    ];
    const p = await open(c);
    expect(text(p.el)).toContain(c.warnings[0]);
    await click('刷新目录');
    expect(p.state.refresh).toBe(1);
    p.unmount();
  });

  it('上游标价带币种和周期，没有标价的写「—」', async () => {
    const c = sample();
    c.items[0]!.price = '36.10';
    c.items[0]!.cycle = '月付';
    const p = await open(c);
    expect(text(rowOf('香港 A', p.el)!)).toContain('36.10 CNY / 月付');
    expect(text(rowOf('香港 B', p.el)!)).toContain('—');
    p.unmount();
  });
});

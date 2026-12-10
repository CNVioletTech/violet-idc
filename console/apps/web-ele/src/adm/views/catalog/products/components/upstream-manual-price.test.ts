import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 单个导入（「快速新建商品」向导里选「跟随上游」）的上游预览：要导入后到计价页手填价格的规格标出来。
 * 后端 upstream-preview 的 specs[] 从 3314649c 起带 needs_manual_price / manual_price_reason / manual_price_cycles
 * （为 false 时三个键都不出）；cycles 是本地周期编码，空 = 所有周期都缺。
 */
vi.mock('#/admin/kit', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const { default: ManualPrice } = await import('./upstream-manual-price.vue');

/** 预览里的周期（本地周期编码 → 名字） */
const CYCLES = [
  { cycle: 1, cycle_name: '月付' },
  { cycle: 3, cycle_name: '半年付' },
  { cycle: 4, cycle_name: '年付' },
];
/** 一个魔方云商品的规格：CPU、内存给了价；带宽年付上游没给价；镜像是付费镜像；区域本来就不标价 */
const SPECS = [
  { code: 'cpu', name: 'CPU', priced: true },
  { code: 'memory', name: '内存', priced: true },
  {
    code: 'bw',
    manual_price_cycles: [4],
    manual_price_reason: '上游没给这几个周期的价',
    name: '带宽',
    needs_manual_price: true,
    priced: true,
  },
  {
    code: 'image_id',
    manual_price_reason: '上游有付费镜像（Windows 2019）',
    name: '镜像',
    needs_manual_price: true,
    priced: false,
  },
  { code: 'area', name: '区域', priced: false },
];

async function open(props: Record<string, any>) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ManualPrice as any, props) });
  app.use(ElementPlus);
  app.mount(el);
  await nextTick();
  return {
    el,
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
}
const text = (n: Element | null) =>
  (n?.textContent || '').replaceAll(/\s+/g, ' ').trim();
/** 一条明细：前面的红标签单独核对，这里只看标签后面的字 */
const lineText = (l: Element) => {
  expect(text(l.querySelector('.el-tag'))).toBe('要手填价格');
  return text(l).replace(/^要手填价格/, '').trim();
};

beforeEach(() => {
  document.body.innerHTML = '';
});

describe('单个导入的上游预览 · 要手填价格的规格', () => {
  it('列出要手填的规格：规格名和编码、后端的原因、缺价的周期（用预览里的周期名，空 = 所有周期）', async () => {
    const p = await open({ cycles: CYCLES, specs: SPECS });
    const box = p.el.querySelector('.qc-manual')!;
    expect(text(box)).toContain(
      '有 2 个规格要导入后到计价页手填价格，不填就等于白送',
    );
    const lines = [...box.querySelectorAll('.qc-manual-line')].map((l) =>
      lineText(l),
    );
    expect(lines).toEqual([
      '带宽（bw） 上游没给这几个周期的价 缺价的周期：年付',
      '镜像（image_id） 上游有付费镜像（Windows 2019） 缺价的周期：所有周期',
    ]);
    p.unmount();
  });

  it('周期编码在预览的周期里找不到名字：按本地周期的叫法写', async () => {
    const p = await open({
      cycles: [],
      specs: [
        {
          code: 'disk',
          manual_price_cycles: [2, 3],
          manual_price_reason: '上游没给这几个周期的价',
          name: '数据盘',
          needs_manual_price: true,
        },
      ],
    });
    expect(lineText(p.el.querySelector('.qc-manual-line')!)).toBe(
      '数据盘（disk） 上游没给这几个周期的价 缺价的周期：季付、半年付',
    );
    p.unmount();
  });

  it('没有要手填的（键缺省或为 false，老后端也一样）：什么都不显示', async () => {
    const p = await open({
      cycles: CYCLES,
      specs: [
        { code: 'cpu', name: 'CPU', priced: true },
        { code: 'bw', name: '带宽', needs_manual_price: false, priced: true },
      ],
    });
    expect(p.el.querySelector('.qc-manual')).toBeNull();
    p.unmount();
    const q = await open({ cycles: CYCLES, specs: undefined });
    expect(q.el.querySelector('.qc-manual')).toBeNull();
    q.unmount();
  });
});

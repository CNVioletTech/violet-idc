import { createApp, h, nextTick } from 'vue';

import { afterEach, describe, expect, it } from 'vitest';

import LineChart from './line-chart.vue';

/**
 * 折线图的悬浮提示（2026-12 第 2 步第 4 批补回，资源洞察的趋势图和实例监控都用）：
 * 指到图上时写出离得最近那个点的数值和时间，两条线两个值都写；移开就收起。
 */
let unmount: (() => void) | null = null;
afterEach(() => {
  unmount?.();
  unmount = null;
});

function mount(props: Record<string, unknown>) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(LineChart as any, props) });
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  const root = el.querySelector<HTMLElement>('.lc')!;
  // 图宽 200：指到 x = 100 就是正中间
  root.getBoundingClientRect = () =>
    ({ height: 100, left: 0, top: 0, width: 200 }) as DOMRect;
  return { el, root };
}

const point = (root: HTMLElement, type: string, clientX = 0) => {
  const e = new Event(type, { bubbles: true }) as Event & { clientX: number };
  e.clientX = clientX;
  root.dispatchEvent(e);
  return nextTick();
};

/** 提示框里一行一段（时间、每条线各一行），段和段之间用「|」隔开 */
const text = (el: Element | null) =>
  el?.classList.contains('lc-tip')
    ? [...el.children]
        .map(
          (c) =>
            [...c.children]
              .map((x) => (x.textContent || '').trim())
              .filter(Boolean)
              .join(' ') || (c.textContent || '').trim(),
        )
        .join(' | ')
    : (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

describe('折线图悬浮看数值', () => {
  it('没指着时不出提示框；指到中间：竖线、圆点、提示框写这个点的时间和数值', async () => {
    const { el, root } = mount({
      digits: 0,
      labels: ['12-12 10:00', '12-12 10:05', '12-12 10:10'],
      max: 100,
      unit: '%',
      values: [10, 40, 20],
    });
    expect(el.querySelector('.lc-tip')).toBeNull();
    await point(root, 'pointermove', 100);
    expect(text(el.querySelector('.lc-tip'))).toBe('12-12 10:05 | 40%');
    expect(el.querySelectorAll('.lc-dot')).toHaveLength(1);
    expect(el.querySelector<HTMLElement>('.lc-cursor')!.style.left).toBe('50%');
  });

  it('离哪个点近写哪个点；靠右时提示框翻到竖线左边，不出图外', async () => {
    const { el, root } = mount({
      labels: ['a', 'b', 'c'],
      unit: 'GB',
      values: [1, 2, 3],
    });
    await point(root, 'pointermove', 30);
    expect(text(el.querySelector('.lc-tip'))).toBe('a | 1.0 GB');
    await point(root, 'pointermove', 190);
    expect(text(el.querySelector('.lc-tip'))).toBe('c | 3.0 GB');
    expect(el.querySelector('.lc-tip')!.classList.contains('is-left')).toBe(
      true,
    );
  });

  it('两条线：两个值都写，各带名字；手机上点按（pointerdown）也出', async () => {
    const { el, root } = mount({
      name: '读',
      name2: '写',
      unit: 'MB/s',
      values: [1, 2],
      values2: [3, 4],
    });
    await point(root, 'pointerdown', 200);
    expect(text(el.querySelector('.lc-tip'))).toBe('读 2.0 MB/s | 写 4.0 MB/s');
    expect(el.querySelectorAll('.lc-dot')).toHaveLength(2);
  });

  it('移开就收起；hover 关掉时指上去什么都不出', async () => {
    const a = mount({ values: [1, 2, 3] });
    await point(a.root, 'pointermove', 100);
    expect(a.el.querySelector('.lc-tip')).not.toBeNull();
    await point(a.root, 'pointerleave');
    expect(a.el.querySelector('.lc-tip')).toBeNull();
    unmount?.();
    const b = mount({ hover: false, values: [1, 2, 3] });
    await point(b.root, 'pointermove', 100);
    expect(b.el.querySelector('.lc-tip')).toBeNull();
  });

  it('不到两个点：写「暂时没有数据」，没有图', () => {
    const { el } = mount({ values: [1] });
    expect(text(el)).toBe('暂时没有数据');
    expect(el.querySelector('svg')).toBeNull();
  });
});

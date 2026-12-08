import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, describe, expect, it } from 'vitest';

/**
 * 更新说明的四块样式（「新版本发布」弹窗和在线更新页共用的组件 release-notes.vue）：
 *  - 每块左边图标 + 名称，右边编号条目，编号四块之间连续；没内容的块不显示；
 *  - 认不出块的（老格式）整段原文显示，不空白；
 *  - 字一律当文本放（不用 v-html），网址做成新窗口打开的链接；
 *  - 在线更新页要看历史：分隔线之后的段默认收着，点开或者带 history-open 进来就展开。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const PRO = fs.readFileSync(
  path.join(here, 'release-notes-samples', '2.5.0.3-pro.txt'),
  'utf8',
);

const { default: ReleaseNotes } = await import('./release-notes.vue');

async function settle() {
  for (let i = 0; i < 5; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function mount(props: Record<string, unknown>) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ReleaseNotes as any, props) });
  app.use(ElementPlus);
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

const blocks = (el: HTMLElement) => [...el.querySelectorAll('.rn-block')];
const nameOf = (b: Element) =>
  b.querySelector('.rn-block__name')!.textContent!.trim();
const numbers = (el: Element) =>
  [...el.querySelectorAll('.rn-item__no')].map((n) => n.textContent!.trim());

describe('更新说明四块样式', () => {
  it('2.5.0.3 商业版：只有「问题修复」「升级注意事项」两块，编号 1–9 连着；历史不显示', async () => {
    const el = await mount({ notes: PRO });
    const bs = blocks(el);
    expect(bs.map((b) => nameOf(b))).toEqual(['问题修复', '升级注意事项']);
    expect(bs.map((b) => (b as HTMLElement).dataset.kind)).toEqual([
      'fix',
      'notice',
    ]);
    expect(numbers(bs[0]!)).toEqual(['1.', '2.', '3.', '4.']);
    expect(numbers(bs[1]!)).toEqual(['5.', '6.', '7.', '8.', '9.']);
    // 每块左边有图标
    expect(bs.every((b) => b.querySelector('.rn-block__icon svg'))).toBe(true);
    expect(bs[0]!.querySelector('.rn-item__text')!.textContent).toBe(
      '修复易支付付款不到账、充值单一直待支付的问题，升级后付款会自动到账；以前没到账的订单见下方处理。',
    );
    expect(el.textContent).not.toContain('以下是');
    expect(el.textContent).not.toContain('2.5.0.2 新增');
    expect(el.querySelector('.rn-raw')).toBeNull();
  });

  it('四块都有：按 新增功能 → 问题修复 → 优化 → 升级注意事项 排，每块一个图标', async () => {
    const el = await mount({
      notes:
        '【新增功能】\n1. 一键扩容系统盘。\n2. 运行中做快照。\n\n【问题修复】\n3. 修复重装重试。\n\n【优化】\n4. 巡检开销更小。\n\n【升级注意事项】\n5. 恢复快照前先关机。',
    });
    const bs = blocks(el);
    expect(bs.map((b) => nameOf(b))).toEqual([
      '新增功能',
      '问题修复',
      '优化',
      '升级注意事项',
    ]);
    expect(numbers(el)).toEqual(['1.', '2.', '3.', '4.', '5.']);
    // 四种图标各不一样
    const icons = bs.map((b) => b.querySelector('.rn-block__icon')!.innerHTML);
    expect(new Set(icons).size).toBe(4);
  });

  it('老格式（2.5.0.2 那种）整段原文显示，一个字不少，不是空白', async () => {
    const old =
      '【2.5.0.2 新增】\n- 客户控制台的侧栏改成按业务分类\n【2.5.0.2 修复】\n- 刚买的实例显示成「开通中」';
    const el = await mount({ notes: old });
    expect(blocks(el)).toEqual([]);
    const raw = el.querySelector('.rn-raw')!;
    // 换行原样留在文字里（样式上按 pre-wrap 显示，走查时在真浏览器里看）
    expect(raw.textContent).toBe(old);
  });

  it('字当文本放：发布记录里写了标签也只是原样显示；网址做成新窗口打开的链接', async () => {
    const el = await mount({
      notes:
        '【升级注意事项】\n1. 先运行一键修复脚本（https://example.com/dl/fix-entrypoint.sh），再升级。\n2. <img src=x onerror="alert(1)"> 不是图片',
    });
    expect(el.querySelector('img')).toBeNull();
    expect(el.textContent).toContain('<img src=x onerror="alert(1)"> 不是图片');
    const a = el.querySelector('.rn-item__text a') as HTMLAnchorElement;
    expect(a.getAttribute('href')).toBe(
      'https://example.com/dl/fix-entrypoint.sh',
    );
    expect(a.getAttribute('target')).toBe('_blank');
    expect(a.getAttribute('rel')).toContain('noopener');
    expect(a.closest('.rn-item__text')!.textContent).toBe(
      '先运行一键修复脚本（https://example.com/dl/fix-entrypoint.sh），再升级。',
    );
  });

  it('没写更新说明：显示「暂无更新说明」，不是空白', async () => {
    const el = await mount({ notes: '' });
    expect(el.textContent!.trim()).toBe('暂无更新说明');
  });

  it('在线更新页（history）：历史默认收着，点「更早版本的更新说明」展开，每段标题 + 原文', async () => {
    const el = await mount({ history: true, notes: PRO });
    const toggle = el.querySelector('.rn-history__toggle') as HTMLElement;
    expect(toggle.textContent).toContain('更早版本的更新说明');
    expect(el.textContent).not.toContain('2.5.0.2 新增');
    toggle.click();
    await settle();
    const segs = [...el.querySelectorAll('.rn-seg--history')];
    expect(
      segs.map((s) => s.querySelector('.rn-seg__title')!.textContent!.trim()),
    ).toEqual([
      '以下是 2.5.0.2 的内容',
      '以下是 2.5.0.0、2.5.0.1 的内容，从 2.4 直接升上来的请一并看',
    ]);
    expect(segs[0]!.querySelector('.rn-raw')!.textContent).toContain(
      '【2.5.0.2 新增】\n- 客户控制台的侧栏改成按业务分类',
    );
    // 这一版的四块还在最上面
    expect(
      blocks(el)
        .slice(0, 2)
        .map((b) => nameOf(b)),
    ).toEqual(['问题修复', '升级注意事项']);
  });

  it('带 history-open 进来（从弹窗点「查看完整更新日志」）：历史直接展开', async () => {
    const el = await mount({ history: true, historyOpen: true, notes: PRO });
    expect(el.querySelectorAll('.rn-seg--history').length).toBe(2);
    expect(el.textContent).toContain('【2.5.0.2 新增】');
  });

  it('没有历史：不出「更早版本」那个按钮', async () => {
    const el = await mount({
      history: true,
      notes: '【问题修复】\n1. 修好了。',
    });
    expect(el.querySelector('.rn-history__toggle')).toBeNull();
  });
});

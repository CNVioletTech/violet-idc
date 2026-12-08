import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { marked } from 'marked';
import { describe, expect, it } from 'vitest';

import { parseReleaseNotes } from './release-notes';

/**
 * 更新说明的编号写成「1、」，不写「1. 」。
 *
 * 2.5.0.3 及以前的在线更新页把 notes 当 Markdown 渲染（adm/utils/render-notes.ts，这个分支已删，下面照抄它的做法）。
 * Markdown 里「1. 」开头是有序列表，但列表要从 1 开始才能紧跟在一行字（块标题）后面：
 * 于是「【问题修复】1–4」变成列表（后台样式把列表编号去掉了，只剩缩进），「【升级注意事项】5–9」还是普通的字（带编号、不缩进），
 * 2.5.0.3 线上站点看到的就是这样前后对不齐。「1、」在 Markdown 里不是任何记号，旧页面上每条都是带编号的一行字，
 * 块标题单独一行、条目一行一条、起头对齐；新页面（release-notes.ts）两种写法都认。
 * 样例 *.v3.txt 是把 2.5.0.3 两份线上说明只改编号写法（历史部分不动）得来的。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const sample = (name: string) =>
  fs.readFileSync(path.join(here, 'release-notes-samples', name), 'utf8');

/**
 * 2.5.0.3 在线更新页渲染更新说明的做法（render-notes.ts：marked，gfm + breaks）。
 * 它后面还过一道 DOMPurify，只去掉危险的标签、不改段落和列表；单测环境（happy-dom）里 DOMPurify 会把开头那个 <p> 吞掉，
 * 所以这里不过它，真浏览器里的样子见走查（reports/update-notice-2026-12/截图/旧页面-2503/）。
 */
function oldPage(src: string): HTMLElement {
  const el = document.createElement('div');
  el.innerHTML = marked.parse(src, {
    async: false,
    breaks: true,
    gfm: true,
  }) as string;
  return el;
}
/** 只看这一版的部分（分隔线之前） */
const current = (notes: string) => notes.split(/\n.*—— 以下是/)[0]!;

describe('旧的在线更新页（2.5.0.3 及以前，按 Markdown 渲染）', () => {
  it('线上现在的写法「1. 」：问题修复 1–4 成了列表（编号由列表给、正文里没有），升级注意事项 5–9 是带编号的字——对不齐', () => {
    const el = oldPage(current(sample('2.5.0.3-pro.txt')));
    const lis = [...el.querySelectorAll('ol > li')];
    expect(lis.map((li) => li.textContent!.slice(0, 6))).toEqual([
      '修复易支付付',
      '修复微信支付',
      '修复实名认证',
      '修复客户控制',
    ]);
    expect(el.textContent).toContain('5. 用 Docker');
    expect(el.textContent).not.toMatch(/(^|\n)1\. 修复/);
  });

  it.each([
    ['2.5.0.3-pro.v3.txt', 9],
    ['2.5.0.3-community.v3.txt', 6],
  ])(
    '改成「1、」（%s）：没有列表，块标题单独一行，每条一行、都带编号',
    (file, n) => {
      const el = oldPage(current(sample(file)));
      expect(el.querySelectorAll('ol, ul, li').length).toBe(0);
      // 每块是一段：块标题，换行，一条一行
      const paras = [...el.querySelectorAll('p')].map((p) =>
        p.innerHTML.split('<br>').map((s) => s.trim()),
      );
      expect(paras.map((p) => p[0])).toEqual([
        '【问题修复】',
        '【升级注意事项】',
      ]);
      const items = paras.flatMap((p) => p.slice(1));
      expect(items.map((s) => s.match(/^\d+、/)?.[0])).toEqual(
        Array.from({ length: n }, (_, i) => `${i + 1}、`),
      );
    },
  );
});

describe('新的弹窗和在线更新页：两种写法拆出来一样', () => {
  it.each([
    ['2.5.0.3-pro.txt', '2.5.0.3-pro.v3.txt'],
    ['2.5.0.3-community.txt', '2.5.0.3-community.v3.txt'],
  ])('%s 和 %s：块、编号、条目文字、历史都一样', (oldFile, newFile) => {
    const a = parseReleaseNotes(sample(oldFile));
    const b = parseReleaseNotes(sample(newFile));
    expect(b.current.sections.length).toBeGreaterThan(0);
    expect(b.current.sections).toEqual(a.current.sections);
    expect(b.history).toEqual(a.history);
  });

  it('只改了编号写法：把「N、」换回「N. 」就和线上原文一字不差', () => {
    for (const ed of ['pro', 'community']) {
      const v3 = sample(`2.5.0.3-${ed}.v3.txt`);
      const v2 = sample(`2.5.0.3-${ed}.txt`);
      const head = v3.slice(0, v3.indexOf('—— 以下是'));
      expect(
        head.replaceAll(/^(\d+)、/gm, '$1. ') + v3.slice(head.length),
      ).toBe(v2);
    }
  });

  it('一份说明里两种写法混着用也认', () => {
    const r = parseReleaseNotes(
      '【问题修复】\n1、修好了一个。\n2. 又修好了一个。\n\n【升级注意事项】\n3、升级后看一眼。',
    );
    expect(
      r.current.sections.map((s) => s.items.map((i) => [i.no, i.text])),
    ).toEqual([
      [
        [1, '修好了一个。'],
        [2, '又修好了一个。'],
      ],
      [[3, '升级后看一眼。']],
    ]);
  });
});

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enBatch from '#/adm/i18n/lang/en-upstream-batch';

/**
 * 从上游批量导入的英文词条（adm/i18n/lang/en-upstream-batch.ts）跟着页面走：
 *  - 页面、各步的组件、算法里过词表的每一句中文，词表里都有（还有状态字典里的字，那些是按变量取的）；
 *  - 带占位符的（{v1}……）译文里占位符一个不少、一个不多；
 *  - 词表是合成一份用的，这里的词条会盖住别的词表里同一句中文：和别的词表都有的，译法必须一样，
 *    不然切到英文时别的页面上那一句会被悄悄改掉；
 *  - 入口按钮在商品列表上，它那一句在公共词表 en-console.ts 里也有。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const src = path.join(here, '../../..');
const FILES = [
  'admin/upstream-batch.ts',
  'views/admin/catalog/upstream-batch.vue',
  ...fs
    .readdirSync(path.join(here, 'parts'))
    .filter((f) => /^batch-.+\.vue$/.test(f))
    .map((f) => `views/admin/catalog/parts/${f}`),
];
const dict = enBatch as Record<string, string>;

/** 和 scripts-local/i18n-coverage.mjs 认的写法一样：t('…') / t("…") / 不带 ${} 的 t(`…`)，跨行的也算 */
const CALL = /\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
/** 状态字典：{ text: '新建', type: 'success' }、1: '上架' 这两种写法，页面拿去 t(变量) */
const DICT_TEXT = /\btext:\s*'([^']*)'/g;
const STATUS_TEXT = /^\s*\d:\s*'([^']*)',?$/gm;
const hasChinese = (s: string) => /[\u4E00-\u9FFF]/.test(s);

function usedKeys(): Map<string, string> {
  const used = new Map<string, string>();
  for (const f of FILES) {
    const code = fs.readFileSync(path.join(src, f), 'utf8');
    const add = (key: string) => {
      if (hasChinese(key) && !used.has(key)) used.set(key, f);
    };
    for (const m of code.matchAll(CALL)) {
      if (m[1] === '`' && m[2]!.includes('${')) continue;
      add(m[2]!.replaceAll(/\\(['"`\\])/g, '$1'));
    }
    for (const m of code.matchAll(DICT_TEXT)) add(m[1]!);
    for (const m of code.matchAll(STATUS_TEXT)) add(m[1]!);
  }
  return used;
}
const holders = (s: string) =>
  [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].toSorted();

describe('从上游批量导入的英文词条', () => {
  const used = usedKeys();

  it('一共 7 个文件、两百多句要翻（数不对多半是认词条的写法变了）', () => {
    expect(FILES).toHaveLength(7);
    expect(used.size).toBeGreaterThan(200);
    // 状态字典里的字也认到了
    for (const k of ['排队中', '新建成功', '预览完成', '导入设置', '下架'])
      expect([k, used.has(k)]).toEqual([k, true]);
  });

  it('用到的每一句词表里都有，译文不是空的', () => {
    const missing = [...used]
      .filter(([k]) => !dict[k]?.trim())
      .map(([k, f]) => `${k} ← ${f}`);
    expect(missing).toEqual([]);
  });

  it('词表里没有页面已经不用的词条', () => {
    expect(Object.keys(dict).filter((k) => !used.has(k))).toEqual([]);
  });

  it('占位符：译文里的和中文里的一样', () => {
    const bad = Object.entries(dict)
      .filter(([k, v]) => holders(k).join(',') !== holders(v).join(','))
      .map(([k]) => k);
    expect(bad).toEqual([]);
  });

  it('和别的词表都有的词条，译法一样（不把别的页面上那一句悄悄改掉）', async () => {
    // 别的页面专用词表（en-approval-flows.ts、en-route-tools.ts……），和 admin/kit/i18n.ts 一样按 glob 取
    const pages = import.meta.glob<{ default?: Record<string, string> }>(
      '../../../adm/i18n/lang/en-*.ts',
    );
    const others: Record<string, string> = { ...enBiz, ...enConsole };
    for (const [file, load] of Object.entries(pages)) {
      if (/\/en-(?:biz|console|upstream-batch)\.ts$/.test(file)) continue;
      const page = await load();
      Object.assign(others, page.default);
    }
    const clash = Object.entries(dict)
      .filter(([k, v]) => k in others && others[k] !== v)
      .map(([k, v]) => `${k}: 这里 ${v} / 别处 ${others[k]}`);
    expect(clash).toEqual([]);
    // 确实有一批是照抄的
    expect(Object.keys(dict).filter((k) => k in others).length).toBeGreaterThan(
      40,
    );
  });

  it('入口按钮、菜单表里那一页的名字在公共词表里也有', () => {
    expect(enConsole['从上游批量导入']).toBe('Batch import from upstream');
    expect(dict['从上游批量导入']).toBe(enConsole['从上游批量导入']);
  });
});

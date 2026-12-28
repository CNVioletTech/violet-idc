import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enProductOps from '#/adm/i18n/lang/en-product-ops';
import enProductSync from '#/adm/i18n/lang/en-product-sync';
import enRealname from '#/adm/i18n/lang/en-realname';

/**
 * 商品管理 2.6.0.0 新加的那几样（需求表 #13–#16）的英文词条（adm/i18n/lang/en-product-ops.ts）跟着页面走：
 *  - 商品列表、两个弹窗、算法里过词表的每一句中文，合起来的英文词表里都有；
 *  - 新写的三个文件（两个弹窗、算法）自己的句子，不靠别的页面专用的词表；
 *  - 带占位符的（{v1}……）译文里占位符一个不少、一个不多；
 *  - 词表是合成一份用的：和别的词表都有的词条，译法必须一样；这份词表里没有页面已经不用的词条。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const src = path.join(here, '../../..');
/** 这次新写的 */
const NEW_FILES = [
  'admin/product-ops.ts',
  'views/admin/catalog/parts/product-batch-result.vue',
  'views/admin/catalog/parts/product-deleted.vue',
];
/** 搬来的老页面，这次往里加了东西 */
const LIST_PAGE = 'adm/views/catalog/products/index.vue';
const dict = enProductOps as Record<string, string>;
/**
 * 公共词表。en-realname.ts 也算（实名认证那一路：商品编辑弹窗保存时
 * 「商品已保存，但实名要求没有保存」那一句在它里面）
 */
const common: Record<string, string> = {
  ...enBiz,
  ...enConsole,
  ...enRealname,
  ...enProductSync,
};

/** 和 scripts-local/i18n-coverage.mjs 认的写法一样：t('…') / $t('…') / t("…") / 不带 ${} 的 t(`…`)，跨行的也算 */
const CALL = /(?:\$t|\bt)\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
const hasChinese = (s: string) => /[一-鿿]/.test(s);

function usedIn(files: string[]): Map<string, string> {
  const used = new Map<string, string>();
  for (const f of files) {
    const code = fs.readFileSync(path.join(src, f), 'utf8');
    for (const m of code.matchAll(CALL)) {
      if (m[1] === '`' && m[2]!.includes('${')) continue;
      const key = m[2]!.replaceAll(/\\(['"`\\])/g, '$1');
      // 占位符拼起来的那一句（{v1} · {v2}（{v3}））没有汉字也要翻
      if ((hasChinese(key) || /\{v\d\}/.test(key)) && !used.has(key))
        used.set(key, f);
    }
  }
  return used;
}
const holders = (s: string) =>
  [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].toSorted();

describe('商品管理新功能的英文词条', () => {
  const fresh = usedIn(NEW_FILES);
  const page = usedIn([LIST_PAGE]);

  it('认到了要翻的句子（数不对多半是认词条的写法变了）', () => {
    expect(fresh.size).toBeGreaterThan(35);
    expect(page.size).toBeGreaterThan(100);
    for (const k of ['已删除商品', '在用', '批量下架', '上游来源'])
      expect([k, page.has(k)]).toEqual([k, true]);
    for (const k of ['不能删除', '批量删除结果', '没有已删除的商品'])
      expect([k, fresh.has(k)]).toEqual([k, true]);
  });

  it('新写的三个文件：每一句在这份词表或公共词表里都有（不靠别的页面专用的词表）', () => {
    const missing = [...fresh]
      .filter(([k]) => !(dict[k] ?? common[k])?.trim())
      .map(([k, f]) => `${k} ← ${f}`);
    expect(missing).toEqual([]);
  });

  it('商品列表：每一句在这份词表或公共词表里都有', () => {
    const missing = [...page]
      .filter(([k]) => !(dict[k] ?? common[k])?.trim())
      .map(([k]) => k);
    expect(missing).toEqual([]);
  });

  it('词表里没有页面已经不用的词条', () => {
    expect(
      Object.keys(dict).filter((k) => !fresh.has(k) && !page.has(k)),
    ).toEqual([]);
  });

  it('占位符：译文里的和中文里的一样', () => {
    const bad = Object.entries(dict)
      .filter(([k, v]) => holders(k).join(',') !== holders(v).join(','))
      .map(([k]) => k);
    expect(bad).toEqual([]);
  });

  it('和别的词表都有的词条，译法一样（不把别的页面上那一句悄悄改掉）', async () => {
    // 别的页面专用词表（en-upstream-batch.ts、en-route-tools.ts……），和 admin/kit/i18n.ts 一样按 glob 取
    const pages = import.meta.glob<{ default?: Record<string, string> }>(
      '../../../adm/i18n/lang/en-*.ts',
    );
    const others: Record<string, string> = { ...common };
    for (const [file, load] of Object.entries(pages)) {
      if (/\/en-(?:biz|console|product-ops|realname)\.ts$/.test(file)) continue;
      const mod = await load();
      Object.assign(others, mod.default);
    }
    const clash = Object.entries(dict)
      .filter(([k, v]) => k in others && others[k] !== v)
      .map(([k, v]) => `${k}: 这里 ${v} / 别处 ${others[k]}`);
    expect(clash).toEqual([]);
  });
});

/**
 * 待定单 #26：英文里「下架」只有一种说法 Unlist（原有词条「下架」就是 Unlist），不再有 Take off sale / off sale。
 * 看的是合成一份以后的全部英文词表：中文原文里说到把商品「下架」的，译文都用 unlist。
 */
describe('英文里「下架」统一叫 Unlist', () => {
  /** 说的不是「把商品下架」这个操作的几句，各有各的说法，不跟着改 */
  const NOT_THE_ACTION = new Set([
    // 上游把镜像撤掉了
    '另有 {v1} 条本地有、这次上游没列出来（可能已下架），没有自动删除。',
    // 给客户看的：这个商品买不了了
    '商品不存在或已下架',
    // 企业邮箱的版本页：这一页的操作叫「停售」（Take off sale），这一句劝的是把版本停售
    '建议下架',
  ]);

  it('所有英文词表里，中文说到「下架」的词条译文都用 unlist', async () => {
    const pages = import.meta.glob<{ default?: Record<string, string> }>(
      '../../../adm/i18n/lang/en-*.ts',
    );
    const all: Record<string, string> = { ...common };
    for (const [file, load] of Object.entries(pages)) {
      if (/\/en-(?:biz|console|realname)\.ts$/.test(file)) continue;
      const mod = await load();
      Object.assign(all, mod.default);
    }
    // 「上下架」是一个词（上架还是下架这个状态），不算
    const about = Object.entries(all).filter(
      ([k]) => /(?<!上)下架/.test(k) && !NOT_THE_ACTION.has(k),
    );
    expect(about.length).toBeGreaterThan(10);
    // 不带前缀的「下架」是状态（Unlisted），按钮上的动作是「按钮:下架」
    expect(all['下架']).toBe('Unlisted');
    expect(all['批量下架']).toBe('Unlist');
    const bad = about
      .filter(([, v]) => !/unlist/i.test(v) || /off sale|unpublish/i.test(v))
      .map(([k, v]) => `${k} => ${v}`);
    expect(bad).toEqual([]);
  });

  it('商品管理这份词表里没有 off sale 这一类说法了', () => {
    expect(
      Object.entries(dict)
        .filter(([, v]) => /off sale/i.test(v))
        .map(([k, v]) => `${k} => ${v}`),
    ).toEqual([]);
  });
});

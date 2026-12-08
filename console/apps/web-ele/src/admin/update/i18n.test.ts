import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';

import { NOTE_KINDS } from './release-notes';

/**
 * 「新版本发布」弹窗和更新说明四块的英文词条（管理后台可以切英文）：
 *  - 这几个文件里过词表的每一句中文、四块的块名（按变量取的），英文词表里都有；
 *  - 带占位符的译文里占位符一个不少、一个不多；
 *  - 两个版本都有这个弹窗，词条放在公共词表 en-console.ts 里（只属于商业版页面的词表开源导出时会删掉）。
 * 更新说明的正文是发布记录里的中文，不翻。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const FILES = [
  'notice-dialog.vue',
  'notice-host.vue',
  'notice.ts',
  'release-notes.vue',
  'release-notes.ts',
];
const dict: Record<string, string> = { ...enBiz, ...enConsole };

/** 和 scripts-local/i18n-coverage.mjs 认的写法一样：t('…') / t("…") / 不带 ${} 的 t(`…`)，跨行的也算 */
const CALL = /\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
const hasChinese = (s: string) => /[一-鿿]/.test(s);
const holders = (s: string) =>
  [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].toSorted();

function usedKeys() {
  const used = new Set<string>(NOTE_KINDS.map((k) => k.title));
  for (const f of FILES) {
    const code = fs.readFileSync(path.join(here, f), 'utf8');
    for (const m of code.matchAll(CALL)) {
      if (m[1] === '`' && m[2]!.includes('${')) continue;
      const key = m[2]!.replaceAll(/\\(['"`\\])/g, '$1');
      if (hasChinese(key)) used.add(key);
    }
  }
  return [...used];
}

describe('「新版本发布」弹窗和更新说明四块的英文词条', () => {
  const used = usedKeys();

  it('认出来的词条数对得上（数不对多半是认词条的写法变了）', () => {
    expect(used.length).toBeGreaterThanOrEqual(20);
  });

  it('每一句都有英文，四块的块名也有', () => {
    const missing = used.filter((k) => !dict[k]);
    expect(missing).toEqual([]);
    expect(NOTE_KINDS.map((k) => dict[k.title])).toEqual([
      'New features',
      'Fixes',
      'Improvements',
      'Before / after you upgrade',
    ]);
  });

  it('占位符一个不少、一个不多', () => {
    const translated = used.filter((k) => dict[k]);
    expect(translated.map((k) => [k, holders(dict[k]!)])).toEqual(
      translated.map((k) => [k, holders(k)]),
    );
  });

  it('新词条放在公共词表 en-console.ts 里；和 en-biz.ts 重复的译法一样', () => {
    expect(used.filter((k) => !(k in enBiz || k in enConsole))).toEqual([]);
    const both = used.filter((k) => k in enBiz && k in enConsole);
    expect(both.map((k) => [k, enConsole[k]])).toEqual(
      both.map((k) => [k, enBiz[k]]),
    );
  });
});

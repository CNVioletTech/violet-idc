import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enMigrateBase from '#/adm/i18n/lang/en-migrate-base';

/**
 * 2.6.3.0 授权 / 售后服务相关的几页（系统授权、插件市场、在线更新、插件管理、底部授权横幅）的英文界面：
 *  - 模板里不能有写死的中文和中文标点：「{{ $t('售后服务') }}：{{ … }}」在英文界面会变成「Support plan：Standard」
 *    （联调问题 #6）。标点也要过词表：{{ $t('：') }}，英文词表里是半角；
 *  - 这几页和它们的规则文件里过词表的每一句中文，英文词表里都有，占位符一个不少、一个不多。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const src = (rel: string) => fs.readFileSync(path.join(here, rel), 'utf8');
const PAGES = [
  './index.vue',
  '../plugin-market/index.vue',
  '../update/index.vue',
  '../plugins/index.vue',
  '../../../components/LicenseBanner/index.vue',
];
const RULES = [
  '../../../api/smart/service.ts',
  '../../../api/smart/license.ts',
  '../../../api/smart/plugin-market.ts',
  '../../../api/smart/update-reject.ts',
];
const dict: Record<string, string> = {
  ...enBiz,
  ...enConsole,
  ...enMigrateBase,
};

const CJK = /[　-〿＀-￯一-鿿]/;

/** 模板里写死的文字：去掉注释、{{ }} 插值和标签（属性里的引号要认，v-if="a > 0" 里的 > 不算标签结束） */
function staticText(sfc: string): string[] {
  const start = sfc.indexOf('<template>');
  const tpl = sfc.slice(start, sfc.lastIndexOf('</template>'));
  return tpl
    .replaceAll(/<!--[\s\S]*?-->/g, '')
    .replaceAll(/\{\{[\s\S]*?\}\}/g, '\0')
    .replaceAll(/<(?:[^>"']|"[^"]*"|'[^']*')*>/g, '\0')
    .split('\0')
    .map((s) => s.trim())
    .filter(Boolean);
}

/** 和 admin/update/i18n.test.ts 认的写法一样：t('…') / $t('…')，跨行的也算 */
const CALL = /\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
const hasChinese = (s: string) => CJK.test(s);
const holders = (s: string) =>
  [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].toSorted();

describe('授权 / 售后服务几页的英文界面', () => {
  it('检查本身认得出联调时那种写法', () => {
    expect(
      staticText(
        `<template><b v-if="a > 0">{{ $t('售后服务') }}：{{ x }}</b></template>`,
      ),
    ).toEqual(['：']);
  });

  it('模板里没有写死的中文和中文标点（标点也过词表）', () => {
    const bad = PAGES.flatMap((f) =>
      staticText(src(f))
        .filter((s) => CJK.test(s))
        .map((s) => `${f}: ${s}`),
    );
    expect(bad).toEqual([]);
  });

  it('中文标点在英文词表里是半角', () => {
    expect(['：', '，', '、', '（', '）'].map((k) => enConsole[k])).toEqual([
      ': ',
      ', ',
      ', ',
      '(',
      ')',
    ]);
  });

  it('过词表的每一句都有英文，占位符对得上', () => {
    const used = new Set<string>();
    for (const f of [...PAGES, ...RULES]) {
      for (const m of src(f).matchAll(CALL)) {
        if (m[1] === '`' && m[2]!.includes('${')) continue;
        const key = m[2]!.replaceAll(/\\(['"`\\])/g, '$1');
        if (hasChinese(key)) used.add(key);
      }
    }
    expect(used.size).toBeGreaterThan(100);
    const keys = [...used];
    // 「个」「家」这类量词英文故意是空串（有键就算有）
    expect(keys.filter((k) => !(k in dict))).toEqual([]);
    const translated = keys.filter((k) => dict[k]);
    // 「{n} 折」英文说「{off}% off」：用的是另一个参数（service.ts 里两个都给），不比
    const same = translated.filter((k) => k !== '{n} 折');
    expect(same.map((k) => [k, holders(dict[k]!)])).toEqual(
      same.map((k) => [k, holders(k)]),
    );
    // 英文译文里不夹中文标点
    expect(
      translated.filter((k) => /[：，；（）。、]/.test(dict[k]!)),
    ).toEqual([]);
  });
});

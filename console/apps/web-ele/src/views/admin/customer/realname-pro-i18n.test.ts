import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import {
  realNameVerifySourceText,
  realNameVerifyStatusText,
  tenantTypeText,
} from '#/adm/api/smart/enums.generated';
import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enPro from '#/adm/i18n/lang/en-realname-pro';
import { INFO_LABEL } from '#/admin/realname-records';
import { realNameStatusText } from '#/admin/realname-status';

/**
 * 「实名认证 › 全部记录」、商品「实名要求」这两块的英文词条（adm/i18n/lang/en-realname-pro.ts）：
 *  - 页面里过词表的每一句中文（含按变量取的：材料的键名、三个选项和它们的说明、状态对照表里的字），合起来的词表里都有；
 *  - 这份词表里没有已经不用的词条；占位符对得上；和别的词表都有的词条译法一样。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const src = path.join(here, '../../..');
const FILES = [
  'views/admin/customer/realname-records.vue',
  'views/admin/catalog/parts/product-realname.vue',
];
const dict = enPro as Record<string, string>;

/** 和 scripts-local/i18n-coverage.mjs 认的写法一样：t('…')，跨行的也算 */
const CALL = /\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
/** 脚本里单引号括着的带中文的字符串：选项的字、说明、材料的标题，页面拿去 t(变量) */
const QUOTED = /'((?:[^'\\\n]|\\.)*)'/g;
const hasChinese = (s: string) => /[一-鿿]/.test(s);
const holders = (s: string) =>
  [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].toSorted();

function usedKeys(): Map<string, string> {
  const used = new Map<string, string>();
  const add = (key: string, from: string) => {
    if (hasChinese(key) && !used.has(key)) used.set(key, from);
  };
  for (const f of FILES) {
    const code = fs.readFileSync(path.join(src, f), 'utf8');
    for (const m of code.matchAll(CALL)) {
      if (m[1] === '`' && m[2]!.includes('${')) continue;
      add(m[2]!.replaceAll(/\\(['"`\\])/g, '$1'), f);
    }
    const script = code.slice(
      code.indexOf('<script'),
      code.indexOf('</script>'),
    );
    // 注释里的字不算
    const bare = script
      .replaceAll(/\/\*[\s\S]*?\*\//g, '')
      .replaceAll(/^\s*\/\/.*$/gm, '');
    for (const m of bare.matchAll(QUOTED)) add(m[1]!, f);
  }
  for (const label of Object.values(INFO_LABEL))
    add(label, 'admin/realname-records.ts');
  // 状态对照表（后端生成的 enums.generated.ts）里的字：页面拿去 t(变量)
  const enums = 'adm/api/smart/enums.generated.ts';
  for (const s of [0, 1, 2, 3]) add(realNameStatusText(s), enums);
  for (const s of [1, 2, 3]) add(realNameVerifyStatusText(s), enums);
  for (const s of [1, 2]) {
    add(realNameVerifySourceText(s), enums);
    add(tenantTypeText(s), enums);
  }
  return used;
}

async function otherDicts(): Promise<Record<string, string>> {
  const pages = import.meta.glob<{ default?: Record<string, string> }>(
    '../../../adm/i18n/lang/en-*.ts',
  );
  const others: Record<string, string> = { ...enBiz, ...enConsole };
  for (const [file, load] of Object.entries(pages)) {
    if (/\/en-(?:biz|console|realname-pro)\.ts$/.test(file)) continue;
    const page = await load();
    Object.assign(others, page.default);
  }
  return others;
}

describe('实名认证「全部记录」、商品「实名要求」的英文词条', () => {
  const used = usedKeys();

  it('收集到的句子数量对得上（数不对多半是认词条的写法变了）', () => {
    expect(used.size).toBeGreaterThan(60);
    for (const k of [
      '最近手工设置',
      '查看完整证件号',
      '法定代表人',
      '核验时间',
      '跟随全站',
      '必须实名',
      '不管可用区、全站怎么设，买这个商品都不要求实名。',
      '在线核验',
      '未通过',
      '企业',
    ])
      expect([k, used.has(k)]).toEqual([k, true]);
  });

  it('用到的每一句，合起来的词表里都有，译文不是空的', async () => {
    const all = { ...(await otherDicts()), ...dict };
    const missing = [...used]
      .filter(([k]) => !all[k]?.trim())
      .map(([k, f]) => `${k} ← ${f}`);
    expect(missing).toEqual([]);
  });

  it('这份词表里没有已经不用的词条', () => {
    expect(Object.keys(dict).filter((k) => !used.has(k))).toEqual([]);
  });

  it('占位符：译文里的和中文里的一样', () => {
    const bad = Object.entries(dict)
      .filter(([k, v]) => holders(k).join(',') !== holders(v).join(','))
      .map(([k]) => k);
    expect(bad).toEqual([]);
  });

  it('和别的词表都有的词条，译法一样（不把别的页面上那一句悄悄改掉）', async () => {
    const others = await otherDicts();
    const clash = Object.entries(dict)
      .filter(([k, v]) => k in others && others[k] !== v)
      .map(([k, v]) => `${k}: 这里 ${v} / 别处 ${others[k]}`);
    expect(clash).toEqual([]);
  });
});

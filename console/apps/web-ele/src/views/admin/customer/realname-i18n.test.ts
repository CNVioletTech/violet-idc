import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enRealname from '#/adm/i18n/lang/en-realname';
import { adminNav } from '#/admin/menu';
import {
  checkSetStatus,
  realNameStatusText,
  SETTABLE_STATUS,
  targetHint,
} from '#/admin/realname-status';

/**
 * 「设置实名状态」（两个版本都有）的英文词条（adm/i18n/lang/en-realname.ts）跟着功能走：
 *  - 弹窗、变更记录、规则里过词表的每一句中文都有译文（规则里的句子是按变量取的，这里把规则跑一遍收集）；
 *    只算两个版本都在的词表，商业版页面的词表开源导出时会删掉，不能指望；
 *  - 租户详情上的入口、菜单表里「实名认证」和它两个页签的名字、商品编辑弹窗保存时的那句提示也都有；
 *  - 这份词表里没有已经不用的词条；带占位符的译文里占位符一个不少、一个不多；
 *  - 词表是合成一份用的：和别的词表都有的词条译法必须一样，不然切到英文时别的页面上那一句会被悄悄改掉。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const src = path.join(here, '../../..');
/** 两个版本都有的页面文件：里面 t('…') 的每一句都要有译文 */
const FILES = [
  'views/admin/customer/parts/realname-status-dialog.vue',
  'views/admin/customer/parts/realname-status-logs.vue',
];
/** 搬来的老页面里这次加的几句（老页面里别的句子不归这份单测管） */
const ADDED: Record<string, string[]> = {
  'adm/views/admin-tenant/tenant-detail/index.vue': [
    '设置实名状态',
    '实名状态',
    '实名核验',
    '实名状态变更记录',
  ],
  'adm/views/catalog/products/index.vue': [
    '商品已保存，但实名要求没有保存：{v1}',
  ],
};
const dict = enRealname as Record<string, string>;

/** 和 scripts-local/i18n-coverage.mjs 认的写法一样：t('…') / $t('…')，跨行的也算 */
const CALL = /\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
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
  }
  // 规则（admin/realname-status.ts）返回的句子：页面拿去 t(变量)
  const rules = 'admin/realname-status.ts';
  for (const o of SETTABLE_STATUS) add(o.text, rules);
  for (const s of [0, 1, 2, 3]) add(realNameStatusText(s), rules);
  for (const [current, target, reason] of [
    [0, 2, 'x'],
    [1, 1, 'x'],
    [0, 1, ''],
    [0, 1, '字'.repeat(201)],
  ] as const)
    add(checkSetStatus(current, target, reason), rules);
  for (const current of [0, 1, 2, 3])
    for (const target of [0, 1])
      for (const gated of [true, false])
        add(targetHint(current, target, gated), rules);
  // 老页面里这次加的几句：确实写在那个文件里
  for (const [f, keys] of Object.entries(ADDED)) {
    const code = fs.readFileSync(path.join(src, f), 'utf8');
    for (const k of keys) {
      expect([f, k, code.includes(`'${k}'`)]).toEqual([f, k, true]);
      add(k, f);
    }
  }
  // 菜单表里「实名认证」那一页和它的页签
  const page = adminNav
    .flatMap((t) => t.sections.flatMap((s) => s.pages))
    .find((p) => p.path === '/customer/realname')!;
  add(page.title, 'admin/menu.ts');
  for (const tab of page.tabs ?? []) add(tab.title, 'admin/menu.ts');
  return used;
}

/** 别的词表：两份公共的，加上各页面专用的（和 admin/kit/i18n.ts 一样按 glob 取；商业版的开源导出时不在） */
async function otherDicts(): Promise<Record<string, string>> {
  const pages = import.meta.glob<{ default?: Record<string, string> }>(
    '../../../adm/i18n/lang/en-*.ts',
  );
  const others: Record<string, string> = { ...enBiz, ...enConsole };
  for (const [file, load] of Object.entries(pages)) {
    if (/\/en-(?:biz|console|realname)\.ts$/.test(file)) continue;
    const page = await load();
    Object.assign(others, page.default);
  }
  return others;
}

describe('设置实名状态的英文词条', () => {
  const used = usedKeys();

  it('收集到的句子数量对得上（数不对多半是认词条的写法变了）', () => {
    expect(used.size).toBeGreaterThan(30);
    for (const k of [
      '设置实名状态',
      '请填写原因',
      '这一版下单不按实名拦，这个状态只作为记录。',
      '实名认证',
      '待审批',
      '全部记录',
      '已实名',
      '认证失败',
    ])
      expect([k, used.has(k)]).toEqual([k, true]);
  });

  it('用到的每一句都有译文：只算两个版本都在的词表（两份公共的 + 这一份），不指望商业版页面的词表', () => {
    const all: Record<string, string> = { ...enBiz, ...enConsole, ...dict };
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

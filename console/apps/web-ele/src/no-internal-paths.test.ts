import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

/**
 * 这个仓库就是开源导出的前端，源码（含注释、测试）里不能留开发机上的内部路径：
 * 内部报告目录、本机用户目录、工作区目录、助手的记忆目录。
 * 要说明接口出处，指后端仓库里公开的文档（docs/xxx.md）；原型、截图这类只写是哪一份，不写路径。
 *
 * 接口地址里的 reports（/v1/admin/reports/daily 这类经营报表接口）和页面目录 analytics/reports/ 不算。
 */
const repo = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../..',
);

const SKIP_DIRS = new Set(['.turbo', 'dist', 'node_modules']);
const TEXT_EXT = /\.(?:css|html|js|json|md|mjs|scss|ts|tsx|vue)$/;

function files(dir: string, out: string[] = []): string[] {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(e.name)) continue;
    const p = path.join(dir, e.name);
    if (e.isDirectory()) files(p, out);
    else if (TEXT_EXT.test(e.name)) out.push(p);
  }
  return out;
}

const RULES: Array<[string, RegExp]> = [
  // 经营报表接口（/v1/admin/reports/…、测试标题里简写的 reports/daily）和页面目录不算
  [
    '内部报告目录 reports/',
    /(?<!(?:admin|analytics)\/)reports\/(?!(?:daily|mrr|pay-methods|summary|trend)\b)/,
  ],
  ['本机用户目录 /Users/', /\/Users\//],
  ['工作区目录 orca/workspaces', /orca\/workspaces/],
  ['助手记忆目录 memory/', /(?<![\w-])memory\//],
];

function findInternalPaths(text: string): string[] {
  const hits: string[] = [];
  text.split('\n').forEach((line, i) => {
    for (const [name, re] of RULES) {
      if (re.test(line)) hits.push(`${i + 1}: ${name}`);
    }
  });
  return hits;
}

describe('源码里没有内部路径', () => {
  it('规则本身：内部路径认得出，接口地址和页面目录不误报', () => {
    expect(
      findInternalPaths(' * 照 smart 仓库 reports/v1/x/接口约定.md 写'),
    ).toHaveLength(1);
    expect(
      findInternalPaths(' * 接口约定见 smart/reports/x/API.md'),
    ).toHaveLength(1);
    expect(
      findInternalPaths('（reports/console-2026-11.prototype.html）'),
    ).toHaveLength(1);
    expect(findInternalPaths('/Users/someone/x')).toHaveLength(1);
    expect(findInternalPaths('~/orca/workspaces/x')).toHaveLength(1);
    expect(findInternalPaths('见 memory/notes.md')).toHaveLength(1);

    expect(findInternalPaths("getData('/v1/admin/reports/summary')")).toEqual(
      [],
    );
    expect(findInternalPaths('走 /v1/admin/reports/* 的聚合接口')).toEqual([]);
    expect(findInternalPaths('近 7 日按 reports/daily?days=7')).toEqual([]);
    expect(
      findInternalPaths("'adm/views/analytics/reports/index.vue'"),
    ).toEqual([]);
    expect(findInternalPaths('in-memory/cache')).toEqual([]);
  });

  it('apps/ 和 packages/ 下的源码、样式、测试都没有', () => {
    const bad: string[] = [];
    for (const top of ['apps', 'packages']) {
      for (const f of files(path.join(repo, top))) {
        // 这份测试自己写着规则和反例
        if (f === fileURLToPath(import.meta.url)) continue;
        for (const h of findInternalPaths(fs.readFileSync(f, 'utf8'))) {
          bad.push(`${path.relative(repo, f)}:${h}`);
        }
      }
    }
    expect(bad).toEqual([]);
  });
});

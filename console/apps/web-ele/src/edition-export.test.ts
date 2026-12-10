import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

/**
 * 开源社区版导出要删的商业版专用源码（edition-strip.ts 的 COMMERCIAL_EXPORT_EXCLUDE）：
 * 删掉以后别的源码不能还引着它们，不然开源仓库编不过。按词表那样用 glob 加载的不算引用。
 */
const repo = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../..',
);
const src = path.join(repo, 'apps/web-ele/src');
// edition-strip.ts 属于 tsconfig.node（vite 配置那一边），这里按文本读出 COMMERCIAL_EXPORT_EXCLUDE 里的路径
const strip = fs.readFileSync(
  path.join(repo, 'apps/web-ele/edition-strip.ts'),
  'utf8',
);
const block = strip.slice(
  strip.indexOf('export const COMMERCIAL_EXPORT_EXCLUDE'),
  strip.indexOf(
    '\n};',
    strip.indexOf('export const COMMERCIAL_EXPORT_EXCLUDE'),
  ),
);
const excluded: string[] = [...block.matchAll(/'(apps\/[^']+)'/g)].map(
  (m) => m[1]!,
);

function sources(dir: string, out: string[] = []): string[] {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) sources(p, out);
    else if (/\.(?:ts|vue)$/.test(e.name)) out.push(p);
  }
  return out;
}

describe('开源导出要删的商业版专用源码', () => {
  it('登记的文件要么都在（这个仓库），要么都已删掉（开源导出的源码），路径没写错', () => {
    expect(excluded.length).toBeGreaterThan(0);
    const present = excluded.filter((f) => fs.existsSync(path.join(repo, f)));
    expect([0, excluded.length]).toContain(present.length);
  });

  it('删掉以后不会有别的源码还引着它们', () => {
    const left = sources(src).filter(
      (p) => !excluded.includes(path.relative(repo, p)),
    );
    for (const f of excluded) {
      const name = path.basename(f).replace(/\.ts$/, '');
      // import ... from '…/name'、import('…/name.vue') 这类写法
      const ref = new RegExp(
        String.raw`(?:from|import\()\s*['"][^'"]*/${name.replaceAll('.', String.raw`\.`)}(?:\.ts)?['"]`,
      );
      const users = left
        .filter((p) => ref.test(fs.readFileSync(p, 'utf8')))
        .map((p) => path.relative(repo, p));
      expect(users, `${f} 还被引用`).toEqual([]);
    }
  });
});

describe('会进开源导出的源码', () => {
  it('注释里不带旧控制台在开发机上的目录名', () => {
    // 目录名拼出来写，免得这份测试自己被扫到
    const old = ['code', 'eleadmim'].join('_');
    const hits = sources(src)
      .filter((p) => fs.readFileSync(p, 'utf8').includes(old))
      .map((p) => path.relative(repo, p));
    expect(hits).toEqual([]);
  });
});

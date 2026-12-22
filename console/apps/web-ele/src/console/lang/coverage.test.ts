import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

/**
 * 用户端英文的守门单测（2026-12 第 2 步全量）。查三件事：
 *
 *  1. 已经做过英文的目录（下面的 DONE）里，页面上不能有「没走 t() 的中文」：
 *     模板里直接写的中文字、写死的中文属性（placeholder="…"、title="…"）都算；
 *  2. 这些目录里出现的每一句中文（脚本和模板表达式里的字符串）都要在英文词表里有词条。
 *     常量表（TABS、STATUS_TEXT 这类）按约定留着中文原文、显示时再包 t(x.text)，
 *     所以不只查 t('…') 里的，凡是带中文的字符串都查；
 *     拼出来的句子（`共 ${n} 条`）要改成带占位符的整句 t('共 {n} 条', { n })，不然英文没法调语序；
 *  3. 同一句中文在几份词表里都有时，英文必须一样；英文里用到的 {占位符} 中文原文里必须有。
 *
 * 确实不是给人看的中文（比对后端返回的值、正则）在那一行末尾加注释 `// i18n-skip` 放过。
 * 以后每做完一个目录，在 DONE 里加一行。
 */
const SRC = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

/** 已经做过英文的目录 / 文件（相对 src）。每个中心一行，后面几批接着加 */
const DONE: Record<string, string[]> = {
  billing: ['views/billing'],
  account: ['views/account'],
  support: ['views/support'],
  // ---- 第 2 批 ----
  domain: ['views/domain'],
  mail: ['views/mail'],
  // 选购分两段做：选 / 配 / 购物车一段，付款 / 开通结果 / 访客页和它们共用的文案一段
  shop: [
    'views/shop/catalog.vue',
    'views/shop/configure.vue',
    'views/shop/use-configure.ts',
    'views/shop/cart.vue',
    'views/shop/parts',
  ],
  shopPay: [
    'views/shop/pay.vue',
    'views/shop/pay-result.vue',
    'views/shop/guest-configure.vue',
    'layouts/guest.vue',
    'console/pay-action.ts',
    'console/pay-pending.ts',
    'console/offline-rejected.ts',
    'console/route-text.ts',
  ],
  // ---- 第 3 批：借用的旧后台页重写成用户端写法、登录注册页 ----
  legacyBillingA: [
    'views/billing/usage.vue',
    'views/billing/insight.vue',
    'views/billing/bill-print.vue',
  ],
  legacyBillingB: ['views/billing/referral.vue', 'views/billing/reseller.vue'],
  legacySupport: [
    'views/support/kb.vue',
    'views/support/status.vue',
    'views/account/contracts.vue',
    'views/account/icp.vue',
    'views/public',
  ],
  auth: [
    'views/_core/authentication/login.vue',
    'views/_core/authentication/register.vue',
    'views/_core/authentication/forget-password.vue',
    'views/_core/authentication/impersonate.vue',
    'views/_core/authentication/parts',
    'layouts/auth.vue',
    'console/pay-client.ts',
  ],
  // ---- 第 4 批：实例这一块（2.6.1 合进来之后） ----
  instanceDetail: [
    'views/instance/detail.vue',
    'views/instance/parts/shared.ts',
    'views/instance/parts/plugin-actions.ts',
    'views/instance/parts/action-runner.vue',
    'views/instance/parts/region-flag.vue',
    'views/instance/parts/flags.ts',
    'views/instance/parts/line-chart.vue',
    'views/instance/parts/bar-chart.vue',
    'views/instance/parts/os-icon.vue',
  ],
  instanceTabs: [
    'views/instance/parts/snap-tab.vue',
    'views/instance/parts/net-tab.vue',
    'views/instance/parts/system-tab.vue',
    'views/instance/parts/bill-tab.vue',
    'views/instance/parts/ssl-tab.vue',
    'views/instance/parts/transfer-dialog.vue',
  ],
  instanceList: [
    'views/instance/list.vue',
    'views/instance/activities.vue',
    'views/instance/activity-text.ts',
    'views/instance/line-overview.vue',
    'views/instance/goto.vue',
    'views/instance/legacy-line.vue',
    'views/overview',
  ],
};

const CJK = /[㐀-鿿]/;

const dictFiles = import.meta.glob<{
  default?: Record<string, string>;
  enRail?: Record<string, string>;
}>('./en-*.ts', { eager: true });

function mergedDict() {
  const all: Record<string, string> = {};
  const clash: string[] = [];
  for (const [file, mod] of Object.entries(dictFiles)) {
    for (const [key, value] of Object.entries(mod.default ?? {})) {
      if (key in all && all[key] !== value)
        clash.push(`${key} → "${all[key]}" 和 ${file} 的 "${value}"`);
      all[key] = value;
    }
  }
  return { all, clash };
}

function walk(target: string): string[] {
  const abs = path.join(SRC, target);
  if (statSync(abs).isFile()) return [abs];
  return readdirSync(abs).flatMap((name) => {
    const rel = path.join(target, name);
    if (statSync(path.join(SRC, rel)).isDirectory()) return walk(rel);
    return /\.(?:ts|vue)$/.test(name) && !name.endsWith('.test.ts')
      ? [path.join(SRC, rel)]
      : [];
  });
}

interface Lit {
  interp: boolean;
  line: number;
  text: string;
}

/** 从一段脚本（或模板表达式）里找出字符串，跳过注释。带 // i18n-skip 的行不要 */
function literals(code: string, lineBase = 1): Lit[] {
  const out: Lit[] = [];
  const skipLines = new Set<number>();
  let line = lineBase;
  let i = 0;
  const n = code.length;
  while (i < n) {
    const ch = code[i]!;
    if (ch === '\n') {
      line++;
      i++;
    } else if (ch === '/' && code[i + 1] === '/') {
      const end = code.indexOf('\n', i);
      const text = code.slice(i, end === -1 ? n : end);
      if (text.includes('i18n-skip')) skipLines.add(line);
      i = end === -1 ? n : end;
    } else if (ch === '/' && code[i + 1] === '*') {
      const end = code.indexOf('*/', i + 2);
      const text = code.slice(i, end === -1 ? n : end + 2);
      line += text.split('\n').length - 1;
      i += text.length;
    } else if (ch === "'" || ch === '"' || ch === '`') {
      const start = line;
      let j = i + 1;
      let text = '';
      let interp = false;
      while (j < n && code[j] !== ch) {
        if (code[j] === '\\') {
          text += code[j + 1] === 'n' ? '\n' : (code[j + 1] ?? '');
          j += 2;
          continue;
        }
        if (ch === '`' && code[j] === '$' && code[j + 1] === '{') {
          // 模板字符串里的 ${…}：整段跳过（里面的字符串另外再扫）
          interp = true;
          let depth = 1;
          let k = j + 2;
          while (k < n && depth > 0) {
            if (code[k] === '{') depth++;
            else if (code[k] === '}') depth--;
            k++;
          }
          out.push(...literals(code.slice(j + 2, k - 1), line));
          text += '$';
          text += '{}';
          j = k;
          continue;
        }
        if (code[j] === '\n') line++;
        text += code[j];
        j++;
      }
      out.push({ interp, line: start, text });
      i = j + 1;
    } else {
      i++;
    }
  }
  return out.filter((l) => !skipLines.has(l.line));
}

interface Problem {
  line: number;
  text: string;
  why: string;
}

function lineOf(source: string, index: number) {
  return source.slice(0, index).split('\n').length;
}

/** 模板：找出直接写的中文、写死的中文属性；表达式里的字符串交给 literals */
function scanTemplate(source: string, base: number) {
  const bare: Problem[] = [];
  const lits: Lit[] = [];
  const tpl = source.replaceAll(/<!--[\s\S]*?-->/g, (m) =>
    m.replaceAll(/[^\n]/g, ' '),
  );
  const expr = (code: string, index: number) =>
    lits.push(...literals(code, base + lineOf(tpl, index) - 1));
  const text = (chunk: string, index: number) => {
    let rest = chunk;
    for (const m of chunk.matchAll(/\{\{([\s\S]*?)\}\}/g)) {
      expr(m[1]!, index + m.index);
      rest = rest.replace(m[0], ' ');
    }
    if (CJK.test(rest))
      bare.push({
        line: base + lineOf(tpl, index) - 1,
        text: rest.trim().replaceAll(/\s+/g, ' ').slice(0, 40),
        why: '模板里直接写的中文，没走 t()',
      });
  };
  let i = 0;
  let from = 0;
  while (i < tpl.length) {
    if (tpl[i] === '<' && /[a-z/]/i.test(tpl[i + 1] ?? '')) {
      text(tpl.slice(from, i), from);
      let j = i + 1;
      let quote = '';
      while (j < tpl.length && (quote || tpl[j] !== '>')) {
        if (quote) {
          if (tpl[j] === quote) quote = '';
        } else if (tpl[j] === '"' || tpl[j] === "'") quote = tpl[j]!;
        j++;
      }
      const tag = tpl.slice(i, j + 1);
      for (const m of tag.matchAll(/\s([:@#]?[\w.:[\]-]+)="([^"]*)"/g)) {
        const [, name, value] = m as unknown as [string, string, string];
        const at = i + m.index;
        if (/^(?:[:@#]|v-)/.test(name)) expr(value, at);
        else if (CJK.test(value))
          bare.push({
            line: base + lineOf(tpl, at) - 1,
            text: `${name}="${value.slice(0, 30)}"`,
            why: '写死的中文属性，改成 :属性="t(\'…\')"',
          });
      }
      i = j + 1;
      from = i;
    } else {
      i++;
    }
  }
  text(tpl.slice(from), from);
  return { bare, lits };
}

function scanFile(file: string, dict: Record<string, string>): Problem[] {
  const source = readFileSync(file, 'utf8');
  const problems: Problem[] = [];
  let lits: Lit[] = [];
  if (file.endsWith('.vue')) {
    const tStart = source.indexOf('<template>');
    const tEnd = source.lastIndexOf('</template>');
    if (tStart !== -1 && tEnd > tStart) {
      const scanned = scanTemplate(
        source.slice(tStart + 10, tEnd),
        lineOf(source, tStart + 10),
      );
      problems.push(...scanned.bare);
      lits.push(...scanned.lits);
    }
    for (const m of source.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g))
      lits.push(
        ...literals(m[1]!, lineOf(source, m.index + m[0].indexOf('>') + 1)),
      );
  } else {
    lits = literals(source);
  }
  for (const l of lits) {
    if (!CJK.test(l.text)) continue;
    if (l.interp)
      problems.push({
        line: l.line,
        text: l.text.slice(0, 40),
        why: "拼出来的句子，改成带占位符的整句 t('… {n} …', { n })",
      });
    else if (!(l.text in dict))
      problems.push({
        line: l.line,
        text: l.text.slice(0, 40),
        why: '英文词表里没有这一句',
      });
  }
  return problems;
}

describe('用户端英文词表', () => {
  const { all, clash } = mergedDict();

  it('同一句中文在几份词表里的英文一样', () => {
    expect(clash).toEqual([]);
  });

  it('英文里用到的占位符，中文原文里都有', () => {
    const bad = Object.entries(all).filter(([key, value]) =>
      [...value.matchAll(/\{(\w+)\}/g)].some((m) => !key.includes(m[0])),
    );
    expect(bad.map(([key]) => key)).toEqual([]);
  });

  it.each(Object.entries(DONE))(
    '%s：页面里的中文都走了 t()，词表里都有',
    (_center, targets) => {
      const report = targets
        .flatMap((target) => walk(target))
        .flatMap((file) =>
          scanFile(file, all).map(
            (p) => `${path.relative(SRC, file)}:${p.line} ${p.why}：${p.text}`,
          ),
        );
      expect(report).toEqual([]);
    },
  );
});

/**
 * 更新说明（授权服务器检查更新返回的 notes）按四块拆开，给「新版本发布」弹窗和在线更新页用。
 *
 * notes 是纯文本，由发版时写进授权服务器的发布记录（写法见后端 docs/update-notes-format.md）：
 *
 *   【问题修复】
 *   1、……
 *   2、……
 *
 *   【升级注意事项】
 *   3、……
 *
 *   —— 以下是 2.5.0.2 的内容 ——
 *   （更早版本的说明，可能是老格式）
 *
 * - 块标题固定四种：【新增功能】【问题修复】【优化】【升级注意事项】；
 * - 条目以「数字、」开头（推荐，2.5.0.3 及以前的在线更新页按 Markdown 渲染，这样写才不会被当成列表、前后对不齐，
 *   见 release-notes-format.test.ts）；原来的「数字. 」（2.5.0.3 第一版线上说明就是这样写的）和「数字．」也认；
 * - 第一条「—— 以下是」分隔线之前是这一版的，之后是历史，每条分隔线起一段；
 * - 认不出来（老格式，比如 2.5.0.2 的【2.5.0.2 新增】、「- 」开头的条目）就整段按原文显示，
 *   宁可不分块也不能丢字、不能报错。
 *
 * 只拆字、不出 HTML：显示时一律当文本放进模板（不用 v-html），发布记录里写了标签也只会原样显示。
 */

export type NoteKind = 'feature' | 'fix' | 'improve' | 'notice';

/** 四种块，按显示的先后排 */
export const NOTE_KINDS: ReadonlyArray<{ kind: NoteKind; title: string }> = [
  { kind: 'feature', title: '新增功能' },
  { kind: 'fix', title: '问题修复' },
  { kind: 'improve', title: '优化' },
  { kind: 'notice', title: '升级注意事项' },
];

export interface NoteItem {
  /** 显示的编号：四块之间连续，从 1 起（不用原文写的号，原文写错了也显示对） */
  no: number;
  /** 条目文字（去掉了开头的「数字. 」；折行的接在后面，中间是换行） */
  text: string;
}

export interface NoteSection {
  items: NoteItem[];
  kind: NoteKind;
  /** 块名（中文原文，显示时过词表） */
  title: string;
}

export interface NoteSegment {
  /** 这一段的原文（去掉了首尾空行），认不出块时整段显示它 */
  raw: string;
  /** 认出来的块（按四种块的固定顺序、去掉了没条目的块）；认不出时是空数组 */
  sections: NoteSection[];
  /** 分隔线上的字，如「以下是 2.5.0.2 的内容」；这一版的那段为空串 */
  title: string;
}

export interface ParsedNotes {
  /** 这一版的（第一条分隔线之前） */
  current: NoteSegment;
  /** 分隔线之后的历史，每条分隔线一段 */
  history: NoteSegment[];
}

/**
 * 分隔线：破折号 +「以下是 …」，结尾的破折号可有可无。破折号写成 ——、—、--、–– 都算；
 * 单个半角减号不算（老格式的条目是「- 」开头的，「- 以下是……」可能是一条正文）
 */
const SEPARATOR = /^\s*(?:[—–-]{2,}|—)\s*(以下是.*?)\s*[—–-]*\s*$/;
const HEADING = /^【(新增功能|问题修复|优化|升级注意事项)】$/;
/** 别的【…】开头的行：老格式的块标题（【2.5.0.2 新增】），见到就整段按原文 */
const OTHER_HEADING = /^【[^】]*】/;
/**
 * 条目：「1、」（推荐）「1. 」「1．」。只有半角点后面紧跟数字的（2.5.0.3 开头的一行）不算；
 * 顿号、全角点后面紧跟数字的照样是条目（「3、2.6 新增的页面…」「4、8 个菜单名…」）
 */
const ITEM = /^(\d{1,3})\s*(?:[．、]|\.(?!\d))\s*(.*)$/;

const KIND_OF: Record<string, NoteKind> = Object.fromEntries(
  NOTE_KINDS.map((k) => [k.title, k.kind]),
);

/** 一段文字里的块；有认不出的东西就返回空数组 */
function sectionsOf(body: string): NoteSection[] {
  const found = new Map<NoteKind, string[]>();
  let current: string[] | undefined;
  for (const rawLine of body.split('\n')) {
    const line = rawLine.trim();
    if (!line) continue;
    const head = HEADING.exec(line);
    if (head) {
      const kind = KIND_OF[head[1]!]!;
      current = found.get(kind) ?? [];
      found.set(kind, current);
      continue;
    }
    if (OTHER_HEADING.test(line)) return [];
    const item = ITEM.exec(line);
    // 块标题前面的开场白、块里第一行就不是编号：认不出来
    if (!current) return [];
    if (item) {
      current.push(item[2]!.trim());
    } else if (current.length > 0) {
      current[current.length - 1] += `\n${line}`;
    } else {
      return [];
    }
  }
  let no = 0;
  const out: NoteSection[] = [];
  for (const { kind, title } of NOTE_KINDS) {
    const texts = (found.get(kind) ?? []).filter((t) => t.trim());
    if (texts.length === 0) continue;
    out.push({ items: texts.map((text) => ({ no: ++no, text })), kind, title });
  }
  return out;
}

function segment(lines: string[], title: string): NoteSegment {
  const raw = lines.join('\n').trim();
  return { raw, sections: raw ? sectionsOf(raw) : [], title };
}

/** 拆开更新说明。null / 空串也返回结构，调用方不用判空 */
export function parseReleaseNotes(notes?: null | string): ParsedNotes {
  const text = (notes ?? '').replaceAll(/\r\n?/g, '\n');
  const parts: Array<{ lines: string[]; title: string }> = [
    { lines: [], title: '' },
  ];
  for (const line of text.split('\n')) {
    const sep = SEPARATOR.exec(line);
    if (sep) {
      parts.push({ lines: [], title: sep[1]!.trim() });
      continue;
    }
    parts[parts.length - 1]!.lines.push(line);
  }
  const [first, ...rest] = parts.map((p) => segment(p.lines, p.title));
  return { current: first!, history: rest.filter((s) => s.raw) };
}

/** 版本号开头的数字段（2.5.0.3 → [2, 5, 0, 3]）；开头不是数字的（dev）认不出，返回 null */
function versionParts(v: string): null | number[] {
  const m = /^\s*v?(\d+(?:\.\d+)*)/.exec(v);
  return m ? m[1]!.split('.').map(Number) : null;
}

/** a 比 b 新吗：按点分的数字逐段比（2.5.0.10 比 2.5.0.9 新），短的后面补 0 */
function newerThan(a: number[], b: number[]): boolean {
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    const d = (a[i] ?? 0) - (b[i] ?? 0);
    if (d !== 0) return d > 0;
  }
  return false;
}

/**
 * 跨版本升级时中间跳过的版本：更新说明里分隔线上写的版本号（「以下是 2.6.0.0 的内容」
 * 「以下是 2.5.0.0、2.5.0.1 的内容…」，至少三段的才算版本号），比当前版本新的那些，按说明里的先后。
 * 这些版本的「升级注意事项」只在完整更新日志里（弹窗只放这一版的）。当前版本认不出来（dev）时返回空。
 */
export function skippedVersions(
  notes: null | string | undefined,
  current: string,
): string[] {
  const cur = versionParts(current ?? '');
  if (!cur) return [];
  const out: string[] = [];
  for (const seg of parseReleaseNotes(notes).history) {
    for (const m of seg.title.matchAll(/\d+(?:\.\d+){2,}/g)) {
      const v = m[0];
      if (!out.includes(v) && newerThan(v.split('.').map(Number), cur)) {
        out.push(v);
      }
    }
  }
  return out;
}

/** 条目文字拆成「普通字 / 网址」几段，网址做成链接（只认 http、https） */
export function linkParts(
  text: string,
): Array<{ href?: string; text: string }> {
  const out: Array<{ href?: string; text: string }> = [];
  const re = /https?:\/\/[^\s<>"'，。；：、）（】【」「]+/g;
  let last = 0;
  for (const m of text.matchAll(re)) {
    // 网址末尾的英文标点（句号、逗号、右括号）多半是句子的，不算进网址
    const url = m[0].replace(/[.,;:)]+$/, '');
    const at = m.index ?? 0;
    if (at > last) out.push({ text: text.slice(last, at) });
    out.push({ href: url, text: url });
    last = at + url.length;
  }
  if (last < text.length) out.push({ text: text.slice(last) });
  return out;
}

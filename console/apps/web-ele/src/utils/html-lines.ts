/**
 * 把一段可能带 HTML 的简介转成干净的纯文本行。
 *
 * 商品简介可能是 HTML：跟随上游建的商品直接抄了上游的描述（老财务是一行一个 <li><strong>核心：</strong>2H</li>），
 * 魔方迁移来的是 <h6>…</h6>…<br>… 这种写法；手写的是「一句话 + 名称：值」的纯文本行。
 * 选购卡片、配置页头、访客选购页只显示「一句话 + 几个规格格子」，所以统一先转成行再拆：
 *
 *  - 块级标签（li、p、div、br、tr、td、h1–h6……）换成换行，其余标签去掉；
 *  - script、style、svg、iframe 这类连内容整段丢掉；
 *  - 实体（&nbsp;、&amp;、&#36; ……）解码成字符；
 *  - 原文里的换行照样算换行（手写的纯文本简介就是按行写的）。
 *
 * 结果只有文字，页面照旧按文字显示（Vue 的插值会转义），不渲染任何 HTML，所以不会多出 XSS 的口子。
 * 纯字符串处理，不经过 DOM：不加载图片、不执行任何东西，Node 里（单测）也能跑。
 */

/** 这些标签前后断行 */
const BLOCK = new Set([
  'address',
  'article',
  'aside',
  'blockquote',
  'br',
  'caption',
  'dd',
  'div',
  'dl',
  'dt',
  'figcaption',
  'figure',
  'footer',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'header',
  'hr',
  'li',
  'main',
  'nav',
  'ol',
  'p',
  'pre',
  'section',
  'table',
  'tbody',
  'td',
  'tfoot',
  'th',
  'thead',
  'tr',
  'ul',
]);

/** 这些标签连里面的内容一起丢掉 */
const DROP = new Set([
  'head',
  'iframe',
  'math',
  'noscript',
  'object',
  'script',
  'select',
  'style',
  'svg',
  'template',
  'textarea',
  'title',
]);

const NAMED: Record<string, string> = {
  amp: '&',
  apos: "'",
  bull: '•',
  copy: '©',
  emsp: '\u2003',
  ensp: '\u2002',
  gt: '>',
  hellip: '…',
  laquo: '«',
  ldquo: '“',
  lsquo: '‘',
  lt: '<',
  mdash: '—',
  middot: '·',
  nbsp: '\u00A0',
  ndash: '–',
  quot: '"',
  raquo: '»',
  rdquo: '”',
  reg: '®',
  rsquo: '’',
  thinsp: '\u2009',
  times: '×',
  trade: '™',
  yen: '¥',
};

/** 解码实体。认不出的原样留着；码点不合法（0、代理区、超出范围）的换成空格 */
export function decodeEntities(s: string): string {
  return s.replaceAll(
    /&(?:#(\d{1,7})|#[xX]([\da-fA-F]{1,6})|([a-zA-Z]{2,8}));?/g,
    (all, dec?: string, hex?: string, name?: string) => {
      if (name) return NAMED[name.toLowerCase()] ?? all;
      const code = dec ? Number.parseInt(dec, 10) : Number.parseInt(hex!, 16);
      // 1114111 = U+10FFFF（最大码点），55296–57343 = U+D800–U+DFFF（代理区）
      const bad =
        !code || code > 1_114_111 || (code >= 55_296 && code <= 57_343);
      return bad ? ' ' : String.fromCodePoint(code);
    },
  );
}

/**
 * 标签、注释、声明（<!doctype>、<?xml?>）。属性值里可能有 >，按引号跳过。
 * 第 1 组是结束标签的斜杠，第 2 组是标签名。
 */
const TAG =
  /<!--[\s\S]*?(?:-->|$)|<!\[CDATA\[[\s\S]*?(?:\]\]>|$)|<[!?][^>]*>?|<(\/?)([a-zA-Z][\w:-]*)(?:[^>"']|"[^"]*"|'[^']*')*>?/g;

/** 是不是像 HTML：有标签或实体才走转换，纯文本原样按行拆 */
const LOOKS_HTML = /<[a-zA-Z!/?]|&(?:#\d|#x[\da-f]|[a-z]{2,8};)/i;

export function htmlToLines(input?: null | string): string[] {
  const s = input === null || input === undefined ? '' : String(input);
  if (!s) return [];
  let text = '';
  if (LOOKS_HTML.test(s)) {
    let last = 0;
    /** 正在丢弃内容的标签（script、style……），等它的结束标签 */
    let dropping = '';
    for (const m of s.matchAll(TAG)) {
      const at = m.index ?? 0;
      if (!dropping) text += s.slice(last, at);
      last = at + m[0].length;
      const name = (m[2] ?? '').toLowerCase();
      if (!name) continue;
      const closing = m[1] === '/';
      if (dropping) {
        if (closing && name === dropping) dropping = '';
        continue;
      }
      if (DROP.has(name)) {
        // 自闭合的（<svg/>）没有内容可丢
        if (!closing && !m[0].endsWith('/>')) dropping = name;
        continue;
      }
      if (BLOCK.has(name)) text += '\n';
    }
    if (!dropping) text += s.slice(last);
    // 去掉标签以后才解码：&lt;script&gt; 解出来只是文字，不会再被当成标签
    text = decodeEntities(text);
  } else {
    text = s;
  }
  // \u2028、\u2029 也是换行；\u00a0（&nbsp;）、零宽空格、BOM 当空白
  return text
    .split(/\r\n|[\n\r\u2028\u2029]/)
    .map((l) => l.replaceAll(/[\s\u00A0\u200B\uFEFF]+/g, ' ').trim())
    .filter(Boolean);
}

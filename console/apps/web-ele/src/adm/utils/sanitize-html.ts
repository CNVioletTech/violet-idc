/**
 * 富文本白名单清洗（给 v-html 用）。
 *
 * 商品描述允许运营写 HTML（加粗、列表、表格、图片……），但运营账号不等于可信：
 * 一个被盗的后台账号能往描述里塞 <script> / onerror / javascript: 链接，
 * 然后每个打开目录的客户都中招。所以照旧只放行明确列出的标签与属性，
 * 其余连同内容里的事件属性一起丢掉。
 *
 * 用 DOMParser 而不是正则：HTML 的容错解析花样太多（</script >、<svg><script>、
 * 属性里的实体编码），正则版本每隔几个月就会被绕一次。
 */
import { safeUrl } from './markdown';

const TAGS = new Set([
  'p',
  'br',
  'hr',
  'div',
  'span',
  'b',
  'strong',
  'i',
  'em',
  'u',
  's',
  'small',
  'sub',
  'sup',
  'mark',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'ul',
  'ol',
  'li',
  'blockquote',
  'pre',
  'code',
  'a',
  'img',
  'table',
  'thead',
  'tbody',
  'tfoot',
  'tr',
  'th',
  'td',
  'caption',
  'figure',
  'figcaption'
]);

/** 通用属性 + 按标签追加的属性 */
const ATTRS: Record<string, Set<string>> = {
  '*': new Set(['title', 'align']),
  a: new Set(['href', 'target', 'rel']),
  img: new Set(['src', 'alt', 'width', 'height']),
  td: new Set(['colspan', 'rowspan']),
  th: new Set(['colspan', 'rowspan']),
  ol: new Set(['start'])
};

/** 图片只认 http(s)、相对路径和 data:image */
function safeImgSrc(raw: string): string | null {
  const u = raw.trim();
  if (/^data:image\/(png|jpe?g|gif|webp|svg\+xml);/i.test(u)) {
    // svg 能带脚本，data:image/svg+xml 不放行
    return /svg/i.test(u) ? null : u;
  }
  const s = safeUrl(u);
  return s === '#' || s.startsWith('mailto:') ? null : s;
}

function cleanNode(node: Node, doc: Document): Node | null {
  if (node.nodeType === Node.TEXT_NODE)
    return doc.createTextNode(node.textContent || '');
  if (node.nodeType !== Node.ELEMENT_NODE) return null;
  const el = node as Element;
  const tag = el.tagName.toLowerCase();
  if (!TAGS.has(tag)) {
    // 不认识的标签：保留其子内容（<font>xx</font> → xx），但 script/style 之类整段丢
    if (
      [
        'script',
        'style',
        'iframe',
        'object',
        'embed',
        'template',
        'noscript'
      ].includes(tag)
    )
      return null;
    const frag = doc.createDocumentFragment();
    el.childNodes.forEach((c) => {
      const n = cleanNode(c, doc);
      if (n) frag.appendChild(n);
    });
    return frag;
  }
  const out = doc.createElement(tag);
  const allowed = new Set([...ATTRS['*'], ...(ATTRS[tag] || [])]);
  for (const { name, value } of Array.from(el.attributes)) {
    const n = name.toLowerCase();
    if (!allowed.has(n)) continue;
    if (n === 'href') {
      out.setAttribute('href', safeUrl(value));
    } else if (n === 'src') {
      const s = safeImgSrc(value);
      if (s) out.setAttribute('src', s);
    } else if (n === 'target') {
      if (value === '_blank') out.setAttribute('target', '_blank');
    } else {
      out.setAttribute(n, value);
    }
  }
  if (tag === 'a' && out.getAttribute('target') === '_blank')
    out.setAttribute('rel', 'noopener noreferrer');
  el.childNodes.forEach((c) => {
    const n = cleanNode(c, doc);
    if (n) out.appendChild(n);
  });
  return out;
}

/** 清洗后的 HTML 串；纯文本原样返回（会转义） */
export function sanitizeHtml(input: string | null | undefined): string {
  const s = input == null ? '' : String(input);
  if (!s) return '';
  if (typeof DOMParser === 'undefined') return '';
  const doc = new DOMParser().parseFromString(`<body>${s}</body>`, 'text/html');
  const root = doc.createElement('div');
  doc.body.childNodes.forEach((c) => {
    const n = cleanNode(c, doc);
    if (n) root.appendChild(n);
  });
  return root.innerHTML;
}

/** 去掉标签只留文字（列表里一行摘要用） */
/**
 * 富文本转成「一行一项」的纯文本行。
 *
 * htmlToText 会把所有空白压成一个空格，<br> 分的行也就粘成了一整行——
 * 商品描述恰恰是用 <br> 分行写的（「CPU：2核心<br>内存：2G」），
 * 粘成一行后按「标签：值」拆，整段都会挤进第一项的值里。
 */
export function htmlToLines(input: string | null | undefined): string[] {
  const s = input == null ? '' : String(input);
  if (!s) return [];
  const withBreaks = s
    .replace(/<br\s*\/?>/gi, '\n')
    .replace(/<\/(p|div|li|tr|h[1-6]|section)\s*>/gi, '\n');
  const text =
    typeof DOMParser === 'undefined'
      ? withBreaks.replace(/<[^>]+>/g, '')
      : new DOMParser().parseFromString(withBreaks, 'text/html').body
          .textContent || '';
  return text
    .split(/\r?\n/)
    .map((l) => l.replace(/\s+/g, ' ').trim())
    .filter(Boolean);
}

export function htmlToText(input: string | null | undefined): string {
  const s = input == null ? '' : String(input);
  if (!s || typeof DOMParser === 'undefined') return s;
  return (
    new DOMParser().parseFromString(s, 'text/html').body.textContent || ''
  )
    .replace(/\s+/g, ' ')
    .trim();
}

/**
 * 把公告这类短文的 Markdown 转成 HTML。只认常用的几样：标题、粗体、斜体、
 * 行内代码、代码块、链接、列表、引用、分隔线、段落。
 *
 * 安全：先把全文转义，再在转义后的文本上加标签，原文里的 HTML 一律当文字显示；
 * 链接只放行 http(s) 和 mailto。所以结果可以直接用 v-html。
 */
const ESC: Record<string, string> = {
  '"': '&quot;',
  '&': '&amp;',
  "'": '&#39;',
  '<': '&lt;',
  '>': '&gt;',
};
const escape = (s: string) => s.replaceAll(/["&'<>]/g, (c) => ESC[c]!);

/** 行内代码的占位记号：正文里不会出现的私用区字符 */
const MARK = '\uE000';

function inline(src: string) {
  // 行内代码先拿出来，里面的星号下划线不再解释
  const codes: string[] = [];
  let s = escape(src.replaceAll(MARK, '')).replaceAll(
    /`([^`]+)`/g,
    (_, c: string) => {
      codes.push(`<code>${c}</code>`);
      return `${MARK}${codes.length - 1}${MARK}`;
    },
  );
  s = s
    .replaceAll(/\[([^\]]+)\]\(([^)\s]+)\)/g, (m, text: string, url: string) =>
      /^(?:https?:\/\/|mailto:)/i.test(url)
        ? `<a href="${url}" target="_blank" rel="noopener noreferrer">${text}</a>`
        : m,
    )
    .replaceAll(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
    .replaceAll(/(^|[^*])\*([^*\s][^*]*)\*/g, '$1<em>$2</em>');
  return s.replaceAll(
    new RegExp(String.raw`${MARK}(\d+)${MARK}`, 'g'),
    (_, i: string) => codes[Number(i)]!,
  );
}

export function renderMarkdown(source: string): string {
  const lines = source.replaceAll('\r\n', '\n').split('\n');
  const out: string[] = [];
  let para: string[] = [];
  let list: null | { items: string[]; tag: 'ol' | 'ul' } = null;
  let quote: string[] = [];

  const flush = () => {
    if (para.length > 0)
      out.push(`<p>${para.map((l) => inline(l)).join('<br>')}</p>`);
    if (list) {
      out.push(
        `<${list.tag}>${list.items.map((i) => `<li>${inline(i)}</li>`).join('')}</${list.tag}>`,
      );
    }
    if (quote.length > 0)
      out.push(
        `<blockquote>${quote.map((l) => inline(l)).join('<br>')}</blockquote>`,
      );
    para = [];
    list = null;
    quote = [];
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;
    if (line.startsWith('```')) {
      flush();
      const code: string[] = [];
      for (i++; i < lines.length && !lines[i]!.startsWith('```'); i++)
        code.push(lines[i]!);
      out.push(`<pre><code>${escape(code.join('\n'))}</code></pre>`);
      continue;
    }
    if (line.trim() === '') {
      flush();
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(line);
    if (h) {
      flush();
      // 公告标题本身是二级标题，正文里的从三级起
      const level = Math.min(6, h[1]!.length + 2);
      out.push(`<h${level}>${inline(h[2]!)}</h${level}>`);
      continue;
    }
    if (/^(?:-{3,}|\*{3,})\s*$/.test(line)) {
      flush();
      out.push('<hr>');
      continue;
    }
    const li = /^\s*(?:([*+-])|(\d+)[.)])\s+(.*)$/.exec(line);
    if (li) {
      const tag = li[1] ? 'ul' : 'ol';
      if (!list || list.tag !== tag) {
        flush();
        list = { items: [], tag };
      }
      list.items.push(li[3]!);
      continue;
    }
    const q = /^>\s?(.*)$/.exec(line);
    if (q) {
      if (para.length > 0 || list) flush();
      quote.push(q[1]!);
      continue;
    }
    if (list || quote.length > 0) flush();
    para.push(line);
  }
  flush();
  return out.join('');
}

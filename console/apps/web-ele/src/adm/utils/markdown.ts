/**
 * 轻量 Markdown 渲染。
 *
 * ⚠ 这个模块的输出会经 v-html 插进页面，而**输入可能来自第三方**
 * （插件市场的文档由外部开发者提交）。所以它首先是一段安全代码，
 * 其次才是渲染器：
 *
 *  1. 一切文本先 escapeHtml，且**必须连引号一起转义** —— 只转 &<> 的话，
 *     被插进属性值的内容可以用一个引号闭合属性、再接上 onmouseover=，
 *     这是最经典的属性注入。
 *  2. 链接地址必须过 safeUrl：javascript: / data: 这类伪协议点一下就执行。
 *
 * 不引 markdown 库是因为绝大多数库默认允许原始 HTML 直通，
 * 要安全还得再配一个 DOMPurify；而这里只需要一个受限子集。
 */

/** 转义为 HTML 文本。引号必须一起转 —— 结果可能被放进属性值。 */
export function escapeHtml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

/**
 * 过滤链接地址。
 *
 * 只放行 http/https/mailto、页内锚点和相对路径。其余一律降级为 '#'——
 * javascript:、data:text/html、vbscript: 都是点一下就执行代码的。
 *
 * 先剔除所有空白与控制字符：`java\tscript:` 这种写法能骗过简单的前缀
 * 匹配，浏览器却照样识别成伪协议。
 */
export function safeUrl(raw: string): string {
  // eslint-disable-next-line no-control-regex
  const u = raw.trim().replace(/[\x00-\x20\x7f]/g, '');
  if (!u) return '#';
  // 相对路径与锚点：没有协议部分，安全
  if (/^[#/.?]/.test(u)) return u;
  const m = /^([a-zA-Z][a-zA-Z0-9+.-]*):/.exec(u);
  if (!m) return u; // 无协议，当相对路径
  const scheme = m[1].toLowerCase();
  if (scheme === 'http' || scheme === 'https' || scheme === 'mailto') return u;
  return '#';
}

/**
 * 把 escapeHtml 的结果还原，好让 safeUrl 看到真实字符。
 *
 * 不还原的话 `javascript&#58;alert(1)` 会绕过协议白名单 —— safeUrl 看到的
 * 是转义后的串，匹配不到冒号就当相对路径放行了，而浏览器解析 href 时
 * 会把实体还原回去。
 */
function unescapeForUrl(s: string): string {
  let cur = s;
  // 循环到稳定：&amp;amp;#58; 这类多层编码要全部剥掉才看得见真实字符。
  // 上限 5 次，防止构造出的输入把这里变成死循环。
  for (let i = 0; i < 5; i++) {
    const next = decodeOnce(cur);
    if (next === cur) break;
    cur = next;
  }
  return cur;
}

function decodeOnce(s: string): string {
  return (
    s
      // &amp; 必须**先**解。放在最后解的话，&amp;#58; 这一层剥完时
      // 数字实体的替换已经跑过了，冒号就永远还原不出来。
      .replace(/&amp;/g, '&')
      .replace(/&#39;/g, "'")
      .replace(/&quot;/g, '"')
      .replace(/&gt;/g, '>')
      .replace(/&lt;/g, '<')
      .replace(/&#(\d+);/g, (_m, d: string) => String.fromCharCode(Number(d)))
      .replace(/&#x([0-9a-fA-F]+);/g, (_m, h: string) =>
        String.fromCharCode(parseInt(h, 16))
      )
  );
}

/** 行内元素：代码、粗体、斜体、链接。 */
export function renderInline(s: string): string {
  // 先整体转义，之后所有替换的「内容」部分都已经是安全文本
  let out = escapeHtml(s);
  out = out.replace(/`([^`]+)`/g, '<code>$1</code>');
  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  out = out.replace(/(^|[^*])\*([^*]+)\*/g, '$1<em>$2</em>');
  // 链接：地址已被 escapeHtml 处理过引号，这里再过一遍协议白名单。
  // 两道都要有 —— 转义挡属性注入，白名单挡伪协议，谁也替代不了谁。
  out = out.replace(
    /\[([^\]]*)\]\(([^)\s]*)\)/g,
    (_all, text: string, href: string) =>
      `<a href="${escapeHtml(safeUrl(unescapeForUrl(href)))}" target="_blank" rel="noopener noreferrer">${text}</a>`
  );
  return out;
}

/** 渲染一段 Markdown。支持标题、列表、表格、代码块、引用、分隔线。 */
export function renderMarkdown(md: string): string {
  if (!md) return '';
  const lines = md.split('\n');
  const out: string[] = [];
  let inCode = false;
  let inTable = false;
  let inList = false;

  const closeList = () => {
    if (inList) {
      out.push('</ul>');
      inList = false;
    }
  };
  const closeTable = () => {
    if (inTable) {
      out.push('</tbody></table>');
      inTable = false;
    }
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];

    if (line.startsWith('```')) {
      closeList();
      closeTable();
      out.push(inCode ? '</code></pre>' : '<pre><code>');
      inCode = !inCode;
      continue;
    }
    if (inCode) {
      out.push(escapeHtml(line));
      continue;
    }

    // 表格：| a | b |  紧跟 |---|---|
    if (line.trim().startsWith('|') && /\|/.test(line)) {
      const cells = line
        .split('|')
        .slice(1, -1)
        .map((c) => c.trim());
      const next = lines[i + 1] || '';
      if (!inTable && /^\s*\|[\s:|-]+\|/.test(next)) {
        closeList();
        out.push(
          '<table><thead><tr>' +
            cells.map((c) => `<th>${renderInline(c)}</th>`).join('') +
            '</tr></thead><tbody>'
        );
        inTable = true;
        i++; // 跳过分隔行
        continue;
      }
      if (inTable) {
        out.push(
          '<tr>' +
            cells.map((c) => `<td>${renderInline(c)}</td>`).join('') +
            '</tr>'
        );
        continue;
      }
    } else {
      closeTable();
    }

    const h = /^(#{1,6})\s+(.*)$/.exec(line);
    if (h) {
      closeList();
      out.push(`<h${h[1].length}>${renderInline(h[2])}</h${h[1].length}>`);
      continue;
    }
    if (/^[-*]\s+/.test(line)) {
      if (!inList) {
        out.push('<ul>');
        inList = true;
      }
      out.push(`<li>${renderInline(line.replace(/^[-*]\s+/, ''))}</li>`);
      continue;
    }
    closeList();
    if (/^\s*>/.test(line)) {
      out.push(
        `<blockquote>${renderInline(line.replace(/^\s*>\s?/, ''))}</blockquote>`
      );
      continue;
    }
    if (/^\s*(---+|\*\*\*+)\s*$/.test(line)) {
      out.push('<hr />');
      continue;
    }
    if (line.trim() === '') {
      continue;
    }
    out.push(`<p>${renderInline(line)}</p>`);
  }
  closeList();
  closeTable();
  // 未闭合的代码块：不补的话后面的内容会被浏览器当成代码块的一部分吞掉
  if (inCode) out.push('</code></pre>');
  return out.join('\n');
}

import { marked } from 'marked';
import DOMPurify from 'dompurify';

/**
 * 把更新日志渲染成安全的 HTML。
 *
 * 更新说明由授权服务器的发布记录提供，可以写 Markdown，也可以直接写 HTML
 * （Markdown 本身允许内嵌 HTML，两种写法都走这一条路）。渲染结果一律过
 * DOMPurify：发布记录虽然来自我们自己的服务器，但那台服务器被打穿的话，
 * 这里就是往每个客户后台注入脚本的入口，不能省。
 */
export function renderNotes(src?: string | null): string {
  if (!src) return '';
  const html = marked.parse(src, {
    async: false,
    gfm: true,
    breaks: true
  }) as string;
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true },
    ADD_ATTR: ['target'],
    FORBID_TAGS: ['style', 'form', 'input', 'button']
  });
}

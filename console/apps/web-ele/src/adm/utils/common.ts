/**
 * 把接口返回的文件内容存到本地（数据导出用）。
 *
 * 浏览器没有直接「另存为」的接口：给内容建一个临时的 blob: 地址，
 * 用一个带 download 属性的链接点一下，过一会儿再把临时地址释放掉
 * （立刻释放的话，有的浏览器还没开始写文件就拿不到内容了）。
 */
export function download(content: BlobPart, filename: string, mime?: string) {
  const file =
    content instanceof Blob
      ? content
      : new Blob([content], { type: mime ?? 'application/octet-stream' });
  const href = URL.createObjectURL(file);
  const link = Object.assign(document.createElement('a'), {
    download: filename,
    href,
    rel: 'noopener',
  });
  link.hidden = true;
  document.body.append(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(href), 30_000);
}

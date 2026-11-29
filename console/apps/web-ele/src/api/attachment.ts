import { apiURL, requestClient } from '#/api/request';

/**
 * 工单附件。先逐个上传拿到附件 ID，建工单 / 回复时把 ID 数组的 JSON 串放进 attachments。
 * 客户端和管理端是两套路径，写法一样，用 admin 参数区分。
 * 接口文档：smart/docs/console-api-2026-12.md 第 4 节。
 */

const root = (admin: boolean) =>
  admin ? '/v1/admin/ticket-attachments' : '/v1/ticket-attachments';

export interface Attachment {
  id: number;
  /** image 可预览 / file */
  kind: 'file' | 'image' | (string & {});
  mime: string;
  name: string;
  /** 字节 */
  size: number;
  /** 老格式的附件没有 id，只有一个公开地址 */
  url?: string;
}

export interface AttachmentPolicy {
  doc_exts: string[];
  image_exts: string[];
  /** 一个工单正文或一条回复最多带几个 */
  max_count: number;
  /** 实际生效的单个文件上限（配置值再被服务器请求体上限压一道） */
  max_size_bytes: number;
  max_size_mb: number;
}

/** 接口取不到时用的保守值：和后端的出厂设置一致 */
export const DEFAULT_POLICY: AttachmentPolicy = {
  doc_exts: [
    'csv',
    'doc',
    'docx',
    'pdf',
    'ppt',
    'pptx',
    'rar',
    'txt',
    'xls',
    'xlsx',
    'zip',
  ],
  image_exts: ['gif', 'jpeg', 'jpg', 'png', 'webp'],
  max_count: 5,
  max_size_bytes: 3 * 1024 * 1024,
  max_size_mb: 3,
};

export async function getAttachmentPolicy(
  admin = false,
): Promise<AttachmentPolicy> {
  try {
    const d = await requestClient.get<Partial<AttachmentPolicy>>(
      `${root(admin)}/policy`,
      { silent: true } as any,
    );
    return { ...DEFAULT_POLICY, ...d };
  } catch {
    return DEFAULT_POLICY;
  }
}

/** 上传一个文件。失败原因由调用方显示在那个文件旁边，不弹全局提示 */
export function uploadAttachment(file: File, admin = false) {
  const form = new FormData();
  form.append('file', file);
  return requestClient.post<Attachment>(root(admin), form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    silent: true,
  } as any);
}

/**
 * 带登录态的附件地址：图片是 inline，可以直接放进 <img src>（登录态在 Cookie 里，浏览器自己带）。
 * 附件不在公开目录里，不要拼 /uploads/ 地址。
 */
export const attachmentUrl = (id: number, admin = false) =>
  `${apiURL}${root(admin)}/${id}`;

/** 现签一个 5 分钟有效的下载地址（不带登录态也能下，给「下载」用） */
export async function getAttachmentLink(id: number, admin = false) {
  const d = await requestClient.get<{ expires_at: string; url: string }>(
    `${root(admin)}/${id}/link`,
  );
  return d?.url ?? '';
}

/**
 * 工单详情里的 attachments 是「附件对象数组的 JSON 串」，没有附件是空串。
 * 老格式 [{name,url,size}] 也认：没有 id，只有公开地址。
 */
export function parseAttachments(raw?: null | string): Attachment[] {
  if (!raw) return [];
  try {
    const list = JSON.parse(raw);
    if (!Array.isArray(list)) return [];
    return list
      .filter((a) => a && typeof a === 'object' && (a.id || a.url))
      .map((a) => ({
        id: Number(a.id) || 0,
        kind: a.kind === 'image' ? 'image' : 'file',
        mime: String(a.mime ?? ''),
        name: String(a.name ?? '附件'),
        size: Number(a.size) || 0,
        ...(a.url ? { url: String(a.url) } : {}),
      }));
  } catch {
    return [];
  }
}

export function fmtFileSize(bytes: number) {
  if (!(bytes > 0)) return '';
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  if (bytes >= 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${bytes} B`;
}

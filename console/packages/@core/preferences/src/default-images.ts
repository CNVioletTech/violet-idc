/**
 * 默认 logo 和默认头像：直接写在代码里的 SVG（data: 地址），随构建打包。
 *
 * Vben 原来的默认值指向 unpkg.com 上的图片，控制台是客户自己部署的，
 * 不能在运行时向外部服务取资源。站点自己的 logo、用户自己的头像由应用覆盖。
 */
const svg = (body: string) =>
  `data:image/svg+xml,${encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">${body}</svg>`,
  )}`;

/** 默认 logo：圆角方块里一朵云 */
export const DEFAULT_LOGO = svg(
  '<rect width="64" height="64" rx="14" fill="#2f54eb"/>' +
    '<path fill="#fff" d="M22 44a9 9 0 0 1-1.3-17.9A12 12 0 0 1 44 24.5 8.8 8.8 0 0 1 43.5 44Z"/>',
);

/** 默认头像：浅灰底上的人像轮廓 */
export const DEFAULT_AVATAR = svg(
  '<rect width="64" height="64" rx="32" fill="#e6e9f0"/>' +
    '<circle cx="32" cy="25" r="11" fill="#a3abbd"/>' +
    '<path fill="#a3abbd" d="M12 54c2.5-10 10.6-15 20-15s17.5 5 20 15a30 30 0 0 1-40 0Z"/>',
);

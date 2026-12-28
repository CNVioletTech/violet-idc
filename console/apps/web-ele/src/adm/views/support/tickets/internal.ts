/**
 * 平台内部单：后台自己建、只给后台看的工单（比如客户健康度里的「回访工单」）。
 * 后端用 related_type 以 internal: 开头来标（以前建的回访单返回时也会带上这个前缀）。
 * 客户在列表、详情、搜索里都看不到这种单，也收不到里面回复的通知。
 */
export function isInternalTicket(
  ticket?: null | { related_type?: null | string },
): boolean {
  return (ticket?.related_type ?? '').startsWith('internal:');
}

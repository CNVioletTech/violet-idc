import { t } from '#/admin/kit/i18n';

/**
 * 操作日志的「请求内容」（后端 operation_records.params，一段 JSON 文字：{ body, query }，密钥已打成 ***）。
 *  - 正文不是 JSON / 表单的不记原文，只记字节数 { unparsed: true, size }：写「内容未记录（123 字节）」；
 *  - 站长清过的老数据 { cleaned: true }：写「已清理」；
 *  - 别的原样显示。
 */
export function operationParamsText(params: unknown): string {
  const raw = String(params ?? '').trim();
  if (!raw) return '-';
  let data: any;
  try {
    data = JSON.parse(raw);
  } catch {
    return raw;
  }
  if (!data || typeof data !== 'object') return raw;
  if (data.cleaned === true) return t('已清理');
  const lost = [data, data.body].find((x) => x?.unparsed === true);
  if (!lost) return raw;
  const text = t('内容未记录（{v1} 字节）', { v1: Number(lost.size) || 0 });
  const query = data.query ? JSON.stringify(data.query) : '';
  return query && query !== '{}' ? `${text} ${query}` : text;
}

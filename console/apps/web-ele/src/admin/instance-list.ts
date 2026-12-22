import { t } from '#/admin/kit/i18n';

/**
 * 后台实例列表 / 订单列表在 2.6.0.0 加的几样东西用的小工具（需求表 #10 上游到期、#11 用户 ID、按商品筛）。
 * 字段和口径照后端的接口说明（docs/delivery-frontend-api.md 第 4.9、4.10 节）：
 *  - 实例（列表和详情）多 5 个字段：upstream_expire_at 上游到期、upstream_expire_read_at 读取时间、
 *    upstream_expire_source 从哪读到的、upstream_no_expiry 上游不按到期管、upstream_first 上游先到期；
 *  - 「上游先到期」由后端算（读到过上游到期、实例没终止、本地到期比上游晚 1 分钟以上），页面只认 upstream_first，
 *    不自己拿两个时间比（列表的筛选也是后端同一个口径，自己比会出现「筛出来了却没标红」）；
 *  - 时间都是服务器时区的 "YYYY-MM-DD HH:mm:ss"，没有值是空串。
 */
export interface UpstreamExpiryRow {
  expire_at?: string;
  upstream_expire_at?: string;
  upstream_expire_read_at?: string;
  upstream_expire_source?: string;
  upstream_first?: boolean;
  upstream_no_expiry?: boolean;
}

export interface UpstreamExpiry {
  /** 上游到期时间；上游不按到期管（noExpiry）时是空串 */
  at: string;
  /** 上游先到期：要标红 */
  first: boolean;
  /** 上游明确说这台不按到期管（一次性 / 免费 / 后付费） */
  noExpiry: boolean;
  /** 最近一次读到的时间；没有是空串 */
  readAt: string;
  /** 最近一次是从哪读到的（renew_sync / pull / provision / status）；没有是空串 */
  source: string;
}

/**
 * 这台实例的上游到期信息。没有上游、或者还没读到过的返回 null：列表那一格空着，详情不显示。
 */
export function upstreamExpiry(
  row?: null | UpstreamExpiryRow,
): null | UpstreamExpiry {
  if (!row) return null;
  const at =
    typeof row.upstream_expire_at === 'string' ? row.upstream_expire_at : '';
  const noExpiry = row.upstream_no_expiry === true && !at;
  if (!at && !noExpiry) return null;
  return {
    at,
    // 上游不限期的不会先到期；没有到期时间时不认这个标记
    first: row.upstream_first === true && !!at,
    noExpiry,
    readAt:
      typeof row.upstream_expire_read_at === 'string'
        ? row.upstream_expire_read_at
        : '',
    source:
      typeof row.upstream_expire_source === 'string'
        ? row.upstream_expire_source
        : '',
  };
}

/**
 * 两个时间都是服务器同一个时区的写法，差多少和时区没关系：统一当成 UTC 来减，
 * 不走浏览器的本地时区（浏览器在有夏令时的地方时，直接 new Date 会差出一小时）。
 */
function wallClock(v?: string): number {
  const m = /^(\d{4})-(\d{2})-(\d{2})[ T](\d{2}):(\d{2})(?::(\d{2}))?/.exec(
    v ?? '',
  );
  if (!m) return Number.NaN;
  return Date.UTC(
    Number(m[1]),
    Number(m[2]) - 1,
    Number(m[3]),
    Number(m[4]),
    Number(m[5]),
    Number(m[6] ?? 0),
  );
}

/**
 * 上游比本地早到期多少，写成「10 天 2 小时」「5 小时」「30 分钟」。
 * 算不出来（缺时间、格式认不出、上游并不早）返回空串，提示里就不写这半句。
 */
export function upstreamLead(row?: null | UpstreamExpiryRow): string {
  const diff = wallClock(row?.expire_at) - wallClock(row?.upstream_expire_at);
  if (!Number.isFinite(diff) || diff <= 0) return '';
  const minutes = Math.floor(diff / 60_000);
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  if (days > 0) {
    return hours > 0
      ? t('{v1} 天 {v2} 小时', { v1: days, v2: hours })
      : t('{v1} 天', { v1: days });
  }
  if (hours > 0) return t('{v1} 小时', { v1: hours });
  return t('{v1} 分钟', { v1: Math.max(minutes, 1) });
}

/**
 * 「上游先到期」的提示：客户以为没到期，上游可能先停机。不是上游先到期的返回空串。
 * fmt 是页面显示时间用的写法（列表和详情都用 fmtTime）。
 */
export function upstreamFirstTip(
  row: null | undefined | UpstreamExpiryRow,
  fmt: (v?: string) => string,
): string {
  const up = upstreamExpiry(row);
  if (!up?.first) return '';
  const lead = upstreamLead(row);
  const head = lead
    ? t('上游 {v1} 就到期，比本地早 {v2}。', { v1: fmt(up.at), v2: lead })
    : t('上游 {v1} 就到期，比本地早。', { v1: fmt(up.at) });
  return (
    head +
    t(
      '客户以为还没到期，上游可能先停机。请到上游续费，或者核对本地的到期时间。',
    )
  );
}

/** 上游到期是从哪读到的（给「读取于 …」后面的小字用）；认不出的不写 */
export function upstreamSourceText(source?: string): string {
  switch (source) {
    case 'provision': {
      return t('开通时带回');
    }
    case 'pull': {
      return t('拉取信息 / 定时同步');
    }
    case 'renew_sync': {
      return t('续费同步前读取');
    }
    case 'status': {
      return t('查远端状态时带回');
    }
    default: {
      return '';
    }
  }
}

/** 地址参数、输入框里的 ID：只认正整数，其余（空、0、负数、小数、不是数字）一律当没有 */
export function positiveId(v: unknown): number | undefined {
  const raw = Array.isArray(v) ? v[0] : v;
  if (typeof raw === 'number') {
    return Number.isSafeInteger(raw) && raw > 0 ? raw : undefined;
  }
  if (typeof raw !== 'string' || !/^\d+$/.test(raw.trim())) return undefined;
  const n = Number(raw.trim());
  return Number.isSafeInteger(n) && n > 0 ? n : undefined;
}

/** 「用户 ID」输入框：只留数字（后端这个参数是整数，带了别的字符会报参数错误） */
export function digitsOnly(v: unknown): string {
  return String(v ?? '').replaceAll(/\D/g, '');
}

/** 「商品：xxx ×」筛选标签上的字：后端回了名字用名字，没回（商品不存在）写「商品 #id」 */
export function productFilterLabel(id: number, name?: string): string {
  return name ? t('商品：{v1}', { v1: name }) : t('商品 #{v1}', { v1: id });
}

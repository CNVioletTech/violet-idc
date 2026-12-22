/**
 * 系统配置表里有专门设置页的键（2.6.3.1 新增-4）。这几行是各自的页面写进系统配置表的，要在那一页改：
 *  - 记账本位币（currency.base）：「币种与汇率 › 更换本位币」先预检、再按汇率折算余额和待付金额；
 *    在系统配置里直接改这一行不折算，站点重启后余额、订单按新币种理解，是动钱的；
 *  - 别的几项专门页面会校验取值（后台入口码改错会把自己锁在后台外面，更新通道只有两种，返佣比例存的是小数……）。
 *
 * 后端（2.6.3.1 起）通用的系统配置增删改接口遇到这些键一律拒绝、回 10023，库里不动；这份清单和后端的一致。
 * 读不受影响，这些键照样出现在系统配置列表里。
 * 用的地方：设置总览（admin/settings-overview.ts）「去修改」指到专门页面；
 * 系统配置页（adm/views/sys/configs）这几行不给编辑 / 删除，给「去 XX 修改」的链接。
 *
 * 访问密钥上限（access_key.max_per_tenant）「访问密钥」页也能改，但后端没拦，照旧算系统配置里的一项。
 * 工单附件的两项（ticket.attachment_*）后台没有专门页面，也照旧在系统配置里。
 */
export const DEDICATED_CONFIG_PAGES = {
  'admin.entry_code': '/sys/admin-entry',
  'currency.base': '/finance/currency',
  'exchange_rate.auto_daily': '/finance/currency',
  'referral.enabled': '/analytics/referral',
  'referral.rate': '/analytics/referral',
  'referral.settle_delay_days': '/analytics/referral',
  'update.channel': '/sys/update',
} as const;

export type DedicatedConfigKey = keyof typeof DEDICATED_CONFIG_PAGES;

/**
 * 这一项去哪一页改（页面地址）；不是有专门页面的键就是 undefined。
 * 只认清单自己的键：键名碰巧是 constructor 这类对象自带的名字时不算。
 */
export function dedicatedConfigPage(key: unknown): string | undefined {
  const k = String(key ?? '').trim();
  return Object.hasOwn(DEDICATED_CONFIG_PAGES, k)
    ? DEDICATED_CONFIG_PAGES[k as DedicatedConfigKey]
    : undefined;
}

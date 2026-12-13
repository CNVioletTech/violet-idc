/**
 * 客户控制台「总览」页（views/overview/index.vue）的英文词条。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差，带 {占位符} 的整句也是）；
 * 中文下不查词表，按原文显示。由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 菜单项标题、产品线名称这类外壳也用的词条（充值、续费管理、账单管理、实名认证、其他、云服务器……）在 en-shell.ts 里，这里不重复。
 *
 * 量词（台 / 个 / 张）英文里不说：带 {unit} 的句子英文不用这个占位符。
 */
const en: Record<string, string> = {
  // ---- 欢迎横幅 ----
  夜深了: 'Good evening',
  上午好: 'Good morning',
  下午好: 'Good afternoon',
  晚上好: 'Good evening',
  '{hello}，{name}': '{hello}, {name}',
  '正在读取你的服务…': 'Loading your services…',
  '有 {n} 项服务即将到期，其中 {m} 项没开自动续费。':
    '{n} service(s) expiring soon, {m} without auto-renew.',
  '有 {n} 项服务即将到期，都已开启自动续费。':
    '{n} service(s) expiring soon, all set to auto-renew.',
  '{n} 项服务运行中，{m} 项正在开通。':
    '{n} service(s) running, {m} being provisioned.',
  '{n} 项服务运行中，近期没有到期的。':
    '{n} service(s) running, none expiring soon.',
  '{n} 项服务正在开通，一般几分钟内开好。':
    '{n} service(s) being provisioned, usually ready in minutes.',
  '还没有已购的服务，先去选一款产品。':
    'No services yet. Pick a product to get started.',
  提交工单: 'New ticket',
  申请发票: 'Request invoice',

  // ---- 四个待办数字 ----
  待支付账单: 'Unpaid bills',
  '待支付账单，共 ¥{amount}': 'Unpaid bills, ¥{amount}',
  去支付: 'Pay',
  即将到期: 'Expiring soon',
  去续费: 'Renew',
  待处理工单: 'Open tickets',
  查看: 'View',
  可用余额: 'Balance',
  '可用余额，低于 ¥{amount} 时提醒': 'Balance, alert below ¥{amount}',
  修改: 'Edit',
  设置预警: 'Set alert',

  // ---- 新客户的几步 ----
  一步开始使用: 'Get started in 1 step',
  两步开始使用: 'Get started in 2 steps',
  三步开始使用: 'Get started in 3 steps',
  去认证: 'Verify',
  购买和开票都需要先完成实名: 'Required before buying or invoicing',
  去充值: 'Top up',
  余额可用于下单和自动续费: 'Balance pays for orders and auto-renewals',
  账户充值: 'Top up balance',
  去选购: 'Shop',
  '选一款产品，付款后几分钟内开通':
    'Pick a product, ready minutes after payment',
  选购第一款产品: 'Buy your first product',
  已完成: 'Done',
  未完成: 'To do',

  // ---- 未来 30 天到期 ----
  '未来 30 天到期': 'Expiring in 30 days',
  今天: 'Today',
  '{n} 天后': 'In {n} days',
  '{name}，{n} 天后': '{name}, in {n} days',
  '7 天内到期，未开自动续费': 'Due in 7 days, auto-renew off',
  '已开自动续费，到期前从余额扣款': 'Auto-renew on, paid from balance',
  其余: 'Others',
  '未来 30 天没有到期的服务，可以放心。':
    'Nothing expires in the next 30 days.',

  // ---- 我的产品 / 热门产品 ----
  我的产品: 'My products',
  热门产品: 'Popular products',
  全部产品: 'All products',
  ' 起': ' up',
  热门: 'Hot',
  '还没有上架的商品，请联系客服。':
    'No products on sale yet. Please contact support.',
  '共 {n} {unit}': '{n} in total',
  '还没有{name}': 'No {name} yet',
  '{n} {unit}服务中': '{n} active',
  '{n} {unit}开通中': '{n} provisioning',
  '{n} {unit}已暂停': '{n} suspended',
  '{n} {unit}已过期': '{n} expired',
  '，': ', ',
  '进入{name}': 'Open',
  去了解: 'Learn more',
  选购更多: 'Buy more',
  看看还有哪些产品: 'See what else is available',
  // 计费周期（价格后面的「/月」）
  年: 'yr',
  小时: 'hr',
  月: 'mo',
  季: 'qtr',
  半年: '6 mo',

  // ---- 本月费用 ----
  本月费用: 'This month',
  '本月 1 日至今的付款与扣费，不含退款':
    'Payments and charges this month, excluding refunds',
  '本月账单（按商品）': 'Bills this month (by product)',
  本月还没有账单: 'No bills this month',

  // ---- 底部三张卡 ----
  最近操作: 'Recent activity',
  全部: 'All',
  '{action}失败': '{action} failed',
  最近开通: 'Recently added',
  '开通中 · ': 'Provisioning · ',
  '还没有服务。': 'No services yet. ',
  公告: 'Announcements',
  '暂时没有公告。': 'No announcements.',
  账号安全: 'Account security',
  去设置: 'Set up',
  '实名认证：{status}': 'Identity: {status}',
  未实名: 'Not verified',
  已实名: 'Verified',
  实名审核中: 'Under review',
  实名未通过: 'Rejected',
  登录密码: 'Password',
  绑定手机: 'Phone linked',
  绑定邮箱: 'Email linked',
};

export default en;

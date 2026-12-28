/**
 * 客户控制台外壳的英文词条：窄侧栏、第二列菜单、顶栏、页签标题、全局搜索、九宫格。
 * key 是中文原文，由 console/i18n.ts 按 glob 加载（选了英文才加载）。
 *
 * 菜单项的中文在 console/lines.ts 和 router/routes/modules/console.ts 里，加了菜单项记得在这里补一条；
 * 没补的英文下按中文显示，不会出错。产品线的名字是后台配的，这里只有内置那几条的默认名。
 */
const en: Record<string, string> = {
  // ---- 产品线（内置的默认名） ----
  云服务器: 'Cloud servers',
  物理服务器: 'Dedicated servers',
  裸金属: 'Bare metal',
  'SSL 证书': 'SSL certificates',
  SSL证书: 'SSL certificates',
  其他: 'Other',
  域名: 'Domains',
  企业邮箱: 'Business email',
  邮箱: 'Email',

  // ---- 各个中心 ----
  费用中心: 'Billing',
  支持与服务: 'Support',
  账号中心: 'Account',
  费用: 'Billing',
  工单: 'Tickets',
  账号: 'Account',

  // ---- 第二列菜单：产品线 ----
  总览: 'Overview',
  实例: 'Instances',
  我的证书: 'My certificates',
  操作记录: 'Activity log',
  实例详情: 'Instance details',
  域名列表: 'Domains',
  注册域名: 'Register domain',
  域名转入: 'Transfer in',
  信息模板: 'Contact templates',
  域名详情: 'Domain details',
  邮箱列表: 'Mailboxes',
  购买邮箱: 'Buy mailbox',
  邮箱详情: 'Mailbox details',

  // ---- 第二列菜单：费用中心 ----
  费用总览: 'Billing overview',
  订单管理: 'Orders',
  续费管理: 'Renewals',
  充值: 'Top up',
  收支明细: 'Transactions',
  账单管理: 'Bills',
  发票管理: 'Invoices',
  优惠券: 'Coupons',
  用量记录: 'Usage',
  资源洞察: 'Insights',
  推广返佣: 'Referrals',
  代理商中心: 'Reseller center',
  账单打印: 'Print bill',

  // ---- 第二列菜单：支持与服务 ----
  我的工单: 'My tickets',
  站内信: 'Messages',
  服务公告: 'Announcements',
  帮助文档: 'Help docs',
  服务状态: 'Service status',
  工单详情: 'Ticket details',

  // ---- 第二列菜单：账号中心 ----
  基本信息: 'Profile',
  实名认证: 'Identity verification',
  安全设置: 'Security',
  消息接收设置: 'Notifications',
  子账号与权限: 'Members & access',
  访问密钥: 'Access keys',
  实例过户: 'Instance transfers',
  我的合同: 'Contracts',
  备案申请: 'ICP filing',

  // ---- 不在菜单里的页面（页签标题、浏览器标题） ----
  选购产品: 'Buy products',
  配置商品: 'Configure',
  购物车: 'Cart',
  支付订单: 'Pay order',
  开通结果: 'Order result',

  // ---- 顶栏 ----
  控制台: 'Console',
  个人中心: 'Profile',
  全部: 'All',

  // ---- 全局搜索 ----
  服务: 'Services',
  搜索: 'Search',
  全局搜索: 'Global search',
  关闭: 'Close',
  选择: 'Select',
  打开: 'Open',
  '搜索实例名、IP、域名、订单号': 'Search instances, IPs, domains, orders',
  '实例：名称、编号、IP': 'Instances: name, ID or IP',
  '域名：域名的一部分即可': 'Domains: any part of the name',
  '企业邮箱：绑定的域名': 'Business email: the bound domain',
  '订单和账单：单号': 'Orders and bills: number',
  '工单：标题、工单号': 'Tickets: subject or number',
  '服务：续费、充值、工单……': 'Services: renew, top up, tickets…',
  全部产品与服务: 'All products and services',
  '正在搜索…': 'Searching…',
  '搜索没有成功，请稍后再试': 'Search failed. Please try again later.',
  '没有找到「{v1}」。换个词试试，比如实例名的一部分。':
    'Nothing found for "{v1}". Try another word, such as part of an instance name.',

  // ---- 九宫格（全部产品与服务） ----
  搜索服务: 'Search services',
  '搜索服务，如 续费、充值、工单':
    'Search services, e.g. renew, top up, tickets',
  控制台总览: 'Console overview',
  最近访问: 'Recent',
  我的收藏: 'Favorites',
  '点服务右边的星标收藏，会固定在这里。': 'Star a service to pin it here.',
  收藏: 'Add to favorites',
  取消收藏: 'Remove from favorites',
  '没有找到「{v1}」。换个词，或者提交工单问我们。':
    'Nothing found for "{v1}". Try another word, or open a ticket to ask us.',
  '共 {n} 项服务': '{n} services',
  '找不到服务？提交工单': "Can't find it? Open a ticket",

  // ---- 同一个浏览器换了账号、管理员代登录（console/actor.ts、layouts/widgets/actor-bar.vue） ----
  账号已切换: 'Account switched',
  '这个浏览器已经换成另一个账号登录，页面已按现在登录的账号「{name}」重新打开。之前那个页面上还没提交的内容没有保存。':
    'This browser is now signed in to a different account, so the page was reopened as "{name}". Anything you had not submitted on the previous page was not saved.',
  代登录: 'Signed in by admin',
  '正在以客户「{name}」的身份操作，在这里做的操作都记在这位客户名下。':
    'You are acting as customer "{name}". Everything you do here is recorded under this customer.',
};

export default en;

/**
 * 窄侧栏上的英文短名：那一栏只有 72px 宽、11px 的字，放不下全称。
 * key 是窄侧栏上的中文短名（产品线的名称，各个中心的 short）。
 */
export const enRail: Record<string, string> = {
  云服务器: 'Servers',
  物理服务器: 'Dedicated',
  裸金属: 'Bare metal',
  'SSL 证书': 'SSL',
  SSL证书: 'SSL',
  其他: 'Other',
  域名: 'Domains',
  邮箱: 'Email',
  企业邮箱: 'Email',
  费用: 'Billing',
  工单: 'Support',
  账号: 'Account',
  总览: 'Overview',
};

/**
 * 「登录注册设置」（adm/views/sys/auth-settings）和官网管理「内容管理 · 站点信息」（adm/views/site/content）
 * 两页的英文词条（2026-12 后台换样子第 4 批补的；原来这两页英文下大半是中文）。
 *
 * 两页里的字段名、字段说明是后端配置项（site_configs）带的中文名：页面拿它当词条的键去查，
 * 这里列的是出厂自带的那些配置项；管理员自己加的配置项、或者后端以后改了名字的，查不到就照原文显示。
 * 两页是两个版本都有的功能：这个文件开源社区版导出时要留着（别登记进 edition-strip.ts 的 COMMERCIAL_EXPORT_EXCLUDE）。
 * 词表按 glob 加载（admin/kit/i18n.ts），和别的词表合成一份用。用词等最后词表统一审。
 */
export default {
  // ---- 登录注册设置：分组名 ----
  登录方式: 'Sign-in methods',
  注册: 'Sign-up',
  人机验证: 'Human verification',
  '邮件 / 短信验证码': 'Email / SMS codes',

  // ---- 登录注册设置：字段名和说明（后端配置项的名字） ----
  账号密码登录: 'Password sign-in',
  关闭后只能用验证码或第三方登录:
    'When off, users can only sign in with a code or a third-party account',
  邮箱验证码登录: 'Email code sign-in',
  需启用邮件通知插件: 'Requires an email notification plugin',
  手机验证码登录: 'SMS code sign-in',
  需启用短信通知插件: 'Requires an SMS notification plugin',
  '验证码登录时，未注册的手机号 / 邮箱自动注册':
    'Auto sign-up for unregistered phone numbers / emails on code sign-in',
  '需同时开放注册。注册强制绑定为「邮箱和手机号都要」时不生效；强制绑定邮箱时只对邮箱生效，强制绑定手机号时只对手机号生效。开启后发送验证码前一律需要人机验证':
    'Sign-up must be open as well. Has no effect when sign-up requires both email and phone; with email required it only applies to email, with phone required only to phone. When on, human verification is always required before sending a code',
  开放注册: 'Open sign-up',
  注册强制绑定: 'Required at sign-up',
  'none 不强制；email 必须邮箱；phone 必须手机号；either 二选一；both 两者都要':
    'none: nothing required; email: email required; phone: phone required; either: one of the two; both: both required',
  '注册/登录需勾选协议': 'Agreement checkbox at sign-up / sign-in',
  '协议文章在「网站公告」里新建，分类选「协议条款」并发布；没有已发布的协议文章时不显示勾选框':
    'Create the agreement under Website announcements with the category "Terms" and publish it; the checkbox is hidden while no agreement is published',
  管理员自助改密码: 'Admins can change their own password',
  '关闭后管理员不能自己改密码，只能由超管在「管理员管理」里重置。还在用部署时初始密码的账号不受这条限制，否则首次部署会被锁死':
    'When off, admins cannot change their own password; only a super admin can reset it under Admins. Accounts still on the initial deployment password are exempt, otherwise a first deployment would be locked out',
  验证码插件: 'Captcha plugin',
  '留空自动选择第一个已启用的验证码插件，都未启用时用内置图形验证码':
    'Leave empty to use the first enabled captcha plugin, or the built-in image captcha when none is enabled',
  登录需要验证码: 'Captcha at sign-in',
  注册需要验证码: 'Captcha at sign-up',
  '第三方商店模板若未适配验证码，打开后其注册页会失效':
    'If a third-party store template does not support the captcha, its sign-up page stops working once this is on',
  发送验证码前需要人机验证: 'Human verification before sending a code',
  '防止邮件/短信被脚本刷爆。开启「验证码登录时自动注册」后强制开启':
    'Stops scripts from flooding email / SMS. Forced on when auto sign-up on code sign-in is enabled',
  管理员登录需要验证码: 'Captcha at admin sign-in',
  '验证码有效期（分钟）': 'Code validity (minutes)',
  '重发间隔（秒）': 'Resend interval (seconds)',
  '同一邮箱/手机号两次发送的最小间隔':
    'Minimum interval between two sends to the same email / phone',
  每日发送上限: 'Daily send limit',
  '同一邮箱/手机号每天最多收几条':
    'Maximum codes per day for the same email / phone',
  验证码位数: 'Code length',

  // ---- 登录注册设置：页面自己的文字 ----
  '已开启「验证码登录时自动注册」，发送验证码前强制人机验证，这里不能关闭':
    'Auto sign-up on code sign-in is on, so human verification before sending a code is forced and cannot be turned off here',
  不强制: 'Not required',
  必须绑定邮箱: 'Email required',
  必须绑定手机号: 'Phone required',
  '邮箱 / 手机号至少一个': 'Email or phone (at least one)',
  邮箱和手机号都要: 'Both email and phone',
  '自动（第一个已启用的验证码插件，否则内置图形验证码）':
    'Automatic (first enabled captcha plugin, otherwise the built-in image captcha)',
  '（未启用）': ' (disabled)',
  '（未配置）': '(not configured)',
  第三方小组件: 'Third-party widget',
  内置出题: 'Built-in challenge',
  账号密码: 'Password',
  邮箱验证码: 'Email code',
  手机验证码: 'SMS code',
  手机号: 'Phone',
  邮箱: 'Email',
  '没有任何可用的登录方式！': 'No sign-in method is available!',
  验证码登录自动注册: 'Auto sign-up on code sign-in',
  '已开启但不生效：需开放注册、开启对应的验证码登录与通知插件，且「注册强制绑定」能被该渠道满足':
    'On but not in effect: sign-up must be open, the matching code sign-in and notification plugin enabled, and the sign-up requirement must be satisfiable through that channel',
  未开启: 'Off',
  '邮件 / 短信渠道': 'Email / SMS channels',
  邮件已启用: 'Email enabled',
  邮件未启用: 'Email disabled',
  短信已启用: 'SMS enabled',
  短信未启用: 'SMS disabled',
  '验证码题型、位数、尺寸在「插件管理 → 人机验证」里配置；邮件 / 短信验证码文案在「通知模板」的「验证码」事件下维护；用户协议 / 隐私政策在「网站公告」里新建，分类选「协议条款」并发布。':
    'Captcha type, length and size are configured under Plugins → Human verification; the email / SMS code wording is maintained under the "Verification code" event in the notification templates; create the user agreement / privacy policy under Website announcements with the category "Terms" and publish it.',
  换一道题: 'New challenge',
  试一试判题: 'Try verifying',
  '关闭后，没有绑定手机号或邮箱的用户将无法登录':
    'When off, users without a phone number or email bound cannot sign in',
  '有 {v1} 个用户没有绑定手机号或邮箱，关闭后将无法登录':
    '{v1} users have no phone number or email bound and will not be able to sign in once this is off',
  '所有用户都绑定了手机号或邮箱，关闭后可用验证码登录':
    'All users have a phone number or email bound and can sign in with a code once this is off',
  '（另有 {v1} 个只绑定了第三方登录的用户不受影响，仍可用第三方登录）':
    ' ({v1} more users with only a third-party account bound are not affected and can still sign in that way)',
  '已保存，立即生效': 'Saved and in effect',
  判题通过: 'Verification passed',
  判题未通过: 'Verification failed',

  // ---- 内容管理 · 站点信息：字段名（后端配置项的名字） ----
  '站点 Logo': 'Site logo',
  '上传 Logo（建议透明底 PNG/SVG，高度 ≥ 60px）':
    'Upload a logo (transparent PNG / SVG recommended, at least 60px high)',
  '或直接填站内路径，如 /uploads/2026/08/x.png':
    'Or enter a site path, e.g. /uploads/2026/08/x.png',
  'Logo 已包含站名（隐藏文字）': 'Logo already includes the site name (hide text)',
  品牌主色: 'Brand colour',
  浏览器图标: 'Favicon',
  公司简称: 'Company short name',
  公司官网: 'Company website',
  统一社会信用代码: 'Unified social credit code',
  成立年份: 'Founded in',
  公司简介: 'Company intro',
  '客服 QQ': 'Support QQ',
  服务时间: 'Service hours',
  公司地址: 'Company address',
  版权信息: 'Copyright',
  'ICP 备案号': 'ICP filing number',
  公安备案号: 'Public security filing number',
  '页脚链接（JSON）': 'Footer links (JSON)',
  'SEO 关键词': 'SEO keywords',
  '强制实名（全站默认，可在可用区覆盖）':
    'Identity verification required (site default, can be overridden per zone)',
  '需要备案（全站默认，可在可用区覆盖）':
    'ICP filing required (site default, can be overridden per zone)',
  'IP 白名单（全站默认，可在可用区覆盖）':
    'IP allowlist (site default, can be overridden per zone)',
  用户端登录后首页: 'Client home page after sign-in',
  '默认语言（zh_CN / en）': 'Default language (zh_CN / en)',
  登录页背景图: 'Sign-in page background',
  登录页卖点: 'Sign-in page selling points',
  登录页公告: 'Sign-in page notice',
  '控制台页脚链接（JSON）': 'Console footer links (JSON)',
  '客服入口（电话 / QQ / 链接）': 'Support entry (phone / QQ / link)',
  '安全组 / 防火墙配置教程链接': 'Security group / firewall guide link',
} as Record<string, string>;

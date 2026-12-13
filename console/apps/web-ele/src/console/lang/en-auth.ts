/**
 * 客户登录 / 注册 / 找回密码页（views/_core/authentication）、登录页外壳（layouts/auth.vue）、
 * 人机验证框（parts/captcha-box.vue）的英文词条，另有「以客户身份登录」的落地页和
 * 微信授权失效那一句（console/pay-client.ts 的 oauthFailText）。
 *
 * key 是中文原文；由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 别的词表里已有的（验证码、发送验证码、{n} 秒后重发、人机验证、手机号、密码、用户名……）不重复。
 * 用词：登录 = Log in（和访客页、选购页的按钮一致），注册 = Sign up，验证码 = verification code / code，
 * 人机验证 = Captcha。
 * 后端回的提示（验证码不对、账号或密码错误、发送太频繁……）由后端按请求头的语言给，不在这里。
 * 站长在后台配的登录提示、标语、卖点、协议标题不翻。
 */
const en: Record<string, string> = {
  // ---- 登录页外壳 ----
  '欢迎使用{name}': 'Welcome to {name}',

  // ---- 登录 ----
  '登录{name}': 'Log in to {name}',
  '登录后管理你的云服务器、订单和账单':
    'Manage your servers, orders and bills after logging in',
  密码登录: 'Password',
  验证码登录: 'Verification code',
  '这个站点暂时没有开放登录方式，请联系客服。':
    'No sign-in method is available on this site yet. Please contact support.',
  '用户名 / 手机号 / 邮箱': 'Username / phone / email',
  '正在登录…': 'Logging in…',
  忘记密码: 'Forgot password?',
  注册账号: 'Sign up',
  请输入账号: 'Enter your account',
  请输入密码: 'Enter your password',

  // ---- 收验证码的地方（parts/target-text.ts） ----
  手机号或邮箱: 'Phone number or email',
  请输入手机号或邮箱: 'Enter your phone number or email',
  请输入邮箱: 'Enter your email',
  请输入手机号: 'Enter your phone number',
  手机号或邮箱格式不对: 'Invalid phone number or email',
  请输入账号绑定的手机号或邮箱:
    'Enter the phone number or email linked to your account',
  请输入账号绑定的邮箱: 'Enter the email linked to your account',
  请输入账号绑定的手机号: 'Enter the phone number linked to your account',
  '用账号绑定的手机号或邮箱收验证码，然后设置新密码':
    'Get a code on the phone number or email linked to your account, then set a new password',
  '用账号绑定的邮箱收验证码，然后设置新密码':
    'Get a code on the email linked to your account, then set a new password',
  '用账号绑定的手机号收验证码，然后设置新密码':
    'Get a code on the phone number linked to your account, then set a new password',

  // ---- 注册 ----
  注册后直接进入控制台: 'You go straight to the console after signing up',
  '推广码 {code} 已自动填入': 'Referral code {code} has been applied',
  '这个站点没有开放自助注册，请联系客服开通账号。':
    'Self sign-up is not available on this site. Please contact support to get an account.',
  再输一次密码: 'Confirm password',
  '至少 8 位，同时有字母和数字':
    'At least 8 characters, with letters and numbers',
  '短信验证码已发送，注册时不用再做人机验证；再发验证码时才需要。':
    'The SMS code has been sent. No captcha is needed to sign up; it is only needed to send another code.',
  邮箱验证码: 'Email code',
  短信验证码: 'SMS code',
  我已阅读并同意: 'I have read and agree to ',
  '《{title}》': '“{title}” ',
  用户协议: 'the Terms of Service',
  '正在注册…': 'Signing up…',
  '已有账号，去登录': 'Already have an account? Log in',
  '用户名要 3 到 64 位': 'The username needs 3 to 64 characters',
  '密码至少 8 位': 'The password needs at least 8 characters',
  密码要同时有字母和数字: 'The password needs both letters and numbers',
  请输入邮箱验证码: 'Enter the email code',
  请输入短信验证码: 'Enter the SMS code',
  邮箱和手机号至少填一个: 'Enter an email or a phone number',
  请先阅读并同意用户协议: 'Please read and accept the terms first',
  请先填写邮箱: 'Enter your email first',
  请先填写手机号: 'Enter your phone number first',

  // ---- 找回密码 ----
  找回密码: 'Reset password',
  '这个站点没有开通自助找回密码，请联系客服重置。':
    'Self-service password reset is not available on this site. Please contact support.',
  再输一次新密码: 'Confirm new password',
  重置密码: 'Reset password',
  '想起来了，去登录': 'Remembered it? Log in',
  '密码已重置，请用新密码登录':
    'Password reset. Please log in with the new password',

  // ---- 人机验证框（parts/captcha-box.vue） ----
  输入图中的验证码: 'Enter the characters in the image',
  '看不清，换一张': 'Hard to read? Get another image',
  验证码图片: 'Captcha image',
  重选: 'Clear',
  换一张: 'New image',
  按提示依次点击图中的目标: 'Click the targets in the image in the order given',
  '验证码加载失败，点这里重试': 'Could not load the captcha. Click to retry',
  '正在加载验证码…': 'Loading captcha…',
  人机验证已通过: 'Captcha passed',
  点这里完成人机验证: 'Click to complete the captcha',
  '人机验证没有配置，请联系客服':
    'The captcha is not set up. Please contact support',
  '人机验证没有配置完整，请联系客服':
    'The captcha is not fully set up. Please contact support',
  '验证组件加载失败，请检查网络后重试':
    'Could not load the captcha. Check your network and try again',
  验证组件加载失败: 'Could not load the captcha',
  '验证组件没有就绪，请刷新页面':
    'The captcha is not ready. Please refresh the page',
  '验证组件出错了，请重试': 'The captcha ran into a problem. Please try again',
  '验证没有通过，请重试': 'Captcha failed. Please try again',

  // ---- 「以客户身份登录」的落地页 ----
  '正在以客户身份进入控制台…': 'Entering the console as the customer…',
  '客户账号：{name}': 'Customer account: {name}',

  // ---- 微信授权失效（console/pay-client.ts 的 oauthFailText） ----
  '微信授权已失效，请重新点击支付（{said}）':
    'WeChat authorization expired. Please tap Pay again ({said})',
  '微信授权已失效，请重新点击支付':
    'WeChat authorization expired. Please tap Pay again',
  '没有付成，请重新点击支付':
    'Payment did not go through. Please tap Pay again',
};

export default en;

/**
 * 客户控制台「账号中心」（views/account 下各页）的英文词条。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差，带 {占位符} 的整句也是）；
 * 中文下不查词表，按原文显示。由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 菜单项标题（基本信息、实名认证、安全设置、访问密钥……）在 en-shell.ts，通用的按钮和表头在 en-common.ts，这里不重复。
 *
 * 定了会到处用的词：实名认证 Identity verification、子账号 Member、主账号 Owner、
 * 访问密钥 Access key、过户 Transfer、续费价 Renewal price。
 */
const en: Record<string, string> = {
  '、': ', ',

  // ---- 角色（api/account.ts 的 MEMBER_ROLE） ----
  主账号: 'Owner',
  '子账号（{role}）': 'Member ({role})',
  管理员: 'Admin',
  财务: 'Finance',
  只读: 'Read-only',
  '除提现等少数操作外都能做，包括管理子账号':
    'Everything except a few owner-only actions such as withdrawals, including managing members',
  '能充值、付款、开票，不能操作实例':
    'Top up, pay and request invoices; cannot operate instances',
  '只能看，不能改': 'View only',

  // ---- 基本信息 ----
  审核中: 'Under review',
  未通过: 'Rejected',
  名称不能为空: 'Name is required',
  邮箱格式不对: 'Invalid email address',
  手机号格式不对: 'Invalid phone number',
  手机号或座机格式不对: 'Invalid mobile or landline number',
  资料已保存: 'Profile saved',
  未验证: 'Unverified',
  验证: 'Verify',
  获取验证码: 'Get code',
  短信验证码: 'SMS code',
  邮箱验证码: 'Email code',
  输入短信验证码: 'Enter SMS code',
  输入邮箱验证码: 'Enter email code',
  '输入短信验证码（选填）': 'Enter SMS code (optional)',
  '座机收不到短信通知。': 'Landlines cannot receive SMS notifications.',
  '未验证的联系手机不会收到通知，通知会发到登录手机。':
    'Unverified contact phones do not receive notifications; notifications go to your sign-in phone.',
  '未验证的联系邮箱不会收到通知，通知会发到登录邮箱。':
    'Unverified contact emails do not receive notifications; notifications go to your sign-in email.',
  '到期提醒、欠费通知的短信发到这里；也可填座机。':
    'Expiry and overdue text messages are sent here; a landline number is also accepted.',
  '无需验证，可以直接保存': 'No verification needed; you can save directly',
  '{msg}，可以直接保存（保存后会标为未验证）':
    '{msg}. You can save directly (it will be marked as unverified).',
  '该验证渠道暂未启用，可以直接保存（保存后会标为未验证）':
    'This verification channel is not enabled yet. You can save directly (it will be marked as unverified).',
  '该验证渠道暂未启用，可以直接保存（保存后会标为未验证）。':
    'This verification channel is not enabled yet. You can save directly (it will be marked as unverified).',
  请先获取并填写邮箱验证码: 'Get and enter the email verification code first',
  请先获取并填写短信验证码: 'Get and enter the SMS verification code first',
  验证码错误或已过期: 'Verification code is invalid or expired',
  '不验证也能提交，但短信通知不会发到这个号。':
    'You can submit without verifying, but SMS notifications will not be sent to this number.',
  '这个手机号无需验证，可以直接提交':
    'This phone number does not need verification; you can submit directly',
  '{msg}，可以直接提交审核，但短信通知不会发到这个号':
    '{msg}. You can submit for review directly, but SMS notifications will not be sent to this number',
  '短信验证暂未启用，可以直接提交审核，但短信通知不会发到这个号':
    'SMS verification is not enabled yet. You can submit for review directly, but SMS notifications will not be sent to this number',
  '账号 {name}，ID {id}，{role}': 'Account {name}, ID {id}, {role}',
  去实名: 'Verify',
  联系资料: 'Contact details',
  '显示在订单、账单和发票抬头的默认值里。':
    'Shown on orders and bills, and used as the default invoice title.',
  联系人: 'Contact name',
  联系手机: 'Contact phone',
  '到期提醒、欠费通知的短信发到这里。':
    'Expiry and overdue text messages are sent here.',
  联系邮箱: 'Contact email',
  '账单、工单回复的邮件发到这里。':
    'Bills and ticket replies are emailed here.',
  '登录用的手机和邮箱在「安全设置」里改':
    'Change your sign-in phone and email in Security',
  '你的角色不能修改资料，请联系主账号。':
    'Your role cannot edit the profile. Please contact the owner.',

  // ---- 安全设置 ----
  请输入当前密码: 'Enter your current password',
  '新密码至少 8 位': 'The new password needs at least 8 characters',
  新密码要同时有字母和数字: 'The new password needs both letters and numbers',
  新密码不能和当前密码一样: 'The new password must differ from the current one',
  两次输入的新密码不一致: 'The two new passwords do not match',
  '密码已修改，请用新密码重新登录':
    'Password changed. Please sign in again with the new password.',
  '密码 + 两步验证': 'Password + 2-step verification',
  第三方登录: 'Third-party sign-in',
  平台代登录: 'Signed in by the platform',
  验证码: 'Verification code',
  注册: 'Sign up',
  账号保护: 'Account protection',
  登录密码: 'Password',
  '定期更换，不要和别的网站用同一个。':
    'Change it regularly and do not reuse one from another site.',
  已设置: 'Set',
  未设置: 'Not set',
  设置: 'Set',
  登录手机: 'Sign-in phone',
  登录邮箱: 'Sign-in email',
  '用于验证码登录和找回密码。': 'Used for code sign-in and password recovery.',
  未绑定: 'Not linked',
  更换: 'Change',
  绑定: 'Link',
  最近登录: 'Recent sign-ins',
  结果: 'Result',
  方式: 'Method',
  设备: 'Device',
  失败: 'Failed',
  '还没有登录记录。': 'No sign-ins yet.',
  '只显示最近 20 次。看到不是你本人的登录，请马上修改密码。':
    'Only the latest 20 are shown. If you see a sign-in that was not you, change your password right away.',
  修改登录密码: 'Change password',
  当前密码: 'Current password',
  新密码: 'New password',
  再输一次: 'Confirm password',
  修改密码: 'Change password',
  '至少 8 位，同时有字母和数字。':
    'At least 8 characters, with both letters and numbers.',
  '至少 8 位，同时有字母和数字':
    'At least 8 characters, with letters and numbers',

  // ---- 绑定登录手机 / 邮箱、首次设密码（contact-dialog.vue） ----
  设置登录密码: 'Set a password',
  绑定登录邮箱: 'Link sign-in email',
  绑定登录手机号: 'Link sign-in phone',
  请输入新的邮箱: 'Enter the new email address',
  请输入新的手机号: 'Enter the new phone number',
  请先完成人机验证: 'Please complete the captcha first',
  验证码已发送: 'Code sent',
  请输入验证码: 'Enter the verification code',
  两次输入的密码不一致: 'The two passwords do not match',
  '密码至少 8 位': 'The password needs at least 8 characters',
  密码要同时有字母和数字: 'The password needs both letters and numbers',
  登录密码已设置: 'Password set',
  登录邮箱已绑定: 'Sign-in email linked',
  登录手机号已绑定: 'Sign-in phone linked',
  '验证码会发到你已经绑定的登录手机或登录邮箱。':
    'The code will be sent to your linked sign-in phone or email.',
  新的邮箱: 'New email',
  新的手机号: 'New phone number',
  人机验证: 'Captcha',
  '{n} 秒后重发': 'Resend in {n}s',
  发送验证码: 'Send code',

  // ---- 实名认证 ----
  '微信里打不开支付宝的核验页面。请点右上角「···」选择「在浏览器打开」，再来核验。':
    'WeChat cannot open the Alipay verification page. Tap "···" at the top right, choose "Open in browser", then verify there.',
  请填写证件上的姓名: 'Enter the name on your ID',
  '请填写 18 位身份证号': 'Enter the 18-digit ID number',
  请填写营业执照上的企业名称: 'Enter the company name on the business license',
  请填写统一社会信用代码: 'Enter the unified social credit code',
  请填写法定代表人姓名: 'Enter the legal representative’s name',
  请填写联系人姓名: 'Enter the contact name',
  '请填写 11 位手机号': 'Enter the 11-digit phone number',
  '已提交，等待审核': 'Submitted. Waiting for review.',
  已完成实名认证: 'Identity verified',
  '资料已提交，正在审核，一般 1 个工作日内完成。结果会通过站内消息通知你。':
    'Your details are under review, usually finished within 1 business day. You will get the result by in-app message.',
  '认证正在核验中。如果你已经在核验页面完成了操作，可以刷新结果。':
    'Verification is in progress. If you have finished on the verification page, refresh the result.',
  点这里刷新结果: 'Refresh result',
  '上次认证没有通过：{reason}。请核对信息后重新提交。':
    'The last verification failed: {reason}. Please check your details and submit again.',
  '上次认证没有通过。请核对信息后重新提交。':
    'The last verification failed. Please check your details and submit again.',
  个人实名: 'Individual verification',
  我已完成认证: 'I have finished',
  '打开手机支付宝，用「扫一扫」扫上面的二维码，按提示完成刷脸。':
    'Open Alipay on your phone, scan the QR code above and follow the steps to finish the face check.',
  '核验要在手机支付宝里做，电脑浏览器打不开核验页面。':
    'Verification must be done in the Alipay app. A desktop browser cannot open the verification page.',
  '还没有查到核验结果。在手机上刷完脸一般几秒钟就有结果，请稍等再查。':
    'No result yet. It usually arrives a few seconds after the face check. Please check again shortly.',
  用手机支付宝扫码核验: 'Scan with Alipay to verify',
  '核验完成后本页会自动更新，不用手动刷新。':
    'This page updates by itself once verification is done.',
  返回修改: 'Back to edit',
  姓名: 'Full name',
  身份证号: 'ID number',
  '只用于实名核验，页面上之后只显示打了码的号码。':
    'Used only for identity verification. Only a masked number is shown afterwards.',
  核验方式: 'Verification method',
  '去核验（收费 ¥{fee}）': 'Verify (¥{fee} fee)',
  去核验: 'Verify',
  '提交后这里会出一个二维码，用手机支付宝扫码、按提示刷脸，完成后本页自动更新。':
    'After you submit, a QR code appears here. Scan it with Alipay and finish the face check; this page then updates by itself.',
  '提交后会跳到核验页面，按提示刷脸或扫码，完成后自动回到这里。':
    'After you submit, you will go to the verification page. Follow the steps there and you will be brought back here.',
  '免费次数已用完，这次核验从余额扣费。':
    'Free attempts are used up. This verification is charged to your balance.',
  提交实名资料: 'Submit verification details',
  认证类型: 'Type',
  个人: 'Individual',
  企业: 'Company',
  企业名称: 'Company name',
  统一社会信用代码: 'Unified social credit code',
  法定代表人: 'Legal representative',
  手机号: 'Phone number',
  提交审核: 'Submit for review',
  '提交后由平台人工审核，资料只用于实名认证。':
    'Reviewed manually by the platform. Your details are used only for identity verification.',

  // ---- 子账号与权限 ----
  '登录名要 4 到 32 位，只能用字母、数字和下划线':
    'The username needs 4 to 32 characters: letters, numbers and underscores only',
  '子账号已创建，把登录名和密码告诉对方即可':
    'Member created. Give them the username and password.',
  '{name} 的角色已改为{role}': '{name} is now {role}',
  '删除子账号「{name}」？删除后这个账号不能再登录。':
    'Delete member "{name}"? They will no longer be able to sign in.',
  删除子账号: 'Delete member',
  子账号已删除: 'Member deleted',
  添加子账号: 'Add member',
  只有主账号和管理员可以管理子账号:
    'Only the owner and admins can manage members',
  '你现在的角色是{role}。': 'Your role is {role}.',
  登录名: 'Username',
  备注名: 'Display name',
  角色: 'Role',
  '{name} 的角色': 'Role of {name}',
  还没有子账号: 'No members yet',
  '给财务、运维同事各开一个账号，不用共用主账号的密码。':
    'Give finance and operations colleagues their own accounts instead of sharing the owner password.',
  '4 到 32 位，字母、数字、下划线。创建后不能改。':
    '4 to 32 characters: letters, numbers, underscores. Cannot be changed later.',
  初始密码: 'Initial password',
  '选填，如 财务小王': 'Optional, e.g. Finance - Alex',
  创建: 'Create',

  // ---- 消息接收设置、通知语言 ----
  简体中文: '简体中文',
  '通知语言已改为 {name}': 'Notification language changed to {name}',
  '{label}：已开启': '{label}: on',
  '{label}：已关闭': '{label}: off',
  '这份设置整个账号共用，你的角色只能查看，请联系主账号修改。':
    'These settings are shared by the whole account. Your role can only view them; ask the owner to change them.',
  接收方式: 'Channels',
  '平台还没有开通任何通知方式。': 'No notification channels are available yet.',
  通知哪些事情: 'What to notify',
  '没有可设置的通知项。': 'Nothing to configure.',
  通知语言: 'Notification language',
  '邮件、短信、站内信用的语言':
    'Language of emails, text messages and in-app messages',
  '整个账号共用，主账号和子账号收到的通知都按这里选的语言发。界面语言在顶栏右上角切换，和这里互不影响。':
    'Shared by the whole account: the owner and all members get notifications in this language. The interface language is switched at the top right and is independent of this setting.',
  '通知发到「基本信息」里的联系手机和联系邮箱。到期和欠费提醒建议保持开启，关掉后服务到期不会再提醒。':
    'Notifications go to the contact phone and email in Profile. Keep expiry and overdue reminders on; if you turn them off, you will not be reminded when a service expires.',

  // ---- 访问密钥 ----
  '查询商品、订单、实例和它们的状态。每把密钥都有。':
    'Query products, orders, instances and their status. Every key has this.',
  '开关机、重装系统、改密码、快照。不产生费用。':
    'Power on/off, reinstall, reset password, snapshots. No charges.',
  管理资源: 'Manage resources',
  '下单、支付、续费、升配、退订、开关自动续费。会动用账户余额。':
    'Order, pay, renew, upgrade, cancel, toggle auto-renew. Spends your balance.',
  交易权限: 'Trading',
  '来源 IP 最多 {max} 条，现在有 {n} 条':
    'At most {max} source IPs are allowed; you entered {n}',
  '「{ip}」不是 IP 或 CIDR': '"{ip}" is not an IP or CIDR',
  密钥已创建: 'Key created',
  '复制失败，请手动选中复制':
    'Copy failed. Select the text and copy it manually',
  '已复制 Secret': 'Secret copied',
  '已复制 Key ID 和 Secret': 'Key ID and Secret copied',
  '已复制 Key ID': 'Key ID copied',
  'Secret 关闭后不能再查看。还没复制的话，丢了只能重置。':
    'The Secret cannot be viewed again after closing. If you have not copied it, the only way back is a reset.',
  '还没有复制 Secret': 'Secret not copied yet',
  回去复制: 'Go back and copy',
  '已经记下了，关闭': 'I saved it, close',
  '停用后，用 {id} 的程序会立刻调用失败。之后可以再启用。':
    'Once disabled, programs using {id} fail immediately. You can enable it again later.',
  停用密钥: 'Disable key',
  已停用: 'Disabled',
  已启用: 'Enabled',
  '重置后 {id} 现在的 Secret 立即失效，正在用它的程序要换成新的才能继续调用。':
    'After a reset, the current Secret of {id} stops working at once. Programs using it must switch to the new one.',
  '重置 Secret': 'Reset Secret',
  'Secret 已重置': 'Secret reset',
  '删除后 {id} 不能恢复，用它的程序会立刻调用失败。':
    '{id} cannot be restored after deletion, and programs using it fail immediately.',
  删除密钥: 'Delete key',
  平台停用: 'Disabled by platform',
  平台恢复: 'Restored by platform',
  '备注「{text}」': 'note "{text}"',
  空: 'empty',
  '范围 {list}': 'scopes {list}',
  '来源 IP {list}': 'source IPs {list}',
  '来源 IP 不限': 'any source IP',
  '已用 {used} / {limit} 把': '{used} of {limit} used',
  签名说明: 'Signing guide',
  '数量已达上限，删掉不用的再建': 'Limit reached. Delete unused keys first.',
  创建密钥: 'Create key',
  用程序管理你的资源: 'Manage your resources with code',
  '访问密钥用来调用开放 API：查实例和订单、开关机、续费。每把密钥单独定能做什么、从哪些 IP 调用，泄露了可以单独停用或重置，不影响别的。':
    'Access keys call the open API: query instances and orders, power on/off, renew. Each key has its own scopes and source IPs, so a leaked key can be disabled or reset without affecting the others.',
  密钥: 'Keys',
  'Key ID / 备注': 'Key ID / Note',
  权限范围: 'Scopes',
  '来源 IP': 'Source IP',
  最后使用: 'Last used',
  没有备注: 'No note',
  代理商供货密钥: 'Reseller supply key',
  '等 {n} 条': '{n} in total',
  不限: 'Any',
  '平台停用，请联系客服': 'Disabled by the platform. Contact support.',
  从未使用: 'Never',
  去代理商中心管理: 'Manage in Reseller center',
  访问密钥暂时取不到: 'Access keys are unavailable right now',
  '稍后再试；一直不行请联系客服。':
    'Try again later. If it keeps failing, contact support.',
  还没有访问密钥: 'No access keys yet',
  '建一把密钥，就可以用程序查询和管理你的实例。Secret 只在创建时显示一次。':
    'Create a key to query and manage your instances with code. The Secret is shown only once, at creation.',
  操作人: 'By',
  平台: 'Platform',
  还没有操作记录: 'No activity yet',
  '创建、修改、停用、重置、删除密钥都会记在这里。':
    'Creating, editing, disabling, resetting and deleting keys are all logged here.',
  '修改 {id}': 'Edit {id}',
  创建访问密钥: 'Create access key',
  '选填，写明用途，如 对账脚本':
    'Optional. What it is for, e.g. reconciliation script',
  '你的角色不能授予这一项。': 'Your role cannot grant this scope.',
  留空表示不限: 'Leave empty for any IP',
  '一行一个 IP 或 CIDR，如 198.51.100.20 或 198.51.100.0/24，最多 {max} 条。只有从这些地址发来的请求才被接受。':
    'One IP or CIDR per line, e.g. 198.51.100.20 or 198.51.100.0/24, up to {max}. Only requests from these addresses are accepted.',
  'Secret 只显示这一次。': 'The Secret is shown only once.',
  '现在复制并保存到安全的地方；关掉这个窗口后不能再查看，丢了只能重置。':
    'Copy it now and keep it somewhere safe. It cannot be viewed after this window closes; if lost, you can only reset it.',
  '复制 Key ID 和 Secret': 'Copy Key ID and Secret',
  '已保存，关闭': 'Saved, close',
  '开放 API 的地址开头是': 'Open API URLs start with',
  '。每个请求带四个请求头：': '. Every request carries four headers:',
  '当前的 Unix 秒时间戳，和服务器相差 300 秒以内':
    'Current Unix timestamp in seconds, within 300 seconds of the server',
  '自己生成的随机串，16 到 64 字节，10 分钟内不能重复':
    'A random string you generate, 16 to 64 bytes, not reused within 10 minutes',
  '签名，算法见下': 'Signature, see the algorithm below',
  '：大写的请求方法，如 GET、POST。':
    ': the request method in upper case, e.g. GET, POST.',
  '：不含查询串的路径，如': ': the path without the query string, e.g.',
  '：原始查询串，不带问号；没有就是空串。要和实际发出的地址逐字节一致。':
    ': the raw query string without the question mark; empty if none. It must match the URL you send byte for byte.',
  '：请求体原文；GET 是空串。': ': the raw request body; empty for GET.',
  '签名不对回 401；来源 IP 不在名单里、密钥没有对应的权限范围回 403。完整的接口清单和示例见开放 API 文档。':
    'A wrong signature returns 401; a source IP outside the list or a missing scope returns 403. The full endpoint list and examples are in the open API docs.',
  提交工单向客服索取: 'Open a ticket to request them',

  // ---- 实例过户 ----
  待我接受: 'To accept',
  我发起的: 'Sent',
  转入记录: 'Received',
  待对方接受: 'Awaiting recipient',
  待接受: 'Pending',
  已过户: 'Transferred',
  被拒绝: 'Declined',
  已拒绝: 'Declined',
  已撤回: 'Withdrawn',
  超时失效: 'Expired',
  平台已取消: 'Cancelled by platform',
  '还剩 {d} 天 {h} 小时': '{d}d {h}h left',
  '还剩 {h} 小时': '{h}h left',
  '还剩 {m} 分钟': '{m}m left',
  '{price} 元/年': '¥{price}/year',
  '{price} 元/2 年': '¥{price}/2 years',
  '{price} 元/天': '¥{price}/day',
  '{price} 元/小时': '¥{price}/hour',
  '{price} 元/月': '¥{price}/month',
  '{price} 元/季': '¥{price}/quarter',
  '{price} 元/半年': '¥{price}/6 months',
  '{price} 元/3 年': '¥{price}/3 years',
  '{price} 元': '¥{price}',
  实例已不在发起方名下: 'The instance no longer belongs to the sender',
  '「{name}」已经转到你的名下': '"{name}" is now yours',
  '过户失败，请稍后再试': 'Transfer failed. Please try again later.',
  '拒绝后这次过户就结束了，「{name}」仍归对方。对方想转给你要重新发起。':
    'Declining ends this transfer and "{name}" stays with the sender. They will have to start a new one to transfer it to you.',
  拒绝过户: 'Decline transfer',
  拒绝: 'Decline',
  '撤回后「{name}」仍归你，对方不能再接受。':
    'After withdrawing, "{name}" stays yours and the recipient can no longer accept.',
  撤回过户: 'Withdraw transfer',
  撤回: 'Withdraw',
  发起: 'Start',
  '在实例列表或实例详情点「过户」，填对方的账号、手机或邮箱。':
    'Click "Transfer" in the instance list or details and enter the recipient’s account, phone or email.',
  对方确认: 'Recipient confirms',
  '对方看过续费价和到期时间后接受。72 小时内没处理自动失效，之前可以撤回。':
    'The recipient reviews the renewal price and expiry, then accepts. It expires if not handled within 72 hours; you can withdraw before that.',
  生效: 'Takes effect',
  '实例连同附加 IP、自动续费设置转到对方名下，之后的续费由对方承担。':
    'The instance, its extra IPs and auto-renew setting move to the recipient, who pays for renewals from then on.',
  '过户功能现在关着，不能发起和接受；已有的记录仍然可以查看。':
    'Transfers are turned off for now: you cannot start or accept one, but existing records can still be viewed.',
  '{from} 转给你，{time} 发起': 'From {from}, started {time}',
  对方: 'The sender',
  '「{text}」': '"{text}"',
  续费价: 'Renewal price',
  处理期限: 'Deadline',
  处理时间: 'Handled',
  接受: 'Accept',
  只有主账号和管理员子账号可以处理:
    'Only the owner and admin members can handle this',
  没有等你接受的过户: 'No transfers waiting for you',
  '别人把实例转给你时会出现在这里，同时会发站内信和邮件通知你。':
    'Instances transferred to you appear here. You will also be notified by in-app message and email.',
  转给: 'To',
  来自: 'From',
  发起时间: 'Started',
  '处理期限 / 处理时间': 'Deadline / Handled',
  '作废了 {n} 张待支付账单': '{n} unpaid bill(s) voided',
  已到期限: 'Past deadline',
  这个状态下没有记录: 'No records in this status',
  还没有发起过过户: 'No transfers sent yet',
  '要把一台实例转给别的账号，到实例列表或实例详情点「过户」。':
    'To transfer an instance to another account, click "Transfer" in the instance list or details.',
  还没有转给你的过户: 'No transfers to you yet',
  接受过户: 'Accept transfer',
  '接受后「{name}」立即转到你的名下，不能退回给对方。':
    'Once accepted, "{name}" becomes yours immediately and cannot be returned to the sender.',
  '已开启，到期前会从你的余额扣款':
    'On. Your balance will be charged before expiry.',
  '之后的续费按上面的价格从你的账户支付。':
    'Future renewals are paid from your account at the price above.',
  '接受后机器会关机重启一次，内网 IP 可能会变，通常几分钟内完成。确定现在接受吗？':
    'Once you accept, the instance will shut down and restart once and its private IP may change. This usually takes a few minutes. Accept now?',
  再想想: 'Not now',
  现在还不能接受: 'Cannot accept yet',
  '这次过户还在，等上面的问题处理好之后可以再点接受。':
    'This transfer is still open. Accept again once the issues above are resolved.',

  // =====================================================================
  // 第 3 批：我的合同、备案申请、第三方授权确认页
  // =====================================================================
  // ---- 我的合同 ----
  合同编号: 'Contract no.',
  生成时间: 'Created',
  待签署: 'To sign',
  已签署: 'Signed',
  查看并签署: 'View & sign',
  同意并签署: 'Agree and sign',
  合同已签署: 'Contract signed',
  '已于 {time} 签署（IP {ip}）': 'Signed on {time} (IP {ip})',
  还没有合同: 'No contracts yet',
  '订单付款成功后会自动生成合同。':
    'A contract is generated automatically once an order is paid.',

  // ---- 备案申请 ----
  新建备案申请: 'New ICP filing',
  编辑备案申请: 'Edit ICP filing',
  提交备案申请: 'Submit ICP filing',
  'icp:域名': 'Domain',
  主体: 'Entity',
  '{name}（{type}）': '{name} ({type})',
  备案号: 'ICP no.',
  审核备注: 'Review note',
  草稿: 'Draft',
  已备案: 'Filed',
  '提交后进入平台审核流程，确认提交？':
    'Once submitted, the filing goes to the platform for review. Submit now?',
  已提交审核: 'Submitted for review',
  还没有备案申请: 'No ICP filings yet',
  '新建后先存成草稿，确认无误再提交给平台审核。':
    'A new filing is saved as a draft first. Submit it for review when it is ready.',
  备案域名: 'Domain',
  主体类型: 'Entity type',
  主体名称: 'Entity name',
  营业执照上的公司名称: 'Company name on the business license',
  身份证姓名: 'Name on the ID card',
  联系电话: 'Phone',
  请输入域名: 'Please enter a domain',
  请输入主体名称: 'Please enter the entity name',

  // ---- 第三方应用授权确认 ----
  授权确认: 'Authorization',
  请求访问你的账号: 'wants to access your account',
  '授权后该应用将获得以下权限：': 'If you approve, this app will be able to:',
  获取你的用户标识: 'Get your user ID',
  读取你的昵称与头像: 'Read your nickname and avatar',
  读取你的邮箱地址: 'Read your email address',
  读取你的手机号: 'Read your phone number',
  '当前以管理员身份登录，授权需要用户账号，请退出后用用户账号登录':
    'You are signed in as an administrator. Authorization needs a customer account: sign out and sign in with one.',
  '授权后将跳转回 {host}': 'You will be sent back to {host} afterwards',
  同意授权: 'Approve',
  无效的授权请求: 'Invalid authorization request',
  缺少必要参数或应用不存在:
    'Required parameters are missing or the app does not exist',
  '缺少 client_id 或 redirect_uri 参数': 'client_id or redirect_uri is missing',
  返回首页: 'Back to home',
};

export default en;

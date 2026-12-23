/**
 * 客户控制台「域名」各页（views/domain 下全部页面和弹窗）的英文词条。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差）；由 console/i18n.ts 按 glob 加载，选了英文才加载。
 * 通用词（取消、保存、操作、状态……）在 en-common.ts，菜单名在 en-shell.ts，这里不重复；
 * 邮箱、购物车也用到的域名状态表（views/domain/parts/shared.ts）的词条放在这里。
 *
 * 用词：信息模板 Contact template、持有人 Registrant、注册商 Registrar、转移码 Auth code、
 * DNS 服务器 Name servers、解析记录 DNS records、赎回 Redeem、过户 Change registrant、后缀 TLD。
 * 量词「个」英文里不说。
 */
const en: Record<string, string> = {
  // ---- 总览（overview.vue） ----
  '注册 / 转入中': 'Registering / transferring',
  赎回期: 'Redemption',
  '填持有人资料，向注册商提交实名':
    'Fill in the registrant details and submit them to the registrar for verification',
  建信息模板: 'Create a contact template',
  '查到能注册的，加入购物车': 'Find an available name and add it to the cart',
  查询域名: 'Search domains',
  '结算时选持有人和 DNS，付款后提交注册商':
    'Pick the registrant and DNS at checkout; the order goes to the registrar after payment',
  结算付款: 'Check out and pay',
  '还没有域名，注册第一个': 'No domains yet. Register your first one',
  '查询、注册、续费、解析都在这里。也可以把别处的域名转进来一起管。':
    'Search, register, renew and manage DNS here. You can also transfer in domains from elsewhere.',
  '已有 {n} 个可用': '{n} ready to use',
  域名数量: 'Domains',
  个: '',
  '正常 {a} 个，开了自动续费 {b} 个': '{a} active, {b} on auto-renew',
  状态分布: 'By status',
  需要留意: 'Needs attention',
  '30 天内到期，含已过期的': 'expiring within 30 days, incl. expired',
  '在赎回期，不赎回会被删除': 'in redemption; deleted unless redeemed',
  去赎回: 'Redeem',
  '信息模板还没通过实名（共 {n} 个）':
    'contact template(s) not verified yet ({n} in total)',
  去处理: 'Fix',
  操作正在处理: 'operation(s) in progress',
  看进度: 'Progress',
  '未来 30 天，含已过期的': 'Next 30 days, incl. expired',
  '未来 30 天没有要到期的域名。': 'No domains expiring in the next 30 days.',
  查询并加入购物车: 'Search and add to cart',
  把别处的域名转进来: 'Move domains in from elsewhere',
  '{n} 个通过实名': '{n} verified',
  '注册、续费、改 DNS 的进度':
    'Progress of registrations, renewals and DNS changes',
  域名数据没有取到: 'Could not load domain data',
  再试一次: 'Try again',
  测试环境: 'Test mode',

  // ---- 域名列表（list.vue） ----
  '30 天内到期': 'Expiring in 30 days',
  注册中: 'Registering',
  转入中: 'Transferring',
  这个域名现在的状态不能设置自动续费:
    "Auto-renew cannot be changed in this domain's current status",
  '选中的域名都已经开着，或者状态不能设置':
    'The selected domains already have it on, or their status does not allow it',
  '选中的域名都已经关着，或者状态不能设置':
    'The selected domains already have it off, or their status does not allow it',
  '给 {n} 个域名开自动续费？到期前会自动续 1 年，从余额扣款；余额不够时不会续，会发提醒。':
    'Turn on auto-renew for {n} domain(s)? They renew for 1 year before expiry, paid from your balance. If the balance is short they are not renewed and you get a reminder.',
  '关掉 {n} 个域名的自动续费？关掉后到期要自己续费。':
    'Turn off auto-renew for {n} domain(s)? You will have to renew them yourself.',
  开自动续费: 'Turn on auto-renew',
  关自动续费: 'Turn off auto-renew',
  开启: 'Turn on',
  已开自动续费: 'auto-renew on',
  已关自动续费: 'auto-renew off',
  没开自动续费: 'Auto-renew off',
  '自动续费：全部': 'Auto-renew: all',
  搜索域名: 'Search domains',
  '按域名搜索，回车确认': 'Search by domain, press Enter',
  按后缀筛选: 'Filter by TLD',
  全部后缀: 'All TLDs',
  按自动续费筛选: 'Filter by auto-renew',
  '已选 {n} 个': '{n} selected',
  '改 DNS': 'Change DNS',
  全选这一页: 'Select all on this page',
  'DNS 服务器': 'Name servers',
  持有人: 'Registrant',
  '转入于 {date}': 'Transferred in {date}',
  '注册于 {date}': 'Registered {date}',
  转入: 'Transfer',
  '{name} 的自动续费': 'Auto-renew for {name}',
  '等 {n} 个': ' ({n} in total)',
  注册商默认: 'Registrar default',
  赎回: 'Redeem',
  还没有域名: 'No domains yet',
  '注册或转入的域名会出现在这里，可以续费、改 DNS、设置解析。':
    'Domains you register or transfer in appear here. You can renew them, change DNS and manage records.',
  '这个筛选下没有域名。': 'No domains match this filter.',
  '{n} 个{done}': '{done}: {n}',
  '{name}（{reason}）': '{name} ({reason})',
  '{n} 个没成功：{names} 等': '{n} failed: {names} and more',
  '{n} 个没成功：{names}': '{n} failed: {names}',

  // ---- 域名详情（detail.vue） ----
  概要: 'Summary',
  解析记录: 'DNS records',
  续费与赎回: 'Renewal & redemption',
  转移码与锁定: 'Auth code & lock',
  没有设置成功: 'Could not change the setting',
  '赎回 {name}，费用 ¥{amount}。付款后提交注册商，赎回成功后域名恢复正常。':
    'Redeem {name} for ¥{amount}. The request goes to the registrar after payment; the domain is restored once it succeeds.',
  '赎回 {name}。付款后提交注册商，赎回成功后域名恢复正常。':
    'Redeem {name}. The request goes to the registrar after payment; the domain is restored once it succeeds.',
  赎回域名: 'Redeem domain',
  '把 {name} 的持有人从「{from}」换成「{to}」？提交后由注册商处理，期间不能再次过户。':
    'Change the registrant of {name} from “{from}” to “{to}”? The registrar handles it after you submit; you cannot change it again until it finishes.',
  域名过户: 'Change registrant',
  提交过户: 'Submit change',
  '过户已提交，结果看操作记录':
    'Submitted. See the activity log for the result',
  '解锁后，拿到转移码的人可以把域名转到别的注册商。只在准备转出时解锁。':
    'Once unlocked, anyone with the auth code can transfer the domain to another registrar. Unlock only when you are about to transfer out.',
  解除注册商锁: 'Remove registrar lock',
  解锁: 'Unlock',
  已锁定: 'Locked',
  已解锁: 'Unlocked',
  '注册商没有返回转移码，请稍后再试':
    'The registrar did not return an auth code. Please try again later',
  没有找到这个域名: 'Domain not found',
  '它可能已经删除、转出，或者不属于当前账号。':
    'It may have been deleted or transferred out, or it does not belong to this account.',
  回到域名列表: 'Back to domain list',
  '域名正在注册，注册商出结果后才能续费、改 DNS 和设置解析。进度在「操作记录」里。':
    'The domain is being registered. Renewal, DNS changes and records are available once the registrar finishes. See Activity log for progress.',
  '域名正在转入，注册商出结果后才能续费、改 DNS 和设置解析。进度在「操作记录」里，转入通常要几天。':
    'The domain is being transferred in. Renewal, DNS changes and records are available once the registrar finishes. See Activity log for progress; transfers usually take a few days.',
  '域名已过期并进入赎回期，现在只能赎回，赎回费用 ¥{amount}。过了赎回期域名会被删除，别人可以重新注册。':
    'The domain has expired and is in redemption. It can only be redeemed now, for ¥{amount}. After the redemption period it is deleted and anyone can register it.',
  '域名已过期并进入赎回期，现在只能赎回。过了赎回期域名会被删除，别人可以重新注册。':
    'The domain has expired and is in redemption. It can only be redeemed now. After the redemption period it is deleted and anyone can register it.',
  现在赎回: 'Redeem now',
  '域名已过期，解析可能已经停止。现在还能按原价续费，再拖下去会进入赎回期，费用高得多。':
    'The domain has expired and DNS may have stopped. You can still renew at the normal price; later it enters redemption, which costs much more.',
  未生效: 'Not active yet',
  '还有 {n} 天': '{n} day(s) left',
  '{date} 起': 'Since {date}',
  已开启: 'On',
  '到期前自动续 1 年，从余额扣款':
    'Renews for 1 year before expiry, paid from balance',
  到期要自己续费: 'You renew it yourself at expiry',
  查看信息模板: 'View contact template',
  自定义: 'Custom',
  '（注册商状态 {status}）': ' (registrar status {status})',
  注册商: 'Registrar',
  转入时间: 'Transferred in',
  注册时间: 'Registered',
  注册商锁: 'Registrar lock',
  '已锁定，不能转出': 'Locked, cannot be transferred out',
  未锁定: 'Unlocked',
  '¥{price} / 年': '¥{price} / year',
  暂时没有: 'Not available',
  上次同步: 'Last synced',
  还没有同步过: 'Never synced',
  '注册商还没有返回 DNS 服务器':
    'The registrar has not returned name servers yet',
  正在修改: 'Changing',
  'DNS 服务器决定这个域名的解析由谁负责。用注册商默认的，可以直接在「解析记录」里加记录；改成自定义后，解析要到新的服务商那里设置。修改提交给注册商后，各地生效还要等一段时间。':
    'Name servers decide who answers DNS for this domain. With the registrar default you can add records under DNS records here; with custom ones, manage records at the new provider. After the change is submitted to the registrar it takes a while to take effect everywhere.',
  'DNS 服务器决定这个域名的解析由谁负责。用注册商默认的；改成自定义后，解析要到新的服务商那里设置。修改提交给注册商后，各地生效还要等一段时间。':
    'Name servers decide who answers DNS for this domain. Use the registrar default, or switch to custom ones and manage records at the new provider. After the change is submitted to the registrar it takes a while to take effect everywhere.',
  '域名现在是「{status}」，暂时不能改解析。':
    'The domain is “{status}”; records cannot be changed for now.',
  赎回费用: 'Redemption fee',
  以下单时为准: 'confirmed when you order',
  '赎回期内只能赎回，不能按续费价续费。赎回是一口价，付款后提交注册商，成功后域名恢复正常。':
    'During redemption the domain can only be redeemed, not renewed at the renewal price. Redemption is a flat fee; the request goes to the registrar after payment and the domain is restored once it succeeds.',
  '注册商不支持在线赎回，提交工单':
    'Online redemption not supported. Open a ticket',
  暂时不能续费: 'Cannot be renewed for now',
  '现在到期日 {date}。一次可以续 1 到 10 年，续费后的到期时间不能超过 10 年。':
    'Current expiry: {date}. Renew for 1 to 10 years at a time; the new expiry cannot be more than 10 years away.',
  '开启后，到期前系统自动续 1 年，从余额扣款。余额不够时不会续费，会发提醒，第二天再试。':
    'When on, the domain is renewed for 1 year before expiry, paid from your balance. If the balance is short it is not renewed; you get a reminder and it retries the next day.',
  换成另一个审核通过的信息模板: 'Switch to another verified contact template',
  现在的持有人: 'Current registrant',
  过户给: 'New registrant',
  '上一次过户还在处理，出结果后才能再次过户。':
    'The previous change is still in progress. You can change again once it finishes.',
  '（{text}）': ' ({text})',
  实名已通过: 'verified',
  '没有别的信息模板。先新建一个并完成实名，再回来过户。':
    'No other contact templates. Create one and get it verified, then come back.',
  新建信息模板: 'New contact template',
  '新的持有人模板要在{registrar}审核通过。过户由注册商处理，结果在「操作记录」里。':
    'The new template must be verified at {registrar}. The registrar handles the change; see Activity log for the result.',
  这个注册商: 'this registrar',
  '锁定时域名不能转到别的注册商，也取不到转移码。平时保持锁定，准备转出时再解锁。':
    'While locked, the domain cannot be transferred to another registrar and the auth code is unavailable. Keep it locked and unlock only when transferring out.',
  锁定: 'Lock',
  转移码: 'Auth code',
  '把它填到新注册商的转入页面。转移码相当于域名的钥匙，不要发给不相关的人；离开这个页签后会收起来。':
    "Enter it on the new registrar's transfer page. The auth code is the key to your domain; do not share it. It is hidden again when you leave this tab.",
  把域名转到别的注册商时要用:
    'Needed to transfer the domain to another registrar',
  '每次现向注册商取，平台不保存。域名锁定着，先解锁才能取。':
    'Fetched from the registrar each time; we do not store it. The domain is locked; unlock it first.',
  '当前角色不能查看转移码，请联系主账号':
    'Your role cannot view the auth code. Ask the account owner.',
  '每次现向注册商取，平台不保存。':
    'Fetched from the registrar each time; we do not store it.',
  已复制转移码: 'Auth code copied',
  获取转移码: 'Get auth code',
  完成时间: 'Finished',
  '订单 {no}': 'Order {no}',
  '这个域名还没有操作记录。': 'No activity for this domain yet.',

  // ---- 解析记录（parts/records-tab.vue） ----
  'IPv4 地址，如 198.51.100.10': 'IPv4 address, e.g. 198.51.100.10',
  'IPv6 地址，如 2001:db8::10': 'IPv6 address, e.g. 2001:db8::10',
  '如 0 issue "letsencrypt.org"': 'e.g. 0 issue "letsencrypt.org"',
  '另一个域名，如 www.example.com': 'Another domain, e.g. www.example.com',
  '邮件服务器的主机名，如 mx.example.com':
    'Mail server host name, e.g. mx.example.com',
  'DNS 服务器的主机名，如 ns1.example.com':
    'Name server host name, e.g. ns1.example.com',
  '权重 端口 目标，如 5 5060 sip.example.com':
    'Weight port target, e.g. 5 5060 sip.example.com',
  '任意文本，如 v=spf1 include:example.com ~all':
    'Any text, e.g. v=spf1 include:example.com ~all',
  '主机记录不能空着，根域名填 @': 'Host is required. Use @ for the root domain',
  记录值不能空着: 'Value is required',
  'A 记录要填 IPv4 地址': 'An A record needs an IPv4 address',
  'AAAA 记录要填 IPv6 地址': 'An AAAA record needs an IPv6 address',
  'TTL 填 60 到 86400 之间的整数，0 表示用注册商的默认值':
    'TTL must be a whole number from 60 to 86400; 0 uses the registrar default',
  '优先级填 0 到 65535 之间的整数':
    'Priority must be a whole number from 0 to 65535',
  记录已修改: 'Record updated',
  记录已添加: 'Record added',
  '删除 {type} 记录「{host}」？删除后这条解析马上失效。':
    'Delete the {type} record “{host}”? It stops resolving immediately.',
  删除解析记录: 'Delete DNS record',
  记录已删除: 'Record deleted',
  '这个域名现在用的是自定义 DNS 服务器，下面的记录不生效。要用这里的解析，先把 DNS 服务器改回注册商默认。':
    'This domain uses custom name servers, so the records below are not in effect. To use them, switch the name servers back to the registrar default.',
  '{registrar}提供的解析': 'DNS by {registrar}',
  添加记录: 'Add record',
  主机记录: 'Host',
  记录值: 'Value',
  '{n} 秒': '{n}s',
  '解析记录没有取到，点右上角「刷新」再试。':
    'Could not load the records. Click Refresh at the top right to try again.',
  '还没有解析记录。添加一条 A 记录，把域名指到你的服务器。':
    'No records yet. Add an A record to point the domain at your server.',
  修改解析记录: 'Edit DNS record',
  添加解析记录: 'Add DNS record',
  '@ 表示 {name} 本身，www 表示 www.{name}，* 表示所有子域名。':
    '@ means {name} itself, www means www.{name}, * means all subdomains.',
  '数字越小越优先，0 到 65535。': 'Lower numbers win. 0 to 65535.',
  'TTL（秒）': 'TTL (seconds)',
  '60 到 86400，填 0 用注册商的默认值。':
    '60 to 86400; 0 uses the registrar default.',

  // ---- 改 DNS 服务器、续费两个弹窗（parts/ns-dialog.vue、renew-dialog.vue） ----
  已提交修改: 'Changes submitted',
  '{summary}。生效要等注册商处理，进度看操作记录。':
    '{summary}. The registrar needs time to apply it; see the activity log for progress.',
  '修改 DNS 服务器': 'Change name servers',
  '选中的 {n} 个域名改成同一组 DNS 服务器。':
    'The {n} selected domains will use the same name servers.',
  '其中 {n} 个现在的状态不能改，会跳过。':
    '{n} of them cannot be changed in their current status and will be skipped.',
  '注册商默认 DNS': 'Registrar default DNS',
  可以用注册商自带的解析: "Use the registrar's built-in DNS",
  解析交给别的服务商: 'Hand DNS to another provider',
  '一行一个，填 2 到 8 个，如': 'One per line, 2 to 8, e.g.',
  '改成自定义后，注册商自带的解析记录不再生效，解析要到新的服务商那里设置。':
    "With custom name servers the registrar's built-in records stop working; manage DNS at the new provider.",
  提交修改: 'Submit',
  '至少填 2 个 DNS 服务器': 'Enter at least 2 name servers',
  '最多填 8 个 DNS 服务器': 'Enter at most 8 name servers',
  '「{host}」不是主机名，要写成 ns1.example.com 这样':
    '“{host}” is not a host name. Use the form ns1.example.com',
  '在赎回期，要走赎回': 'In redemption; redeem instead',
  现在的状态不能续费: 'Cannot be renewed in its current status',
  域名续费: 'Renew domains',
  '到期 {date}': 'Expires {date}',
  续几年: 'Years',
  '续费后的到期时间不能超过 10 年，超出时会提示。':
    'The new expiry cannot be more than 10 years away; you will be told if it is.',
  优惠券码: 'Coupon code',
  '有适用于域名的券就填，没有留空':
    'Enter a coupon valid for domains, or leave blank',
  续费域名: 'Domains to renew',
  '应付（未用券）': 'Payable (before coupon)',

  // ---- 注册域名（register.vue） ----
  先输入想要的名字: 'Enter the name you want first',
  至少选一个后缀: 'Pick at least one TLD',
  '先填要查的域名，一行一个': 'Enter the domains to check, one per line',
  '一次最多查 {max} 个，现在有 {n} 个':
    'Up to {max} at a time; you entered {n}',
  请先完成下面的人机验证: 'Complete the verification below first',
  '人机验证没有通过，请再试一次': 'Verification failed. Please try again',
  查询前请先完成人机验证: 'Complete the verification before searching',
  '查询失败，请稍后再试': 'Search failed. Please try again later',
  已加入购物车: 'Added to cart',
  '查到能注册的就加入购物车，可以和别的产品一起结算。持有人和 DNS 在结算时选。':
    'Add available names to the cart and check out together with other products. Pick the registrant and DNS at checkout.',
  域名注册暂时没有开通: 'Domain registration is not available yet',
  '开通后可以在这里查询和注册域名。':
    'Once it is, you can search and register domains here.',
  查一个名字: 'One name',
  批量查询: 'Bulk search',
  想要的域名: 'Domain you want',
  '输入想要的名字，如 example': 'Enter a name, e.g. example',
  查询中: 'Searching',
  查询: 'Search',
  要查的域名: 'Domains to check',
  '一行一个完整域名，如': 'One full domain per line, e.g.',
  '{n} / {max} 个，换行、逗号、空格都可以分隔':
    '{n} / {max}. Separate with new lines, commas or spaces',
  '人机验证：没登录时要先验证一下':
    'Verification: required when you are not logged in',
  '人机验证：查得比较多时要先验证一下':
    'Verification: required after many searches',
  '查到 {n} 个，{ok} 个可以注册': '{n} checked, {ok} available',
  全部加入购物车: 'Add all to cart',
  首年: 'First year',
  '续费 ¥{price} 每年': 'renews at ¥{price}/yr',
  已在购物车: 'In cart',
  加入购物车: 'Add to cart',
  去我的域名: 'My domains',
  重新查询: 'Search again',
  '没有查到结果。检查一下名字，只能用字母、数字、连字符和中文。':
    'No results. Check the name: only letters, digits, hyphens and Chinese characters are allowed.',
  '输入一个名字开始查询。只能用字母、数字、连字符和中文。':
    'Enter a name to start. Only letters, digits, hyphens and Chinese characters are allowed.',
  后缀价格: 'TLD prices',
  '首年价和续费价分开算，注册多年 = 首年价 + 续费价 × 其余年数':
    'First-year and renewal prices differ: multi-year = first year + renewal × remaining years',
  后缀: 'TLD',
  '续费 / 年': 'Renewal / yr',
  可注册年限: 'Years allowed',
  特惠: 'Sale',
  测试: 'Test',
  不支持: 'Not supported',
  '{min}–{max} 年': '{min}–{max} yr',
  注册流程: 'How registration works',
  '没登录也能查、能加车': 'No login needed to search or add to cart',
  结算时选持有人: 'Pick the registrant at checkout',
  用审核通过的信息模板: 'Use a verified contact template',
  付款: 'Pay',
  余额或在线支付: 'Balance or online payment',
  提交注册商: 'Sent to the registrar',
  个别失败只退那一个: 'If one fails, only that one is refunded',
  已选域名: 'Selected domains',
  '{n} 个': '{n}',
  不能购买: 'Unavailable',
  '转入，含续费 1 年': 'Transfer in, includes 1-year renewal',
  '移除 {name}': 'Remove {name}',
  域名合计: 'Domains total',
  去结算: 'Checkout',
  '购物车里还有 {n} 件其他商品，会一起结算。':
    '{n} other item(s) in the cart will be checked out together.',
  '结算时要登录，登录后选持有人和 DNS。':
    'You log in at checkout, then pick the registrant and DNS.',
  '年限、持有人和 DNS 在结算时选。':
    'Pick years, registrant and DNS at checkout.',
  还没有选域名: 'No domains selected',
  '在左边查到能注册的，点「加入购物车」':
    'Find an available name on the left and click Add to cart',
  '已有账号？': 'Have an account? ',
  登录: 'Log in',
  '后可以管理自己的域名。': ' to manage your domains.',
  可以注册: 'Available',
  查询失败: 'Check failed',
  格式不对: 'Invalid format',
  已在本平台: 'Already here',
  溢价域名: 'Premium',
  已被注册: 'Taken',
  保留域名: 'Reserved',
  暂不支持: 'Not supported',

  // ---- 域名转入（transfer.vue） ----
  域名格式不对: 'Invalid domain',
  重复了: 'Duplicate',
  这个后缀暂不支持: 'TLD not supported',
  这个后缀不支持转入: 'TLD cannot be transferred in',
  缺少转移码: 'Auth code missing',
  '还有填得不对的行，改好或删掉后再提交':
    'Some lines are invalid. Fix or remove them first',
  '{n} 个域名已加入购物车': '{n} domain(s) added to cart',
  '把在别的注册商的域名转到这里管理。转入价含续费 1 年。':
    'Move domains from another registrar to manage them here. The transfer price includes a 1-year renewal.',
  现在不支持域名转入: 'Transfers are not available',
  '当前的注册商没有提供转入功能。':
    'The current registrar does not offer transfers in.',
  去注册新域名: 'Register a new domain',
  要转入的域名: 'Domains to transfer',
  '一行一个，域名和转移码之间空一格':
    'One per line: domain, a space, then the auth code',
  域名和转移码: 'Domains and auth codes',
  '{n} / {max} 个。转移码在原注册商那边获取，取之前要先解除域名锁定。':
    '{n} / {max}. Get the auth code from the current registrar; unlock the domain there first.',
  转入价: 'Transfer price',
  检查: 'Check',
  可以提交: 'Ready',
  转入流程: 'How transfers work',
  在原注册商解锁: 'Unlock at the current registrar',
  '关掉域名锁定，获取转移码': 'Turn off the lock and get the auth code',
  在这里提交并付款: 'Submit and pay here',
  结算时选持有人模板: 'Pick a contact template at checkout',
  等注册局处理: 'Wait for the registry',
  '通常要几天，进度在操作记录里': 'Usually a few days; see the activity log',
  转入完成: 'Transfer complete',
  '域名出现在列表里；没成功会退款':
    'The domain appears in your list; refunded if it fails',
  转入清单: 'Transfer list',
  '{n} 个可以提交': '{n} ready',
  要修改: 'To fix',
  转入合计: 'Transfer total',
  '有一条不合格整批都不会加进去，提示里会说是哪一条。持有人在结算时选。':
    'If one line is rejected nothing is added, and the message says which line. Pick the registrant at checkout.',

  // ---- 信息模板（contacts.vue、contact-edit.vue、parts/verify-dialog.vue） ----
  注册商还在审核: 'The registrar is still reviewing',
  审核结果已更新: 'Review result updated',
  '删除信息模板「{name}」？删除后不能恢复，要用得重新建、重新实名。':
    'Delete the contact template “{name}”? It cannot be restored; you would have to create and verify it again.',
  删除信息模板: 'Delete contact template',
  信息模板已删除: 'Contact template deleted',
  域名持有人: 'Domain registrants',
  注册域名要用实名审核通过的信息模板:
    'Registering a domain needs a verified contact template',
  '模板是域名持有人的资料。每个注册商各自审核：在哪个注册商通过，才能在那里注册、转入和过户。证件照片只转交注册商，平台不保存。':
    "A template holds the registrant's details. Each registrar verifies it separately: you can register, transfer in or change registrant only where it is verified. ID photos are passed to the registrar and not stored by us.",
  还没有信息模板: 'No contact templates yet',
  '建一个模板并完成实名，结算域名时就能直接选它。':
    'Create a template and get it verified, then pick it when checking out domains.',
  '证件 {no}': 'ID {no}',
  未填: 'not set',
  '已用于 {n} 个域名': 'used by {n} domain(s)',
  '联系人 {name}': 'Contact: {name}',
  各注册商的实名状态: 'Verification by registrar',
  '{time} 通过': 'Verified {time}',
  '{time} 提交': 'Submitted {time}',
  要传证件照片: 'ID photos required',
  只核对证件号: 'ID number check only',
  提交实名: 'Verify',
  查结果: 'Check result',
  '现在没有启用的注册商。': 'No registrars are enabled right now.',
  '提交过实名：持有人和证件不能再改':
    'Submitted for verification: registrant and ID are locked',
  还没有提交过实名: 'Not submitted for verification yet',
  '有域名在用，不能删除': 'In use by domains; cannot be deleted',
  已通过: 'Verified',
  未提交: 'Not submitted',
  请填写企业名称: 'Enter the company name',
  请填写持有人姓名: "Enter the registrant's name",
  企业模板请填写联系人: 'A company template needs a contact person',
  '国家请填两位代码，如 CN': 'Enter a two-letter country code, e.g. CN',
  '请填写省、市和详细地址': 'Enter the province, city and street address',
  '电话格式不对，写成 13800000000 或 +86.13800000000':
    'Invalid phone. Use 13800000000 or +86.13800000000',
  信息模板已保存: 'Contact template saved',
  '信息模板已建好，接着提交实名':
    'Contact template created. Submit it for verification next',
  没有找到这个信息模板: 'Contact template not found',
  回到信息模板: 'Back to contact templates',
  '这个模板提交过实名，持有人类型、名称和证件号不能再改。要换持有人请新建一个模板。':
    'This template has been submitted for verification, so its type, name and ID number are locked. Create a new template for a different registrant.',
  和营业执照上的一致: 'As on the business license',
  和证件上的一致: 'As on the ID',
  '已填 {no}，不改就留空': 'Saved as {no}; leave blank to keep',
  '选填，提交实名时还要再填一次': 'Optional; you enter it again when verifying',
  '平台只保存打了星号的号码，用来在提交实名时核对。':
    'We store only the masked number, to check against when you verify.',
  英文名称: 'Name in English',
  '选填。有的后缀的注册信息要英文资料。':
    'Optional. Some TLDs need registration details in English.',
  '选填，只给自己看，如 公司主体':
    'Optional, only you see it, e.g. Main company',
  联系方式: 'Contact details',
  不填就是持有人本人: 'Defaults to the registrant',
  联系人英文名: 'Contact name in English',
  '选填，如 Li Si': 'Optional, e.g. Li Si',
  电话: 'Phone',
  '固定电话写成 +86.02100000000。': 'Write landlines as +86.02100000000.',
  '会登记为域名持有人的联系邮箱。':
    "Recorded as the registrant's contact email.",
  地址: 'Address',
  国家或地区: 'Country or region',
  '两位代码，中国大陆是 CN。': 'Two-letter code; mainland China is CN.',
  '省、市': 'Province, city',
  省: 'Province',
  '省，如 上海': 'Province, e.g. Shanghai',
  市: 'City',
  '市，如 上海': 'City, e.g. Shanghai',
  详细地址: 'Street address',
  '街道、门牌号': 'Street and number',
  英文地址: 'Address in English',
  '选填，如 No.8 Example Ave': 'Optional, e.g. No.8 Example Ave',
  邮编: 'Postal code',
  保存中: 'Saving',
  怎么用: 'How it works',
  填好资料保存: 'Fill in the details and save',
  在模板列表里向注册商提交实名:
    'Submit it to a registrar for verification from the template list',
  '审核通过后，结算域名时选它当持有人':
    'Once verified, pick it as the registrant at checkout',
  '个人传身份证正反面，企业传营业执照，具体要哪几张看注册商。照片只转交注册商，平台不保存。':
    'Individuals upload both sides of the ID; companies upload the business license. The registrar decides which are needed. Photos are passed to the registrar and not stored by us.',
  实名状态: 'Verification status',
  '只能传 JPG、PNG 或 PDF': 'Only JPG, PNG or PDF',
  '「{name}」超过 2MB，压缩后再传':
    '“{name}” is over 2 MB. Compress it and try again',
  请填写完整的证件号: 'Enter the full ID number',
  '还没有选{what}': 'Not selected yet: {what}',
  '几张证件加起来超过 4MB，压缩后再传':
    'The files total more than 4 MB. Compress them and try again',
  '已提交，注册商没有通过，原因见列表':
    'Submitted, but the registrar rejected it. See the list for the reason',
  '已提交，等注册商审核': 'Submitted. Waiting for the registrar',
  '{type}，提交给{registrar}审核': '{type}, to be verified by {registrar}',
  '上次没通过：{reason}': 'Rejected last time: {reason}',
  证件号码: 'ID number',
  '完整填写，要和模板里的一致（{no}）':
    'Enter in full; must match the template ({no})',
  完整填写: 'Enter in full',
  证件照片: 'ID photos',
  还没有选择: 'Nothing selected',
  选择文件: 'Choose file',
  'JPG、PNG 或 PDF，每张不超过 2MB，合计不超过 4MB。照片只转交注册商审核，平台不保存。':
    'JPG, PNG or PDF, up to 2 MB each and 4 MB in total. Photos are passed to the registrar for review and not stored by us.',
  '这个注册商不用传证件照片，核对证件号即可。':
    'This registrar needs no ID photos, only the ID number.',
  提交中: 'Submitting',
  证件反面: 'ID back',
  证件正面: 'ID front',
  营业执照: 'Business license',
  其它材料: 'Other documents',
  还没有通过实名审核: 'Not verified yet',
  '在{registrar}{status}': '{status} at {registrar}',

  // ---- 操作记录（tasks.vue）和各页共用的状态（parts/shared.ts） ----
  订单明细: 'Order items',
  按域名或订单号搜索: 'Search by domain or order no.',
  按操作筛选: 'Filter by action',
  全部操作: 'All actions',
  按状态筛选: 'Filter by status',
  全部状态: 'All statuses',
  '注册、续费、改 DNS、过户这些交给注册商办的事，进度和结果都记在这里。':
    'Registrations, renewals, DNS changes and registrant changes handled by the registrar: progress and results are recorded here.',
  '这个筛选下没有记录。': 'Nothing matches this filter.',
  实付: 'Paid',
  '已退回余额 ¥{amount}': '¥{amount} refunded to balance',
  还没有域名订单: 'No domain orders yet',
  '注册、续费、转入、赎回付款后，每个域名一行。':
    'After you pay for a registration, renewal, transfer or redemption, each domain gets a row.',
  注册失败: 'Registration failed',
  等待结果: 'Waiting for result',
  等待提交: 'Queued',
  执行中: 'Running',
  等待平台处理: 'Waiting for the platform',
  '修改 DNS': 'Change DNS',
  '失败，已退款': 'Failed, refunded',
  未付款: 'Unpaid',
  域名已被注册: 'Domain already taken',
  '平台正在处理，不用重新下单': 'We are handling it; no need to order again',
  转移码不对: 'Wrong auth code',
  信息模板不可用: 'Contact template not usable',
  这个域名现在不能续费: 'This domain cannot be renewed right now',
  注册商长时间没有结果: 'No result from the registrar for a long time',
  注册商不支持这个操作: 'The registrar does not support this action',

  // ---- 同一个中文词在别处另有意思的，域名这边单独起的英文（views/domain/parts/shared.ts 的 dt） ----
  'domain:注册': 'Register',
  'domain:域名': 'Domain',
  'domain:过户': 'Change registrant',
  'domain:基本信息': 'Basic info',
  'domain:备注名': 'Label',
  'domain:成功': 'Succeeded',
  'domain:开启后，到期前系统自动续 1 年，从余额扣款。余额不够时不会续费，会发提醒，第二天再试。':
    'When on, the domain is renewed for 1 year before expiry, paid from your balance. If the balance is short it is not renewed; you get a reminder and it retries the next day.',
};

export default en;

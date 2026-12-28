/**
 * 客户控制台「企业邮箱」（views/mail 全部页面和弹窗）的英文词条。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差，带 {占位符} 的整句也是）；中文下不查词表，按原文显示。
 * 由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 通用词（取消、复制、状态、操作……）在 en-common.ts，菜单名（邮箱列表、购买邮箱、操作记录）在 en-shell.ts，
 * 到期小标签（已过期 {n} 天、{n} 天后到期）在 en-instance.ts，这里不重复。
 *
 * 用词：邮箱（买的那一份）= mailbox，版本 = plan，用户 = users，服务商 = provider，
 * 绑定域名 = bind domain，换绑 = change domain，解析记录 = DNS records。
 * 量词「个」英文里不说。
 *
 * 开头带 mail: 的几条：同一句中文在别的页面是另一个意思（「登录邮箱」在账号页是登录用的邮箱地址，
 * 这里是按钮「去登录网页邮箱」），所以单起 key，中文原文在 views/mail/parts/shared.ts 里登记。
 */
const en: Record<string, string> = {
  // ---- 和别处同字不同义的几条 ----
  'mail:登录邮箱': 'Open webmail',
  'mail:基本信息': 'Basics',
  'mail:域名': 'Domain',
  'mail:注册一个': 'register one',
  'mail:版本': 'Plan',

  // ---- 状态、操作名（parts/shared.ts 的对照表） ----
  正常: 'Active',
  待绑定域名: 'Awaiting domain',
  开通: 'Provision',
  增加用户: 'Add users',
  换绑域名: 'Change domain',
  升级版本: 'Upgrade plan',
  未绑定域名: 'No domain yet',
  '服务商长时间没有结果，平台正在处理':
    'The provider has not responded for a while. We are handling it.',
  这个域名不能开通企业邮箱: 'This domain cannot be used for business email',
  服务商不接受这次的配置: 'The provider rejected this configuration',
  这个邮箱现在不能续费: 'This mailbox cannot be renewed right now',
  服务商不支持这个操作: 'The provider does not support this action',
  '密码要 8 到 32 位': 'Password must be 8–32 characters',
  密码里不能有空格: 'Password cannot contain spaces',
  '密码只能用英文字母、数字和符号':
    'Password can only use letters, digits and symbols',
  密码要同时包含字母和数字: 'Password must contain both letters and digits',

  // ---- 共用的小字 ----
  '{n} 用户': '{n} users',
  '{edition} · {n} 用户': '{edition} · {n} users',
  '¥{price} / 用户 / 年': '¥{price} / user / yr',
  '开通后算 {n} 年': '{n} yr from activation',
  '（剩余 {n} 天）': ' ({n} days left)',
  '：': ': ',
  已复制账号: 'Account copied',
  已复制记录值: 'Value copied',
  用户数: 'Users',
  年限: 'Term',
  邮箱域名: 'Mailbox domain',
  管理员账号: 'Admin account',
  管理员密码: 'Admin password',
  绑定域名: 'Bind domain',
  怎么算的: 'How it adds up',
  折算: 'Proration',
  '有适用于企业邮箱的券就填，没有留空':
    'Enter a coupon valid for business email, or leave blank',
  '报价没有取到，请稍后再试': 'Could not get a quote. Please try again later.',
  '数量刚改动，正在重新算价，请看新价后再点一次':
    'The user count just changed. Recalculating the price — check the new price and click again.',
  '上一次没有开通成功：{reason}。换一个域名再绑定。':
    'The last attempt failed: {reason}. Bind a different domain.',

  // ---- 总览 ----
  邮箱数量: 'Mailboxes',
  '共 {users} 个用户，开了自动续费 {n} 个':
    '{users} users in total, {n} on auto-renew',
  '已付款，待绑定域名': 'Paid, awaiting domain',
  '已过期，过了保留期会关闭': 'Expired; closed after the grace period',
  '未来 30 天': 'next 30 days',
  '版本 / 用户数': 'Plan / users',
  '未来 30 天没有要到期的邮箱。': 'No mailboxes expire in the next 30 days.',
  '选版本、用户数和年限': 'Pick a plan, users and term',
  '登录邮箱、续费、加用户、绑定域名':
    'Open webmail, renew, add users, bind a domain',
  在本平台的域名可以一键加解析:
    'Domains held here get DNS records in one click',
  '开通、续费、升级的进度': 'Progress of provisioning, renewals and upgrades',
  邮箱数据没有取到: 'Could not load mailbox data',
  '还没有企业邮箱，开通第一个': 'No business email yet. Set up your first one.',
  '用自己的域名做邮箱地址，按用户数和年限购买。可以先买，之后再绑定域名。':
    'Use your own domain for email addresses. Priced by users and term. You can buy now and bind a domain later.',
  '还没有域名，先注册一个': 'No domain yet? Register one first',
  选购邮箱: 'Choose a mailbox',
  '选版本、用户数和年限，域名可以先不填':
    'Pick a plan, users and term; the domain can wait',
  '可以和域名、云服务器一起结算':
    'Check out together with domains and cloud servers',
  '绑定域名后开通，再添加解析记录':
    'Activated once a domain is bound; then add DNS records',
  '有 {n} 个邮箱已付款，还没绑定域名':
    '{n} paid mailbox(es) have no domain yet',
  '绑定域名后才开通，到期时间从开通那天算。':
    'A mailbox is activated once a domain is bound; the term starts on activation.',
  '{edition} · {n} 用户，去绑定': '{edition} · {n} users, bind',
  '全部 {n} 个': 'All {n}',

  // ---- 列表 ----
  搜索邮箱: 'Search mailboxes',
  '按域名或版本名搜索，回车确认': 'Search by domain or plan, press Enter',
  '{day} 购买，绑定域名后开通':
    'Bought {day}, activated once a domain is bound',
  '{day} 开通': 'Activated {day}',
  '{day} 购买': 'Bought {day}',
  还没有企业邮箱: 'No business email yet',
  '买了的邮箱会出现在这里，可以登录、续费、加用户、绑定域名。':
    'Mailboxes you buy appear here. You can open webmail, renew, add users and bind a domain.',
  '这个筛选下没有邮箱。': 'No mailboxes match this filter.',
  这个邮箱现在的状态不能设置自动续费:
    'Auto-renew cannot be changed for this mailbox in its current state',
  '选中的邮箱都已经开着，或者状态不能设置':
    'The selected mailboxes already have it on, or cannot be changed',
  '选中的邮箱都已经关着，或者状态不能设置':
    'The selected mailboxes already have it off, or cannot be changed',
  '给 {n} 个邮箱开自动续费？到期前会自动续 1 年，从余额扣款；余额不够时不会续，会发提醒。':
    'Turn on auto-renew for {n} mailbox(es)? Each is renewed for 1 year before expiry, paid from your balance. If the balance is short it is not renewed and you get a reminder.',
  '关掉 {n} 个邮箱的自动续费？关掉后到期要自己续费。':
    'Turn off auto-renew for {n} mailbox(es)? You will have to renew them yourself.',
  '邮箱 #{id}': 'Mailbox #{id}',

  // ---- 详情 ----
  没有找到这个邮箱: 'Mailbox not found',
  '它可能已经删除，或者不属于当前账号。':
    'It may have been deleted, or belongs to another account.',
  回到邮箱列表: 'Back to mailboxes',
  '已付款，还没绑定域名。': 'Paid, no domain bound yet.',
  '绑定域名后才向服务商开通，到期时间从开通那天算（{n} 年）。':
    'The mailbox is provisioned once a domain is bound; the {n}-year term starts on activation.',
  '正在向服务商开通，一般几分钟内完成，页面会自己更新。进度在「操作记录」里。':
    'Provisioning with the provider. It usually takes a few minutes and this page updates by itself. See Activity log for progress.',
  '邮箱已过期，收发信可能已经停止。现在还能续费；过了保留期邮箱会被关闭，关闭后不能再续费。':
    'This mailbox has expired and mail may have stopped. You can still renew; after the grace period it is closed and cannot be renewed.',
  '邮箱过期太久，已经关闭，不能再续费。还要用的话需要重新购买。':
    'This mailbox expired too long ago and has been closed. It cannot be renewed; buy a new one if you still need it.',
  '这个邮箱没有开通成功，款项已退回余额。':
    'This mailbox could not be provisioned. The payment was refunded to your balance.',
  '还没有设置管理员密码。': 'No admin password set yet.',
  '开通时用的是随机密码，平台不保存。先重置一次密码，才能用管理员账号登录、添加成员。':
    'A random password was used at activation and is not stored. Reset it once to sign in as admin and add members.',
  设置密码: 'Set password',
  '换绑域名正在处理，出结果后域名和登录地址会更新。':
    'The domain change is in progress. The domain and sign-in URL update when it finishes.',
  未开通: 'Not activated',
  '可以升级到 {names}': 'Can upgrade to {names}',
  '最多 {n} 个': 'up to {n}',
  登录与密码: 'Sign-in & password',
  续费与变更: 'Renew & change',
  '还没绑定，去绑定': 'Not bound yet. Bind now',
  '（服务商状态 {status}）': ' (provider status {status})',
  购买时间: 'Bought',
  还没开通: 'Not activated yet',
  '（{n} 用户 × ¥{price}）': ' ({n} users × ¥{price})',
  服务商: 'Provider',
  网页邮箱: 'Webmail',
  开通后才有: 'Available after activation',
  服务商没有提供: 'Not provided by the provider',
  已设置过: 'Set',
  还没有设置: 'Not set',
  '在浏览器里收发信、管理成员。地址由服务商提供。':
    'Read and send mail and manage members in the browser. The URL comes from the provider.',
  开通后才有登录地址: 'Sign-in URL available after activation',
  服务商没有提供网页登录地址: 'The provider gives no webmail URL',
  '可以用邮件客户端收发信，服务器地址见「解析记录」。':
    'You can use a mail client; server addresses are under DNS records.',
  '用它登录网页邮箱，在里面添加、管理其他成员的邮箱账号。':
    'Sign in to webmail with it to add and manage other members’ accounts.',
  '平台不保存邮箱密码，忘了只能重置。可以自己设，也可以让平台生成一个，生成的密码只显示一次。':
    'We do not store mailbox passwords; a forgotten one can only be reset. Set your own or let us generate one, which is shown only once.',
  '邮箱还在开通。可以先把解析记录加上，开通后就能收发信。':
    'The mailbox is still being provisioned. You can add the DNS records now so mail works right after activation.',
  '有一笔续费、加用户或升级正在处理或等待支付，完成后才能再做别的变更。待支付的订单在':
    'A renewal, user increase or upgrade is in progress or awaiting payment. Other changes are possible once it finishes. Pay or cancel unpaid orders in',
  '里付款或取消。': '.',
  还没绑定域名: 'No domain bound yet',
  '绑定后马上开通，到期时间从开通那天算（{n} 年）。开通以后才能续费、加用户、升级。':
    'Activated right after binding; the {n}-year term starts on activation. Renewals, extra users and upgrades are possible after that.',
  '¥{price} / 年（{n} 用户）': '¥{price} / yr ({n} users)',
  '现在到期日 {day}。续费后的到期时间不能超过 10 年。':
    'Currently expires {day}. The expiry after renewal cannot be more than 10 years away.',
  '现在 {n} 个用户，最多 {max} 个': '{n} users now, up to {max}',
  '现在 {n} 个用户': '{n} users now',
  '新增的用户和现有的一起到期，按剩余时间折算':
    'New users expire with the existing ones and are prorated for the remaining time',
  '，每用户 ¥{price} / 年': ', ¥{price} per user / yr',
  '邮箱已过期，要先续费。': ' The mailbox has expired; renew it first.',
  '{edition} 可以升级到 {names}': '{edition} can upgrade to {names}',
  '按剩余时间补差价。只能升级，不能降回原来的版本。':
    'You pay the difference for the remaining time. Upgrades only; you cannot go back to the old plan.',
  '现在绑定的是 {name}': 'Currently bound to {name}',
  '换成另一个域名，不收费。换绑后要给新域名重新添加解析记录。':
    'Switch to another domain at no charge. Add the DNS records again for the new domain afterwards.',
  正在换绑: 'Changing…',
  '这个邮箱还没有操作记录。': 'No activity for this mailbox yet.',

  // ---- 解析记录页签 ----
  主机记录被占: 'Host taken',
  还没添加: 'Not added',
  已添加: 'Added',
  查不了: 'Cannot check',
  '这个域名的解析不在本平台，平台查不到现状。':
    'DNS for this domain is hosted elsewhere, so we cannot check its current records.',
  '把下面的记录加到 {domain}': 'Add the records below to {domain}',
  '加好以后才能正常收发信。': ' Mail works once they are in place.',
  收发信需要的记录都已经添加: 'All records needed for mail are in place',
  '刚加的记录各地生效要等一会儿，一般几分钟到几小时。':
    'New records take a while to propagate, usually minutes to hours.',
  '还有 {n} 条必须的记录没加好': '{n} required record(s) still missing',
  '域名在本平台，可以一键添加缺的记录；已有的记录不会改动。':
    'The domain is held here, so missing records can be added in one click. Existing records are not changed.',
  '现在不能一键添加。': 'One-click add is not available right now.',
  '照下面的表手工添加。': ' Add them by hand using the table below.',
  正在添加: 'Adding…',
  一键添加: 'Add in one click',
  去域名解析: 'Domain DNS',
  重新检查: 'Check again',
  '，已添加 {n} 条': ', {n} added',
  '，{n} 条主机记录被占': ', {n} host(s) taken',
  '可选，不加也能收发信': 'Optional; mail works without it',
  '现在是 {what}，要先删掉它': 'Currently {what}; delete it first',
  别的记录: 'another record',
  没有加上: 'not added',
  '主机记录「@」表示域名本身。记录值照原样填，不要加引号或多余的空格；MX 记录要填优先级。':
    'Host “@” means the domain itself. Enter values exactly as shown, without quotes or extra spaces; MX records need a priority.',
  '解析记录没有取到。': 'Could not load DNS records.',
  '添加了 {added} 条，{bad} 条没加上，原因见下面':
    '{added} added, {bad} failed; see the reasons below',
  '添加了 {added} 条记录，各地生效要等一会儿':
    '{added} record(s) added; propagation takes a while',

  // ---- 绑定 / 换绑域名弹窗 ----
  绑定域名并开通: 'Bind domain and activate',
  现在绑定的域名: 'Current domain',
  新的域名: 'New domain',
  检查中: 'Checking…',
  '邮箱地址会是「名字@这个域名」，一般填主域名（example.com），不用带 www。':
    'Addresses will be name@this-domain. Usually the root domain (example.com), without www.',
  '在本平台的域名可以直接从候选里选。':
    ' Domains held here are offered as suggestions.',
  '{domain} 不能绑定：{reason}': '{domain} cannot be bound: {reason}',
  服务商不接受这个域名: 'the provider does not accept this domain',
  可以绑定: 'Available',
  '这个域名在本平台，开通后可以一键添加解析记录。':
    'This domain is held here; after activation the DNS records can be added in one click.',
  '这个域名在本平台，但现在不能一键添加解析；开通后页面上有记录表，照着手工添加。':
    'This domain is held here, but one-click DNS is not available right now. After activation, add the records by hand from the table on the page.',
  '这个域名不在本平台。开通后页面上有记录表，到你的域名服务商那里照着添加解析。':
    'This domain is not held here. After activation, add the records from the table on the page at your DNS provider.',
  '绑定后马上向服务商开通，到期时间从开通那天算（{n} 年）。如果服务商最后不接受这个域名，邮箱会退回「待绑定域名」，可以换一个再绑。':
    'Provisioning starts right after binding; the {n}-year term starts on activation. If the provider ends up rejecting the domain, the mailbox goes back to “Awaiting domain” and you can bind another one.',
  '换绑不收费，由服务商处理。成功后要给新域名重新添加解析记录，登录地址也会跟着更新。':
    'Changing the domain is free and handled by the provider. Afterwards, add the DNS records for the new domain; the sign-in URL changes too.',
  绑定并开通: 'Bind and activate',
  提交换绑: 'Submit change',
  先填要绑定的域名: 'Enter the domain to bind first',
  现在绑定的就是这个域名: 'This is the domain already bound',
  '没有查到结果，请稍后再试': 'No result. Please try again later.',
  '已提交开通，一般几分钟内完成，进度在操作记录里':
    'Submitted. It usually takes a few minutes; see Activity log for progress.',
  '换绑已提交，结果看操作记录':
    'Change submitted; see Activity log for the result',

  // ---- 重置管理员密码弹窗 ----
  重置管理员密码: 'Reset admin password',
  '新密码只显示这一次，平台不保存。请现在记下来；关掉以后看不到，只能再重置一次。':
    'The new password is shown only this once and is not stored. Note it down now; after closing it cannot be seen again, only reset.',
  '用这个账号和密码登录网页邮箱，在里面添加其他成员。登录后建议改成自己的密码。':
    'Sign in to webmail with this account and password to add members. Change it to your own password afterwards.',
  我已记下: 'I have noted it',
  '管理员账号 {account}': 'Admin account {account}',
  新密码怎么定: 'How to set the new password',
  平台生成: 'Generate for me',
  '随机密码，只显示一次': 'Random password, shown once',
  自己设: 'Set my own',
  '8 到 32 位，要有字母和数字': '8–32 characters with letters and digits',
  再填一次: 'Repeat',
  '不能有空格和中文。服务商可能还有自己的要求，不符合时会提示。':
    'No spaces or Chinese characters. The provider may have further rules; you will be told if they are not met.',
  '重置后原来的管理员密码立即失效。平台不保存邮箱密码，忘了只能再重置。':
    'The old admin password stops working immediately. We do not store mailbox passwords; a forgotten one can only be reset again.',
  生成新密码: 'Generate password',
  两次填的密码不一样: 'The two passwords do not match',
  管理员密码已重置: 'Admin password reset',

  // ---- 续费弹窗 ----
  企业邮箱续费: 'Renew business email',
  '{edition} · {n} 用户 · 到期 {day}': '{edition} · {n} users · expires {day}',
  已有变更在处理或待支付: 'A change is in progress or unpaid',
  '还没绑定域名，没有开通': 'No domain bound, not activated',
  续费邮箱: 'Mailboxes to renew',

  // ---- 升级版本弹窗 ----
  '现在是 {edition} · {n} 用户 · 到期 {day}':
    'Now {edition} · {n} users · expires {day}',
  升级到: 'Upgrade to',
  '只能升级，不能降回原来的版本。升级后续费按新版本的价格。':
    'Upgrades only; you cannot go back to the old plan. Renewals are priced at the new plan afterwards.',
  每用户差价: 'Difference per user',
  '应补差价（未用券）': 'Difference to pay (before coupon)',
  '这两个版本现在没有差价，不能在线升级。请':
    'There is no price difference between these plans right now, so they cannot be upgraded online. Please',
  '联系客服处理。': ' contact support.',

  // ---- 增加用户弹窗 ----
  '{edition} · 现在 {n} 用户 · 到期 {day}':
    '{edition} · {n} users now · expires {day}',
  '这个版本最多 {n} 个用户，已经到上限了。要更多用户可以升级版本或联系客服。':
    'This plan allows up to {n} users and the limit is reached. Upgrade the plan or contact support for more.',
  加几个用户: 'Users to add',
  减少: 'Decrease',
  增加: 'Increase',
  增加的用户数: 'Users to add',
  '最多还能加 {n} 个（上限 {max}）': 'Up to {n} more (limit {max})',
  '新增的用户和现有的一起到期，按剩余天数折算，不足一天按一天算。':
    'New users expire with the existing ones, prorated by remaining days (part of a day counts as a day).',
  加完以后: 'After adding',

  // ---- 购买邮箱 ----
  '按用户数和年限购买，可以和别的产品一起结算。域名可以先不填，买了以后再绑定。':
    'Priced by users and term; check out together with other products. The domain can be bound after purchase.',
  企业邮箱暂时没有开通: 'Business email is not available yet',
  '开通后可以在这里选购。': 'You can buy it here once it is available.',
  '买了以后只能升级，不能降级': 'upgrades only after purchase',
  '/ 用户 / 首年': '/ user / first year',
  '续费 ¥{price} / 用户 / 年': 'Renews at ¥{price} / user / yr',
  '以后可以升级到 {names}': 'Can upgrade to {names} later',
  '{n} 用户起': 'From {n} users',
  用户数和年限: 'Users and term',
  减少用户数: 'Fewer users',
  增加用户数: 'More users',
  '{min} 到 {max} 个': '{min} to {max}',
  '一个用户是一个邮箱账号。买了以后可以再加，按剩余时间折算；不能减少。':
    'One user is one mail account. You can add more later, prorated for the remaining time; the number cannot be reduced.',
  '首年每用户 ¥{first}，第 2 年起每用户每年 ¥{renew}。到期时间从开通那天算。':
    '¥{first} per user for the first year, then ¥{renew} per user per year. The term starts on activation.',
  '邮箱地址是「名字@域名」': 'addresses look like name@domain',
  以后再绑定: 'Bind later',
  '先买下来，绑定域名时才开通、才开始算时间':
    'Buy now; activation and the term start when you bind a domain',
  现在填域名: 'Enter the domain now',
  '付款后马上开通，到期时间从那时算':
    'Activated right after payment; the term starts then',
  '一般填主域名，不用带 www。域名要是你自己的：开通后要给它添加解析记录才能收发信。':
    'Usually the root domain, without www. It must be your own domain: mail only works after you add DNS records to it.',
  还没有域名可以先: ' No domain yet? You can',
  '，在本平台的域名能一键添加解析。':
    '; domains held here get DNS records in one click.',
  '{users} 用户 ×（首年 {first} + 续费 {renew} × {more}）':
    '{users} users × (first year {first} + renewal {renew} × {more})',
  '{users} 用户 ×（首年 {first}）': '{users} users × (first year {first})',
  首年优惠: 'First-year discount',
  '已省 ¥{amount}': '¥{amount} saved',
  '开通后不退款，请确认版本、用户数和年限。':
    'No refund after activation. Please confirm the plan, users and term.',
  '购物车里已有 {n} 个邮箱和 {m} 件其他商品，':
    'Your cart has {n} mailbox(es) and {m} other item(s). ',
  '购物车里已有 {n} 个邮箱，': 'Your cart has {n} mailbox(es). ',
  '结算时要登录。已有账号可以先':
    'Sign-in is required at checkout. Have an account? ',
  '「立即购买」会先放进购物车，再去结算。':
    '“Buy now” adds it to the cart, then goes to checkout.',
  '填上域名，或者选「以后再绑定」': 'Enter a domain, or choose “Bind later”',

  // ---- 操作记录 ----
  '开通、续费、加用户、升级、换绑域名这些交给服务商办的事，进度和结果都记在这里。':
    'Provisioning, renewals, user increases, upgrades and domain changes handled by the provider are tracked here.',
  绑定域名后开通: 'Activated once a domain is bound',
  还没有邮箱订单: 'No mailbox orders yet',
  '开通、续费、加用户、升级付款后，每个邮箱一行。':
    'After paying for provisioning, renewals, user increases or upgrades, each mailbox gets a line.',
  '加 {n} 个用户': 'Add {n} users',
  '升级到 {name}': 'Upgrade to {name}',
  '{users} 用户 · {years} 年': '{users} users · {years} yr',

  // ---- 和域名页面同一句的（域名的词表 en-domain.ts 里也有，英文一样；两边各留一份，谁先加载都行） ----
  '30 天内到期': 'Expiring in 30 days',
  '{name} 的自动续费': 'Auto-renew for {name}',
  '¥{price} / 年': '¥{price} / year',
  上次同步: 'Last synced',
  个: '',
  主机记录: 'Host',
  全选这一页: 'Select all on this page',
  全部操作: 'All actions',
  全部状态: 'All statuses',
  关自动续费: 'Turn off auto-renew',
  再试一次: 'Try again',
  '到期前自动续 1 年，从余额扣款':
    'Renews for 1 year before expiry, paid from balance',
  到期要自己续费: 'You renew it yourself at expiry',
  去结算: 'Checkout',
  完成时间: 'Finished',
  实付: 'Paid',
  已关自动续费: 'auto-renew off',
  已开启: 'On',
  已开自动续费: 'auto-renew on',
  '已退回余额 ¥{amount}': '¥{amount} refunded to balance',
  '已选 {n} 个': '{n} selected',
  '平台正在处理，不用重新下单': 'We are handling it; no need to order again',
  开启: 'Turn on',
  '开启后，到期前系统自动续 1 年，从余额扣款。余额不够时不会续费，会发提醒，第二天再试。':
    'When on, the domain is renewed for 1 year before expiry, paid from your balance. If the balance is short it is not renewed; you get a reminder and it retries the next day.',
  开自动续费: 'Turn on auto-renew',
  按域名或订单号搜索: 'Search by domain or order no.',
  '按域名搜索，回车确认': 'Search by domain, press Enter',
  按操作筛选: 'Filter by action',
  按状态筛选: 'Filter by status',
  按自动续费筛选: 'Filter by auto-renew',
  操作正在处理: 'operation(s) in progress',
  暂时不能续费: 'Cannot be renewed for now',
  暂时没有: 'Not available',
  检查: 'Check',
  概要: 'Summary',
  没开自动续费: 'Auto-renew off',
  没有设置成功: 'Could not change the setting',
  测试环境: 'Test mode',
  状态分布: 'By status',
  现在的状态不能续费: 'Cannot be renewed in its current status',
  看进度: 'Progress',
  结算付款: 'Check out and pay',
  续几年: 'Years',
  '续费后的到期时间不能超过 10 年，超出时会提示。':
    'The new expiry cannot be more than 10 years away; you will be told if it is.',
  '自动续费：全部': 'Auto-renew: all',
  解析记录: 'DNS records',
  '订单 {no}': 'Order {no}',
  订单明细: 'Order items',
  记录值: 'Value',
  '购物车里还有 {n} 件其他商品，会一起结算。':
    '{n} other item(s) in the cart will be checked out together.',
  '还有 {n} 天': '{n} day(s) left',
  '这个筛选下没有记录。': 'Nothing matches this filter.',
  需要留意: 'Needs attention',
};

export default en;

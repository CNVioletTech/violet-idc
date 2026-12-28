/**
 * 选购（views/shop）的英文词条：选购目录、配置商品、购物车，和它们共用的配置逻辑（use-configure.ts）。
 * 付款、开通结果、访客版配置页和几段共用文案的词条在本文件后半段。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差）；由 console/i18n.ts 按 glob 加载，选了英文才加载。
 * 后台配的商品名、规格名、分类名、线路名、增值服务名不翻。
 * 接口文件里的常量（api/shop.ts 的 CYCLES、PLACEMENT_REASON）留着中文原文，显示时包 t()，词条也在这里。
 */
const en: Record<string, string> = {
  // ---- 选购目录（catalog.vue） ----
  搜索商品: 'Search products',
  搜索商品名称: 'Search by product name',
  地区: 'Region',
  // 前面带一个空格：页面上紧跟在价格后面（¥50.00/mo and up）
  起: ' and up',
  价格见配置页: 'See price when configuring',
  去配置: 'Configure',
  '还没有上架的商品，请联系客服。':
    'No products on sale yet. Please contact support.',
  '没有找到「{keyword}」。换个词，或者清空搜索。':
    'Nothing found for "{keyword}". Try another word or clear the search.',

  // ---- 周期和单位（api/shop.ts 的 CYCLES、cycleUnit） ----
  '1 个月': '1 month',
  '3 个月': '3 months',
  '6 个月': '6 months',
  '1 年': '1 year',
  季: 'qtr',
  年: 'yr',
  小时: 'hr',

  // ---- 配置商品（configure.vue） ----
  这个商品不存在或已下架: 'This product does not exist or is off sale',
  回到选购产品: 'Back to products',
  这个商品暂不可购买: 'This product is not available for purchase right now',
  '这个商品暂不可购买，不能加入购物车或下单。':
    'This product is not available right now. It cannot be added to the cart or ordered.',
  看看其它商品: 'Browse other products',
  '登录前选好的配置已经带回来了，价格按你的会员等级重新算过。密码这类内容没有保存，要重新填。':
    'The configuration you picked before signing in is back, repriced for your membership level. Passwords were not kept; enter them again.',
  '登录前选好的配置已经带回来了，价格按你的账号重新算过。密码这类内容没有保存，要重新填。':
    'The configuration you picked before signing in is back, repriced for your account. Passwords were not kept; enter them again.',
  '线路和登录前选的不一样了，见下面的说明。':
    'The route differs from what you picked before signing in. See the note below.',
  地域与线路: 'Region & route',
  '线路信息没有取到，暂时不能加入购物车或下单。':
    'Route information failed to load, so you cannot add to cart or order yet.',
  '这个商品暂时没有可选的线路，请联系客服。':
    'This product has no routes available right now. Please contact support.',
  可用区: 'Zone',
  暂无可售: 'Not on sale',
  售罄: 'Sold out',
  停售: 'Discontinued',
  暂不可售: 'Unavailable',
  '{name}：{reason}': '{name}: {reason}',
  '这个可用区现在没有能买的线路，换一个可用区看看。':
    'No route can be bought in this zone right now. Try another zone.',
  '购买后不能更换地域和线路，选离你的用户近的。':
    'Region and route cannot be changed after purchase. Pick the one closest to your users.',
  '这个商品或所选可用区要求先完成实名认证，没认证的付款前会被拦下。':
    'This product or zone requires identity verification first. Unverified accounts are stopped before payment.',
  '购买后不能更换地域，选离你的用户近的。':
    'The region cannot be changed after purchase. Pick the one closest to your users.',
  规格: 'Specs',
  '{n} 个版本': '{n} versions',
  '减少{name}': 'Decrease {name}',
  '增加{name}': 'Increase {name}',
  '可选 {min} 到 {max}，每次 {step}': '{min} to {max}, in steps of {step}',
  '可选 {min} 到 {max}': '{min} to {max}',
  '可选 {min}，每次 {step}': 'From {min}, in steps of {step}',
  '可选 {min}': 'From {min}',
  系统与登录: 'System & login',
  操作系统: 'Operating system',
  版本: 'Version',
  留空自动生成: 'Leave blank to auto-generate',
  增值服务: 'Add-ons',
  '（必选）': ' (required)',
  一次: 'one-time',
  每周期: 'per term',
  购买量: 'Term & quantity',
  时长: 'Term',
  '这个商品暂时没有可买的周期，请联系客服。':
    'This product has no terms on sale right now. Please contact support.',
  数量: 'Quantity',
  期数: 'Terms',
  减少期数: 'Decrease terms',
  '× {n} 期，只开 1 台': '× {n} terms, 1 instance only',
  '每次下单固定开 1 台；想一次多付几期，买完可在续费里续多期。':
    'Each order provisions 1 instance. To prepay multiple terms, renew after purchase.',
  减少数量: 'Decrease quantity',
  增加数量: 'Increase quantity',
  '最多 {n}': 'Max {n}',
  配置概要: 'Summary',
  未选: 'Not selected',
  系统: 'OS',
  已填写: 'Entered',
  自动生成: 'Auto-generated',
  未填写: 'Not entered',
  费用明细: 'Charges',
  合计: 'Total',
  '原价 ¥{price}，已省 ¥{saved}': 'Was ¥{price}, you save ¥{saved}',
  保存到购物车: 'Save to cart',
  加入购物车: 'Add to cart',
  立即购买: 'Buy now',

  // ---- 配置逻辑里的提示（use-configure.ts，访客版配置页也用） ----
  '原来选的线路「{old}」现在不能买了，已换成「{now}」，价格和配置可能不一样，请确认后再提交。':
    'The route you picked ("{old}") can no longer be bought. Switched to "{now}". Price and specs may differ; please check before submitting.',
  '原来选的线路现在不能买了，已换成「{now}」，价格和配置可能不一样，请确认后再提交。':
    'The route you picked can no longer be bought. Switched to "{now}". Price and specs may differ; please check before submitting.',
  '原来选的线路「{old}」现在不能买了，请重新选一条线路。':
    'The route you picked ("{old}") can no longer be bought. Please pick another.',
  '原来选的线路现在不能买了，请重新选一条线路。':
    'The route you picked can no longer be bought. Please pick another.',
  '线路信息没能刷新，请稍后再试，或刷新页面后重新选择':
    'Could not refresh routes. Try again later, or reload the page and pick again.',
  '已按这款商品的配置组合规则调整：{list}':
    'Adjusted to fit this product’s configuration rules: {list}',
  暂时算不出价格: 'Price is unavailable right now',
  基础配置: 'Base configuration',
  '线路信息没有取到，暂时不能提交。请点「重试」，取到后再继续':
    'Could not load routes, so you cannot submit yet. Click Retry and continue once they load.',
  '这个商品暂时没有可买的线路，请联系客服':
    'No route can be bought for this product right now. Please contact support.',
  请选择线路: 'Please pick a route',
  '这条线路{reason}，请换一条': 'This route is {reason}. Please pick another.',
  '请选择{name}': 'Please select {name}',
  请选择操作系统: 'Please select an operating system',
  '请填写{name}': 'Please enter {name}',
  '这个商品暂时没有可买的周期，请联系客服':
    'No billing term is available for this product right now. Please contact support.',
  '价格还没算出来，请稍等': 'Still calculating the price. Please wait.',
  '配置刚改动，价格已更新，请确认后再点一次':
    'Your selection just changed and the price has updated. Check the new price and click again.',
  配置已更新: 'Configuration updated',
  '已加入购物车，可以继续选购': 'Added to cart. You can keep shopping.',

  // ---- 购物车（cart.vue） ----
  '车里的商品、域名和企业邮箱一起结算，生成一张订单':
    'Products, domains and business email in the cart are checked out together as one order',
  '车里的商品和域名一起结算，生成一张订单':
    'Products and domains in the cart are checked out together as one order',
  '车里的商品和企业邮箱一起结算，生成一张订单':
    'Products and business email in the cart are checked out together as one order',
  '车里的商品一起结算，生成一张订单':
    'Everything in the cart is checked out together as one order',
  '这台电脑上还有 {n} 件登录前选的商品，没有放进这个账号的购物车。':
    '{n} item(s) picked on this computer before signing in are not in this account’s cart yet.',
  加进来: 'Add them',
  不要了: 'Discard',
  小计: 'Subtotal',
  不能购买: 'Unavailable',
  '线路：{place}': 'Route: {place}',
  '增值服务：{names}': 'Add-ons: {names}',
  修改配置: 'Edit configuration',
  换线路: 'Change route',
  按量: 'Pay-as-you-go',
  '商品 #{id}': 'Product #{id}',
  所选线路已不在选购页上: 'The selected route is no longer offered',
  '减少 {name} 的期数': 'Decrease terms of {name}',
  '减少 {name} 的数量': 'Decrease quantity of {name}',
  '{name} 的数量': 'Quantity of {name}',
  '增加 {name} 的数量': 'Increase quantity of {name}',
  '把 {name} 移出购物车': 'Remove {name} from cart',
  测试后缀: 'Test TLD',
  '{reason}，请移出购物车': '{reason}. Please remove it from the cart.',
  这个域名现在不能购买: 'This domain cannot be bought right now',
  '转入，含续费 1 年': 'Transfer in, includes 1-year renewal',
  新注册: 'New registration',
  '新注册，续费 ¥{price} 每年': 'New registration, renews at ¥{price}/yr',
  '{name} 的注册年限': 'Registration term of {name}',
  '{n} 个': '{n}',
  测试版本: 'Test plan',
  开通后不退款: 'No refund after activation',
  '{reason}，请改域名或移出购物车':
    '{reason}. Change the domain or remove it from the cart.',
  这个邮箱现在不能购买: 'This mailbox plan cannot be bought right now',
  '还没填，买了以后再绑定': 'not set, link one after purchase',
  '域名 {domain}；首年 ¥{first} / 用户，续费 ¥{renew} / 用户 / 年':
    'Domain {domain}; first year ¥{first}/user, renews at ¥{renew}/user/yr',
  '域名 {domain}': 'Domain {domain}',
  '{name} 的域名': 'Domain for {name}',
  'example.com，不填就以后再绑定': 'example.com, or leave blank to link later',
  改域名: 'Change domain',
  填域名: 'Set domain',
  先不填域名: 'Skip domain for now',
  '{name} 的年限': 'Term of {name}',
  '减少 {name} 的用户数': 'Decrease users of {name}',
  '{name} 的用户数': 'Users of {name}',
  '增加 {name} 的用户数': 'Increase users of {name}',
  用户: 'users',
  '域名格式不对，要写成 example.com 这样':
    'Invalid domain. Write it like example.com.',
  购物车是空的: 'Your cart is empty',
  '去选一款产品，配置好之后可以加入购物车一起结算。':
    'Pick a product, configure it, and add it to the cart to check out together.',
  购买企业邮箱: 'Buy business email',
  域名设置: 'Domain settings',
  这一单的域名共用一份: 'shared by all domains in this order',
  '域名持有人（信息模板）': 'Registrant (contact template)',
  '还没有审核通过的信息模板，域名暂时不能结算，会留在购物车里。':
    'No approved contact template yet. Domains cannot be checked out for now and will stay in the cart.',
  去看审核进度: 'Check review status',
  去建信息模板: 'Create a contact template',
  实名已通过: 'verified',
  '已用于 {n} 个域名': 'used by {n} domain(s)',
  新建信息模板: 'New contact template',
  'DNS 服务器': 'Name servers',
  '注册商默认 DNS': 'Registrar default DNS',
  注册后可在域名详情里修改: 'Can be changed later on the domain page',
  自定义: 'Custom',
  '填 2 到 8 个 DNS 服务器地址': 'Enter 2 to 8 name servers',
  '一行一个，如': 'One per line, e.g.',
  '到期前自动续费 1 年，从余额扣款':
    'Auto-renew for 1 year before expiry, paid from balance',
  '还没有审核通过的信息模板，域名暂时不能结算。可以先建模板，或者把域名移出购物车、先结算其他商品。':
    'No approved contact template yet, so domains cannot be checked out. Create a profile first, or remove the domains and check out the rest.',
  请选择域名持有人: 'Please pick a registrant',
  企业邮箱设置: 'Business email settings',
  这一单的邮箱共用一份: 'shared by all mailboxes in this order',
  '开通后不退款。': 'No refund after activation.',
  '填了域名的邮箱付款后马上开通；没填域名的付款后是「待绑定域名」，到邮箱列表里绑定域名后才开通，到期时间从开通那天算。':
    'Mailboxes with a domain are activated right after payment. Those without one stay as "awaiting domain" until you link a domain in the mailbox list; the term starts on activation.',
  结算: 'Checkout',
  商品合计: 'Items total',
  '其中域名 {n} 个': 'incl. {n} domain(s)',
  '其中企业邮箱 {n} 个': 'incl. {n} business email plan(s)',
  '现在是访客价。登录后按你的会员等级重新计价，有优惠券也在登录后填。':
    'These are guest prices. After signing in, prices follow your membership level, and coupons are entered then.',
  '现在是访客价。登录后按你的账号重新计价，有优惠券也在登录后填。':
    'These are guest prices. After signing in, prices follow your account, and coupons are entered then.',
  '域名的持有人和 DNS 在登录后结算时选。':
    'Registrant and DNS for domains are chosen at checkout after signing in.',
  登录后结算: 'Sign in to check out',
  '还没有账号？': 'No account yet? ',
  注册一个: 'Sign up',
  '，车里的商品会保留。': '. Your cart will be kept.',
  优惠券码: 'Coupon code',
  '有券码就填，没有留空': 'Enter a code if you have one',
  '券的抵扣在提交订单时计算，应付金额以下一步为准。':
    'Coupon discounts are applied when the order is submitted; the next step shows the final amount. ',
  '优惠券一般不抵扣域名，除非券上写明适用于域名。':
    'Coupons usually do not apply to domains unless the coupon says so. ',
  '企业邮箱也一样，券上写明适用于企业邮箱才抵扣。':
    'Same for business email: only coupons that say so apply.',
  '应付（未用券）': 'Payable (before coupon)',
  '我已阅读并同意《服务协议》': 'I have read and agree to the Terms of Service',
  '我已阅读并同意《服务协议》；域名注册成功后不可退款':
    'I have read and agree to the Terms of Service; registered domains are non-refundable',
  '我已了解：企业邮箱开通后不退款':
    'I understand: business email is non-refundable after activation',
  提交订单: 'Place order',
  '余额 ¥{balance}，不够的部分下一步可以在线支付。':
    'Balance ¥{balance}. The rest can be paid online in the next step.',
  '余额 ¥{balance}。': 'Balance ¥{balance}.',
  '加进来 {n} 件，其余的商品已经不能购买':
    'Added {n} item(s). The rest can no longer be bought.',
  '这些商品已经不能购买，没有加进来':
    'These items can no longer be bought and were not added',
  '有商品已经不能购买，请先移出购物车':
    'Some items can no longer be bought. Remove them from the cart first.',
  '{message}。下面标出了是哪一行：删掉它，或者点「换线路」重新选一条后再结算。':
    '{message}. The affected line is marked below: remove it, or click "Change route" to pick another, then check out.',
  '车里有一行记下的可用区已经不存在了，这次没有提交。下面标出了是哪一行：把它移出购物车，重新选购后再结算。':
    'One line in the cart refers to a zone that no longer exists, so nothing was submitted. It is marked below: remove it, pick the product again, then check out.',

  // =====================================================================
  // 后半段：支付订单（views/shop/pay.vue）、开通结果（pay-result.vue）、访客配置页（guest-configure.vue）、
  // 访客外壳（layouts/guest.vue），以及几页共用的三段话：扫码框怎么扫（console/pay-action.ts）、
  // 线下付款被驳回（offline-rejected.ts）、线路拦下购买 / 续费 / 变配的原因（route-text.ts）
  // =====================================================================
  // ---- 扫码框怎么扫（console/pay-action.ts 的 scanGuide） ----
  支付宝: 'Alipay',
  微信: 'WeChat',
  '{name}扫码支付': 'Pay with {name} QR code',
  扫码支付: 'Pay by QR code',
  '打开手机{name}，用「扫一扫」扫上面的二维码完成付款。':
    'Open {name} on your phone and use Scan to scan the QR code above.',
  '用手机扫上面的二维码完成付款。':
    'Scan the QR code above with your phone to pay.',
  '手机浏览器里不能直接打开支付应用付款。':
    'A mobile browser cannot open the payment app directly.',
  '请截图后用支付应用的「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页，用手机扫码。':
    'Take a screenshot, then use Scan in your payment app and pick the screenshot from your album. Or open this page on a computer and scan it with your phone.',
  '长按上面的二维码，选「识别图中二维码」完成付款。':
    'Long-press the QR code above and choose "Extract QR code" to pay.',
  '识别不了的话，请截图后打开微信「扫一扫」，从相册选这张截图；也可以在电脑上打开本页用手机{name}扫，或者让另一台手机的{name}来扫这个码。':
    'If that does not work, take a screenshot, open Scan in WeChat and pick the screenshot from your album. Or open this page on a computer and scan it with {name} on your phone, or scan it with {name} on another phone.',
  '点下面的「打开支付宝付款」，在支付宝里完成付款。':
    'Tap "Open Alipay to pay" below and finish the payment in Alipay.',
  '打不开的话，请截图后打开支付宝「扫一扫」，从相册选这张截图；也可以在电脑上打开本页用手机{name}扫，或者让另一台手机的{name}来扫这个码。':
    'If it does not open, take a screenshot, open Scan in Alipay and pick the screenshot from your album. Or open this page on a computer and scan it with {name} on your phone, or scan it with {name} on another phone.',
  '微信里不能直接打开{name}付款。': 'WeChat cannot open {name} directly.',
  '手机浏览器里不能直接打开{name}付款。':
    'A mobile browser cannot open {name} directly.',
  '请截图后打开{name}「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页用手机{name}扫，或者让另一台手机的{name}来扫这个码。':
    'Take a screenshot, open Scan in {name} and pick the screenshot from your album. Or open this page on a computer and scan it with {name} on your phone, or scan it with {name} on another phone.',

  // ---- 线下付款被驳回（console/offline-rejected.ts） ----
  线下付款: 'offline payment',
  '线下付款（{detail}）': 'offline payment ({detail})',
  '您提交的{payment}已被驳回：{reason}。可以重新付款，或联系客服。':
    'Your {payment} was rejected: {reason}. You can pay again or contact support.',
  '您提交的{payment}已被驳回。可以重新付款，或联系客服。':
    'Your {payment} was rejected. You can pay again or contact support.',
  '您提交的{payment}已被驳回：{reason}。这张订单已取消，还需要的话请重新下单，或联系客服。':
    'Your {payment} was rejected: {reason}. This order has been cancelled. Place a new order if you still need it, or contact support.',
  '您提交的{payment}已被驳回。这张订单已取消，还需要的话请重新下单，或联系客服。':
    'Your {payment} was rejected. This order has been cancelled. Place a new order if you still need it, or contact support.',

  // ---- 线路拦下购买（console/route-text.ts 的 ROUTE_UNAVAILABLE、cartLineWhy） ----
  '这个商品要选线路，请点「换线路」重新选':
    'This product needs a route. Click "Change route" to pick one.',
  '这条线路已经不卖这个商品了，请换一条线路':
    'This route no longer sells this product. Pick another route.',
  '这条线路已停用，请换一条线路': 'This route is disabled. Pick another route.',
  '这条线路已停止新购，请换一条线路':
    'This route no longer accepts new orders. Pick another route.',
  '这条线路不对你开放，请换一条线路':
    'This route is not available to you. Pick another route.',
  '这条线路所在的可用区暂不能购买，请换一条线路':
    'The zone of this route is not on sale right now. Pick another route.',
  '所选可用区和线路对不上，请重新选':
    'The selected zone and route do not match. Please choose again.',
  '这个商品暂时不能下单，请联系客服':
    'This product cannot be ordered right now. Please contact support.',
  '这一行记下的可用区已经不存在了，不能结算。请把它移出购物车，重新选购后再加进来':
    'The zone saved with this item no longer exists, so it cannot be checked out. Remove it from the cart and add it again.',

  // ---- 线路拦下续费 / 变配（route-text.ts 的 routeBlockOf、changeBlockOf） ----
  '这条线路暂停了续费：不能在这里续费，开着的自动续费到期也不会扣费。需要继续使用请联系客服。':
    'Renewal is paused on this route: you cannot renew here, and auto-renew will not charge at expiry. Contact support to keep using the service.',
  '这条线路暂停了升级，暂时不能升级配置；降低配置不受影响。需要更高配置请联系客服。':
    'Upgrades are paused on this route. Downgrades still work. Contact support if you need a higher configuration.',
  '线路决定的配置（如线路本身）不能在这里改，换线路暂时不支持。':
    'Settings fixed by the route (such as the route itself) cannot be changed here. Switching routes is not supported yet.',
  要换去的这条线路不在这个商品现在可以选的线路里:
    'the target route is not among the routes this product currently offers',
  要换去的这条线路已停用: 'the target route is disabled',
  要换去的这条线路已停止新购: 'the target route no longer accepts new orders',
  要换去的这条线路不对你开放: 'the target route is not available to you',
  要换去的这条线路所在的可用区暂时不能购买:
    'the zone of the target route is not on sale right now',
  要换去的这条线路暂时不能开通:
    'the target route cannot be provisioned right now',
  '新选的值对应不到这个商品的线路（或者对应到不止一条）':
    'the new value matches no route of this product (or more than one)',
  要换去的这条线路暂停了升级: 'upgrades are paused on the target route',
  '这次改动被实例所在线路的设置拦下了。请把由线路决定的配置改回原来的值再试，或联系客服。':
    'This change was blocked by the settings of the instance route. Set the route-fixed options back to their original values and try again, or contact support.',
  '这台实例是在商品启用线路之前买的，还没有归到线路上。把线路这类由线路决定的配置改成新的值，等于换到另一条线路，要按新购来判断：{why}。请把这一项改回原来的值，其余配置可以照常调整；确实要换线路请联系客服。':
    'This instance was bought before the product started using routes and is not assigned to one yet. Changing a route-fixed option means moving to another route, which is checked like a new purchase: {why}. Set that option back to its original value; other options can still be changed. Contact support if you do need to switch routes.',

  // ---- 访客外壳（layouts/guest.vue） ----
  登录: 'Log in',
  全部商品: 'All products',
  '现在显示的是访客价，': 'These are guest prices. ',
  后按你的会员等级计价: ' to see prices for your membership level',
  后按你的账号计价: ' to see prices for your account',

  // ---- 支付订单（views/shop/pay.vue） ----
  '余额不够付这张订单，请先充值或换一种支付方式':
    'Your balance does not cover this order. Top up first or choose another payment method.',
  '这次支付没有发起成功，请重新点击支付，或者换一种支付方式':
    'The payment did not start. Click Pay again or choose another payment method.',
  '线下付款，人工确认后开通':
    'Offline payment, provisioned after manual confirmation',
  '微信里打不开支付宝，点支付后按提示换到浏览器里付款':
    'Alipay cannot open inside WeChat. Click Pay, then follow the prompt to pay in a browser.',
  '{way}，付完自动开通': '{way}; provisioned automatically once paid',
  '用微信扫码付款，付完自动开通':
    'Scan with WeChat to pay; provisioned automatically once paid',
  跳转到支付页面完成付款: 'Redirects to the payment page',
  '已提交，等待确认收款': 'Submitted. Waiting for payment confirmation',
  '这种支付方式需要人工核对到账，确认后自动开通。':
    'This payment method is checked manually. Your order is provisioned once the payment is confirmed.',
  查看订单: 'View order',
  应付金额: 'Amount due',
  '这张订单已经关闭（超时未付或已取消），请重新下单。':
    'This order is closed (timed out or cancelled). Please place a new order.',
  '付款后本页会自动跳到开通结果，不用手动刷新。':
    'This page moves to the provisioning result automatically after payment. No need to refresh.',
  换一种支付方式: 'Change payment method',
  稍后再付: 'Pay later',
  余额支付: 'Pay with balance',
  '可用 ¥{amount}': '¥{amount} available',
  '还差 ¥{amount}': '¥{amount} short',
  '余额不够。可以': 'Insufficient balance. You can ',
  先充值: 'top up first',
  或者换一种支付方式: 'or choose another payment method',
  '确认支付 ¥{amount}': 'Pay ¥{amount}',
  没有找到这张待支付订单: 'Unpaid order not found',
  '它可能已经付过、已取消，或者超时关闭了。':
    'It may have been paid, cancelled, or closed after timing out.',
  查看我的订单: 'View my orders',
  回到机器详情: 'Back to the instance',
  '这张订单不能再付款了，请取消后重新下单':
    'This order can no longer be paid. Cancel it and place a new one.',
  '这台机器的另一张订单还在处理，请过一两分钟再付':
    'Another order for this instance is still being processed. Try again in a minute or two.',
  // 2.6.3.1 A1、A2：换了付款方式，上一笔还在确认中（60712）；点支付时订单已经付清（110007）
  付款提示: 'Payment notice',
  '上一笔付款还在确认中，请稍后再试，或继续用原来的方式付款':
    'Your previous payment is still being confirmed. Try again later, or continue with the original payment method.',
  // 原来的方式选不了、只给「稍后再试」时（文案定稿第五批 N4）
  '上一笔付款还在确认中，请稍后再试':
    'Your previous payment is still being confirmed. Please try again later.',
  继续用原来的方式: 'Use the original method',
  稍后再试: 'Try again later',
  '这张订单已经付过了，正在打开开通结果':
    'This order has already been paid. Opening the activation status page.',

  // ---- 开通结果（views/shop/pay-result.vue） ----
  '付款成功，域名和企业邮箱正在处理':
    'Payment received. Domains and mailboxes are being processed',
  '付款成功，域名正在提交注册商':
    'Payment received. Domains are being submitted to the registrar',
  '付款成功，邮箱等你绑定域名':
    'Payment received. Bind a domain to activate your mailbox',
  '付款成功，企业邮箱正在处理':
    'Payment received. Mailboxes are being processed',
  这张订单已退款: 'This order has been refunded',
  这张订单已关闭: 'This order is closed',
  '付款成功，需要工作人员处理': 'Payment received. Our staff will handle it',
  没有开通成功: 'Provisioning failed',
  正在确认付款结果: 'Confirming your payment',
  '付款成功，开通比平常慢一些':
    'Payment received. Provisioning is slower than usual',
  '付款成功，已开好 {ready} 台，还有 {pending} 台在开通':
    'Payment received. {ready} ready, {pending} still provisioning',
  '付款成功，正在为你开通': 'Payment received. Provisioning now',
  '开通完成，可以开始用了': 'All set. Ready to use',
  付款成功: 'Payment received',
  实例列表: 'the instance list',
  '开通中（已等 3 分钟）': 'Provisioning (3 min so far)',
  '开通中 {ready} / {n}': 'Provisioning {ready} / {n}',
  确认付款: 'Confirming payment',
  已付款: 'Paid',
  已开通: 'Ready',
  '磁盘 / 带宽': 'Disk / bandwidth',
  '到期 {date}': 'Expires {date}',
  '这张订单不会再开通。有疑问可以提交工单。':
    'This order will not be provisioned. Open a ticket if you have questions.',
  '上游暂时开不出来，已经交给工作人员处理，我们会尽快联系你。':
    'The upstream cannot provision it right now. Our staff are on it and will contact you soon.',
  '没开通成功的部分款项会自动退回余额，可以在收支明细里查看。':
    'The amount for anything that failed is refunded to your balance automatically. See Transactions.',
  '还没收到支付渠道的付款结果。如果已经付过，稍等几分钟再刷新；没付的话可以回收银台继续付款。':
    'No result from the payment channel yet. If you have paid, refresh in a few minutes. If not, go back to checkout to pay.',
  '支付渠道正在通知付款结果，一般几秒钟就好，这个页面会自己刷新。':
    'The payment channel is reporting the result. It usually takes a few seconds and this page refreshes by itself.',
  '不用一直等在这里：开好以后会发站内信通知你，在{list}里也能看到。超过 30 分钟还没开好，可以提交工单。':
    'No need to wait here. You will get a message when it is ready, and you can find it in {list}. Open a ticket if it is still not ready after 30 minutes.',
  '一般 1–3 分钟开好。这个页面会自己刷新，也可以先离开，开好以后在{list}里能看到。':
    'Usually ready in 1–3 minutes. This page refreshes by itself. You can leave and find it later in {list}.',
  '登录用户名和密码在「查看登录信息」里；也可以直接进实例，用网页远程登录。':
    'The login user and password are under "Login info". You can also open the instance and log in from the browser.',
  没有找到这张订单: 'Order not found',
  '不在你的订单里，可能地址不完整。':
    'is not among your orders. The link may be incomplete.',
  去实例列表: 'Go to instances',
  回收银台: 'Back to checkout',
  这次开通的实例: 'Instances in this order',
  '{n} 台': '{n}',
  'IP 地址': 'IP address',
  开好后显示: 'Shown when ready',
  '正在开通，开好后在实例里能看到详情':
    'Provisioning. Details appear in the instance when ready.',
  查看登录信息: 'Login info',
  进入实例: 'Open instance',
  '正在建实例，马上就好……': 'Creating instances, almost there…',
  这张订单里的服务: 'Services in this order',
  '域名 · {n} 个': 'Domains · {n}',
  '各自提交注册商，一般几分钟内出结果。个别没成功的只退那一个，退回余额。':
    'Each one is submitted to the registrar and usually finishes within minutes. Only the ones that fail are refunded, to your balance.',
  看处理进度: 'View progress',
  我的域名: 'My domains',
  '企业邮箱 · {n} 个': 'Mailboxes · {n}',
  '{n} 个企业邮箱正在向服务商开通，一般几分钟内完成。没开通成功的自动退回余额。':
    '{n} mailbox(es) are being provisioned with the provider, usually within minutes. Anything that fails is refunded to your balance.',
  '{n} 个企业邮箱还没填域名：到邮箱列表里绑定域名后才开通，到期时间从开通那天算。':
    '{n} mailbox(es) have no domain yet. They are provisioned after you bind a domain in the mailbox list; the term starts on that day.',
  '企业邮箱的续费、加用户或升级正在提交服务商，没成功的自动退回余额。':
    'Mailbox renewals, added users or upgrades are being submitted to the provider. Anything that fails is refunded to your balance.',
  去绑定域名: 'Bind domain',
  我的邮箱: 'My mailboxes',
  接下来: 'Next steps',
  开启自动续费: 'Turn on auto-renew',
  '到期前自动从余额扣款，不怕忘了续费':
    'Charged from your balance before expiry, so you never forget to renew',
  去开启: 'Turn on',
  绑定手机号: 'Bind phone number',
  到期前用短信提醒你: 'Get an SMS reminder before expiry',
  去绑定: 'Bind',
  '怎么远程登录、重装系统、开防火墙':
    'Remote login, reinstalling the OS, firewall rules',
  常见问题和使用说明: 'FAQs and guides',
  继续选购: 'Keep shopping',

  // ---- 访客配置页（views/shop/guest-configure.vue） ----
  首页: 'Home',
  '，不能加入购物车或下单。': '. It cannot be added to the cart or ordered.',
  '后按你的会员等级计价，还能用优惠券。':
    ' to see prices for your membership level and use coupons.',
  '后按你的账号计价，还能用优惠券。':
    ' to see prices for your account and use coupons.',
  '这个商品或所选可用区要求先完成实名认证，登录后付款前要先认证。':
    'This product or zone requires identity verification. You will need to verify after logging in, before paying.',
  '{name}，直接输入': '{name}, type a value',
  '可选 {min} 到 {max} {unit}': '{min} to {max} {unit}',
  '可选 {min} {unit}': 'From {min} {unit}',
  '，每次 {n}': ', in steps of {n}',
  购买时长: 'Term',
  配置清单: 'Summary',
  时长与数量: 'Term & quantity',
  '下一步需要登录或注册，选好的配置会保留':
    'The next step needs you to log in or sign up. Your selection is kept.',
  产品优势: 'Why choose it',
  规格与价格: 'Specs & pricing',
  价格: 'Price',
  '¥{price}/{unit} 起': 'From ¥{price}/{unit}',
  '¥{price} 起': 'From ¥{price}',
  常见问题: 'FAQ',
  暂不可购买: 'Unavailable',
};

export default en;

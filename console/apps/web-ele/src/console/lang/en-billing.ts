/**
 * 客户控制台「费用中心」（views/billing 下各页和 parts 里的弹窗、付款小组件）的英文词条。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差，带 {占位符} 的整句也是）；
 * 中文下不查词表，按原文显示。由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 通用词（取消、保存、操作、状态……）在 en-common.ts，菜单标题（充值、订单管理、账单管理……）在 en-shell.ts，
 * 到期提示、计费方式、实例状态这些和实例页共用的在 en-instance.ts，这里不重复。
 *
 * 用词：订单 Order、账单 Bill、发票 Invoice、抬头 Invoice title、充值 Top up、续费 Renew、
 * 升配 Upgrade、降配 Downgrade、余额预警 Balance alert。
 * `#/api/billing.ts` 里的状态表、类型表（ORDER_STATUS、TXN_TYPE……）留着中文原文，显示时过 t()，词条也在这里。
 */
const en: Record<string, string> = {
  // ---- 费用总览 ----
  费用总览: 'Billing overview',
  没有设置余额预警: 'No balance alert set',
  '低于 ¥{amount} 时提醒': 'Alert below ¥{amount}',
  '低于 ¥{amount} 时提醒（平台默认）':
    'Alert below ¥{amount} (platform default)',
  设置: 'Set',
  待支付订单: 'Unpaid orders',
  本月消费: 'Spent this month',
  '本月还没有账单。': 'No bills this month yet.',
  最近订单: 'Recent orders',
  最近收支: 'Recent transactions',
  '{type}：{name}': '{type}: {name}',
  多件商品: 'Multiple items',
  '还没有订单。': 'No orders yet.',
  '还没有收支记录。': 'No transactions yet.',

  // ---- 余额预警弹窗 ----
  余额预警: 'Balance alert',
  不提醒: 'No alert',
  请填金额: 'Enter an amount',
  '金额要是不小于 0 的数，最多两位小数':
    'Enter a number of 0 or more, with up to two decimal places',
  '金额不能超过 9,999,999,999.99': 'The amount cannot exceed 9,999,999,999.99',
  余额预警已保存: 'Balance alert saved',
  '你的子账号角色不能修改余额预警，请联系主账号或管理员修改。':
    'Your member role cannot change the balance alert. Ask the account owner or an admin.',
  '保存没成功，请稍后再试': 'Could not save. Please try again later.',
  现在的设置: 'Current setting',
  提醒金额: 'Alert amount',
  自己设金额: 'Custom amount',
  用平台默认值: 'Platform default',
  可用余额低于多少元时提醒: 'Alert me when the balance falls below',
  '比如 100': 'e.g. 100',
  '填 0 等于不单独设置，会用平台默认值：{text}。':
    '0 means no custom amount; the platform default applies: {text}.',
  '不小于 0，最多两位小数。平台默认：{text}。':
    '0 or more, up to two decimal places. Platform default: {text}.',
  平台默认: 'Platform default',
  '平台调整默认值后，这里跟着变。':
    'If the platform changes its default, this follows.',
  '余额跌破预警线时提醒一次，充值回到预警线以上以后再重新算；名下没有在用的机器时不提醒。提醒用「':
    'You get one alert when your balance drops below the alert line; it resets after you top up back above the line. No alert is sent while you have no active machines. Alerts go through the channels enabled in "',
  '」里开着的方式发；不想收，可在那里关掉「余额不足提醒」。':
    '". To stop receiving it, turn off "Low balance" there.',

  // ---- 充值 ----
  '付订单 {no}': 'Order {no}',
  '付账单 {no}': 'Bill {no}',
  金额最多两位小数: 'Up to two decimal places',
  '金额要大于 0': 'The amount must be greater than 0',
  '最少充 ¥{amount}': 'Minimum top-up: ¥{amount}',
  '这次支付没有发起成功，请重新点击充值，或者换一种支付方式':
    'The payment could not be started. Click Top up again, or choose another payment method.',
  '已提交，请按线下方式付款，确认到账后余额会更新。':
    'Submitted. Please pay offline; your balance updates once the payment is confirmed.',
  '微信授权没有完成，请重新点击支付':
    'WeChat authorization did not complete. Please click Pay again.',
  充值成功: 'Top-up successful',
  '刚才那笔充值没有付成，支付单已经关闭。需要的话请重新充值。':
    'That top-up was not paid and the payment has been closed. Top up again if needed.',
  '线下付款，人工确认后到账':
    'Offline payment, credited after manual confirmation',
  '微信里打不开支付宝，点充值后按提示换到浏览器里付款':
    'Alipay cannot open inside WeChat. Click Top up, then follow the prompt to pay in a browser.',
  '{way}，付完自动到账': '{way}; credited automatically once paid',
  '用微信扫码付款，付完自动到账':
    'Scan with WeChat to pay; credited automatically once paid',
  '跳转到支付页面，付完自动到账':
    'Redirects to the payment page; credited automatically once paid',
  // console/pay-action.ts 的 productWay 给的几句
  跳转到微信付款: 'Redirects to WeChat to pay',
  在微信里直接付款: 'Pay directly in WeChat',
  用微信扫码付款: 'Scan with WeChat to pay',
  跳转到支付宝付款: 'Redirects to Alipay to pay',
  用支付宝扫码付款: 'Scan with Alipay to pay',
  '另有 ¥{amount} 冻结中': '¥{amount} more is frozen',
  '充值 ¥{amount}': 'Top up ¥{amount}',
  支付单号: 'Payment no.',
  '付款后本页会自动更新余额，不用手动刷新。':
    'This page updates your balance automatically after payment. No need to refresh.',
  '到账后本页会自动更新余额，不用手动刷新。':
    'This page updates your balance automatically once the payment arrives. No need to refresh.',
  打开支付宝付款: 'Open Alipay to pay',
  充值金额: 'Amount',
  其他金额: 'Other amount',
  支付方式: 'Payment method',
  这台设备上不能用这种支付方式:
    'This payment method is not available on this device',
  '充值的钱进入余额，可以用来付订单和账单。':
    'Top-ups go to your balance and can pay for orders and bills.',
  '充值本身不开发票。目前只有按量、后付费的账单能在「发票管理」里申请开票；包年包月的订单要开票，请联系客服。':
    ' Top-ups are not invoiced. For now only pay-as-you-go and postpaid bills can be invoiced under Invoices; for monthly or yearly orders, please contact support.',
  '还没有开通在线充值的支付方式，请联系客服。':
    'No online payment method is enabled yet. Please contact support.',
  线下付款记录: 'Offline payments',
  '对公转账、USDT 的付款，财务核对到账后才算数。被驳回的会写明原因，请按原因核对后重新付款。':
    'Bank transfers and USDT payments count once finance confirms receipt. Rejected ones show the reason; check it and pay again.',
  用途: 'For',
  方式: 'Method',
  对公转账: 'Bank transfer',
  待确认: 'Pending',
  已到账: 'Received',
  已驳回: 'Rejected',
  已退款: 'Refunded',
  未成功: 'Failed',
  '原因：{reason}': 'Reason: {reason}',

  // ---- 充值页回来接着查的那一条（parts/pending-box.vue） ----
  '还没有查到到账。付款成功后一般几秒钟就到，请稍等再查。':
    'Not received yet. Payments usually arrive within seconds. Please check again shortly.',
  '还没有查到这笔充值到账。已经付了的话，回调可能稍晚，请稍后刷新；没有付款的话不用管它。':
    'This top-up has not arrived yet. If you paid, the confirmation may be delayed. Refresh later. If you did not pay, ignore this.',
  '正在确认刚才那笔充值有没有到账，到账后本页会自动更新余额。':
    'Checking whether your top-up has arrived. Your balance updates here automatically.',
  '充值 {amount}，支付单号': 'Top-up {amount}, payment no.',
  再查一次: 'Check again',
  不用查了: 'Stop checking',

  // ---- 扫码框、微信收银台框（parts/scan-box.vue、wxpay-box.vue） ----
  二维码: 'QR code',
  '二维码没有生成出来，请返回重试，或者换一种方式。':
    'The QR code could not be generated. Go back and retry, or use another method.',
  '正在生成二维码…': 'Generating QR code…',
  '这笔支付已经关闭，请重新发起。':
    'This payment has been closed. Please start again.',
  我已完成付款: 'I have paid',
  '还没有收到付款结果。付款成功后一般几秒钟就到，请稍等再查。':
    'No payment result yet. It usually arrives within seconds. Please check again shortly.',
  '付款后本页会自动更新，不用手动刷新。':
    'This page updates automatically after payment. No need to refresh.',
  '到账后本页会自动更新，不用手动刷新。':
    'This page updates automatically once the payment arrives. No need to refresh.',
  '等了很久还没有收到结果，已经不再自动查询。办完了请点下面的按钮再查一次。':
    'No result after a long wait, so automatic checking has stopped. When you are done, click the button below to check again.',
  '等了很久还没有收到结果，已经不再自动查询。付完了请点下面的按钮再查一次。':
    'No result after a long wait, so automatic checking has stopped. After paying, click the button below to check again.',
  微信支付: 'WeChat Pay',
  '正在打开微信收银台，请在弹出的窗口里完成付款。':
    'Opening the WeChat cashier. Complete the payment in the window that appears.',
  '支付结果确认中…': 'Confirming payment…',
  '已取消支付，可以重新支付。': 'Payment cancelled. You can pay again.',
  '微信收银台没有付成，可以重新支付，或者换一种支付方式。':
    'The WeChat cashier did not complete the payment. Pay again, or choose another payment method.',
  '没有打开微信收银台。请确认是在手机微信里打开的本页，然后重新支付；也可以换一种支付方式。':
    'The WeChat cashier did not open. Make sure this page is open in WeChat on your phone, then pay again; or choose another payment method.',
  '微信的提示：{text}': 'WeChat says: {text}',
  '微信提示已经付款，正在等到账结果，以到账为准。':
    'WeChat reports the payment as made. Waiting for it to arrive; the arrival is what counts.',
  重新支付: 'Pay again',

  // ---- 在微信里付支付宝的提示（parts/open-in-browser.vue） ----
  请在浏览器打开: 'Open in browser',
  '请点右上角「···」，选择「在浏览器打开」':
    'Tap "···" at the top right and choose "Open in browser"',
  '微信里打不开支付宝的付款页面。在浏览器里打开本页以后，再点一次支付，就可以用支付宝付款。':
    'Alipay payment pages cannot open inside WeChat. Open this page in a browser, then click Pay again to pay with Alipay.',
  '也可以关掉这个提示，换一种支付方式。':
    'You can also close this and choose another payment method.',

  // ---- 上传付款凭证（parts/voucher-box.vue） ----
  '文件不能超过 5 MB，请压缩或截图后再传':
    'The file cannot exceed 5 MB. Compress it or take a screenshot, then upload again.',
  请先选择付款凭证的图片: 'Choose an image of the payment proof first',
  '凭证已提交，财务确认收款后自动处理':
    'Proof submitted. It is processed automatically once finance confirms receipt.',
  上传付款凭证: 'Upload payment proof',
  '付款后把转账回单的截图或照片传上来，财务核对会更快。支持 JPG、PNG、WebP，不超过 5 MB。':
    'After paying, upload a screenshot or photo of the transfer receipt to speed up confirmation. JPG, PNG or WebP, up to 5 MB.',
  付款凭证图片: 'Payment proof image',
  '备注（选填）：付款账户名、转账时间等':
    'Note (optional): payer account name, transfer time, etc.',
  '正在提交…': 'Submitting…',
  重新提交: 'Submit again',
  提交凭证: 'Submit proof',
  '已提交，等待财务确认': 'Submitted, awaiting confirmation',

  // ---- 订单管理 ----
  待支付: 'Unpaid',
  已支付: 'Paid',
  已取消: 'Cancelled',
  '订单 {no} 已经提交过付款凭证。钱已经转出的话，请不要取消，等财务确认；取消后不能恢复，转出的钱要联系客服退回。':
    'You have already submitted payment proof for order {no}. If you have already sent the money, do not cancel; wait for payment confirmation. Once canceled, the order cannot be restored, and you will need to contact support to get a refund for any money already sent.',
  '取消订单 {no}？取消后不能恢复，要买得重新下单。':
    'Cancel order {no}? This cannot be undone; you will need to order again.',
  取消订单: 'Cancel order',
  不取消: 'Keep order',
  '已提交付款凭证，等待财务确认，订单最多保留到 {time}':
    'Payment proof submitted; awaiting confirmation. The order will be held until {time} at the latest.',
  '凭证已提交，财务确认收款后自动处理。订单最多保留到 {time}':
    'Proof submitted. Your order will be processed automatically once payment is confirmed. It will be held until {time} at the latest.',
  订单已取消: 'Order cancelled',
  '这张订单的付款还在确认中，暂时不能取消，请稍后再试':
    'A payment for this order is still being confirmed, so it cannot be cancelled yet. Try again later.',
  '这张订单已经付过了，没有取消':
    'This order has already been paid, so it was not cancelled.',
  '只显示搜索到的这一张订单。': 'Showing only the order you searched for.',
  查看全部订单: 'View all orders',
  订单号: 'Order no.',
  下单时间: 'Ordered',
  应付: 'Payable',
  '已优惠 ¥{amount}': '¥{amount} off',
  还没有订单: 'No orders yet',
  这个状态下没有订单: 'No orders in this status',
  订单: 'Order',
  // 订单类型（ORDER_TYPE）
  新购: 'New',
  升配: 'Upgrade',
  降配: 'Downgrade',
  加购: 'Add-on',
  // 开通情况（FULFILLMENT）
  开通失败: 'Provisioning failed',
  部分完成: 'Partly done',
  待人工处理: 'Manual handling',

  // ---- 账单管理 ----
  已逾期: 'Overdue',
  已作废: 'Voided',
  '用余额支付账单 {no}，金额 ¥{amount}。':
    'Pay bill {no} from your balance: ¥{amount}.',
  支付账单: 'Pay bill',
  用余额支付: 'Pay from balance',
  账单已支付: 'Bill paid',
  '只显示搜索到的这一张账单。': 'Showing only the bill you searched for.',
  查看全部账单: 'View all bills',
  账单号: 'Bill no.',
  出账时间: 'Issued',
  账单金额: 'Amount',
  已付: 'Paid',
  待付: 'Due',
  还没有账单: 'No bills yet',
  这个状态下没有账单: 'No bills in this status',
  '开了自动续费或按量计费的服务，每个账期会出一张账单。':
    'Services on auto-renew or pay-as-you-go get one bill per billing period.',

  // ---- 续费管理、续费弹窗 ----
  '{name} 已开启自动续费': 'Auto-renew turned on for {name}',
  '{name} 已关闭自动续费': 'Auto-renew turned off for {name}',
  '{name} 自动续费': 'Auto-renew for {name}',
  '开启自动续费后，到期前会按当前续费价从余额扣款续一个周期；余额不够不会成功，会再提醒你。':
    'With auto-renew on, one period is charged to your balance at the current renewal price before expiry. If the balance is short, it fails and you are reminded again.',
  没有需要续费的服务: 'No services to renew',
  这个筛选下没有服务: 'No services match this filter',
  '{n} 年': '{n} yr',
  '{n} 个月': '{n} mo',
  '暂时算不出续费价格，请稍后再试':
    'The renewal price is unavailable right now. Please try again later.',
  '{product}，现在到期日 {date}': '{product}, currently expires {date}',
  续多久: 'Renew for',
  单价: 'Unit price',
  '¥{price} 每周期': '¥{price} per period',
  优惠: 'Discount',
  续费后到期: 'New expiry',
  '已预约降配：续费的部分按降配后的配置和价格算；已经付过的时间照旧用现在的配置。':
    'A downgrade is scheduled: the renewed period will use the downgraded configuration and price. The time you have already paid for stays on the current configuration.',

  // ---- 升配 / 降配弹窗 ----
  这个配置暂时算不出价格:
    'No price is available for this configuration right now',
  '商品信息暂时取不到，请稍后再试':
    'Product details are unavailable right now. Please try again later.',
  升配已提交: 'Upgrade submitted',
  '降配已提交，下个计费周期开始时生效':
    'Downgrade submitted. It takes effect at the start of the next billing period.',
  '{name}，{product}。': '{name}, {product}.',
  '升配按到期前剩余的时间补差价，付款后生效。':
    'Upgrades charge the price difference for the time left until expiry and take effect after payment.',
  '降配不退款，下个计费周期开始时生效。':
    'Downgrades are not refunded and take effect at the start of the next billing period.',
  '该商品已停售，不影响为现有实例变更配置。':
    'This product is no longer sold; you can still change existing instances.',
  '由所在线路决定，不能在这里改': 'Set by the route; cannot be changed here',
  '可选 {min} 到 {max}': '{min} to {max}',
  '可选 {min}': 'From {min}',
  '原来是 {value}': 'Was {value}',
  '现在是 {value}；不改就保持原样':
    'Currently {value}. It stays as is unless you change it.',
  '现在是 {value}，已经不在可选范围里；不改就保持原样':
    'Currently {value}, which is no longer offered. It stays as is unless you change it.',
  '这台机器上没有这一项，不选就不加':
    'Not on this instance. It is only added if you choose a value.',
  '改了其他选项后新增的必选项，请选择':
    'Required because of your other changes. Please choose a value.',
  '升级配置：{name}': 'Upgrade: {name}',
  联系客服: 'Contact support',
  '这个商品没有可以调整的规格。': 'This product has no adjustable specs.',
  '改动上面的规格后，这里显示费用。':
    'Change a spec above to see the cost here.',
  原配置每周期: 'Current config, per period',
  新配置每周期: 'New config, per period',
  到期前需补差价: 'Difference until expiry',
  '到 {date} 到期': 'Expires {date}',
  现在每周期: 'Now, per period',
  下个周期起每期: 'From next cycle, per period',
  生效时间: 'Effective',
  去支付差价: 'Pay difference',
  确认降配: 'Confirm downgrade',

  // ---- 收支明细 ----
  现金账户: 'Cash',
  信用账户: 'Credit',
  赠送账户: 'Bonus',
  代金券账户: 'Voucher',
  账户: 'Account',
  变动后余额: 'Balance after',
  还没有收支记录: 'No transactions yet',
  '充值、付款、退款之后，每一笔都会记在这里。':
    'Every top-up, payment and refund is recorded here.',
  // 收支类型（TXN_TYPE）
  消费: 'Charge',
  退款: 'Refund',
  调整: 'Adjustment',
  冻结: 'Freeze',
  解冻: 'Unfreeze',

  // ---- 发票管理 ----
  先添加一个发票抬头: 'Add an invoice title first',
  '目前只支持按量、后付费的账单开票，你还没有已支付的账单。包年包月的订单要开票，请联系客服。':
    'For now only pay-as-you-go and postpaid bills can be invoiced, and you have no paid bills yet. For monthly or yearly orders, please contact support.',
  '增值税专票需要企业抬头，并且填了税号':
    'A special VAT invoice needs a company title with a tax ID',
  开票申请已提交: 'Invoice request submitted',
  '撤销开票申请 {no}？': 'Withdraw invoice request {no}?',
  撤销申请: 'Withdraw request',
  不撤销: 'Keep request',
  撤销: 'Withdraw',
  申请已撤销: 'Request withdrawn',
  请填写抬头名称: 'Enter the title name',
  '企业抬头要填 15 到 20 位的纳税人识别号':
    'A company title needs a 15–20 character tax ID',
  邮箱格式不对: 'Invalid email address',
  抬头已保存: 'Title saved',
  '删除抬头「{title}」？': 'Delete title "{title}"?',
  删除抬头: 'Delete title',
  申请开票: 'Request invoice',
  开票记录: 'Requests',
  发票抬头: 'Invoice titles',
  申请号: 'Request no.',
  账单: 'Bill',
  抬头: 'Title',
  发票: 'Invoice',
  还没有开票记录: 'No invoice requests yet',
  '目前只支持按量、后付费的账单开票：账单支付之后，可以按账单申请开票。包年包月的订单要开票，请联系客服。':
    'For now only pay-as-you-go and postpaid bills can be invoiced: once a bill is paid, you can request an invoice for it. For monthly or yearly orders, please contact support.',
  税号: 'Tax ID',
  收票邮箱: 'Invoice email',
  企业: 'Company',
  个人: 'Individual',
  还没有发票抬头: 'No invoice titles yet',
  添加抬头: 'Add title',
  编辑抬头: 'Edit title',
  开票账单: 'Bill',
  发票类型: 'Invoice type',
  提交申请: 'Submit request',
  抬头名称: 'Title name',
  开户行: 'Bank',
  银行账号: 'Bank account',
  注册地址: 'Registered address',
  注册电话: 'Registered phone',
  专票需要: 'Needed for special VAT invoices',
  电子发票发到这里: 'E-invoices are sent here',
  默认抬头: 'Default title',
  设为默认抬头: 'Set as default title',
  // 发票类型、开票状态（INVOICE_TYPE、INVOICE_REQ_STATUS）
  电子普票: 'E-invoice',
  纸质普票: 'Paper invoice',
  增值税专票: 'Special VAT',
  待开票: 'Pending',
  已开票: 'Issued',

  // ---- 优惠券 ----
  见券说明: 'See coupon',
  '{v}% 折扣': '{v}% off',
  '试用 {v} 天': '{v}-day trial',
  先输入券码: 'Enter a coupon code first',
  '兑换成功，券已放进你的券包': 'Redeemed. The coupon is now in your wallet.',
  已复制券码: 'Coupon code copied',
  兑换券码: 'Redeem a code',
  输入券码: 'Coupon code',
  兑换: 'Redeem',
  '兑换后券进入券包，下单时在购物车里填这张券的券码使用。':
    'Redeemed coupons go to your wallet. Enter the coupon code in the cart when ordering.',
  券名称: 'Coupon',
  面值: 'Value',
  券码: 'Code',
  有效期至: 'Valid until',
  券包是空的: 'No coupons yet',
  '有券码的话在上面兑换。': 'Have a code? Redeem it above.',
  // 券状态（COUPON_STATUS）
  可用: 'Available',
  已使用: 'Used',

  // =====================================================================
  // 第 3 批：用量记录、资源洞察、账单打印（原来借用的旧后台页，重写成用户端写法）
  // =====================================================================
  // ---- 用量记录 ----
  指标编码: 'Metric code',
  清空: 'Clear',
  服务实例: 'Service',
  指标: 'Metric',
  用量: 'Usage',
  单位: 'Unit',
  计费状态: 'Billing',
  开始: 'From',
  结束: 'To',
  已计费: 'Billed',
  未计费: 'Unbilled',
  还没有用量记录: 'No usage records yet',
  这个指标下没有用量记录: 'No usage records for this metric',
  '按量计费的服务产生用量后，会一条一条记在这里，出账时按它算钱。':
    'Usage from pay-as-you-go services is recorded here line by line and billed from these records.',

  // ---- 资源洞察 ----
  待处理建议: 'Open suggestions',
  每日更新: 'Updated daily',
  预计每月可省: 'Est. monthly saving',
  '{n} 条降本建议': '{n} cost-saving suggestion(s)',
  '性能 / 流量风险': 'Performance / traffic risks',
  负载偏高或流量将超额: 'High load or traffic about to exceed quota',
  涉及实例: 'Instances involved',
  去实例列表处理: 'Go to the instance list',
  优化建议: 'Suggestions',
  '基于近期实际利用率生成，每日更新':
    'Based on recent actual utilization, updated daily',
  疑似闲置: 'Possibly idle',
  可降配: 'Can downgrade',
  建议升配: 'Upgrade advised',
  流量预警: 'Traffic warning',
  '预计每月可省 ¥{amount}': 'Est. saving ¥{amount} / month',
  查看利用率趋势: 'View utilization trend',
  去升配: 'Upgrade',
  查看实例: 'View instance',
  忽略: 'Dismiss',
  忽略这条建议: 'Dismiss this suggestion',
  忽略后该建议不再展示: 'A dismissed suggestion will not be shown again.',
  已忽略: 'Dismissed',
  '暂无优化建议，资源配置合理':
    'No suggestions. Your resources are sized well.',
  '实例 #{id}': 'Instance #{id}',
  '{name} · 利用率趋势': '{name} · Utilization trend',
  '3 天': '3 days',
  '14 天': '14 days',
  流量配额: 'Traffic quota',
  '{from} 至 {to}，共 {n} 个采样点': '{from} to {to}, {n} samples',
  '该实例暂无采样数据（需已通过自动开通并等待采集）':
    'No samples for this instance yet (it must be auto-provisioned and wait for collection).',

  // ---- 账单打印 ----
  '打印 / 导出 PDF': 'Print / Save as PDF',
  客户: 'Customer',
  账期: 'Billing period',
  出账日期: 'Issued',
  到期日: 'Due date',
  项目: 'Item',
  '单价(元)': 'Unit price (CNY)',
  '金额(元)': 'Amount (CNY)',
  服务费: 'Service fee',
  税额: 'Tax',
  '调整（含滞纳金 ¥{fee}）': 'Adjustment (incl. late fee ¥{fee})',
  应付合计: 'Total due',
  '本单据由系统生成，用于对账参考；如需增值税发票请在「发票管理」中申请。':
    'This statement is system-generated for reconciliation only. For a VAT invoice, request one under Invoices.',
  账单不存在或无权查看: 'Bill not found, or you do not have access to it',

  // =====================================================================
  // 第 3 批：推广返佣、代理商中心
  // =====================================================================
  // ---- 推广返佣 ----
  本站暂未开放推广返佣: 'Referral rewards are not available on this site',
  专属推广码: 'Your referral code',
  '推广链接（好友注册即绑定，其消费你得佣金）':
    'Referral link (anyone who signs up through it is linked to you, and you earn commission on what they spend)',
  链接已复制: 'Link copied',
  邀请人数: 'Invited',
  通过我的链接注册: 'Signed up through your link',
  累计佣金: 'Total commission',
  '待结算 + 已结算': 'Pending + settled',
  待结算: 'Pending',
  订单确认后自动结算: 'Settled automatically once the order is confirmed',
  已结算: 'Settled',
  已冲回: 'Reversed',
  已转入账户余额: 'Paid into your balance',
  佣金明细: 'Commissions',
  佣金单号: 'Commission no.',
  来源客户: 'From',
  订单金额: 'Order amount',
  比例: 'Rate',
  佣金: 'Commission',
  结算时间: 'Settled at',
  产生时间: 'Earned at',
  还没有佣金: 'No commissions yet',
  '把上面的推广链接发给好友，好友注册并消费后，佣金记在这里。':
    'Share the referral link above. Once someone signs up through it and spends, the commission shows up here.',

  // ---- 代理商中心：申请 ----
  '成为代理商，享受采购折扣，并可通过开放 API 对接你自己的销售系统进行分销':
    'Become a reseller to buy at a discount and resell through your own sales system over the open API',
  公司名称: 'Company name',
  联系电话: 'Phone',
  业务说明: 'About your business',
  '简述你的分销业务/渠道': 'Briefly describe your resale business or channels',
  申请已提交: 'Application submitted',
  申请审核中: 'Application under review',
  平台将尽快审核你的代理申请:
    'We will review your reseller application as soon as possible',
  申请被驳回: 'Application rejected',
  重新申请: 'Apply again',
  代理资格已停用: 'Reseller status suspended',
  如有疑问请提交工单联系平台:
    'If you have questions, open a ticket to contact us',
  '暂时无法获取代理资格信息，请稍后重试':
    'Could not load your reseller status. Please try again later.',

  // ---- 代理商中心：已通过 ----
  '{level}代理': '{level} reseller',
  '采购享 {n} 折': '{n}% off purchases',
  '代理编号 {no}': 'Reseller no. {no}',
  '所有订购/续费自动按代理价计费；可创建 API密钥，用你自己的系统对接供货接口分销':
    'All purchases and renewals are billed at reseller prices automatically. You can create API keys and resell by connecting your own system to the supply API.',

  // ---- 代理商中心：API 密钥 ----
  'API 密钥（开放供货接口）': 'API keys (open supply API)',
  密钥用途备注: 'What this key is for',
  '最多 5 个；对接文档可提交工单向平台索取':
    'Up to 5 keys. Open a ticket to ask for the integration docs.',
  魔方对接: 'ZJMF setup',
  '还没有密钥，创建后即可用自己的系统调用供货接口':
    'No keys yet. Create one to call the supply API from your own system.',
  '删除后使用该密钥的对接立即失效，确认？':
    'Integrations using this key stop working as soon as it is deleted. Continue?',
  '密钥创建成功（仅展示一次）': 'Key created (shown only once)',
  'secret 只展示这一次，请立即复制保存；丢失只能删除重建':
    'The secret is shown only this once. Copy and save it now; if you lose it, you can only delete the key and create a new one.',
  '复制 Secret': 'Copy secret',
  我已保存: 'I have saved it',

  // ---- 代理商中心：魔方 v10 对接 ----
  '对接魔方业务管理系统（v10）': 'Connect ZJMF (v10)',
  '在你的魔方后台「供应商」里新增一条，类型选默认（魔方 v10），按下面填写；导入产品后即可转售，无需安装模块':
    'In your ZJMF admin, add a new entry under Suppliers, keep the default type (ZJMF v10) and fill it in as below. Import the products and you can resell them; no module to install.',
  供应商地址: 'Supplier URL',
  '密码/Token': 'Password / token',
  '填创建密钥时保存的 Secret（Key ID：{id}）':
    'Use the secret you saved when the key was created (Key ID: {id})',
  '丢了？重置 Secret': 'Lost it? Reset secret',
  '重置后旧 Secret 立即失效，所有用它的对接都要改，确认？':
    'The old secret stops working as soon as you reset it, and every integration using it must be updated. Continue?',
  '新 Secret 只展示这一次，请立即复制到魔方供应商的密码/Token':
    'The new secret is shown only this once. Copy it into the supplier password / token field in ZJMF now.',
  'Secret 密钥': 'Callback key pair',
  已生成: 'Generated',
  未生成: 'Not generated',
  重新生成: 'Regenerate',
  生成密钥对: 'Generate key pair',
  刚刚: 'just now',
  '平台用它把开通结果、到期日、暂停/删除主动回推给你的魔方；私钥只展示一次，填进魔方供应商的「secret」。重新生成后旧私钥失效':
    'We use it to push provisioning results, expiry dates and suspensions / deletions to your ZJMF. The private key is shown only once; put it in the supplier “secret” field in ZJMF. Regenerating invalidates the old private key.',
  复制私钥: 'Copy private key',

  // ---- 升降配弹窗（webc1-02） ----
  '配置刚改动，正在重新算价，请看新价后再点一次':
    'Your selection just changed. Recalculating the price — check the new price and click again.',
};

export default en;

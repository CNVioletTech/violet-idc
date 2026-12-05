# 2.5.0.3 升级说明

2.5.0.x 维护版，**安全修复**：易支付付了款不到账、微信支付电脑上不出二维码，以及客户控制台的接口把管理员备注、
平台内部数据和上游原始数据带给了客户。没有新的数据表，升级不需要手动迁移。

## 这一版修了什么

- **易支付付了款不到账（从首发起就有）**：易支付付款成功后会回调通知系统，系统把每一条通知都当成「验签失败」拒掉了，
  所以付了钱余额不增加、充值单一直是待支付。原因是系统给所有 GET 请求自动补 `page`、`limit` 两个分页参数，
  易支付的回调正好是 GET，多出来的两个参数让签名永远对不上。现在支付回调地址不再补这两个参数；
  易支付站点用 POST 表单推通知的也能收。验签没有放松：金额被改过的通知照样拒绝；同一条通知推几次只入账一次。
- **微信支付**：电脑上在收银台、充值页直接出二维码，用手机微信扫码付款，付完页面自己提示到账
  （收银台自动进开通结果页），不再去打开 `weixin://`。手机浏览器里同样出二维码，下面写明怎么付：
  截图后打开微信「扫一扫」从相册识别，或在电脑上打开本页扫码；在微信里打开时长按二维码识别。
  付款接口的应答新增 `pay_mode`（`redirect` 跳转、`qrcode` 出二维码、`manual` 线下付款指引、`paid` 已付清）和
  `qr_content`（二维码内容）两个字段，页面按它们展示；自动查询付款结果最多 10 分钟，页面切到后台时不查。
- **客户不再看到管理员备注、平台内部数据和上游原始数据**：客户控制台的接口以前把这些原样返回，现在去掉
  （库里不动，管理后台照旧全给）：
  - 订单：管理员备注 `admin_notes`（返回空串）；`extra` 里的管理员改价记录 `adjustments`、代客下单留痕 `admin_created`、
    `admin_id`、代客下单成交价 `override_amount`、数据迁移带来的老系统原始数据 `raw`。
  - 实例：实例备注 `remark`（就是管理员备注，返回空串）；`extra` 里数据迁移带来的上游推送令牌 `upstream_token`
    和老系统原始数据 `raw`、`suspend_reason`、`suspend_type`、`module`，开通用的接入点编号 `endpoint_id`，
    管理员手工续费记录 `last_renew`，渠道失败原话 `terminate_error`、`reinstall_failed_reason`，
    重装收尾的内部标记 `reinstall_mark_failed*`。
  - 主机信息（`GET /api/v1/service-instances/:id/host`）：上游原始数据 `raw` 只留 `specs`、`cpu`、`memory_mb`、`disk_gb`；
    接入点编号 `endpoint_id` 为 0，接入点名称 `endpoint_title`、渠道名称 `provisioner_title`、开通失败原话 `provision_error` 为空。
    IP、主机名、登录用户名、端口、系统、电源照旧。
  - 证书订单（`/ssl`、`/ssl/verify`）：渠道原始订单数据 `raw` 为空对象；订单号、状态、`raw_status`、域名、验证方式照旧。
    证书本身的 `raw`（客户自己的证书内容）照旧。
- **支付宝**：建单时多记一行日志（`alipay: page.pay 建单`，记网关、app_id、跳转地址长度），方便排查电脑上跳到
  `alipay.com/x/notFound.htm` 的问题。付款地址本身经核对没有问题，这一版没改。

## 升级后请操作

1. **易支付：把以前付了钱没到账的订单补回来。**
   - 先查出受影响的单子（只读）：

     ```sql
     SELECT id, payment_no, type, tenant_id, amount, created_at
       FROM payments
      WHERE payment_method = 'epay' AND status = 0
      ORDER BY created_at DESC;
     ```

   - 到易支付商户后台的订单列表，对这些订单（商户订单号就是上面的 `payment_no`）点「重新通知」（有的站点叫「补发通知」）。
     升级后的系统收到通知会验签、入账；已经入过账的不会重复加钱。充值单不会被超时关闭，一直是待支付，补通知就能直接入账。
   - 易支付后台没有这个按钮的：可以用管理员身份调 `POST /api/v1/admin/payments/<上面的 id>/sync` 主动去易支付查单补账
     （管理后台暂时没有按钮）。
   - 升级后先用易支付付一笔最小金额试一下：几秒内余额应该增加；程序日志里会依次出现 `epay: 建单 ... notify_url=…`
     和 `EpayNotify: out_trade_no=… settled`。`notify_url` 要是公网 https 地址。


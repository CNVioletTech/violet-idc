# XinSSL 证书插件（provisioner `xinssl`）

把 XinSSL 开放接口（免费证书 `/api/open/v1`、付费证书 `/api/open/v1/paid`）做成本平台的 SSL 证书商品。
对应 SDK：`xinssl-free-ssl-sdk-v1.0` / `xinssl-paid-ssl-sdk-v1.0`（同一把 `X-API-Key`，响应信封 `{code,message,data}`，`code==0` 成功）。

## 启用步骤

1. 后台 → 插件 → `XinSSL 证书` 填 **站点地址**（如 `https://www.xinssl.com`）与 **API Key**（`xssl_` 开头，XinSSL 侧需已实名），启用。
   多账号可建多个接入点（provisioner_endpoints）。
2. 新建资源类型，`provisioner_type = xinssl`。
3. 新建商品，绑定该资源类型，商品参数：
   - `证书类型`：免费（积分）/ 付费（余额）
   - 免费：`免费证书品牌`（下拉来自 XinSSL `/meta`）
   - 付费：`付费证书产品`（下拉来自 `/paid/products`）、`时长(月)`
   - `默认验证方式` dns / file
4. 客户购买页会多出「开通信息」区块（插件 `CustomerParamSchema`）：**证书域名**（必填，付费可多个、一行一个）、验证方式（可选）。

## 流程

```
客户下单付款 → Provision: XinSSL 下单（csr_mode=auto，私钥 XinSSL 托管）
           → 实例 extra.external_id = "free:<order_id>" / "paid:<PCxxxx>"
客户实例页「SSL 证书」页签 → 看验证信息(challenge) → 做 DNS/文件验证 → 「立即校验」(verify)
           → status=issued → 查看证书 / 下载 zip
```

通配符域名自动强制 DNS 验证；免费证书只允许单域名、不传 `days`（由 XinSSL 后台固定）。

## 动词映射

| 动词 | 行为 |
| --- | --- |
| Provision | POST `/ssl/orders`（免费）/ POST `/paid/orders`（付费） |
| Suspend / Unsuspend | no-op（证书无法停机，本地计费状态照常） |
| Terminate | 未签发 → `/cancel`（XinSSL 退回余额/积分）；已签发/已取消 → 只做本地退订 |
| ChangePlan | 不支持（返回错误） |
| QueryStatus | GET 订单；issued→running，cancelled→terminated，failed→error，其余→provisioning |

## 客户端接口（JWT + TenantResolver，归属校验）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/service-instances/:id/ssl` | 订单概览（归一状态 + raw） |
| GET | `/api/v1/service-instances/:id/ssl/challenge` | 验证信息（原样透传，前端拍平 key/value 展示） |
| POST | `/api/v1/service-instances/:id/ssl/verify` | 触发校验，返回最新订单 |
| GET | `/api/v1/service-instances/:id/ssl/certificate` | 证书 PEM（certificate/private_key/chain + raw） |
| GET | `/api/v1/service-instances/:id/ssl/download` | zip 附件 |
| GET | `/api/v1/products/:id/customer-params` | 商品的客户级参数 schema（购买页用，通用） |

能力探测 `GET /capabilities` 新增 `ssl` 键（插件实现 `plugin.SSLCertOperator` 即为 true）。

错误码：68220 渠道请求失败、68221 验证未通过、68222 证书尚未签发。

## 已知边界

- XinSSL 的 challenge / certificate 字段名 SDK 未定义，插件按常见键名兜底取值，取不到时前端回落显示原始 JSON。
- 只做 DV（`csr_mode=auto`）；OV/EV 需要联系人/公司信息，未实现。
- 签发是异步的，没有后台轮询：实例 status 始终是 active（与其它 provisioner 一致），证书状态以 SSL 页签为准。
- 独立商店静态模板（scope=shop）的购买页尚未渲染 CustomerParamSchema，SSL 商品目前请从控制台购买页下单。

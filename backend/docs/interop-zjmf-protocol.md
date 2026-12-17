# 魔方业务管理系统 v10 上下游协议（按 ZJMF-CBAP 10.4.6 源码核对；10.7.2 tag 的这几个文件与之完全一致）

> 用途：本仓 `plugins/provisioner/zjmf.go`（进货侧）与将来的 `/zjmf/` 供货兼容层都以此为准。每条都标了 file:line，改协议先改这里。

# 智简魔方 v10 (ZJMF-CBAP 10.4.6) 上下游 (供应商 / 代理商) 线协议

Source root: the unpacked ZJMF-CBAP 10.4.6 source tree
(all `file:line` references below are relative to that root; `plugins/...` means `public/plugins/...`).

Terminology
- **downstream / 代理商** = a v10 install that has a row in `idcsmart_supplier` and resells upstream products via `idcsmart_upstream_product`.
- **upstream / 供应商** = the system whose `url` is stored in `idcsmart_supplier.url`. It sees the downstream as an ordinary *client* that logs in through an *API key*.
- `{url}` = `rtrim(supplier.url, '/')`.

---

## 0. Transport conventions (apply to every call below)

Implemented by `curl()` in `app/common.php:533-596` and `idcsmart_api_curl()` in `app/common.php:1711-1785`.

| Aspect | Behaviour |
|---|---|
| Body encoding | **`application/x-www-form-urlencoded`**, built with `http_build_query()` (common.php:571,580). Nested arrays become PHP bracket syntax: `config_options[cpu]=2&self_defined_field[3]=abc&positions[0]=0`. **Never JSON.** |
| GET | params appended to the query string (common.php:538-556). |
| PUT / DELETE | `CURLOPT_CUSTOMREQUEST` + urlencoded body (common.php:576-583). A DELETE *with a body* is used (`DELETE /console/v1/cart`). |
| Headers | `Authorization: Bearer <jwt>` (common.php:1737-1739). `User-Agent: Mozilla/5.0 (compatible; MSIE 5.01; Windows NT 5.0)`, `Referer: <downstream host>` (common.php:558-560). No `Accept`/`Content-Type` override. |
| TLS | `SSL_VERIFYPEER/HOST = false` (common.php:562-563). |
| Timeout | 30 s default; reserver modules use 60 s. |
| HTTP status | **Must be 200.** Any other code → downstream turns it into `{status:400,msg:'network_desertion'}` (common.php:1744-1746). Errors must be expressed inside the JSON body. |
| Response shape | JSON object, always with integer `status` (200 = ok, 400 = error) and `msg`; payload under `data`. Empty/unparseable body → `network_desertion` (common.php:1752-1754). |
| Token refresh | If the JSON `status` is **401 or 405**, the downstream re-logs in once (`idcsmart_api_login($api_id, true)`) and replays the request; a second 401 becomes `status 400 msg api_account_or_password_error` (common.php:1755-1776). |
| Repeat guard (upstream side) | v10 rejects an identical POST/PUT body to the same URL from the same IP within 3 s: `{status:400,msg:repeat_message}` (`app/http/middleware/RejectRepeatRequest.php:12-27`, applied to the `console/v1` groups in `route/home.php:80,168`). A Go *client* must not replay identical bodies within 3 s; a Go *server* need not implement it. |

---

## 1. Auth

### 1.1 Supplier record (downstream side)

`idcsmart_supplier` schema (`app/common/model/SupplierModel.php:19-35`):

| column | meaning |
|---|---|
| `type` | `default` (v10 / "业务系统"), `whmcs` (WHMCS + idcsmart_reseller addon), `finance` ("老财务" = 魔方财务). Anything not `whmcs`/`finance` is treated as `default`. |
| `url` | upstream base URL |
| `username` | upstream **client login** (email or phone) |
| `token` | upstream **API key token** (AES-stored; sent as `password`) |
| `secret` | upstream **API key RSA private key** (PEM). For `whmcs` a hard-coded key is substituted (SupplierModel.php:157-210). |
| `currency_code`, `rate` | pulled at create time from `GET {url}/api/v1/product` → `data.currency_code` (SupplierModel.php:212-227); `rate = localRate/upstreamRate` or 1. |

### 1.2 Where the credentials come from (upstream side)

The upstream client creates an API key: `POST /console/v1/api {name}` → `ApiModel::createApi` (`app/common/model/ApiModel.php:120-180`):
- `token = rand_str(32)` (stored AES-encoded),
- RSA **4096-bit** key pair, `sha512` (`idcsmart_openssl_rsa_key_create`, common.php:1793-1810),
- response `data.token` + `data.private_key` are shown **once**; upstream keeps `public_key`.
- Optional IP whitelist (`status=1`, `ip` newline list).

The downstream admin pastes `token` → `supplier.token`, `private_key` → `supplier.secret`.

### 1.3 Login (type = default)

`SupplierModel::apiAuth` (`app/common/model/SupplierModel.php:577-667`), path fixed at line 582.

```
POST {url}/api/v1/auth
Content-Type: application/x-www-form-urlencoded
username=<supplier.username>&password=<supplier.token>
```
(No Authorization header. `upstreamApiAuth` used by the admin "测试连接" button posts the whole param array, i.e. also `type=` and `url=` — harmless extra fields; `UpstreamLogic.php:339-350`.)

Expected response (`app/common/model/ClientModel.php:2679-2745`, `app/api/controller/AuthController.php:31-53`):
```json
{"status":200,"msg":"...","data":{"jwt":"<JWT string>"}}
```
Failure: `{"status":400,"msg":"..."}` → downstream returns `status 400` with that msg.

Downstream behaviour:
- Reads **only** `data.jwt` (SupplierModel.php:649). The string is opaque; it is cached in `idcsmart_cache('api_auth_login_'.AUTHCODE.'_'.supplier_id)` for **2 h** (line 651) and reused until a 401/405 triggers a forced re-login (§0). `ResModuleLogic::createAccount` always forces a fresh login first (`ResModuleLogic.php:142`).
- Real v10 upstream validation (for a Go *client* to satisfy): `username` must be **4–20 characters** (`AuthController.php:35-43` `length:4,20` — a long e-mail fails!); username containing `@` → match `client.email`, else `client.phone`; password compared to `idcsmart_api.token`; IP whitelist honoured. JWT = `HS256(config jwt_key_client . AUTHCODE)`, payload `info{id,name,remember_password:0,is_api:true,api_id,api_name}`, `exp = now+7200` (common.php:125-158). Upstream also stores `login_token_<jwt>` in cache, so a JWT is only valid while that cache entry exists (`Check.php:60-63`).
- On the upstream, every `console/v1` call made with this JWT runs as that client with `request()->is_api = true, request()->api_id = <api id>` (`app/http/middleware/CheckHome.php:28-32`). `api_id` is what later selects the RSA public key for pushes.

### 1.4 Login (type = finance, 老财务)

```
POST {url}/zjmf_api_login   username=&password=
→ {"status":200,"jwt":"..."}           # jwt at TOP level (SupplierModel.php:618-619)
```
Then Bearer as usual.

### 1.5 Login (type = whmcs)

No login call. Every request carries headers `Email: <username>` and `Password: <token>` and goes to
`{url}/modules/addons/idcsmart_reseller/logic/index.php?action=<path>` (common.php:1718-1733). `status` `"success"` or `200` → 200, else 400.

### 1.6 Signatures / crypto

| Mechanism | Used for | Code |
|---|---|---|
| **RSA push encryption** | upstream → v10 downstream host push (`/console/v1/upstream/sync`) | encrypt: `HostModel::upstreamSyncHost` `app/common/model/HostModel.php:1888-1910` — `json_encode({action,host,host_ip})`, split into **117-byte** chunks, `openssl_public_encrypt` (PKCS#1 v1.5) each, concatenate, base64. decrypt: `UpstreamLogic::rsaDecrypt` `UpstreamLogic.php:550-562` — base64-decode, split into **512-byte** blocks (⇒ key must be 4096-bit), `openssl_private_decrypt` with `supplier.secret`. |
| **md5 signature** (`validateSign`) | only for the *finance*-style push `/api/host/sync` (upstream→finance-downstream) and by an upstream whose downstream is `type=finance` | `UpstreamLogic::validateSign` `UpstreamLogic.php:634-645`: `strtoupper(md5(json_encode(ksort({id,token,rand_str}))))` compared with `signature`. Generated by `create_sign()` common.php:1867-1885. Not used anywhere on the v10↔v10 path. |
| JWT | all authenticated calls | §1.3 |

There is **no per-request signing** between a v10 downstream and a v10 upstream — only the Bearer JWT.

---

## 2. Product sync

### 2.1 List — `GET {url}/api/v1/product` (no auth)

Called by `UpstreamLogic::upstreamProductList` (`UpstreamLogic.php:140-151`) via plain `curl` (no Bearer) when: adding/editing a supplier (currency), admin `supplier/:id/product` list. Route: `route/api.php:13` → `app/api/controller/ProductController.php:95-121`.

Response consumed:
```json
{"status":200,"msg":"...","data":{
  "list":[{"id":1,"name":"...","description":"...","pay_type":"recurring_prepayment","price":"10.00","cycle":"月付"}],
  "currency_code":"CNY"}}
```
- Only `data.list` and `data.currency_code` are read (line 150). `currency_code` missing → local currency assumed.
- Real upstream lists products with `hidden=0 AND agentable=1` (line 101-104), cached 30 days.

### 2.2 Detail — `GET {url}/api/v1/product/{id}`

`UpstreamLogic::upstreamProductDetail` (`UpstreamLogic.php:166-206`). With a known `supplier_id` it goes through `idcsmart_api_curl` (Bearer) at line 197; otherwise unauthenticated (line 199). Route `route/api.php:15` → `ProductController::index` (`app/api/controller/ProductController.php:149-205`).

Response consumed:
```json
{"status":200,"msg":"","data":{
  "product":{"id":1,"name":"..","pay_type":"recurring_prepayment","price":"10.00","cycle":"月付",
             "auto_setup":1,"description":"..","cancel_control":1},
  "self_defined_field":[{"id":3,"field_name":"..","field_type":"text|link|password|dropdown|tickbox|textarea",
             "description":"","regexpr":"","field_option":"","is_required":0,"show_client_host_list":0}]}}
```
Stored by `UpstreamProductModel::createProduct` (`app/common/model/UpstreamProductModel.php:195-318`) / `updateProduct` (:319-440):
- `data.product` empty → error `upstream_product_is_not_exist` (mandatory, non-empty object).
- local `idcsmart_product.pay_type = data.product.pay_type ?? 'recurring_prepayment'`, `.cycle = data.product.cycle ?? ''`, `.price = data.product.price * supplier.rate` ± profit (fixed `profit_type=1` add, else `*(100+percent)/100`) (:261-281).
- `idcsmart_upstream_product`: `supplier_id, product_id, upstream_product_id, profit_percent, profit_type, certification, res_module (=resource.module), sync, renew_profit_*, upgrade_profit_*` (:283-297).
- `data.self_defined_field` (array, may be empty) → `SelfDefinedFieldModel::saveUpstreamSelfDefinedField` (`app/common/model/SelfDefinedFieldModel.php:795+`) keyed by `upstream_id = field.id`. At order time the values are sent back as `self_defined_field[<upstream_id>]=value` (`getUpstreamSelfDefinedFieldValue` :963-990).

### 2.3 Module resource — `GET {url}/api/v1/product/{id}/resource` (no auth)

`UpstreamLogic::upstreamProductDownloadResource` (`UpstreamLogic.php:291-323`), called on every product create/update (UpstreamProductModel.php:250-253, 374-377). Plain `curl`, **no Bearer**. Route `route/api.php:16` → `ProductModel::downloadResource` (`app/common/model/ProductModel.php:1896-1912`) → module's `downloadResource()`.

```json
{"status":200,"msg":"","data":{"module":"mf_cloud","version":"1.0.5","url":"https://up/.../mf_cloud.zip"}}
```
- `data` empty → `upstream_product_resource_get_failed` → **product import fails**. `data.module` and `data.version` are mandatory.
- If `plugins/reserver/{module}/{module}_version.txt` exists and its version ≥ `data.version` → nothing downloaded, `url` unused (lines 295-300).
- Otherwise `data.url` is fetched with a bare curl (`curl_download`, :604-620), saved as `plugins/reserver/{module}.zip`, unzipped into `plugins/reserver/{module}/` and `{module}_version.txt` written (:302-314). The zip must therefore contain a valid reserver module (`\reserver\{module}\{Module}` class, see §7).
- `idcsmart_upstream_product.res_module = data.module` (UpstreamProductModel.php:290).
- `ResModuleLogic::downloadResource` (ResModuleLogic.php:1536-1548) re-exposes the same call (with Bearer) so the *downstream's* own `/api/v1/product/{id}/resource` can chain to the next level.

### 2.4 Recommended products (官方推荐)

`UpstreamLogic::recommendProductList/Detail` (`UpstreamLogic.php:62-123`) hit the **official** site `https://my.idcsmart.com/console/v1/recommend/product[/{id}]` (GET, no auth), not the supplier. Fields: `list[].upstream_product_id, name, type, supplier_name, login_url, url, pay_type, price, cycle, ...`. `agentRecommendProduct` (UpstreamProductModel.php:441+) then auto-creates a supplier row from `data.url` + user-supplied `username/token/secret` and imports via §2.2/2.3. Irrelevant for a private fake upstream.

### 2.5 Price / config calculation — `POST {url}/console/v1/product/{upstream_product_id}/config_option?is_downstream=1`

`ResModuleLogic::cartCalculatePrice` (`ResModuleLogic.php:981-1050`), invoked whenever the downstream client changes configuration, adds to cart, or settles (`CartModel::settle` `app/home/model/CartModel.php:528`, `ProductModel::productCalculatePrice` :1527-1556).

Request (Bearer, urlencoded; note `is_downstream=1` is in the **query string**):
```
config_options[<module specific keys...>]=...&qty=1
```
`config_options` is the *entire* downstream cart `config_options` object (minus `promo_code`, `event_promotion`) — for mf_cloud e.g. `data_center_id, line_id, cpu, memory, system_disk_size, duration_id, image_id, ...`.

Upstream route: `route/home.php:85` (no-login group, `Check` middleware = optional JWT) → `ProductController::moduleCalculatePrice` → `ProductModel::productCalculatePrice` (`ProductModel.php:1527-1685`). Validation: `product_id`, `qty` integer>0, `config_options` array (`app/home/validate/ProductValidate.php:12-28`).

Response consumed (fields read at ResModuleLogic.php:986-1044):
```json
{"status":200,"msg":"","data":{
  "price":"10.00","price_total":"10.00","renew_price":"10.00","base_price":"10.00",
  "billing_cycle":"月付","duration":2592000,"description":"...",
  "preview":[{"name":"CPU","value":"2核","price":"1.00"}],
  "discount":"0.00","order_item":[]}}
```
- `price, price_total, renew_price, base_price` are multiplied by `supplier.rate`, then profit is applied; `preview[]` is **iterated unconditionally** (`foreach($res['data']['preview']…)`, line 1020) → must be an array (may be empty). `discount`/`order_item` are deleted.
- `billing_cycle`, `duration`, `description` pass through to the downstream host (`billing_cycle_name`, `billing_cycle_time`).
- With `is_downstream=1` a real upstream returns prices with the calling client's **client-level discount already subtracted** and skips promo/event processing (`ProductModel.php:1555-1566`, `ResModuleLogic.php:1051-1095`).
- Shape of the real mf_cloud producer: `plugins/server/mf_cloud/model/DurationModel.php:1285-1301`.

`GET …/config_option` (module HTML) is **not** called by ResModuleLogic (commented out at :1208-1217); the downstream renders its own reserver template instead (§7).

---

## 3. Provisioning (createAccount, type = default)

Trigger: downstream `HostModel::createAccount` (`app/common/model/HostModel.php:1050-1160`) → `ResModuleLogic::createAccount` (`ResModuleLogic.php:131-447`, default branch 350-442). Inputs from `idcsmart_upstream_host` (schema `app/common/model/UpstreamHostModel.php:18-27`: `supplier_id, host_id, upstream_host_id, upstream_info, upstream_configoption`).

`upstream_configoption` was written at downstream settle time (`CartModel.php:680-688`): the cart item's `config_options` JSON **plus** `configoption.host = <generated host name>`.

Sequence:

**Step 0** – forced re-login (`idcsmart_api_login($apiId, true)`, :142).

**Step 1** – ensure `upstream_info` (:351-361): if empty, generate `token = md5(rand_str(16).time().$id)`, `url = configuration('website_url')`, save `upstream_info = {"token":..,"url":..}`. This pair identifies the downstream host to the upstream and is the push-back address.

**Step 2** – `DELETE {url}/console/v1/cart` (:363-382)
```
downstream_url=<url>&downstream_token=<token>&downstream_host_id=<local host id>&downstream_client_id=<local client id>
```
Upstream `CartModel::clearCart` (`app/home/model/CartModel.php:452-475`): empties the client's cart; if `is_api` and a host exists whose `downstream_info LIKE %token%` and `downstream_host_id` matches:
- its order not Paid → `{"status":200,"msg":"clear_cart_success","data":{"order_id":123}}`
- its order Paid → `{"status":400,"msg":"订单已开通,请勿重新开通"}` (createAccount aborts → host `Failed`).
- otherwise `{"status":200,"msg":"clear_cart_success"}` (no `data`).

**Step 3a** – if `data.order_id` present (:384-398): `POST {url}/console/v1/pay` `id=<order_id>&gateway=credit` → go to Step 6 result.

**Step 3b** – otherwise `POST {url}/console/v1/cart` (:400-411)
```
product_id=<upstream_product_id>&qty=1
&config_options[...]=...            # upstream_configoption minus configoption.host
&self_defined_field[<upstream_field_id>]=<value>
```
Upstream `CartController::create` (validation `app/home/validate/CartValidate.php:13-15`: `product_id`, `qty` int>0, `config_options` array). Needs `status 200`; nothing else read.

**Step 4** – `POST {url}/console/v1/cart/settle` (:413-417)
```
positions[0]=0&downstream_url=&downstream_token=&downstream_host_id=&downstream_client_id=
```
Upstream `CartModel::settle` (`CartModel.php:494-802`): recalculates price via the module (`cartCalculatePrice(..., 'buy')`), creates `order` (`status = amount>0 ? 'Unpaid':'Paid'`) and one `host` per qty with
`downstream_info = {"url":..,"token":..,"api":request()->api_id,"type":downstream_system_type??""}` and `downstream_host_id` (:644-671). If `amount <= 0` → `processPaidOrder` immediately (:775-777).

Response consumed (:419-422):
```json
{"status":200,"msg":"","data":{"order_id":123,"amount":"10.00","host_ids":[456]}}
```
→ `idcsmart_upstream_host.upstream_host_id = data.host_ids[0]` (mandatory, integer).

**Step 5** – if `data.amount > 0`: `POST {url}/console/v1/pay` `id=<order_id>&gateway=credit` (:430-435).
Upstream `OrderTmpModel::pay` (`app/common/model/OrderTmpModel.php:43-190`): with `gateway=credit` requires `client.credit >= order.amount` else `{"status":400,"msg":"client_credit_is_not_enough"}`; success marks the order Paid, deducts credit, runs `processPaidOrder` and returns
```json
{"status":200,"msg":"buy_success","code":"Paid"}
```
`/console/v1/credit` is **not** called in the create flow (commented out :385-391, 423-429).

**Step 6** – result: the *last* response is returned. `status==200` → downstream sets its host `Active` (HostModel.php:1080-1095) and calls its own `upstream_sync_host($id,'module_create')` for a further downstream; else `Failed` with `msg`.

Upstream-side provisioning is **asynchronous**: `processPaidOrder → hostOrderHandle` sets host `Pending` and queues `add_task type=host_create` (`app/common/model/OrderModel.php` ~3080-3140); the cron later runs `createAccount` and then pushes the result (§5.2). So the downstream host shows `Active` immediately and is corrected by the push.

`idcsmart_upstream_order` (schema `app/common/model/UpstreamOrderModel.php:18-27`) rows are created at downstream settle (`CartModel.php:689-696`) with `amount = local price`, `profit = data.profit` from §2.5; `update_upstream_order_profit` (OrderModel.php:2943-2988) later rebalances after discounts.

---

## 4. Lifecycle (type = default)

All from `ResModuleLogic.php`, all Bearer + urlencoded. `{hid}` = `upstream_host_id`.

| Action | Call | Body | Success | Notes |
|---|---|---|---|---|
| suspend | `POST /console/v1/host/{hid}/module/suspend` (:489-494) | `suspend_type=<param ?? 'downstream'>&suspend_reason=<reason ?? '代理商暂停'>` | `{"status":200,"msg":".."}` | Upstream `HostModel::suspendAccount` (HostModel.php:1165-1245): already Suspended → 200; not Active → 400; stores `suspend_type` verbatim; pushes `module_suspend`. Route `route/home.php:123`. |
| unsuspend | `POST /console/v1/host/{hid}/module/unsuspend` (:540) | (empty) | `{"status":200}` | Upstream (HostModel.php:1258-1330): already Active → 200; `suspend_type=='upstream'` → 400 `cannot_unsuspend_from_upstream`. |
| terminate | `POST /console/v1/refund` (:585-591) | `host_id={hid}&suspend_reason=代理商删除&type=Immediate` | `{"status":200}` | This is the **idcsmart_refund addon** route (`plugins/addon/idcsmart_refund/route.php:30`). It only files a refund request (status `Pending`/`Suspending`, `IdcsmartRefundModel::refund` :422-530); the actual `terminateAccount` happens later by cron (:740-770). If the addon is missing → 404 → downstream gets `network_desertion` and terminate fails. Downstream marks `Deleted` on 200 (HostModel.php:1341-1370). |
| renew (called *after* the downstream renewal order is paid, `plugins/addon/idcsmart_renew/model/IdcsmartRenewModel.php:1111-1119`) | `POST /console/v1/host/{hid}/renew` (:669-673) | `billing_cycle=<host.billing_cycle_name e.g. 月付>` | `{"status":200,"msg":"..","code":"Paid"}` **or** `{"status":200,"code":"Unpaid","data":{"id":<order_id>}}` | Route `plugins/addon/idcsmart_renew/route.php:44`. If `code=='Unpaid'` (:675-690): `POST /console/v1/credit` `id=<order_id>&use=1` → expects `{"status":200,"data":{"id":<order_id>}}`; then `POST /console/v1/pay` `id=&gateway=credit` → `code:"Paid"`. Final `code` key is stripped. Upstream then pushes `host_renew` with the new `due_time` (§5.2). |
| renew price list (`durationPrice`, used by downstream renew page) | `GET /console/v1/host/{hid}/renew` (:1350) | — | `{"status":200,"msg":"","data":{"host":[{"price":"10.00","price_save":"10.00","billing_cycle":"月付","duration":2592000,"base_price":"10.00","client_level_discount":"0"}]}}` | Route `plugins/addon/idcsmart_renew/route.php:33`; producer `IdcsmartRenewModel::renewPage` :263-315. Downstream reads each item, multiplies `price`,`price_save` by rate, applies renew profit, drops `client_level_discount` (:1359-1378). Other fields (`id,name_show,prr,renew_amount,max_renew`) are passed through. |
| all config options (refund page) | `GET /console/v1/refund?host_id={hid}` (:1408) | — | `{"status":200,"data":{"config_option":[...]}}` | idcsmart_refund `refundPage` (`plugins/addon/idcsmart_refund/route.php:15`, model :353-405). Only `data.config_option` read. |
| changePackage / changeProduct | delegated to the reserver module (:707-740), see §7 | | | |

Cycle names are the **Chinese display names** (`localCycle`, ResModuleLogic.php:33-51: `monthly=>月付`, `quarterly=>季付`, `annually=>年付` …) because `billing_cycle_name` is stored as returned by §2.5 `billing_cycle`.

---

## 5. Host sync / detail

### 5.1 Downstream pull (`ResModuleLogic::syncAccount`, `ResModuleLogic.php:1655-1671`, triggered by `HostModel::syncAccount` :2131-2180 / the "同步" button)

Two GETs, **both** must return 200:
```
GET /console/v1/host/{hid}/ip    → {"status":200,"data":{"dedicate_ip":"1.2.3.4","assign_ip":"5.6.7.8,9.9.9.9","ip_num":3}}
GET /console/v1/host/{hid}       → {"status":200,"data":{"host":{"id":456,"status":"Active","name":"vm-xxx", ...},"self_defined_field":[...]}}
```
Consumed: `res1.data.dedicate_ip`, `res1.data.assign_ip`, `res2.data.host.status`, `res2.data.host.name` (each optional → falls back to local). Downstream then saves `status` and the IPs (`HostModel.php:2150-2165`) and re-pushes `update_host` downward. Producers: `HostIpModel::getHostIp` (`app/common/model/HostIpModel.php`), `HostModel::indexHost` (:539-566; a real upstream also returns `order_id, product_id, first_payment_amount, renew_amount, billing_cycle, billing_cycle_name, billing_cycle_time, active_time, due_time, suspend_type, suspend_reason, base_price, product_name, agent, upstream_host_id`; `Failed` is reported as `Pending` to clients).
Status vocabulary: `Unpaid, Pending, Active, Suspended, Deleted, Failed, Cancelled`.

`GET /console/v1/host/{id}/sync` (`route/home.php:56` → `AuthController::syncDownStreamHost` :241-256, **no auth**) returns the finance-style payload (§8.2) — unused by v10 downstream code.

### 5.2 Upstream push → downstream (`HostModel::upstreamSyncHost`, `HostModel.php:1860-1917`)

Fired after create/suspend/unsuspend/terminate/renew/sync on any host that has `downstream_host_id` and `downstream_info` (i.e. was bought through the API with `downstream_*` params). Requires `downstream_info.api` to resolve an `idcsmart_api` row (public key).

```
POST {downstream_info.url}/console/v1/upstream/sync
host_id=<downstream_host_id>&data=<base64(RSA_pub_encrypt_117B_chunks(json))>
```
`json` = `{"action":"<a>","host":{<full upstream host row>},"host_ip":{"dedicate_ip":"..","assign_ip":"..","ip_num":n}}`.

Downstream handler `UpstreamController::sync` (`app/home/controller/UpstreamController.php:24-35`, route `route/home.php:48`, no login) → `UpstreamLogic::syncHost` (`UpstreamLogic.php:363-511`): looks up host → upstream_host → upstream_product → supplier, decrypts with `supplier.secret`. Fields consumed:

| `action` | effect on downstream |
|---|---|
| `module_create` | `host.status=='Active'` → local Active + `upstream_host_id = host.id`; `'Failed'` → Failed + id. `host_ip` (if present) saved. |
| `module_suspend` | `host.status=='Suspended'` → Suspended, `suspend_type='upstream'`, reason '上游暂停' |
| `module_unsuspend` | `'Active'` → Active, clears suspend |
| `module_terminate` | `'Deleted'` → Deleted |
| `update_host` | status if ∈ {Active,Suspended,Deleted}; `host_ip` saved |
| `delete_host` | Deleted |
| `host_renew` | `status` and `due_time` (unix ts) copied |
Response: `{"status":200,"msg":"..."}`; the upstream ignores it except for logging.

So the fields a fake upstream must put in the push: `action`, `host.id`, `host.status`, `host.due_time` (renew), and `host_ip.dedicate_ip`, `host_ip.assign_ip`.

---

## 6. Money endpoints

| Endpoint | Body | Response | Used by |
|---|---|---|---|
| `POST /console/v1/pay` (`route/home.php:140`, `OrderTmpModel::pay` :43-190) | `id=<order_id>&gateway=credit` | `{"status":200,"msg":"buy_success","code":"Paid"}`; insufficient balance → `{"status":400,"msg":"client_credit_is_not_enough"}`; non-credit gateways return `code:"Unpaid"` + `data.html` (never used by downstream) | create §3, renew §4, module upgrades §7 |
| `POST /console/v1/credit` (`route/home.php:143`, `OrderTmpModel::credit` :408-490) | `id=<order_id>&use=1` | `{"status":200,"msg":"","data":{"id":<order_id>}}`; errors: already used, balance 0, order paid | renew §4, module upgrades §7 (applies balance to an *unpaid* order; then `/pay gateway=credit` settles it) |
| `GET /console/v1/credit` | — | balance-change list (`AccountController::creditList`) | not used by downstream code |
| `POST /console/v1/refund` / `GET /console/v1/refund?host_id=` | §4 | §4 | terminate / allConfigOption |
| `/apply_credit`, `/apply_credit_limit` | `invoiceid=&use_credit=1&enough=0/1&downstream_url=&downstream_token=&downstream_id=` (`ResModuleLogic.php:214-322`) | success is **`status:1001`**, `data.hostid[0]` | **finance type only** |
| `/coin/pay` | — | — | **does not exist** in 10.4.6 (grep empty) |

There is no "余额查询" call; the downstream simply attempts `gateway=credit` and surfaces the upstream's error message (prefixed with `上游：` for finance).

---

## 7. Module pass-through (reserver modules)

- `res_module` = `data.module` from §2.3, class `\reserver\{module}\{Module}` under `plugins/reserver/{module}/` (`ResModuleLogic::importModule` :1699-1712). Shipped reserver modules: `mf_cloud, mf_dcim, idcsmart_common, mf_finance, mf_finance_common, mf_finance_dcim, whmcs_cloud, whmcs_dcim`.
- `ResModuleLogic` only delegates *UI* (`clientArea`, `hostList`, `clientProductConfigOption` → return template paths, `plugins/reserver/mf_cloud/MfCloud.php:285-370`), `afterSettle`, `changePackage/changeProduct`, `adminAreaModuleOperate`, `adminField` to the module (:707-740, 1109-1239). Everything else (create/suspend/renew/…) is generic (§3-5).
- Each reserver module registers its **own** routes on the downstream with a `re` prefix (`plugins/reserver/mf_cloud/route.php:8-41`): `console/v1/product/:id/remf_cloud/order_page|image|duration|config_limit|line/:line_id|validate_settle`, `console/v1/remf_cloud/:id[/part|status|chart|disk|snapshot|backup|on|off|reboot|reinstall|reset_password|rescue|vnc|ip|...]` (`idcsmart_common` → `reidcsmart_common/...`, `mf_dcim` → `remf_dcim/...`).
- Those controllers proxy to the upstream with the **same `re`-prefixed path** (`RouteLogic::curl` `plugins/reserver/mf_cloud/logic/RouteLogic.php:221-226` → `idcsmart_api_curl`), e.g. `GET console/v1/product/{upstream_product_id}/remf_cloud/order_page?is_downstream=1`, `GET console/v1/remf_cloud/{hid}`, `POST console/v1/remf_cloud/{hid}/reinstall`, and always add `downstream_client_id=<downstream client id>` to the body/query. The upstream resolves `remf_cloud/...` because it has the same reserver module installed; its controller falls back to the local `server/mf_cloud` controller when the host is not itself an upstream host (`plugins/reserver/mf_cloud/controller/home/CloudController.php:736-757`). **A fake upstream must therefore serve `console/v1/remf_cloud/...` / `console/v1/product/:id/remf_cloud/...`, not `mf_cloud/...`.** Full list: `grep -rn "->curl(" plugins/reserver/mf_cloud`.
- Paid module changes (`MfCloud::changePackage`, :33-260): `POST console/v1/remf_cloud/{hid}/{disk|disk/resize|image|ip_num|common_config|backup_config|recommend_config}/order` → `{"status":200,"data":{"id":<order_id>}}` → `POST /console/v1/credit {id,use:1}` → `POST /console/v1/pay {id,gateway:credit}`. Price previews (`.../price`, `.../order_page`) with `is_downstream=1` return `price, price_difference, renew_price_difference, base_price[, preview[]]` which `upstream_upgrade_result_deal` (`common.php:2210`, `UpstreamLogic.php:677-792`) rescales by rate/profit.
- `afterSettle` (`MfCloud.php:379-420`) calls `POST console/v1/product/{upstream_product_id}/remf_cloud/validate_settle` with `custom[...]` and throws (aborting the downstream order) unless `status==200`.
- `downstream_client_id`: on a real upstream it is only meaningful with the `IdcsmartSubAccount` addon (`RouteLogic.php:145-190`, maps to a sub-account, `create_sub_account=1` auto-creates one); otherwise ignored.

---

## 8. Non-v10 supplier variants (brief)

### 8.1 `type = whmcs` (WHMCS + `idcsmart_reseller` addon)
Base `{url}/modules/addons/idcsmart_reseller/logic/index.php?action=<name>`, headers `Email`, `Password`; `status` `success|200` ⇒ ok.

| action | body | consumed |
|---|---|---|
| `product_listing` (POST, no auth) | — | `data.list[]`, `data.currency_code` (UpstreamLogic.php:143) |
| `product_detail` | `productid` | `data.product{module,version,…}`, `data.customfields` (:175-178, 227-232); module zip at `{url}/modules/addons/idcsmart_reseller/{module}.zip` (:238) |
| `host_addOrder` | `hostname, productid, billingcycle, configoptions[], customfields[], downstream_url, downstream_token, downstream_id` | `data.hosting_id` (ResModuleLogic.php:164-181) |
| `service_suspend` | `serviceid, suspendreason` | status |
| `service_unsuspend` / `service_terminate` | `serviceid` | status |
| `host_renew` | `hosting_id, billingcycle` (english cycle) | `data.nextduedate` (strtotime) (:625-635) |
| `product_price` | `productid, billingcycle, configoptions` | `data.price, renew_price, base_price, preview[]` (:778-863) |
| `host_billingCycle` | `hosting_id` | `data.cycle[{amount,duration,billingcycle}]` (:1273-1298) |
| `/v1/hosts/{id}` (GET) | — | `data.host_data.domainstatus`, `data.dedicatedip`, `data.assignedips`, `data.domain` (:1597-1619) |

### 8.2 `type = finance` (魔方财务 "老财务")
Login `POST /zjmf_api_login` → top-level `jwt`. Product: `GET /api/product/list`, `GET /api/product/{id}` (`pay_type 'recurring'` → `recurring_prepayment`, `customfields`), `GET /api/product/{id}/resource`. Create: `/cart/clear` → (`hostid`/`invoiceid`) → `/cart/add_to_shop {pid,billingcycle,host,password,currencyid:1,qty:1,configoption,customfield}` → `/cart/settle` → `/apply_credit` → `/apply_credit_limit` (success = `status 1001`, `data.hostid[0]`, `data.invoiceid`) (ResModuleLogic.php:184-349). Price: `/cart/get_total` (`products.sale_total, sale_signal_price, signal_price, product_sale_setup_fee, product_sale_price, billingcycle_zh, duration, child[]`) (:867-980). Lifecycle: `/provision/default {id,func:suspend|unsuspend,reason,is_api:1}`, `/host/cancel {id,type:Immediate,reason}`, `/host/renew {billingcycles,hostid}` + `/apply_credit`, `/host/renewpage?hostid=` (`data.cycle[]`), `/host/header?host_id=` (`data.host_data.domainstatus/dedicatedip/assignedips/domain`), `/cart/set_config` (`option[]`). Push from upstream: `POST {downstream}/api/host/sync` with `id, domain, username, password, os, dedicatedip, assignedips, port, suspendreason, nextduedate, domainstatus, type=create, signature, rand_str` signed per §1.6 (`HostModel::syncDownStreamHost` :1955-2044, receiver `AuthController::hostSync` :64-238).

Version-compat notes: `api/version` is **not** referenced anywhere in 10.4.6; the only "old path" branches are the `finance` ones above (`api/product/...`, `zjmf_api_login`).

---

## 9. Minimal endpoint checklist for a fake v10 upstream

Everything urlencoded in, JSON out, HTTP 200 always. `M` = mandatory field (read without `??`), `O` = optional.

| # | Purpose | Method + path | Request (form) | Response skeleton |
|---|---|---|---|---|
| 1 | test connection / login | `POST /api/v1/auth` | `username` M, `password` M (= token), (`type`,`url` extra on test) | `{"status":200,"msg":"ok","data":{"jwt":"<opaque, ≥3 dot-separated parts not required but fine>"}}` — `data.jwt` M |
| 2 | add supplier (currency) + product picker | `GET /api/v1/product` (no auth) | — | `{"status":200,"data":{"list":[{"id":M,"name":M,"description":O,"pay_type":O,"price":O,"cycle":O}],"currency_code":"CNY"}}` |
| 3 | import product | `GET /api/v1/product/{id}` (Bearer or none) | — | `{"status":200,"data":{"product":{"id":M,"name":M,"pay_type":O,"price":O,"cycle":O,"auto_setup":O,"description":O},"self_defined_field":[]}}` — `data.product` must be non-empty |
| 4 | import product (module) | `GET /api/v1/product/{id}/resource` (no auth) | — | `{"status":200,"data":{"module":M,"version":M,"url":O*}}` — `url` needed unless the downstream already has `plugins/reserver/{module}` at ≥ version; must serve a zip containing `\reserver\{module}\{Module}.php` |
| 5 | cart price (config page, add-to-cart, settle) | `POST /console/v1/product/{id}/config_option?is_downstream=1` | `config_options[..]`, `qty` | `{"status":200,"data":{"price":M,"price_total":O,"renew_price":O,"base_price":O,"billing_cycle":M,"duration":M,"description":O,"preview":[]M}}` |
| 6 | provisioning: idempotency probe | `DELETE /console/v1/cart` | `downstream_url, downstream_token, downstream_host_id, downstream_client_id` | `{"status":200,"msg":"ok"}` (or `"data":{"order_id":n}` to make the downstream pay an existing unpaid order) |
| 7 | provisioning: add | `POST /console/v1/cart` | `product_id, qty=1, config_options[..], self_defined_field[..]` | `{"status":200,"msg":"ok"}` |
| 8 | provisioning: settle | `POST /console/v1/cart/settle` | `positions[0]=0, downstream_url, downstream_token, downstream_host_id, downstream_client_id` | `{"status":200,"data":{"order_id":M,"amount":M,"host_ids":[M]}}` |
| 9 | pay with balance | `POST /console/v1/pay` | `id, gateway=credit` | `{"status":200,"msg":"ok","code":"Paid"}` |
| 10 | apply balance (renew / upgrades) | `POST /console/v1/credit` | `id, use=1` | `{"status":200,"data":{"id":<order_id>}}` |
| 11 | suspend | `POST /console/v1/host/{hid}/module/suspend` | `suspend_type, suspend_reason` | `{"status":200,"msg":"ok"}` |
| 12 | unsuspend | `POST /console/v1/host/{hid}/module/unsuspend` | — | `{"status":200}` |
| 13 | terminate | `POST /console/v1/refund` | `host_id, suspend_reason, type=Immediate` | `{"status":200}` |
| 14 | renew price list | `GET /console/v1/host/{hid}/renew` | — | `{"status":200,"msg":"","data":{"host":[{"price":M,"price_save":M,"billing_cycle":M,"duration":M,"base_price":O}]}}` |
| 15 | renew | `POST /console/v1/host/{hid}/renew` | `billing_cycle` (Chinese name) | `{"status":200,"code":"Paid"}` or `{"status":200,"code":"Unpaid","data":{"id":<order_id>}}` |
| 16 | status / IP (sync button, IP display) | `GET /console/v1/host/{hid}` and `GET /console/v1/host/{hid}/ip` | — | `{"status":200,"data":{"host":{"status":M,"name":O}}}` and `{"status":200,"data":{"dedicate_ip":M,"assign_ip":M,"ip_num":O}}` |
| 17 | refund page config (optional) | `GET /console/v1/refund?host_id=` | — | `{"status":200,"data":{"config_option":[]}}` |
| 18 | module UI/ops (only if the shipped reserver module is used, e.g. mf_cloud) | `GET/POST /console/v1/product/{id}/remf_cloud/...`, `/console/v1/remf_cloud/{hid}/...` | `downstream_client_id` always added; `is_downstream=1` on order_page | per `plugins/server/mf_cloud/controller/home/CloudController.php` doc blocks |
| push | upstream → downstream after provisioning/suspend/renew | `POST {downstream_url}/console/v1/upstream/sync` | `host_id=<downstream_host_id>`, `data=base64(RSA-4096-PKCS1v15 encrypt, 117-byte plaintext chunks → 512-byte blocks, of json{action,host{id,status,due_time},host_ip{dedicate_ip,assign_ip}})` | downstream answers `{"status":200}` |

Flow coverage: add supplier → 1 (test) + 2 (currency); import product → 3 + 4; sell → 5 (+18 for module UI); auto-provision → 6,7,8,9 (+push `module_create`); suspend/unsuspend → 11/12 (+push); terminate → 13 (+push `module_terminate`); renew → 14, 15, 10, 9 (+push `host_renew`); show IP/status → 16 (or push `update_host`).

Surprises worth remembering:
1. `username` on `/api/v1/auth` is validated to 4–20 characters on a real upstream.
2. All calls are form-encoded; `DELETE /console/v1/cart` carries a body.
3. Terminate is a **refund request**, not a delete — needs the `idcsmart_refund` addon on the upstream.
4. Renew price / renew endpoints live in the `idcsmart_renew` addon.
5. Module traffic goes to `re<module>` paths (`remf_cloud`), which exist on the upstream only because it also ships the reserver module.
6. The downstream marks a host Active as soon as `/pay` returns; truth arrives later via the RSA push, which needs a 4096-bit key with 117-byte chunking.
7. `/api/v1/product/{id}/resource` is fetched **without** auth and gates product import.

---

## 10. 本平台的实现

供货侧（本平台作为上游）的实现与使用说明见 [zjmf-supplier-facade.md](zjmf-supplier-facade.md)（`biz/handler/zjmfcompat`，挂在 `/zjmf`）；
进货侧（本平台作为下游）见 [provisioner-zjmf.md](provisioner-zjmf.md)。

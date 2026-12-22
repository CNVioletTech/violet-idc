# Provisioner HTTP Driver 对接契约 (v2)

平台内置 `httpdriver` 开通插件(`plugins/provisioner/httpdriver.go`),把资源
生命周期动词转发给任意第三方 HTTP 服务。第三方用任何语言实现下述 webhook
即可接入开通链路,无需写 Go 插件。这落地了 platform-architecture-v4.md §5.3
的 "provisioner HTTP driver 契约"。

## 启用步骤

1. 后台「平台运维 → 插件管理」启用 `HTTP 开通驱动`,配置:
   - `base_url`:第三方服务根地址(如 `https://prov.example.com/hooks`)
   - `secret`:双方共享的 HMAC-SHA256 密钥
2. 「产品目录 → 商品分类(资源类型)」把资源类型的 `provisioner_type` 选为
   `HTTP 开通驱动`。
3. 商品编辑页「开通参数」填一个 JSON(可空),会原样透传给 `/provision` 的
   `params` 字段。

## 请求签名 (v2)

> **v2 签名,与旧版不兼容。** 已按 v1 实现校验的接收方**必须同步改造**,
> 否则升级平台后所有请求都会被自己的校验判为签名错误。
> v1 的签名域只有 `timestamp + "." + rawBody`,不含动词和路径——同一份 body
> 的签名对**任何** path 都成立,截获一次 `/status` 请求即可改写成 `/terminate`
> 重放,且没有 nonce 可供去重。v2 把 method / path / nonce 纳入签名域修掉这两点。

每个请求为 `POST {base_url}{path}`,`Content-Type: application/json`,头部:

| Header | 值 |
|---|---|
| `X-Smart-Timestamp` | Unix 秒 |
| `X-Smart-Nonce` | 每次请求随机的 32 位十六进制串 |
| `X-Smart-Signature` | `hex(HMAC-SHA256(secret, timestamp + "." + method + "." + urlPath + "." + nonce + "." + rawBody))` |

- `method`:大写 HTTP 方法,当前恒为 `POST`
- `urlPath`:**完整请求路径**,含 `base_url` 里可能带的前缀
  (`base_url = https://prov.example.com/hooks` 时,`/provision` 的
  `urlPath` 是 `/hooks/provision`),即接收方从请求行直接读到的那个 path

接收方**必须**:

1. 校验签名;
2. 拒绝时间偏移过大的请求(建议 ±300s);
3. 在同一偏移窗口内对 `X-Smart-Nonce` 去重,记录过的 nonce 直接拒——
   时间戳窗口只能把重放限制在几分钟内,去掉重放要靠 nonce。

伪代码:

```
sig = hmac_sha256(secret,
        ts + "." + method + "." + url_path + "." + nonce + "." + raw_body)
assert hex(sig) == header["X-Smart-Signature"]      # 用恒定时间比较
assert abs(now - int(ts)) <= 300
assert not seen(nonce); remember(nonce, ttl=600)
```

## 动词与载荷

| path | body |
|---|---|
| `/provision` | `{order_id, tenant_id, product_id, instance_no, specs, region, billing_cycle, params}` |
| `/suspend` | `{instance_no, external_id, reason}` |
| `/unsuspend` | `{instance_no, external_id}` |
| `/terminate` | `{instance_no, external_id, reason}` |
| `/change-plan` | `{instance_no, external_id, specs}` |
| `/status` | `{instance_no, external_id}` |

`specs` 为本地商品规格对象(如 `{"cpu":2,"memory_gb":4}`),键名以商品规格
模板为准。

## 响应信封

统一返回 HTTP 200 + JSON:

```json
{"code": 0, "message": "", "data": { ... }}
```

`code != 0` 视为失败,`message` 会进平台错误日志。

- `/provision` 的 `data`(**必须**含 `external_id`):

  ```json
  {"external_id": "vm-1001", "status": "running",
   "access_info": {"ip": "1.2.3.4", "panel": "https://...", "password": "..."}}
  ```

  `external_id` 回写本地实例,后续所有动词都会带上;`access_info` 存入实例
  extra,客户只看得到规范键(`main_ip`、`password` 等)和它们的别名(`ip`、`panel` 等),
  其它键只在平台后台看。

- `/status` 的 `data`:`{"status": "running", "metrics": {...}}`。`metrics` 给客户看的只有
  用量和状态类的键(`cpu_usage`、`memory_usage`、`memory_total`、`uptime`、`mem_used`、`mem_total`、
  `disk_read`、`disk_write`、`net_in`、`net_out`、`power_status` 等),其它键只在平台后台看。
- 其余动词 `data` 可为空。

### 传输层约束

- **不跟随重定向。** 平台的 HTTP 客户端把 3xx 当作最终响应处理(签名头不会
  被送到重定向目标)。接口地址请直接给最终地址,不要挂 301/302 跳转。
- **响应体上限 4MB。** 超出部分被截断,随后 JSON 解析失败。信封本身是 KB 级的,
  正常不会碰到这个上限;若某个动词确实要回大量数据(如超长镜像列表),请分页。
- `access_info` 里以 `pass` / `secret` / `token` / `key` / `pwd` 为名的**字符串**
  字段会被平台加密后落库,只在客户查看实例详情时解密展示一次;
  列表接口与管理端都不会解密。嵌套对象(如 `access_info.panel.password`)同样处理。

## 幂等要求

所有动词都可能重试。`/provision` 必须用 `instance_no` 判重——重复调用返回
已有资源而不是再建一台;`/suspend`、`/terminate` 等对已处于目标状态的资源
应直接返回成功。

**开通必须按 `instance_no` 判重,否则重试会重复建机。** 从 2.6.3.1 起,平台按这条契约把
HTTP 驱动(含开通类外部插件)的开通、变配当成「能安全重试」:请求发出去以后没拿到结果
(超时、回包出错、平台中途重启),会自动重试,不先转人工核对。没做判重的实现(比如转售型
实现收到请求就去自己的上游再下一单),每重试一次就多建一台、多扣一次钱。`/change-plan`
同理:按 `specs` 设成绝对值,重复调用结果一样,不能每次叠加、每次都去上游下升配单。

## 失败语义

平台侧对生命周期动词是"尽力而为":远端失败会记 ERROR 日志,但**不回滚**本地
计费状态(本地状态机优先)。因此第三方应保证接口高可用,失衡状态靠
`/status` 对账与人工处理收敛。

## 接入点探测（可选，2026-12 起）

后台「接入点」页的测试连接与定时探测会发 `GET {base_url}/health`（与外部插件契约的探活同一个地址）：
带同样的三个签名头，签名串里的方法是 `GET`、请求体为空。返回 2xx 即「通讯正常」，接收方不应因为这个请求做任何事。
没实现 `/health` 的驱动会显示「服务能连上，但没有实现 GET /health」，不影响开通动词。

## 参考实现

单测里的假服务即最小参考实现:`plugins/provisioner/httpdriver_test.go`
(Go)与本仓库 E2E 用过的 Python 版(HMAC 校验 + 三个动词约 40 行)。

## 进阶动词（v1.1：快照 / 备份 / 防火墙 / 控制台）

全部为可选动词——第三方未实现时返回非 0 `code` 即可，平台会向用户提示
"该渠道不支持此功能"。请求头签名与基本动词一致。

| path | body | data |
|---|---|---|
| `/snapshot-list` | `{instance_no, external_id}` | `{snapshots:[{name,description,created_at,current}]}` |
| `/snapshot-create` | `{…, name, description}` | - |
| `/snapshot-delete` | `{…, name}` | - |
| `/snapshot-rollback` | `{…, name}` | - |
| `/backup-list` | `{instance_no, external_id}` | `{backups:[{id,size_bytes,created_at,note}]}` |
| `/backup-create` | `{instance_no, external_id}` | - |
| `/backup-restore` | `{…, backup_id}` | - |
| `/backup-delete` | `{…, backup_id}` | - |
| `/firewall-list` | `{instance_no, external_id}` | `{rules:[{pos,enable,type,action,proto,source,dest,dport,comment}]}` |
| `/firewall-add` | `{…, rule:{…}}` | - |
| `/firewall-delete` | `{…, pos}` | - |
| `/power` | `{…, action: start\|stop\|reboot}` | - |
| `/console` | `{instance_no, external_id}` | `{console_url}`(**只接受 `http://` / `https://`**,其它协议平台会判为非法) |

快照/备份的数量限额由平台侧执行（实例规格 snapshot_limit / backup_limit，
默认各 3），第三方无需重复校验。

## 进阶动词（v1.2：监控曲线 / 重装 / ISO / 附加 IP / rDNS）

同样全部可选，未实现返回非 0 `code`。

| path | body | data |
|---|---|---|
| `/metrics-history` | `{instance_no, external_id, timeframe}` | `{points:[{time,cpu,mem_used,mem_total,disk_read,disk_write,net_in,net_out}]}` |
| `/os-images` | `{}` | `{images:[{id,name,os}]}` |
| `/reinstall` | `{instance_no, external_id, image_id, specs, params}` | `{external_id,status,access_info}` |
| `/iso-list` | `{instance_no, external_id}` | `{isos:[{id,name,size_bytes}], current}` |
| `/iso-attach` | `{…, iso_id}` | - |
| `/iso-detach` | `{instance_no, external_id}` | - |
| `/ip-list` | `{instance_no, external_id}` | `{ips:[{ip,gateway,prefix,primary,rdns,mac}]}` |
| `/ip-attach` | `{…, ip:{ip,gateway,prefix}}` | - |
| `/ip-detach` | `{…, ip}` | - |
| `/rdns-set` | `{…, ip, name}` | - |

约定：

- `timeframe` 取值 `hour|day|week|month|year`；`cpu` 用 0-100 百分比，
  速率类字段用 B/s，`time` 是 Unix 秒。
- `/reinstall` **会清空系统盘**，平台侧已要求用户二次确认（请求体带固定确认串），
  第三方直接执行即可。`external_id` 不变时可以不返回，平台沿用旧值；
  `access_info` 里的新初始密码会一次性展示给用户。
- `/ip-attach` 的数量上限由平台执行（实例规格 `ip_limit`，**默认 0 = 不开放**，
  要卖附加 IP 就在商品规格里给这个键），第三方无需重复校验。
- `/ip-attach` 的归属也由平台执行：客户只能绑定这台实例主机信息里登记的地址
  （管理端「主机信息」的附加 IP / IPv6，或开通时 `access_info` 带回的），清单外的地址
  返回 68228；管理端代操作不受这条限制。卖附加 IP 的流程是：先在管理端把地址登记到
  实例上，客户再自己绑定。
- `primary=true` 的 IP 平台不允许解绑。
- 前端页签的显示与否来自 Go 插件层的接口断言（能力探测），HTTP 驱动一律按
  "全部支持"上报——具体某个动词没实现时，用户点了才会看到错误消息。

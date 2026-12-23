# 魔方云（mofang）provisioner

> 对接对象：星外/魔方云管系统 API（`{base}/v1/...`）。调用方式逐条对照智简魔方官方
> `mf_cloud` 模块 v3.3.8（`idcsmart_cloud/IdcsmartCloud.php`），2026-08-30 / 08-31 两次在
> 用户的正式魔方云上联调通过。代码：`plugins/provisioner/mofang*.go`。

## 启用

1. 后台 → 插件 → 魔方云：`base_url`（**含二级目录前缀**，如 `https://cloud.example.com/AbCd1234`）、
   `username` / `password`（插件自己 `POST v1/login` 换 access-token，缓存 12 小时，过期自动重登；
   缓存期内上游回 401——比如同一账号在别处新登录把令牌顶掉——清掉令牌重登一次再重放，重放后还是 401 报「账号或密码错误」），
   或直接填 `access_token`（APIDOC 页面 URL 里的 token 就是；不登录，401 时直接报错，要人工换令牌）。
   建议给 Smart 在魔方云里单独建一个管理员账号，不和运营登网页后台的账号共用。
2. 多个魔方云 → 建接入点（provisioner_endpoints），商品在开通参数里选 `endpoint_id`。
3. 资源类型 `provisioner_type = mofang`；商品开通参数：`region`（area）→ `node`（级联下拉）→
   点「同步该节点镜像」把镜像导入，客户购买页选系统；`network_type`（normal/vpc）、
   `system_disk_size`/`data_disk_size`/`in_bw`/`out_bw`/`ip_num`/`snap_num`/`backup_num`、
   `hostname_prefix`、`client`（魔方云归属用户，默认 1）。规格缺 cpu/内存时也从开通参数取。
4. 客户下单可填 `hostname` / `password`（8–32 位，含大小写与数字；字符白名单 `~!@#$&*()_-+=\|{}[];:<>?,./`，
   **不能含 `%` `^`**——真环境 400 踩过）。

## external_id 与主机信息

- `external_id` = 魔方云 cloud 的数字 id。
- 开通 `POST v1/clouds` 是**异步**的（返回 taskid）：插件返回 `Status: provisioning`，任务运行器按
  `ProvisionPoller`（`GET clouds/{id}/status`，`task` 非空 / status 为 task 即未就绪）每 30s 轮询，
  实测 40s 左右就绪。就绪后 `Describe` 补齐主 IP / root / 密码 / 端口 / 系统 / 节点。
- 详情里 `memory` 回显单位是 **GB**（创建时传 MB）；`os_name` 形如 `debian12.qcow2`，已去后缀。

## 动词映射

| 平台 | 魔方云 |
|---|---|
| Suspend / Unsuspend | `POST clouds/{id}/suspend {type:due}` / `unsuspend` |
| Terminate | `DELETE clouds/{id} {force:0}` → **进回收站**，面板可恢复；彻底删除要在回收站清 |
| ChangePlan | `PUT clouds/{id}`（只改 cpu / memory；一个认得的键都没有时——比如流量超额的限速 `net_rate_mbps`——报「不支持」转待人工，不再回成功） |
| QueryStatus | `GET clouds/{id}/status` + `POST clouds/real_data`（实时 CPU/内存/带宽） |
| Power | `on` / `off` / `reboot` / `hardoff` / `hard_reboot`（HardPower 支持） |
| Console | `GET v1/novnc?...`（渠道自带页面，走 `ConsoleProvider` 直接打开） |
| Snapshot / Backup | `snaps`（type=snap / backup）；快照名是**数字 id** |
| Firewall | 映射到安全组（没有安全组时创建 `sg-<InstanceNo>` 并关联） |
| Reinstall | `PUT clouds/{id}/reinstall {os, password, port}`，异步 |
| ResetPassword / Rescue | `PUT clouds/{id}/password` / `POST clouds/{id}/rescue` · `DELETE .../rescue` |
| IP | 只读列表（详情 `data.ip[]`）；按数量加减 IP 与「绑定某个 IP」语义不符，Attach/Detach 不支持 |
| MetricsHistory | `statistics`（CPU/内存/网络曲线） |
| BatchMetrics（定时采集） | `GET clouds?page=N&per_page=500` 翻页到 `meta.total`（最多 40 页）；取 cpu / 内存 / 带宽。**不取列表里的 `traffic_used` / `traffic_percent`**（真机上给 0，官方模块也不读） |
| TrafficUsage（已用流量） | `GET net_info?host_id={id}`：已用 = `info.30_day` 的字节数 ÷ 1024³（`meta.traffic_type` 1 取 `accept`、2 取 `send`、其它取 `total`）；额度 = `traffic_quota` + `tmp_traffic` + 流量包 `total_size`，`traffic_quota` 为 0 是不限。实例详情现查；定时采集只对配了 `traffic_quota_gb` 的运行中实例逐台查 |

## 自定义动作（`CustomActionProvider`，`mofang_actions.go`）

流量包列表 / 赠送流量包（`clouds/{id}/traffic_package`）、NAT 转发列表 / 添加 / 删除
（`clouds/{id}/nat_acl`，仅 VPC 网络或轻量主机启用，其它灰显并给原因）、关联安全组 / 安全组规则、
渠道任务状态诊断。管理端与用户端按 `Scope` 自动出按钮。

## 已知限制 / 踩坑

- **快照、重装等渠道任务进行中，其它一切操作都会被 400 拒绝**（「创建快照中不能执行该操作」「重装中不能执行该操作」）。
  平台已把渠道原话透传到响应与操作日志；退订被拒时打 `terminate_failed` 标记，对账任务 5 分钟内重试。
- 镜像按节点同步，重装白名单按**实例所在节点**取（`InstanceOSImageLister`），不是插件全局配置。
- **流量超额本地最多只提醒**：开通时规格里的 `flow` 已作为流量额度传给魔方云，魔方云自己按它管超额；
  实例规格里另配了 `traffic_quota_gb` 的，平台超额检查对魔方云实例不停机、不限速，只发「流量超出配额提醒」。
- 本机 DNS 把渠道域名解析到 198.18.x（fake-ip 代理）时会撞 SSRF 守卫，本地调试加 `APP_PLUGIN_ALLOW_PRIVATE_URL=true`。
- 联调铁律：正式魔方云上**只动本次新建的实例**，收尾用平台退订（回收站），不发 force=1。

## 按客户归属开通（2026-09-02）

插件配置 `per_customer` 打开后，每个本站租户在魔方云对应一个用户，实例开在该用户名下：

- 用户名 = 客户绑定邮箱（小写），其次手机号，都没有则 `smart_<租户ID>`；密码随机 16 位，**不落库、不告知客户**。
- 映射存 `provisioner_accounts`（tenant_id × plugin × endpoint_key，endpoint_key 为 base_url 去协议），同一插件接两套魔方云各自一个账号。
- 开通流程：查映射 → `GET v1/user?search=` 精确匹配用户名/邮箱 → 没有则 `POST v1/user` → `POST v1/clouds` 时 `client=用户ID`。查/建失败直接报错，不退回管理员名下。
- 实例页自定义动作「登录魔方云面板」（客户端 / 管理端都可用）：`POST v1/user/:id/login` 取 token，打开 `customer_panel_url`（留空按接口地址推导 `https://<域名>/user/`）+ `?token=`；魔方云客户端 SPA 读到 URL 里的 `token=` 即免密登录。
- 实例过户以后到魔方云改归属（`plugin.OwnerChanger`，流程同 PVE Cloud，见 `provisioner-pvecloud.md`「实例过户」）：
  `PUT v1/clouds/{id}/users {uid, vpc_ips}` → `GET v1/tasks/{taskid}`（0、1 进行中，2 成功）；接口照官方 V10 对接模块的产品转移写，**未联调**。
- 线上只做过只读验证（用户搜索、给已有用户签 token）；创建用户走的是 APIDOC 的 `POST v1/user`，开关打开后首个新客户下单时验证。

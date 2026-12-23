# PVE Cloud（pvecloud）provisioner

> 对接对象：自家 PVE Cloud 平台（pve-cloud master 后端 `{base_url}/api/v1/...`）。接口契约以
> pve-cloud 的 `internal/handler` / `dto` / `domain` 源码为准，`docs/integration-api.md`、`docs/api-routes.md`
> 作参考。代码：`plugins/provisioner/pvecloud*.go`；回调接收端 `biz/handler/pvecloudhook/` + `biz/service/pvecloudhook_service/`。
> 2026-09-13 按源码写成，**真环境尚未联调**（待核对项见文末）。

## 启用

1. PVE Cloud 后台 → API 密钥：`POST /api/v1/api-keys {"name":"smart","role":"admin"}`，拿到 `pvk_…`（只显示一次）。
2. 本站后台 → 插件 → PVE Cloud（免费内置，`pkg/plugin.FreePlugins`）：
   - `base_url`：PVE Cloud 地址（不含 `/api/v1`）；`api_key`：上一步的 `pvk_…`。
   - `per_customer`（默认开）：每个本站租户在 PVE Cloud 对应一个用户（`externalSource=smart`，`externalId=租户 ID`），
     实例开在其名下，客户可从实例页免密进 PVE Cloud 面板。关掉则必须填 `default_user_id`（PVE Cloud 用户 UUID），全部实例开在它名下。
   - `panel_url`：面板对外地址（留空用 base_url），免密登录拼 `/sso?ticket=…`。
   - `webhook_secret`：接收事件回调时填（见「Webhook」）。
   - `rescue_image_id`：救援系统用的镜像 ID，不填「救援」报未配置。
   - `insecure_tls`：自签证书时打开。
   - `spec_cpu_key / spec_mem_key / spec_disk_key / spec_bw_key`：本地规格键名（默认 cpu / memory_gb / system_disk / bw；另认 `data_disk`、`ip_num`）。
3. 多套 PVE Cloud → 建接入点（provisioner_endpoints），商品在开通参数里选 `endpoint_id`。
4. 资源类型 `provisioner_type = pvecloud`；商品开通参数：`region`（远程下拉）→ `node`（级联，可空=自动调度）、
   `instance_type`（kvm/lxc）、`network_type`（vpc/classic）、`ip_pool`（可空）、`remote_port_mode`（vm/nat）、
   `retention_days`（默认 7）、`hostname_prefix`。**镜像不在商品里选**：点「同步镜像」把 `GET /images?type=template` 入库，
   客户购买页选系统，`specs["os"]` 提升进 `Extra["os"]`。
5. 客户下单可填 `hostname` / `password`（留空自动生成 16 位强密码）。

## external_id 与主机信息

- `external_id` = PVE Cloud 实例 id（UUID 字符串），入口处校验 `[A-Za-z0-9._-]`。
- 开通 `POST /api/v1/instances` 是**异步**的（返回 `{instanceId, taskId}`）：插件回 `Status: provisioning`，
  `taskid` 记在主机行 `raw`；任务运行器按 `ProvisionPoller` 查 `GET /tasks/{taskId}`（success 就绪、failed/cancelled 报错并带原话；
  任务记录没了退回按实例 `status` 判断）。就绪后 `Describe` 补主 IP（`publicIp` → `publicIps[0]` → `privateIp`）、其他 IP、账号
  （镜像 osType 含 win → `Administrator`/3389，否则 `root`/22；NAT 端口模式取 `natRemotePort`）、系统名、节点、规格。
- 幂等：先 `GET /users/{uid}/instances` 按 `name == InstanceNo` 找（退回分页遍历 `GET /instances`），命中直接返回；
  创建带 `Idempotency-Key: smart-provision-<InstanceNo>`，422（同 key 不同请求）时再按名字找一遍。
- 请求体映射：`cpu` / `memory`(GB×1024) / `disk`(GB) / `bandwidth`(Mbps) / `dataDisks:[GB]` / `ipMode=count`+`ipCount`（有 ip_num 或 ip_pool 时）
  / `ipPoolId` / `userId` / `name`(=InstanceNo) / `hostname` / `type` / `osTemplate` / `password` / `networkType` / `remotePortMode` / `node`。

## 动词映射

| 平台 | PVE Cloud |
|---|---|
| Suspend / Unsuspend | `POST /integration/instances/{id}/suspend`（断网→停机→billingState=suspended）/ `…/unsuspend` |
| Terminate | `POST /integration/instances/{id}/terminate {retentionDays}`（商品参数 retention_days，开通时记在 raw）→ 进保留期，到期由 PVE Cloud 真删；404 视为成功（幂等） |
| ChangePlan | `PUT /instances/{id}`（只发变化的 cpu / memory / disk / bandwidth） |
| QueryStatus | `GET /instances/{id}`：`terminatedAt`→terminated、`suspendedAt`→suspended 优先，其次 VM status（running/stopped/creating→operating…）；利用率取 `GET /instances/{id}/status` |
| Power | `start / stop / restart / hard-stop / hard-restart`（HardPower 支持） |
| ResetPassword | `POST reset-password {password}`（上游要求调用方传密码：插件生成后下发并返回） |
| Rescue | `POST rescue {imageId: rescue_image_id, password}` / `POST rescue-exit`；仅 KVM |
| Reinstall | `POST reinstall {osTemplate, password}`，异步；镜像列表 `GET /images?type=template`（LXC 实例取 `type=lxc`） |
| Snapshot | `GET/POST /instances/{id}/snapshots`、`POST …/{sid}/restore`、`DELETE …/{sid}`；平台侧快照名 = 上游快照 id |
| Backup | `GET /backups?instanceId=`、`POST /backups {instanceId,name}`、`POST /backups/{id}/restore`、`DELETE /backups/{id}` |
| Firewall | 映射到安全策略（挂在实例所在 VPC）：每台实例一条 `sg-<InstanceNo>` 策略，规则整体 `PUT` 回写，`pos`=序号；经典网络实例不支持 |
| MetricsHistory | `GET /instances/{id}/rrddata?timeframe=`（PVE rrddata 原样，cpu 0-1 → 百分比） |
| MetricsSource | 分页 `GET /instances` + `GET /instances/live-stats?ids=`（50 台一批） |
| Options | `region` ← `GET /regions`；`node` ← `GET /nodes`（按 regionId 过滤）；`ip_pool` ← `GET /ip-pools?type=public` |
| Renew | 不实现（PVE Cloud 不记到期，续费只在本站） |

## 控制台

`WebConsoleProvider`：PVE Cloud 的 `GET /instances/{id}/vnc-ws` 只认 query 里的 **JWT**（不认 API Key 头），所以插件先用
API Key 走 SSO 两段式换归属用户的 JWT（`POST /integration/sso-token {userId}` → `POST /auth/sso-exchange {ticket}`），再把
`ws(s)://<base>/api/v1/instances/{id}/vnc-ws?token=<JWT>`（子协议 `binary`，`insecure_tls` 跟随配置）交给平台代理
`/api/v1/console/ws/:token`。VNC 口令取 `GET /instances/{id}/console` 的 `ticket`。

## 自定义动作（`CustomActionProvider`）

- `panel_login`「打开 PVE Cloud 面板」（管理端/客户端）：`POST /integration/sso-token {externalSource:"smart", externalId:租户id, redirect:"/instances/{id}"}`
  → `loginPath`，打开 `panel_url + loginPath`。票据 2 分钟一次性。`per_customer` 关闭时灰显。
- `restore`「撤销终止」（管理端）：`POST /integration/instances/{id}/restore`，仅 billingState=terminated 时可用；本站计费状态不变。
- `task_status`「渠道任务状态」（管理端）：`GET /instances/{id}/running-task`。

## 实例过户（`OwnerChanger`）

`per_customer` 打开时实例挂在客户自己的 PVE Cloud 用户名下，本站过户（客户过户、后台转移）以后要到 PVE Cloud 改归属：

- 本站先改主人，同一个事务里落一条「过户改归属」任务（`provision_tasks.verb=transfer`），提交后马上执行：
  `GET /users/by-external`（没有就 `POST /users`）→ `GET /instances/{id}` 看现在的主人和状态 →
  `POST /instances/{id}/transfer {userId}` → 每 30 秒查 `GET /tasks/{taskId}`。
- PVE Cloud 会**关机、换到新主人的网络、重新分配内网 IP、再开机**，最后才换主人。过户前检查和过户单带 `may_restart=true`，页面据此提示。
- 状态是 `transferring` 时只等、不重发（PVE Cloud 不防重）；已经是新主人的算完成。
- 连不上、发起失败按 1/5/15/60 分钟重试；PVE Cloud 自己改失败的（实例会被标成 `error`）不自动重发，直接待人工。两种都告警。
- 没改完之前（含待人工、任务没关闭）`panel_login` 置灰、点了返回 68232；同一台实例的暂停 / 解除暂停 / 变配 / 退订排在后面。
- 旧主人在过户前就打开着的面板，要等 PVE Cloud 换完主人才失效。
- API Key 要有管理员权限（改归属是管理员接口）。

## Webhook（事件回调接收端）

- PVE Cloud 后台 → 事件回调：`POST /api/v1/webhooks {"name":"smart","url":"https://本站域名/pvecloud/webhook","events":"*"}`，
  返回的 `secret` 填进插件（或对应接入点）的 `webhook_secret`。多个接入点各自一份 secret，验签时逐个试；都没配 = 未启用（接口回 404）。
- 路由 `POST /pvecloud/webhook`（无登录态）。验签 `hex(HMAC_SHA256(secret, timestamp + rawBody))`，头
  `X-PveCloud-Event / -Timestamp / -Sign / -Delivery`；时间戳 ±5 分钟；按 Delivery id 去重（内存表 48h，处理失败会放行重试）。
- 事件按 `payload.instanceId` 找 `service_instance_hosts`（provisioner=pvecloud）：
  `instance.ready` → provision_status=active、main_ip=publicIp、power on；`instance.failed` → failed + 错误原话；
  `instance.suspended/unsuspended/terminated/restored/deleted` → power_status 与 `raw.billing_state`；
  每条都落一条 `instance_action_logs`（actor=system/pvecloud-webhook，action=`webhook:<event>`）。**不改计费 status**。
- 找不到实例、`ping` 都回 200（pve-cloud 不重试）；落库失败回 500 让它退避重试。
- 开发环境 pve-cloud 要 `WEBHOOK_ALLOW_PRIVATE=true` 才肯投到内网地址。

## 已知限制 / 待真机核对

- **未联调**。以下字段/行为按源码假设，真环境第一次跑时核对：
  - `GET /instances/{id}` 的 `password` 是否回明文（domain.Instance 带 `password,omitempty`）；`nodeName` / `publicIps` 来自 InstanceDetail。
  - `GET /users/{uid}/instances` 是否允许 admin API Key 调用（handler 没 requireAdmin，RBAC admin 直通）。
  - `POST /users` 的 `username` 用客户邮箱（其次手机号、`smart_<租户>`），pve-cloud 未见格式校验；撞名时退回 by-external 再找。
  - 控制台：pve-cloud 的 ws 代理拨 PVE 时会自己再签一张 vncticket，noVNC 的 RFB 口令用 `GET /console` 的 ticket 能否通过待验证；
    role=user 的 JWT 能否过 `instances:console` 的 RBAC 也待验证。
  - 防火墙：安全策略 `PUT` 带 `rules` 时整体替换（SecurityPolicyService.Update），策略对该 VPC 内实例是否自动生效未核实。
  - `live-stats` 的 `cpuUsage` 按 PVE 0-1 占比 ×100；`memUsage/maxMem/netIn/netOut` 按字节、B/s。
  - `panel_login` 的 `redirect` 用 `/instances/{id}`，pve-cloud 前端实际路由若不同改这一处（`pvecloud_customer.go`）。
- 快照/重装/开通等渠道任务进行中时其它操作会被上游拒绝，错误原话透传。
- `Terminate` 只进保留期；要立即清理把商品 `retention_days` 设 0。保留期内管理端可「撤销终止」。
- 变配是否要求关机由 pve-cloud 决定（`PUT /instances/{id}`），插件不主动停机。

## 真环境联调（2026-09-13 对生产环境跑通）

```bash
PVECLOUD_BASE_URL=http://127.0.0.1:18090 PVECLOUD_API_KEY_FILE=/path/pvk.txt \
  go test -tags pvecloudlive -run TestPvecloudLive -v -timeout 40m ./plugins/provisioner/
```
会真开一台最小 KVM（classic 网络、1C1G10G、随机分配 1 个公网 IP）：开通 → 幂等二次开通 → 轮询任务 → Describe/QueryStatus →
电源 → 控制台目标 → 曲线 → 快照 → 暂停/恢复 → 退订(两次，幂等) → DELETE 清理。生产实测约 2.5 分钟。

踩坑：
- 生产环境 PVE Cloud 域名前面的 CDN会把连续的接口请求拦成 403 HTML 页，再超时。联调时用 `ssh -N -L 18090:127.0.0.1:8090` 直连源站；
  **客户部署时如果 PVE Cloud 域名前面有带 WAF 的 CDN，接入点地址应填源站直连地址**（或让 CDN 放行 /api/）。
- 电源动作是异步任务，接口返回即成功，实际状态几十秒后才变；实例详情页刷新后才准。
- 同一 PVE 节点只能被一个 master 管理，本机起 master 联调会和生产互相覆盖网络配置；联调一律对生产做。

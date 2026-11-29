# Proxmox VE（proxmox）provisioner

> 直连 PVE REST API（`{api_url}/api2/json/...`，API Token 认证）。代码：`plugins/provisioner/proxmox*.go`。
> 目前只有假服务（httptest）单测与本地 mock 接入点，**真集群烟测待做**。

## 启用

1. PVE 上建 API Token（`user@realm!tokenid`），需 `VM.*`、`Datastore.*`、`Sys.Console`（VNC）权限；
   重置密码走 qemu-guest-agent 需 `VM.Monitor`。
2. 接入点配置：`api_url`（如 `https://pve.example.com:8006`）、`token_id`、`token_secret`、
   `insecure_tls`（自签证书选 yes）、`disk_device`（系统盘设备，默认 scsi0）、`backup_storage`、
   `iso_storage` / `iso_drive`（默认 local / ide2）、**`rescue_iso`**（如 `local:iso/systemrescue.iso`，
   填了才开放救援系统）、**`ci_user`**（cloud-init 账号，默认 root）。
3. 商品开通参数全部动态下拉：`node` → `template`（该节点 template=1 的 VM）→ `storage` / `bridge`。
   模板必须启用 cloud-init（`ide2` 为 cloudinit 盘、`ipconfig0` 由 AttachIP/开通写入）。

## external_id 与开通

- `external_id` = `node/vmid`（入口 `splitRef` 校验 vmid 必须是数字，防路径拼接）。
- 开通：按 `InstanceNo` 在 `cluster/resources` 查重（幂等）→ `cluster/nextid` → full clone →
  `config`（cores / memory / cipassword / net0）→ 扩盘（只扩不缩）→ `status/start`。
  开通时 cloud-init 还没分到 IP：`Describe`（`status/current` + `config` + `ListIPs`）在开通成功后立即补一次主机行。
- 同步执行，不实现 `ProvisionPoller`。

## 动词映射

| 平台 | PVE |
|---|---|
| Suspend / Unsuspend | `status/stop` / `status/start` |
| Terminate | `DELETE qemu/{vmid}?purge=1`（先 stop） |
| ChangePlan | `config`（cores/memory）+ `resize`（只扩） |
| Power | start / shutdown / reboot；**硬动作** hard_stop→`status/stop`、hard_reboot→`status/reset` |
| ResetPassword | `agent/set-user-password`（需客户机装 qemu-guest-agent，立即生效）；失败退回 `config cipassword`（**下次启动生效**） |
| Rescue | 挂 `rescue_iso` 到 `iso_drive` + `boot=order=<iso_drive>;<disk_device>` + reset；退出卸载并恢复 `order=<disk_device>`。口令由 ISO 决定，平台返回空 |
| Console | `WebConsoleProvider`：`POST vncproxy {websocket:1}` → 平台签一次性票据 → noVNC 页 → `/api/v1/console/ws/:token` 后端带 `PVEAPIToken` 头拨 `vncwebsocket?port&vncticket`，子协议 `binary`；浏览器只拿 vncticket 作 VNC 口令 |
| Snapshot | `snapshot`（名字须字母开头，PVE 约束） |
| Backup | `vzdump` 到 `backup_storage`；恢复 `qmrestore` |
| Firewall | `firewall/rules`（pos / type / action / proto / source / dport） |
| ISO | `iso_storage` 下 content=iso；挂到 `iso_drive` |
| IP | cloud-init `ipconfigN`；ipconfig0 为主 IP 不可解绑；**改完要重启客户机才生效** |
| MetricsHistory | `rrddata?timeframe=` |
| PanelURL | `{api_url}/#v1:0:=qemu%2F{vmid}` |

## 未支持 / 注意

- rDNS：PVE 侧没有这个概念，`RDNSOperator` 不实现（前端不显示反解）。
- 控制台代理在多副本部署下依赖共享缓存（票据存 Redis）；nginx 已配 `/api/v1/console/ws/` 升级头，
  CDN 前置时要确认 WebSocket 透传。
- 救援用的 SystemRescue 等 ISO 需事先上传到 `iso_storage`。
- 真集群烟测清单：开通 → Describe 补 IP → 电源/硬电源 → VNC（noVNC 页）→ 快照/备份 → 重装 → 救援进出 → 退订。

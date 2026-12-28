# 对接一个新的虚拟化 / 资源系统（provisioner 插件规范）

> 2026-08-31 起生效。目标：再接 Virtualizor、SolusVM、OpenStack、vSphere、裸金属 DCIM、
> 宝塔……只写一个 Go 插件，管理端「实例控制台」与用户端实例详情**零改动**。
> 已有范例：`plugins/provisioner/mofang*.go`（魔方云）、`proxmox*.go`（PVE）、
> `httpdriver.go`（HMAC 契约的外部驱动）、`xinssl.go`（无「机器」的证书商品）。

## 0. 平台侧已经替你做好的事

| 事情 | 谁做 | 你需要知道的 |
|---|---|---|
| 开通排队 / 重试 / 轮询 / 失败告警 | `biz/service/service_instance_service/provision_task.go` | 你的 `Provision` 只管幂等地把资源建出来；失败直接返回 error，平台按 1m/5m/15m/1h 退避重试 5 次 |
| 主机信息落库与展示（IP / 账号 / 密码 / 系统 / 电源态） | `host_store.go` → `service_instance_hosts` | 你只要按 **规范键**（见 §2）填 `AccessInfo` / `InstanceInfo.Access` |
| 密码加密 | `access_secret.go`（RealKycCipher） | 明文只在你返回的那一刻存在；不要自己加密、不要落日志 |
| 管理端/用户端按钮、页签、弹窗 | 能力探测 `GET /capabilities` + 自定义动作声明 | 多实现一个接口按钮就出现；标准之外的走 `CustomActionProvider` |
| 操作日志 | `biz/handler/vmops/middleware.go` | 每个动词自动落 `instance_action_logs`，含操作人与脱敏参数 |
| 多接入点（多集群 / 多上游） | `provisioner_endpoints` + `Configurable.WithConfig` | 每个接入点一份配置；实例开通时绑定的接入点固化在主机行上 |

## 1. 必做：L0「可开通」

```go
type myPlugin struct{ cfgOverride map[string]string }

func init() { plugin.Register(&myPlugin{}) }

func (*myPlugin) Manifest() plugin.Manifest {
    return plugin.Manifest{
        Name: "mycloud", Type: plugin.TypeProvisioner, Title: "My Cloud", Version: "1.0.0",
        ConfigSchema:        []plugin.ConfigField{ /* 渠道级：API 地址、密钥（Secret:true）… */ },
        ProductParamSchema:  []plugin.ConfigField{ /* 商品级：区域/节点/模板（Remote:true 走 Options）… */ },
        CustomerParamSchema: []plugin.ConfigField{ /* 客户下单填：主机名/密码… 并入 specs */ },
    }
}
func (*myPlugin) WithConfig(cfg map[string]string) plugin.Plugin { return &myPlugin{cfgOverride: cfg} } // 必须返回独立副本
```

实现 `plugin.ProvisionerPlugin` 六动词 + `plugin.InstanceDescriber`：

| 方法 | 要求 |
|---|---|
| `Provision(ctx, req)` | **幂等**：先按 `req.InstanceNo` 在渠道查重（PVE 的 `findByName` 是范例），命中直接返回已有资源。返回 `ProvisionResult{ExternalID, AccessInfo(规范键), Status}`；`Status=="provisioning"` 表示渠道异步，配合 §3 的 `ProvisionPoller` |
| `Suspend / Unsuspend / Terminate` | 对已释放的资源必须幂等（Terminate 重试会打到已删资源上） |
| `ChangePlan(ctx, ref, specs)` | 只改传进来的规格键；不认识的键忽略 |
| `QueryStatus(ctx, ref)` | 回 `running/stopped/suspended/operating` + 利用率（用户端"远端状态"与批量对账用） |
| `Describe(ctx, ref)` | 回 `InstanceInfo{PowerStatus, Access(规范键), CPU, MemoryMB, DiskGB, OSName, Node, Raw}`。这是管理端「拉取信息」与开通后补 IP 的数据源 |

`ResourceRef.ExternalID` 的格式由你定义并写进插件文件头注释（PVE 是 `node/vmid`，魔方云是数字 id，xinssl 是 `free:<id>`/`paid:<PCxxx>`）。**入口处校验它**——它会被拼进 API 路径。

## 2. 规范键（`pkg/plugin/access.go`）

`AccessInfo` / `InstanceInfo.Access` 用这些常量，不要发明新名字：

| 常量 | 键 | 类型 | 说明 |
|---|---|---|---|
| `AccessMainIP` | `main_ip` | string | 主 IPv4 |
| `AccessIPs` | `ips` | []string | 其他 IPv4 |
| `AccessIPv6` | `ipv6` | []string | |
| `AccessHostname` | `hostname` | string | |
| `AccessUsername` | `username` | string | root / Administrator |
| `AccessPassword` | `password` | string | 明文，平台加密后落库 |
| `AccessPort` | `port` | int | 22 / 3389 |
| `AccessOSName` | `os_name` | string | "Debian 12" |
| `AccessOSIcon` | `os_icon` | string | debian/ubuntu/centos/windows/linux…（不填由 os_name 猜） |
| `AccessPanelURL` | `panel_url` | string | 可选，原厂面板直达 |

其余键（`node`、`vmid`、`taskid`、`security_group`、IPMI 地址…）原样进主机行的 `raw`，管理端原样展示。
历史别名（`mainip`、`rootpassword`、`ci_password`、`osuser`…）由 `plugin.NormalizeAccess` 归一，但新插件请直接用规范键。

## 3. 按级别加能力（每加一个，管理端按钮自动出现）

| 级别 | 接口 | 管理端 / 用户端得到什么 |
|---|---|---|
| **L1 VM 基础** | `PowerOperator`、`PasswordResetter`、`OSReinstaller`、`ConsoleProvider` 或 `WebConsoleProvider` | 开关机重启 / 重置密码 / 重装 / VNC（`WebConsoleProvider` 返回上游 WebSocket 目标，由平台 `/api/v1/console/ws/:token` 代理给 noVNC——渠道需要认证头或在内网时用它，PVE 是范例） |
| **L2 自助** | `HardPowerOperator`、`RescueOperator`、`SnapshotOperator`、`BackupOperator`、`FirewallOperator`、`IPOperator`、`ISOOperator`、`MetricsHistorySource`、`RDNSOperator` | 七个运维页签全部点亮 |
| **L3 扩展** | `ProvisionPoller`、`CustomActionProvider`、`PanelLinker`、`MetricsSource`、`OptionSource` | 异步开通进度 / 插件专属按钮 / 面板直达 / 批量指标 / 商品编辑页动态下拉 |

接口定义：`pkg/plugin/{provisioner,power,vmrescue,vmextras,vmnet,describe,console,metrics,options,sslcert}.go`。

**能力探测**（`vm_extras2.go: VMCapabilities`）是纯类型断言：实现了接口就是 true，不要为做不到的动作写空实现——那会让按钮出现但点了报错。

### 3.1 异步开通（`ProvisionPoller`）

渠道创建是异步的（返回 taskid）时：`Provision` 返回 `Status: "provisioning"`，并实现

```go
func (p *myPlugin) ProvisionProgress(ctx, ref) (done bool, info *plugin.InstanceInfo, err error)
```

任务运行器每 30s 调一次直到 `done`（上限 30 分钟），`info` 用来补齐主机行。没实现本接口的插件，`provisioning` 视同已完成、由 `Describe` 兜底补信息。

付完款、连机器号都还没有的（上游收了款再排队建机器）：返回 `ProvisionRefError`，`Ref` 带上能查回这一单的凭据，`Err` 包着
`ErrProvisionPending`，并实现 `ProvisionResumer`。平台不算失败，每 30s 按凭据查一次（不会再调 `Provision`，不会重复下单），
满 30 分钟还没有才按失败处理。范例见 `plugins/provisioner/upstream.go`。

### 3.2 自定义动作（`CustomActionProvider`）

标准动词之外的东西（魔方云安全组、DCIM 的 IPMI 重置 / 一键 KVM、宝塔打开面板）：

```go
func (p *myPlugin) Actions(ctx, ref) ([]plugin.ActionSpec, error) {
    return []plugin.ActionSpec{{
        Key: "ipmi_reset", Label: "IPMI 冷重启", Group: "带外", Danger: true,
        Confirm: "将强制断电重启，未保存数据会丢失，继续？",
        Params:  []plugin.ConfigField{{Key: "reason", Label: "原因", Type: plugin.FieldText}},
        Scope:   plugin.ActionScopeAdmin, Enabled: true,
    }}, nil
}
func (p *myPlugin) RunAction(ctx, ref, key string, params map[string]any) (*plugin.ActionResult, error)
```

前端用现成的 `ConfigField` 渲染器生成弹窗（与商品参数、客户参数同一套组件），执行走
`POST /admin/service-instances/:id/actions/:key`（用户端同路径不带 `/admin`，只看到 `Scope` 为 `user`/`both` 的）。
**三个以上插件都实现了同一个自定义动作时，把它提升为标准接口。**

## 4. 主机行与开通状态（你不用写，但要知道）

`service_instance_hosts`（1:1）：`provisioner / endpoint_id / external_id / main_ip / extra_ips / ipv6 / hostname / username / password_enc / port / os_name / os_icon / power_status / provision_status / provision_error / panel_url / last_synced_at / raw`。

`provision_status` 与计费 `status` 独立：

```
queued → provisioning → (polling) → active
                     ↘ failed  ——重试/手工激活——→ active
```

新实例 `status=0` 待开通，开通任务成功才翻成 `1` 并发 `service.activated`；
没有渠道的商品（资源类型的 provisioner_type 为空或 `manual`）：`auto_provision=true`（默认）当场激活，`false` 停在待开通等管理员「手工激活」。
配了渠道、但渠道现在用不了（插件未启用 / 不存在、接入点停用 / 不存在 / 与商品的插件不一致）的，**按开通失败处理**：
照样进开通任务、按上面的退避重试，用尽后停在待人工，失败原因写明是哪一种（以 `开通渠道不可用：` 开头），不激活实例。
（2026-12 之前这种情况被当成「没有渠道」直接激活。）

## 5. 测试与上线检查

1. 一致性套件：在插件测试里调 `conformance.Run(t, plugin, req, conformance.Options{})`（`plugins/provisioner/conformance/`，范例 `conformance_test.go` 用假 PVE），它检查 Configurable 副本、Provision 幂等、规范键、QueryStatus/Describe、Suspend→Unsuspend→Terminate 与 Terminate 幂等。再用 `httptest` 补插件自己的细粒度单测。
2. 真环境烟测顺序：建接入点 → 商品选接入点 → 下单支付 → 管理端实例详情看主机行有 IP/账号 → 「拉取信息」→ 电源 → 重装 → 退订。
3. 权限点：新插件**不需要**新增权限点（所有动词都是既有路由）。
4. 写一页 `docs/provisioner-<name>.md`：启用步骤、`external_id` 格式、动词映射、已知限制（参照 `docs/provisioner-xinssl.md`）。

## 6. 候选系统与预期落点

| 系统 | external_id | 预期级别 | 特殊点 |
|---|---|---|---|
| Virtualizor / SolusVM | vpsid | L2 | API 完整，自带 HTML5 控制台 URL |
| OpenStack / CloudStack | server uuid | L2 | 安全组→Firewall、浮动 IP→IPOperator；镜像多，Options 要分页 |
| VMware vSphere / Hyper-V | moref / guid | L1 | 无原生防火墙/流量计量；控制台走 WebMKS 或自建代理 |
| 裸金属 DCIM（IPMI/Redfish） | server sn | L1 + 自定义动作 | 开通=分配库存机 + PXE 重装；IPMI 重置/KVM 走 Actions；流量走交换机 SNMP（MetricsSource） |
| 宝塔 / 虚拟主机面板 | site id | L0 + 自定义动作 | 无电源概念；PanelLinker 直达；数据库/FTP 密码走 Actions |
| 公有云转售（阿里/腾讯） | instance id | L2 | 与 upstream 同属代采，ChangePlan 先询价 |

/**
 * 客户控制台「实例列表」「实例详情」两页的英文词条（views/instance/list.vue、detail.vue）。
 *
 * key 是中文原文（页面里写的是 t('中文原文')，中文下查不到词条就按原文显示，所以没有中文词表）；
 * 带变量的句子用 {名字} 占位。由 console/i18n.ts 按 glob（./lang/en-*.ts）加载，选了英文才加载。
 *
 * 不在这里的：
 *  - 产品线名称、菜单项标题（云服务器、实例、我的证书、操作记录……）在 en-shell.ts；
 *  - 详情页各页签里面（快照、网络、系统、证书、费用）和过户弹窗的文字在 en-instance-tabs 那一段；
 *    续费 / 变配弹窗在 en-billing.ts；
 *  - 量词（台 / 个 / 张）英文里不说，句子里直接不带 {unit}。
 *
 * 英文尽量短：表格列、按钮排的位置是按中文宽度排的。
 */
const en: Record<string, string> = {
  // ---- 标点（拼句子用） ----
  '，': ', ',
  '、': ', ',
  '。': '.',

  // ---- 状态（parts/shared.ts 的 STATE_TEXT、列表页签） ----
  运行中: 'Running',
  服务中: 'Active',
  已关机: 'Stopped',
  开通中: 'Provisioning',
  已暂停: 'Suspended',
  已过期: 'Expired',
  已终止: 'Terminated',
  同步中: 'Syncing',
  全部: 'All',
  '7 天内到期': 'Expiring in 7 days',

  // ---- 到期小标签、规格 ----
  '已过期 {n} 天': '{n}d overdue',
  自动续费: 'Auto-renew',
  今天到期: 'Expires today',
  '{n} 天后到期': 'Expires in {n}d',
  '{n} 核': '{n} vCPU',

  // ---- 「同步中」的说明（parts/shared.ts 的 syncPending） ----
  '正在恢复，若长时间未完成请联系客服':
    'Restoring. Contact support if it takes too long',
  '配置变更同步中，若长时间未完成请联系客服':
    'Syncing the new configuration. Contact support if it takes too long',
  '过户还在同步，机器会重启一次，内网 IP 可能会变，若长时间未完成请联系客服':
    'Transfer is still syncing. The instance will restart once, and its private IP may change. Contact support if it takes too long.',
  '（{time} 开始同步）': '(syncing since {time})',

  // ---- 电源操作 ----
  开机: 'Start',
  关机: 'Stop',
  重启: 'Restart',
  硬关机: 'Force stop',
  硬重启: 'Force restart',
  取消: 'Cancel',
  '「{name}」关机后服务会中断，计费不会停止。':
    'Stopping "{name}" interrupts its service. Billing continues.',
  '「{name}」重启期间服务会中断，一般一分钟内恢复。':
    'Service on "{name}" is interrupted while it restarts, usually for under a minute.',
  '相当于直接断电再开机，未保存的数据会丢失。只在系统没有响应时使用。':
    'This is like cutting the power and switching it back on. Unsaved data will be lost. Use it only when the system is unresponsive.',
  '相当于直接断电，未保存的数据会丢失。只在系统没有响应时使用。':
    'This is like cutting the power. Unsaved data will be lost. Use it only when the system is unresponsive.',
  '已发送{action}指令': '{action} request sent',
  '{name} 已{action}': '{name}: {action} done',
  '选中的 {n} 台都不能{action}（状态不符）':
    'None of the {n} selected can {action} (wrong state)',
  '对 {n} 台实例执行「{action}」？': '{action} {n} instance(s)?',
  '对 {n} 台实例（{names}）执行「{action}」？':
    '{action} {n} instance(s) ({names})?',
  '对 {names} 等 {n} 台实例执行「{action}」？':
    '{action} {n} instances ({names}, etc.)?',
  '另有 {n} 台状态不符，会跳过。': ' {n} more will be skipped (wrong state).',
  '批量{action}': 'Batch {action}',
  '{n} 台已{action}': '{n} done ({action})',
  '{n} 台跳过': '{n} skipped',
  '{n} 台失败：{names}': '{n} failed: {names}',
  这台实例暂时不能远程登录:
    'Remote login is not available for this instance right now',

  // ---- 复制 ----
  复制: 'Copy',
  '已复制 {text}': 'Copied {text}',
  '已复制 IP': 'IP copied',
  已复制密码: 'Password copied',
  已复制新密码: 'New password copied',
  已复制连接命令: 'Command copied',
  '复制失败，请手动选择复制':
    'Copy failed. Select the text and copy it manually',

  // ---- 列表页 ----
  刷新: 'Refresh',
  搜索实例: 'Search instances',
  '按名称、编号或 IP 搜索': 'Search by name, ID or IP',
  按名称或编号搜索: 'Search by name or ID',
  '已选 {n} {unit}': '{n} selected',
  全选: 'Select all',
  '选择 {name}': 'Select {name}',
  '名称 / 编号': 'Name / ID',
  状态: 'Status',
  配置: 'Specs',
  商品: 'Product',
  '公网 IP': 'Public IP',
  '公网 IP / 系统': 'Public IP / OS',
  系统: 'OS',
  地域: 'Region',
  到期: 'Expires',
  操作: 'Actions',
  未分配: 'None',
  未知: 'Unknown',
  默认: 'Default',
  长期: 'Never',
  远程登录: 'Login',
  续费: 'Renew',
  管理: 'Open',
  更多: 'More',
  '{name} 的更多操作': 'More actions for {name}',
  过户: 'Transfer',
  '还没有{what}': 'No {what} yet',
  '选购产品并付款后，几分钟内开通，会出现在这里。':
    'Once you buy a product and pay, it is set up within minutes and shows up here.',
  '没有找到「{q}」。换个词，或者清空搜索。':
    'Nothing matches "{q}". Try another word or clear the search.',
  '这个筛选下没有实例。': 'No instances under this filter.',
  '共 {n} {unit}': '{n} in total',
  '这里共 {n} {unit}，这里只列出前 {max} {unit}':
    '{n} in total; only the first {max} are listed',

  // ---- 详情页：头部和「更多」 ----
  没有找到这台实例: 'Instance not found',
  '它可能已经退订，或者不属于当前账号。':
    'It may have been cancelled, or it belongs to another account.',
  回到实例列表: 'Back to list',
  升级配置: 'Upgrade',
  降低配置: 'Downgrade',
  重置密码: 'Reset password',
  重置: 'Reset',
  退订: 'Cancel service',
  '会生成一个新的系统登录密码，旧密码立即失效。':
    'A new system login password is generated. The old one stops working immediately.',
  '新密码（只显示这一次，请立即保存）':
    'New password (shown only once, save it now)',
  复制并关闭: 'Copy and close',
  '上游没有提供密码，可以用「重置密码」生成一个':
    'No password was provided by the upstream. Use "Reset password" to generate one',
  '退订后「{name}」立即终止，上面的数据全部删除，不能恢复。退订不会自动退款；需要退款请先联系客服，不要先退订。确认的话，请输入实例名称 {name}':
    'Cancelling terminates "{name}" immediately. All data on it is deleted and cannot be recovered. Cancelling does not refund anything automatically; if you need a refund, contact support first and do not cancel yet. To confirm, type the instance name {name}',
  退订实例: 'Cancel instance',
  不退订: 'Keep it',
  退订并删除数据: 'Cancel and delete data',
  名称不一致: 'Name does not match',
  已退订: 'Cancelled',
  已开启自动续费: 'Auto-renew turned on',
  已关闭自动续费: 'Auto-renew turned off',

  // ---- 详情页：提示条 ----
  '这台实例还在开通，开好以后才能开关机、远程登录。一般几分钟内开好，这个页面会自己刷新。':
    'This instance is still being set up. Power actions and remote login become available once it is ready, usually within minutes. This page refreshes by itself.',
  '已暂停：': 'Suspended: ',
  '暂停期间不能开关机和远程登录。':
    'Power actions and remote login are unavailable while suspended.',
  '这台实例{state}，续费后才能开关机和远程登录。':
    'This instance is {state}. Renew it to use power actions and remote login.',

  // ---- 详情页：四个要点 ----
  '另有 {n} 个附加 IP': '{n} additional IP(s)',
  '没有附加 IP': 'No additional IPs',
  长期有效: 'Never expires',
  到期前从余额扣款: 'Charged to balance before expiry',
  未开启: 'Off',
  开通时间: 'Created',

  // ---- 计费方式（parts/shared.ts 的 BILLING_TYPE、CYCLE） ----
  包年包月: 'Subscription',
  按量计费: 'Pay-as-you-go',
  一次性: 'One-time',
  按月: 'Monthly',
  按季: 'Quarterly',
  按半年: 'Semiannual',
  按年: 'Yearly',

  // ---- 详情页：页签 ----
  概览: 'Overview',
  证书: 'Certificate',
  监控: 'Monitoring',
  快照与备份: 'Snapshots & backups',
  网络与防火墙: 'Network & firewall',
  费用: 'Billing',
  这个页签还在迁移: 'This tab is being migrated',
  '{what}，暂时还不能在这里操作。': '{what}. This is not available here yet.',

  // ---- 详情页：概览 ----
  登录信息: 'Login',
  用户名: 'Username',
  端口: 'Port',
  密码: 'Password',
  隐藏: 'Hide',
  显示: 'Show',
  上游没有提供: 'Not provided by upstream',
  '当前角色不能查看密码，请联系主账号':
    'Your role cannot view the password. Ask the account owner.',
  '当前角色不能远程登录，请联系主账号':
    'Your role cannot use remote login. Ask the account owner.',
  '，可在「更多」里重置': '. Reset it under More',
  连接命令: 'Connect',
  配置与计费: 'Configuration & billing',
  计费方式: 'Billing',
  线路: 'Route',
  规格: 'Specs',
  见商品: 'See product',
  到期时间: 'Expires',
  当前负载: 'Current load',
  '最近 1 小时，': 'Last hour · ',
  看监控: 'Monitoring',
  内存: 'Memory',
  出网带宽: 'Outbound',
  最近操作: 'Recent activity',
  成功: 'OK',
  失败: 'Failed',
  '还没有操作记录。': 'No actions yet.',

  // ---- 详情页：监控 ----
  '1 小时': '1h',
  '24 小时': '24h',
  '7 天': '7d',
  '30 天': '30d',
  'CPU 使用率': 'CPU usage',
  内存使用: 'Memory usage',
  '峰值 {v}': 'Peak {v}',
  '峰值 {out} Mbps，入网峰值 {in} Mbps':
    'Peak {out} Mbps, inbound peak {in} Mbps',

  // ---- 详情页：操作记录 ----
  时间: 'Time',
  结果: 'Result',
  操作人: 'By',
  '来源 IP': 'Source IP',
  '只显示最近 {n} 条，共 {total} 条。': 'Showing the latest {n} of {total}.',
  查看全部: 'View all',

  // ---- 操作记录里的动作（parts/shared.ts 的 actionText；没收录的按原样显示） ----
  创建备份: 'Create backup',
  删除备份: 'Delete backup',
  恢复备份: 'Restore backup',
  变更配置: 'Change specs',
  查看登录密码: 'View password',
  添加防火墙规则: 'Add firewall rule',
  删除防火墙规则: 'Delete firewall rule',
  '绑定附加 IP': 'Attach IP',
  '解绑附加 IP': 'Detach IP',
  '挂载 ISO': 'Mount ISO',
  '卸载 ISO': 'Unmount ISO',
  设置反向解析: 'Set rDNS',
  重装系统: 'Reinstall OS',
  救援系统: 'Rescue mode',
  创建快照: 'Create snapshot',
  删除快照: 'Delete snapshot',
  回滚快照: 'Roll back snapshot',
  未知操作: 'Unknown action',
  // 后端跨实例操作记录那份名字里有、原来这张表没有的（总览、产品线总览、操作记录页也按这张表写）
  手工激活: 'Manual activation',
  '调整到期 / 计费': 'Adjust expiry / billing',
  修改主机信息: 'Edit host info',
  打开面板: 'Open panel',
  强制重启: 'Force restart',
  恢复运行: 'Resume',
  挂起: 'Suspend',
  重试开通: 'Retry provisioning',
  下载证书: 'Download certificate',
  提交证书验证: 'Submit certificate validation',
  修改暂停说明: 'Edit suspension note',
  同步信息: 'Sync info',
  转移归属: 'Change owner',
  过户超时失效: 'Transfer expired',
  过户被拒绝: 'Transfer rejected',
  上游通知: 'Provider notification',

  // =====================================================================
  // 第 4 批：2.6.1（#110）合进来之后详情页新加的文字，和 parts/shared.ts 里拼句子用的词条
  // =====================================================================

  // ---- 状态、剩余天数、同步中（parts/shared.ts） ----
  救援中: 'Rescue',
  '救援中，先退出救援': 'In rescue mode — exit rescue first',
  '还剩 {n} 天': '{n}d left',
  周期: 'cycle',
  '{what}同步中，若长时间未完成请联系客服':
    '{what} is syncing. Contact support if it takes too long',

  // ---- 规格补全（parts/shared.ts 的 specExtras） ----
  快照额度: 'Snapshot quota',
  快照: 'Snapshots',
  备份额度: 'Backup quota',
  备份: 'Backups',
  'IP 数': 'IPs',
  '附加 IP 额度': 'Extra IP quota',
  '附加 IP': 'Extra IPs',
  网络类型: 'Network type',
  网络: 'Network',
  流量额度: 'Traffic quota',
  流量: 'Traffic',
  '{n} GB / 月': '{n} GB / mo',
  经典网络: 'Classic network',
  'VPC 专有网络': 'VPC',

  // ---- 操作记录里的动作（2.6.1 新加的） ----
  修改备注: 'Edit note',
  进入救援系统: 'Enter rescue mode',
  退出救援系统: 'Exit rescue mode',
  扩展操作: 'Extension action',

  // ---- 头卡：刷新、备注、在线连接 ----
  刷新状态: 'Refresh status',
  '备注：': 'Note: ',
  编辑备注: 'Edit note',
  '给这台实例写个备注，方便认出它。最多 {n} 个字，留空就是清空备注。':
    'Add a note to help you recognize this instance. Up to {n} characters; leave empty to clear it.',
  '例如：生产库，别乱重启': 'e.g. Production DB, do not reboot',
  '最多 {n} 个字': 'Up to {n} characters',
  备注已保存: 'Note saved',
  备注已清空: 'Note cleared',
  在线连接: 'Web console',
  '新窗口打开上游面板 / Web SSH':
    'Open the provider panel / Web SSH in a new window',
  '浏览器拦下了新窗口，请允许本站弹出窗口后再试':
    'The browser blocked the new window. Allow pop-ups for this site and try again',
  '暂时打不开面板，请稍后再试':
    'The panel cannot be opened right now. Please try again later',

  // ---- 「更多」菜单：硬重启、救援中 ----
  '不等系统响应，直接断电重启': 'Power-cycles without waiting for the OS',
  '「{name}」会立即硬重启：不等系统响应、直接断电重启，未保存的数据会丢失。只在系统卡死、普通重启没反应时使用。':
    '"{name}" will be force-restarted right away: power is cut without waiting for the OS, and unsaved data will be lost. Use only when the system is frozen and a normal restart does not work.',
  '实例正在救援系统里，开机、关机、重启、硬关机、硬重启、重装系统都先停用；远程登录照常。':
    'The instance is in rescue mode. Start, stop, restart, force stop, force restart and reinstall are disabled for now; remote login still works.',
  '去「系统」退出救援': 'Exit rescue in the OS tab',

  // ---- 到期卡、配置与计费 ----
  '续费价 {price}': 'Renews at {price}',
  续费价格: 'Renewal price',

  // ---- 概览：流量块 ----
  '本周期额度 {v}': 'Quota this cycle: {v}',
  本周期额度: 'Quota this cycle',
  已用: 'Used',
  剩余: 'Left',
  流量已用: 'Traffic used',
  '已用 {v}%': '{v}% used',
  按天明细见: 'Daily breakdown under',
  '「监控」': 'Monitoring',
  '流量快用完了，需要加流量请': 'Traffic is almost used up. To get more, ',
  提工单: 'open a ticket',
  '加流量：{name}': 'More traffic: {name}',

  // ---- 监控：硬盘 IO、网卡带宽、每日流量 ----
  '硬盘 IO': 'Disk I/O',
  '读峰值 {read} MB/s，写峰值 {write} MB/s':
    'Peak read {read} MB/s, write {write} MB/s',
  读: 'Read',
  写: 'Write',
  网卡带宽: 'Network',
  '出峰值 {out} Mbps，进峰值 {in} Mbps': 'Peak out {out} Mbps, in {in} Mbps',
  出网: 'Out',
  入网: 'In',
  每日流量: 'Daily traffic',
  '{range}，合计 {sum} / 额度 {quota}': '{range}, total {sum} / quota {quota}',
  '{range}，合计 {sum}': '{range}, total {sum}',
  '{from} 至 {to}': '{from} to {to}',
  '{date} 今天': '{date} today',
  '{date}：进 {in}，出 {out}': '{date}: in {in}, out {out}',
  暂时没有数据: 'No data yet',

  // ---- 插件自定义动作（parts/action-runner.vue） ----
  '请填写{name}': 'Please enter {name}',
  不选: 'None',
  执行: 'Run',
  已执行: 'Done',
  '只显示这一次，请立即保存。': 'Shown only once — save it now.',
  我已保存: 'I have saved it',

  // =====================================================================
  // 第 4 批：详情里的各页签和弹窗（快照与备份、网络与防火墙、系统、费用、证书、过户）
  // =====================================================================
  名字不符合要求: 'Invalid name',
  '说明最多 {n} 个字': 'Description: up to {n} characters',
  已开始创建快照: 'Creating snapshot…',
  '回滚到快照「{name}」后，这之后写入磁盘的数据都会丢失，实例会重启。':
    'Rolling back to snapshot "{name}" discards everything written to disk since then, and the instance will restart.',
  回滚: 'Roll back',
  已开始回滚: 'Rollback started',
  '删除快照「{name}」？删除后不能恢复。':
    'Delete snapshot "{name}"? This cannot be undone.',
  快照已删除: 'Snapshot deleted',
  '备份整台实例需要几分钟到几十分钟，期间实例可以正常使用。':
    'Backing up the whole instance takes from a few minutes to tens of minutes. The instance stays usable meanwhile.',
  已开始创建备份: 'Creating backup…',
  '备份整台实例需要几分钟到几十分钟，期间实例可以正常使用。可以写个备注，方便以后认出这份备份（选填，最多 {n} 个字）。':
    'Backing up the whole instance takes from a few minutes to tens of minutes. The instance stays usable meanwhile. You can add a note to recognize this backup later (optional, up to {n} characters).',
  '例如：升级前': 'e.g. before upgrade',
  '备注最多 {n} 个字': 'Note: up to {n} characters',
  '恢复到 {time} 的备份后，当前磁盘上的数据会被覆盖，实例会重启。':
    'Restoring the backup from {time} overwrites the data currently on disk, and the instance will restart.',
  恢复: 'Restore',
  已开始恢复: 'Restore started',
  '删除 {time} 的备份？删除后不能恢复。':
    'Delete the backup from {time}? This cannot be undone.',
  备份已删除: 'Backup deleted',
  磁盘: 'Disk',
  '还没有快照。改配置、升级软件之前打一个，出问题可以一键回到那一刻。':
    'No snapshots yet. Take one before changing configuration or upgrading software, so you can roll back if something goes wrong.',
  大小: 'Size',
  '还没有备份。备份保存在另一套存储上，整机损坏时也能恢复。':
    'No backups yet. Backups are kept on separate storage and can restore the instance even if the whole machine is lost.',
  '给快照起个名字：字母或数字开头，只能用字母、数字、下划线、点和连字符，最长 64 个字符。':
    'Name the snapshot: start with a letter or digit; use only letters, digits, underscores, dots and hyphens; up to 64 characters.',
  '例如 before-upgrade': 'e.g. before-upgrade',
  '选填，最多 {n} 个字': 'Optional, up to {n} characters',
  '例如：升级 nginx 之前': 'e.g. before upgrading nginx',
  '{ip} 的反向解析要指向哪个域名？这个域名的正向解析也要指回这个 IP，否则邮件服务器不认。':
    "Which domain should the reverse DNS of {ip} point to? The domain's forward record must point back to this IP, or mail servers will reject it.",
  改反向解析: 'Edit rDNS',
  '请填一个域名，如 mail.example.com': 'Enter a domain, e.g. mail.example.com',
  '反向解析已提交，生效需要几分钟':
    'Reverse DNS submitted. It takes a few minutes to take effect.',
  '请填写正确的 IP 地址': 'Enter a valid IP address',
  '网关不是正确的 IP 地址': 'The gateway is not a valid IP address',
  '掩码位数填 1 到 128 之间的整数，如 24':
    'Prefix length must be an integer from 1 to 128, e.g. 24',
  '已绑定，实例下次启动时生效':
    'Bound. Takes effect the next time the instance starts.',
  '解绑后 {ip} 不再属于这台实例，指向它的访问会中断。实例下次启动时生效。':
    'After unbinding, {ip} no longer belongs to this instance and traffic to it will stop. Takes effect the next time the instance starts.',
  解绑: 'Unbind',
  '已解绑，实例下次启动时生效':
    'Unbound. Takes effect the next time the instance starts.',
  入: 'In',
  出: 'Out',
  允许: 'Allow',
  丢弃: 'Drop',
  '端口写法不对。单个 80，多个 80,443，一段 8000:8100':
    'Invalid port format. Single: 80; several: 80,443; range: 8000:8100',
  规则已添加: 'Rule added',
  '删除这条规则？删除后立即生效。':
    'Delete this rule? It takes effect immediately.',
  删除规则: 'Delete rule',
  规则已删除: 'Rule deleted',
  '安全提醒：': 'Security notice: ',
  '实例的端口默认全部对外开放，容易被扫描和暴力破解。建议只放行要用的端口，SSH（22）、远程桌面（3389）限制来源 IP。':
    'All ports of the instance are open to the internet by default, which invites scanning and brute-force attacks. Allow only the ports you need, and restrict the source IPs for SSH (22) and Remote Desktop (3389).',
  '查看安全组配置教程 →': 'Security group guide →',
  网关: 'Gateway',
  反向解析: 'Reverse DNS',
  '主 IP': 'Primary IP',
  '没有取到 IP 信息。': 'Could not load IP information.',
  防火墙规则: 'Firewall rules',
  '{n} 条': '{n} rule(s)',
  添加规则: 'Add rule',
  方向: 'Direction',
  协议: 'Protocol',
  来源: 'Source',
  动作: 'Action',
  任意: 'Any',
  '（已停用）': ' (disabled)',
  '还没有规则，所有端口都没有限制。建议至少限制 SSH / 远程桌面的来源地址。':
    'No rules yet, so no port is restricted. At least restrict the source addresses for SSH / Remote Desktop.',
  '填服务商分配给你的附加 IP。能绑定的数量由购买的规格决定，网络配置在实例下次启动时生效。':
    'Enter the additional IP assigned by your provider. How many you can bind depends on the plan you bought; network settings take effect the next time the instance starts.',
  '如 203.0.113.11': 'e.g. 203.0.113.11',
  掩码位数: 'Prefix length',
  '选填，如 24': 'Optional, e.g. 24',
  入方向: 'Inbound',
  出方向: 'Outbound',
  '留空表示全部；如 80,443 或 8000:8100':
    'Leave empty for all; e.g. 80,443 or 8000:8100',
  来源地址: 'Source address',
  '留空表示任意；如 198.51.100.0/24':
    'Leave empty for any; e.g. 198.51.100.0/24',
  '选填，方便以后认出这条规则': 'Optional, helps you recognize this rule later',
  先选一个系统版本: 'Pick an OS version first',
  '重装为「{image}」会清空系统盘上的全部数据。部分机型重装时会整机重建，这台机器的快照也会一起删除；重要数据请先备份到这台机器以外的地方。确认的话，请输入实例名称 {name}':
    'Reinstalling with "{image}" erases everything on the system disk. On some machine types the whole machine is rebuilt and its snapshots are deleted too; back up important data somewhere outside this machine first. To confirm, enter the instance name {name}',
  清空系统盘并重装: 'Erase system disk and reinstall',
  '已开始重装。新系统的密码（只显示这一次）':
    'Reinstall started. Password for the new system (shown only once)',
  '已开始重装，一般几分钟内完成':
    'Reinstall started. It usually finishes within a few minutes.',
  请先选一个镜像: 'Pick an image first',
  '已挂载，重启实例后可以从光驱启动':
    'Mounted. Restart the instance to boot from the CD drive.',
  已卸载: 'Unmounted',
  '实例会重启进入救援系统，原来的系统盘以数据盘的形式挂载，修好后记得退出救援。':
    'The instance will restart into the rescue mode with the original system disk attached as a data disk. Remember to exit rescue mode when you are done.',
  '实例会重启回到原来的系统。':
    'The instance will restart back into its original system.',
  进入救援: 'Enter rescue',
  退出救援: 'Exit rescue',
  '已进入救援系统。临时密码（只显示这一次）':
    'Entered rescue mode. Temporary password (shown only once)',
  已发送进入救援指令: 'Enter-rescue command sent',
  已发送退出救援指令: 'Exit-rescue command sent',
  当前系统: 'Current OS',
  '重装会清空系统盘上的全部数据。部分机型重装时会整机重建，快照也会一起删除；重要数据请先备份到这台机器以外的地方。':
    'Reinstalling erases everything on the system disk. On some machine types the whole machine is rebuilt and its snapshots are deleted too; back up important data somewhere outside this machine first.',
  '救援中，先退出救援：在救援系统里不能重装，先在下面退出救援。':
    'In rescue mode — exit rescue first: reinstall is not available in rescue mode. Exit rescue below first.',
  '没有取到可用的系统镜像，请稍后再试或提交工单。':
    'No OS images available. Please try again later or open a ticket.',
  '光驱（ISO）': 'CD drive (ISO)',
  '把安装镜像挂到实例的光驱上，用来自己装系统或加载驱动。当前挂载：':
    "Mount an installation image on the instance's CD drive to install an OS yourself or load drivers. Currently mounted: ",
  没有挂载: 'Nothing mounted',
  选择镜像: 'Select image',
  没有可用的镜像: 'No images available',
  '（{size}）': ' ({size})',
  挂载: 'Mount',
  卸载: 'Unmount',
  '系统起不来、密码进不去时用：实例从一个临时系统启动，原来的系统盘作为数据盘挂上，可以进去修配置、拷数据。':
    'Use this when the system will not boot or you cannot log in: the instance boots from a temporary system with the original system disk attached as a data disk, so you can fix configuration or copy data out.',
  已经在救援系统里: 'Already in the rescue mode',
  当前不在救援系统中: 'Not in the rescue mode',
  第三方交易号: 'Transaction no.',
  // 支付方式的名字是后端给的中文；系统自带的几种在这里翻（对公转账、支付宝、微信支付在别的词表里已有）
  余额: 'Balance',
  '这台实例还没有费用记录。': 'No billing records for this instance yet.',
  签发失败: 'Issuance failed',
  已签发: 'Issued',
  待验证: 'Pending validation',
  'DNS 解析验证': 'DNS validation',
  邮箱验证: 'Email validation',
  文件验证: 'File validation',
  '证书（PEM）': 'Certificate (PEM)',
  '私钥（PEM）': 'Private key (PEM)',
  证书链: 'Certificate chain',
  原始数据: 'Raw data',
  '验证通过，证书已签发': 'Validated. The certificate has been issued.',
  '还没有验证通过。DNS 记录生效通常要几分钟到一小时，稍后再试':
    'Not validated yet. DNS records usually take from a few minutes to an hour to take effect. Try again later.',
  '下载失败，请稍后再试': 'Download failed. Please try again later.',
  验证方式: 'Validation method',
  未指定: 'Not specified',
  签发后显示: 'Shown after issuance',
  渠道单号: 'Provider order no.',
  暂无: 'None',
  '暂时取不到证书订单，请稍后点「刷新」。':
    'Could not load the certificate order. Click "Refresh" in a moment.',
  '正在准备…': 'Preparing…',
  下载证书包: 'Download certificate bundle',
  查看证书内容: 'View certificate',
  域名验证: 'Domain validation',
  '正在校验…': 'Checking…',
  '我已完成，立即校验': 'Done — check now',
  '按下面的信息添加 DNS 解析记录或上传验证文件，生效后点「立即校验」。DNS 记录通常要几分钟到一小时才生效。':
    'Add the DNS record or upload the validation file shown below, then click "Check now" once it is live. DNS records usually take from a few minutes to an hour to take effect.',
  值: 'Value',
  '验证信息还没有生成，请稍后点「刷新」。':
    'Validation details are not ready yet. Click "Refresh" in a moment.',
  证书内容: 'Certificate',
  '私钥等同于证书的密码，不要发给别人，也不要放进公开的代码仓库。':
    "The private key is the certificate's password. Do not send it to anyone or put it in a public code repository.",
  这台实例现在不能过户: 'This instance cannot be transferred right now',
  '请填写对方的账号、手机或邮箱':
    "Enter the recipient's account, phone or email",
  '{date} 到期': 'Expires {date}',
  已发起过户: 'Transfer started',
  单号: 'No.',
  '。对方在 {time} 前接受才生效，到时没处理会自动失效。':
    '. It takes effect only if the recipient accepts before {time}; otherwise it expires automatically.',
  '对方处理之前，你可以在「账号中心 › 实例过户」里撤回。':
    'Until the recipient responds, you can withdraw it under Account › Instance transfers.',
  查看过户记录: 'View transfers',
  '对方接受后，实例连同附加 IP、自动续费设置一起转给对方。':
    'Once accepted, the instance, its extra IPs and auto-renew setting move to the recipient.',
  '只含这台实例、还没付过款的待支付账单会作废。':
    'Unpaid bills that contain only this instance and have had no payment will be voided.',
  '对方 72 小时内没处理会自动失效；处理之前你可以撤回。':
    'It expires if the recipient does not respond within 72 hours; you can withdraw before that.',
  转给谁: 'Transfer to',
  '对方的登录账号、手机号或邮箱': "Recipient's login account, phone or email",
  '对方要先在本站注册。填错了不会转到别人名下：对方不接受就不生效。':
    'The recipient must already have an account on this site. A typo will not hand it to someone else: nothing happens unless the recipient accepts.',
  留言: 'Message',
  '选填，对方看得到': 'Optional, visible to the recipient',
  '没能提前检查这台实例能不能过户，提交时会再检查一次。':
    'Could not check in advance whether this instance can be transferred. It will be checked again when you submit.',
  发起过户: 'Start transfer',
  '过户时这台机器会关机重启一次，内网 IP 可能会变。请先保存好数据，和对方约好时间。':
    'This instance will shut down and restart once during the transfer, and its private IP may change. Save your data and agree on a time with the recipient first.',

  // =====================================================================
  // 第 4 批：实例列表（2.6.1 新加的）、操作记录、产品线总览、跳转页，首页总览的到期清单
  // =====================================================================
  // ---- 量词 ----
  台: '',
  张: '',

  // ---- 实例列表（2.6.1 加的客户备注） ----
  '备注：{text}': 'Note: {text}',

  // ---- 操作记录 ----
  所有实例: 'All instances',
  全部时间: 'All time',
  '近 7 天': 'Last 7 days',
  '近 30 天': 'Last 30 days',
  开始日期: 'Start date',
  结束日期: 'End date',
  至: 'to',
  开始日期不能晚于结束日期: 'The start date cannot be after the end date',
  业务线: 'Product line',
  业务: 'Product line',
  全部业务: 'All product lines',
  操作类型: 'Action type',
  全部操作人: 'Anyone',
  '只看实例 #{id}': 'Instance #{id} only',
  取消只看这一台: 'Show all instances',
  已不在本账号名下: 'No longer in this account',
  参数: 'Params',
  收起: 'Hide',
  这个条件下没有操作记录: 'No activity matches these filters',
  '开关机、重装系统、快照、过户这些操作做过之后会记在这里。':
    'Power actions, reinstalls, snapshots and transfers are logged here.',
  '续费、升级和降低配置是通过订单办的，不记在这里，请到{link}查看。':
    'Renewals, upgrades and downgrades go through orders and are not logged here. See {link}.',

  // ---- 操作人（后端没给名字时按类型写） ----
  平台管理员: 'Platform admin',
  '用户 #{id}': 'User #{id}',
  本账号: 'This account',
  // 「系统」在实例页是操作系统（OS）；这里是操作人
  'inst:系统': 'System',

  // ---- 后端给的字（跨实例操作记录接口）----
  // 操作类型的分组名（操作记录页的筛选下拉框，后端 activity_service 的 Groups）
  开关机: 'Power',
  密码与登录信息: 'Password & login info',
  防火墙: 'Firewall',
  'IP 与反解': 'IPs & rDNS',
  'ISO 挂载': 'ISO',
  救援模式: 'Rescue mode',
  远程控制台与面板: 'Console & panel',
  变配: 'Change specs',
  到期与计费调整: 'Expiry & billing',
  过户与转移: 'Transfers',
  开通与同步: 'Provisioning & sync',
  // 后端那份操作名里和前端动作表叫法不一样的几个。页面现在先按前端的表写（activity-text.ts 的 activityAction），
  // 正常用不到；留着是给「前端表里没有、后端有名字」的情况兜底
  打开远程控制台: 'Open remote console',
  强制关机: 'Force stop',
  '绑定 IP': 'Attach IP',
  '解绑 IP': 'Detach IP',
  设置反解: 'Set rDNS',

  // ---- 后端给的操作名里，别的词表还没有的几个过户类 ----
  过户被平台取消: 'Transfer cancelled by platform',
  过户转出: 'Transferred out',
  过户转入: 'Transferred in',

  // ---- 产品线总览 ----
  '还没有{title}': 'No {title} yet',
  '买了之后，数量、运行状态和到期情况会显示在这里。':
    'Once you buy one, its count, status and expiry will show up here.',
  '{title}数量': '{title}',
  '运行中 {n} {unit}': '{n} running',
  '服务中 {n} {unit}': '{n} active',
  '，7 天内到期 {n} {unit}': ', {n} expiring within 7 days',
  运行状态: 'Status',
  '7 天内到期，没开自动续费': 'Expiring within 7 days, auto-renew off',
  '已过期，还没续费': 'Expired, not renewed yet',
  服务中的没开自动续费: 'Active, auto-renew off',
  '未来 {n} 天，含已过期的': 'Next {n} days, incl. expired',
  '未来 {n} 天没有要到期的{title}。':
    'No {title} expiring in the next {n} days.',
  全部操作记录: 'Full activity log',
  '已转出 #{id}': 'Transferred out #{id}',

  // ---- 只知道实例 ID 时的跳转页 ----
  没有可以查看实例的业务: 'No product line to show instances for',
  '可能还没有购买过产品，或者对应的业务已经下线。':
    'You may not have bought anything yet, or the product line has been retired.',
  回到总览: 'Back to overview',
};

export default en;

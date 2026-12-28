# 数据迁移：从魔方财务 3.x / 魔方业务管理系统 v10 的备份导入

> 2026-09-01 起。模块 `extension.interop`（`APP_MODULE_INTEROP_ENABLED`，默认开），
> 后台入口「平台运维 → 数据迁移」，命令行 `go run ./tools/migrate-from`。
> 设计文档见工作区根 `mofang-interop-plan-2026-08-31.html`。

## 1. 流程

一次导入 = 一条 `migration_jobs` 任务，四步：

| 步 | 做什么 | 写库？ |
|---|---|---|
| 探测 | 流式扫备份：识别来源（`shd_` → mofang3，`idcsmart_` → zjmf10）、表清单与行数、跳过日志表；读出客户/商品/实例/订单等对象数与摘要（实例状态分布、密码方案、余额合计、上游与服务器清单） | 否 |
| 预演 | 走一遍完整写入逻辑但不写库，出与正式导入同形状的报告（新建/复用/跳过/失败 + 需关注清单） | 否（只读查重） |
| 执行 | 真写；每条目标行登记 `migration_links` | 是 |
| 撤回 | 先查迁移之后有没有新的业务数据，有就整批拒绝；没有才按任务删本批 `created` 的行，`balance` 反向调账，`matched` 不动 | 是（一个事务，出错整体回滚） |

幂等：再次执行只补没登记的对象，**已经导入的余额、到期日、状态不会更新**。所以先试迁移、后正式割接的，割接前先撤回试迁移，再用最新备份正式执行；不要在试迁移上面直接再跑一次。

重跑时会核对登记过的客户和机器：老系统里的余额或到期日在上次导入以后变过、和这份备份对不上的，逐条列成错误（`balance_changed` / `due_changed`，写明当初导入的、备份里的、现在的），总数在 `report.drift`。只列不改。客户在本平台花掉、充值、续费引起的不同不算；导入时的到期日记在机器的 `extra.imported_due`，更早版本导入的没有这个标记，只列老系统到期更晚的。

核对只管余额和到期日，下面几种**不会报**，割接前要自己看：

- 更早版本导入的机器（没有到期日标记），老系统里后来到期日提前了的；
- 余额在两边正好变成一样多的（比如老系统和本平台各花掉同样的钱）；
- 老系统里后来暂停、停用或删除的客户和机器。

### 同一来源同时只准一个任务导入

同一来源系统有任务正在导入时，别的任务点执行会被拒绝（「同一来源的迁移任务 #N 正在导入，等它结束再执行」），命令行导入和后台任务互相也拦，导入没结束也不能撤回同一来源的任务；探测、预演不写库，不拦。期初余额另有一道保险：登记时发现别的任务已经入过，这一笔整个不入，报告里提醒核对这位客户的余额。实现见 `biz/service/migration_service/run_lock.go`。

### 取消和中断

- 取消只在两条之间生效：手上那一条写完整（目标行、期初入账、登记同一个事务）才停，停下以后状态是 `cancelled`。已写入的都登记过，可以再次执行补齐，也可以撤回。
- 执行中的任务每 15 秒刷新一次 `updated_at`。服务重启、进程退出留下的「执行中」，2 分钟没有刷新就当中断了：下次看列表、看详情、执行、取消、撤回时自动改成 `failed` 并写明原因，之后同样能补齐或撤回。早先版本取消后卡在「执行中」的任务也这样收尾。被判中断以后又撤回或重新执行过的任务，晚到的旧一次不会再改它的状态。
- 取消接口返回 `cancelled=true` 只表示已经发出取消，以任务状态为准。

### 撤回

撤回会删掉客户、资金账户、机器这些「根」，所以只适合刚迁完、还没有新业务的时候。规则（`biz/service/migration_service/rollback.go`）：

- **有新数据就整批拒绝**，一行不动，并按种类列出来：充值和支付单（充值没有订单，单独查）、余额变动、新订单、续费或升降配过的机器、新工单、迁移工单上的新回复、新机器、新账单、退款、提现、优惠券、实名、合同、发票申请、域名、企业邮箱、备案、子账号、代理商、机器过户、推广佣金、在本平台开通过的机器，以及别的客户买了迁移来的商品。后来的迁移任务又往这批客户名下写了数据的，要先撤后面那个任务。
- 「新」按身份判断：挂在这批客户 / 机器 / 商品下面、又没有 `migration_links` 登记的，就是后来产生的。工单回复没有逐条登记，按时间判断。
- 客户点了充值、还没付款，也会留下一张支付单，同样挡住撤回（对方随时可能付款）。
- 「在本平台开通过的机器」（`provisioned`）指迁来时还没开通、后来在本平台开通的：开通成功、正在开通、等着自动重试、请求发到过上游的，以及管理员手工开通的都算；到期停机、同步信息这类系统自己做的不算。
- 迁到已有客户名下的（`matched`），客户自己的账号、余额、数据不动，只扣回当初入的期初余额；余额不够扣（已经花掉）也算有新数据，拒绝。几个老客户并进同一个账号的，按合计入账比。
- 检查、反向调账、删除、改任务状态在同一个事务里，任何一步失败整体回滚。
- 迁移建的客户分组、工单部门、代理等级、优惠券模板、商品分类、接入点、管理员，后来又被别的数据用上的留着不删，登记改成 `matched`，再迁一次接着用。
- 任务详情接口 `GET /api/v1/admin/migration/jobs/:id` 的 `data.rollback` 给出现在能不能撤回：`allowed`、`reason_code`（`busy` / `other_job_running` / `rolled_back` / `nothing_written` / `new_data` / `check_failed`）、`reason`、`blockers[{kind,title,count,samples}]`；撤回被拒时应答的 `data.rollback` 同样形状。

登记过的商品分类在本地被删了（2.6 起）：重跑时不再拿它当目标。这次有新商品 / 新子分组要放进去，就按来源重建一个
（编码加 `-r2`、`-r3`…，因为编码唯一键连软删的行也算），登记改指新分类并记到本次任务名下，报告里有一条 warn；
没有新东西要放就不重建，删掉的空分类不会每跑一次就冒出来；已经导入的商品不挪。「迁移商品」兜底分类同理
（以前编号缓存在进程里，删掉后同一进程再跑会挂回删掉的那个，换了进程则撞唯一键、整个任务失败）。

## 2. 备份文件

不走浏览器上传（几 GB 过不了 4MB 的请求体上限）。把文件放到 **本地存储根目录（`APP_STORAGE_LOCAL_ROOT_PATH`）下的 `migrations/`**，页面从 `GET /api/v1/admin/migration/files` 里选；也可填服务器绝对路径。支持 `.sql` / `.sql.gz` / `.zip` / `.tar.gz`（宝塔备份）。

解析器 `pkg/mysqldump`：纯 Go 流式解析 mysqldump / phpMyAdmin 产物，常数内存；日志表（`_log` / `run_croning` …）按字节跳过。3.7.6 的 2.87GB 备份（其中 2.4GB 是 `shd_activity_log`）4.5 秒扫完。

## 3. 映射（`pkg/interop/migrate`）

来源 → 中间模型 `Dataset`（与来源无关）→ 写入器（`biz/service/migration_service/writer.go`）。再接一个系统只写一个 `Source`。

| 来源 | 本平台 | 说明 |
|---|---|---|
| 客户 | `users` + `tenants` + 现金 `asset_accounts` | 只按邮箱、手机认人，对上已有账号则复用；用户名相同不算同一个人，撞了加 `_<来源id>` 后缀新建。见下「认人」 |
| 客户余额 | 一笔调账（`repo.AssetRepo.AdminAdjustAssetAccount`） | AT + TR 双账，三表对账不动；每个来源客户只入一次（登记 `client_balance`）；负余额照扣 |
| 账单 / 余额流水 / 支付流水 | `legacy_records`（只读） | 客户详情「历史记录」页签；**不进** `transaction_records` / `asset_transactions` |
| 客户分组 / 管理员 / 商品分类 / 工单部门 | 同名复用，否则新建 | 管理员密码重置 |
| 上游供应商（`shd_zjmf_finance_api` / `idcsmart_supplier`） | `provisioner_endpoints`（`mofang_finance` / `zjmf`） | v10 的 DES 密文解开后带入；**魔方财务 3.x 的凭据是另一套加密（闭源、ionCube），解不开就留空**并在报告里点名，导入后到「插件管理 → 接入点」手填——绝不把密文当密码写进去 |
| 魔方云服务器（`server_type=dcimcloud` / `module=mf_cloud`） | `provisioner_endpoints`（`mofang`） | 同上。3.x 的 `accesshash` 是模块设置文本（`user_prefix: / account_type:admin`），**不当 access-token**（插件见到 token 就不走账号密码）。其余模块（宝塔 / toplink / agent）不建接入点 |
| 商品 + 定价 | `products` + `pricing_plans` | 3.x 的按周期列（`monthly / quarterly …`，-1 跳过）；v10 只有展示价。开通路由：上游商品 → 对应插件接入点，魔方云 → `mofang`，其余 `manual`（`auto_provision=false`）。资源类型：魔方云**按接入点各建一个**（编码 `mofang_ep<接入点id>`，名称 = 接入点名，如「魔方云·国内主控」），其它一个插件一个（`mig_<插件>`：手动开通 / 魔方财务上游（老财务） / 魔方 V10 上游） |
| 可配置项 + 子项价（`shd_product_config_*` + `shd_pricing` type=configoptions） | `spec_templates` / `spec_options` + 规格计价项 | 每个子项各周期的价写成 `tiered` 计价项 + 阶梯（区间 [本档值, 下一档值)，固定费 = 本档价），`metadata.source=migration`；整机价 = 周期基础价 + Σ 子项价，与魔方一致。见下「规格与规格价」 |
| `ImportProducts` / `--skip-products` | 商品、分组、各周期价目表默认导入；关闭后实例/订单挂到占位商品 `mig-<sys>-unknown`，等级型商品仍参与代理等级识别 |
| 实例 | `service_instances` + `service_instance_hosts` | Active→运行 / Suspended→暂停 / Pending→待开通 / 已过期按 due 判；Deleted/Cancelled 默认跳过（口径「已删除的实例」打开后导为已终止）；`external_id`：上游主机 id（3.x 的 `dcimid`、v10 的 `upstream_host_id`）或魔方云实例 id；密码：v10 的 DES 密文可解，3.x 的格式不同（原样留在 `raw.password_enc_legacy`，接管后用「拉取信息」从渠道取） |
| 订单 | `orders` + `order_items` | 3.x 的订单类型/明细来自关联账单；无商品的明细挂占位商品 `mig-<系统>-unknown`；`extra.imported=true`，不生成账单/支付事件。状态：已付 → 已支付（1，同时带 `extra.provisioned_at`，免得开通对账把最近付款的再办一遍）、没付 → 已关闭（4）、已退款 → 已退款（3）、其余 → 已关闭（4）。3.x 付没付以关联账单为准（`Pending` 但账单已付算已付，`Active` 但账单没付算没付），付款时间订单上没有就取账单的；V10 取订单的 `pay_time`，没有就取收款流水的时间。老系统里真没有付款时间的留空，报告汇总提醒一条 `order_no_pay_time` |
| 工单 | `tickets` + `ticket_replies` | 状态按标题归到 待处理/处理中/已关闭 |
| 优惠码 / 知识库 / 公告 | `coupon_templates` / `kb_articles` / `announcements` | percent→discount_rate，fixed→discount_amount；override/free 跳过 |

### 认人（`biz/service/migration_service/accounts.go`）

- 邮箱（不分大小写）或手机和已有账号相同 → 沿用那个账号，报告里提醒 `matched_account`；同一批里两个老客户邮箱或手机相同 → 并到一个账号，提醒 `same_contact`。
- 邮箱和手机分别对上两个不同的账号 → 不导入这位客户，报错 `account_conflict`，两个账号都写出来，核对清楚再重跑。
- 对上已删除的用户 → 不导入，报错 `deleted_account`（邮箱、手机的唯一键连已删除的一起算，建不了新账号）。
- 对上的是别人团队里的子账号 → 不导入，报错 `sub_account`，写明是哪个客户的子账号。给他单独建客户资料的话，他以后就进不了原来的团队。
- 按邮箱、手机认人，靠的是账号自己注册时验证过。后台建的客户没有验证这一步，联系方式填错就会认错人：导入前请管理员核对后台建的那些客户，导入后按 `matched_account` 逐个看一眼。
- 用户名相同不算同一个人：换个名字新建，提醒 `username_renamed`，要通知客户用邮箱、手机或新用户名登录。
- 格式不对的邮箱、手机（「0」「无」、座机）不拿来认人；和别人重复时不写进登录账号，原文留在客户资料里，提醒 `contact_dropped`。国家码不是 86 的手机存成带国家码的写法。
- 预演把同一份备份里前面的客户也算进去，重名、同邮箱、冲突都会列出来，数字和正式执行一致。

### 规格与规格价（`biz/service/migration_service/specs.go`）

- **取值**：子项「机器值|显示名」的机器值作取值（`2048|2G` → 2048）。机器值在同一配置项里重复（`1|E5-2650V2*2`、`1|E5-2696V2*2`），或带价却不是数字（`SSD|固态盘`）时，渠道不读取值的项改用**来源子项 id** 作取值，一个子项都不丢、照样能按档计价；实例按它在来源里选中的子项 id（`Host.SpecOptionIDs`）对上。
- **编码**：`code|名称` 取 code；纯中文名按英数字拼编码，商品内撞了带上来源 id（`uk_st_product_code`）。
- **实例快照的键**：来源读取器写的键不一定是编码——没有字段名的配置项写的是显示名（「独立IP(100G)」），V10 写的是没拆开的整串「字段|显示名」「机器值|显示名」。规格方案把这些写法都登记到同一个编码上，快照统一翻成编码；对不上的话升降配时这一项的钱会从报价里消失。显示名和别的配置项的真字段名相同时以真字段名为准；两个配置项同名又分不清的不翻译，报告里提醒。新旧两个键都在时（升降配按编码写过新键）：新键是空的或 0 才用旧键的值；两边一样就去掉旧键；都有值又不一样的，两个键都不动，在报告里列出来让人核对——新键上多半是客户在本平台加过配置、付了钱的，不能悄悄改小。
- **顺序与默认值**：配置项按 `order`、子项按 `sort_order`（再按 id）排，和魔方下单页一致；下拉规格的默认值 = 第一个没隐藏的子项（购买页默认选它）。按 id 排时「备份数量 / 快照数量」第一个是收费的「2个」，客户不动就多付钱。
- **数量型（拖动条）**：配置项有 `qty_minimum` / `qty_maximum` 的（类型 4 数量、7/9/11/14 数量拖动、15/18/19 阶梯）→ 滑块规格，带取值范围、单位，默认最小值；实例里存数量。子项是一段段数量区间 `[qty_minimum, qty_maximum]`，价是该段每单位的价，魔方**按段累进**：段内单位数 = min(数量, 段尾) − max(段首−1, 0)（拿备份里的升降级记录核对过：IP 1→254 每月 +7590 = 253×30，数据盘 30→500 +117.5 = 470×0.25）。只有一段且从 0/1 起 → `per_unit` 计价项；否则 `tiered`，每段固定费 = 前面各段累计 − 本段单价×max(段首−1, 0)（常为负，抵掉免费的基础量），段间空档单价 0。`min_quantity` = 范围最小值（从 0 起必须是 0，否则不加也按 1 个收）。
- **魔方云商品**按插件（`plugins/provisioner/mofang.go`）的口径翻译：
  - 只有一个取值的 `area` / `node` / `in_bw` → 商品开通参数 `region` / `node` / `in_bw`，不再是规格；`system_disk_size` 的「lin:40,win:50」取 Linux 容量进开通参数（Windows 容量没有对应，报告里提醒）；
  - `memory`（MB）→ `memory_gb`（GB）；`data_disk_size` → `data_disk`；数量型的 `system_disk_size` → `system_disk`；`system_disk_io_limit` / `data_disk_io_limit` 的限速串 → `system_disk_perf` / `data_disk_perf` 档位（普通 1 / SSD 2 / NVMe 3；两个子项认成同一档时第二个往上找空档，如「SSD硬盘」2、「企业高效硬盘」3，三档用完的不迁并提醒）；
  - 插件要读的项保留机器值，机器值重复的只留第一个并提醒；
  - 实例规格快照按同一映射翻译。
- 不是数字又必须保留机器值的项（魔方云的 `network_type` 这类）带了价，计价引擎表达不了：报告提醒「请在计价页手填」。

### 重建已导入商品的规格（口径 `RebuildProductSpecs`，默认关）

早期版本导入的商品没有规格价、魔方云口径也不对时用：改口径打开它、再「执行」一次原任务（或 `--rebuild-specs`）。对每个已导入且未删除的商品：现有规格模板软删并改名腾出编码（`<code>~old<id>`，实例配置表可能还引用着，不硬删）→ 删 `metadata.source=migration` 的计价项 → 按备份重写规格与规格价 → 开通参数只补缺的键（运营手选的区域/节点优先；值为空串的键算缺，接入点 `endpoint_id` 也补——2.3.4 之前后台编辑商品会把它抹掉）→ 这些商品下已导入实例的规格快照按映射翻译。基础价、上下架、分类、资源类型、运营手加的计价项都不动；可重复执行（2026-11 用 3.7.6 真实备份在临时库验证过两轮结果一致）。报告里的计数是 `spec_rebuild`。

### 代理等级映射（口径 `MapAgentTiers`，默认开）

3.7.6 把「代理等级」当商品卖（`type=other`，名称如「银牌代理 - 用云8折」「免预存 - 5折代理」），客户买一次（free/onetime）就拥有该等级，`shd_client_groups` 里还有同名的人工分组。映射：

- 每个等级型商品 → `reseller_levels`（折扣率从名称里的「N折」解析：8折→0.8，85折→0.85；解析不出按 1 并出提醒）；商品本身仍导入但下架（`status=0`，`extra.agent_tier=true`），历史订单的外键不受影响。
- 每个客户的等级：客户分组名是等级名前缀的优先（人工标签）；否则取最近一台 Active 的等级型实例；Pending → 代理商待审核，Suspended → 已停用。写 `resellers`（一租户一条；已有代理商记录只更新等级，撤回不删）。
- 等级型实例**不再**当服务实例导入（计入 hosts 的 skipped）。
- 折扣生效走既有 `membership_service.ResolveDiscount`（代理折扣优先于会员折扣，要求 0 < rate < 1）。

识别规则：商品类型 `other` 且名称含关键字（`AgentTierKeyword`，默认「代理」），或所在分组名与商品名都含该词。

## 4. 旧密码免重设（登录桥）

两代魔方的客户密码都是 ThinkCMF 的 `"###" . md5(md5(AUTHCODE . 密码))`。口径选「免重设」并填对方站点的 AUTHCODE 时：

- 导入把旧哈希存进 `users.extra.legacy_password = {scheme, hash, authcode_enc}`（AUTHCODE 用平台加密器加密），`users.password` 是随机 bcrypt；
- 登录（`biz/middleware/init.go`）bcrypt 不过 → `password.CheckLegacy` 用注册的钩子校验旧哈希 → 通过则 `UpgradeLegacyPassword` 写入 bcrypt 并删掉旧哈希。失败计数与锁定逻辑不变。
- 钩子由 `migration_service` 的 `init` 注册（`password.SetLegacyVerifier`）；模块未编译进来时恒为 false。

拿不到 AUTHCODE 就选「强制重置」，导入后通知客户走找回密码。

## 5. 命令行

```bash
go run ./tools/migrate-from --file backup.sql.tar.gz --probe                       # 只探测
go run ./tools/migrate-from --file backup.sql.tar.gz --dry-run --authcode xxx      # 预演
go run ./tools/migrate-from --file backup.sql.tar.gz --authcode xxx --operator 1   # 导入（自动建任务）
go run ./tools/migrate-from --rollback <任务ID>                                     # 撤回
go run ./tools/migrate-from --file backup.sql.tar.gz --rebuild-specs --operator 1   # 重跑并重建已导入商品的规格
```

从仓库目录运行（读 `.env`）。真实备份验证：3.7.6 生产库 686 客户 / 198 在用实例 / 1577 订单 / 249 工单 / 5492 历史 全量导入约 60 秒，撤回后无残留。

## 6. 权限点

`tools/seed/seedmenu/menus.go` 的 `interop` 段：任务查看 / 新建 / 详情 / 改口径 / 探测 / 预演 / **执行** / 取消 / **撤回** 各一个；「执行」「撤回」单独授权。种入：`go run ./tools/seed --minimal --i-know`。

## 7. 已知边界

- 实名认证记录、子账号、推广关系、附件文件本体不迁。
- v10 各模块的专属定价表（`idcsmart_module_*_price`）只取展示价；配置项以快照保存不自动生成计价条目。
- 3.x 接口凭据（上游 API 密码、服务器接口密码）解不开，迁移后要手填；3.x 的实例密码同样解不开（原样留在 `raw.password_enc_legacy`，接管后从渠道拉）。
- 魔方云商品的镜像：`os` 规格保留魔方里的镜像 id 与名称；要用本平台的「同步镜像」，在商品开通参数里选好区域/节点后同步。
- 撤回时机器从上游拉起过、改过配置之类的操作不会反向执行，只撤本平台的数据。迁移以后在本平台重装、改过的密码、改绑的上游机器号会跟着丢，撤回前先记下来。

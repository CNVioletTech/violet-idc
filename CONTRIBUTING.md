# 参与贡献指南

感谢您关注紫薇 IDC 业务管理系统（Violet IDC）社区版。在提交 Issue 或 Pull Request 之前，请先阅读本文档，了解仓库同步机制、贡献范围与开发规范。

## 仓库与贡献边界

- **主仓库与镜像**：所有 Issue 与 Pull Request 请统一提交至 GitHub 主仓库（https://github.com/CNVioletTech/violet-idc）。Gitee 仓库（https://gitee.com/CNVioletTech/violet-idc）仅作只读镜像，不处理 PR 与 Issue。
- **快照同步方式**：本仓库由导出脚本定期从内部仓库生成快照发布，不包含内部历史提交。经评审合入的社区 PR 会先同步至内部代码库，并在后续社区版快照发布时随版本一同体现。
- **贡献范围**：本仓库仅接受社区版范围内的缺陷修复、性能优化、文档完善及通用能力改进。商业版独有功能（见 [EDITIONS.md](./EDITIONS.md)）及官方闭源插件不在本仓库接受范围内。
- **扩展优先走插件机制**：如果您需要对接特定的第三方支付网关、短信/通知渠道、验证码服务或资源开通面板，建议优先通过**第三方 WASM 插件**或**进程外外部插件（HTTP 契约）**独立实现，无需修改主程序核心代码。相关文档请参阅开放接口文档（https://www.violettech.cn/docs/smart-community-api/）、使用手册（https://www.violettech.cn/docs/smart-community-manual/）与安装手册（https://www.violettech.cn/docs/smart-community-install/）。

## 贡献者许可协议（CLA）

向本仓库提交任何代码或文档 Pull Request 之前，贡献者均须阅读并签署个人贡献者许可协议（[CLA.md](./CLA.md)）。

- **签署原因**：紫薇 IDC 业务管理系统采用 AGPL-3.0 开源社区版与商业版并行的双授权模式。签署 CLA 后，您仍保留贡献内容的著作权，同时授权项目方在 AGPL-3.0 及其他商业协议下合法使用与再分发相关改动。
- **签署方式**：提交 Pull Request 时，在 PR 模板里勾选「我已阅读并同意 CLA.md」即视为签署；未勾选的 PR 会被自动检查拦下，勾选后即可继续。

未完成 CLA 签署的 Pull Request 无法合入。

## 提交 Issue

### 缺陷报告

提交 Bug 报告前，请先检索现有 Issue 避免重复。报告中请尽量提供以下信息：

1. 版本号（执行 `./smart --version` 的完整输出）及安装方式（单文件 / Docker / 源码构建）
2. 运行环境（操作系统、PostgreSQL 版本、是否启用 Redis / NATS）
3. 清晰的复现步骤、预期结果与实际结果
4. 脱敏后的相关日志片段（务必移除口令、密钥、真实域名与客户隐私信息）

> **安全漏洞请勿通过公开 Issue 提交。** 请按照 [SECURITY.md](./SECURITY.md) 中的私密通道报告。

### 功能建议

提交新功能建议前，建议先确认该能力是否属于商业版规划或延期下放清单（见 [EDITIONS.md](./EDITIONS.md)）。请在 Issue 中说明具体业务场景、预期交互方式，以及是否适合通过插件机制实现。较大的功能改动请先在 Issue 中与维护者达成一致后再开始编码。

## 本地开发环境

### 环境依赖

- 后端：Go 1.25+、PostgreSQL 14+（推荐 16）；可选 Redis 7、NATS 2.10
- 前端控制台：Node.js 22.18+（或 24）、pnpm 10+

### 启动步骤

1. Fork 本仓库并克隆到本地，配置上游仓库以便同步最新快照。
2. 后端复制 `.env.example` 为 `.env`（默认 `APP_PROJECT_ENV=local`），按需启动本地 PostgreSQL（可参考仓库内的 `docker-compose.yml`），运行 `go run .` 验证后端启动。
3. 前端进入控制台目录，执行 `pnpm install` 后运行 `pnpm run dev:ele` 启动开发服务。

## 开发与代码规范

### 后端（Go）

- **分层清晰**：HTTP Handler 仅做参数绑定、校验、调用 Service 与统一响应返回，不承载业务逻辑；`pkg/` 目录下的基础包不得反向依赖 `biz/`。
- **金额运算**：所有涉及价格、余额、账单、退款的计算一律使用 `pkg/money`（基于高精度 decimal），禁止使用 `float64`。
- **JSON 编解码**：统一使用 `github.com/bytedance/sonic`。
- **错误码与多语言**：业务错误码集中定义在 `pkg/code/`，面向用户的提示文案通过 i18n（`pkg/i18n/locales/`）维护。
- **生成代码**：由 `hz` 或 protobuf 工具生成的 `.pb.go` 文件请勿手工修改。
- **测试要求**：业务逻辑改动应配套单元测试。提交前请本地通过以下检查：

```bash
go vet ./...
go test ./...
```

### 前端控制台（Vue 3 / TypeScript）

- **离线自包含原则**：控制台产物会嵌入单二进制并运行于客户内网或独立站点。严禁引入外部 CDN 资源、运行时联网加载的字体/图标或任何第三方统计脚本，图标与静态资源必须随构建打包。
- **静态检查**：提交前请运行类型检查与代码规范检查（如 `pnpm run check:type`、`pnpm run lint`）。

### 示例与脱敏要求

代码、测试数据、配置文件与文档中禁止出现真实生产域名、公网 IP、密钥、口令或真实业务数据。示例地址请统一使用 `example.com` 及 RFC 5737 保留网段（如 `198.51.100.x`）。

## 提交信息规范

Commit Message 请遵循 `<type>(<scope>): <简明描述>` 格式，例如：

- `fix(billing): 修复续费订单优惠券抵扣边界条件`
- `feat(provisioner): 支持 HTTP 驱动自定义超时配置`
- `docs(readme): 补充 PostgreSQL 15+ 建表权限说明`

常用 `type`：`feat`（新功能）、`fix`（缺陷修复）、`perf`（性能优化）、`refactor`（重构）、`docs`（文档）、`test`（测试）、`chore`（构建与杂项）。

## Pull Request 流程

1. 从最新主分支切出独立分支进行开发，单个 PR 尽量聚焦单一问题或功能，避免混入无关格式化改动。
2. 确认所有单元测试与静态检查通过；如改动涉及数据库表结构或配置项，请在 PR 说明中明确标注。
3. 提交 PR 时填写改动背景、实现方式与本地验证结果，并关联对应 Issue。
4. 完成 CLA 签署并配合评审意见进行修改。
5. 评审通过后，维护者会将其纳入内部代码库合并队列，并在对应社区版快照更新中发布。

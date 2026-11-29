# Microservice Roadmap

## 优先拆分候选

1. `notification-service`
2. `identity-service`
3. `iam-service`
4. `data-transfer-service`

当前进度：

- `notification-service` 已完成单体内第一阶段边界收口，具备注入式 repo/service 装配基础。
- `notification-service` 已新增独立启动入口 `services/notification`，默认只装配通知模块、通知域和通知迁移。
- `identity-service` 已完成 auth service 注入式装配和 OAuth 初始化纳管；已新增独立启动入口 `services/identity`（装配 auth/user/user_real/common 模块 + identity 域 + 身份实体迁移，`make dev-identity` 启动），下一步可继续拆 token / profile / login flow。
- `oauth-server` 已完成 token 配置显式化和 repo/service 注入式装配，可继续向独立授权服务入口演进。

- `iam-service` 已新增独立启动入口 `services/iam`（core.admin + common + RBAC 实体迁移，`make dev-iam`）。
- `data-transfer-service` 已新增独立启动入口 `services/data_transfer`（extension.data-transfer + common，`make dev-data-transfer`）。

## 拆分前要求

- 单体内已形成清晰模块边界
- 不跨域直连数据库
- 关键读写路径已有 RPC 或 Event 契约
- 配置、迁移、观测、部署模板具备独立运行能力

## 推荐通信策略

- 同步查询走 RPC
- 状态广播和审计走事件
- 避免共享数据库表

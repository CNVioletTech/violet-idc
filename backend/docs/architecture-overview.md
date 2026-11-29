# Architecture

## 目标

模板以"模块化单体 + 微服务就绪"为目标：

- 默认以单体部署，减少复杂度。
- 通过 `internal/app` 提供显式容器和模块注册，避免继续扩散 `globals`。
- 将 `pkg/` 保持为可抽离的通用基础库。
- 为后续 `services/*` 拆分保留路由、RPC、事件和配置边界。

## 当前分层

- `internal/app`
  - `Runtime`: 聚合配置、数据库、缓存、存储、MQ、在线追踪器、定时任务。
  - `Application`: 统一启动迁移、可观测性、Kitex、Hertz 和模块注册，并支持按入口裁剪模块、域和迁移实体。
  - `NotificationDomain`: 第一个显式装配的业务域，示范 repo/service 注入与服务边界预留。
  - `IdentityDomain`: 第二个显式装配的业务域，负责 auth service 注入、OAuth 初始化和事件发布入口。
  - `OAuthServerDomain`: 第三个显式装配的业务域，负责 OAuth app / code / refresh token 仓储注入和 token 配置装配。
  - `BuiltinHTTPModules`: 将业务路由按模块组织，而不是单一 `register()`。
- `internal/globals`
  - 作为兼容层保留，旧代码仍可运行。
  - 新代码应优先从 `Runtime` / 构造函数拿依赖。
- `biz/*`
  - Handler 负责协议层。
  - Service 负责业务逻辑。
  - Repo 负责存储。
- `pkg/*`
  - 只承载通用基础能力，不依赖 `biz/`。

## 模块划分

- `core.auth`
- `core.user`
- `core.admin`
- `extension.notification`
- `extension.oauth-server`
- `extension.data-transfer`
- `extension.user-real`
- `platform.common`

这些模块由 `APP_MODULE_*` 环境变量控制启停。

## 已落地的服务化边界示范

`notification` 域已经完成第一步去全局化：

- repo 支持注入 `pgxpool.Pool`
- service 支持构造函数注入，同时兼容历史 `Get()`
- 应用启动时通过 `internal/app/notification_domain.go` 安装默认实例
- 消息总线新增标准 `EventEnvelope`，可作为后续异步事件契约

`identity/auth` 域当前也已完成第一步收口：

- auth service 不再直接从 `globals.Cfg` 读取 OAuth 配置和签名密钥
- OAuth provider 初始化已进入 `Application` 启动链
- auth service 支持显式注入用户仓储、OAuth 绑定仓储、OAuth manager、MQ
- 注册/OAuth 登录会发布标准事件信封，便于后续拆分 `identity-service`

`oauth-server` 域当前也已完成第一步收口：

- OAuth app / authorization code / refresh token repo 支持注入 `pgxpool.Pool`
- oauth server service 支持构造函数注入，并保留历史 `Get()` 兼容入口
- access token 生成与校验改为显式 `ConfigureToken(...)`，`pkg/oauthserver` 不再直接依赖 `globals`
- 应用启动时通过 `internal/app/oauth_server_domain.go` 统一装配 token 配置和默认服务实例

## 独立服务入口

当前已经提供 `services/notification` 作为第一个独立服务试点：

- 仅注册 `extension.notification` 和 `platform.common` 两个 HTTP 模块
- 仅装配 notification 域
- 仅执行 notification 相关迁移实体
- 通过 `app.Options.ConfigMutator` 在入口层关闭 Kitex，并设置服务名

这套机制后续可直接复用到 `identity-service`、`iam-service` 等服务入口。

## 演进约束

- 新增业务能力时，优先新增模块而不是继续扩写 `main.go`。
- 新增依赖时，优先注入到 Service 构造函数，不直接读 `globals`。
- `pkg/` 中的新包必须可在未来独立抽出。
- 跨模块共享逻辑优先沉淀到 `pkg/` 或 `internal/platform`，避免横向复制。

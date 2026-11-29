# notification-service

基于现有模板裁剪出的第一个独立服务入口，只装配通知域相关模块与迁移。

## Run

```bash
APP_KITEX_ENABLED=false \
APP_PROJECT_NAME=notification-service \
go run ./services/notification
```

也可以基于 `.env.example` 叠加覆盖服务级开关。

推荐同时保留模块开关：

```bash
APP_MODULE_NOTIFICATION_ENABLED=true
APP_MODULE_COMMON_ENABLED=true
APP_MODULE_AUTH_ENABLED=false
APP_MODULE_USER_ENABLED=false
APP_MODULE_ADMIN_ENABLED=false
APP_MODULE_OAUTH_SERVER_ENABLED=false
```

## Scope

- HTTP modules: `extension.notification`, `platform.common`
- Domains: notification
- Migrations: `notification_config`, `notification_push_record`, `notification_template`

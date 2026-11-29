# Module Development

## 开发步骤

1. 定义或补充 `idl/hertz/<module>/<module>.proto`
2. 运行 `make codegen`
3. 在 `biz/service/<module>_service` 完成逻辑
4. 在 `internal/app/builtin_modules.go` 挂载模块
5. 如有公共路由，放到 `internal/app/common_routes.go`
6. 为模块增加开关：`APP_MODULE_<NAME>_ENABLED`

## 约束

- Handler 不直接访问 repo。
- Service 不依赖 Hertz/Kitex 具体实现。
- Repo 不依赖业务模块。
- 生成文件不手改，扩展逻辑写在手写文件中。

## 推荐目录

```text
idl/hertz/<module>/
biz/handler/<module>/
biz/router/<module>/
biz/service/<module>_service/
```

## 微服务预留

模块准备独立拆分时，至少满足：

- 独立配置前缀
- 独立路由注册
- 独立 repo/service/facade
- 独立 RPC/Event 契约

# backend-template

高性能 Go 后端模板，基于 `Hertz + Kitex + Proto/Codegen + PostgreSQL + pgx`，现已补齐应用容器、模块注册、开箱即用环境模板和 AI 协作资产。

## Quick Start

```bash
make bootstrap
make compose-up
make dev
```

默认本地依赖：

- PostgreSQL: `localhost:5432`
- Redis: `localhost:6379`
- NATS: `localhost:4222`
- Prometheus: `localhost:9091`
- Grafana: `localhost:3000`

## Common Commands

```bash
make doctor
make build
make test
make codegen
make compose-up
make compose-down
make dev-notification
make dev-identity
make dev-iam
make dev-data-transfer
```

## Architecture Snapshot

- `internal/app/`: 应用容器、模块注册、公共路由装配
- `internal/config/`: 环境变量配置模型
- `internal/server/`: Hertz / Kitex 服务器封装
- `internal/globals/`: 兼容层，全局资源桥接
- `biz/service/`: 业务逻辑
- `biz/router/`: 路由注册
- `biz/model/`: entity / repo / generated model
- `pkg/`: 通用基础库
- `.ai/`: rules / skills / checklists

更多说明见：

- [架构说明](docs/architecture.md)
- [模块开发](docs/module-development.md)
- [代码生成](docs/codegen.md)
- [AI 协作](docs/ai-collaboration.md)
- [微服务路线](docs/microservice-roadmap.md)
- [notification-service 试点](services/notification/README.md)

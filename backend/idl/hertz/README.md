# Hertz API IDL 说明

本目录用于维护 Hertz HTTP API 的 Protocol Buffers 定义文件。它们在代码生成时会产出
HTTP handler、请求/响应结构体、服务层骨架以及自动化测试用例。

## 目录结构

```
idl/hertz/
├── README.md
├── admin/           # 管理员相关 API
├── admin_menu/      # 菜单相关 API
├── admin_message/   # 消息相关 API
├── admin_role/      # 角色相关 API
└── user/            # 用户相关 API
```

## 这些 proto 会生成什么文件

代码生成流程参考 `storage/scripts/generate.sh`，与本目录相关的主要是两步：

1) `protoc-gen-service`  
生成路径：`biz/service/<domain>_service/*.go`  
用途：生成 service 层的接口/骨架（逻辑层调用 repo，填充响应结构）。

2) `protoc-gen-handler-test`  
生成路径：`biz/handler/<package>/*_test.go`  
用途：根据 proto 中的 `base.handler_test` 生成 handler 层测试。

3) `hz update`  
生成路径：`biz/model/hertz/<package>/*.go`、`biz/handler/<package>/*.go`、`biz/router/<package>/*.go`  
用途：生成 Hertz 的 HTTP handler、路由注册、协议结构体及序列化相关代码。

### 哪些文件不可修改

以下文件包含 “Code generated … DO NOT EDIT.” 注释，属于自动生成文件：
- `biz/model/hertz/<package>/*.go`
- `biz/service/<domain>_service/*.go`
- `biz/handler/<package>/*.go`
- `biz/router/<package>/*.go`
- `biz/handler/<package>/*_test.go`

**不要手改**，修改应通过编辑 `.proto` 后重新生成来完成。

### 哪些文件可以修改

- 业务逻辑应写在你自定义的 service 实现/扩展文件中（如果已有自定义文件，保持原有结构）。
- 如需手写 handler 或 router，建议另建文件，不覆盖生成文件。

## 实际生成文件清单/示例路径

以下为当前仓库中已生成的 Hertz 相关文件示例（以实际存在的文件为准）：

```
biz/model/hertz/admin/admin.pb.go
biz/model/hertz/admin_menu/admin_menu.pb.go
biz/model/hertz/admin_message/admin_message.pb.go
biz/model/hertz/admin_role/admin_role.pb.go
biz/model/hertz/user/user.pb.go
```

```
biz/handler/admin/admin_service.go
biz/handler/admin_menu/admin_menu_service.go
biz/handler/admin_message/admin_message_service.go
biz/handler/admin_role/admin_role_service.go
biz/handler/user/user_service.go
```

```
biz/router/admin/admin.go
biz/router/admin_menu/admin_menu.go
biz/router/admin_message/admin_message.go
biz/router/admin_role/admin_role.go
biz/router/user/user.go
```

```
biz/service/admin_service/list_admin.go
biz/service/admin_menu_service/list_menu.go
biz/service/admin_message_service/list_message.go
biz/service/admin_role_service/list_role.go
biz/service/user_service/list_user.go
```

```
biz/handler/admin/admin_service_test.go
biz/handler/admin_menu/admin_menu_service_test.go
biz/handler/admin_message/admin_message_service_test.go
biz/handler/admin_role/admin_role_service_test.go
biz/handler/user/user_service_test.go
```

## proto 的作用与含义

### 基本结构

- `package`：必须与文件夹名一致，用于生成包名。
- `option go_package`：固定为 `hertz/<package>`，决定生成 Go 包路径。
- `message`：定义请求/响应体结构。
- `service` + `rpc`：定义 HTTP 路由及其请求/响应类型。

### API 注解（来自 `idl/base/api.proto`）

字段级注解：
- `(api.query)`：query 参数
- `(api.path)`：path 参数
- `(api.body)`：JSON body 字段
- `(api.header)` / `(api.cookie)` / `(api.form)`：其他输入来源
- `(api.vd)`：校验规则

方法级注解：
- `(api.get)` / `(api.post)` / `(api.put)` / `(api.delete)` / `(api.patch)`：绑定 HTTP 方法与路径

### 示例

```proto
syntax = "proto3";

package user;

import "idl/base/api.proto";

option go_package = "hertz/user";

message ListUserReq {
  int32 page = 1 [(api.query) = "page"];
  int32 limit = 2 [(api.query) = "limit"];
  optional string username = 3 [(api.query) = "username"];
}

message ListUserResp {
  repeated UserInfo list = 1;
  int64 count = 2;
}

service UserService {
  rpc ListUser(ListUserReq) returns (ListUserResp) {
    option (api.get) = "/api/v1/users";
  }
}
```

## 注意事项

- `package` 与目录一致；`go_package` 必须是 `hertz/<package>`。
- HTTP 路径与参数位置要与注解一致（query/path/body）。
- `optional` 用于可选字段，避免零值误判。
- List 响应统一 `list + count`，与分页逻辑保持一致。
- 结构体字段的 `snake_case` 标签来自生成器，不要手改生成代码。
- 如果更改了 `.proto`，必须重新生成相关代码，否则 handler/service 与模型会不一致。
- delete 类用例通常建议 `skip: true`，避免污染数据或误删。

## 生成失败排查项

- **hz 未安装或不可执行**：确认 `hz` 命令可用，版本与项目脚本一致。
- **proto 引用路径错误**：确认 `idl/base/api.proto` 可被 `-I .` 正确找到。
- **package/go_package 不一致**：目录名、`package` 与 `go_package` 不匹配会导致生成路径混乱。
- **未执行完整生成流程**：仅运行 `hz update` 但未生成 service/model，导致依赖缺失。
- **缓存旧文件**：生成后记得检查是否有旧的 `.go` 文件未被覆盖。

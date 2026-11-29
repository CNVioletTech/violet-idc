# 实体（PostgreSQL）Proto 规范

本目录存放项目数据库表实体（Proto3），用于生成 Go 结构与数据库元信息。

## 代码生成产物

与本目录相关的生成步骤位于 `storage/scripts/generate.sh` 的第 3/4 步：

- `protoc-gen-entity` 生成 `idl/entity/*.entity.go`
- 生成文件被移动到 `biz/model/entity/`

生成内容包含：
- 实体 Go 结构体（字段带 `db/json/orm` 等标签）
- `TableMeta()` 元信息（用于迁移/表结构描述）

## 实际生成文件清单/示例路径

以下为当前仓库中已生成的实体文件示例（以实际存在的文件为准）：

```
biz/model/entity/admin.entity.go
biz/model/entity/department.entity.go
biz/model/entity/menu.entity.go
biz/model/entity/message.entity.go
biz/model/entity/migrations.entity.go
biz/model/entity/real.entity.go
biz/model/entity/role.entity.go
biz/model/entity/user.entity.go
```

## 不可修改的文件

以下文件带有 “Code generated … DO NOT EDIT.” 注释，**不可手改**：
- `biz/model/entity/*.entity.go`

如需变更结构或字段，请修改 `.proto` 并重新生成。

## 依赖与约定

- 实体包名统一使用 `package entity;`
- 每个实体 proto 至少引入 `idl/base/orm.proto`（ORM 注解扩展 + 通用枚举/共性字段）

最小文件模板：

```proto
syntax = "proto3";

package entity;

option go_package = "model/entity";

import "idl/base/orm.proto";
```

## proto 中各部分的作用

- `message`：代表一张表（或视图/虚拟结果集），生成对应的 Go 结构体。
- `option (orm.table)` / `option (orm.schema)`：指定表名与 schema。
- 字段级 `(orm.*)` 注解：决定列名、类型、约束、默认值与生成的结构体标签。
- `indexes/foreign_keys/checks`：生成迁移元信息，辅助表结构创建或对齐。

## Message（表）级别写法

表级元信息由 `google.protobuf.MessageOptions` 扩展提供，常用项：

- `option (orm.table) = "users";`
- `option (orm.schema) = "public";`（可选，默认 public）
- `option (orm.table_comment) = "用户表";`
- `option (orm.indexes) = { ... };`（可重复）
- `option (orm.foreign_keys) = { ... };`（可重复）
- `option (orm.checks) = { ... };`（可重复）
- `option (orm.exclude) = "gist (...)";`（可选）
- `option (orm.partition_by) = "PARTITION BY ...";`（可选）
- `option (orm.view) = { ... };`（可选：定义视图，设置后会忽略 table）
- `option (orm.virtual) = { is_virtual: true ... };`（可选：仅承载查询结果，不生成 DDL）

## 索引（IndexOptions）

用 `option (orm.indexes) = { ... }` 描述索引，替代旧的字符串拼接写法。

```proto
message User {
  option (orm.table) = "users";
  option (orm.table_comment) = "用户表";

  option (orm.indexes) = { name: "uk_username" columns: "username" unique: true };
  option (orm.indexes) = { name: "idx_status" columns: "status" };
  option (orm.indexes) = { name: "idx_lower_email" columns: "lower(email)" method: BTREE };
}
```

常用字段：

- `name`：索引名（为空可由生成器自动生成）
- `columns`：索引列（可多次写入；也支持表达式，如 `lower(email)`）
- `unique`：唯一索引
- `method`：索引算法（`BTREE/HASH/GIST/SPGIST/GIN/BRIN`）
- `where`：部分索引条件（如 `deleted_at IS NULL`）
- `include`：INCLUDE 覆盖列
- `concurrent`：并发创建（生产常用）

## 外键（ForeignKeyOptions）

优先用 `foreign_keys` 在 Message 级别声明外键；字段级仅保留 `references`（简单引用）。

```proto
message Admin {
  option (orm.table) = "admins";
  option (orm.foreign_keys) = {
    column: "dept_id"
    foreign_table: "departments"
    foreign_column: "id"
    on_delete: SET_NULL
  };

  optional int64 dept_id = 1 [(orm.type) = "bigint", (orm.comment) = "部门ID"];
}
```

## Check 约束（CheckConstraint）

用 `checks` 表达约束，避免把 check 字符串挂在字段上。

```proto
message Admin {
  option (orm.table) = "admins";
  option (orm.checks) = { name: "chk_admin_username_length" expr: "length(username) >= 3" };

  string username = 1 [(orm.type) = "varchar(64)", (orm.not_null) = true];
}
```

## Field（列）级别写法

字段级注解来自 `google.protobuf.FieldOptions` 扩展，常用项：

- `type`：明确 SQL 类型（如 `varchar(64)`, `bigint`, `timestamptz`, `jsonb`）
- `comment`：字段注释
- `not_null`：是否 NOT NULL
- `default`：默认值（Raw SQL）
- `pk` / `auto`：主键与自增策略
- `unique`：简单唯一约束（复杂唯一索引用 `indexes`）
- `ignore`：仅用于承载数据，不落库
- `references`：简单外键引用（复杂级联用 `foreign_keys`）
- `column`：列名（一般不写，默认按字段名转 snake_case）
- `go_type`：覆盖默认 Go 类型映射
- `array` / `array_dim`：PG ARRAY（通常配合 `repeated` 字段）

示例：

```proto
message User {
  option (orm.table) = "users";

  int64 id = 1 [(orm.pk) = true, (orm.auto) = true, (orm.comment) = "主键ID"];

  string username = 2 [
    (orm.type) = "varchar(64)",
    (orm.not_null) = true,
    (orm.comment) = "用户名"
  ];

  orm.Status status = 3 [
    (orm.type) = "smallint",
    (orm.default) = "1",
    (orm.not_null) = true,
    (orm.comment) = "状态"
  ];

  optional string meta = 4 [(orm.type) = "jsonb", (orm.comment) = "扩展元数据"];
}
```

### optional 与 not_null 的关系

- Proto3 的 `optional` 表示“可不传/可为空”
- 数据库的 `NULL/NOT NULL` 以 `(orm.not_null)` 为准

### default 的写法

`(orm.default)` 是 Raw SQL，不做自动加引号：

- 字符串默认值：`'[]'`, `'active'`
- 函数：`now()`, `gen_random_uuid()`
- 数字：`0`, `1`

## 时间戳与软删除（项目惯例）

实体表通常显式声明以下列：

- `created_at` / `updated_at`：建议  `not_null = true`
- `deleted` / `deleted_at`：软删除标记与删除时间

`idl/base/orm.proto` 也提供可复用的字段组 `orm.Timestamps`、`orm.SoftDelete`；若生成/迁移工具支持“展开嵌套字段”，可以复用，否则按上面的显式列写法为准。

## 通用枚举（orm.proto）

可复用枚举（列类型由 `(orm.type)` 决定）：

- `orm.Status`、`orm.Permission`、`orm.MenuType`
- `orm.Gender`、`orm.ActionType`、`orm.EnableStatus`

```proto
orm.Status status = 1 [(orm.type) = "smallint", (orm.default) = "1", (orm.not_null) = true];
```

## 枚举映射到 PG ENUM（可选能力）

- `enum` 上：`option (orm.enum_type) = "pg_enum_type_name";`
- `enum value` 上：`(orm.db_value) = "db_string"`（可选）

```proto
enum AccountStatus {
  option (orm.enum_type) = "account_status";

  ACCOUNT_STATUS_UNSPECIFIED = 0 [(orm.db_value) = "unspecified"];
  ACCOUNT_STATUS_ACTIVE = 1 [(orm.db_value) = "active"];
  ACCOUNT_STATUS_BANNED = 2 [(orm.db_value) = "banned"];
}
```

## 最小可用实体模板

```proto
syntax = "proto3";

package entity;

option go_package = "model/entity";

import "idl/base/orm.proto";

message Example {
  option (orm.table) = "examples";
  option (orm.table_comment) = "示例表";
  option (orm.indexes) = { name: "idx_created_at" columns: "created_at" };

  int64 id = 1 [(orm.pk) = true, (orm.auto) = true, (orm.comment) = "主键ID"];
  string name = 2 [(orm.type) = "varchar(64)", (orm.not_null) = true, (orm.comment) = "名称"];

  int64 created_at = 3 [(orm.type) = "timestamptz", (orm.default) = "now()", (orm.not_null) = true, (orm.comment) = "创建时间"];
  int64 updated_at = 4 [(orm.type) = "timestamptz", (orm.default) = "now()", (orm.not_null) = true, (orm.comment) = "更新时间"];

  bool deleted = 5 [(orm.default) = "false", (orm.not_null) = true, (orm.comment) = "软删除标记"];
  optional int64 deleted_at = 6 [(orm.type) = "timestamptz", (orm.comment) = "删除时间"];
}
```

## 注意事项

- `package entity` 与 `option go_package` 必须与项目路径一致，否则生成包路径会错误。
- 未显式指定 `(orm.column)` 时，会使用字段名的 `snake_case` 作为列名。
- `optional` 仅表达“可选/可为空”，数据库是否允许 NULL 以 `(orm.not_null)` 为准。
- 使用 `jsonb/array` 等特殊类型时，建议明确 `(orm.type)`，避免类型推断错误。
- `ignore = true` 的字段不会生成到结构体中，也不会出现在迁移元信息里。

## 常见报错与排查

- **字段名/别名不匹配**：查询返回列名与实体 `db` 标签不一致，会导致扫描失败。
- **字段未生成**：检查是否设置了 `(orm.ignore) = true` 或者 `column` 配置错误。
- **默认类型不符合预期**：未设置 `(orm.type)` 时会按字段类型推断，必要时显式指定。
- **分页字段缺失**：这是 repo 层常见问题，通常与实体无关；请检查请求是否包含 `page/limit`。

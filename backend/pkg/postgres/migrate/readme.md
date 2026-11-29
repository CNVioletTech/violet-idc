已实现功能

1. pkg/postgres/migrate 包

- metadata.go: 元数据结构定义
- reader.go: 数据库 schema 读取
- differ.go: schema 差异对比
- ddl.go: DDL 语句生成
- migrator.go: 自动迁移执行器

2. protoc-gen-entity 增强

- 生成 TableMeta() 方法为每个实体提供表元数据
- 支持从 proto 注解提取字段、索引、外键、检查约束等信息

3. 迁移测试脚本

- tools/migrate/main.go: 一键执行自动迁移

使用方式

// 1. 在实体 proto 中定义表结构 (idl/entity/user.proto)
message User {
option (orm.table) = "users";
option (orm.table_comment) = "用户表";

    int64 id = 1 [(orm.pk) = true, (orm.auto) = true];
    string username = 2 [(orm.type) = "varchar(64)", (orm.not_null) = true];
}

// 2. 生成 entity 文件
// protoc --entity_out=. --plugin=protoc-gen-entity=bin/protoc-gen-entity.exe idl/entity/*.proto

// 3. 执行自动迁移
go run tools/migrate/main.go

当前限制

protoc-gen-entity 目前使用 uninterpreted options 提取元数据，对于复杂的 repeated message 选项（如 indexes、foreign_keys、checks）需要进一步完善扩展解析逻辑。基础字段元数据（type、comment、default、not_null、pk、auto）可正常提取。

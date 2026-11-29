# Proto代码生成工具

## 概述

本项目实现了两个protoc插件，用于从Proto定义生成Go代码：

1. **protoc-gen-entity**: 将 entity proto 定义生成为带 GORM 标签的 Go 结构体
2. **protoc-gen-repo**: 基于 entity proto 生成 Repo 基础查询方法与实现

## 生成的代码

### Entity (实体)

从 `idl/entity/*.proto` 生成到 `biz/model/entity/`

生成的代码包含：
- Go结构体，带有`gorm`和`json`标签
- `TableName()`方法（用于GORM）
- 字段注释

### Repository (仓库)

从 `idl/entity/*.proto` 生成到 `biz/model/repo/`

生成的代码包含：
- 基础查询/增删改方法
- Repository 实现骨架
- 构造函数

## 使用方法

### Windows

运行生成脚本：

```powershell
# 生成所有代码
cd tools/protoc-gen-entity && go build -o ../../bin/protoc-gen-entity.exe main.go && cd ../..
cd tools/protoc-gen-repo && go build -o ../../bin/protoc-gen-repo.exe main.go && cd ../..

# 生成entity代码
protoc \
  --plugin=protoc-gen-entity=bin/protoc-gen-entity.exe \
  --entity_out=. \
  --entity_opt=paths=source_relative \
  --proto_path=. \
  idl/entity/*.proto

# 移动生成的文件
mv idl/entity/*.entity.go biz/model/entity/

# 生成 repo 代码
protoc \
  --plugin=protoc-gen-repo=bin/protoc-gen-repo.exe \
  --repo_out=. \
  --repo_opt=paths=source_relative \
  --proto_path=. \
  idl/entity/*.proto

# 移动生成的文件（若有）
mv idl/entity/*_repo.gen.go biz/model/repo/
```

### Linux/Mac

```bash
# TODO: 创建对应的shell脚本
```

## 生成的文件示例

### Entity示例

```go
// Admin entity
type Admin struct {
    Id             int64   `gorm:"column:id" json:"id"`
    Username       string  `gorm:"column:username" json:"username"`
    Password       string  `gorm:"column:password" json:"password"`
    Status         int32   `gorm:"column:status" json:"status"`
    // ... 更多字段
}

// TableName returns the table name
func (Admin) TableName() string {
    return "admins"
}
```

### Repository 示例

```go
// AdminRepo repository interface
type AdminRepo interface {
    FindByID(ctx context.Context, id int64) (*entity.Admin, error)
    FindList(ctx context.Context, req *AdminFindListReq) (*AdminFindListResp, error)
    Create(ctx context.Context, admin *entity.Admin) error
    // ... 更多方法
}

// AdminRepoImpl repository implementation
type AdminRepoImpl struct {
    // db *gorm.DB
}
```

## 当前限制

1. **ORM注解提取**：当前版本的插件只能提取基本的字段名，无法完全提取proto中定义的ORM注解（如`type`, `comment`, `primaryKey`, `default`等）。这是因为protoc在编译时无法识别自定义扩展。

2. **解决方案**：
   - 方案1：手动补充GORM标签
   - 方案2：升级插件，使用文本解析方式读取proto文件中的注解
   - 方案3：使用protoreflect API并正确导入扩展定义

## 下一步改进

- [ ] 完善ORM注解的提取
- [ ] 添加索引、外键等高级特性的生成
- [ ] 生成迁移脚本
- [ ] 创建Linux/Mac版本的生成脚本
- [ ] 添加单元测试

## 文件结构

```
.
├── idl/
│   ├── base/
│   │   └── orm.proto       # ORM注解定义
│   ├── entity/             # 实体定义
│   │   ├── admin.proto
│   │   ├── user.proto
│   │   └── ...
├── biz/model/
│   ├── entity/             # 生成的实体代码
│   │   ├── admin.entity.go
│   │   └── ...
│   └── repo/               # 生成的仓库代码
│       └── admin_repo.gen.go
├── tools/
│   ├── protoc-gen-entity/  # Entity插件源码
│   │   └── main.go
│   └── protoc-gen-repo/    # Repository插件源码
│       └── main.go
└── bin/                    # 编译后的插件
    ├── protoc-gen-entity.exe
    └── protoc-gen-repo.exe
```

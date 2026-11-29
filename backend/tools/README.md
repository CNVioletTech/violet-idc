# Backend Template Tools

这个目录包含了项目的代码生成和数据库迁移工具。

## 📦 工具列表

### 1. migrate - 数据库迁移工具
自动创建数据库并执行表结构迁移。

### 2. protoc-gen-entity - Protobuf 实体生成器
从 `.proto` 文件生成 Go 实体结构体。

### 3. protoc-gen-repo - Protobuf 仓库生成器
从 `.proto` 文件生成数据库仓库层代码（CRUD 操作）。

### 4. protoc-gen-service - Protobuf 服务生成器
从 `.proto` 文件生成服务层代码。

### 5. protoc-gen-handler-test - Protobuf 测试生成器
从 `.proto` 文件生成 HTTP 处理器的测试代码。

---

## 🚀 安装方式

### 方式 1: 本地开发使用（go run）

在项目根目录直接运行：

```bash
# 数据库迁移
go run tools/migrate/main.go

# 代码生成（通过 Makefile 或脚本调用）
go run tools/protoc-gen-entity/main.go
go run tools/protoc-gen-repo/main.go
go run tools/protoc-gen-service/main.go
go run tools/protoc-gen-handler-test/main.go
```

### 方式 2: 安装到 $GOPATH/bin（推荐生产使用）

#### 前提条件
确保工具已发布到 GitHub 仓库（例如：`github.com/your-org/backend-template-tools`）

#### 安装所有工具

```bash
# 安装数据库迁移工具
go install github.com/your-org/backend-template-tools/migrate@latest

# 安装 protobuf 插件
go install github.com/your-org/backend-template-tools/protoc-gen-entity@latest
go install github.com/your-org/backend-template-tools/protoc-gen-repo@latest
go install github.com/your-org/backend-template-tools/protoc-gen-service@latest
go install github.com/your-org/backend-template-tools/protoc-gen-handler-test@latest
```

#### 验证安装

```bash
# 检查工具是否安装成功
which migrate
which protoc-gen-entity
which protoc-gen-repo

# 查看版本
migrate --version  # (如果实现了 --version 标志)
```

### 方式 3: 本地编译安装（开发测试）

在项目根目录执行：

```bash
# 进入工具目录并安装
cd tools/migrate && go install
cd ../protoc-gen-entity && go install
cd ../protoc-gen-repo && go install
cd ../protoc-gen-service && go install
cd ../protoc-gen-handler-test && go install
cd ../..

# 验证安装
ls -la $GOPATH/bin | grep -E "migrate|protoc-gen"
```

---

## 📖 使用说明

### migrate - 数据库迁移

安装后直接运行：

```bash
# 设置环境变量
export APP_DATABASE_URL="postgres://user:pass@localhost:5432/database"

# 执行迁移
migrate
```

或使用配置文件：

```bash
# 在项目根目录（有 .env 文件）
migrate
```

### protobuf 代码生成插件

安装后会被 `protoc` 自动发现并使用：

```bash
# 生成实体代码
protoc --entity_out=. --entity_opt=paths=source_relative \
  idl/entity/*.proto

# 生成仓库代码
protoc --repo_out=. --repo_opt=paths=source_relative \
  idl/entity/*.proto

# 生成服务代码
protoc --service_out=. --service_opt=paths=source_relative \
  idl/hertz/**/*.proto

# 生成测试代码
protoc --handler-test_out=. --handler-test_opt=paths=source_relative \
  idl/hertz/**/*.proto
```

---

## 🔧 发布到 GitHub

### 步骤 1: 创建独立仓库（可选）

如果想把工具独立出来：

```bash
# 创建新仓库
mkdir backend-template-tools
cd backend-template-tools

# 复制工具代码
cp -r /path/to/backend-template/tools/* .

# 初始化 git
git init
git add .
git commit -m "Initial commit: Backend template tools"
git remote add origin https://github.com/your-org/backend-template-tools.git
git push -u origin main
```

### 步骤 2: 创建版本标签

```bash
# 创建版本标签
git tag v1.0.0
git push origin v1.0.0

# 或为每个工具单独打标签
git tag migrate/v1.0.0
git tag protoc-gen-entity/v1.0.0
git tag protoc-gen-repo/v1.0.0
git tag protoc-gen-service/v1.0.0
git tag protoc-gen-handler-test/v1.0.0
git push --tags
```

### 步骤 3: 更新 go.mod 中的模块路径

发布后，将 `go.mod` 中的路径更新为实际的 GitHub 路径：

```go
// 将
module github.com/printf/backend-template-tools/migrate

// 改为
module github.com/your-org/backend-template-tools/migrate
```

---

## 🛠️ 在项目中使用（Monorepo 方式）

如果不想独立发布，可以在当前项目中使用：

### 安装脚本

创建 `tools/install.sh`：

```bash
#!/bin/bash
set -e

echo "Installing backend template tools..."

# 进入每个工具目录并安装
for tool in migrate protoc-gen-entity protoc-gen-repo protoc-gen-service protoc-gen-handler-test; do
    echo "Installing $tool..."
    cd "$(dirname "$0")/$tool"
    go install
    cd - > /dev/null
done

echo "✅ All tools installed successfully!"
echo "Tools are available in: $GOPATH/bin"
```

使用：

```bash
# 安装所有工具
bash tools/install.sh

# 或单独安装
cd tools/migrate && go install
```

---

## 📝 工具依赖关系

| 工具 | 依赖 | 说明 |
|------|------|------|
| migrate | Printf/backend_template, pgx/v5, godotenv | 需要访问项目的实体和数据库包 |
| protoc-gen-entity | protobuf | 独立工具，无项目依赖 |
| protoc-gen-repo | protobuf | 独立工具，无项目依赖 |
| protoc-gen-service | protobuf | 独立工具，无项目依赖 |
| protoc-gen-handler-test | protobuf | 独立工具，无项目依赖 |

---

## ⚠️ 注意事项

### migrate 工具
- 需要项目依赖（entity、postgres/migrate）
- 不建议完全独立发布
- 建议使用 `go run tools/migrate/main.go` 或本地安装

### protoc-gen-* 工具
- 完全独立，可以发布到公共仓库
- 建议使用 `go install` 全局安装
- 适合作为开发工具链的一部分

---

## 🎯 推荐使用方式

### 开发环境
```bash
# 使用 go run，保持灵活性
go run tools/migrate/main.go
go run tools/protoc-gen-entity/main.go
```

### CI/CD 环境
```bash
# 安装到容器中
go install github.com/your-org/backend-template-tools/migrate@v1.0.0
migrate
```

### 团队共享
```bash
# 通过 go install 安装固定版本
go install github.com/your-org/backend-template-tools/protoc-gen-entity@v1.0.0
```

---

## 📚 更多信息

- [Go Modules 文档](https://go.dev/ref/mod)
- [protoc 插件开发](https://protobuf.dev/reference/go/go-generated/)
- [go install 命令](https://go.dev/ref/mod#go-install)

---

**维护者**: RovoDev
**最后更新**: 2026-02-03

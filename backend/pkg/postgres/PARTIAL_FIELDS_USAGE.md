# 部分字段查询功能使用说明

## 概述

`SelectPartialFields` 和 `GetPartialFields` 函数允许你查询表中的**部分字段**，但将结果扫描到**完整的entity结构体**中。未查询的字段将保持其零值，不会报错。

这在以下场景特别有用：
- 优化查询性能（只查询需要的字段）
- 减少网络传输（大字段如text、blob等）
- 按需加载数据（列表页只查询必要字段，详情页查询全部字段）

## API说明

### SelectPartialFields[T]

查询多条记录的部分字段并扫描到完整结构体。

```go
func SelectPartialFields[T any](ctx context.Context, pool *pgxpool.Pool, sb pgq.SelectBuilder) ([]T, error)
```

**参数**：
- `ctx`: 上下文
- `pool`: 数据库连接池
- `sb`: pgq查询构建器，使用 `pgq.Select(fields...)` 指定要查询的字段

**返回**：
- `[]T`: 查询结果切片，未查询的字段为零值
- `error`: 错误信息

### GetPartialFields[T]

查询单条记录的部分字段并扫描到完整结构体。

```go
func GetPartialFields[T any](ctx context.Context, pool *pgxpool.Pool, sb pgq.SelectBuilder) (*T, error)
```

**返回**：
- `*T`: 查询结果，如果没有结果返回 `pgx.ErrNoRows` 错误
- `error`: 错误信息

## 使用示例

### 示例1：列表页只查询必要字段

假设有一个用户表，有20个字段，列表页只需要显示 id, name, email, status：

```go
package repo

import (
    "context"
    "Printf/backend_template/biz/model/entity"
    "Printf/backend_template/pkg/postgres"
    "github.com/henvic/pgq"
)

func (r *UserRepoImpl) FindListSimple(ctx context.Context, page, limit int32) ([]entity.User, error) {
    // 只查询列表页需要的字段
    sb := pgq.Select("id", "name", "email", "status").
        From("users").
        Where(pgq.Expr("deleted = ?", false)).
        OrderBy("created_at DESC").
        Limit(uint64(limit)).
        Offset(uint64((page - 1) * limit))
    
    users, err := postgres.SelectPartialFields[entity.User](ctx, globals.DB.Pool, sb)
    if err != nil {
        return nil, fmt.Errorf("query users: %w", err)
    }
    
    // users[0].Id, Name, Email, Status 有值
    // 其他字段（Phone, Address, Avatar等）为零值
    return users, nil
}
```

### 示例2：详情页查询全部字段

```go
func (r *UserRepoImpl) FindByID(ctx context.Context, id int64) (*entity.User, error) {
    // 详情页查询所有字段
    sb := pgq.Select("*").
        From("users").
        Where(pgq.Expr("id = ?", id))
    
    user, err := postgres.GetPartialFields[entity.User](ctx, globals.DB.Pool, sb)
    if err != nil {
        if err == pgx.ErrNoRows {
            return nil, nil // 未找到
        }
        return nil, fmt.Errorf("query user: %w", err)
    }
    
    // 所有字段都有值
    return user, nil
}
```

### 示例3：按需加载大字段

假设用户表有一个 `avatar_data` 大字段（存储头像二进制），通常不需要查询：

```go
// 普通查询：排除大字段
func (r *UserRepoImpl) FindListWithoutAvatar(ctx context.Context) ([]entity.User, error) {
    sb := pgq.Select("id", "name", "email", "avatar_url").
        From("users")
    
    return postgres.SelectPartialFields[entity.User](ctx, globals.DB.Pool, sb)
    // avatar_data 字段为零值（不占用内存）
}

// 需要时查询大字段
func (r *UserRepoImpl) FindWithAvatar(ctx context.Context, id int64) (*entity.User, error) {
    sb := pgq.Select("*").
        From("users").
        Where(pgq.Expr("id = ?", id))
    
    return postgres.GetPartialFields[entity.User](ctx, globals.DB.Pool, sb)
}
```

### 示例4：混合字段查询

查询首尾和中间的字段：

```go
func (r *UserRepoImpl) FindForExport(ctx context.Context) ([]entity.User, error) {
    // 只查询导出需要的字段
    sb := pgq.Select("id", "name", "email", "created_at", "updated_at").
        From("users").
        OrderBy("id")
    
    users, err := postgres.SelectPartialFields[entity.User](ctx, globals.DB.Pool, sb)
    if err != nil {
        return nil, err
    }
    
    // Id, Name, Email, CreatedAt, UpdatedAt 有值
    // Phone, Address, Status 等其他字段为零值
    return users, nil
}
```

## 性能优化建议

### 1. 列表查询优化

**不推荐**：
```go
// 查询所有字段（包括大字段）
SELECT * FROM users WHERE status = 1
```

**推荐**：
```go
// 只查询列表需要的字段
sb := pgq.Select("id", "name", "email", "avatar_url", "status").From("users")
users, _ := postgres.SelectPartialFields[entity.User](ctx, pool, sb)
```

**优势**：
- 减少内存占用（大文本字段不查询）
- 提升查询速度（数据量小）
- 降低网络传输（特别是大字段）

### 2. 关联查询优化

**场景**：用户列表需要显示部门名称

```go
// 方案1：使用JOIN只查询需要的字段
sb := pgq.Select("u.id", "u.name", "u.email", "d.name as department_name").
    From("users u").
    LeftJoin("departments d", "u.department_id = d.id")

// 扫描到自定义结构体
type UserListItem struct {
    Id             int64  `db:"id"`
    Name           string `db:"name"`
    Email          string `db:"email"`
    DepartmentName string `db:"department_name"`
}

items, _ := postgres.SelectPartialFields[UserListItem](ctx, pool, sb)
```

## 与原有方法的对比

### Select (原有方法)

```go
// 必须查询所有字段（或匹配结构体的所有字段）
sb := pgq.Select("*").From("users")
users, ok := postgres.Select[entity.User](ctx, pool, sb)
```

### SelectPartialFields (新方法)

```go
// 可以只查询部分字段，灵活性更高
sb := pgq.Select("id", "name", "email").From("users")
users, err := postgres.SelectPartialFields[entity.User](ctx, pool, sb)
```

**区别**：
1. **错误处理**：新方法返回 `error` 而非 `bool`，提供更详细的错误信息
2. **灵活性**：新方法明确支持部分字段查询
3. **语义清晰**：函数名明确表达"部分字段查询"的意图

## 注意事项

### 1. 字段名匹配规则

结构体使用 `db` tag 进行字段映射：

```go
type User struct {
    ID    int64  `db:"id"`      // 匹配查询结果中的 "id" 列
    Name  string `db:"name"`    // 匹配查询结果中的 "name" 列
    Email string `db:"email"`   // 匹配查询结果中的 "email" 列
}
```

### 2. 零值问题

未查询的字段将是零值：
- `string` → `""`
- `int/int64` → `0`
- `bool` → `false`
- `*string` (指针) → `nil`

如果业务逻辑需要区分"未查询"和"真实零值"，请使用指针类型：

```go
type User struct {
    Name  *string `db:"name"`   // nil = 未查询，"" = 空字符串
    Age   *int    `db:"age"`    // nil = 未查询，0 = 真实的0岁
}
```

### 3. 查询结果为空

- `SelectPartialFields` 返回空切片 `[]T{}`，`err` 为 `nil`
- `GetPartialFields` 返回 `nil` 和 `pgx.ErrNoRows` 错误

```go
user, err := postgres.GetPartialFields[entity.User](ctx, pool, sb)
if err != nil {
    if err == pgx.ErrNoRows {
        // 未找到记录
        return nil, errors.New("user not found")
    }
    // 其他错误
    return nil, err
}
```

## 底层实现

新方法使用 `RowToStructByNameLax` 作为扫描函数，它是 `pgx.CollectRows` 的宽松模式：

```go
// 宽松模式：允许结构体字段多于查询列
result, err := pgx.CollectRows(rows, RowToStructByNameLax[T])
```

相比之下，`RowToStructByNameStrict` 是严格模式，要求完全匹配：

```go
// 严格模式：结构体字段必须与查询列完全匹配（通常不需要）
result, err := pgx.CollectRows(rows, RowToStructByNameStrict[T])
```

## 总结

`SelectPartialFields` 和 `GetPartialFields` 提供了一种**类型安全**且**高性能**的方式来查询部分字段。

**推荐使用场景**：
- ✅ 列表页查询（只查询展示字段）
- ✅ 导出功能（只查询需要的字段）
- ✅ 性能优化（排除大字段）
- ✅ 按需加载（分阶段查询数据）

**不推荐场景**：
- ❌ 简单的单表全字段查询（使用原有的 `Select` 即可）
- ❌ 需要严格字段匹配的场景（使用 `RowToStructByNameStrict`）

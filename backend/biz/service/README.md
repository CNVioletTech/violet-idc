# Service 层说明

## Converter 工具

位于 `biz/utils/converter.go`，提供类型转换和数据映射功能。

### 核心函数

- `Copy[T, S](src *S) *T` - 单个对象转换
- `ArrCopy[T, S](src []S) []T` - 数组转换
- `ConvertToEntity[E, R](req *R) *E` - 请求转实体
- `ConvertFromEntity[R, E](entity *E) *R` - 实体转响应
- `ConvertToEntityList[E, R](reqList []R) []E` - 请求列表转实体列表
- `ConvertFromEntityList[R, E](entityList []E) []R` - 实体列表转响应列表
- `MergeUpdates[E, R](existing *E, req *R)` - 合并更新字段
- `BuildQueryParams[T, R](req *R) *T` - 构建查询参数

### 支持的类型转换

- `string` ↔ `zeronull.Text`
- `int64` ↔ `zeronull.Int8`
- `int32` ↔ `zeronull.Int4`
- `int` ↔ `zeronull.Int2`
- `float64` ↔ `zeronull.Float8`
- `int64` ↔ `types.JsonTime` (Unix 时间戳)
- `time.Time` ↔ `types.JsonTime`
- `time.Time` ↔ `types.ZeroNullJsonTime`
- 指针类型自动处理

### 使用示例

```go
// 请求转实体
adminEntity := utils.ConvertToEntity[entity.Admin](req)

// 实体转响应
return utils.ConvertFromEntity[admin.AdminInfo](result), nil

// 列表转换
resp.List = utils.ConvertFromEntityList[*admin.AdminInfo](result.Items)

// 更新合并
utils.MergeUpdates(existingAdmin, req)
```

### 性能损耗

Converter 使用反射实现，存在以下性能开销：

- **反射开销**: 每次转换需要遍历结构体字段，进行类型检查和转换
- **内存分配**: 创建新对象和中间变量会增加 GC 压力
- **适用场景**: 适合非高频调用的业务逻辑层，不建议在热路径使用

**优化建议**:
- 高性能场景手动编写转换代码
- 缓存反射结果（如需频繁转换同一类型）
- 避免在循环中大量使用

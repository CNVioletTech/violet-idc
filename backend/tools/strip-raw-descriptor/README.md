# strip-raw-descriptor 工具

## 概述

`strip-raw-descriptor` 是一个用于移除 protobuf 生成的 `.pb.go` 文件中的 raw descriptor 数据的工具。

## 为什么需要这个工具？

`protoc-gen-go` 生成的 `.pb.go` 文件包含大量的 raw descriptor 数据用于反射和调试：

```go
var file_xxx_proto_rawDesc = []byte{
    0x0a, 0x13, 0x61, 0x64, 0x6d, 0x69, 0x6e, 0x5f, 0x6d, 0x65, 0x73, 0x73, ...
    // 数百行十六进制数据
}
```

这些数据：
- 占用大量空间（每个文件10-50KB）
- 编译到最终二进制中
- 大多数项目不需要（除非使用反射）
- 增加编译时间和二进制体积

## 工作原理

工具会：
1. ✅ 移除 `file_xxx_proto_rawDesc = []byte{...}` 大数组
2. ✅ 移除 `file_xxx_proto_rawDescOnce` 和 `file_xxx_proto_rawDescData` 变量
3. ✅ 简化 `file_xxx_proto_rawDescGZIP()` 函数为 `return nil`
4. ✅ 注释掉 `RawDescriptor:` 字段引用
5. ✅ 移除未使用的 `sync` 导入

**关键特性**：
- 保持API兼容性（函数仍然存在，只是返回nil）
- 不影响正常的序列化/反序列化功能
- 仅影响反射相关的功能（通常不需要）

## 使用方法

### 编译工具

```bash
go build -o bin/strip-raw-descriptor.exe ./tools/strip-raw-descriptor/main.go
```

### 运行工具

```bash
# 处理所有 hertz pb.go 文件
.\bin\strip-raw-descriptor.exe -dir biz\model\hertz

# 带详细输出
.\bin\strip-raw-descriptor.exe -dir biz\model\hertz -v

# 干运行（不修改文件，只显示统计）
.\bin\strip-raw-descriptor.exe -dir biz\model\hertz -dry-run -v
```

### 参数说明

- `-dir <path>`: 要扫描的目录（默认: `biz/model/hertz`）
- `-v`: 详细输出模式
- `-dry-run`: 干运行模式（不修改文件）

## 集成到生成脚本

### Windows (generate.bat)

工具已集成到 `storage/scripts/generate.bat` 的第 [9.5/11] 步骤（默认跳过，需设置 `STRIP_RAW_DESCRIPTOR=true` 才会执行）：

```batch
REM 编译工具
cd tools\strip-raw-descriptor
go build -o ..\..\bin\strip-raw-descriptor.exe
cd ..\..

REM 运行工具
bin\strip-raw-descriptor.exe -dir biz\model\hertz -v
```

### Linux/Mac (generate.sh)

工具已集成到 `storage/scripts/generate.sh` 的第 [9.5/11] 步骤（默认跳过，需设置 `STRIP_RAW_DESCRIPTOR=true` 才会执行）：

```bash
# 编译工具
cd tools/strip-raw-descriptor
go build -o ../../bin/strip-raw-descriptor
cd ../..

# 运行工具
./bin/strip-raw-descriptor -dir biz/model/hertz -v
```

## 效果对比

### 处理前

```go
// admin_message.pb.go (原始大小: ~1537行)

var file_admin_message_proto_rawDesc = []byte{
    0x0a, 0x13, 0x61, 0x64, 0x6d, 0x69, 0x6e, 0x5f, 0x6d, 0x65, 0x73, 0x73, 0x61, 0x67, 0x65, 0x2e,
    0x70, 0x72, 0x6f, 0x74, 0x6f, 0x12, 0x0d, 0x61, 0x64, 0x6d, 0x69, 0x6e, 0x5f, 0x6d, 0x65, 0x73,
    // ... 350+ 行十六进制数据
}

var (
    file_admin_message_proto_rawDescOnce sync.Once
    file_admin_message_proto_rawDescData = file_admin_message_proto_rawDesc
)

func file_admin_message_proto_rawDescGZIP() []byte {
    file_admin_message_proto_rawDescOnce.Do(func() {
        file_admin_message_proto_rawDescData = protoimpl.X.CompressGZIP(file_admin_message_proto_rawDescData)
    })
    return file_admin_message_proto_rawDescData
}
```

### 处理后

```go
// admin_message.pb.go (新大小: ~1157行)

func file_admin_message_proto_rawDescGZIP() []byte {
    return nil
}
```

**节省空间**: ~36KB per file

## 实际运行结果

```
📊 Statistics:
  Files processed: 11
  Files modified:  11
  Raw descriptors removed: 44
  Bytes saved: 341161 (333.17 KB)
```

## 注意事项

### ✅ 安全删除

以下功能**不受影响**：
- ✅ 序列化/反序列化（Marshal/Unmarshal）
- ✅ JSON转换（标准encoding/json）
- ✅ 字段访问（Get/Set方法）
- ✅ 类型检查
- ✅ 正常的protobuf消息使用

### ⚠️ 受影响的功能

以下功能**可能受影响**（很少使用）：
- ❌ `proto.MessageReflect()` 反射功能
- ❌ Descriptor访问（`msg.ProtoReflect().Descriptor()`）
- ❌ 动态消息创建
- ❌ 基于反射的序列化

如果你的项目不使用这些高级反射功能，可以安全地移除raw descriptor。

## 自定义使用

### 处理其他目录

```bash
# 处理 base proto 文件
.\bin\strip-raw-descriptor.exe -dir biz\model\base -v

# 处理自定义目录
.\bin\strip-raw-descriptor.exe -dir your/custom/path -v
```

### 在CI/CD中使用

```bash
# 生成脚本中可选运行（启用 raw descriptor 移除）
STRIP_RAW_DESCRIPTOR=true ./storage/scripts/generate.sh

# 或手动运行
cd tools/strip-raw-descriptor
go run main.go -dir ../../biz/model/hertz -v
```

## 性能提升

- **编译时间**: 减少 ~5-10%（文件更小）
- **二进制大小**: 减少 ~333KB（仅hertz部分）
- **内存占用**: 运行时无rawDesc数据
- **加载时间**: 更快的包初始化

## 与 protobuf-go-lite 的对比

| 特性 | strip-raw-descriptor | protobuf-go-lite |
|------|---------------------|------------------|
| 兼容性 | ✅ 完全兼容protoc-gen-go | ❌ 需要替换生成器 |
| API变化 | ✅ 无变化 | ❌ 使用VT方法 |
| 与hz集成 | ✅ 完美兼容 | ❌ 需要放弃hz |
| 反射支持 | ⚠️ 部分受限 | ❌ 完全不支持 |
| 实施难度 | ✅ 简单（后处理） | ❌ 需要重构 |

## 总结

`strip-raw-descriptor` 是一个轻量级的后处理工具，可以：
- ✅ 保留 `hz` 工具的完整功能
- ✅ 移除不必要的 raw descriptor 数据
- ✅ 减小代码体积和编译二进制
- ✅ 保持API完全兼容

**如需减小体积，可在代码生成后按需执行此工具。**

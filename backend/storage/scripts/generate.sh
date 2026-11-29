#!/bin/bash

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/../.."

echo "============================================"
echo "Proto 代码生成脚本 (使用系统工具)"
echo "============================================"

# 检查系统工具是否已安装
USING_SYSTEM_TOOLS=true

needs_tool_rebuild=false
if [ -f biz/model/base/orm/orm.pb.go ]; then
    if grep -q "removed by strip-raw-descriptor" biz/model/base/orm/orm.pb.go; then
        needs_tool_rebuild=true
    fi
fi

echo ""
echo "[1/11] 编译 base proto（目录扫描）..."
echo ""

mapfile -d '' base_protos < <(find idl/base -type f -name "*.proto" -print0)
if [ "${#base_protos[@]}" -gt 0 ]; then
  for proto_file in "${base_protos[@]}"; do
    echo "  处理: $proto_file"
    protoc \
      --go_out=. \
      --go_opt=paths=source_relative \
      --proto_path=. \
      "$proto_file"
  done
else
  echo "  ⚠️  未找到 base proto 文件"
fi

echo ""
echo "[1.5/11] 移动 base proto 生成的 pb.go 文件..."
echo ""

# 创建 base 子目录
mkdir -p biz/model/base/api biz/model/base/orm

# 移动生成的 pb.go 文件到对应目录并修正 import 路径
while IFS= read -r -d '' f; do
  # 获取文件名（例如：api.pb.go）
  filename=$(basename "$f")
  # 获取子目录名（例如：从 idl/base/api.proto 提取 api）
  subdir=$(basename "$(dirname "$f")")
  
  # 特殊处理：如果文件在 idl/base/ 根目录，则根据文件名决定目标目录
  if [ "$subdir" = "base" ]; then
    # 从文件名提取子目录（例如：api.pb.go -> api）
    subdir=$(echo "$filename" | sed 's/\.pb\.go$//')
  fi
  
  target_dir="biz/model/base/$subdir"
  mkdir -p "$target_dir"
  
  echo "  移动: $f -> $target_dir/$filename"
  mv "$f" "$target_dir/" 2>/dev/null || true
done < <(find idl/base -type f -name "*.pb.go" -print0)

echo ""
echo "[2/11] 检查并安装工具..."
echo ""

# 检查工具是否已安装
all_tools_installed=true
for tool in protoc-gen-entity protoc-gen-repo protoc-gen-service; do
    if ! command -v "$tool" &> /dev/null; then
        all_tools_installed=false
        break
    fi
done

# 如果工具未安装或需要更新，自动安装
force_reinstall="${FORCE_REINSTALL:-false}"
if [ "$needs_tool_rebuild" = true ]; then
    force_reinstall=true
    echo "  ⚠️  检测到 base pb.go 已被 strip，强制重装工具..."
fi

if [ "$all_tools_installed" = false ] || [ "$force_reinstall" = "true" ]; then
    echo "  📦 安装/更新工具..."
    echo ""
    
    for tool in protoc-gen-entity protoc-gen-repo protoc-gen-service; do
        echo "    安装 $tool..."
        go install "./tools/$tool" 2>&1 | sed 's/^/      /'
    done
    
    echo ""
    echo "  ✅ 工具安装完成"
else
    echo "  ✅ 所有工具已安装"
fi

echo ""
echo "验证工具..."
for tool in protoc-gen-entity protoc-gen-repo protoc-gen-service; do
    if command -v "$tool" &> /dev/null; then
        echo "  ✅ $tool ($(which $tool))"
    else
        echo "  ❌ $tool 未找到"
        echo ""
        echo "请确保 \$GOPATH/bin 在 PATH 中："
        echo "  export PATH=\"\$PATH:\$(go env GOPATH)/bin\""
        exit 1
    fi
done

# 创建必要的目录
mkdir -p bin biz/model/entity biz/model/repo

echo ""
echo "[3/11] 生成 entity 代码（目录扫描）..."
echo ""

mapfile -d '' entity_protos < <(find idl/entity -type f -name "*.proto" -print0)
if [ "${#entity_protos[@]}" -gt 0 ]; then
  for proto_file in "${entity_protos[@]}"; do
    echo "  处理: $proto_file"
    protoc \
      --entity_out=. \
      --entity_opt=paths=source_relative \
      --proto_path=. \
      "$proto_file"
  done
fi

echo ""
echo "[4/11] 移动 entity 文件..."
echo ""

# 创建目标目录并递归移动生成文件（支持子目录）
mkdir -p biz/model/entity
while IFS= read -r -d '' f; do
  mv "$f" biz/model/entity/ 2>/dev/null || true
done < <(find idl/entity -type f -name "*.entity.go" -print0)

echo ""
echo "[5/11] 生成 repo 代码（从 entity 目录扫描）..."
echo ""

mapfile -d '' entity_protos < <(find idl/entity -type f -name "*.proto" -print0)
if [ "${#entity_protos[@]}" -gt 0 ]; then
  for proto_file in "${entity_protos[@]}"; do
    echo "  处理: $proto_file"
    protoc \
      --repo_out=. \
      --repo_opt=paths=source_relative \
      --proto_path=. \
      "$proto_file"
  done
fi

echo ""
echo "[6/11] 移动 repo 文件..."
echo ""

mkdir -p biz/model/repo
while IFS= read -r -d '' f; do
  mv "$f" biz/model/repo/ 2>/dev/null || true
done < <(find idl/entity -type f -name "*_repo.repo.go" -print0)

echo ""
echo "[7/11] 生成 service 代码..."
echo ""

mapfile -d '' hertz_protos < <(find idl/hertz -type f -name "*.proto" -print0)
if [ "${#hertz_protos[@]}" -gt 0 ]; then
  for proto_file in "${hertz_protos[@]}"; do
    echo "  处理: $proto_file"
    protoc \
      --service_out=. \
      --service_opt=paths=source_relative \
      --proto_path=. \
      "$proto_file"
  done
fi

echo ""
echo "[8/11] 生成 hertz 代码..."
echo ""

# 使用 hz 工具生成 hertz 代码（保留 Hertz 特殊 tags）
if [ "${#hertz_protos[@]}" -gt 0 ]; then
  for proto_file in "${hertz_protos[@]}"; do
    echo "  处理: $proto_file"
    hz update -I . --customize_package=storage/yaml/package.yaml --unset_omitempty --idl "$proto_file"
  done
fi

echo ""
echo "============================================"
echo "[9/11] 跳过移除 pb.go 中的 raw descriptor"
echo "============================================"
echo ""
echo "已跳过 strip-raw-descriptor（移除 RawDescriptor 会导致 protobuf init 触发 panic: mismatching cardinality）"

echo ""
echo "[10/11] 更新 migrate 实体列表..."
echo ""

ENTITY_DIR="biz/model/entity"

echo "正在扫描 entity 文件..."

entities=()
for file in ${ENTITY_DIR}/*.entity.go; do
    if [ -f "$file" ]; then
        entity_name=$(sed -n 's/^type \([A-Z][A-Za-z0-9_]*\) struct.*/\1/p' "$file" | head -1)
        
        if [ ! -z "$entity_name" ] && [ "$entity_name" != "Migrations" ]; then
            entities+=("$entity_name")
            echo "  发现 entity: $entity_name"
        fi
    fi
done

IFS=$'\n' sorted_entities=($(sort <<<"${entities[*]}"))
unset IFS

echo ""
echo "找到 ${#sorted_entities[@]} 个 entity，正在生成代码..."

# 构建 entity 列表（使用真正的 tab 字符）
entity_list=""
for entity in "${sorted_entities[@]}"; do
    entity_list="${entity_list}"$'\t\t'"&entity.${entity}{},"$'\n'
done
# 移除末尾的换行符，避免产生空行
entity_list="${entity_list%$'\n'}"

# 更新 tools/migrate/main.go
if [ -f "tools/migrate/main.go" ]; then
    temp_file=$(mktemp)
    
    awk -v entities="$entity_list" '
    BEGIN { in_entities = 0 }
    {
        if ($0 ~ /entities := \[\]migrate\.Entity{/) {
            in_entities = 1
            print $0
            print entities
            next
        }
        
        if (in_entities && $0 ~ /^[\t ]*}/) {
            in_entities = 0
            print $0
            next
        }
        
        if (!in_entities) {
            print $0
        }
    }
    ' "tools/migrate/main.go" > "$temp_file"
    
    mv "$temp_file" "tools/migrate/main.go"
    
    echo "  ✅ 已更新 tools/migrate/main.go"
else
    echo "  ⚠️  未找到 tools/migrate/main.go"
fi

echo ""
echo "  注册的 entity:"
for entity in "${sorted_entities[@]}"; do
    echo "   - $entity"
done

echo ""
echo "============================================"
echo "[11/11] 生成 swagger 文档"
echo "============================================"
swag init -g swagger_main.go -o ./docs --parseInternal --parseDependency --overridesFile .swaggo 2>&1 | grep -v "cannot find type definition: structpb.Struct" | grep -v "Skipping.*recursion detected"

echo "✅ Swagger 文档生成完成 (注: structpb.Struct 字段在文档中显示为 object 类型)"

echo ""
echo "============================================"
echo "代码生成完成"
echo "============================================"
echo ""

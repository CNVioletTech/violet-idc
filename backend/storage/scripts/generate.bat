@echo off
chcp 65001 >nul
setlocal enabledelayedexpansion

echo ============================================
echo Proto 代码生成脚本
echo ============================================

REM 切换到项目根目录（脚本目录：storage\scripts）
cd /d "%~dp0..\.."
set "PROJECT_ROOT=%cd%"

REM 创建 bin 目录（如果不存在）
if not exist bin mkdir bin

echo.
echo [1/11] 编译 base proto（目录扫描）...
echo.

REM 扫描并编译 idl\base 下的所有 proto（使用相对路径）
for /R "idl\base" %%F in (*.proto) do (
    set "FULL_PATH=%%F"
    set "REL_PATH=!FULL_PATH:%PROJECT_ROOT%\=!"
    echo   处理: !REL_PATH!
    protoc --go_out=. --go_opt=paths=source_relative --proto_path=. "!REL_PATH!"
    if errorlevel 1 (
        echo base proto 编译失败: !REL_PATH!
        exit /b 1
    )
    set "PROTO_NAME=%%~nF"
    if not exist "biz\model\base\!PROTO_NAME!" mkdir "biz\model\base\!PROTO_NAME!"
    set "PROTO_DIR=%%~dpF"
    set "REL_DIR=!PROTO_DIR:%PROJECT_ROOT%\=!"
    if exist "!REL_DIR!!PROTO_NAME!.pb.go" move /Y "!REL_DIR!!PROTO_NAME!.pb.go" "biz\model\base\!PROTO_NAME!\" 2>nul
)

echo.
echo [2/11] 编译 protoc 插件...
echo.

REM 编译 entity 插件
cd tools\protoc-gen-entity
go build -o ..\..\bin\protoc-gen-entity.exe
if errorlevel 1 (
    echo 编译 entity 插件失败
    exit /b 1
)
cd ..\..

REM 编译 repo 插件
cd tools\protoc-gen-repo
go build -o ..\..\bin\protoc-gen-repo.exe
if errorlevel 1 (
    echo 编译 repo 插件失败
    exit /b 1
)
cd ..\..

REM 编译 service 插件
cd tools\protoc-gen-service
go build -o ..\..\bin\protoc-gen-service.exe
if errorlevel 1 (
    echo 编译 service 插件失败
    exit /b 1
)
cd ..\..

REM 编译 strip-raw-descriptor 工具
echo 编译 strip-raw-descriptor 工具...
cd tools\strip-raw-descriptor
go build -o ..\..\bin\strip-raw-descriptor.exe
if errorlevel 1 (
    echo 编译 strip-raw-descriptor 工具失败
    exit /b 1
)
cd ..\..

echo 插件编译完成

echo.
echo [3/11] 生成 entity 代码（目录扫描）...
echo.

REM 扫描并生成 idl\entity 下的所有 proto
for /R "idl\entity" %%F in (*.proto) do (
    set "FULL_PATH=%%F"
    set "REL_PATH=!FULL_PATH:%PROJECT_ROOT%\=!"
    echo   处理: !REL_PATH!
    protoc ^
      --plugin=protoc-gen-entity=bin\protoc-gen-entity.exe ^
      --entity_out=. ^
      --entity_opt=paths=source_relative ^
      --proto_path=. ^
      "!REL_PATH!"
    if errorlevel 1 (
        echo entity 代码生成失败: !REL_PATH!
        exit /b 1
    )
)

echo.
echo [4/11] 移动 entity 文件...
echo.

REM 创建目标目录
if not exist biz\model\entity mkdir biz\model\entity

REM 递归移动生成文件（支持子目录）
for /R "idl\entity" %%G in (*.entity.go) do move /Y "%%G" "biz\model\entity\" 2>nul

echo.
echo [5/11] 生成 repo 代码（从 entity 目录扫描）...
echo.

REM 扫描 idl\entity 下的所有 proto 来生成 repo 代码
for /R "idl\entity" %%F in (*.proto) do (
    set "FULL_PATH=%%F"
    set "REL_PATH=!FULL_PATH:%PROJECT_ROOT%\=!"
    echo   处理: !REL_PATH!
    protoc ^
      --plugin=protoc-gen-repo=bin\protoc-gen-repo.exe ^
      --repo_out=. ^
      --repo_opt=paths=source_relative ^
      --proto_path=. ^
      "!REL_PATH!"
    if errorlevel 1 (
        echo repo 代码生成失败: !REL_PATH!
        exit /b 1
    )
)

echo.
echo [6/11] 移动 repo 文件（从 entity 目录）...
echo.

REM 创建目标目录
if not exist biz\model\repo mkdir biz\model\repo

REM 递归移动生成文件
for /R "idl\entity" %%G in (*_repo.repo.go) do (
    move /Y "%%G" "biz\model\repo\" 2>nul
)

echo.
echo [7/11] 生成 service 代码（目录扫描）...
echo.

REM 扫描并生成 idl\hertz 下的所有 proto
for /R "idl\hertz" %%F in (*.proto) do (
    set "FULL_PATH=%%F"
    set "REL_PATH=!FULL_PATH:%PROJECT_ROOT%\=!"
    echo   处理: !REL_PATH!
    protoc ^
      --plugin=protoc-gen-service=bin\protoc-gen-service.exe ^
      --service_out=. ^
      --service_opt=paths=source_relative ^
      --proto_path=. ^
      "!REL_PATH!"
    if errorlevel 1 (
        echo service 代码生成失败: !REL_PATH!
        exit /b 1
    )
)

echo.
echo [8/11] 生成 hertz 代码（目录扫描）...
echo.

REM 按目录扫描生成 hertz
for /R "idl\hertz" %%F in (*.proto) do (
    set "FULL_PATH=%%F"
    set "REL_PATH=!FULL_PATH:%PROJECT_ROOT%\=!"
    echo   处理: !REL_PATH!
    hz update -I . --customize_package=storage/yaml/package.yaml --unset_omitempty --idl "!REL_PATH!"
    if errorlevel 1 (
        echo hertz 代码生成失败: !REL_PATH!
        exit /b 1
    )
)

echo.
echo ============================================
echo [9/11] 跳过移除 pb.go 中的 raw descriptor
echo ============================================
echo.
echo 已跳过 strip-raw-descriptor（移除 RawDescriptor 会导致 protobuf init 触发 panic: mismatching cardinality）

echo.
echo ============================================
echo [10/11] 更新 migrate 实体列表
echo ============================================

set "ENTITY_DIR=biz\model\entity"
set "MIGRATE_FILE=tools\migrate\main.go"

echo 正在扫描 entity 文件...

REM 收集所有 entity 名称到临时文件
set "TEMP_ENTITIES=%TEMP%\entities_%RANDOM%.txt"
set "TEMP_SORTED=%TEMP%\entities_sorted_%RANDOM%.txt"

if exist "%TEMP_ENTITIES%" del "%TEMP_ENTITIES%"

set "count=0"
for %%G in (%ENTITY_DIR%\*.entity.go) do (
    for /f "usebackq tokens=2" %%a in (`findstr /r "^type.*struct" "%%G"`) do (
        set "entity_name=%%a"
        if not "!entity_name!"=="Migrations" (
            echo   发现 entity: !entity_name!
            echo !entity_name!>> "%TEMP_ENTITIES%"
            set /a count+=1
        )
    )
)

echo.
echo 找到 !count! 个 entity，正在生成代码...

if not exist "%MIGRATE_FILE%" (
    echo 警告: %MIGRATE_FILE% 不存在，跳过更新
    goto :skip_migrate
)

REM 排序 entity 列表
if exist "%TEMP_ENTITIES%" (
    sort "%TEMP_ENTITIES%" > "%TEMP_SORTED%"
) else (
    echo 没有找到 entity 文件
    goto :skip_migrate
)

REM 使用 PowerShell 来处理文件更新（bat 难以处理多行替换）
powershell -NoProfile -Command ^
    "$utf8NoBom = New-Object System.Text.UTF8Encoding($false);" ^
    "$content = [System.IO.File]::ReadAllText('%MIGRATE_FILE%', $utf8NoBom);" ^
    "$entities = Get-Content '%TEMP_SORTED%' | Where-Object { $_ -ne '' } | Sort-Object;" ^
    "$entityLines = ($entities | ForEach-Object { [char]9 + [char]9 + '&entity.' + $_ + '{},' }) -join [char]10;" ^
    "$pattern = '(?s)(entities := \[\]migrate\.Entity\{).*?(\n\s*\})';" ^
    "$replacement = \"`$1`n$entityLines`$2\";" ^
    "$newContent = $content -replace $pattern, $replacement;" ^
    "[System.IO.File]::WriteAllText('%MIGRATE_FILE%', $newContent, $utf8NoBom)"

if errorlevel 1 (
    echo 更新 migrate 文件失败
) else (
    echo √ 已更新 %MIGRATE_FILE%
    echo    注册的 entity:
    for /f "usebackq" %%e in ("%TEMP_SORTED%") do (
        echo    - %%e
    )
)

REM 清理临时文件
if exist "%TEMP_ENTITIES%" del "%TEMP_ENTITIES%"
if exist "%TEMP_SORTED%" del "%TEMP_SORTED%"

:skip_migrate

echo.
echo Generated files:
dir /B biz\model\entity\*.go 2>nul || echo   ^(no entity files^)
dir /B biz\model\repo\*.go 2>nul || echo   ^(no repo files^)
dir /B /S biz\model\hertz\*.go 2>nul || echo   ^(no hertz files^)

echo.
echo ============================================
echo [11/11] 生成 swagger 文档
echo ============================================
swag init -g swagger_main.go -o ./docs --parseInternal 2>&1 | findstr /v "cannot find type definition: structpb.Struct" | findstr /v "Skipping.*recursion detected"

echo √ Swagger 文档生成完成 (注: structpb.Struct 字段在文档中显示为 object 类型)

echo.
echo ============================================
echo 代码生成完成
echo ============================================

// Package builtintpl 内置模板包的随二进制分发与安装。
//
// 内置模板（source=builtin）随可执行文件一起编译进去（go:embed），启动时释放到
// 模板资源根目录并登记进 site_templates。这样做的理由：
//   - 部署只需一个二进制，不依赖源码目录里的 assets；
//   - 任何环境下都至少有一套可用模板，上传的第三方模板出问题能立刻切回来；
//   - 版本升级时文件随二进制一起更新，不会出现"代码新、模板旧"的错配。
//
// 覆盖策略：内置模板目录由本包独占，每次启动按 embed 内容重写；
// 数据库行只更新元信息与配置项声明（fields），管理员在后台填的配置值（values）保留。
// 仅当该 scope 还没有启用中的模板时才自动启用，绝不抢占管理员已选的模板。
package builtintpl

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"Printf/backend_template/pkg/templatepkg"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed all:assets
var assets embed.FS

const assetsRoot = "assets"

// Install 释放全部内置模板到 root 并登记入库。
// 单个模板失败只记日志跳过：内置模板装不上不该让整个服务起不来。
func Install(ctx context.Context, db *pgxpool.Pool, root string) error {
	scopes, err := fs.ReadDir(assets, assetsRoot)
	if err != nil {
		return fmt.Errorf("读取内置模板目录: %w", err)
	}
	for _, scope := range scopes {
		if !scope.IsDir() {
			continue
		}
		keys, err := fs.ReadDir(assets, epath(assetsRoot, scope.Name()))
		if err != nil {
			continue
		}
		for _, key := range keys {
			if !key.IsDir() {
				continue
			}
			src := epath(assetsRoot, scope.Name(), key.Name())
			if err := installOne(ctx, db, root, src); err != nil {
				hlog.CtxWarnf(ctx, "[TEMPLATE] 内置模板安装失败 %s: %v", src, err)
			}
		}
	}
	return nil
}

// path embed.FS 一律用 "/" 分隔，不能用 filepath.Join（Windows 上会变成 "\"）
func epath(parts ...string) string { return strings.Join(parts, "/") }

// IsBuiltin 判断 (scope, key) 是否是随二进制分发的内置模板。
//
// 内置模板目录由本包独占，每次启动都按 embed 里的内容重写（见 writeTree）。
// 如果允许上传一个同名的包，它会先落盘、再被下一次启动无声地覆盖回去 ——
// 管理员看到的是"传上去了、生效了，重启之后又变回原样"，查不出原因。
// 数据库那行也是同一个 (scope, template_key) 唯一键，上传会把 source 冲成
// upload、启动再冲回 builtin，两边来回打架。所以上传侧必须直接拒绝。
func IsBuiltin(scope, key string) bool {
	if scope == "" || key == "" {
		return false
	}
	// scope/key 都会被拼进 embed 路径，含分隔符或上跳一律不认
	if strings.ContainsAny(scope, `/\.`) || strings.ContainsAny(key, `/\.`) {
		return false
	}
	_, err := fs.Stat(assets, epath(assetsRoot, scope, key, "template.json"))
	return err == nil
}

func installOne(ctx context.Context, db *pgxpool.Pool, root, src string) error {
	raw, err := assets.ReadFile(epath(src, "template.json"))
	if err != nil {
		return fmt.Errorf("缺少 template.json")
	}
	var mf templatepkg.Manifest
	if err := sonic.Unmarshal(raw, &mf); err != nil {
		return fmt.Errorf("template.json 解析失败: %w", err)
	}
	if mf.Key == "" || mf.Scope == "" || !templatepkg.ValidScopes[mf.Scope] {
		return fmt.Errorf("清单字段非法 key=%q scope=%q", mf.Key, mf.Scope)
	}
	if mf.Entry == "" {
		mf.Entry = "index.html"
	}

	assetPath := mf.Scope + "/" + mf.Key
	dest := filepath.Join(root, filepath.FromSlash(assetPath))
	if err := writeTree(src, dest); err != nil {
		return err
	}

	preview := ""
	if mf.Preview != "" {
		preview = "/templates/" + assetPath + "/" + strings.TrimPrefix(mf.Preview, "/")
	}
	fields, _ := sonic.MarshalString(mf.Config)

	// config：fields 跟着二进制更新，values 保留后台已填的值
	if _, err := db.Exec(ctx, `
		INSERT INTO site_templates (template_key, scope, name, version, author, description,
		    preview_url, asset_path, entry_file, source, config, is_active, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),$8,$9,'builtin',
		    jsonb_build_object('fields', $10::jsonb, 'values', '{}'::jsonb), false, 1, NOW(), NOW())
		ON CONFLICT (scope, template_key) DO UPDATE SET
		    name = EXCLUDED.name, version = EXCLUDED.version, author = EXCLUDED.author,
		    description = EXCLUDED.description, preview_url = EXCLUDED.preview_url,
		    asset_path = EXCLUDED.asset_path, entry_file = EXCLUDED.entry_file,
		    source = 'builtin',
		    config = jsonb_build_object('fields', $10::jsonb,
		        'values', COALESCE(site_templates.config->'values', '{}'::jsonb)),
		    updated_at = NOW()`,
		mf.Key, mf.Scope, mf.Name, mf.Version, mf.Author, mf.Description,
		preview, assetPath, mf.Entry, fields); err != nil {
		return fmt.Errorf("落库失败: %w", err)
	}

	// 该 scope 尚无启用模板时兜底启用自己（管理员已选别的就不动）
	if _, err := db.Exec(ctx, `
		UPDATE site_templates SET is_active = true, updated_at = NOW()
		WHERE scope = $1 AND template_key = $2 AND status = 1
		  AND NOT EXISTS (SELECT 1 FROM site_templates WHERE scope = $1 AND is_active = true)`,
		mf.Scope, mf.Key); err != nil {
		return fmt.Errorf("启用失败: %w", err)
	}
	return nil
}

// writeTree 把 embed 里的一棵目录树重写到 dest（先清空，避免上个版本的残留文件）
func writeTree(src, dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("清理旧目录 %s: %w", dest, err)
	}
	return fs.WalkDir(assets, src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, src), "/")
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := assets.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

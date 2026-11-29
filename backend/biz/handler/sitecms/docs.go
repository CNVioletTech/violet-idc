// 开发文档接口：把 docs/ 下的 Markdown 与 swagger.json 提供给管理后台内嵌展示。
//
// 为什么读文件而不是把文档塞进数据库：文档跟着代码走、随代码评审一起改，
// 放仓库里才能保证「文档与这版代码一致」。后台只做只读展示。
//
// 安全：只允许读取白名单目录下的 .md/.json，文件名做严格校验，
// 防止 ../ 之类的路径穿越把服务器上的任意文件读出来。

package sitecms

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// docsDir 文档目录，允许用环境变量覆盖（容器里文档可能挂在别处）
func docsDir() string {
	if d := os.Getenv("APP_DOCS_DIR"); d != "" {
		return d
	}
	return "./docs"
}

// docMeta 文档分组与标题：给裸文件名一个人类可读的名字与归类，
// 未登记的文件按文件名兜底展示，不会丢失。
var docMeta = map[string]struct{ Title, Group string }{
	"architecture.md":             {"系统架构（完整）", "架构"},
	"architecture-overview.md":    {"架构总览", "架构"},
	"platform-architecture-v4.md": {"平台架构 v4", "架构"},
	"microservice-roadmap.md":     {"微服务演进路线", "架构"},
	"module-development.md":       {"模块开发指南", "开发"},
	"codegen.md":                  {"代码生成", "开发"},
	"ai-collaboration.md":         {"AI 协作规范", "开发"},
	"agent-context.md":            {"Agent 上下文", "开发"},
	"open-api.md":                 {"OpenAPI 说明", "接口"},
	"site-cms.md":                 {"官网内容与模板", "接口"},
	"finance-ledger.md":           {"财务记账口径", "业务"},
	"product-decisions.md":        {"产品决策记录", "业务"},
}

type docItem struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Group string `json:"group"`
	Size  int64  `json:"size"`
}

// AdminListDocs GET /v1/admin/docs
func AdminListDocs(ctx context.Context, c *app.RequestContext) {
	entries, err := os.ReadDir(docsDir())
	if err != nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []docItem{}})
		return
	}
	list := []docItem{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		meta, ok := docMeta[e.Name()]
		if !ok {
			meta.Title = strings.TrimSuffix(e.Name(), ".md")
			meta.Group = "其它"
		}
		list = append(list, docItem{Name: e.Name(), Title: meta.Title, Group: meta.Group, Size: info.Size()})
	}
	// 按分组再按标题排序，保证后台侧边栏顺序稳定
	sort.Slice(list, func(i, j int) bool {
		if list[i].Group != list[j].Group {
			return list[i].Group < list[j].Group
		}
		return list[i].Title < list[j].Title
	})
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// safeDocPath 校验文件名并返回其绝对路径。
// 只接受纯文件名（不含任何目录分隔），从根上杜绝路径穿越。
func safeDocPath(name string) (string, bool) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", false
	}
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".md") && !strings.HasSuffix(lower, ".json") {
		return "", false
	}
	full := filepath.Join(docsDir(), name)
	// 二次校验：解析后必须仍在 docs 目录内
	absDir, err1 := filepath.Abs(docsDir())
	absFull, err2 := filepath.Abs(full)
	if err1 != nil || err2 != nil {
		return "", false
	}
	rel, err := filepath.Rel(absDir, absFull)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return full, true
}

// AdminGetDoc GET /v1/admin/docs/:name  返回文档原文（Markdown / JSON）
func AdminGetDoc(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	full, ok := safeDocPath(name)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	data, err := os.ReadFile(full) //nolint:gosec // 路径已经过 safeDocPath 白名单校验
	if err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"name":    name,
		"content": string(data),
	})
}

// AdminSwagger GET /v1/admin/docs-swagger  返回 OpenAPI 规范供后台渲染接口文档
func AdminSwagger(ctx context.Context, c *app.RequestContext) {
	data, err := os.ReadFile(filepath.Join(docsDir(), "swagger.json"))
	if err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	c.Data(200, "application/json; charset=utf-8", data)
}

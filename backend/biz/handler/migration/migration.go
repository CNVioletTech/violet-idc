// Package migration 管理端「数据迁移」接口：从魔方财务 3.x / 魔方业务管理系统 v10 的备份导入。
//
// 手写路由，挂在 extension.interop 模块下（internal/app/builtin_modules.go，
// 开关 APP_MODULE_INTEROP_ENABLED）；权限点见 tools/seed/seedmenu。
//
// 备份文件不走上传（几 GB 的备份过不了 4MB 的请求体上限）：运维把文件放到
// 本地存储根目录下的 migrations/ 子目录，页面从 GET /files 里选。
package migration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/migration_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/interop/migrate"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// backupDir 备份文件目录：<本地存储根>/migrations。
func backupDir() string {
	root := "storage/uploads"
	if globals.Cfg != nil && globals.Cfg.Storage.Local.RootPath != "" {
		root = globals.Cfg.Storage.Local.RootPath
	}
	return filepath.Join(root, "migrations")
}

// Sources GET /api/v1/admin/migration/sources 支持的来源系统与默认口径。
func Sources(ctx context.Context, c *app.RequestContext) {
	systems := []map[string]any{
		{"value": string(migrate.SystemMofang3), "label": "魔方财务 3.x（老财务，shd_ 前缀）"},
		{"value": string(migrate.SystemZJMF10), "label": "魔方业务管理系统 v10（idcsmart_ 前缀）"},
	}
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{
		"systems":         systems,
		"default_options": migration_service.DefaultOptions(),
		"backup_dir":      backupDir(),
	})
}

// Files GET /api/v1/admin/migration/files 备份目录里的候选文件。
func Files(ctx context.Context, c *app.RequestContext) {
	dir := backupDir()
	_ = os.MkdirAll(dir, 0o755)
	entries, err := os.ReadDir(dir)
	if err != nil {
		utils.Error(ctx, c, code.MigrationSourceDirMissing)
		return
	}
	list := []map[string]any{}
	for _, e := range entries {
		if e.IsDir() || !migrate.Ext(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, map[string]any{
			"name": e.Name(), "path": filepath.Join(dir, e.Name()), "size": info.Size(),
			"modified_at": info.ModTime().Format("2006-01-02 15:04:05"),
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["modified_at"].(string) > list[j]["modified_at"].(string) })
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"dir": dir, "list": list})
}

// ListJobs GET /api/v1/admin/migration/jobs
func ListJobs(ctx context.Context, c *app.RequestContext) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	jobs, err := migration_service.ListJobs(ctx, limit)
	if err != nil {
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"list": jobs, "count": len(jobs)})
}

type jobBody struct {
	SourcePath   string                     `json:"source_path"`
	SourceSystem string                     `json:"source_system"`
	SourceLabel  string                     `json:"source_label"`
	Options      *migration_service.Options `json:"options"`
}

// CreateJob POST /api/v1/admin/migration/jobs
func CreateJob(ctx context.Context, c *app.RequestContext) {
	var b jobBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 路径只允许在备份目录里，或者是绝对路径（运维显式指定）
	path := strings.TrimSpace(b.SourcePath)
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(backupDir(), filepath.Base(path))
	}
	opts := migration_service.DefaultOptions()
	if b.Options != nil {
		opts = *b.Options
	}
	if opts.PasswordPolicy != "bridge" && opts.PasswordPolicy != "reset" {
		utils.Error(ctx, c, code.MigrationOptionsInvalid)
		return
	}
	job, err := migration_service.CreateJob(ctx, path, b.SourceSystem, b.SourceLabel, utils.CurrentAdminID(c), opts)
	if err != nil {
		utils.ErrorDetail(ctx, c, code.MigrationFileInvalid, err.Error())
		return
	}
	utils.Ok(ctx, c, code.MigrationSuccess, job)
}

func jobID(ctx context.Context, c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.MigrationJobNotFound)
		return 0
	}
	return id
}

// GetJob GET /api/v1/admin/migration/jobs/:id
// 比列表多一个 rollback：现在能不能撤回、为什么、被哪些新数据挡住。
func GetJob(ctx context.Context, c *app.RequestContext) {
	id := jobID(ctx, c)
	if id == 0 {
		return
	}
	job, err := migration_service.JobDetail(ctx, id)
	if err != nil {
		utils.Error(ctx, c, code.MigrationJobNotFound)
		return
	}
	utils.Ok(ctx, c, code.MigrationSuccess, job)
}

// UpdateJob PUT /api/v1/admin/migration/jobs/:id 改口径 / 名称
func UpdateJob(ctx context.Context, c *app.RequestContext) {
	id := jobID(ctx, c)
	if id == 0 {
		return
	}
	var b jobBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Options == nil {
		utils.Error(ctx, c, code.MigrationOptionsInvalid)
		return
	}
	if b.Options.PasswordPolicy != "bridge" && b.Options.PasswordPolicy != "reset" {
		utils.Error(ctx, c, code.MigrationOptionsInvalid)
		return
	}
	if err := migration_service.UpdateOptions(ctx, id, *b.Options, b.SourceLabel); err != nil {
		utils.ErrorDetail(ctx, c, code.MigrationJobBusy, err.Error())
		return
	}
	job, _ := migration_service.GetJob(ctx, id)
	utils.Ok(ctx, c, code.MigrationSuccess, job)
}

func start(mode migration_service.Mode) func(ctx context.Context, c *app.RequestContext) {
	return func(ctx context.Context, c *app.RequestContext) {
		id := jobID(ctx, c)
		if id == 0 {
			return
		}
		if err := migration_service.Start(ctx, id, mode, utils.CurrentAdminID(c)); err != nil {
			utils.ErrorDetail(ctx, c, code.MigrationStartFailed, err.Error())
			return
		}
		job, _ := migration_service.GetJob(ctx, id)
		utils.Ok(ctx, c, code.MigrationSuccess, job)
	}
}

// Probe POST /jobs/:id/probe；DryRun POST /jobs/:id/dry-run；Run POST /jobs/:id/run
var (
	Probe  = start(migration_service.ModeProbe)
	DryRun = start(migration_service.ModeDryRun)
	Run    = start(migration_service.ModeRun)
)

// Cancel POST /api/v1/admin/migration/jobs/:id/cancel
// cancelled=true 是已经发出取消，写完手上那一条才停；停下以后任务状态变成 cancelled。
func Cancel(ctx context.Context, c *app.RequestContext) {
	id := jobID(ctx, c)
	if id == 0 {
		return
	}
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"cancelled": migration_service.Cancel(ctx, id)})
}

// Rollback POST /api/v1/admin/migration/jobs/:id/rollback
// 不允许撤回时什么都没动，data.rollback 里是原因和挡住撤回的数据，形状同详情接口。
func Rollback(ctx context.Context, c *app.RequestContext) {
	id := jobID(ctx, c)
	if id == 0 {
		return
	}
	res, err := migration_service.Rollback(ctx, id, utils.CurrentAdminID(c))
	if err != nil {
		data := map[string]any{"error": err.Error()}
		var blocked *migration_service.RollbackBlockedError
		if errors.As(err, &blocked) {
			data["rollback"] = blocked.Check
		}
		errdetail.Set(ctx, err.Error())
		utils.ErrorWithData(ctx, c, code.MigrationRollbackFailed, data)
		return
	}
	utils.Ok(ctx, c, code.MigrationSuccess, res)
}

// LegacyRecords GET /api/v1/admin/tenants/:id/legacy-records?kind=&page=&limit=
// 客户详情「历史记录」页签：迁移来的账单 / 余额流水 / 支付流水（只读）。
func LegacyRecords(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 {
		utils.Error(ctx, c, code.CrmTenantNotFound)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	kind := strings.TrimSpace(c.Query("kind"))
	where := `tenant_id = $1`
	args := []any{tid}
	if kind != "" {
		where += ` AND kind = $2`
		args = append(args, kind)
	}
	var count int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM legacy_records WHERE `+where, args...).Scan(&count)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, source_system, kind, source_id, to_char(occurred_at, 'YYYY-MM-DD HH24:MI:SS'), amount::text, title, status, payload
		FROM legacy_records WHERE `+where+` ORDER BY occurred_at DESC, id DESC LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), args...)
	if err != nil {
		utils.ServerError(ctx, c)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, srcID int64
		var system, k, occurred, amount, title, status string
		var payload []byte
		if rows.Scan(&id, &system, &k, &srcID, &occurred, &amount, &title, &status, &payload) != nil {
			continue
		}
		var p any
		_ = sonic.Unmarshal(payload, &p)
		list = append(list, map[string]any{"id": id, "source_system": system, "kind": k, "source_id": srcID, "occurred_at": occurred, "amount": amount, "title": title, "status": status, "payload": p})
	}
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"list": list, "count": count})
}

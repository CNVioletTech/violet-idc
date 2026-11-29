// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/announcement.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 announcement_repo.go 文件（如果不存在）
//   2. 定义 AnnouncementRepo 接口并嵌入 AnnouncementRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 announcement_repo.go 中实现该方法，接收者为 (*AnnouncementRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type AnnouncementRepo interface {
//       AnnouncementRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*AnnouncementWithRelations, error)  // 自定义方法
//   }

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

type AnnouncementFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	Title       *string `db:"title" json:"title"`
	Version     *string `db:"version" json:"version"`
	Content     *string `db:"content" json:"content"`
	Link        *string `db:"link" json:"link"`
	Lang        *string `db:"lang" json:"lang"`
	Category    *string `db:"category" json:"category"`
	Status      *int32  `db:"status" json:"status"`
	PublishedAt *int64  `db:"published_at" json:"published_at"`
}

type AnnouncementFindListResp struct {
	List  []entity.Announcement `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// AnnouncementRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 announcement_repo.go 中的 AnnouncementRepo 接口
type AnnouncementRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Announcement
	FindList(ctx context.Context, req *AnnouncementFindListReq) *AnnouncementFindListResp
	Create(ctx context.Context, announcement *entity.Announcement) bool
	Update(ctx context.Context, announcement *entity.Announcement) bool
	Delete(ctx context.Context, id int64) bool
}

// AnnouncementRepoImpl 仓储实现
type AnnouncementRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *AnnouncementRepoImpl) FindByID(ctx context.Context, id int64) *entity.Announcement {
	sb := pgq.Select("*").From("announcements")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Announcement](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *AnnouncementRepoImpl) FindList(ctx context.Context, req *AnnouncementFindListReq) *AnnouncementFindListResp {
	sb := pgq.Select("*").From("announcements")
	countSb := pgq.Select("COUNT(*)").From("announcements")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.Version != nil && *req.Version != "" {
		sb = sb.Where(pgq.Expr("version ILIKE ?", "%"+*req.Version+"%"))
		countSb = countSb.Where(pgq.Expr("version ILIKE ?", "%"+*req.Version+"%"))
	}
	if req.Content != nil && *req.Content != "" {
		sb = sb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
		countSb = countSb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
	}
	if req.Link != nil && *req.Link != "" {
		sb = sb.Where(pgq.Expr("link ILIKE ?", "%"+*req.Link+"%"))
		countSb = countSb.Where(pgq.Expr("link ILIKE ?", "%"+*req.Link+"%"))
	}
	if req.Lang != nil && *req.Lang != "" {
		// 语言是枚举值，按等值匹配而不是模糊匹配：
		// ILIKE '%zh%' 会把 zh-TW 一并捞进 zh 的列表（甚至匹配上任何含 "zh" 的串），
		// 前端因此在简体站点上看到繁体公告。
		sb = sb.Where(pgq.Expr("lang = ?", *req.Lang))
		countSb = countSb.Where(pgq.Expr("lang = ?", *req.Lang))
	}
	if req.Category != nil && *req.Category != "" {
		sb = sb.Where(pgq.Expr("category ILIKE ?", "%"+*req.Category+"%"))
		countSb = countSb.Where(pgq.Expr("category ILIKE ?", "%"+*req.Category+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.PublishedAt != nil {
		sb = sb.Where(pgq.Expr("published_at = ?", *req.PublishedAt))
		countSb = countSb.Where(pgq.Expr("published_at = ?", *req.PublishedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AnnouncementFindListResp{List: []entity.Announcement{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AnnouncementFindListResp{List: []entity.Announcement{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	// offset 用 int64 算：page/limit 都是 int32，(page-1)*limit 在大页码下会溢出成负数，
	// 再 uint64() 就变成一个天文数字的 OFFSET（查询直接报错或恒定空结果）。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Announcement](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AnnouncementFindListResp{List: []entity.Announcement{}, Count: total}
	}
	return &AnnouncementFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *AnnouncementRepoImpl) Create(ctx context.Context, announcement *entity.Announcement) bool {
	req := announcement
	ib := pgq.Insert("announcements").Columns(
		"title", "version", "content", "link", "lang", "category", "status", "published_at",
	).Values(
		req.Title, req.Version, req.Content, req.Link, req.Lang, req.Category, req.Status, req.PublishedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Announcement])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *AnnouncementRepoImpl) Update(ctx context.Context, announcement *entity.Announcement) bool {
	req := announcement
	ub := pgq.Update("announcements")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("title", req.Title)
	ub = ub.Set("version", req.Version)
	ub = ub.Set("content", req.Content)
	ub = ub.Set("link", req.Link)
	ub = ub.Set("lang", req.Lang)
	ub = ub.Set("category", req.Category)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("published_at", req.PublishedAt)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Announcement](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *AnnouncementRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("announcements")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

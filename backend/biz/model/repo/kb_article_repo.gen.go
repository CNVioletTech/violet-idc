// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/kb_article.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 kb_article_repo.go 文件（如果不存在）
//   2. 定义 KbArticleRepo 接口并嵌入 KbArticleRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 kb_article_repo.go 中实现该方法，接收者为 (*KbArticleRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type KbArticleRepo interface {
//       KbArticleRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*KbArticleWithRelations, error)  // 自定义方法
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

type KbArticleFindListReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	Category  *string `db:"category" json:"category"`
	Title     *string `db:"title" json:"title"`
	Content   *string `db:"content" json:"content"`
	Views     *int32  `db:"views" json:"views"`
	SortOrder *int32  `db:"sort_order" json:"sort_order"`
	Status    *int32  `db:"status" json:"status"`
}

type KbArticleFindListResp struct {
	List  []entity.KbArticle `db:"list" json:"list"`
	Count int64              `db:"count" json:"count"`
}

// KbArticleRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 kb_article_repo.go 中的 KbArticleRepo 接口
type KbArticleRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.KbArticle
	FindList(ctx context.Context, req *KbArticleFindListReq) *KbArticleFindListResp
	Create(ctx context.Context, kbArticle *entity.KbArticle) bool
	Update(ctx context.Context, kbArticle *entity.KbArticle) bool
	Delete(ctx context.Context, id int64) bool
}

// KbArticleRepoImpl 仓储实现
type KbArticleRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *KbArticleRepoImpl) FindByID(ctx context.Context, id int64) *entity.KbArticle {
	sb := pgq.Select("*").From("kb_articles")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.KbArticle](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *KbArticleRepoImpl) FindList(ctx context.Context, req *KbArticleFindListReq) *KbArticleFindListResp {
	sb := pgq.Select("*").From("kb_articles")
	countSb := pgq.Select("COUNT(*)").From("kb_articles")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Category != nil && *req.Category != "" {
		// 通配符转义见 kb_article_repo.go 的 escapeKbLike（重新生成后需补回）
		kwCategory := "%" + escapeKbLike(*req.Category) + "%"
		sb = sb.Where(pgq.Expr(`category ILIKE ? ESCAPE '\'`, kwCategory))
		countSb = countSb.Where(pgq.Expr(`category ILIKE ? ESCAPE '\'`, kwCategory))
	}
	if req.Title != nil && *req.Title != "" {
		// 通配符转义见 kb_article_repo.go 的 escapeKbLike（重新生成后需补回）
		kwTitle := "%" + escapeKbLike(*req.Title) + "%"
		sb = sb.Where(pgq.Expr(`title ILIKE ? ESCAPE '\'`, kwTitle))
		countSb = countSb.Where(pgq.Expr(`title ILIKE ? ESCAPE '\'`, kwTitle))
	}
	if req.Content != nil && *req.Content != "" {
		// 通配符转义见 kb_article_repo.go 的 escapeKbLike（重新生成后需补回）
		kwContent := "%" + escapeKbLike(*req.Content) + "%"
		sb = sb.Where(pgq.Expr(`content ILIKE ? ESCAPE '\'`, kwContent))
		countSb = countSb.Where(pgq.Expr(`content ILIKE ? ESCAPE '\'`, kwContent))
	}
	if req.Views != nil {
		sb = sb.Where(pgq.Expr("views = ?", *req.Views))
		countSb = countSb.Where(pgq.Expr("views = ?", *req.Views))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &KbArticleFindListResp{List: []entity.KbArticle{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &KbArticleFindListResp{List: []entity.KbArticle{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.KbArticle](ctx, globals.DB.Pool, sb)
	if !ok {
		return &KbArticleFindListResp{List: []entity.KbArticle{}, Count: total}
	}
	return &KbArticleFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *KbArticleRepoImpl) Create(ctx context.Context, kbArticle *entity.KbArticle) bool {
	req := kbArticle
	ib := pgq.Insert("kb_articles").Columns(
		"category", "title", "content", "views", "sort_order", "status",
	).Values(
		req.Category, req.Title, req.Content, req.Views, req.SortOrder, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.KbArticle])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *KbArticleRepoImpl) Update(ctx context.Context, kbArticle *entity.KbArticle) bool {
	req := kbArticle
	ub := pgq.Update("kb_articles")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("category", req.Category)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("content", req.Content)
	ub = ub.Set("views", req.Views)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.KbArticle](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *KbArticleRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("kb_articles")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

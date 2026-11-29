// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/promotion_campaign.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 promotion_campaign_repo.go 文件（如果不存在）
//   2. 定义 PromotionCampaignRepo 接口并嵌入 PromotionCampaignRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 promotion_campaign_repo.go 中实现该方法，接收者为 (*PromotionCampaignRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type PromotionCampaignRepo interface {
//       PromotionCampaignRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*PromotionCampaignWithRelations, error)  // 自定义方法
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

type PromotionCampaignFindListReq struct {
	Page         int32   `db:"page" json:"page"`
	Limit        int32   `db:"limit" json:"limit"`
	Name         *string `db:"name" json:"name"`
	CampaignType *int32  `db:"campaign_type" json:"campaign_type"`
	Discount     *string `db:"discount" json:"discount"`
	StartsAt     *int64  `db:"starts_at" json:"starts_at"`
	EndsAt       *int64  `db:"ends_at" json:"ends_at"`
	BannerText   *string `db:"banner_text" json:"banner_text"`
	Status       *int32  `db:"status" json:"status"`
}

type PromotionCampaignFindListResp struct {
	List  []entity.PromotionCampaign `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// PromotionCampaignRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 promotion_campaign_repo.go 中的 PromotionCampaignRepo 接口
type PromotionCampaignRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.PromotionCampaign
	FindList(ctx context.Context, req *PromotionCampaignFindListReq) *PromotionCampaignFindListResp
	Create(ctx context.Context, promotionCampaign *entity.PromotionCampaign) bool
	Update(ctx context.Context, promotionCampaign *entity.PromotionCampaign) bool
	Delete(ctx context.Context, id int64) bool
}

// PromotionCampaignRepoImpl 仓储实现
type PromotionCampaignRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *PromotionCampaignRepoImpl) FindByID(ctx context.Context, id int64) *entity.PromotionCampaign {
	sb := pgq.Select("*").From("promotion_campaigns")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.PromotionCampaign](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *PromotionCampaignRepoImpl) FindList(ctx context.Context, req *PromotionCampaignFindListReq) *PromotionCampaignFindListResp {
	sb := pgq.Select("*").From("promotion_campaigns")
	countSb := pgq.Select("COUNT(*)").From("promotion_campaigns")
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.CampaignType != nil {
		sb = sb.Where(pgq.Expr("campaign_type = ?", *req.CampaignType))
		countSb = countSb.Where(pgq.Expr("campaign_type = ?", *req.CampaignType))
	}
	if req.Discount != nil && *req.Discount != "" {
		sb = sb.Where(pgq.Expr("discount::text ILIKE ?", "%"+*req.Discount+"%"))
		countSb = countSb.Where(pgq.Expr("discount::text ILIKE ?", "%"+*req.Discount+"%"))
	}
	if req.StartsAt != nil {
		sb = sb.Where(pgq.Expr("starts_at = ?", *req.StartsAt))
		countSb = countSb.Where(pgq.Expr("starts_at = ?", *req.StartsAt))
	}
	if req.EndsAt != nil {
		sb = sb.Where(pgq.Expr("ends_at = ?", *req.EndsAt))
		countSb = countSb.Where(pgq.Expr("ends_at = ?", *req.EndsAt))
	}
	if req.BannerText != nil && *req.BannerText != "" {
		sb = sb.Where(pgq.Expr("banner_text ILIKE ?", "%"+*req.BannerText+"%"))
		countSb = countSb.Where(pgq.Expr("banner_text ILIKE ?", "%"+*req.BannerText+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &PromotionCampaignFindListResp{List: []entity.PromotionCampaign{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &PromotionCampaignFindListResp{List: []entity.PromotionCampaign{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.PromotionCampaign](ctx, globals.DB.Pool, sb)
	if !ok {
		return &PromotionCampaignFindListResp{List: []entity.PromotionCampaign{}, Count: total}
	}
	return &PromotionCampaignFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *PromotionCampaignRepoImpl) Create(ctx context.Context, promotionCampaign *entity.PromotionCampaign) bool {
	req := promotionCampaign
	ib := pgq.Insert("promotion_campaigns").Columns(
		"name", "campaign_type", "discount", "product_ids", "starts_at", "ends_at", "banner_text", "status",
	).Values(
		req.Name, req.CampaignType, req.Discount, req.ProductIds, req.StartsAt, req.EndsAt, req.BannerText, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.PromotionCampaign])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *PromotionCampaignRepoImpl) Update(ctx context.Context, promotionCampaign *entity.PromotionCampaign) bool {
	req := promotionCampaign
	ub := pgq.Update("promotion_campaigns")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("name", req.Name)
	ub = ub.Set("campaign_type", req.CampaignType)
	ub = ub.Set("discount", req.Discount)
	ub = ub.Set("product_ids", req.ProductIds)
	ub = ub.Set("starts_at", req.StartsAt)
	ub = ub.Set("ends_at", req.EndsAt)
	ub = ub.Set("banner_text", req.BannerText)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.PromotionCampaign](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *PromotionCampaignRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("promotion_campaigns")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}

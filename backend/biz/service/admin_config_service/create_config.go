package admin_config_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminConfigService) CreateConfig(ctx context.Context, c *app.RequestContext, req *admin_config.CreateConfigReq) (*admin_config.CommonResp, int) {
	var resp admin_config.CommonResp

	entityData := utils.Copy[entity.Config](req)
	entityData.Key = strings.TrimSpace(req.Key)
	if entityData.Key == "" {
		return &resp, code.InvalidRequest
	}
	if rejectManagedKey(ctx, entityData.Key) {
		return &resp, code.ConfigManagedElsewhere
	}

	// 键是主键：已经有（没删的）就是重复添加；删过的那一行（软删）还占着主键，先清掉才插得进去。
	var deleted bool
	err := globals.DB.Pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM config WHERE key = $1`, entityData.Key).Scan(&deleted)
	switch {
	case err == nil && !deleted:
		return &resp, code.DBDuplicateKey
	case err == nil && deleted:
		if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM config WHERE key = $1 AND deleted_at IS NOT NULL`, entityData.Key); err != nil {
			hlog.CtxErrorf(ctx, "create Config: clear soft-deleted row failed, key=%v: %v", entityData.Key, err)
			return &resp, code.CreateFailed
		}
	}

	ok := s.configRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create Config failed, key=%v", entityData.Key)
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}

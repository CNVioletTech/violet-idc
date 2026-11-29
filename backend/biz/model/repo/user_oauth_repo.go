// Custom repository methods for UserOauth
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// UserOauthRepo is the complete repository interface including
// generated base methods and custom methods.
type UserOauthRepo interface {
	UserOauthRepoBase // Embed all auto-generated CRUD methods from user_oauth_repo.gen.go

	// FindByProviderAndUID 根据提供商和用户UID查找OAuth绑定记录
	FindByProviderAndUID(ctx context.Context, provider, providerUID string) *entity.UserOauth
	// DeleteAllByUser 删除用户的所有OAuth绑定记录
	DeleteAllByUser(ctx context.Context, userId int64) bool
}

// NewUserOauthRepo returns the default repository implementation
// provided by user_oauth_repo.gen.go.
func NewUserOauthRepo() UserOauthRepo {
	return &UserOauthRepoImpl{}
}

// Verify UserOauthRepoImpl implements UserOauthRepo.
var _ UserOauthRepo = (*UserOauthRepoImpl)(nil)

// ============ Custom Methods Implementation ============

// DeleteAllByUser 删除用户的所有OAuth绑定记录
func (r *UserOauthRepoImpl) DeleteAllByUser(ctx context.Context, userId int64) bool {
	db := pgq.Delete("user_oauth")
	db = db.Where(pgq.Expr("user_id = ?", userId))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	return ok
}

// FindByProviderAndUID 根据提供商和用户UID查找OAuth绑定记录
func (r *UserOauthRepoImpl) FindByProviderAndUID(ctx context.Context, provider, providerUID string) *entity.UserOauth {
	sb := pgq.Select("*").From("user_oauth")
	sb = sb.Where(pgq.Expr("provider = ?", provider))
	sb = sb.Where(pgq.Expr("provider_uid = ?", providerUID))
	result, ok := postgres.Get[entity.UserOauth](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

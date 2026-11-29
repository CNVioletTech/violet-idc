// Custom repository methods for Migrations
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

// MigrationsRepo is the complete repository interface including
// generated base methods and custom methods.
type MigrationsRepo interface {
	MigrationsRepoBase // Embed all auto-generated CRUD methods from migrations_repo.gen.go

	// Add your custom methods below:
	// Example: FindWithRelations(ctx context.Context, id int64) (*MigrationsWithRelations, error)
}

// NewMigrationsRepo returns the default repository implementation
// provided by migrations_repo.gen.go.
func NewMigrationsRepo() MigrationsRepo {
	return &MigrationsRepoImpl{}
}

// Verify MigrationsRepoImpl implements MigrationsRepo.
var _ MigrationsRepo = (*MigrationsRepoImpl)(nil)

// ============ Custom Methods Implementation ============

// Add your custom method implementations here.
// Example:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type MigrationsWithRelations struct {
//     Migrations entity.Migrations
//     Relations []Related
// }
//
// func (r *MigrationsRepoImpl) FindWithRelations(ctx context.Context, id int64) (*MigrationsWithRelations, error) {
//     // Your custom implementation
//     return nil, nil
// }

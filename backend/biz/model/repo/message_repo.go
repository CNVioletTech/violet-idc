// Custom repository methods for Message
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

// MessageRepo is the complete repository interface including
// generated base methods and custom methods.
type MessageRepo interface {
	MessageRepoBase // Embed all auto-generated CRUD methods from message_repo.gen.go

	// Add your custom methods below:
	// Example: FindWithRelations(ctx context.Context, id int64) (*MessageWithRelations, error)
}

// NewMessageRepo returns the default repository implementation
// provided by message_repo.gen.go.
func NewMessageRepo() MessageRepo {
	return &MessageRepoImpl{}
}

// Verify MessageRepoImpl implements MessageRepo.
var _ MessageRepo = (*MessageRepoImpl)(nil)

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
// type MessageWithRelations struct {
//     Message entity.Message
//     Relations []Related
// }
//
// func (r *MessageRepoImpl) FindWithRelations(ctx context.Context, id int64) (*MessageWithRelations, error) {
//     // Your custom implementation
//     return nil, nil
// }

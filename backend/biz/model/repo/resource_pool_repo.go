// ResourcePool 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// ResourcePoolRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ResourcePoolRepo interface {
	ResourcePoolRepoBase // 嵌入 resource_pool_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*ResourcePoolWithRelations, error)
}

// NewResourcePoolRepo 返回默认的仓储实现
// 实现来自 resource_pool_repo.gen.go
func NewResourcePoolRepo() ResourcePoolRepo {
	return &ResourcePoolRepoImpl{}
}

// 验证 ResourcePoolRepoImpl 实现了 ResourcePoolRepo 接口
var _ ResourcePoolRepo = (*ResourcePoolRepoImpl)(nil)

// ============ 自定义方法实现 ============

// 在此处添加自定义方法的实现
// 示例:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type ResourcePoolWithRelations struct {
//     ResourcePool entity.ResourcePool
//     Relations []Related
// }
//
// func (r *ResourcePoolRepoImpl) FindWithRelations(ctx context.Context, id int64) (*ResourcePoolWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

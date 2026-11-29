// ServiceInstanceConfig 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// ServiceInstanceConfigRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ServiceInstanceConfigRepo interface {
	ServiceInstanceConfigRepoBase // 嵌入 service_instance_config_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*ServiceInstanceConfigWithRelations, error)
}

// NewServiceInstanceConfigRepo 返回默认的仓储实现
// 实现来自 service_instance_config_repo.gen.go
func NewServiceInstanceConfigRepo() ServiceInstanceConfigRepo {
	return &ServiceInstanceConfigRepoImpl{}
}

// 验证 ServiceInstanceConfigRepoImpl 实现了 ServiceInstanceConfigRepo 接口
var _ ServiceInstanceConfigRepo = (*ServiceInstanceConfigRepoImpl)(nil)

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
// type ServiceInstanceConfigWithRelations struct {
//     ServiceInstanceConfig entity.ServiceInstanceConfig
//     Relations []Related
// }
//
// func (r *ServiceInstanceConfigRepoImpl) FindWithRelations(ctx context.Context, id int64) (*ServiceInstanceConfigWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

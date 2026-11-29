// ResourceDomain 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// ResourceDomainRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ResourceDomainRepo interface {
	ResourceDomainRepoBase // 嵌入 resource_domain_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*ResourceDomainWithRelations, error)
}

// NewResourceDomainRepo 返回默认的仓储实现
// 实现来自 resource_domain_repo.gen.go
func NewResourceDomainRepo() ResourceDomainRepo {
	return &ResourceDomainRepoImpl{}
}

// 验证 ResourceDomainRepoImpl 实现了 ResourceDomainRepo 接口
var _ ResourceDomainRepo = (*ResourceDomainRepoImpl)(nil)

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
// type ResourceDomainWithRelations struct {
//     ResourceDomain entity.ResourceDomain
//     Relations []Related
// }
//
// func (r *ResourceDomainRepoImpl) FindWithRelations(ctx context.Context, id int64) (*ResourceDomainWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

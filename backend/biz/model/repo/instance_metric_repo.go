// InstanceMetric 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// InstanceMetricRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type InstanceMetricRepo interface {
	InstanceMetricRepoBase // 嵌入 instance_metric_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*InstanceMetricWithRelations, error)
}

// NewInstanceMetricRepo 返回默认的仓储实现
// 实现来自 instance_metric_repo.gen.go
func NewInstanceMetricRepo() InstanceMetricRepo {
	return &InstanceMetricRepoImpl{}
}

// 验证 InstanceMetricRepoImpl 实现了 InstanceMetricRepo 接口
var _ InstanceMetricRepo = (*InstanceMetricRepoImpl)(nil)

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
// type InstanceMetricWithRelations struct {
//     InstanceMetric entity.InstanceMetric
//     Relations []Related
// }
//
// func (r *InstanceMetricRepoImpl) FindWithRelations(ctx context.Context, id int64) (*InstanceMetricWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

// StatusIncident 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// StatusIncidentRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type StatusIncidentRepo interface {
	StatusIncidentRepoBase // 嵌入 status_incident_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*StatusIncidentWithRelations, error)
}

// NewStatusIncidentRepo 返回默认的仓储实现
// 实现来自 status_incident_repo.gen.go
func NewStatusIncidentRepo() StatusIncidentRepo {
	return &StatusIncidentRepoImpl{}
}

// 验证 StatusIncidentRepoImpl 实现了 StatusIncidentRepo 接口
var _ StatusIncidentRepo = (*StatusIncidentRepoImpl)(nil)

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
// type StatusIncidentWithRelations struct {
//     StatusIncident entity.StatusIncident
//     Relations []Related
// }
//
// func (r *StatusIncidentRepoImpl) FindWithRelations(ctx context.Context, id int64) (*StatusIncidentWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

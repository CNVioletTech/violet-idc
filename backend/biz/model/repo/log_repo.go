// Log 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// LogRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type LogRepo interface {
	LogRepoBase // 嵌入 log_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*LogWithRelations, error)
}

// NewLogRepo 返回默认的仓储实现
// 实现来自 log_repo.gen.go
func NewLogRepo() LogRepo {
	return &LogRepoImpl{}
}

// 验证 LogRepoImpl 实现了 LogRepo 接口
var _ LogRepo = (*LogRepoImpl)(nil)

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
// type LogWithRelations struct {
//     Log entity.Log
//     Relations []Related
// }
//
// func (r *LogRepoImpl) FindWithRelations(ctx context.Context, id int64) (*LogWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

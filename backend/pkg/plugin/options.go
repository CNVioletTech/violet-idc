package plugin

import "context"

// OptionSource 是插件的可选能力：为其 Remote 动态字段提供选项来源。
//
// field 为字段 key（如 region/node/os）；params 为前端已选的上游依赖值
// （对应 ConfigField.DependsOn 声明的字段）。返回给后台下拉框渲染。
type OptionSource interface {
	Options(ctx context.Context, field string, params map[string]string) ([]Option, error)
}

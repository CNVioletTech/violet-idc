// 夹具用的 utils 桩：只要签名和真实的 biz/utils 一致即可，
// 检查器认的是函数所属包路径 + 泛型实参，不看函数体
package utils

func ArrCopy[T any, S any](src []S) []T { return make([]T, len(src)) }

func ArrCopyPtr[T any, S any](src []S) []*T { return make([]*T, len(src)) }

func Copy[T any, S any](src *S) *T { var dst T; return &dst }

func CopyInto[T any, S any](dst *T, src *S) {}

// Touch 写入方向夹具用：一个非拷贝的跨包函数，模拟「整个 req 被传进黑盒」
func Touch[T any](x *T) {}

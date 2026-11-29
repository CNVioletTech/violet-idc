// 测试夹具：模拟 hz 生成的 HTTP 请求结构体。
// 位于 testdata 下，不参与编译。
package demo

type ListDemoReq struct {
	Page    int32
	Limit   int32
	Name    *string
	Keyword *string // 仓储不支持 —— 应被检出
	Status  *int32
}

type ManualListDemoReq struct {
	Page       int32
	Limit      int32
	Status     *int32
	DemoType   *int32  // 仓储有同名字段，但手工构造时漏了 —— 应被检出
	RenamedOne *string `copy:"Alias"` // copy 标签改名后仓储有 Alias 字段 —— 不该被检出
}

type OkListDemoReq struct {
	Page   int32
	Limit  int32
	Name   *string
	UserId *int64 // 名字对不上，但函数里显式补了 —— 不该被检出
}

type SplitListDemoReq struct {
	Page    int32
	Limit   int32
	Status  *int32
	Name    *string
	Ignored *string // 主函数和辅助函数里都没人读 —— 应被检出
}

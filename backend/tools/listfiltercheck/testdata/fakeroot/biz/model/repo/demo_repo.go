// 测试夹具：模拟 protoc-gen-repo 生成的仓储请求结构体。
// 位于 testdata 下，不参与编译。
package repo

type DemoFindListReq struct {
	Page   int32
	Limit  int32
	Name   *string
	Status *int32
}

type ManualDemoFindListReq struct {
	Page     int32
	Limit    int32
	Status   *int32
	DemoType *int32
	Alias    *string
}

type OkDemoFindListReq struct {
	Page    int32
	Limit   int32
	Name    *string
	OwnerId *int64
}

type SplitDemoFindListReq struct {
	Page   int32
	Limit  int32
	Status *int32
	Name   *string
}

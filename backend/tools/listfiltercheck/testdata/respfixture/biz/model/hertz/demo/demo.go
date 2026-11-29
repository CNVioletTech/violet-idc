package demo

type DemoInfo struct {
	state    int //nolint:unused // 模拟 hz 生成的未导出字段，不参与拷贝
	Id       int64
	DemoType int32  // entity 里叫 Type，配不上 -> 恒为零值
	Name     string // 配得上
	Extra    string // entity 里压根没有 -> 恒为零值
	Remark   string // entity 的 Note 打了 copy:"Remark"，配得上
	Internal string `copy:"-"` // 显式排除，不该报
}

type ListDemoResp struct {
	List  []*DemoInfo
	Count int64
}

type ListDemoReq struct {
	Page  int32
	Limit int32
}

package entity

type Demo struct {
	Id   int64
	Type string // 与 DemoInfo.DemoType 名字对不上
	Name string
	Note string `copy:"Remark"` // 标签改名后能配上 DemoInfo.Remark
}

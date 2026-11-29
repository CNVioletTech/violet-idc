package demo

// SaveWriteReq 写入方向夹具用的写请求 DTO。
//
//	Id / Name / Extra 在 entity.WriteTarget 里有同名列 -> 拷得过去，安全
//	Bio           entity 没有列，但 service 会显式 req.Bio / req.GetBio() -> 安全
//	Nickname      entity 没有列、也没人显式读 -> 填了会被静默丢弃，应报
type SaveWriteReq struct {
	Id       int64
	Name     string
	Nickname string
	Bio      string
	Extra    string
}

// GetBio 模拟 protobuf 生成的取值方法，验证 req.GetBio() 也算显式读取
func (x *SaveWriteReq) GetBio() string {
	if x == nil {
		return ""
	}
	return x.Bio
}

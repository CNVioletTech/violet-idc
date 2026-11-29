package entity

// WriteTarget 写入方向夹具用的实体：只有 Id / Name / Extra 三列，
// 用来验证「DTO 有列没有的字段」会被查出来。Extra 模拟 jsonb sink。
type WriteTarget struct {
	Id    int64
	Name  string
	Extra string // 模拟 extra jsonb 列：DTO 的 Extra 同名拷进来
}

package copy

import (
	"reflect"
	"sync/atomic"
)

// DropReporter 报告一对 (dst, src) 类型之间会被静默丢弃的源字段。
// dropped 里是 src 有、dst 没有同名字段（或类型不可赋值且开了 Skip）的字段名。
type DropReporter func(dst, src reflect.Type, dropped []string)

var dropReporter atomic.Pointer[DropReporter]

// SetDropReporter 打开"源字段未被消费"诊断。默认关闭。
//
// 为什么默认关闭、以及为什么这样实现：
//   - 拷贝器按 (dst, src) 类型对缓存，字段匹配只在首次构建时算一次，
//     所以诊断挂在构建阶段是零热路径开销的；如果放到每次 Copy 里用反射 diff，
//     全仓 58 个调用点都要付出代价，那是不可接受的。
//   - 代价是它只在类型对"第一次被用到"时报一次，且只有跑到的代码路径才会报。
//     它是 dev 环境的补充信号，不是完备检查；完备的静态检查见 tools/listfiltercheck。
//
// 约束：回调在 Copiers 的写锁内被调用，回调里不要再调用 copy.Copy / utils.Copy，
// 否则会死锁。建议只做日志。应当在服务开始处理请求前设置一次。
func SetDropReporter(fn DropReporter) {
	if fn == nil {
		dropReporter.Store(nil)
		return
	}
	dropReporter.Store(&fn)
}

func reportDropped(dst, src reflect.Type, dropped []string) {
	fn := dropReporter.Load()
	if fn == nil || len(dropped) == 0 {
		return
	}
	(*fn)(dst, src, dropped)
}

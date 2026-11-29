package copy

import (
	"reflect"
	"unsafe"
)

func memCopy(dst, src unsafe.Pointer, size int) {
	srcSlice := unsafe.Slice((*byte)(src), size)
	dstSlice := unsafe.Slice((*byte)(dst), size)

	copy(dstSlice, srcSlice)
}

// 这里曾经有 alloc(size int)：用 make([]int64,…) 按字节数分配内存。它分配出的 span 被
// 标记为 noscan，GC 不扫描其中内容——一旦把含 string/slice/指针的结构体拷进去，那些堆
// 指针对 GC 不可见，源对象失活后可能被提前回收，再读就是悬挂指针（use-after-free）。
// 嵌套 *struct / []struct 的拷贝恰好会走到那条路径。
//
// 现已全部改为按真实类型分配（allocTyped / reflect.MakeSlice），GC 能拿到正确的指针位图。
// 连同只为它服务的 _makeSliceAt / makeSliceAtNew（直接改写 SliceHeader.Data，unsafe 反模式）
// 与未使用的 _memCopy 一并删除，避免有人再捡起来用。

// allocTyped 按 reflect.Type 分配一个零值对象，返回其地址。
//
// reflect.New 分配出的对象带有该类型正确的**指针位图**，GC 会按位图扫描其中的
// string/slice/指针字段，因此把含指针的结构体写进去是安全的。
// 这是嵌套 *struct 拷贝必须走的分配路径。
func allocTyped(t reflect.Type) unsafe.Pointer {
	if t == nil || t.Size() == 0 {
		return nil
	}
	return reflect.New(t).UnsafePointer()
}

type slice struct {
	data unsafe.Pointer
	size uintptr

	Len int
}

func _sliceAt(ptr unsafe.Pointer, size uintptr) slice {
	s := (*reflect.SliceHeader)(ptr)
	return slice{data: unsafe.Pointer(s.Data), size: size, Len: s.Len}
}

func (s slice) Index(i int) unsafe.Pointer {
	return unsafe.Pointer(uintptr(s.data) + s.size*uintptr(i))
}

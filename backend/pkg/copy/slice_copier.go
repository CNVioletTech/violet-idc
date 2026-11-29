package copy

import (
	"fmt"
	"reflect"
	"unsafe"
)

type SliceCopier struct {
	BaseCopier

	copier  func(dst, src unsafe.Pointer)
	dstSize uintptr // Size of the destination element
	srcSize uintptr // Size of the source element
	// dstSlice 目标切片类型，用于按类型分配底层数组（保留指针位图，见 allocTyped）
	dstSlice reflect.Type
}

func NewSliceCopier(c *Copiers) *SliceCopier {
	copier := &SliceCopier{BaseCopier: NewBaseCopier(c)}
	return copier
}

func (c *SliceCopier) init(dst, src reflect.Type) {
	c.BaseCopier.init(dst, src)

	c.copier = c.getCopierFunc(dst.Elem(), src.Elem(), 0, 0)
	if c.copier == nil && !c.options.Skip {
		panic(fmt.Errorf(`slice element of type «%s» is not assignable to slice element of type «%s»`, src.String(), dst.String()))
	}
	c.dstSize = dst.Elem().Size()
	c.srcSize = src.Elem().Size()
	c.dstSlice = dst
}

// Copy copies the contents of src into dst. Dst and src each must be a pointer to struct.
func (c *SliceCopier) Copy(dst, src interface{}) {
	dstType, dstPtr := DataOf(dst)
	srcType, srcPtr := DataOf(src)

	if c.src.Check(srcType) {
		panic("source expected type " + c.src.Name + ", but has " + reflect.TypeOf(src).String())
	}
	if c.dst.Check(dstType) {
		panic("destination expected type " + c.dst.Name + ", but has " + reflect.TypeOf(dst).String())
	}

	c.copy(dstPtr, srcPtr)
}

func (c *SliceCopier) copy(dst, src unsafe.Pointer) {
	if c.copier == nil {
		return
	}
	srcSlice := _sliceAt(src, c.srcSize)

	// 目标切片经 reflect 按真实类型扩容：底层数组带正确的 GC 指针位图。
	// 旧实现直接改写 SliceHeader.Data 并指向 alloc() 的 noscan 内存，元素含
	// string/slice/指针时那些堆指针对 GC 不可见，可能被提前回收（use-after-free）。
	dstVal := reflect.NewAt(c.dstSlice, dst).Elem()
	if dstVal.Cap() < srcSlice.Len || dstVal.Cap() > srcSlice.Len*2 {
		dstVal.Set(reflect.MakeSlice(c.dstSlice, srcSlice.Len, srcSlice.Len))
	} else {
		dstVal.SetLen(srcSlice.Len)
	}
	if srcSlice.Len == 0 {
		return
	}

	dstSlice := slice{data: dstVal.UnsafePointer(), size: c.dstSize, Len: srcSlice.Len}
	for i := 0; i < srcSlice.Len; i++ {
		c.copier(dstSlice.Index(i), srcSlice.Index(i))
	}
}

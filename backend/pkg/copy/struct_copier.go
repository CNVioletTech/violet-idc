// Package copy provides a copy library to make copying of structs to/from others structs a bit easier.
package copy

import (
	"fmt"
	"reflect"
	"unsafe"

	"Printf/backend_template/pkg/copy/funcs"
	"Printf/backend_template/pkg/copy/internal/cache"
)

type copierFunc = func(dst, src unsafe.Pointer)

// StructCopier fills a destination from source.
type StructCopier struct {
	BaseCopier

	copiers []copierFunc
}

func NewStructCopier(c *Copiers) *StructCopier {
	copier := &StructCopier{BaseCopier: NewBaseCopier(c)}
	return copier
}

func (c *StructCopier) init(dst, src reflect.Type) {
	c.BaseCopier.init(dst, src)

	srcStruct := c.cache.GetByType(src)
	dstStruct := c.cache.GetByType(dst)

	// dropped 只在这里（每个类型对一次）计算，Copy 热路径不受影响
	var dropped []string
	for i := 0; i < srcStruct.NumField(); i++ {
		srcField := srcStruct.Field(i)
		if dstField, ok := dstStruct.FieldByName(srcField.Name); ok {
			if f := c.fieldCopier(dstField, srcField); f != nil {
				c.copiers = append(c.copiers, f)
				continue
			}
		}
		dropped = append(dropped, srcField.Name)
	}
	reportDropped(dst, src, dropped)
}

// Copy copies the contents of src into dst. Dst and src each must be a pointer to struct.
func (c *StructCopier) Copy(dst, src interface{}) {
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

func (c *StructCopier) copy(dst, src unsafe.Pointer) {
	for _, f := range c.copiers {
		f(dst, src)
	}
}

func (c *StructCopier) fieldCopier(dst, src cache.Field) copierFunc {
	// TODO: Unify with the slice copier, may be do it inside Copiers.get
	dstOffset := dst.Offset
	srcOffset := src.Offset

	var isZero func(ptr unsafe.Pointer) bool
	if c.options.Zero {
		switch src.Type.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			isZero = func(ptr unsafe.Pointer) bool { return *(*int64)(ptr) == 0 }
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			isZero = func(ptr unsafe.Pointer) bool { return *(*uint64)(ptr) == 0 }
		case reflect.Float32, reflect.Float64:
			isZero = func(ptr unsafe.Pointer) bool { return *(*float64)(ptr) == 0 }
		case reflect.Bool:
			isZero = func(ptr unsafe.Pointer) bool { return !*(*bool)(ptr) }
		case reflect.String:
			isZero = func(ptr unsafe.Pointer) bool { return *(*string)(ptr) == "" }
		case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func, reflect.Interface:
			isZero = func(ptr unsafe.Pointer) bool { return *(*unsafe.Pointer)(ptr) == nil }
		default:
			t := src.Type
			isZero = func(ptr unsafe.Pointer) bool {
				return reflect.NewAt(t, ptr).Elem().IsZero()
			}
		}
	}

	f := funcs.Get(dst.Type, src.Type)
	if f != nil {
		if c.options.Zero {
			return func(dstPtr, srcPtr unsafe.Pointer) {
				srcFPtr := unsafe.Pointer(uintptr(srcPtr) + srcOffset)
				if !isZero(srcFPtr) {
					f(unsafe.Pointer(uintptr(dstPtr)+dstOffset), srcFPtr)
				}
			}
		}
		return func(dstPtr, srcPtr unsafe.Pointer) {
			f(unsafe.Pointer(uintptr(dstPtr)+dstOffset), unsafe.Pointer(uintptr(srcPtr)+srcOffset))
		}
	}

	// same type -> same type
	if src.Type == dst.Type {
		size := int(src.Type.Size())

		if c.options.Zero {
			return func(dstPtr, srcPtr unsafe.Pointer) {
				srcFPtr := unsafe.Pointer(uintptr(srcPtr) + src.Offset)
				if !isZero(srcFPtr) {
					memCopy(unsafe.Pointer(uintptr(dstPtr)+dst.Offset), srcFPtr, size)
				}
			}
		}

		return func(dstPtr, srcPtr unsafe.Pointer) {
			memCopy(unsafe.Pointer(uintptr(dstPtr)+dst.Offset), unsafe.Pointer(uintptr(srcPtr)+src.Offset), size)
		}
	}

	copier, err := c.get(dst.Type, src.Type)
	if err == nil {
		return func(dstPtr, srcPtr unsafe.Pointer) {
			copier.copy(unsafe.Pointer(uintptr(dstPtr)+dst.Offset), unsafe.Pointer(uintptr(srcPtr)+src.Offset))
		}
	}

	if !c.options.Skip {
		panic(fmt.Errorf(`field «%s» of type «%s» is not assignable to field «%s» of type «%s»`, src.Name, src.Type.String(), dst.Name, dst.Type.String()))
	}

	return nil
}

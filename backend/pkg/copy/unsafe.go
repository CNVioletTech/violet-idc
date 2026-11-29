//go:build !safe

package copy

import "unsafe"

type Type = unsafe.Pointer

func DataOf(data any) (Type, unsafe.Pointer) {
	if data == nil {
		return nil, nil
	}
	i := *(*iFace)(unsafe.Pointer(&data))
	return i.Type, i.Data
}

func TypeOf(i any) (typ Type) {
	if i == nil {
		return nil
	}
	return (*iFace)(unsafe.Pointer(&i)).Type
}

type iFace struct {
	Type, Data unsafe.Pointer
}

func PtrOf(i any) unsafe.Pointer {
	if i == nil {
		return nil
	}
	return (*iFace)(unsafe.Pointer(&i)).Data
}

package utils

import "Printf/backend_template/pkg/copy"

// ArrCopy copies a slice of src items into a slice of dst items.
func ArrCopy[T any, S any](src []S) []T {
	data := make([]T, len(src))
	for i := range src {
		item := Copy[T, S](&src[i])
		if item != nil {
			data[i] = *item
		}
	}
	return data
}

// ArrCopyPtr copies a slice of src items into a slice of *dst items.
func ArrCopyPtr[T any, S any](src []S) []*T {
	data := make([]*T, len(src))
	for i := range src {
		data[i] = Copy[T, S](&src[i])
	}
	return data
}

// Copy copies a single src item into a new dst instance.
func Copy[T any, S any](src *S) *T {
	if src == nil {
		return nil
	}
	var dst T
	copy.Copy(&dst, src)
	return &dst
}

var skipZeroCopier = copy.New(copy.Tag("copy"), copy.Zero())

// CopyInto copies src into dst in place, skipping zero values in src.
// This is used for partial updates.
func CopyInto[T any, S any](dst *T, src *S) {
	if dst == nil || src == nil {
		return
	}
	skipZeroCopier.Copy(dst, src)
}

func Ptr[T any](value T) *T {
	return &value
}

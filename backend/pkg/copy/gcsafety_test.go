package copy

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// 本文件守护一个真实存在过的内存安全缺陷：深拷贝为嵌套 *struct / []struct 分配目标内存时，
// 旧实现用 make([]int64,…) 按字节数分配（noscan span），GC 不扫描其中内容。把含指针的
// 结构体拷进去后，那些堆指针对 GC 不可见，源对象失活即可能被提前回收 → use-after-free。
//
// 判据用 runtime.SetFinalizer：finalizer 触发 == GC 认为对象已不可达。这比"读出乱码"
// 可靠得多（内存未必立刻被复用），实测在旧实现下稳定失败、修复后稳定通过。
//
// ⚠️ 关键前提：src 与 dst 必须是**不同类型**。同类型拷贝走 memCopy 浅拷贝，
// 根本不分配嵌套内存，用同类型写这些测试会全部假通过。

type gcPayload struct{ buf [64]byte }

// —— 嵌套指针路径（PValueToPValueCopier / ValueToPValueCopier）——

type gcSrcInner struct {
	P    *gcPayload
	Name string
}
type gcDstInner struct {
	P    *gcPayload
	Name string
}
type gcSrcOuter struct {
	ID    int64
	Inner *gcSrcInner
}
type gcDstOuter struct {
	ID    int64
	Inner *gcDstInner
}

func waitGC() {
	for i := 0; i < 5; i++ {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
}

func TestNestedPointerVisibleToGC(t *testing.T) {
	var finalized atomic.Bool
	var dst gcDstOuter
	name := fmt.Sprintf("证件号-%d", 440308199901011234)
	func() {
		p := &gcPayload{}
		runtime.SetFinalizer(p, func(*gcPayload) { finalized.Store(true) })
		src := gcSrcOuter{ID: 42, Inner: &gcSrcInner{P: p, Name: name}}
		Copy(&dst, &src)
	}() // 源在此失活，被指对象只剩 dst 一条引用路径

	if dst.Inner == nil || dst.Inner.P == nil {
		t.Fatal("深拷贝未发生（src/dst 类型相同会走浅拷贝），测试无效")
	}
	waitGC()

	if finalized.Load() {
		t.Fatal("payload 被 GC 回收：嵌套指针目标内存对 GC 不可见(noscan)，use-after-free 风险")
	}
	if dst.ID != 42 || dst.Inner.Name != name {
		t.Fatalf("GC 后内容损坏: ID=%d Name=%q", dst.ID, dst.Inner.Name)
	}
	runtime.KeepAlive(&dst)
}

// —— 嵌套结构体切片路径（SliceCopier 底层数组分配）——

type gcSrcItem struct {
	P    *gcPayload
	Name string
}
type gcDstItem struct {
	P    *gcPayload
	Name string
}
type gcSrcHolder struct{ Items []gcSrcItem }
type gcDstHolder struct{ Items []gcDstItem }

func TestNestedSliceElementsVisibleToGC(t *testing.T) {
	const n = 32
	var finalizedCount atomic.Int32
	var dst gcDstHolder
	func() {
		src := gcSrcHolder{Items: make([]gcSrcItem, 0, n)}
		for i := 0; i < n; i++ {
			p := &gcPayload{}
			runtime.SetFinalizer(p, func(*gcPayload) { finalizedCount.Add(1) })
			src.Items = append(src.Items, gcSrcItem{P: p, Name: fmt.Sprintf("item-%d", i)})
		}
		Copy(&dst, &src)
	}() // 源在此失活

	if len(dst.Items) != n || dst.Items[0].P == nil {
		t.Fatalf("深拷贝未发生或长度错误: len=%d", len(dst.Items))
	}
	waitGC()

	if c := finalizedCount.Load(); c > 0 {
		t.Fatalf("%d/%d 个 payload 被 GC 回收：切片底层数组对 GC 不可见(noscan)，use-after-free 风险", c, n)
	}
	for i := 0; i < n; i++ {
		if want := fmt.Sprintf("item-%d", i); dst.Items[i].Name != want {
			t.Fatalf("GC 后第 %d 项损坏: got=%q want=%q", i, dst.Items[i].Name, want)
		}
	}
	runtime.KeepAlive(&dst)
}

// TestSliceCopyReuseAndShrink 覆盖切片复用/缩容/清空路径，
// 确保改为按类型分配后原有的容量复用语义没有被破坏。
func TestSliceCopyReuseAndShrink(t *testing.T) {
	var dst gcDstHolder

	src := gcSrcHolder{Items: []gcSrcItem{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	Copy(&dst, &src)
	if len(dst.Items) != 3 || dst.Items[2].Name != "c" {
		t.Fatalf("首次拷贝失败: %#v", dst.Items)
	}

	// 缩短：复用底层数组
	src2 := gcSrcHolder{Items: []gcSrcItem{{Name: "x"}, {Name: "y"}}}
	Copy(&dst, &src2)
	if len(dst.Items) != 2 || dst.Items[0].Name != "x" || dst.Items[1].Name != "y" {
		t.Fatalf("缩容拷贝失败: %#v", dst.Items)
	}

	// 扩大：需要重新分配
	src3 := gcSrcHolder{Items: make([]gcSrcItem, 16)}
	for i := range src3.Items {
		src3.Items[i].Name = fmt.Sprintf("n%d", i)
	}
	Copy(&dst, &src3)
	if len(dst.Items) != 16 || dst.Items[15].Name != "n15" {
		t.Fatalf("扩容拷贝失败: len=%d", len(dst.Items))
	}

	// 空切片
	Copy(&dst, &gcSrcHolder{Items: nil})
	if len(dst.Items) != 0 {
		t.Fatalf("空切片拷贝失败: %#v", dst.Items)
	}
}

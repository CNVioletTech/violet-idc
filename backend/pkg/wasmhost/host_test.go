package wasmhost

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// 一次调用的开销：编译缓存后每次新建实例。给"要不要实例池"一个数字。
func TestCallLatency(t *testing.T) {
	out := filepath.Join(t.TempDir(), "fakepay.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "../../docs/examples/wasm-plugin-go")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("skip: build example failed: %v %s", err, b)
	}
	wasm, _ := os.ReadFile(out)
	ctx := context.Background()
	rt := New(ctx)
	defer rt.Close(ctx)
	t0 := time.Now()
	mod, err := rt.Compile(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("compile %d bytes: %s", len(wasm), time.Since(t0))
	env := &Env{Plugin: "t", KV: NewMemKV()}
	if _, err := mod.Call(ctx, env, "manifest", nil); err != nil {
		t.Fatal(err)
	}
	const n = 20
	t1 := time.Now()
	for i := 0; i < n; i++ {
		if _, err := mod.Call(ctx, env, "manifest", nil); err != nil {
			t.Fatal(err)
		}
	}
	per := time.Since(t1) / n
	t.Logf("per call (new instance each time): %s", per)
	if per > 500*time.Millisecond {
		t.Errorf("单次调用 %s 过慢", per)
	}
}

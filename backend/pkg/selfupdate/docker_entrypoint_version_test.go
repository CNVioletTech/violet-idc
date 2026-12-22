package selfupdate

// 容器入口脚本读不出版本号时按 0.0.0.0 处理，不能把容器启动直接打断（2.6.3.1 upgrade-05）。
//
// deploy/docker/docker-entrypoint.sh 和 fix-entrypoint.sh 内嵌的副本都是 set -eu，version_of 里
// v=$(… | grep -E …) 在 grep 一行都没匹配上时（程序坏了、--version 打出来的不是版本号）返回 1：set -e 下
// version_of 当场退出，走不到下一行兜底的 0.0.0.0，外面的 img=$(version_of …) 也跟着失败，整个入口脚本退出，
// 容器起不来（compose 一直重启）。现在 v=$(…) 后面加 || true。
// 这里把两份 version_of 原样抠出来，放进 set -eu 的 sh 里跑。

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// versionOfFunc 从脚本里抠出 version_of() { … } 整个函数（到第一行只有 "}" 的为止）。
func versionOfFunc(t *testing.T, script, what string) string {
	t.Helper()
	lines := strings.Split(script, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "version_of() {" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "}" {
				return strings.Join(lines[i:j+1], "\n") + "\n"
			}
		}
	}
	t.Fatalf("%s 里找不到 version_of 函数", what)
	return ""
}

func TestEntrypointVersionOfFallsBackUnderSetE(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("没有 sh")
	}
	dir := t.TempDir()
	fake := func(name, out string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho '"+out+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := []struct{ bin, want string }{
		{fake("four", "smart 2.6.3.1 (abc123)"), "2.6.3.1"},
		{fake("three", "smart 2.3.9 社区版 (abc123)"), "2.3.9.0"},
		{fake("garbage", "segmentation fault"), "0.0.0.0"},
		{filepath.Join(dir, "missing"), "0.0.0.0"},
	}
	fix := repoFile(t, "deploy/docker/fix-entrypoint.sh")
	for _, src := range []struct{ what, script string }{
		{"docker-entrypoint.sh", repoFile(t, "deploy/docker/docker-entrypoint.sh")},
		{"fix-entrypoint.sh 内嵌的入口脚本", between(t, fix, `cat > "$WORK/docker-entrypoint.sh" <<'SMART_ENTRYPOINT'`, "SMART_ENTRYPOINT", "fix-entrypoint.sh 内嵌的入口脚本")},
	} {
		fn := versionOfFunc(t, src.script, src.what)
		for _, c := range cases {
			// 和入口脚本一样：set -eu，再在外层 img=$(version_of …)
			prog := "set -eu\n" + fn + `img=$(version_of "$1")` + "\n" + `echo "img=$img"` + "\n"
			out, err := exec.Command(sh, "-c", prog, "sh", c.bin).CombinedOutput()
			got := strings.TrimSpace(string(out))
			if err != nil || got != "img="+c.want {
				t.Errorf("%s：version_of %s 应得到 %s、脚本接着往下走，实际 %q（%v）", src.what, filepath.Base(c.bin), c.want, got, err)
			}
		}
	}
}

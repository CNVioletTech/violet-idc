package selfupdate

// 后台「回滚到上一版本」在 Docker 部署里要真的留得住（2.6.3.4 rel-01 / upgrade-06）。
//
// 容器入口脚本每次启动都比较「镜像里的程序」和「卷里的程序」，用新的那个。后台回滚把卷里的换成旧版以后，
// 镜像比它新的站（最近一次升级是用安装包做的）一重启就被镜像盖回新版。现在回滚时在卷里放一个标记
// （keepRollbackMark，内容是当时镜像里那份程序的 sha256），入口脚本看到标记、镜像又没换过，就继续用卷里的；
// 镜像换过了（装了新的安装包），标记作废，照常比较。
//
// 这里跑的是仓库里真的入口脚本（两份：docker-entrypoint.sh 和 fix-entrypoint.sh 内嵌的），只有程序是假的。

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// dockerBox 模拟一个后端容器：镜像里的程序、卷、入口脚本。
type dockerBox struct {
	t             *testing.T
	image, binDir string
	entry         string
}

func fakeServer(t *testing.T, path, version string) {
	t.Helper()
	body := "#!/bin/sh\n[ \"${1:-}\" = --version ] && { echo 'smart " + version + " (abc123)'; exit 0; }\necho 'RUNNING " + version + "'\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func newDockerBox(t *testing.T, script string) *dockerBox {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("没有 sh")
	}
	dir := t.TempDir()
	b := &dockerBox{t: t, image: filepath.Join(dir, "app", "server"), binDir: filepath.Join(dir, "bin"), entry: filepath.Join(dir, "app", "docker-entrypoint.sh")}
	for _, d := range []string{filepath.Dir(b.image), b.binDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const line = "IMAGE_BIN=/app/server\n"
	if !strings.Contains(script, line) {
		t.Fatalf("入口脚本里没有 %q，测试没法把镜像里的程序换成假的", strings.TrimSpace(line))
	}
	if err := os.WriteFile(b.entry, []byte(strings.Replace(script, line, "IMAGE_BIN="+b.image+"\n", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *dockerBox) run() string { return filepath.Join(b.binDir, "server") }

// start 启动一次容器，返回真正跑起来的版本和入口脚本的输出。
func (b *dockerBox) start() (string, string) {
	b.t.Helper()
	cmd := exec.Command("sh", b.entry)
	cmd.Env = append(os.Environ(), "APP_BIN_DIR="+b.binDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.t.Fatalf("入口脚本退出了: %v\n%s", err, out)
	}
	i := strings.LastIndex(string(out), "RUNNING ")
	if i < 0 {
		b.t.Fatalf("程序没跑起来:\n%s", out)
	}
	return strings.TrimSpace(string(out)[i+len("RUNNING "):]), string(out)
}

func (b *dockerBox) want(version, when string) {
	b.t.Helper()
	if got, out := b.start(); got != version {
		b.t.Fatalf("%s：应该跑 %s，实际跑的是 %s\n%s", when, version, got, out)
	}
}

func entrypointScripts(t *testing.T) map[string]string {
	return map[string]string{
		"docker-entrypoint.sh": repoFile(t, "deploy/docker/docker-entrypoint.sh"),
		"fix-entrypoint.sh 内嵌的": between(t, repoFile(t, "deploy/docker/fix-entrypoint.sh"),
			`cat > "$WORK/docker-entrypoint.sh" <<'SMART_ENTRYPOINT'`, "SMART_ENTRYPOINT", "fix-entrypoint.sh 内嵌的入口脚本"),
	}
}

func useDockerBox(t *testing.T, b *dockerBox) {
	t.Helper()
	oi, oe := imageBinary, imageEntrypoint
	imageBinary, imageEntrypoint = b.image, b.entry
	t.Cleanup(func() { imageBinary, imageEntrypoint = oi, oe })
}

func TestDockerOnlineRollbackSurvivesRestart(t *testing.T) {
	for name, script := range entrypointScripts(t) {
		t.Run(name, func(t *testing.T) {
			b := newDockerBox(t, script)
			useDockerBox(t, b)
			// 站点：先装 2.6.3.1，再用安装包升到 2.6.3.2（镜像、卷里都是 2.6.3.2），旁边留着以前在线更新时的 2.6.3.1 备份
			fakeServer(t, b.image, "2.6.3.2")
			b.want("2.6.3.2", "装完")
			backup := b.run() + ".bak-20261220-120000"
			fakeServer(t, backup, "2.6.3.1")

			if err := Rollback(backup, b.run()); err != nil {
				t.Fatal(err)
			}
			b.want("2.6.3.1", "后台回滚后第一次重启")
			b.want("2.6.3.1", "再重启一次")

			// 回滚完又在线更新到 2.6.3.4：照常用卷里的
			fakeServer(t, b.run(), "2.6.3.4")
			b.want("2.6.3.4", "回滚后又在线更新")
		})
	}
}

func TestDockerRollbackMarkEndsWhenImageChanges(t *testing.T) {
	for name, script := range entrypointScripts(t) {
		t.Run(name, func(t *testing.T) {
			b := newDockerBox(t, script)
			useDockerBox(t, b)
			mark := filepath.Join(b.binDir, keepRollbackMark)
			fakeServer(t, b.image, "2.6.3.2")
			b.want("2.6.3.2", "装完")
			backup := b.run() + ".bak-20261220-120000"
			fakeServer(t, backup, "2.6.3.1")
			if err := Rollback(backup, b.run()); err != nil {
				t.Fatal(err)
			}
			b.want("2.6.3.1", "后台回滚后")

			// 装了 2.6.3.4 的安装包：镜像换了，标记作废，用镜像里的新版
			fakeServer(t, b.image, "2.6.3.4")
			b.want("2.6.3.4", "换了新镜像")
			if _, err := os.Stat(mark); !os.IsNotExist(err) {
				t.Fatalf("镜像换过以后标记应该删掉: %v", err)
			}
			b.want("2.6.3.4", "再重启")
		})
	}
}

func TestDockerForceImageBeatsRollbackMark(t *testing.T) {
	for name, script := range entrypointScripts(t) {
		t.Run(name, func(t *testing.T) {
			b := newDockerBox(t, script)
			useDockerBox(t, b)
			fakeServer(t, b.image, "2.6.3.2")
			b.want("2.6.3.2", "装完")
			backup := b.run() + ".bak-20261220-120000"
			fakeServer(t, backup, "2.6.3.1")
			if err := Rollback(backup, b.run()); err != nil {
				t.Fatal(err)
			}
			// 安装脚本明说「以镜像为准」
			if err := os.WriteFile(filepath.Join(b.binDir, ".use-image"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			b.want("2.6.3.2", "放了 .use-image")
			b.want("2.6.3.2", "再重启（两个标记都该用完即删）")
		})
	}
}

// 标记在、可卷里的程序坏了（读不出版本号）：不能死守一份起不来的程序，照旧用镜像里的顶上。
func TestDockerRollbackMarkIgnoredWhenVolumeBroken(t *testing.T) {
	for name, script := range entrypointScripts(t) {
		t.Run(name, func(t *testing.T) {
			b := newDockerBox(t, script)
			useDockerBox(t, b)
			fakeServer(t, b.image, "2.6.3.2")
			b.want("2.6.3.2", "装完")
			backup := b.run() + ".bak-20261220-120000"
			fakeServer(t, backup, "2.6.3.1")
			if err := Rollback(backup, b.run()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(b.run(), []byte("坏掉的文件"), 0o755); err != nil {
				t.Fatal(err)
			}
			b.want("2.6.3.2", "卷里的程序坏了")
		})
	}
}

// 没回滚过的站，行为和以前一模一样。
func TestDockerEntrypointWithoutMarkUnchanged(t *testing.T) {
	for name, script := range entrypointScripts(t) {
		t.Run(name, func(t *testing.T) {
			b := newDockerBox(t, script)
			fakeServer(t, b.image, "2.6.3.1")
			b.want("2.6.3.1", "首次启动，卷是空的")
			fakeServer(t, b.run(), "2.6.3.2")
			b.want("2.6.3.2", "在线更新过，卷里的新")
			fakeServer(t, b.image, "2.6.3.4")
			b.want("2.6.3.4", "用安装包升级，镜像新")
		})
	}
}

// 老站在线更新上来时，镜像里的入口脚本还是旧的，不认标记：
// 镜像比备份新就挡住回滚（不然显示「已回滚」，一重启又回到新版），镜像不比备份新的照旧放行。
func TestRollbackWithOldEntrypoint(t *testing.T) {
	old := "#!/bin/sh\nIMAGE_BIN=/app/server\n# 2.6.3.3 及以前的入口脚本，不认回滚标记\n"
	for _, tc := range []struct {
		name, image, backup string
		blocked             bool
	}{
		{"镜像比备份新", "2.6.3.2", "2.6.3.1", true},
		{"镜像和备份一样", "2.6.3.1", "2.6.3.1", false},
		{"镜像比备份旧", "2.6.3.0", "2.6.3.1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newDockerBox(t, old)
			useDockerBox(t, b)
			fakeServer(t, b.image, tc.image)
			backup := b.run() + ".bak-20261220-120000"
			fakeServer(t, backup, tc.backup)
			fakeServer(t, b.run(), "2.6.3.4")
			err := Rollback(backup, b.run())
			var newer *ImageNewerError
			if errors.As(err, &newer) != tc.blocked || (err != nil) != tc.blocked {
				t.Fatalf("应该挡住=%v，实际 %v", tc.blocked, err)
			}
			want := tc.backup
			if tc.blocked {
				want = "2.6.3.4"
				if _, statErr := os.Stat(backup); statErr != nil {
					t.Fatalf("挡住时备份应原样留着: %v", statErr)
				}
			}
			if v, _ := BinaryVersion(b.run()); v != want {
				t.Fatalf("卷里的程序应该是 %s，实际 %s", want, v)
			}
			if _, statErr := os.Stat(filepath.Join(b.binDir, keepRollbackMark)); !os.IsNotExist(statErr) {
				t.Fatalf("入口脚本不认标记时不该留下标记: %v", statErr)
			}
		})
	}
}

// 单文件部署（宝塔、systemd）没有镜像这回事：不放标记，也不拦。
func TestRollbackOutsideDocker(t *testing.T) {
	dir := t.TempDir()
	oi, oe := imageBinary, imageEntrypoint
	imageBinary, imageEntrypoint = filepath.Join(dir, "app", "server"), filepath.Join(dir, "app", "docker-entrypoint.sh")
	t.Cleanup(func() { imageBinary, imageEntrypoint = oi, oe })
	backup := filepath.Join(dir, "smart.bak-20261220-120000")
	fakeServer(t, backup, "2.6.3.1")
	if err := Rollback(backup, filepath.Join(dir, "smart")); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".*"))
	if len(left) != 0 {
		t.Fatalf("单文件部署不该多出文件: %v", left)
	}
}

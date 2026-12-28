package selfupdate

// 离线安装包的安装脚本 deploy/dist/install.sh：升级、回滚、首装（2.6.3.4 rel-01、rel-02、rel-04、rel-17）。
//
// 跑的是真的安装脚本和真的容器入口脚本，docker 是假的（testdata/fake-docker.sh，镜像和容器都是临时目录里的文件）。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type fakeSite struct {
	t                   *testing.T
	dir, root, fake, sh string
}

func writeFile(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func newFakeSite(t *testing.T) *fakeSite {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("没有 bash")
	}
	dir := t.TempDir()
	s := &fakeSite{t: t, dir: dir, root: filepath.Join(dir, "site"), fake: filepath.Join(dir, "fake"), sh: bash}
	docker, err := os.ReadFile(filepath.Join("testdata", "fake-docker.sh"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "path", "docker"), string(docker), 0o755)
	writeFile(t, filepath.Join(dir, "path", "uname"), "#!/bin/sh\n[ \"$1\" = -m ] && echo x86_64 || echo Linux\n", 0o755)
	writeFile(t, filepath.Join(dir, "path", "sleep"), "#!/bin/sh\n", 0o755)
	// 等后端就绪的那几轮不用真的转满
	writeFile(t, filepath.Join(dir, "path", "seq"), "#!/bin/sh\necho 1 2 3\n", 0o755)
	writeFile(t, filepath.Join(s.fake, "admins"), "none\n", 0o644)
	writeFile(t, filepath.Join(s.fake, "db", "backend_template"), "现在的数据\n", 0o644)
	if err := os.MkdirAll(filepath.Join(s.fake, "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	return s
}

// pkg 造一个解开的安装包，安装脚本、入口脚本用仓库里的。
func (s *fakeSite) pkg(version string) string {
	s.t.Helper()
	dir := filepath.Join(s.dir, "smart-"+version+"-linux-amd64")
	writeFile(s.t, filepath.Join(dir, "install.sh"), repoFile(s.t, "deploy/dist/install.sh"), 0o755)
	writeFile(s.t, filepath.Join(dir, "deploy", "docker-entrypoint.sh"), repoFile(s.t, "deploy/docker/docker-entrypoint.sh"), 0o755)
	writeFile(s.t, filepath.Join(dir, "deploy", "docker-compose.yml"), "name: smart\n", 0o644)
	writeFile(s.t, filepath.Join(dir, "VERSION"), version+"\n", 0o644)
	writeFile(s.t, filepath.Join(dir, "dist.conf"), "VERSION="+version+"\nEDITION=oss\nGIT_COMMIT=abc123\n", 0o644)
	writeFile(s.t, filepath.Join(dir, "bin", "envcheck"), "#!/bin/sh\nexit 0\n", 0o755)
	writeFile(s.t, filepath.Join(dir, "bin", "server"), "x", 0o755)
	fakeServer(s.t, filepath.Join(dir, "bin", "server"), version)
	return dir
}

func (s *fakeSite) fail(steps ...string) {
	writeFile(s.t, filepath.Join(s.fake, "fail"), strings.Join(steps, "\n")+"\n", 0o644)
}

func (s *fakeSite) run(dir, script string, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.Command(s.sh, append([]string{filepath.Join(dir, script)}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append([]string{
		"PATH=" + filepath.Join(s.dir, "path") + ":" + os.Getenv("PATH"),
		"HOME=" + s.dir, "SMART_ROOT=" + s.root, "FAKE=" + s.fake, "LC_ALL=" + os.Getenv("LC_ALL"),
	}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s *fakeSite) install(dir string, env ...string) (string, error) {
	return s.run(dir, "install.sh", env, "")
}

func (s *fakeSite) mustInstall(dir string, env ...string) string {
	s.t.Helper()
	out, err := s.install(dir, env...)
	if err != nil {
		s.t.Fatalf("安装脚本失败: %v\n%s", err, out)
	}
	return out
}

func (s *fakeSite) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(s.dir, rel))
	return strings.TrimSpace(string(b))
}

// want 核对三处：进程的版本、.env 记的版本、release/ 里的版本。
func (s *fakeSite) want(version, when string) {
	s.t.Helper()
	env := ""
	if m := regexp.MustCompile(`(?m)^APP_VERSION=(.*)$`).FindStringSubmatch(s.read("site/.env")); m != nil {
		env = m[1]
	}
	if run, rel := s.read("fake/running"), s.read("site/release/VERSION"); run != version || env != version || rel != version {
		s.t.Fatalf("%s：都应该是 %s，实际 在跑=%q .env=%q release=%q", when, version, run, env, rel)
	}
}

func contains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("输出里应该有 %q，实际：\n%s", w, out)
		}
	}
}

func notContains(t *testing.T, out string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(out, w) {
			t.Errorf("输出里不该有 %q，实际：\n%s", w, out)
		}
	}
}

func TestInstallScriptUpgradeAndReinstall(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	s.mustInstall(v2)
	s.want("2.6.3.2", "首装")
	s.mustInstall(v2)
	s.want("2.6.3.2", "同一个包再跑一次")
	contains(t, s.mustInstall(v4), "完成，正在跑的是 2.6.3.4")
	s.want("2.6.3.4", "升级")
	if _, err := os.Stat(filepath.Join(s.root, "data", "bin", ".use-image")); !os.IsNotExist(err) {
		t.Fatalf("升级不该留下 .use-image: %v", err)
	}
	if left := s.read("fake/img/smart-backend:before-install/server"); left != "" {
		t.Fatal("装好以后备用的旧镜像标签应该清掉")
	}
}

// rel-02：镜像没准备好就停，旧版本原样在跑，重跑同一条命令能接着装。
func TestInstallScriptStopsWhenImagesFail(t *testing.T) {
	for _, step := range []string{"build", "build-web", "pull"} {
		t.Run(step, func(t *testing.T) {
			s := newFakeSite(t)
			v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
			s.mustInstall(v2)
			if step == "pull" { // 新包换了一个本机没有的数据库镜像
				if err := os.RemoveAll(filepath.Join(s.fake, "img", "postgres:16-alpine")); err != nil {
					t.Fatal(err)
				}
			}
			s.fail(step)
			before := s.read("fake/img/smart-backend/server")
			out, err := s.install(v4)
			if err == nil {
				t.Fatalf("镜像没准备好应该报错退出:\n%s", out)
			}
			contains(t, out, "2.6.3.2 还在照常运行", "重跑同一条命令")
			notContains(t, out, "完成")
			s.want("2.6.3.2", "升级失败以后")
			if s.read("fake/img/smart-backend/server") != before {
				t.Fatal("smart-backend 这个镜像名应该还指着旧版本")
			}
			if _, err := os.Stat(filepath.Join(s.root, "release.new")); !os.IsNotExist(err) {
				t.Fatalf("应该把放到一半的发布文件清掉: %v", err)
			}
			s.fail()
			s.mustInstall(v4)
			s.want("2.6.3.4", "修好以后重跑")
		})
	}
}

func TestInstallScriptFirstInstallBuildFails(t *testing.T) {
	s := newFakeSite(t)
	v4 := s.pkg("2.6.3.4")
	s.fail("build")
	out, err := s.install(v4)
	if err == nil {
		t.Fatalf("应该报错退出:\n%s", out)
	}
	contains(t, out, "还没有装上")
	notContains(t, out, "完成", "还在照常运行")
	password := regexp.MustCompile(`(?m)^DB_PASSWORD=.*$`).FindString(s.read("site/.env"))
	s.fail()
	contains(t, s.mustInstall(v4), "NEW-PASSWORD")
	s.want("2.6.3.4", "首装重跑")
	if regexp.MustCompile(`(?m)^DB_PASSWORD=.*$`).FindString(s.read("site/.env")) != password {
		t.Fatal("重跑不该换掉已经生成的数据库口令")
	}
}

// 后端起不来（不是镜像的问题）：报错退出，不打印完成。
func TestInstallScriptBackendNotReady(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	s.mustInstall(v2)
	s.fail("broken-start")
	out, err := s.install(v4)
	if err == nil {
		t.Fatalf("应该报错退出:\n%s", out)
	}
	contains(t, out, "未在 300 秒内就绪", "2.6.3.2 的安装包回滚")
	notContains(t, out, "完成")
}

// rel-01：老包重跑默认不降级，只处理配置和证书；写了 ROLLBACK=1 才真的回滚，并且能再升回来。
func TestInstallScriptRollback(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	s.mustInstall(v2)
	s.mustInstall(v4)

	out := s.mustInstall(v2)
	s.want("2.6.3.4", "老包重跑，没写 ROLLBACK")
	contains(t, out, "2.6.3.2", "2.6.3.4", "ROLLBACK=1 ./install.sh", "程序没有换")

	contains(t, s.mustInstall(v2, "ROLLBACK=1"), "已回滚，正在跑的是 2.6.3.2")
	s.want("2.6.3.2", "写了 ROLLBACK=1")
	s.mustInstall(v2)
	s.want("2.6.3.2", "回滚后同一个包再跑一次")

	s.mustInstall(v4)
	s.want("2.6.3.4", "回滚后再升级")
}

// 旧包自带的脚本不认 ROLLBACK：用新包的脚本去装它。
func TestInstallScriptRollbackOtherPackage(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	writeFile(t, filepath.Join(v4, "restore.sh"), "#!/bin/sh\n", 0o755)
	s.mustInstall(v4)
	out, err := s.run(v4, "install.sh", []string{"ROLLBACK=1"}, "", v2)
	if err != nil {
		t.Fatalf("回滚失败: %v\n%s", err, out)
	}
	s.want("2.6.3.2", "用新包的脚本装旧包")
	if s.read("site/release/restore.sh") == "" {
		t.Fatal("旧包里没有恢复脚本，应该把新包的带过去")
	}
	if out, err := s.run(v4, "install.sh", nil, "", filepath.Join(s.dir, "没有这个目录")); err == nil {
		t.Fatalf("目录不存在应该报错:\n%s", out)
	}
	s.want("2.6.3.2", "目录写错")
}

func TestInstallScriptCrossLineRollback(t *testing.T) {
	s := newFakeSite(t)
	old, v4 := s.pkg("2.5.0.9"), s.pkg("2.6.3.4")
	s.mustInstall(v4)
	out, err := s.install(old, "ROLLBACK=1")
	if err == nil {
		t.Fatalf("跨版本回滚应该先拦下来:\n%s", out)
	}
	contains(t, out, "跨版本回滚", "ROLLBACK=cross")
	s.want("2.6.3.4", "拦下以后")
	s.mustInstall(old, "ROLLBACK=cross")
	s.want("2.5.0.9", "做完回滚步骤以后")
}

// 后台在线更新过的站（卷里比镜像新）：首装时的老包重跑，不能动程序。
func TestInstallScriptAfterOnlineUpdate(t *testing.T) {
	s := newFakeSite(t)
	v2 := s.pkg("2.6.3.2")
	s.mustInstall(v2)
	fakeServer(t, filepath.Join(s.root, "data", "bin", "server"), "2.6.3.4")
	writeFile(t, filepath.Join(s.fake, "running"), "2.6.3.4\n", 0o644)
	contains(t, s.mustInstall(v2), "正在跑的还是 2.6.3.4")
	if v := s.read("fake/running"); v != "2.6.3.4" {
		t.Fatalf("在线更新过的程序被换成了 %s", v)
	}
	s.mustInstall(v2, "ROLLBACK=1")
	s.want("2.6.3.2", "明说回滚")
}

// 换了包、容器却一直没换过来：核对出来，报错退出，不打印完成。
func TestInstallScriptReportsWrongVersion(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	// 模拟入口脚本选错程序：老得不认四段版本号的那种，永远用卷里的
	writeFile(t, filepath.Join(v4, "deploy", "docker-entrypoint.sh"), "#!/bin/sh\nIMAGE_BIN=/app/server\nexec \"$APP_BIN_DIR/server\"\n", 0o755)
	s.mustInstall(v2)
	out, err := s.install(v4)
	if err == nil {
		t.Fatalf("实际没换成，应该报错退出:\n%s", out)
	}
	contains(t, out, "没有换成功", "2.6.3.4", "2.6.3.2")
	notContains(t, out, "完成，")
}

// 老包重跑补签证书：证书照签，程序不动。
func TestInstallScriptOldPackageStillIssuesCert(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	s.mustInstall(v2)
	s.mustInstall(v4)
	env := s.read("site/.env")
	env = strings.Replace(strings.Replace(env, "\nDOMAIN=\n", "\nDOMAIN=shop.example.com\n", 1), "\nEMAIL=\n", "\nEMAIL=ops@example.com\n", 1)
	writeFile(t, filepath.Join(s.root, ".env"), env+"\n", 0o600)
	// 新版才有的变量，旧包的检查工具不认识：只提醒，不拦
	writeFile(t, filepath.Join(v2, "bin", "envcheck"), "#!/bin/sh\necho 不认识的变量名\nexit 1\n", 0o755)
	out := s.mustInstall(v2)
	s.want("2.6.3.4", "老包补签证书")
	if s.read("fake/certs") != "certonly" {
		t.Fatalf("应该签发一次证书:\n%s", out)
	}
	contains(t, out, "https://shop.example.com/console/e/")
	if !strings.Contains(s.read("site/backend.env"), "\nAPP_LICENSE_DOMAIN=shop.example.com\n") {
		t.Fatal("DOMAIN 应该同步到 backend.env")
	}
}

// rel-04：首装能看到真能用的密码，只显示一次；以后再跑、有人登录过、老库都不动密码。
func TestInstallScriptAdminPassword(t *testing.T) {
	for _, tc := range []struct {
		admins string
		resets int
	}{
		{"none", 1},  // 后端没建出管理员，由 seed 建
		{"fresh", 1}, // 后端第一次启动时自己建好了，密码埋在日志里
		{"used", 0},  // 数据目录是从别处搬来的，早就有人在用
	} {
		t.Run(tc.admins, func(t *testing.T) {
			s := newFakeSite(t)
			v4 := s.pkg("2.6.3.4")
			writeFile(t, filepath.Join(s.fake, "admins"), tc.admins+"\n", 0o644)
			out := s.mustInstall(v4)
			if n := strings.Count(s.read("fake/resets"), "reset"); n != tc.resets {
				t.Fatalf("应该生成 %d 次密码，实际 %d 次\n%s", tc.resets, n, out)
			}
			if tc.resets == 1 {
				if !strings.Contains(out[strings.LastIndex(out, "完成"):], "NEW-PASSWORD") {
					t.Errorf("密码应该在最后显示:\n%s", out)
				}
			} else {
				contains(t, out, "密码没有动过")
			}
			notContains(t, out, "SEED-PASSWORD", "(未改动)")
			// 不落进任何文件
			_ = filepath.Walk(s.root, func(p string, fi os.FileInfo, err error) error {
				if err == nil && fi.Mode().IsRegular() {
					if b, _ := os.ReadFile(p); strings.Contains(string(b), "NEW-PASSWORD") {
						t.Errorf("密码写进了 %s", p)
					}
				}
				return nil
			})
			for i := 0; i < 2; i++ {
				notContains(t, s.mustInstall(v4), "NEW-PASSWORD")
			}
			s.mustInstall(v4, "SEED=1")
			if n := strings.Count(s.read("fake/resets"), "reset"); n != tc.resets {
				t.Fatalf("重复跑不该再动密码，现在一共 %d 次", n)
			}
		})
	}
}

// 复核 P1-3：已装过站（.seeded 存在）但管理员表为空时，跑 SEED=1 补建超管必须显示一次性密码且不落盘。
func TestInstallScriptSeedRecoversEmptyAdminsWhenSeeded(t *testing.T) {
	s := newFakeSite(t)
	v4 := s.pkg("2.6.3.4")
	s.mustInstall(v4)
	if _, err := os.Stat(filepath.Join(s.root, ".seeded")); err != nil {
		t.Fatalf("首装后应该有 .seeded: %v", err)
	}
	// 模拟误删全部管理员
	writeFile(t, filepath.Join(s.fake, "admins"), "none\n", 0o644)
	writeFile(t, filepath.Join(s.fake, "resets"), "", 0o644)

	out := s.mustInstall(v4, "SEED=1")
	contains(t, out, "NEW-PASSWORD")
	if n := strings.Count(s.read("fake/resets"), "reset"); n != 1 {
		t.Fatalf("空表补建应显示 1 次一次性密码，实际 %d 次\n%s", n, out)
	}
	_ = filepath.Walk(s.root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "NEW-PASSWORD") {
				t.Errorf("补建后的密码不该写进 %s", p)
			}
		}
		return nil
	})
	// 再跑一次 SEED=1 不能重复重置
	notContains(t, s.mustInstall(v4, "SEED=1"), "NEW-PASSWORD")
	if n := strings.Count(s.read("fake/resets"), "reset"); n != 1 {
		t.Fatalf("补建后再次 SEED=1 不该再重置密码，实际 %d 次", n)
	}
}

// 复核 P1-1：在线更新到 2.6.3.4 后执行 docker compose down（容器没了，镜像与数据卷仍在）：
// 1A) ROLLBACK=1 回滚 2.6.3.2 必须成功；1B) 老包补签证书不降级；1C) 中间版本 2.6.3.3 不污染 release/ 与 .env；
// 1D) 连本地镜像都被删掉时，显式 ROLLBACK=1 仍应放 .use-image 正常回滚。
func TestInstallScriptAfterComposeDownOnlineUpdated(t *testing.T) {
	setupDown := func(t *testing.T) (*fakeSite, string, string) {
		t.Helper()
		s := newFakeSite(t)
		v2 := s.pkg("2.6.3.2")
		v3 := s.pkg("2.6.3.3")
		s.mustInstall(v2)
		// 模拟在线更新把卷内二进制升到 2.6.3.4（.env 和本地镜像仍为 2.6.3.2）
		fakeServer(t, filepath.Join(s.root, "data", "bin", "server"), "2.6.3.4")
		writeFile(t, filepath.Join(s.fake, "running"), "2.6.3.4\n", 0o644)
		// 模拟 docker compose down：容器被删，镜像仍在
		_ = os.RemoveAll(filepath.Join(s.fake, "ctr"))
		_ = os.RemoveAll(filepath.Join(s.fake, "ctr.d"))
		_ = os.RemoveAll(filepath.Join(s.fake, "running"))
		return s, v2, v3
	}

	t.Run("1A_ROLLBACK回滚到2.6.3.2", func(t *testing.T) {
		s, v2, _ := setupDown(t)
		contains(t, s.mustInstall(v2, "ROLLBACK=1"), "已回滚，正在跑的是 2.6.3.2")
		s.want("2.6.3.2", "down 后 ROLLBACK=1")
	})

	t.Run("1B_老包补签证书不降级", func(t *testing.T) {
		s, v2, _ := setupDown(t)
		env := s.read("site/.env")
		env = strings.Replace(strings.Replace(env, "\nDOMAIN=\n", "\nDOMAIN=down.example.com\n", 1), "\nEMAIL=\n", "\nEMAIL=ops@example.com\n", 1)
		writeFile(t, filepath.Join(s.root, ".env"), env+"\n", 0o600)
		out := s.mustInstall(v2)
		contains(t, out, "程序没有换，正在跑的还是 2.6.3.4")
		if s.read("fake/running") != "2.6.3.4" {
			t.Fatalf("应保持 2.6.3.4，实际 %q", s.read("fake/running"))
		}
		if s.read("fake/certs") != "certonly" {
			t.Fatalf("应该签发证书:\n%s", out)
		}
	})

	t.Run("1C_中间版本2.6.3.3不污染release与env", func(t *testing.T) {
		s, _, v3 := setupDown(t)
		out := s.mustInstall(v3)
		contains(t, out, "包更旧，程序不动", "正在跑的还是 2.6.3.4")
		if s.read("fake/running") != "2.6.3.4" {
			t.Fatalf("应保持 2.6.3.4，实际 %q", s.read("fake/running"))
		}
		if s.read("site/release/VERSION") != "2.6.3.2" {
			t.Fatalf("release/VERSION 不应被改成 2.6.3.3，实际 %q", s.read("site/release/VERSION"))
		}
		if !strings.Contains(s.read("site/.env"), "\nAPP_VERSION=2.6.3.2\n") {
			t.Fatalf(".env APP_VERSION 不应被污染:\n%s", s.read("site/.env"))
		}
	})

	t.Run("1D_容器与镜像都不在时ROLLBACK仍生效", func(t *testing.T) {
		s, v2, _ := setupDown(t)
		// 连本地 smart-backend 镜像也没了
		_ = os.RemoveAll(filepath.Join(s.fake, "img", "smart-backend"))
		contains(t, s.mustInstall(v2, "ROLLBACK=1"), "正在跑的是 2.6.3.2")
		s.want("2.6.3.2", "无容器无镜像时 ROLLBACK=1")
	})
}

// 复核 P2-5：env_get 剥单引号；ROLLBACK 严格校验（false/no/0 不回滚，非法值报错）。
func TestInstallScriptEnvSingleQuotesAndStrictRollback(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	s.mustInstall(v2)
	s.mustInstall(v4)

	// .env 里带单引号
	env := s.read("site/.env")
	env = strings.Replace(strings.Replace(env, "\nDOMAIN=\n", "\nDOMAIN='quote.example.com'\n", 1), "\nEMAIL=\n", "\nEMAIL='ops@example.com'\n", 1)
	writeFile(t, filepath.Join(s.root, ".env"), env+"\n", 0o600)

	// ROLLBACK=false / ROLLBACK=no 不能触发降级，同时单引号域名应正确同步且签发证书
	for _, val := range []string{"false", "no", "0", ""} {
		out := s.mustInstall(v2, "ROLLBACK="+val)
		s.want("2.6.3.4", "ROLLBACK="+val)
		contains(t, out, "程序没有换")
	}
	if !strings.Contains(s.read("site/backend.env"), "\nAPP_LICENSE_DOMAIN=quote.example.com\n") {
		t.Fatalf("DOMAIN 应剥掉单引号同步到 backend.env:\n%s", s.read("site/backend.env"))
	}
	if _, err := os.Stat(filepath.Join(s.root, "data", "letsencrypt", "live", "quote.example.com", "fullchain.pem")); err != nil {
		t.Fatalf("单引号域名应正确签发证书: %v", err)
	}

	// 非法 ROLLBACK 值直接拒绝
	if out, err := s.install(v2, "ROLLBACK=maybe"); err == nil {
		t.Fatalf("非法 ROLLBACK 值应该报错:\n%s", out)
	}
	s.want("2.6.3.4", "非法 ROLLBACK 值后")

	// ROLLBACK=true / yes 允许同版本线回滚
	contains(t, s.mustInstall(v2, "ROLLBACK=true"), "已回滚，正在跑的是 2.6.3.2")
	s.want("2.6.3.2", "ROLLBACK=true")
	s.mustInstall(v4)
	contains(t, s.mustInstall(v2, "ROLLBACK=yes"), "已回滚，正在跑的是 2.6.3.2")
	s.want("2.6.3.2", "ROLLBACK=yes")
}

// rel-17：离线包自带构建好的镜像，全程不构建、不拉取。
func TestInstallScriptPrebuiltImages(t *testing.T) {
	s := newFakeSite(t)
	v2, v4 := s.pkg("2.6.3.2"), s.pkg("2.6.3.4")
	s.mustInstall(v2)
	conf, _ := os.ReadFile(filepath.Join(v4, "dist.conf"))
	writeFile(t, filepath.Join(v4, "dist.conf"), string(conf)+"IMAGES_PREBUILT=1\n", 0o644)
	gz := filepath.Join(v4, "images.tar.gz")
	if out, err := exec.Command("sh", "-c", fmt.Sprintf("echo x | gzip > '%s'", gz)).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, n := range []string{"smart-backend", "smart-web"} {
		d := filepath.Join(s.fake, "prebuilt", n+":2.6.3.4")
		writeFile(t, filepath.Join(d, "server"), "x", 0o755)
		fakeServer(t, filepath.Join(d, "server"), "2.6.3.4")
		writeFile(t, filepath.Join(d, "entrypoint"), repoFile(t, "deploy/docker/docker-entrypoint.sh"), 0o755)
	}
	s.fail("load")
	out, err := s.install(v4)
	if err == nil {
		t.Fatalf("镜像导入失败应该停下:\n%s", out)
	}
	s.want("2.6.3.2", "导入失败")

	s.fail("build", "pull") // 断网
	writeFile(t, filepath.Join(s.fake, "calls"), "", 0o644)
	s.mustInstall(v4)
	s.want("2.6.3.4", "断网升级")
	notContains(t, s.read("fake/calls"), " build", "pull ")
	// 复核 P2-5：离线包 images.tar.gz 导入后不应滞留在 release/ 目录占用空间
	if _, err := os.Stat(filepath.Join(s.root, "release", "images.tar.gz")); !os.IsNotExist(err) {
		t.Fatalf("images.tar.gz 不应滞留在 release/ 目录: %v", err)
	}
}

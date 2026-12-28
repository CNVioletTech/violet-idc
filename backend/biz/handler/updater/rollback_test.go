package updater

// 在线回滚跨版本时拒绝（代码审查 2026-12-10 upgrade-03 后端）。
//
// 后台「在线更新 › 回滚」只把 smart.bak-* 改名回主程序、马上自动重启。从 2.6 回到 2.5.x 时，升级说明要求
// 「先停新版进程 → 跑回滚 SQL（必须在旧版启动前跑）→ 再启动旧版」，按钮这条路 SQL 根本没机会跑：
// 旧版一起来就照常执行 2.6 留下的暂停 / 解除暂停 / 变配任务，付了钱的机器会在上游被停掉。
// 现在按备份程序自己报的版本号判断：和当前不是同一个版本线（代.功能，比如 2.6 和 2.5）就拒绝，
// 返回给站长看的中文说明；同一个版本线里的回滚（2.6.0.1 回 2.6.0.0）照旧。
//
// 当前程序、备份程序都是临时目录里的假程序（shell 脚本，只回 --version），不碰测试二进制本身。

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/selfupdate"

	"github.com/bytedance/sonic"
	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

// fakeProgram 写一个只会回 --version 的假程序（和真程序同样的输出格式：「smart <版本> (<提交>)」）。
func fakeProgram(t *testing.T, path, versionLine string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+versionLine+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// rollbackWith 当前程序报 cur、旁边留着一份报 backupLine 的备份，点一次「回滚」。返回业务码、提示、当前程序路径、备份路径。
func rollbackWith(t *testing.T, cur, curLine, backupLine string) (int, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	self := filepath.Join(dir, "smart")
	backup := self + ".bak-20261210-120000"
	fakeProgram(t, self, curLine)
	fakeProgram(t, backup, backupLine)

	oldSelf, oldCfg := selfPath, globals.Cfg
	selfPath = func() (string, error) { return self, nil }
	globals.Cfg = &config.Config{Project: config.ProjectConfig{Version: cur}, Update: config.UpdateConfig{AutoRestart: false}}
	mu.Lock()
	oldResult := lastResult
	lastResult = updateResult{}
	mu.Unlock()
	t.Cleanup(func() {
		selfPath, globals.Cfg = oldSelf, oldCfg
		mu.Lock()
		lastResult = oldResult
		mu.Unlock()
	})

	r := route.NewEngine(hconfig.NewOptions(nil))
	r.POST("/api/v1/admin/update/rollback", Rollback)
	w := ut.PerformRequest(r, http.MethodPost, "/api/v1/admin/update/rollback", nil)
	resp := w.Result()
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("HTTP %d %s", resp.StatusCode(), resp.Body())
	}
	var out struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := sonic.Unmarshal(resp.Body(), &out); err != nil {
		t.Fatalf("返回不是 JSON: %v %s", err, resp.Body())
	}
	return out.Code, out.Message, self, backup
}

func programLine(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestRollbackRefusesCrossVersion(t *testing.T) {
	rc, msg, self, backup := rollbackWith(t, "2.6.0.1", "smart 2.6.0.1 (e30adcf4)", "smart 2.5.0.5 (a461bd71)")
	t.Logf("从 2.6.0.1 回滚到 2.5.0.5：code=%d message=%s", rc, msg)
	if rc != code.UpdateRollbackCrossVersion {
		t.Fatalf("跨版本回滚应被拒绝（%d），得到 %d %s", code.UpdateRollbackCrossVersion, rc, msg)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("拒绝时备份应原样留着: %v", err)
	}
	if !strings.Contains(programLine(t, self), "2.6.0.1") {
		t.Fatalf("拒绝时当前程序不应被换掉: %q", programLine(t, self))
	}
}

func TestRollbackRefusesUnknownBackupVersion(t *testing.T) {
	rc, msg, _, backup := rollbackWith(t, "2.6.0.1", "smart 2.6.0.1 (e30adcf4)", "garbage")
	t.Logf("备份读不出版本号：code=%d message=%s", rc, msg)
	if rc != code.UpdateRollbackCrossVersion {
		t.Fatalf("读不出备份版本号时应拒绝（%d），得到 %d %s", code.UpdateRollbackCrossVersion, rc, msg)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("拒绝时备份应原样留着: %v", err)
	}
}

func TestRollbackSameLineStillWorks(t *testing.T) {
	for _, tc := range []struct{ name, cur, curLine, backupLine string }{
		{"商业版", "2.6.0.1", "smart 2.6.0.1 (e30adcf4)", "smart 2.6.0.0 (0b4aedfe)"},
		{"社区版", "2.6.0.1", "smart 2.6.0.1 社区版 (e30adcf4)", "smart 2.6.0.0 社区版 (0b4aedfe)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rc, msg, self, backup := rollbackWith(t, tc.cur, tc.curLine, tc.backupLine)
			if rc != code.Success {
				t.Fatalf("同一个版本线里的回滚应照旧成功，得到 %d %s", rc, msg)
			}
			if _, err := os.Stat(backup); !os.IsNotExist(err) {
				t.Fatalf("回滚后备份应已换成当前程序: %v", err)
			}
			if !strings.Contains(programLine(t, self), "2.6.0.0") {
				t.Fatalf("回滚后当前程序应是备份那份: %q", programLine(t, self))
			}
		})
	}
}

func TestRollbackRefusesWhenDockerImageNewer(t *testing.T) {
	oldRollback := doRollback
	doRollback = func(backupPath, targetBinary string) error {
		return &selfupdate.ImageNewerError{Image: "2.6.3.2", Backup: "2.6.3.1"}
	}
	t.Cleanup(func() { doRollback = oldRollback })

	rc, msg, self, backup := rollbackWith(t, "2.6.3.4", "smart 2.6.3.4 (abc123)", "smart 2.6.3.1 (def456)")
	t.Logf("Docker 镜像比备份新：code=%d message=%s", rc, msg)
	if rc != code.UpdateRollbackImageNewer {
		t.Fatalf("应返回 UpdateRollbackImageNewer（%d），得到 %d %s", code.UpdateRollbackImageNewer, rc, msg)
	}
	if !strings.Contains(msg, "2.6.3.2") || !strings.Contains(msg, "2.6.3.1") {
		t.Fatalf("提示应包含镜像和备份两个版本号，实际：%s", msg)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("拒绝时备份应原样留着: %v", err)
	}
	if !strings.Contains(programLine(t, self), "2.6.3.4") {
		t.Fatalf("拒绝时当前程序不应被换掉: %q", programLine(t, self))
	}
}

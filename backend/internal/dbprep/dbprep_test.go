package dbprep

import (
	"errors"
	"strings"
	"testing"
)

// fakeEnv 换掉找 psql 与可执行文件路径的几个钩子。
func fakeEnv(t *testing.T, inPath bool, globs map[string][]string, exe, cfg string) {
	t.Helper()
	oldLook, oldGlob, oldExe, oldCfg := lookPath, globPsql, executable, configFileHint
	t.Cleanup(func() { lookPath, globPsql, executable, configFileHint = oldLook, oldGlob, oldExe, oldCfg })
	lookPath = func(string) (string, error) {
		if inPath {
			return "/usr/bin/psql", nil
		}
		return "", errors.New("not found")
	}
	globPsql = func(p string) ([]string, error) { return globs[p], nil }
	executable = func() (string, error) { return exe, nil }
	configFileHint = func() string { return cfg }
}

// 宝塔：psql 不在 PATH 里，给人看的命令要写全路径（客户照抄 `sudo -u postgres psql` 得到 command not found）。
func TestPsqlCommand(t *testing.T) {
	fakeEnv(t, true, nil, "/x/smart", "")
	if got := PsqlCommand(); got != "psql" {
		t.Errorf("PATH 里有 psql 时 = %q", got)
	}
	fakeEnv(t, false, map[string][]string{"/www/server/pgsql/bin/psql": {"/www/server/pgsql/bin/psql"}}, "/x/smart", "")
	if got := PsqlCommand(); got != "/www/server/pgsql/bin/psql" {
		t.Errorf("宝塔 = %q", got)
	}
	fakeEnv(t, false, map[string][]string{"/usr/lib/postgresql/*/bin/psql": {"/usr/lib/postgresql/15/bin/psql", "/usr/lib/postgresql/16/bin/psql"}}, "/x/smart", "")
	if got := PsqlCommand(); got != "/usr/lib/postgresql/16/bin/psql" {
		t.Errorf("多个版本取最新 = %q", got)
	}
	fakeEnv(t, false, nil, "/x/smart", "")
	if got := PsqlCommand(); got != "psql" {
		t.Errorf("哪都找不到 = %q", got)
	}
}

// 修复命令要能直接复制执行：cd 到程序目录；配置文件不在程序旁边时带 -c（写在子命令前）。
func TestInitDBCommand(t *testing.T) {
	cases := []struct{ exe, cfg, want string }{
		{"/www/wwwroot/smart/smart", "/www/wwwroot/smart/smart.conf", "cd /www/wwwroot/smart && ./smart initdb"},
		{"/www/wwwroot/smart/smart", "配置文件", "cd /www/wwwroot/smart && ./smart initdb"},
		{"/opt/smart/bin/server", "/etc/smart/smart.conf", "cd /opt/smart/bin && ./server -c /etc/smart/smart.conf initdb"},
		{"/data/my apps/smart", "/data/my apps/smart.conf", "cd '/data/my apps' && ./smart initdb"},
	}
	for _, c := range cases {
		fakeEnv(t, true, nil, c.exe, c.cfg)
		if got := InitDBCommand(); got != c.want {
			t.Errorf("exe=%s cfg=%s: %q, want %q", c.exe, c.cfg, got, c.want)
		}
	}
}

// 自动修不了时那段「任选其一」：第 2 条是整条可执行的命令，手工命令用实际的 psql。
func TestNoPrivilegeHintIsCopyPasteable(t *testing.T) {
	fakeEnv(t, false, map[string][]string{"/www/server/pgsql/bin/psql": {"/www/server/pgsql/bin/psql"}},
		"/www/wwwroot/shop/smart", "/www/wwwroot/shop/smart.conf")
	tgt, err := parseTarget("postgres://smartcloud:pw@127.0.0.1:5432/smartcloud")
	if err != nil {
		t.Fatal(err)
	}
	err = applyViaPsql(tgt, nil, "GRANT …", func(string, ...any) {})
	if err == nil {
		t.Skip("测试进程是 root，走不到「没有授权身份」那条提示")
	}
	msg := err.Error()
	for _, want := range []string{
		"cd /www/wwwroot/shop && ./smart initdb",
		`sudo -u postgres /www/server/pgsql/bin/psql -d "smartcloud" -c 'GRANT USAGE, CREATE ON SCHEMA public TO "smartcloud";'`,
		"APP_DATABASE_SUPERUSER_URL=postgres://postgres:超级用户口令@127.0.0.1:5432/postgres",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("提示里缺 %q：\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "sudo -u postgres psql ") {
		t.Errorf("还在给裸 psql：\n%s", msg)
	}
}

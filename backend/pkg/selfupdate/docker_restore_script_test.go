package selfupdate

// 恢复数据库的脚本 deploy/dist/restore.sh（2.6.3.4 rel-03）：恢复出来的就是备份那一刻的数据；
// 任何一步失败，原来的库都原样还在、后端照常起来；没有站长亲手确认就什么都不动。
//
// 数据库是假的（testdata/fake-docker.sh，一个库就是一个文件）。

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const goodDump = `--
-- PostgreSQL database dump
--

\restrict abcDEF123

SET client_encoding = 'UTF8';
CREATE TABLE public.admins (
    id bigint NOT NULL
);
-- DATA 备份那一刻的数据
\unrestrict abcDEF123

--
-- PostgreSQL database dump complete
--
`

func (s *fakeSite) backup(name, body string) string {
	s.t.Helper()
	p := filepath.Join(s.root, "data", "backups", name)
	writeFile(s.t, p, body, 0o600)
	if strings.HasSuffix(name, ".gz") {
		f, err := os.Create(p)
		if err != nil {
			s.t.Fatal(err)
		}
		defer f.Close()
		w := gzip.NewWriter(f)
		if _, err := w.Write([]byte(body)); err != nil {
			s.t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			s.t.Fatal(err)
		}
	}
	return p
}

// dbs 列出现有的库，时间戳换成 <时间>。
func (s *fakeSite) dbs() map[string]string {
	s.t.Helper()
	out := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(s.fake, "db", "*"))
	sort.Strings(files)
	for _, f := range files {
		name := filepath.Base(f)
		for _, p := range []string{"backend_template_before_", "backend_template_restore_"} {
			if strings.HasPrefix(name, p) {
				name = p + "<时间>"
			}
		}
		b, _ := os.ReadFile(f)
		out[name] = strings.TrimSpace(string(b))
	}
	return out
}

func newRestoreSite(t *testing.T) *fakeSite {
	s := newFakeSite(t)
	pkg := s.pkg("2.6.3.4")
	writeFile(t, filepath.Join(pkg, "restore.sh"), repoFile(t, "deploy/dist/restore.sh"), 0o755)
	s.mustInstall(pkg)
	return s
}

func (s *fakeSite) restore(file, answer string) (string, error) {
	return s.run(filepath.Join(s.root, "release"), "restore.sh", nil, answer, file)
}

func TestRestoreScriptReplacesDatabase(t *testing.T) {
	for _, name := range []string{"db-20260907-0330.sql.gz", "db.sql"} {
		for _, psql := range []string{"new-psql", "old-psql"} { // 老一点的 psql 不认 \restrict
			t.Run(name+"/"+psql, func(t *testing.T) {
				s := newRestoreSite(t)
				s.fail(psql)
				out, err := s.restore(s.backup(name, goodDump), "RESTORE\n")
				if err != nil {
					t.Fatalf("恢复失败: %v\n%s", err, out)
				}
				got := s.dbs()
				if len(got) != 2 || got["backend_template"] != "备份那一刻的数据" || got["backend_template_before_<时间>"] != "现在的数据" {
					t.Fatalf("应该换上备份、原来的改名留着，实际 %v\n%s", got, out)
				}
				if s.read("fake/running") != "2.6.3.4" {
					t.Fatalf("恢复完后端应该在跑\n%s", out)
				}
				contains(t, out, "恢复好了", "backend_template_before_", "DROP DATABASE")
				notContains(t, s.read("fake/calls"), "DROP DATABASE")
				// 复核 P2-4：灌库命令必须同时带 ON_ERROR_STOP=1 和 --single-transaction
				contains(t, s.read("fake/calls"), "ON_ERROR_STOP=1", "--single-transaction")
			})
		}
	}
}

func TestRestoreScriptNeedsConfirmation(t *testing.T) {
	s := newRestoreSite(t)
	for _, answer := range []string{"", "\n", "y\n", "yes\n", "restore\n"} {
		writeFile(t, filepath.Join(s.fake, "calls"), "", 0o644)
		out, err := s.restore(s.backup("db.sql.gz", goodDump), answer)
		if err == nil {
			t.Fatalf("输入 %q 不该往下走\n%s", answer, out)
		}
		contains(t, out, "什么都没动")
		notContains(t, s.read("fake/calls"), "stop", "CREATE DATABASE", "ALTER DATABASE", "DROP DATABASE")
		if s.read("fake/running") != "2.6.3.4" {
			t.Fatal("没确认时后端不该停")
		}
	}
}

// 备份本身有问题：还没停后端就拦下来。
func TestRestoreScriptRejectsBadBackup(t *testing.T) {
	s := newRestoreSite(t)
	for name, tc := range map[string]struct{ file, body, want string }{
		"内容缺一截":    {"db.sql.gz", strings.Split(goodDump, "\n--\n-- PostgreSQL database dump complete")[0], "不完整"},
		"不是备份":     {"db.sql.gz", "hello\n", "不是数据库备份文件"},
		"别的系统的库":   {"db.sql", strings.ReplaceAll(goodDump, "public.admins", "public.others"), "不是本系统"},
		"会切换到原来的库": {"db.sql", strings.Replace(goodDump, "SET client", "\\connect backend_template\nSET client", 1), "切换数据库"},
		"空文件":      {"db.sql", "", "空的"},
		"压缩包坏了":    {"broken.gz.sql.gz", "", "坏的"},
	} {
		t.Run(name, func(t *testing.T) {
			f := s.backup(tc.file, tc.body)
			if tc.want == "坏的" {
				writeFile(t, f, "\x1f\x8bbroken", 0o600)
			}
			out, err := s.restore(f, "RESTORE\n")
			if err == nil {
				t.Fatalf("应该拦下来\n%s", out)
			}
			contains(t, out, tc.want)
			if got := s.dbs(); len(got) != 1 || got["backend_template"] != "现在的数据" || s.read("fake/running") != "2.6.3.4" {
				t.Fatalf("什么都不该动，实际 %v，在跑 %q", got, s.read("fake/running"))
			}
		})
	}
	writeFile(t, filepath.Join(s.fake, "free"), "150\n", 0o644)
	out, err := s.restore(s.backup("db.sql.gz", goodDump), "RESTORE\n")
	if err == nil {
		t.Fatalf("磁盘不够应该拦下来\n%s", out)
	}
	contains(t, out, "磁盘不够")

	// 复核 P2-5：传入目录、缺少 compose 文件时都应在停后端前拦下并友好提示
	writeFile(t, filepath.Join(s.fake, "free"), "90000\n", 0o644)
	out, err = s.restore(filepath.Join(s.root, "data", "backups"), "RESTORE\n")
	if err == nil {
		t.Fatalf("传入目录应该拦下来\n%s", out)
	}
	contains(t, out, "不是目录")
	notContains(t, out, "Is a directory")
	if s.read("fake/running") != "2.6.3.4" {
		t.Fatal("传入目录时后端不应被停")
	}

	// 缺少 compose 文件时在动库前即报错，不触碰数据库和后端
	f := s.backup("ok.sql.gz", goodDump)
	_ = os.Remove(filepath.Join(s.root, "release", "deploy", "docker-compose.yml"))
	out, err = s.restore(f, "RESTORE\n")
	if err == nil {
		t.Fatalf("缺少 compose 文件应该拦下来\n%s", out)
	}
	contains(t, out, "编排文件", "什么都没动")
	if got := s.dbs(); len(got) != 1 || got["backend_template"] != "现在的数据" || s.read("fake/running") != "2.6.3.4" {
		t.Fatalf("缺少 compose 文件时不应动库或停后端，实际 %v，在跑 %q", got, s.read("fake/running"))
	}
}

// 灌到一半出错、改名没成功：原来的库一个字没动，没灌成的新库清掉，后端用原来的库重新起来。
func TestRestoreScriptFailureKeepsOriginal(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		fail string
		want string
	}{
		"灌到一半出错": {strings.Replace(goodDump, "-- DATA", "BAD-ROW\n-- DATA", 1), "", "备份没能完整灌进去"},
		"备份是空库":  {strings.Replace(goodDump, "-- DATA 备份那一刻的数据\n", "", 1), "", "一个管理员都没有"},
		"改名没成功":  {goodDump, "rename", "改名没成功"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newRestoreSite(t)
			s.fail(tc.fail)
			out, err := s.restore(s.backup("db.sql.gz", tc.body), "RESTORE\n")
			if err == nil {
				t.Fatalf("应该报错退出\n%s", out)
			}
			contains(t, out, tc.want, "没有恢复", "原来的库没动过")
			notContains(t, out, "恢复好了")
			if got := s.dbs(); len(got) != 1 || got["backend_template"] != "现在的数据" {
				t.Fatalf("应该只剩原来的库，实际 %v", got)
			}
			if s.read("fake/running") != "2.6.3.4" {
				t.Fatal("后端应该用原来的库重新起来")
			}
		})
	}
}

// 照手册敲的命令和脚本是同一个意思，至少这几个要点不能丢：旧库改名另存、灌进新建的库、遇错就停、单事务、pipefail 与 gzip -t。
func TestInstallManualRestoreSteps(t *testing.T) {
	doc := repoFile(t, "docs/install/index.html")
	i := strings.Index(doc, `id="backup-2"`)
	if i < 0 {
		t.Fatal("安装手册里找不到「恢复」一节")
	}
	j := strings.Index(doc[i:], "</section>")
	sec := doc[i : i+j]
	contains(t, sec, "restore.sh", "ON_ERROR_STOP=1", "--single-transaction", "RENAME TO", "CREATE DATABASE", "backup-3", "set -o pipefail", "gzip -t")
	// 复核 P1-2：Docker 手工恢复（backup-2）与单文件部署恢复（backup-3 与 README-single.md）都必须带 gzip -t 与 set -o pipefail
	k := strings.Index(sec, `id="backup-3"`)
	if k < 0 {
		t.Fatal("安装手册里找不到单文件恢复一节 backup-3")
	}
	contains(t, sec[:k], "gzip -t", "set -o pipefail", "ON_ERROR_STOP=1", "--single-transaction")
	contains(t, sec[k:], "gzip -t", "set -o pipefail", "ON_ERROR_STOP=1", "--single-transaction")
	singleReadme := repoFile(t, "deploy/dist/README-single.md")
	contains(t, singleReadme, "gzip -t", "set -o pipefail", "ON_ERROR_STOP=1", "--single-transaction")
	bad := "psql -U backend -d backend_template\n"
	for _, f := range []string{"docs/install/index.html", "deploy/dist/README.md", "deploy/backup.sh"} {
		for _, l := range strings.SplitAfter(repoFile(t, f), "\n") {
			if strings.HasSuffix(l, bad) {
				t.Errorf("%s 里还有往现在的库里直接灌备份的命令：%s", f, l)
			}
		}
	}
}

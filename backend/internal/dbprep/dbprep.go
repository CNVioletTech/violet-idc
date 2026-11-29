// Package dbprep 让数据库"能用"：连得上、且能在目标模式里建表。
//
// 存在的理由是一个每台新机器都会撞的失败：
//
//	permission denied for schema public (SQLSTATE 42501)
//
// **PostgreSQL 15 起 public 模式不再允许普通用户建表**（CREATE 权限从 PUBLIC
// 角色收回），而面板类工具建库的习惯是「建库 + 建用户 + GRANT ALL ON DATABASE」——
// 那句给的是库级权限，不含模式级 CREATE。结果是连得上、读得到，一建表就被拒。
//
// 谁来修：**授权必须由有权限的身份执行**，程序拿应用账号连上去是给不了自己权限的。
// 所以本包只有两条真正能自动的路，按顺序试：
//
//  1. 本机的 postgres 超级用户 —— 要求进程是 root（systemd 默认、面板里运行用户
//     选 root 时成立）。走 unix 套接字 + peer 认证，不需要口令。
//  2. 配置里给的超级用户连接串（APP_DATABASE_SUPERUSER_URL）—— 面板里运行用户是
//     www 时用这条；程序用完会把这一行从配置文件里删掉，不让超级用户口令常驻。
//
// 两条都不成立时只能报错并给出手工命令 —— 这不是"偷懒给提示"，是此时进程手上
// 确实没有任何一个能授权的身份。
package dbprep

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// dbTarget 从连接串里拆出来的目标信息。
type dbTarget struct {
	URL      string
	User     string
	Password string
	DBName   string
	Host     string
	Port     string
}

// safeIdent 库名/用户名只允许这些字符。
//
// 它们会被拼进 SQL（标识符不能用参数占位符），所以宁可拒绝也不猜：
// 命中不了的名字直接让人去手工执行，比拼出一条谁也没预料到的语句强。
var safeIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*$`)

// Target 目标库信息，从连接串拆出来。
type Target = dbTarget

// Ensure 让数据库可用：探测 → 需要时用手上能用的特权身份修 → 再探测确认。
//
// superDSN 为空时只走"本机 postgres 超级用户"那条（要求 root）。
// 返回 (是否本来就好的, error)。error 非空表示修不好，调用方决定是停还是继续。
func Ensure(ctx context.Context, appDSN, superDSN string, log func(string, ...any)) (bool, error) {
	if log == nil {
		log = func(string, ...any) {}
	}
	t, err := parseTarget(appDSN)
	if err != nil {
		return false, fmt.Errorf("解析数据库连接串: %w", err)
	}
	state, detail := probe(ctx, t)
	if state == dbReady {
		return true, nil
	}
	if state == dbUnreachable {
		return false, fmt.Errorf("连不上数据库: %s", detail)
	}

	log("[DB] %s，正在尝试自动修复（建库/建用户/补建表权限）", stateText(state))
	if err := applyFix(ctx, t, state, superDSN, log); err != nil {
		return false, err
	}
	if state2, d2 := probe(ctx, t); state2 != dbReady {
		return false, fmt.Errorf("修复后仍不可用: %s%s", stateText(state2), d2)
	}
	log("[DB] 数据库已就绪")
	return false, nil
}

func stateText(s dbState) string {
	switch s {
	case dbNoSchemaPriv:
		return "数据库用户不能在 public 模式建表（PostgreSQL 15+ 的默认）"
	case dbMissingDB:
		return "数据库不存在"
	case dbMissingRole:
		return "数据库用户不存在或口令不对"
	case dbUnreachable:
		return "连不上数据库"
	}
	return "数据库已就绪"
}

// Check 只探测不改动。ready=false 时 error 说明是哪种不可用。
func Check(ctx context.Context, appDSN string) (bool, error) {
	t, err := parseTarget(appDSN)
	if err != nil {
		return false, fmt.Errorf("解析数据库连接串: %w", err)
	}
	state, detail := probe(ctx, t)
	if state == dbReady {
		return true, nil
	}
	if detail != "" {
		return false, fmt.Errorf("%s：%s", stateText(state), detail)
	}
	return false, fmt.Errorf("%s", stateText(state))
}

// Manual 返回手工修复命令（自动修不了时给人看）。
func Manual(appDSN string) string {
	t, err := parseTarget(appDSN)
	if err != nil {
		return ""
	}
	return manualText(t)
}

type dbState int

const (
	dbReady dbState = iota
	dbUnreachable
	dbMissingDB
	dbMissingRole
	dbNoSchemaPriv
)

// probe 用程序自己的凭据看一眼：连得上吗？能建表吗？
func probe(ctx context.Context, t dbTarget) (dbState, string) {
	conn, err := pgx.Connect(ctx, t.URL)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "SQLSTATE 3D000"): // database does not exist
			return dbMissingDB, msg
		case strings.Contains(msg, "SQLSTATE 28P01"), strings.Contains(msg, "SQLSTATE 28000"):
			return dbMissingRole, msg
		}
		return dbUnreachable, msg
	}
	defer conn.Close(ctx)

	// 只读判断，不去真的建一张表再删：建表本身可能因为别的原因失败，
	// 那会把"没权限"和"别的毛病"混成一个现象。
	var canCreate bool
	if err := conn.QueryRow(ctx,
		"SELECT has_schema_privilege(current_user, 'public', 'CREATE')").Scan(&canCreate); err != nil {
		return dbUnreachable, err.Error()
	}
	if !canCreate {
		return dbNoSchemaPriv, ""
	}
	return dbReady, ""
}

// fixStatements 按缺什么给什么。全部幂等，重复执行无害。
func fixStatements(t dbTarget, state dbState) []string {
	var out []string
	if state == dbMissingRole {
		out = append(out, fmt.Sprintf(
			`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %s) THEN CREATE ROLE %q LOGIN PASSWORD %s; END IF; END $$;`,
			quoteLiteral(t.User), t.User, quoteLiteral(t.Password)))
	}
	if state == dbMissingRole || state == dbMissingDB {
		// CREATE DATABASE 不能进 DO 块（不能在事务里跑），所以由调用方按"库已存在就跳过"处理。
		out = append(out, fmt.Sprintf(`CREATE DATABASE %q OWNER %q`, t.DBName, t.User))
	}
	return out
}

// applyFix 用手上能用的特权身份把缺的补上。
func applyFix(ctx context.Context, t dbTarget, state dbState, superDSN string, log func(string, ...any)) error {
	if !safeIdent.MatchString(t.User) || !safeIdent.MatchString(t.DBName) {
		// 标识符要拼进 SQL（不能用占位符），不匹配白名单就不猜。
		return fmt.Errorf("库名或用户名含特殊字符（%q / %q），不自动拼 SQL；请手工执行：\n%s",
			t.DBName, t.User, manualText(t))
	}

	// 库级语句（建角色/建库）连的是 postgres 库；模式级授权必须连目标库。
	pre := fixStatements(t, state)
	grant := fmt.Sprintf(`GRANT ALL ON DATABASE %q TO %q; GRANT USAGE, CREATE ON SCHEMA public TO %q;`,
		t.DBName, t.User, t.User)

	// 顺序：配置里给的超级用户连接串优先（明确的意图），否则试本机 postgres。
	if superDSN != "" {
		return applyViaDSN(ctx, superDSN, t, pre, grant, log)
	}
	return applyViaPsql(t, pre, grant, log)
}

// applyViaDSN 用给定的超级用户连接串执行。
func applyViaDSN(ctx context.Context, superDSN string, t dbTarget, pre []string, grant string, log func(string, ...any)) error {
	admin, err := pgx.Connect(ctx, superDSN)
	if err != nil {
		return fmt.Errorf("用超级用户连接串连接失败: %w", err)
	}
	defer admin.Close(ctx)
	for _, sql := range pre {
		log("[DB] 执行: %s", firstLine(sql))
		if _, err := admin.Exec(ctx, sql); err != nil {
			// 库已存在（42P04）不算错：这条命令本来就要能重复跑。
			if strings.Contains(err.Error(), "SQLSTATE 42P04") {
				continue
			}
			return fmt.Errorf("执行 %s 失败: %w", firstLine(sql), err)
		}
	}
	// 授权要连目标库
	u, err := url.Parse(superDSN)
	if err != nil {
		return fmt.Errorf("超级用户连接串格式不对: %w", err)
	}
	u.Path = "/" + t.DBName
	dbConn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return fmt.Errorf("用超级用户连接目标库 %s 失败: %w", t.DBName, err)
	}
	defer dbConn.Close(ctx)
	log("[DB] 执行: %s", firstLine(grant))
	if _, err := dbConn.Exec(ctx, grant); err != nil {
		return fmt.Errorf("授权失败: %w", err)
	}
	return nil
}

// applyViaPsql 用本机的 postgres 超级用户执行（面板装的 PostgreSQL 都是这个套路：
// unix 套接字 + peer 认证，postgres 这个系统用户不用口令就能进）。
//
// SQL 写进 0600 的临时文件再 -f 执行，不放在命令行上：建角色那条带明文口令，
// 命令行会出现在 ps 输出里，同机的任何账号都看得到。
func applyViaPsql(t dbTarget, pre []string, grant string, log func(string, ...any)) error {
	// 两个前提缺一不可：本机有 psql（面板装的 PostgreSQL 不在 PATH 里也会被找到），
	// 且进程是 root（才能 su 成 postgres 走 peer 认证）。
	// 缺哪个都给同一段"三选一"，因为对使用者来说要做的决定是同一个。
	psql := findPsql()
	if psql == "" || os.Geteuid() != 0 {
		missing := "进程不是 root（用不了本机的 postgres 超级用户）"
		if psql == "" {
			missing = "本机找不到 psql（数据库多半不在这台机器上）"
		}
		return fmt.Errorf(`自动修复需要一个有授权能力的身份，现在一个都没有：%s，配置里也没有 APP_DATABASE_SUPERUSER_URL。

任选其一：
  1) 在 %s 里加一行（程序用完会自己删掉它）：
       APP_DATABASE_SUPERUSER_URL=postgres://postgres:超级用户口令@%s:%s/postgres
  2) 用 root 执行一次（最省事）：
       %s
  3) 手工执行：%s`, missing, configFileHint(), t.Host, t.Port, InitDBCommand(), manualText(t))
	}

	run := func(db string, sql string) error {
		f, err := os.CreateTemp("", "smart-initdb-*.sql")
		if err != nil {
			return fmt.Errorf("建临时文件失败: %w", err)
		}
		defer os.Remove(f.Name())
		_ = f.Chmod(0o600)
		if _, err := f.WriteString(sql + "\n"); err != nil {
			f.Close()
			return fmt.Errorf("写临时文件失败: %w", err)
		}
		f.Close()
		// 让 postgres 用户读得到这个临时文件
		_ = os.Chmod(f.Name(), 0o644)
		cmd := exec.Command("su", "-s", "/bin/sh", "postgres", "-c",
			fmt.Sprintf("%s -v ON_ERROR_STOP=1 -d %s -f %s", psql, db, f.Name()))
		out, err := cmd.CombinedOutput()
		msg := strings.TrimSpace(string(out))
		if err != nil {
			// 库已存在是可接受的重复执行
			if strings.Contains(msg, "already exists") {
				return nil
			}
			return fmt.Errorf("%w: %s", err, msg)
		}
		if msg != "" {
			log("[DB] %s", strings.ReplaceAll(msg, "\n", " / "))
		}
		return nil
	}

	for _, sql := range pre {
		log("[DB] 执行: %s", firstLine(sql))
		if err := run("postgres", sql); err != nil {
			return err
		}
	}
	log("[DB] 执行: %s", firstLine(grant))
	return run(t.DBName, grant)
}

// lookPath / executable 测试里替换。
var (
	lookPath   = exec.LookPath
	executable = os.Executable
)

// findPsql 找 psql：PATH 里没有时翻几个常见安装位置（面板装的多半不在 PATH）。
func findPsql() string {
	if p, err := lookPath("psql"); err == nil {
		return p
	}
	globs := []string{
		"/www/server/pgsql/bin/psql",     // 宝塔
		"/usr/pgsql-*/bin/psql",          // RHEL 系官方包
		"/usr/lib/postgresql/*/bin/psql", // Debian 系
		"/opt/pgsql*/bin/psql",
	}
	for _, g := range globs {
		if m, _ := globPsql(g); len(m) > 0 {
			return m[len(m)-1] // 有多个版本时取最新的那个
		}
	}
	return ""
}

var globPsql = filepath.Glob

// PsqlCommand 给人敲的 psql：PATH 里有就写 psql，没有就写找到的全路径。
// 宝塔装的 PostgreSQL 在 /www/server/pgsql/bin/psql、不在 PATH 里，照着
// 「sudo -u postgres psql …」敲只会得到 command not found（2026-10-26 客户实测）。
func PsqlCommand() string {
	if _, err := lookPath("psql"); err == nil {
		return "psql"
	}
	if p := findPsql(); p != "" {
		return p
	}
	return "psql"
}

// InitDBCommand 能直接复制执行的修复命令：cd 到程序所在目录再跑 initdb。
// 配置文件不在程序旁边时带上 -c（-c 要写在子命令前面）。
// 只写「smart initdb」的话，程序不在 PATH 里、也不知道该 cd 到哪，客户照着敲不出来。
func InitDBCommand() string {
	exe, err := executable()
	if err != nil || exe == "" {
		return "./smart initdb"
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir, name := filepath.Dir(exe), filepath.Base(exe)
	cmd := "cd " + shellQuote(dir) + " && ./" + name
	if f := configFileHint(); filepath.IsAbs(f) && f != filepath.Join(dir, "smart.conf") {
		cmd += " -c " + shellQuote(f)
	}
	return cmd + " initdb"
}

// shellQuote 路径里有空格之类时加单引号，普通路径原样（复制出来好看）。
func shellQuote(s string) string {
	if regexp.MustCompile(`^[A-Za-z0-9_./-]+$`).MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// manualText 自动修不了时，给出能直接粘贴的命令。
func manualText(t dbTarget) string {
	psql := PsqlCommand()
	return fmt.Sprintf(`
用超级用户执行（库名/用户名按你的实际值）：

  sudo -u postgres %[6]s -c 'CREATE ROLE "%[1]s" LOGIN PASSWORD ''你的密码'';'      -- 用户不存在时
  sudo -u postgres %[6]s -c 'CREATE DATABASE "%[2]s" OWNER "%[3]s";'                   -- 库不存在时
  sudo -u postgres %[6]s -d "%[4]s" -c 'GRANT USAGE, CREATE ON SCHEMA public TO "%[5]s";'

最后那条是关键：PostgreSQL 15 起 public 模式不再允许普通用户建表，
而面板建库通常只给了库级 GRANT ALL ON DATABASE，不含模式级的建表权限。
`, t.User, t.DBName, t.User, t.DBName, t.User, psql)
}

// configFileHint 配置文件路径，只为把提示写得具体一点。
var configFileHint = func() string { return "smart.conf" }

// SetConfigFileHint 由主程序注入实际读到的配置文件路径。
func SetConfigFileHint(f func() string) {
	if f != nil {
		configFileHint = f
	}
}

func parseTarget(dsn string) (dbTarget, error) {
	if strings.TrimSpace(dsn) == "" {
		return dbTarget{}, fmt.Errorf("为空")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return dbTarget{}, err
	}
	t := dbTarget{URL: dsn, DBName: strings.TrimPrefix(u.Path, "/"), Host: u.Hostname(), Port: u.Port()}
	if u.User != nil {
		t.User = u.User.Username()
		t.Password, _ = u.User.Password()
	}
	if t.Port == "" {
		t.Port = "5432"
	}
	if t.DBName == "" {
		return t, fmt.Errorf("连接串里没有库名")
	}
	return t, nil
}

// quoteLiteral 按 SQL 字符串字面量转义（口令里可能有单引号）。
func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

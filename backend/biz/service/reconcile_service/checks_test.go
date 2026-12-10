package reconcile_service

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// 对账接口的违规行数必须与 make reconcile 一致：每项 CountSQL 必须就是 docs/finance_reconcile.sql 里那条 SELECT。
// 脚本改了（加检查、改条件）这里没跟上，就会在这儿变红。
func TestCountSQLMatchesScript(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/finance_reconcile.sql")
	if err != nil {
		t.Fatalf("读对账脚本: %v", err)
	}
	var stmts []string
	var cur strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "\\") { // psql 元命令（\pset、\echo）
			continue
		}
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		cur.WriteString(line)
		cur.WriteString("\n")
		if strings.HasSuffix(strings.TrimSpace(line), ";") {
			if s := norm(strings.TrimSuffix(strings.TrimSpace(cur.String()), ";")); s != "" {
				stmts = append(stmts, s)
			}
			cur.Reset()
		}
	}
	if len(stmts) != len(Checks) {
		t.Fatalf("脚本里有 %d 条检查，接口里有 %d 项：脚本加了或删了检查，checks.go 要跟着改", len(stmts), len(Checks))
	}
	for i, c := range Checks {
		if norm(c.CountSQL) != stmts[i] {
			t.Errorf("检查%d 与脚本不一致\n接口: %s\n脚本: %s", c.No, norm(c.CountSQL), stmts[i])
		}
		if !strings.Contains(stmts[i], "'"+c.Name+"'") {
			t.Errorf("检查%d 的名称 %q 与脚本输出的 check_name 不一致", c.No, c.Name)
		}
	}
}

// 明细查询必须带上与违规行数同一个 WHERE 条件（去掉空白比较）。
func TestDetailSQLSharesPredicate(t *testing.T) {
	re := regexp.MustCompile(`(?s)WHERE (.*)$`)
	for _, c := range Checks {
		m := re.FindStringSubmatch(norm(c.CountSQL))
		if m == nil {
			t.Fatalf("检查%d 的 CountSQL 没有 WHERE", c.No)
		}
		if !strings.Contains(norm(c.DetailSQL), "WHERE "+m[1]+" ORDER BY") {
			t.Errorf("检查%d 的明细查询没有用同一个条件:\n%s", c.No, m[1])
		}
		if !strings.Contains(c.DetailSQL, "LIMIT $1") {
			t.Errorf("检查%d 的明细查询要带 LIMIT $1", c.No)
		}
	}
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

// 给财务人员看的标题和说明是白话：不出现表名、字段名、英文标识；技术细节在 Technical 里。
func TestPlainLanguageText(t *testing.T) {
	tech := regexp.MustCompile(`[a-z]+_[a-z_]+|[A-Za-z]{3,}`)
	for _, c := range Checks {
		if c.Title == "" || c.Description == "" {
			t.Errorf("检查%d 缺白话标题或说明", c.No)
		}
		if m := tech.FindString(c.Title + c.Description); m != "" {
			t.Errorf("检查%d 的白话文案里出现了技术词 %q", c.No, m)
		}
		if len(c.Technical.Tables) == 0 || c.Technical.Rule == "" || c.Technical.CheckName != c.Name {
			t.Errorf("检查%d 的技术细节不全: %+v", c.No, c.Technical)
		}
	}
	// 老记录（summary 里没有标题）读出来也带上当前文案
	r := CheckResult{No: 3, Violations: 2}
	r.fillText()
	if r.Title != "余额变动方向和类型不符" || r.Technical == nil || r.Violations != 2 {
		t.Fatalf("按编号补文案: %+v", r)
	}
}

package setup

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
)

// 数据库缺表（主人 Q72）：后台首页的部署自检里给一条红色提示「请先运行 smart migrate」，放在最前面；
// 不缺就没有这一条。
func TestDeployIssuesMissingTables(t *testing.T) {
	ctx := context.Background()
	t.Cleanup(func() { globals.SetMissingTablesForTest(nil) })

	globals.SetMissingTablesForTest(nil)
	for _, it := range deployIssues(ctx) {
		if it.Key == DeployIssueMissingTables {
			t.Fatalf("不缺表时不该有这一条: %+v", it)
		}
	}

	globals.SetMissingTablesForTest([]string{"public.domain_tasks", "public.mail_tasks"})
	out := deployIssues(ctx)
	if len(out) == 0 || out[0].Key != DeployIssueMissingTables {
		t.Fatalf("缺表那条应排在最前面: %+v", out)
	}
	it := out[0]
	if it.Level != "error" || it.Count != 2 || it.Fix != "./smart migrate" ||
		!strings.Contains(it.Title, "请先运行 smart migrate") ||
		!strings.Contains(it.Detail, "缺 2 张表") || !strings.Contains(it.Detail, "domain_tasks、mail_tasks") ||
		!strings.Contains(it.Detail, "APP_DATABASE_AUTO_MIGRATE") {
		t.Fatalf("提示要醒目（error）、写清缺几张哪几张、给能复制的命令: %+v", it)
	}
}

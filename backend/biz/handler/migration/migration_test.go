package migration

// 需要真实数据库（APP_DATABASE_URL），连不上就跳过。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

func TestMain(m *testing.M) {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = os.Chdir(dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	os.Exit(m.Run())
}

type jobReply struct {
	Code    int    `json:"code"`
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Status   string `json:"status"`
		Error    string `json:"error"`
		Rollback struct {
			Allowed    bool   `json:"allowed"`
			ReasonCode string `json:"reason_code"`
			Reason     string `json:"reason"`
			Blockers   []struct {
				Kind    string   `json:"kind"`
				Title   string   `json:"title"`
				Count   int      `json:"count"`
				Samples []string `json:"samples"`
			} `json:"blockers"`
		} `json:"rollback"`
		Deleted map[string]int `json:"deleted"`
		Kept    map[string]int `json:"kept"`
	} `json:"data"`
}

func callJob(t *testing.T, h app.HandlerFunc, id int64) jobReply {
	t.Helper()
	c := app.NewContext(1)
	c.Params = param.Params{{Key: "id", Value: strconv.FormatInt(id, 10)}}
	h(errdetail.With(context.Background()), c)
	var r jobReply
	if err := sonic.Unmarshal(c.Response.Body(), &r); err != nil {
		t.Fatalf("应答不是 JSON: %s", c.Response.Body())
	}
	return r
}

// 详情接口告诉前端能不能撤回、为什么；撤回被拒时把同样的结论带回来，前端不用再查一次。
func TestRollbackVerdictInResponses(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx, pool := context.Background(), globals.DB.Pool
	sys := fmt.Sprintf("h%d", time.Now().UnixNano()%1e9)
	var job, uid, tid int64
	scan := func(dst *int64, sql string, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	scan(&job, `INSERT INTO migration_jobs (source_system, status) VALUES ($1, 'succeeded') RETURNING id`, sys)
	scan(&uid, `INSERT INTO users (username, password, status, permission, extra) VALUES ($1, 'x', 1, 2, jsonb_build_object('source', $2::text)) RETURNING id`, sys, sys)
	scan(&tid, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, sys)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM orders WHERE tenant_id = $1`, `DELETE FROM tenants WHERE id = $1`} {
			_, _ = pool.Exec(ctx, q, tid)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
		_, _ = pool.Exec(ctx, `DELETE FROM migration_links WHERE job_id = $1`, job)
		_, _ = pool.Exec(ctx, `DELETE FROM migration_jobs WHERE id = $1`, job)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind) VALUES ($1, $2, 'client', 1, 'tenants', $3, 'created')`, job, sys, tid); err != nil {
		t.Fatal(err)
	}

	if r := callJob(t, GetJob, job); !r.Success || !r.Data.Rollback.Allowed || r.Data.Rollback.Reason != "" {
		t.Errorf("没有新数据时详情应当说能撤回：%+v", r)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'new', 0)`, tid, "O"+sys); err != nil {
		t.Fatal(err)
	}
	d := callJob(t, GetJob, job)
	if d.Data.Rollback.Allowed || d.Data.Rollback.ReasonCode != "new_data" || len(d.Data.Rollback.Blockers) != 1 || d.Data.Rollback.Blockers[0].Kind != "order" ||
		!strings.Contains(d.Data.Rollback.Blockers[0].Samples[0], "O"+sys) {
		t.Errorf("有新订单时详情应当说撤不回并列出订单：%+v", d.Data.Rollback)
	}
	r := callJob(t, Rollback, job)
	if r.Success || r.Code != code.MigrationRollbackFailed || !strings.Contains(r.Message, r.Data.Rollback.Reason) || r.Data.Rollback.Reason != d.Data.Rollback.Reason || r.Data.Error == "" {
		t.Errorf("撤回被拒时文案和 data.rollback 应当和详情一致：%+v", r)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM orders WHERE tenant_id = $1`, tid); err != nil {
		t.Fatal(err)
	}
	if r := callJob(t, Rollback, job); !r.Success || r.Data.Deleted["tenants"] != 1 {
		t.Errorf("没有新数据应当撤回成功：%+v", r)
	}
	if r := callJob(t, GetJob, job); r.Data.Status != "rolled_back" || r.Data.Rollback.Allowed || r.Data.Rollback.ReasonCode != "rolled_back" {
		t.Errorf("撤回以后详情应当说已经撤回过：%+v", r)
	}
}

package membership

// 等级的商品折扣是「整份替换」：页面没取到数据时交上来的是空列表，原来的折扣不能就这么被清空。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

func TestSaveLevelDiscounts_EmptyNeedsConfirm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var levelID int64
	lv := 200 + int(time.Now().UnixNano()%30000)
	if err := pool.QueryRow(ctx, `INSERT INTO membership_levels (level, name) VALUES ($1, $2) RETURNING id`,
		lv, fmt.Sprintf("lvd_%d", lv)).Scan(&levelID); err != nil {
		t.Fatalf("建等级失败: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM level_product_discounts WHERE kind = 1 AND level_id = $1`, levelID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM membership_levels WHERE id = $1`, levelID)
	})
	save := func(body map[string]any) int {
		t.Helper()
		b, _ := sonic.Marshal(body)
		r := route.NewEngine(config.NewOptions(nil))
		r.PUT("/d", SaveLevelDiscounts)
		w := ut.PerformRequest(r, "PUT", "/d", &ut.Body{Body: bytes.NewReader(b), Len: len(b)}, ut.Header{Key: "Content-Type", Value: "application/json"})
		var resp struct {
			Code int `json:"code"`
		}
		_ = sonic.Unmarshal(w.Body.Bytes(), &resp)
		return resp.Code
	}
	count := func() int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM level_product_discounts WHERE kind = 1 AND level_id = $1`, levelID).Scan(&n)
		return n
	}
	two := []map[string]any{
		{"target_type": 2, "target_id": 900001, "discount": "0.9"},
		{"target_type": 2, "target_id": 900002, "discount": "0.8"},
	}

	// 原来就没有，交空的：放行
	if rc := save(map[string]any{"kind": 1, "level_id": levelID, "items": []any{}}); rc != code.MembershipSuccess {
		t.Fatalf("原来就没有折扣时交空的应当放行，得到 %d", rc)
	}
	// 对照：正常保存两条
	if rc := save(map[string]any{"kind": 1, "level_id": levelID, "items": two}); rc != code.MembershipSuccess || count() != 2 {
		t.Fatalf("对照：正常保存两条失败 %d，库里 %d 条", rc, count())
	}
	// 有两条，交空的、没带确认：拦下
	if rc := save(map[string]any{"kind": 1, "level_id": levelID, "items": []any{}}); rc != code.ReplaceToEmptyNeedsConfirm || count() != 2 {
		t.Fatalf("没带确认就交空列表应当拦下：返回 %d，库里剩 %d 条（原来 2 条）", rc, count())
	}
	// 带了确认：清空
	if rc := save(map[string]any{"kind": 1, "level_id": levelID, "items": []any{}, "confirm_empty": true}); rc != code.MembershipSuccess || count() != 0 {
		t.Fatalf("带了确认应当清空：返回 %d，剩 %d 条", rc, count())
	}
}

package admin_config_service

// 新增-7（2.6.3.1）：系统配置页「新建配置」后端必然失败——生成的 INSERT 没有主键 key 列（config 表的主键是
// 文本 key，不是自增 id），库里 key NOT NULL，一插就报错。连库测。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestCreateConfig_InsertsKey(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	key := fmt.Sprintf("fixtest.create_%d", time.Now().UnixNano())
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM config WHERE key = $1`, key) })

	group := "测试"
	_, rc := Get().CreateConfig(ctx, app.NewContext(0), &admin_config.CreateConfigReq{
		Key: key, Value: "42", Description: "新建配置回归", Title: "新建配置", Type: "text", ConfigGroup: &group})
	if rc != code.Success {
		t.Fatalf("新建配置应成功，得到 %d", rc)
	}
	var v, title string
	if err := pool.QueryRow(ctx, `SELECT value, title FROM config WHERE key = $1 AND deleted_at IS NULL`, key).Scan(&v, &title); err != nil {
		t.Fatalf("库里应有这一行（键 %s）：%v", key, err)
	}
	if v != "42" || title != "新建配置" {
		t.Errorf("写进去的值不对：value=%q title=%q", v, title)
	}
	// 同一个键再建一次：已存在，不能重复添加
	if _, rc := Get().CreateConfig(ctx, app.NewContext(0), &admin_config.CreateConfigReq{
		Key: key, Value: "43", Description: "重复", Title: "重复", Type: "text"}); rc != code.DBDuplicateKey {
		t.Errorf("同一个键再建一次应回 %d，得到 %d", code.DBDuplicateKey, rc)
	}
	// 删掉（软删）以后同名再建：删过的那一行还占着主键，也要能建
	if _, rc := Get().DeleteConfig(ctx, app.NewContext(0), &admin_config.DeleteConfigReq{Key: key}); rc != code.Success {
		t.Fatalf("删除应成功，得到 %d", rc)
	}
	if _, rc := Get().CreateConfig(ctx, app.NewContext(0), &admin_config.CreateConfigReq{
		Key: key, Value: "44", Description: "删后重建", Title: "删后重建", Type: "text"}); rc != code.Success {
		t.Fatalf("删掉以后同名再建应成功，得到 %d", rc)
	}
	if err := pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1 AND deleted_at IS NULL`, key).Scan(&v); err != nil || v != "44" {
		t.Errorf("删后重建的值应是 44：%q %v", v, err)
	}
}

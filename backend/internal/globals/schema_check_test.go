package globals

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/postgres/migrate"
)

type metaEntity struct{ m *migrate.TableMeta }

func (e metaEntity) TableMeta() *migrate.TableMeta { return e.m }

func tbl(schema, name string) migrate.Entity {
	return metaEntity{&migrate.TableMeta{Schema: schema, Name: name}}
}

// 启动查表（主人 Q72）：清单里有、库里没有的才算缺；虚拟表不算；没写 schema 的按 public；去重、排序。
func TestMissingFrom(t *testing.T) {
	entities := []migrate.Entity{
		tbl("public", "users"),
		tbl("public", "mail_tasks"),
		tbl("", "domain_tasks"),
		tbl("public", "mail_tasks"), // 同一张表登记两次只算一张
		metaEntity{&migrate.TableMeta{Schema: "public", Name: "v_report", IsVirtual: true}},
		metaEntity{nil},
	}
	have := map[string]bool{"public.users": true}
	got := missingFrom(entities, have)
	want := []string{"public.domain_tasks", "public.mail_tasks"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("缺表清单: %v，想要 %v", got, want)
	}
	if got := missingFrom(entities[:1], have); len(got) != 0 {
		t.Fatalf("都在时应为空: %v", got)
	}
}

func TestSchemaHint(t *testing.T) {
	if SchemaHint(nil) != "" {
		t.Fatal("不缺表时没有提示")
	}
	h := SchemaHint([]string{"public.domain_tasks", "public.mail_tasks"})
	if !strings.Contains(h, "缺 2 张表") || !strings.Contains(h, "domain_tasks、mail_tasks") || strings.Contains(h, "public.") {
		t.Fatalf("提示应写清几张、哪几张（不带 public. 前缀）: %q", h)
	}
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, fmt.Sprintf("public.t%02d", i))
	}
	if h := SchemaHint(many); !strings.Contains(h, "缺 20 张表") || !strings.Contains(h, "t11等") || strings.Contains(h, "t12") {
		t.Fatalf("太多时只列前 12 张加「等」: %q", h)
	}
	if !strings.Contains(SchemaFix, "smart migrate") || SchemaFixCommand != "./smart migrate" {
		t.Fatal("怎么办里要有 smart migrate")
	}
}

// 真库：缺的表能查出来；建上以后再问就没了（管理员跑完 smart migrate 不用重启，后台提示自己消失）。
// 需要 APP_DATABASE_URL 指向测试库；连不上就跳过。
func TestCheckSchemaAgainstDB(t *testing.T) {
	if err := Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	probe := fmt.Sprintf("q72_probe_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = DB.Pool.Exec(context.Background(), `DROP TABLE IF EXISTS `+probe)
		SetMissingTablesForTest(nil)
	})
	entities := []migrate.Entity{tbl("public", "users"), tbl("public", probe)}
	missing, err := CheckSchema(ctx, DB.Pool, entities)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(missing, []string{"public." + probe}) {
		t.Fatalf("应只缺 %s: %v", probe, missing)
	}
	if got := MissingTables(ctx); len(got) != 1 {
		t.Fatalf("还没建表时仍然缺: %v", got)
	}
	if _, err := DB.Pool.Exec(ctx, `CREATE TABLE `+probe+` (id bigint)`); err != nil {
		t.Fatal(err)
	}
	if got := MissingTables(ctx); len(got) != 0 {
		t.Fatalf("建上以后再问就不缺了: %v", got)
	}
	// 启动时就不缺的，不再去查库
	SetMissingTablesForTest(nil)
	if got := MissingTables(ctx); got != nil {
		t.Fatalf("不缺表时应为空: %v", got)
	}
}

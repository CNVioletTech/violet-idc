package app

import (
	"testing"

	"Printf/backend_template/biz/model/entity"
)

// 2.6.2.0 及以前，域名、企业邮箱、访问密钥策略、实例过户这四组表的实体登记在只有商业版才编译的模块文件里，
// 所以老社区版的库里没有它们。2.6.3.0 起这些模块都在开源核心里：不管带不带 paidplugins 标签，
// 迁移清单（smart migrate / 自动迁移建表用的那一份）都必须包含这四组表，老社区库升级后才会被建出来。
func TestMigrationCoversFormerlyCommercialTables(t *testing.T) {
	have := map[string]bool{}
	for _, e := range FullMigrationEntities() {
		if m := e.TableMeta(); m != nil {
			have[m.Name] = true
		}
	}
	var want []string
	for _, e := range entity.DomainMigrationEntities() {
		want = append(want, e.TableMeta().Name)
	}
	if len(want) < 7 {
		t.Fatalf("域名应有 7 张表，实体清单只有 %d 张: %v", len(want), want)
	}
	mail := 0
	for _, e := range entity.MailMigrationEntities() {
		want = append(want, e.TableMeta().Name)
		mail++
	}
	if mail < 5 {
		t.Fatalf("企业邮箱应有 5 张表，实体清单只有 %d 张", mail)
	}
	want = append(want, (&entity.ApiKeyPolicy{}).TableMeta().Name, (&entity.InstanceTransfer{}).TableMeta().Name)
	for _, name := range want {
		if !have[name] {
			t.Errorf("迁移清单里没有表 %s：老社区库升级后不会建它", name)
		}
	}
	for _, name := range []string{"domain_suffixes", "api_key_policies", "instance_transfers"} {
		if !have[name] {
			t.Errorf("迁移清单里没有表 %s", name)
		}
	}
}

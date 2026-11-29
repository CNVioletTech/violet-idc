package service_instance_service

import (
	"regexp"
	"testing"

	"Printf/backend_template/biz/model/entity"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func TestNewInstanceNo(t *testing.T) {
	re := regexp.MustCompile(`^INS[0-9]{10,20}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		n := NewInstanceNo()
		if !re.MatchString(n) || seen[n] {
			t.Fatalf("实例编号应为 INS+数字且唯一: %q", n)
		}
		seen[n] = true
	}
}

func TestInstanceNoOf(t *testing.T) {
	newSI := &entity.ServiceInstance{Name: "E2E 主机-20260830", Identifier: zeronull.Text("INS1788000000")}
	if got := InstanceNoOf(newSI); got != "INS1788000000" {
		t.Fatalf("新实例应传 INS 编号，得到 %q", got)
	}
	legacy := &entity.ServiceInstance{Name: "E2E 主机-20260830", Identifier: zeronull.Text("vm-123")}
	if got := InstanceNoOf(legacy); got != "E2E 主机-20260830" {
		t.Fatalf("存量实例 identifier 是渠道 id，应退回 Name，得到 %q", got)
	}
	empty := &entity.ServiceInstance{Name: "x"}
	if got := InstanceNoOf(empty); got != "x" {
		t.Fatalf("identifier 为空应退回 Name，得到 %q", got)
	}
}

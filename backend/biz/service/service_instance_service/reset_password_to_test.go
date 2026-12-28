package service_instance_service

// #127：重置密码可以指定新密码；成功后新密码加密存回主机资料（以前不存，给下游看的一直是旧密码）。
// 假渠道不连任何上游。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/crypto"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const setPwFakeName = "fusetpassword"

type setPwFake struct{ chanFake }

var setPwFakeState struct {
	got  []string // 渠道收到的密码
	own  string   // 非空 = 渠道不用给的，自己换成这个
	fail bool
}

func (*setPwFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: setPwFakeName, Type: plugin.TypeProvisioner, Title: "改密码测试", Version: "0"}
}
func (*setPwFake) WithConfig(map[string]string) plugin.Plugin { return &setPwFake{} }
func (p *setPwFake) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	return p.SetPassword(ctx, ref, "Random12345")
}
func (*setPwFake) SetPassword(_ context.Context, _ plugin.ResourceRef, pw string) (string, error) {
	setPwFakeState.got = append(setPwFakeState.got, pw)
	if setPwFakeState.fail {
		return "", errors.New(`http 500 {"password":"` + pw + `","msg":"boom"}`)
	}
	if setPwFakeState.own != "" {
		return setPwFakeState.own, nil
	}
	return pw, nil
}

func init() { plugin.Register(&setPwFake{}) }

func TestValidVMPassword(t *testing.T) {
	for pw, want := range map[string]bool{
		"K0abCD12xyz": true, "K0ABCD12XYZ": true, // 魔方下游页面自动生成的样子
		"Abc!@#*_-+=.123": true, "a1234567": true, strings.Repeat("a1", 16): true,
		"":        false,
		"Abc1234": false, strings.Repeat("a1", 16) + "b": false, // 太短、太长
		"12345678": false, "abcdefgh": false, // 只有数字、只有字母
		"-abc12345": false, "/abc12345": false, ".abc12345": false, // 不以字母数字开头
		"abc 12345": false, "abc'12345": false, "abc\"12345": false, "abc$12345": false, "abc`12345": false,
		"abc;12345": false, "abc\n12345": false, "密码abc12345": false,
	} {
		if got := ValidVMPassword(pw); got != want {
			t.Errorf("ValidVMPassword(%q) = %v，应为 %v", pw, got, want)
		}
	}
}

func TestResetVMPasswordTo(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(setPwFakeName)
	if globals.RealKycCipher == nil {
		c, err := crypto.NewCipher("AES-256-CFB", strings.Repeat("k", 32), strings.Repeat("v", 16))
		if err != nil {
			t.Fatal(err)
		}
		globals.RealKycCipher = c
		defer func() { globals.RealKycCipher = nil }()
	}
	var logs bytes.Buffer
	hlog.SetOutput(&logs)
	defer hlog.SetOutput(os.Stderr)
	setPwFakeState.got, setPwFakeState.own, setPwFakeState.fail = nil, "", false

	si := f.buyActive(f.product(setPwFakeName, 0))
	reload := func() *entity.ServiceInstance {
		t.Helper()
		got := repo.NewServiceInstanceRepo().FindByID(f.ctx, si.Id)
		if got == nil {
			t.Fatal("实例没了")
		}
		return got
	}
	stored := func() string { s, _ := HostCredentials(f.ctx, reload())["password"].(string); return s }
	initial := func() string { // 客户在实例详情里看到的那份
		m, _ := any(reload().Extra).(map[string]any)
		clone, _ := deepCloneJSON(m, 0).(map[string]any)
		revealAccessInfo(clone)
		a, _ := clone["access"].(map[string]any)
		s, _ := a["password"].(string)
		return s
	}

	const pw = "Want0Pass12"
	got, rc := ResetVMPasswordTo(f.ctx, reload(), pw)
	if rc != code.Success || got != pw || stored() != pw || initial() != pw {
		t.Fatalf("指定密码：rc=%d 返回 %q 主机资料 %q 实例详情 %q", rc, got, stored(), initial())
	}
	var enc, extra string
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT h.password_enc, s.extra::text FROM service_instance_hosts h
		JOIN service_instances s ON s.id = h.service_instance_id WHERE s.id = $1`, si.Id).Scan(&enc, &extra); err != nil {
		t.Fatal(err)
	}
	if enc == "" || strings.Contains(enc, pw) || strings.Contains(extra, pw) {
		t.Fatalf("库里应只有密文：host=%q extra=%s", enc, extra)
	}

	// 随机生成的也要存；上游换了密码，存上游的
	if got, rc = ResetVMPassword(f.ctx, reload()); rc != code.Success || got != "Random12345" || stored() != got {
		t.Fatalf("随机密码：rc=%d 返回 %q 存的 %q", rc, got, stored())
	}
	setPwFakeState.own = "UpstreamOwn1"
	if got, rc = ResetVMPasswordTo(f.ctx, reload(), pw); rc != code.Success || got != "UpstreamOwn1" || stored() != got {
		t.Fatalf("上游换密码：rc=%d 返回 %q 存的 %q", rc, got, stored())
	}

	// 不合规：不发给渠道，存的不变
	n := len(setPwFakeState.got)
	if _, rc = ResetVMPasswordTo(f.ctx, reload(), "short1"); rc != code.VMPasswordInvalid || len(setPwFakeState.got) != n {
		t.Fatalf("不合规应直接拒：rc=%d 渠道收到 %d 次", rc, len(setPwFakeState.got)-n)
	}

	// 渠道报错把密码原样带回来：存的不变，日志和给客户看的原话里都不能有
	setPwFakeState.fail = true
	slotCtx, slot := WithChannelErr(f.ctx)
	if _, rc = ResetVMPasswordTo(slotCtx, reload(), pw); rc != code.VMOpFailed || stored() != "UpstreamOwn1" {
		t.Fatalf("渠道失败：rc=%d 存的 %q", rc, stored())
	}
	if txt := slot.Text(); !strings.Contains(txt, "boom") || strings.Contains(txt, pw) {
		t.Fatalf("渠道原话应保留但不带密码：%q", txt)
	}
	if strings.Contains(logs.String(), pw) || strings.Contains(logs.String(), "UpstreamOwn1") {
		t.Fatalf("日志里有明文密码：%s", logs.String())
	}

	// 没有主机行的老实例：只改 extra，不建主机行
	setPwFakeState.fail, setPwFakeState.own = false, ""
	f.exec(`DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, si.Id)
	if _, rc = ResetVMPasswordTo(f.ctx, reload(), pw); rc != code.Success || stored() != pw || GetHost(f.ctx, si.Id) != nil {
		t.Fatalf("老实例：rc=%d 存的 %q 有没有建行 %v", rc, stored(), GetHost(f.ctx, si.Id) != nil)
	}
}

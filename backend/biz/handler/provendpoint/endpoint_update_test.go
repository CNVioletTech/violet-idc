package provendpoint

// 安全检查第 4 条：修改接入点时，库里的密钥照样沿用——把地址改成别人的服务器、密钥留掩码，保存以后定时探测
// 就会带着库里的密钥去连新地址。现在和「测试连接」同一条规则：非密钥项改了、密钥却回传掩码（或干脆没传），
// 回 72916 要求重新填写密钥，什么都不改。两个版本都跑（用 PVE 插件：api_url、token_id 普通项，token_secret 密钥）。

import (
	"context"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	_ "Printf/backend_template/plugins/provisioner"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

func TestUpdateRequiresSecretReentryWhenAddressChanges(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	cfg := `{"api_url": "https://203.0.113.10:8006", "token_id": "root@pam!smart", "token_secret": "STORED-SECRET"}`
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled, created_at, updated_at)
		VALUES ('proxmox', $1, $2::jsonb, false, NOW(), NOW()) RETURNING id`, "upd-secret-"+strconv.FormatInt(time.Now().UnixNano(), 10), cfg).Scan(&id); err != nil {
		t.Skipf("skip: 建接入点失败: %v", err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM provisioner_endpoints WHERE id = $1`, id)
	})

	update := func(body map[string]any) int {
		t.Helper()
		raw, _ := sonic.Marshal(body)
		c := app.NewContext(0)
		c.Params = param.Params{{Key: "id", Value: strconv.FormatInt(id, 10)}}
		c.Request.SetBody(raw)
		Update(ctx, c)
		var r struct {
			Code int `json:"code"`
		}
		_ = sonic.Unmarshal(c.Response.Body(), &r)
		return r.Code
	}
	stored := func() map[string]string {
		var raw string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT config::text FROM provisioner_endpoints WHERE id = $1`, id).Scan(&raw)
		m := map[string]string{}
		_ = sonic.UnmarshalString(raw, &m)
		return m
	}

	// 改了地址、密钥回传掩码：要求重新填写，什么都不改
	if c := update(map[string]any{"config": map[string]string{"api_url": "https://198.51.100.66:8006", "token_id": "root@pam!smart", "token_secret": maskValue}}); c != code.EndpointSecretReentry {
		t.Fatalf("改了地址、密钥留掩码应回 %d，得到 %d", code.EndpointSecretReentry, c)
	}
	// 改了地址、密钥键干脆不传：同样要求重新填写（不能沿用库里的密钥）
	if c := update(map[string]any{"config": map[string]string{"api_url": "https://198.51.100.66:8006"}}); c != code.EndpointSecretReentry {
		t.Fatalf("改了地址、没传密钥应回 %d，得到 %d", code.EndpointSecretReentry, c)
	}
	if m := stored(); m["api_url"] != "https://203.0.113.10:8006" || m["token_secret"] != "STORED-SECRET" {
		t.Fatalf("被拒的保存不能改库里的配置，得到 %v", m)
	}

	// 只改标题 / 配置没改、密钥留掩码：照旧沿用库里的密钥
	if c := update(map[string]any{"title": "改个名字"}); !code.IsSuccess(c) {
		t.Fatalf("只改标题应成功，得到 %d", c)
	}
	if c := update(map[string]any{"config": map[string]string{"api_url": "https://203.0.113.10:8006", "token_id": "root@pam!smart", "token_secret": maskValue, "insecure_tls": "no"}}); !code.IsSuccess(c) {
		t.Fatalf("配置没改（库里没存的「跳过证书校验」回传的是默认值）、密钥留掩码应成功，得到 %d", c)
	}
	if m := stored(); m["token_secret"] != "STORED-SECRET" {
		t.Fatalf("配置没改时应沿用库里的密钥，得到 %v", m)
	}

	// 改了地址并重新填了密钥：按新填的保存
	if c := update(map[string]any{"config": map[string]string{"api_url": "https://198.51.100.66:8006", "token_id": "root@pam!smart", "token_secret": "NEW-SECRET"}}); !code.IsSuccess(c) {
		t.Fatalf("改了地址并重填密钥应成功，得到 %d", c)
	}
	if m := stored(); m["api_url"] != "https://198.51.100.66:8006" || m["token_secret"] != "NEW-SECRET" {
		t.Fatalf("应按新填的保存，得到 %v", m)
	}
}

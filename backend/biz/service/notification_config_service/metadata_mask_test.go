package notification_config_service

import (
	"strings"
	"testing"

	"github.com/bytedance/sonic"
)

func parseMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := sonic.UnmarshalString(raw, &m); err != nil {
		t.Fatalf("解析 %q: %v", raw, err)
	}
	return m
}

// 密钥类键必须掩掉，非密钥字段必须原样保留（掩过头会让配置页没法用）。
func TestMaskMetadata(t *testing.T) {
	raw := `{"host":"smtp.example.com","port":465,"username":"ops@x.com",` +
		`"password":"p@ss","access_key_secret":"AKS","webhook":"https://oapi/robot?access_token=abc",` +
		`"empty_token":"","from_name":"运维"}`
	m := parseMap(t, maskMetadata(raw))

	for _, k := range []string{"password", "access_key_secret", "webhook"} {
		if m[k] != secretPlaceholder {
			t.Errorf("%s 未被掩码: %v", k, m[k])
		}
	}
	if m["host"] != "smtp.example.com" || m["username"] != "ops@x.com" || m["from_name"] != "运维" {
		t.Errorf("非密钥字段被掩掉了: %v", m)
	}
	if m["port"] != float64(465) {
		t.Errorf("port = %v，非密钥数值不该被动", m["port"])
	}
	// 空串保持空串：写成 ****** 会让前端以为"已配置"而不去填它
	if m["empty_token"] != "" {
		t.Errorf("空密钥被写成了 %v", m["empty_token"])
	}
}

// 密钥类键下面挂的整棵子树都要掩：内层键名（ak/sk）看不出是密钥，父键已经说明了。
func TestMaskMetadataNested(t *testing.T) {
	m := parseMap(t, maskMetadata(`{"credentials":{"ak":"A","sk":"S"},"region":"cn-hz"}`))
	creds, ok := m["credentials"].(map[string]any)
	if !ok {
		t.Fatalf("credentials 结构变了: %v", m["credentials"])
	}
	if creds["ak"] != secretPlaceholder || creds["sk"] != secretPlaceholder {
		t.Errorf("嵌套密钥未掩码: %v", creds)
	}
	if m["region"] != "cn-hz" {
		t.Errorf("region 被掩掉了: %v", m["region"])
	}
}

// 不是 JSON 就整串掩掉：不认识的内容在这个字段里最可能就是某个密钥串。
func TestMaskMetadataNonJSON(t *testing.T) {
	if got := maskMetadata("not-json-at-all"); got != secretPlaceholder {
		t.Errorf("非 JSON metadata 未被掩码: %q", got)
	}
	if got := maskMetadata(""); got != "" {
		t.Errorf("空 metadata 不该被动: %q", got)
	}
}

// 掩码最危险的副作用：前端原样回传占位符，把真密钥覆盖成字面量 "******"。
// 还原逻辑必须把它换回库里的原值。
func TestRestoreMaskedMetadata(t *testing.T) {
	stored := `{"host":"smtp.example.com","password":"realpass","token":"realtoken"}`
	incoming := `{"host":"smtp2.example.com","password":"******","token":"newtoken"}`
	m := parseMap(t, restoreMaskedMetadata(incoming, stored))

	if m["password"] != "realpass" {
		t.Errorf("占位符未还原成原值: %v", m["password"])
	}
	if m["token"] != "newtoken" {
		t.Errorf("用户真的改了的密钥被还原覆盖了: %v", m["token"])
	}
	if m["host"] != "smtp2.example.com" {
		t.Errorf("普通字段的修改丢了: %v", m["host"])
	}
}

// 库里也没有原值时，占位符对应的键要被删掉——留下就等于把 "****** " 当真密钥存进去。
func TestRestoreDropsPlaceholderWithoutStoredValue(t *testing.T) {
	out := restoreMaskedMetadata(`{"password":"******","host":"h"}`, `{"host":"h"}`)
	m := parseMap(t, out)
	if _, ok := m["password"]; ok {
		t.Errorf("无原值的占位符被存了下来: %v", m["password"])
	}
	if m["host"] != "h" {
		t.Errorf("其它字段丢了: %v", m)
	}
}

// 掩码 → 回传 → 还原，一圈下来数据必须与原始一致（用户什么都没改的情形）。
func TestMaskRestoreRoundTrip(t *testing.T) {
	stored := `{"host":"h","password":"p@ss","nested":{"secret_key":"sk"}}`
	restored := restoreMaskedMetadata(maskMetadata(stored), stored)
	m := parseMap(t, restored)
	if m["password"] != "p@ss" {
		t.Errorf("往返后密钥变了: %v", m["password"])
	}
	nested, _ := m["nested"].(map[string]any)
	if nested["secret_key"] != "sk" {
		t.Errorf("嵌套密钥往返后变了: %v", nested)
	}
	if strings.Contains(restored, secretPlaceholder) {
		t.Errorf("还原后仍残留占位符: %s", restored)
	}
}

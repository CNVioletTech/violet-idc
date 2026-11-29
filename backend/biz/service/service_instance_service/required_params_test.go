package service_instance_service

import (
	"reflect"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func TestMissingRequiredParams(t *testing.T) {
	fields := []plugin.ConfigField{
		{Key: "domain", Label: "证书域名", Required: true},
		{Key: "validate", Label: "验证方式"},
		{Key: "contact", Required: true}, // 没有显示名时用键名
		{Key: "", Label: "空键", Required: true},
	}
	cases := []struct {
		name  string
		specs map[string]any
		want  []string
	}{
		{"都填了", map[string]any{"domain": "a.example.com", "contact": "x"}, nil},
		{"specs 为 nil", nil, []string{"证书域名", "contact"}},
		{"缺键", map[string]any{"contact": "x"}, []string{"证书域名"}},
		{"只有空白", map[string]any{"domain": "  \n", "contact": "x"}, []string{"证书域名"}},
		{"值为 nil", map[string]any{"domain": nil, "contact": "x"}, []string{"证书域名"}},
		{"非字符串值算已填", map[string]any{"domain": 123, "contact": true}, nil},
		{"选填项不追究", map[string]any{"domain": "a.example.com", "contact": "x", "validate": ""}, nil},
	}
	for _, tc := range cases {
		if got := missingRequiredParams(fields, tc.specs); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := missingRequiredParams(nil, nil); got != nil {
		t.Errorf("没有字段定义时应返回 nil，got %v", got)
	}
}

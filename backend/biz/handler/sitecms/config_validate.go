package sitecms

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/bytedance/sonic"
)

// 站点配置是通用 KV，大多数键原样存。这里只管「前端会直接拿去用、格式错了会出事」的键：
//   - site.brand_color 会被前端写进 CSS 变量，并据此算出一整套深浅色；
//   - login.selling_points 会被登录页解析成列表渲染。
// 两者都不信任前端校验（接口可以被直接调用）。

var hexColorRe = regexp.MustCompile(`^#?([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

const (
	sellingPointsMax     = 3
	sellingPointTitleMax = 20 // 字符数
	sellingPointDescMax  = 60
)

type sellingPoint struct {
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

// normalizeConfigValue 校验并归一化单个配置值；不认识的键原样返回。
func normalizeConfigValue(key, value string) (string, error) {
	switch key {
	case "site.brand_color":
		return normalizeBrandColor(value)
	case "login.selling_points":
		return normalizeSellingPoints(value)
	case "console.firewall_guide_url":
		return normalizeGuideURL(value)
	}
	return value, nil
}

// normalizeGuideURL 教程链接：空串保持空（= 不显示链接）；否则必须是 http:// 或 https:// 开头、带主机名的完整地址。
// 客户控制台会把它直接放进 <a href>，javascript: 之类的必须挡在这里。
func normalizeGuideURL(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(v, " \t\r\n\"'<>") {
		return "", fmt.Errorf("教程链接格式不对，应为 http:// 或 https:// 开头的完整地址")
	}
	return v, nil
}

// normalizeBrandColor 空串保持空（= 默认色）；#rgb / #rrggbb（# 可省）统一成小写 #rrggbb。
func normalizeBrandColor(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	m := hexColorRe.FindStringSubmatch(v)
	if m == nil {
		return "", fmt.Errorf("品牌主色格式不对，应为 #rrggbb，例如 #409eff")
	}
	h := strings.ToLower(m[1])
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	return "#" + h, nil
}

// normalizeSellingPoints 空串 / 空数组都存成空串（= 不显示）；去掉首尾空白和全空的条目，
// 限 3 条、标题 20 字、说明 60 字，重新序列化成紧凑 JSON。
func normalizeSellingPoints(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	var in []sellingPoint
	if err := sonic.UnmarshalString(v, &in); err != nil {
		return "", fmt.Errorf("登录页卖点格式不对，应为 JSON 数组：[{\"title\":\"…\",\"desc\":\"…\"}]")
	}
	out := make([]sellingPoint, 0, len(in))
	for _, p := range in {
		p.Title = strings.TrimSpace(p.Title)
		p.Desc = strings.TrimSpace(p.Desc)
		if p.Title == "" && p.Desc == "" {
			continue
		}
		if utf8.RuneCountInString(p.Title) > sellingPointTitleMax || utf8.RuneCountInString(p.Desc) > sellingPointDescMax {
			return "", fmt.Errorf("登录页卖点太长：标题最多 %d 字，说明最多 %d 字", sellingPointTitleMax, sellingPointDescMax)
		}
		out = append(out, p)
	}
	if len(out) > sellingPointsMax {
		return "", fmt.Errorf("登录页卖点最多 %d 条", sellingPointsMax)
	}
	if len(out) == 0 {
		return "", nil
	}
	return sonic.MarshalString(out)
}

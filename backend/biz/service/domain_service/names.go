package domain_service

import (
	"errors"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
)

// 域名规范化：统一成小写 ASCII（中文域名转 punycode），不带协议、路径、结尾的点。

var (
	labelRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	hostRe    = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	idnaProf  = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.Transitional(false))
	dotsFixer = strings.NewReplacer("。", ".", "．", ".", "｡", ".")
)

var errBadName = errors.New("域名格式不正确")

// cleanInput 去掉用户可能粘进来的协议、路径、端口、空白。
func cleanInput(raw string) string {
	s := strings.TrimSpace(dotsFixer.Replace(raw))
	s = strings.ToLower(s)
	for _, p := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, p)
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, ':'); i > 0 && !strings.Contains(s[i:], ".") {
		s = s[:i]
	}
	return strings.Trim(s, ". ")
}

// NormalizeName 规范化一个完整域名，返回 ASCII 与 Unicode 两种写法。
func NormalizeName(raw string) (ascii, unicode string, err error) {
	s := cleanInput(raw)
	if s == "" || !strings.Contains(s, ".") {
		return "", "", errBadName
	}
	a, err := idnaProf.ToASCII(s)
	if err != nil {
		return "", "", errBadName
	}
	a = strings.ToLower(a)
	if len(a) > 253 {
		return "", "", errBadName
	}
	for _, l := range strings.Split(a, ".") {
		if !labelRe.MatchString(l) {
			return "", "", errBadName
		}
		// 第 3、4 位是 -- 的只允许 punycode（xn--）
		if len(l) >= 4 && l[2:4] == "--" && !strings.HasPrefix(l, "xn--") {
			return "", "", errBadName
		}
	}
	u, uerr := idnaProf.ToUnicode(a)
	if uerr != nil || u == "" {
		u = a
	}
	return a, u, nil
}

// NormalizeKeyword 规范化一个不带后缀的关键词（批量查询时用户只输主体部分）。
func NormalizeKeyword(raw string) (string, error) {
	s := cleanInput(raw)
	if s == "" || strings.Contains(s, ".") {
		return "", errBadName
	}
	a, err := idnaProf.ToASCII(s)
	if err != nil {
		return "", errBadName
	}
	a = strings.ToLower(a)
	if !labelRe.MatchString(a) {
		return "", errBadName
	}
	return a, nil
}

// NormalizeSuffix 后缀统一成带点小写 ASCII（.com / .com.cn / .xn--fiqs8s）。
func NormalizeSuffix(raw string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(dotsFixer.Replace(raw)))
	s = strings.Trim(s, ". ")
	if s == "" {
		return "", errBadName
	}
	a, err := idnaProf.ToASCII(s)
	if err != nil {
		return "", errBadName
	}
	a = strings.ToLower(a)
	for _, l := range strings.Split(a, ".") {
		if !labelRe.MatchString(l) {
			return "", errBadName
		}
	}
	return "." + a, nil
}

// splitName 把域名拆成「一段主体 + 已知后缀」，取最长匹配（example.com.cn 先认 .com.cn）。
// 主体只能有一段：www.example.com 这种不是可注册的域名。
func splitName(ascii string, suffixes map[string]bool) (label, suffix string, ok bool) {
	parts := strings.Split(ascii, ".")
	for i := 1; i < len(parts); i++ {
		sfx := "." + strings.Join(parts[i:], ".")
		if suffixes[sfx] {
			if i != 1 {
				return "", sfx, false
			}
			return parts[0], sfx, true
		}
	}
	return "", "", false
}

// ValidHostname DNS 服务器地址校验（ns1.example.com）。
func ValidHostname(h string) bool {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	return len(h) <= 253 && hostRe.MatchString(h)
}

// normalizeNameServers 清洗并校验 DNS 服务器列表：去重、2–8 个。
func normalizeNameServers(list []string) ([]string, bool) {
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, h := range list {
		h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
		if h == "" {
			continue
		}
		if !ValidHostname(h) {
			return nil, false
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	if len(out) < 2 || len(out) > 8 {
		return nil, false
	}
	return out, true
}

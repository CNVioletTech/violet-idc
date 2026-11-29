package selfupdate

import (
	"strconv"
	"strings"
)

// verParts 版本号数字段数：代.功能.小版.修复（2.4.0.0 起用四段）。
// 三段的老版本号按第四段为 0 处理，所以 2.3.4 与 2.3.4.0 相等。
const verParts = 4

// Compare 版本比较，返回 -1 / 0 / 1。
//
// 自己写而不是引库：只需要比数字段，规则简单，
// 少一个依赖就少一处供应链风险。这个逻辑同时存在于授权服务器
// （internal/release）——两边行为必须一致，各自都有单测锁住。
//
// 预发布后缀（-rc1 等）按 semver 规则排在同版本正式版之前；
// 构建元数据（+...）不参与比较。
//
// 注意：2.4.0.0 之前的程序只认三段（strings.SplitN(v, ".", 3)），
// 会把 2.4.1.0 读成 2.4.0。它们拿到更高「功能」位的版本仍能正确判断，
// 所以不要再发 2.3 及更早版本线的四段号。
func Compare(a, b string) int {
	an, apre := splitVer(a)
	bn, bpre := splitVer(b)
	for i := 0; i < verParts; i++ {
		if an[i] != bn[i] {
			if an[i] < bn[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case apre == "" && bpre == "":
		return 0
	case apre == "":
		return 1 // 正式版大于预发布版
	case bpre == "":
		return -1
	}
	return strings.Compare(apre, bpre)
}

func splitVer(v string) ([verParts]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	// 构建元数据（+...）不参与版本优先级比较，先剥掉
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var pre string
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre, v = v[i+1:], v[:i]
	}
	var out [verParts]int
	for i, part := range strings.Split(v, ".") {
		if i >= verParts {
			break
		}
		out[i], _ = strconv.Atoi(strings.TrimSpace(part))
	}
	return out, pre
}

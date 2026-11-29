package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestSetupPathsExistInConsole 引导条每一步的 Path 必须是控制台真实存在的路由。
// 写错不会有任何编译期或运行期报错，只会把新装系统的第一步指进 404（出过两回）。
// 两个仓库并排检出时核对；控制台仓库不在旁边就跳过。
func TestSetupPathsExistInConsole(t *testing.T) {
	menu, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "code_eleadmim", "src", "utils", "menu-util.ts"))
	if err != nil {
		t.Skip("控制台仓库不在旁边，跳过：", err)
	}
	src, err := os.ReadFile("setup.go")
	if err != nil {
		t.Fatal(err)
	}
	paths := regexp.MustCompile(`Path:\s*"([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(paths) == 0 {
		t.Fatal("setup.go 里没找到任何 Path")
	}
	for _, m := range paths {
		p := m[1]
		if !strings.Contains(string(menu), "path: '"+p+"'") {
			t.Errorf("引导条的 %s 在控制台 menu-util.ts 里不存在，点了会掉进 404", p)
		}
		// 宝塔站点默认的「禁止访问敏感文件」规则 (…|LICENSE|…)$ 会把以 license 结尾的网址拦成 404
		if strings.HasSuffix(strings.ToLower(p), "license") {
			t.Errorf("%s 以 license 结尾，宝塔站点上会被 nginx 拦成 404", p)
		}
	}
}

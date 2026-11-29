package app

import (
	"os"
	"reflect"
	"strings"

	"Printf/backend_template/pkg/copy"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// copyDropWarnEnv 打开开关的环境变量，只在开发/联调环境设置
const copyDropWarnEnv = "APP_DEBUG_COPY_DROP_WARN"

// setupCopyDropWarn 打开 utils.Copy 的"源字段被静默丢弃"告警。
//
// 默认关闭：pkg/copy 是全仓 58 处调用点的公共热路径，任何默认开销都不划算。
// 打开后也只在每对 (dst, src) 类型首次构建拷贝器时打一条日志，不进 Copy 热路径。
//
// 它只能报"跑到过的代码路径"，因此是补充信号；请求方向的完整检查见 tools/listfiltercheck。
func setupCopyDropWarn() {
	if os.Getenv(copyDropWarnEnv) != "1" {
		return
	}
	copy.SetDropReporter(func(dst, src reflect.Type, dropped []string) {
		hlog.Warnf("[copy-drop] %s -> %s 丢弃了源字段: %s（字段名对不上，值不会被拷贝）",
			typeLabel(src), typeLabel(dst), strings.Join(dropped, ", "))
	})
	hlog.Warnf("[copy-drop] 已开启 utils.Copy 字段丢弃告警（%s=1），生产环境请勿开启", copyDropWarnEnv)
}

func typeLabel(t reflect.Type) string {
	if t == nil {
		return "<nil>"
	}
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if pkg := t.PkgPath(); pkg != "" {
		return pkg[strings.LastIndex(pkg, "/")+1:] + "." + t.Name()
	}
	return t.String()
}

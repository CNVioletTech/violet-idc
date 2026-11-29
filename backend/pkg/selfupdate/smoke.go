package selfupdate

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// SmokeTimeout 自检超时。新程序如果卡住不返回，不能一直等下去。
const SmokeTimeout = 20 * time.Second

// smokeTest 替换之前先让新二进制自己证明它能跑。
//
// 用 `--version`：它不连数据库、不占端口、不产生副作用，
// 但足以暴露架构不对、动态库缺失、文件损坏这些问题。
// 直接启动完整服务来测是不行的——会和正在跑的实例抢端口。
//
// 约定：主程序必须支持 --version 并以 0 退出。做不到就升不了级，
// 这是有意的——一个连版本都报不出来的二进制，没理由信任它。
var smokeTest = func(binary string) error {
	ctx, cancel := context.WithTimeout(context.Background(), SmokeTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary, "--version")
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("自检超时（%s 内没有返回）", SmokeTimeout)
	}
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		if msg == "" {
			return err
		}
		return fmt.Errorf("%w：%s", err, msg)
	}
	if strings.TrimSpace(string(out)) == "" {
		return fmt.Errorf("--version 没有任何输出")
	}
	return nil
}

package selfupdate

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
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

// releaseVersionRe 发布版本号：数字段 + 可选的预发布 / 构建后缀（2.6.0.1、2.7.0.0-rc1）。
var releaseVersionRe = regexp.MustCompile(`^v?\d+\.\d+(\.\d+)*(-[0-9A-Za-z.]+)?(\+[0-9A-Za-z.]+)?$`)

// BinaryVersion 跑一下 <binary> --version，读出它的版本号。
//
// 主程序 --version 的输出是「<名字> <版本号> …」（社区版后面跟「社区版」，再后面是提交号），
// 第二个字段就是版本号——docker-entrypoint.sh 也是这么取的（awk '{print $2}'）。
// 读不出来、或者读出来不像版本号都报错：拿不准的时候不能当成同一个版本。
func BinaryVersion(binary string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), SmokeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("--version 超时（%s 内没有返回）", SmokeTimeout)
	}
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	fields := strings.Fields(line)
	if len(fields) < 2 || !releaseVersionRe.MatchString(fields[1]) {
		return "", fmt.Errorf("--version 的输出里没有版本号：%q", line)
	}
	return strings.TrimPrefix(fields[1], "v"), nil
}

// SameLine 两个版本号是不是同一个版本线（「代.功能」两段相同，比如 2.6.0.0 和 2.6.0.1）。
// 任一个不像发布版本号（开发构建的 dev 之类）都算不是。
func SameLine(a, b string) bool {
	if !releaseVersionRe.MatchString(strings.TrimSpace(a)) || !releaseVersionRe.MatchString(strings.TrimSpace(b)) {
		return false
	}
	an, _ := splitVer(a)
	bn, _ := splitVer(b)
	return an[0] == bn[0] && an[1] == bn[1]
}

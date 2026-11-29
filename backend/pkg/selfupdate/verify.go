package selfupdate

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ReleasePublicKey 编译期内置的**发布签名公钥**（base64 的 32 字节 Ed25519 原始公钥）。
//
//	go build -ldflags "-X Printf/backend_template/pkg/selfupdate.ReleasePublicKey=<base64>"
//
// 与 pkg/license.BuiltinPublicKey 是**两把不同的钥匙**，不要混用：
// 授权私钥用来签客户证书，发布私钥用来签升级包。混用意味着授权服务器
// 被攻破就能给所有客户推一个任意二进制，反过来也一样。
//
// 公钥写在二进制里不是秘密（私钥在发布方手里），改二进制里的公钥同样没有意义 ——
// 能改二进制的人早就不需要走升级通道了。
var ReleasePublicKey = ""

// signatureDomain 签名原文的域分隔前缀。
//
// 没有它的话，一段 "版本号\n哈希" 形式的字节串在别处（比如授权 JWT、
// 其它内部签名）被同一把私钥签过，就能拿来当升级包签名用。
// 前缀把这把钥匙的用途钉死在"升级包发布"这一件事上。
const signatureDomain = "smart-update-v1"

var (
	// ErrNoReleaseKey 构建时没注入发布公钥。非 local 环境下这是**硬失败**：
	// 没有公钥就没法验签，而不验签的自更新等于把 root 权限交给更新服务器。
	ErrNoReleaseKey = errors.New("本次构建未内置发布公钥（selfupdate.ReleasePublicKey），拒绝执行在线升级")
	// ErrBadReleaseKey 注入的公钥本身是坏的 —— 构建流程配错了，任何环境都不放行。
	ErrBadReleaseKey = errors.New("内置发布公钥无效（应为 base64 的 32 字节 Ed25519 公钥）")
	// ErrNoSignature 更新服务器没给签名。
	ErrNoSignature = errors.New("更新服务器未提供升级包签名，拒绝升级")
	// ErrBadSignature 签名对不上：包或元数据被换过。
	ErrBadSignature = errors.New("升级包签名校验失败，可能被篡改，已拒绝")
)

// SigningMessage 待签名原文。
//
// # 契约（发布方与所有客户端共用，改动必须同步 tools/signrelease）
//
//	signatureDomain + "\n" + version + "\n" + lower(sha256)
//
// 例：
//
//	smart-update-v1\n1.4.2\n9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
//
// 为什么签"版本号 + 哈希"而不是整包字节：
//   - 效果等价。sha256 抗碰撞，签住哈希就等于签住了那几百 MB 的内容 ——
//     客户端先按 sha256 校验包体，再验这段元数据的签名，两步合起来
//     完整覆盖"包是发布方发的、且一个字节没改"。
//   - 发布流程简单得多：签名工具只需读一遍产物算哈希，不必把整包灌进签名器；
//     签名是一小段 base64，直接放进 /v1/update/check 的 JSON 响应里返回，
//     不用再额外托管一个 .sig 文件、也不用改 CDN 布局。
//   - 版本号一起签住，防的是"拿旧版本的合法签名配新包"以及把包挂到别的版本号下。
//
// 已知残留风险：签名本身不带时间，一对旧的 (version, sha256) 可以被更新服务器
// 重放，把客户端引导到一个**曾经真实发布过**的旧版本（降级攻击）。
// 拦这个要靠客户端的版本比较（只升不降）与服务端的渠道策略，签名管不了。
func SigningMessage(version, sha256hex string) []byte {
	return []byte(signatureDomain + "\n" +
		strings.TrimSpace(version) + "\n" +
		strings.ToLower(strings.TrimSpace(sha256hex)))
}

// pluginSignatureDomain 插件包签名的域分隔前缀。与主程序升级包分开：
// 主程序的签名原文只有 (版本, 哈希)，插件如果沿用，同一把发布私钥签过的任意产物
// 都能当"另一个插件"装——签名里没有它是谁。插件签名把标识一起签住。
const pluginSignatureDomain = "smart-plugin-v1"

// PluginSigningMessage 插件包的待签名原文（发布方 tools/signrelease -slug 与客户端共用）：
//
//	smart-plugin-v1\n<slug>\n<version>\n<sha256 小写>
func PluginSigningMessage(slug, version, sha256hex string) []byte {
	return []byte(pluginSignatureDomain + "\n" +
		strings.ToLower(strings.TrimSpace(slug)) + "\n" +
		strings.TrimSpace(version) + "\n" +
		strings.ToLower(strings.TrimSpace(sha256hex)))
}

// ReleaseKey 解析内置的发布公钥。未注入时返回 ErrNoReleaseKey。
func ReleaseKey() (ed25519.PublicKey, error) {
	s := strings.TrimSpace(ReleasePublicKey)
	if s == "" {
		return nil, ErrNoReleaseKey
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, ErrBadReleaseKey
	}
	return ed25519.PublicKey(raw), nil
}

// decodeSignature 解 base64 签名。标准编码（带 = 补齐）是契约里的写法，
// 不带补齐的也认一下：手工从别的工具复制过来时很容易丢掉尾巴。
func decodeSignature(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ErrNoSignature
	}
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
		return raw, nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w：签名不是合法的 base64", ErrBadSignature)
	}
	return raw, nil
}

// verifyRelease 用内置发布公钥校验升级元数据的签名。
//
// 策略是 **fail-closed**：
//   - 没注入公钥 + 非 local  → 拒绝升级（ErrNoReleaseKey）。
//     "校验不了"必须等于"不升级"，而不是"那就不校验了"—— 后者正是
//     整个在线更新链路上最大的一个洞：更新服务器（或任何能冒充它的人）
//     推什么，客户端就以服务进程的身份执行什么。
//   - 没注入公钥 + local     → 打一条 Warn 放行。开发机上没有发布私钥，
//     也不该为了调一次升级流程去搞一套密钥。
//   - 公钥格式不对           → 任何环境都拒绝。这是构建流程配错了，
//     悄悄放行等于生产上跑着一个"以为在验签、其实没验"的版本。
//   - 公钥正常               → 必须有签名且验得过，local 也一样。
func verifyRelease(info *Info, localDev bool) error {
	key, err := ReleaseKey()
	if err != nil {
		if errors.Is(err, ErrNoReleaseKey) && localDev {
			hlog.Warnf("[UPDATE] 未内置发布公钥，本次升级**未做签名校验**（仅 local 环境允许）")
			return nil
		}
		return err
	}
	sig, err := decodeSignature(info.Signature)
	if err != nil {
		return err
	}
	if !ed25519.Verify(key, SigningMessage(info.Version, info.SHA256), sig) {
		return ErrBadSignature
	}
	return nil
}

// VerifyPackageSignature 校验一个发布物（主程序包）的签名，策略同 verifyRelease：
// 有内置公钥必须验过；没公钥只有 local 环境放行。
func VerifyPackageSignature(version, sha256hex, signature string, localDev bool) error {
	return verifyRelease(&Info{Version: version, SHA256: sha256hex, Signature: signature}, localDev)
}

// ErrLegacyPluginSignature 签名是旧格式（没签 slug）：只在装载已安装的插件时容忍，安装新包一律拒绝。
var ErrLegacyPluginSignature = errors.New("插件签名是旧格式（未绑定插件标识），请从市场重新安装以获得新签名")

// VerifyPluginSignature 校验插件包签名：原文必须是 PluginSigningMessage（绑定 slug）。
//
// allowLegacy 为真时也接受旧的 (版本, 哈希) 格式，但返回 ErrLegacyPluginSignature 让调用方记警告——
// 给"升级主程序前就装好的插件"一个不中断的过渡；新安装的包不放行旧格式。
func VerifyPluginSignature(slug, version, sha256hex, signature string, localDev, allowLegacy bool) error {
	key, err := ReleaseKey()
	if err != nil {
		if errors.Is(err, ErrNoReleaseKey) && localDev {
			hlog.Warnf("[PLUGIN] 未内置发布公钥，插件 %s 本次**未做签名校验**（仅 local 环境允许）", slug)
			return nil
		}
		return err
	}
	sig, err := decodeSignature(signature)
	if err != nil {
		return err
	}
	if ed25519.Verify(key, PluginSigningMessage(slug, version, sha256hex), sig) {
		return nil
	}
	if allowLegacy && ed25519.Verify(key, SigningMessage(version, sha256hex), sig) {
		return ErrLegacyPluginSignature
	}
	return ErrBadSignature
}

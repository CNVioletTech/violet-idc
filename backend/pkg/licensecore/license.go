// Package licensecore 授权证书的格式与验证。
//
// ⚠ 本文件是授权服务器仓库 pkg/licensecore/license.go 的**同步副本**。
// 改动必须两边一起改，否则会出现"签发方按新格式签、客户端按旧格式验"。
// 契约本身见授权服务器仓库的 docs/license-format.md。
//
// 为什么复制而不是引用共享模块：客户端只需要**验证**，把签发逻辑
// 连同依赖一起拖进产品仓库没有好处；而单开一个公共模块意味着第三个
// 需要独立发版的仓库，为了两百行代码不值得。格式是冻结的（靠单测锁住），
// 漂移风险可控。
//
// 这个包是**签发方与所有被授权产品的共同契约**。被授权方不止 Go——
// 后续还有 Java、PHP 等，所以格式必须是各语言都能轻松实现的。
//
// # 为什么用 JWT（EdDSA / Ed25519）
//
// 最初的设计是「签名覆盖 Payload 的 JSON」，但那要求每种语言都能**逐字节复现**
// 同一份 JSON：字段顺序、HTML 转义（Go 默认把 < > & 转成 < 这类）、
// map 键排序……任何一处不一致就是「签发时能验、换个语言验不过」，
// 而失败信息只有一句"签名不符"，排查极其痛苦。
//
// JWT 没有这个问题：签名输入就是 `base64url(header).base64url(payload)` 这串 ASCII，
// 验签方**验的是收到的原文**，不需要重新序列化。而且各语言都有成熟库：
//
//	Java   nimbus-jose-jwt / jjwt
//	PHP    firebase/php-jwt（EdDSA 需 sodium 扩展，PHP 7.2+ 自带）
//	Python pyjwt[crypto]
//	Node   jose
//	Go     本包（不引第三方，实现就在下面）
//
// 私钥只存在于签发服务器；被授权产品只带公钥。
package licensecore

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Version 证书内容的版本。客户端遇到更高版本要拒绝——
// 那说明服务端签发了它读不懂的内容，静默忽略未知字段可能漏掉限制条款。
const Version = 1

// Alg JWT 头里的算法标识。固定 EdDSA，不接受调用方指定——
// 允许算法协商是 JWT 最经典的漏洞来源（alg=none、HS256 拿公钥当密钥）。
const Alg = "EdDSA"

// EditionCommunity 社区授权的 edition 取值。
//
// 其余取值（basic/pro/enterprise…）由产品自行解释；唯独这一个是签发方与
// 客户端的共同约定：它表示「免费社区授权，只用于在线更新」，不代表任何
// 付费版本。授权服务器据此走社区更新通道，客户端据此决定吊销时的表现
// （见授权服务器仓库的 docs/smart-community-update.md）。与授权服务器 pkg/licensecore 同一份定义。
const EditionCommunity = "community"

// Payload 授权内容，即 JWT 的 claims。
//
// 字段名一旦发布就不能改：客户手里的证书是用旧字段签的。
// 需要扩展时只加新字段，老客户端忽略它即可。
type Payload struct {
	Ver int `json:"ver"`

	// Jti 证书唯一标识（JWT 标准 claim），吊销名单按它匹配。
	Jti string `json:"jti"`
	// Product 产品标识：一台授权服务器要服务多个产品。
	Product string `json:"product"`
	// Sub 被授权方名称，仅用于展示（JWT 标准 claim）。
	Sub string `json:"sub"`

	// Domain 绑定的主域名，支持一级通配 *.example.com。空串表示不限。
	Domain string `json:"domain,omitempty"`
	// MachineID 绑定的机器码。空串表示不限。
	MachineID string `json:"machine_id,omitempty"`

	// Iat / Exp Unix 秒（JWT 标准 claim）。
	Iat int64 `json:"iat"`
	Exp int64 `json:"exp"`

	// Edition 版本标识（basic/pro…），由产品自行解释。
	Edition string `json:"edition,omitempty"`
	// Limits 数量限制（如 max_instances）。缺省或 0 表示不限。
	Limits map[string]int64 `json:"limits,omitempty"`
	// Features 功能白名单。空表示不限。
	Features []string `json:"features,omitempty"`

	// Note 备注，不参与任何判定。
	Note string `json:"note,omitempty"`
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

func b64(b []byte) string            { return base64.RawURLEncoding.EncodeToString(b) }
func unb64(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

// Sign 签发一张证书，返回紧凑格式的 JWT 字符串。只在签发服务器上调用。
func Sign(p Payload, priv ed25519.PrivateKey) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("licensecore: 私钥长度不对")
	}
	if p.Ver == 0 {
		p.Ver = Version
	}
	hb, err := json.Marshal(jwtHeader{Alg: Alg, Typ: "JWT"})
	if err != nil {
		return "", err
	}
	pb, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	signing := b64(hb) + "." + b64(pb)
	sig := ed25519.Sign(priv, []byte(signing))
	return signing + "." + b64(sig), nil
}

// 验签与校验的失败原因。调用方据此决定是「降级」还是「提示重新签发」。
var (
	ErrBadFormat    = errors.New("授权文件格式不正确")
	ErrBadSignature = errors.New("授权签名校验失败")
	ErrBadAlg       = errors.New("授权签名算法不受支持")
	ErrFutureVer    = errors.New("授权文件版本高于本程序支持的版本，请升级程序")
	ErrExpired      = errors.New("授权已过期")
	ErrDomain       = errors.New("授权绑定的域名与当前部署不符")
	ErrMachine      = errors.New("授权绑定的机器与当前部署不符")
	ErrProduct      = errors.New("授权不适用于本产品")
)

// Parse 验签并解出内容。**不检查有效期与绑定**——分两步是有意的：
// 过期的证书签名仍然有效，界面上要能读出「这是谁的、什么时候到期」，
// 而不是笼统地说一句"无效"。
func Parse(token string, pub ed25519.PublicKey) (*Payload, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return nil, ErrBadFormat
	}
	hb, err := unb64(parts[0])
	if err != nil {
		return nil, ErrBadFormat
	}
	var h jwtHeader
	if err := json.Unmarshal(hb, &h); err != nil {
		return nil, ErrBadFormat
	}
	// 算法写死校验：不按头里声明的算法去选验签方式，
	// 否则 alg=none 或把公钥当 HMAC 密钥就能伪造。
	if h.Alg != Alg {
		return nil, ErrBadAlg
	}
	sig, err := unb64(parts[2])
	if err != nil {
		return nil, ErrBadFormat
	}
	if !ed25519.Verify(pub, []byte(parts[0]+"."+parts[1]), sig) {
		return nil, ErrBadSignature
	}
	pb, err := unb64(parts[1])
	if err != nil {
		return nil, ErrBadFormat
	}
	var p Payload
	if err := json.Unmarshal(pb, &p); err != nil {
		return nil, ErrBadFormat
	}
	if p.Ver > Version {
		return nil, ErrFutureVer
	}
	return &p, nil
}

// CheckContext 部署环境，用于比对绑定项。
type CheckContext struct {
	Product   string
	Domain    string
	MachineID string
	Now       time.Time
}

// Check 在验签通过之后，校验产品、绑定与有效期。
func (p *Payload) Check(ctx CheckContext) error {
	if p.Product != "" && ctx.Product != "" && !strings.EqualFold(p.Product, ctx.Product) {
		return ErrProduct
	}
	if p.Domain != "" && !DomainMatch(p.Domain, ctx.Domain) {
		return fmt.Errorf("%w（授权域名 %s，当前 %s）", ErrDomain, p.Domain, ctx.Domain)
	}
	if p.MachineID != "" && !strings.EqualFold(p.MachineID, ctx.MachineID) {
		return ErrMachine
	}
	now := ctx.Now
	if now.IsZero() {
		now = time.Now()
	}
	if p.Exp > 0 && now.Unix() > p.Exp {
		return fmt.Errorf("%w（%s）", ErrExpired, time.Unix(p.Exp, 0).Format("2006-01-02 15:04"))
	}
	return nil
}

// DomainMatch 比对域名。
//
// 支持一级通配 *.example.com——客户常有 console./api./www. 多个子域指向同一部署，
// 逐个签发既繁琐又容易漏。通配只匹配一层：*.example.com 不覆盖 a.b.example.com。
func DomainMatch(licensed, actual string) bool {
	l := NormalizeHost(licensed)
	a := NormalizeHost(actual)
	if l == "" {
		return true
	}
	if strings.EqualFold(l, a) {
		return true
	}
	if strings.HasPrefix(l, "*.") {
		suffix := l[1:] // ".example.com"
		if !strings.HasSuffix(a, suffix) {
			return false
		}
		label := strings.TrimSuffix(a, suffix)
		return label != "" && !strings.Contains(label, ".")
	}
	return false
}

// NormalizeHost 剥掉协议、端口、路径与末尾点，统一小写。
func NormalizeHost(s string) string {
	h := strings.ToLower(strings.TrimSpace(s))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	if i := strings.IndexAny(h, "/?"); i >= 0 {
		h = h[:i]
	}
	// IPv6 字面量形如 [::1]:8080，冒号不能当端口分隔符
	if i := strings.LastIndex(h, ":"); i >= 0 && !strings.Contains(h[i:], "]") {
		h = h[:i]
	}
	return strings.TrimSuffix(h, ".")
}

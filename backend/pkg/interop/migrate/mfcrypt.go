package migrate

import (
	"crypto/cipher"
	"crypto/des" //nolint:gosec // 解对方系统遗留的 DES 密文，不是我们自己的加密
	"crypto/md5" //nolint:gosec // 同上：对方的密钥派生就是 md5
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
)

// 魔方两代系统的 aes_password_encode / aes_password_decode（app/common.php）名字叫 aes，
// 实际是 DES-CBC：key 与 iv 都是 md5('idcsmart') 的前 8 个字符（PHP openssl 把 32 字符的
// 密钥截成 8 字节），PKCS#7 填充，base64 输出。主机密码、服务器接口密码、供应商密钥都用它。
//
// 这是对方的固定密钥，不是我们的秘密；解出来的明文立刻用平台自己的加密器落库。
var mfDESKey = func() []byte {
	sum := md5.Sum([]byte("idcsmart")) //nolint:gosec
	return []byte(hex.EncodeToString(sum[:])[:8])
}()

// DecryptMofangPassword 解 aes_password_encode 的密文；不是该格式时返回错误。
func DecryptMofangPassword(enc string) (string, error) {
	enc = strings.TrimSpace(enc)
	if enc == "" {
		return "", errors.New("empty")
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw)%des.BlockSize != 0 {
		return "", errors.New("not a DES-CBC block")
	}
	block, err := des.NewCipher(mfDESKey) //nolint:gosec
	if err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, mfDESKey).CryptBlocks(out, raw)
	// PKCS#7
	pad := int(out[len(out)-1])
	if pad <= 0 || pad > des.BlockSize || pad > len(out) {
		return "", errors.New("bad padding")
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return "", errors.New("bad padding")
		}
	}
	plain := string(out[:len(out)-pad])
	for _, r := range plain {
		if !unicode.IsPrint(r) {
			return "", errors.New("not printable")
		}
	}
	return plain, nil
}

// EncryptMofangPassword 反向（测试与写回对方系统时用）。
func EncryptMofangPassword(plain string) string {
	block, _ := des.NewCipher(mfDESKey) //nolint:gosec
	pad := des.BlockSize - len(plain)%des.BlockSize
	buf := append([]byte(plain), strings.Repeat(string(rune(pad)), pad)...)
	out := make([]byte, len(buf))
	cipher.NewCBCEncrypter(block, mfDESKey).CryptBlocks(out, buf)
	return base64.StdEncoding.EncodeToString(out)
}

// mfSecret 解接口凭据（上游 API 密码 / 服务器接口密码）：能解开返回明文；
// 解不开但长得像密文（base64、解码后是 8 字节整块）就返回空串并标记 unreadable——
// 魔方财务 3.x 的凭据用的是另一套（ionCube 加密、看不到源码的）方案，把密文当密码
// 写进接入点只会让对接静默失败（2026-11 真实迁移里 10 个接入点全部登录不上）。
// 其余情况当明文原样返回（老财务部分字段本来就是明文）。
func mfSecret(v string) (plain string, unreadable bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if p, err := DecryptMofangPassword(v); err == nil {
		return p, false
	}
	if looksLikeCipher(v) {
		return "", true
	}
	return v, false
}

// looksLikeCipher 标准 base64、解码后至少两块且是 8 字节整数倍（DES/AES 分组密文的形状）。
// 明文密码恰好满足的概率很低：12 位的 XjR5ZS5tECuq 解码是 9 字节，不算。
func looksLikeCipher(v string) bool {
	raw, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return false
	}
	return len(raw) >= 16 && len(raw)%8 == 0
}

// LooksLikeToken 接口令牌的形状：非空、无空白、无冒号。魔方财务 3.x 的 accesshash 是
// 「user_prefix:\naccount_type:admin」这种多行设置文本，不能当 access-token 用
// （魔方云插件见到 access-token 就不再走账号密码登录）。
func LooksLikeToken(v string) bool {
	v = strings.TrimSpace(v)
	if len(v) < 16 {
		return false
	}
	return !strings.ContainsAny(v, " \t\r\n:")
}

// mfPassword 尽力解密：解不开就当明文（老财务部分字段本来就是明文）。
func mfPassword(v string) string {
	if p, err := DecryptMofangPassword(v); err == nil {
		return p
	}
	return v
}

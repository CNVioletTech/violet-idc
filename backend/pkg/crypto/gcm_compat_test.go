package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"

	"github.com/tjfoc/gmsm/sm4"
)

// TestAesGcmRoundTripAndRandomNonce 验证新格式加解密往返，且相同明文两次加密密文不同
// （每条随机 nonce，非确定性加密）。
func TestAesGcmRoundTripAndRandomNonce(t *testing.T) {
	key := "01234567890123456789012345678901" // 32B
	iv := "1234567890123456"                  // 16B
	c, err := NewCipher("AES-256-CFB", key, iv)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	plain := []byte("110101199003078888")

	e1, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt1: %v", err)
	}
	e2, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt2: %v", err)
	}
	if bytes.Equal(e1, e2) {
		t.Fatalf("相同明文两次加密密文相同，nonce 未随机化（确定性加密未消除）")
	}
	if !bytes.HasPrefix(e1, magicGCM) {
		t.Fatalf("新密文缺少 magic 前缀")
	}
	back, err := c.Decrypt(e1)
	if err != nil || !bytes.Equal(back, plain) {
		t.Fatalf("往返失败: back=%q err=%v", back, err)
	}
}

// TestSm4GcmRoundTripAndRandomNonce SM4 路径与 AES 同构：新写入随机 nonce、非确定性。
func TestSm4GcmRoundTripAndRandomNonce(t *testing.T) {
	key := "1234567890123456" // SM4 16B
	iv := "1234567890123456"
	c, err := NewCipher("SM4-CBC", key, iv)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	plain := []byte("110101199003078888")

	e1, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt1: %v", err)
	}
	e2, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt2: %v", err)
	}
	if bytes.Equal(e1, e2) {
		t.Fatalf("SM4 相同明文两次加密密文相同，nonce 未随机化")
	}
	back, err := c.Decrypt(e1)
	if err != nil || !bytes.Equal(back, plain) {
		t.Fatalf("SM4 往返失败: back=%q err=%v", back, err)
	}
}

// TestSm4DecryptLegacyCBC 验证历史固定 IV CBC 密文仍能解开。
func TestSm4DecryptLegacyCBC(t *testing.T) {
	key := "1234567890123456"
	iv := "1234567890123456"
	c, err := NewCipher("SM4-CBC", key, iv)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	plain := []byte("身份证号 440308199901011234")

	// 用旧方式（固定 IV CBC + PKCS7）手工加密，模拟存量密文
	block, err := sm4.NewCipher([]byte(key))
	if err != nil {
		t.Fatalf("sm4.NewCipher: %v", err)
	}
	padding := sm4.BlockSize - len(plain)%sm4.BlockSize
	padded := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(padding)}, padding)...)
	legacy := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(legacy, padded)

	back, err := c.Decrypt(legacy)
	if err != nil {
		t.Fatalf("legacy SM4 decrypt err: %v", err)
	}
	if !bytes.Equal(back, plain) {
		t.Fatalf("存量 SM4-CBC 密文解密错误: got=%q want=%q", back, plain)
	}
}

// TestAesDecryptLegacyCFB 验证历史固定 IV CFB 密文仍能被解开（向后兼容，不丢存量数据）。
func TestAesDecryptLegacyCFB(t *testing.T) {
	key := "01234567890123456789012345678901"
	iv := "1234567890123456"
	c, err := NewCipher("AES-256-CFB", key, iv)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	plain := []byte("身份证号 440308199901011234")

	// 用旧的固定 IV CFB 方式手工加密，模拟存量密文
	block, _ := aes.NewCipher([]byte(key))
	legacy := make([]byte, len(plain))
	cipher.NewCFBEncrypter(block, []byte(iv)).XORKeyStream(legacy, plain)

	back, err := c.Decrypt(legacy)
	if err != nil {
		t.Fatalf("legacy decrypt err: %v", err)
	}
	if !bytes.Equal(back, plain) {
		t.Fatalf("存量 CFB 密文解密错误: got=%q want=%q", back, plain)
	}
}

// TestAesDecryptWrongKeyFails 密钥不匹配时必须报错，而不是静默返回一段乱码。
//
// CFB 回退分支本身永远"解密成功"，早先的实现会把乱码当成身份证号返回给上层，
// 一路展示/入库/比对都不会有任何异常信号。
func TestAesDecryptWrongKeyFails(t *testing.T) {
	iv := "1234567890123456"
	writer, err := NewCipher("AES-256-CFB", "01234567890123456789012345678901", iv)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	reader, err := NewCipher("AES-256-CFB", "abcdefghijklmnopqrstuvwxyz012345", iv)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}

	enc, err := writer.Encrypt([]byte("身份证号 440308199901011234"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if got, err := reader.Decrypt(enc); err == nil {
		t.Fatalf("换个密钥竟然解密成功，返回了 %q", got)
	}
}

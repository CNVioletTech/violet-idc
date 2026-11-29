package crypto

import (
	"bytes"
	"testing"
)

func TestAesCfbEncryptDecrypt(t *testing.T) {
	key := "nq8QSruM68HAcNV4SwZnhe9ZQzhG4Qja" // 32 bytes
	iv := "nq8QSruM68HAcNV4"                  // 16 bytes

	c, err := NewCipher("AES-256-CFB", key, iv)
	if err != nil {
		t.Fatalf("NewCipher 失败: %v", err)
	}

	testCases := []string{
		"110101199001011234",
		"320106200512310001",
		"",
		"中文测试",
	}

	for _, plaintext := range testCases {
		encrypted, err := c.Encrypt([]byte(plaintext))
		if err != nil {
			t.Fatalf("Encrypt(%q) 失败: %v", plaintext, err)
		}

		if plaintext != "" && bytes.Equal(encrypted, []byte(plaintext)) {
			t.Fatalf("加密后数据不应与明文相同")
		}

		decrypted, err := c.Decrypt(encrypted)
		if err != nil {
			t.Fatalf("Decrypt 失败: %v", err)
		}

		if string(decrypted) != plaintext {
			t.Fatalf("解密结果不匹配: got %q, want %q", string(decrypted), plaintext)
		}
	}
}

func TestSm4CbcEncryptDecrypt(t *testing.T) {
	key := "1234567890abcdef" // 16 bytes
	iv := "abcdef1234567890"  // 16 bytes

	c, err := NewCipher("SM4-CBC", key, iv)
	if err != nil {
		t.Fatalf("NewCipher 失败: %v", err)
	}

	testCases := []string{
		"110101199001011234",
		"320106200512310001",
		"中文测试",
	}

	for _, plaintext := range testCases {
		encrypted, err := c.Encrypt([]byte(plaintext))
		if err != nil {
			t.Fatalf("Encrypt(%q) 失败: %v", plaintext, err)
		}

		if bytes.Equal(encrypted, []byte(plaintext)) {
			t.Fatalf("加密后数据不应与明文相同")
		}

		decrypted, err := c.Decrypt(encrypted)
		if err != nil {
			t.Fatalf("Decrypt 失败: %v", err)
		}

		if string(decrypted) != plaintext {
			t.Fatalf("解密结果不匹配: got %q, want %q", string(decrypted), plaintext)
		}
	}
}

func TestNewCipherInvalidAlgorithm(t *testing.T) {
	_, err := NewCipher("UNKNOWN", "key", "iv")
	if err == nil {
		t.Fatal("应返回错误")
	}
}

func TestNewCipherInvalidKeyLength(t *testing.T) {
	// AES-256-CFB 需要 32 字节密钥
	_, err := NewCipher("AES-256-CFB", "short", "1234567890123456")
	if err == nil {
		t.Fatal("AES 短密钥应返回错误")
	}

	// SM4-CBC 需要 16 字节密钥
	_, err = NewCipher("SM4-CBC", "short", "1234567890123456")
	if err == nil {
		t.Fatal("SM4 短密钥应返回错误")
	}
}

func TestNewCipherEmptyKeyOrIV(t *testing.T) {
	_, err := NewCipher("AES-256-CFB", "", "1234567890123456")
	if err == nil {
		t.Fatal("空密钥应返回错误")
	}

	_, err = NewCipher("AES-256-CFB", "nq8QSruM68HAcNV4SwZnhe9ZQzhG4Qja", "")
	if err == nil {
		t.Fatal("空 IV 应返回错误")
	}
}

func TestSm4CbcInvalidCiphertext(t *testing.T) {
	key := "1234567890abcdef"
	iv := "abcdef1234567890"

	c, err := NewCipher("SM4-CBC", key, iv)
	if err != nil {
		t.Fatalf("NewCipher 失败: %v", err)
	}

	// 长度不是 BlockSize 的倍数
	_, err = c.Decrypt([]byte{1, 2, 3})
	if err == nil {
		t.Fatal("无效密文长度应返回错误")
	}
}

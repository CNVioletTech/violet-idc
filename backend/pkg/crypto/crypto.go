package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/tjfoc/gmsm/sm4"
)

// Cipher 加解密接口
type Cipher interface {
	Encrypt(plaintext []byte) ([]byte, error)
	Decrypt(ciphertext []byte) ([]byte, error)
}

// NewCipher 根据算法名称创建对应的加密实例
//
//	支持: "AES-256-CFB", "SM4-CBC"
func NewCipher(algorithm, key, iv string) (Cipher, error) {
	if key == "" {
		return nil, errors.New("加密密钥不能为空")
	}
	if iv == "" {
		return nil, errors.New("加密 IV 不能为空")
	}

	switch algorithm {
	case "AES-256-CFB":
		return newAesCfbCipher([]byte(key), []byte(iv))
	case "SM4-CBC":
		return newSm4CbcCipher([]byte(key), []byte(iv))
	default:
		return nil, fmt.Errorf("不支持的加密算法: %s（支持: AES-256-CFB, SM4-CBC）", algorithm)
	}
}

// ==================== AES-256（新写 GCM，兼容读旧 CFB）====================
//
// 历史实现是 AES-256-CFB + 固定 IV：所有记录复用同一 (key, IV)，属确定性、无认证加密——
// 相同证件号密文相同（可跨记录识别同一人），且 CFB 复用 IV 会泄露明文差异位、无 MAC 无法
// 检测篡改。对身份证号这类敏感 PII 不可接受。
//
// 现在**新写入**一律用 AES-256-GCM（每条随机 nonce + 认证标签），密文自描述：
//
//	magicGCM(4) || nonce(12) || gcm_ciphertext_with_tag
//
// **读取**先按新格式尝试（GCM 认证自带完整性校验）；不是新格式、或认证失败（极小概率
// 恰好以 magic 开头的旧密文）则回退旧的固定 IV CFB 解密。因此存量密文照常可读，记录被
// 重新保存时自动迁移到新格式，无需一次性重加密全表。

// magicGCM 新格式前缀（"KYC" + 版本 1）。旧 CFB 密文是任意字节，理论上可能撞前缀，
// 但 GCM 认证会挡下并回退旧格式，故不产生歧义。
var magicGCM = []byte{0x4B, 0x59, 0x43, 0x01}

type aesCipher struct {
	block    cipher.Block
	legacyIV []byte // 仅用于解密历史固定 IV CFB 密文
}

func newAesCfbCipher(key, iv []byte) (*aesCipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("AES-256 密钥长度必须为 32 字节，当前: %d", len(key))
	}
	if len(iv) != aes.BlockSize {
		return nil, fmt.Errorf("AES IV 长度必须为 %d 字节，当前: %d", aes.BlockSize, len(iv))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("创建 AES cipher 失败: %w", err)
	}
	ivCopy := make([]byte, len(iv))
	copy(ivCopy, iv)
	return &aesCipher{block: block, legacyIV: ivCopy}, nil
}

// Encrypt 新写入一律用 AES-GCM + 每条随机 nonce。
func (c *aesCipher) Encrypt(plaintext []byte) ([]byte, error) {
	gcm, err := cipher.NewGCM(c.block)
	if err != nil {
		return nil, fmt.Errorf("创建 AES-GCM 失败: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("生成随机 nonce 失败: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, len(magicGCM)+len(nonce)+len(sealed))
	out = append(out, magicGCM...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// Decrypt 先按新 GCM 格式尝试，失败/非新格式回退旧固定 IV CFB。
func (c *aesCipher) Decrypt(ciphertext []byte) ([]byte, error) {
	if gcm, err := cipher.NewGCM(c.block); err == nil {
		ns := gcm.NonceSize()
		if len(ciphertext) >= len(magicGCM)+ns+gcm.Overhead() &&
			bytes.Equal(ciphertext[:len(magicGCM)], magicGCM) {
			nonce := ciphertext[len(magicGCM) : len(magicGCM)+ns]
			sealed := ciphertext[len(magicGCM)+ns:]
			if pt, err := gcm.Open(nil, nonce, sealed, nil); err == nil {
				return pt, nil
			}
			// GCM 认证失败：回退当作旧 CFB 密文处理（见下方回退的合法性校验）
		}
	}
	// 旧格式：固定 IV CFB。
	//
	// CFB 是无认证的流模式：**任何**字节串都能"解密成功"，只是解出一堆乱码。
	// 所以这个回退分支原本等于"永不失败"——密钥换了、密文被截断、字段里本来就存的是
	// 别的东西，统统会静默返回垃圾明文，然后被当成真实身份证号展示/入库/比对，
	// 排查时也看不出任何错误。
	//
	// 新旧格式在字节层面无法可靠区分（旧密文是任意字节，可能恰好以 magic 开头），
	// 因此改为对**解出的明文**做合理性校验：本包加密的都是身份证号、姓名这类
	// 人可读文本，必须是合法 UTF-8 且不含控制字符。不满足就当作解不开返回错误，
	// 而不是把乱码交给上层。
	plaintext := make([]byte, len(ciphertext))
	stream := cipher.NewCFBDecrypter(c.block, c.legacyIV)
	stream.XORKeyStream(plaintext, ciphertext)
	if !isPlausiblePlaintext(plaintext) {
		return nil, errors.New("解密失败：密文既不是 AES-GCM 新格式，按旧 CFB 解出的也不是合法明文（密钥/IV 不匹配或数据已损坏）")
	}
	return plaintext, nil
}

// isPlausiblePlaintext 判断解出的字节是否像本包加密过的明文。
//
// 判据：合法 UTF-8，且不含控制字符（放行 \t\n\r，便于存 JSON/多行文本）。
// 随机乱码通过这道校验的概率极低（每字节都要落在合法 UTF-8 编码空间内），
// 足以把"密钥不对却静默返回垃圾"变成一个明确的错误。
func isPlausiblePlaintext(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		if r < 0x20 || r == 0x7F {
			return false
		}
	}
	return true
}

// ==================== SM4-CBC ====================

type sm4CbcCipher struct {
	key []byte
	iv  []byte
}

func newSm4CbcCipher(key, iv []byte) (*sm4CbcCipher, error) {
	if len(key) != sm4.BlockSize {
		return nil, fmt.Errorf("SM4-CBC 密钥长度必须为 %d 字节，当前: %d", sm4.BlockSize, len(key))
	}
	if len(iv) != sm4.BlockSize {
		return nil, fmt.Errorf("SM4-CBC IV 长度必须为 %d 字节，当前: %d", sm4.BlockSize, len(iv))
	}
	keyCopy := make([]byte, len(key))
	copy(keyCopy, key)
	ivCopy := make([]byte, len(iv))
	copy(ivCopy, iv)
	return &sm4CbcCipher{key: keyCopy, iv: ivCopy}, nil
}

// Encrypt 新写入用 SM4-GCM（每条随机 nonce + 认证标签），格式与 AES 路径一致：
//
//	magicGCM(4) || nonce(12) || gcm_ciphertext_with_tag
//
// 与 AES 同理：原来的固定 IV CBC 是确定性加密（相同明文密文相同）且无完整性校验。
func (c *sm4CbcCipher) Encrypt(plaintext []byte) ([]byte, error) {
	block, err := sm4.NewCipher(c.key)
	if err != nil {
		return nil, fmt.Errorf("创建 SM4 cipher 失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("创建 SM4-GCM 失败: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("生成随机 nonce 失败: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, len(magicGCM)+len(nonce)+len(sealed))
	out = append(out, magicGCM...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// Decrypt 先按新 GCM 格式尝试，非新格式/认证失败回退旧固定 IV CBC（存量密文可读）。
func (c *sm4CbcCipher) Decrypt(ciphertext []byte) ([]byte, error) {
	block, err := sm4.NewCipher(c.key)
	if err != nil {
		return nil, fmt.Errorf("创建 SM4 cipher 失败: %w", err)
	}
	if gcm, err := cipher.NewGCM(block); err == nil {
		ns := gcm.NonceSize()
		if len(ciphertext) >= len(magicGCM)+ns+gcm.Overhead() &&
			bytes.Equal(ciphertext[:len(magicGCM)], magicGCM) {
			nonce := ciphertext[len(magicGCM) : len(magicGCM)+ns]
			sealed := ciphertext[len(magicGCM)+ns:]
			if pt, err := gcm.Open(nil, nonce, sealed, nil); err == nil {
				return pt, nil
			}
			// 认证失败：回退当作旧 CBC 密文处理
		}
	}
	// 旧格式：固定 IV CBC
	if len(ciphertext) == 0 || len(ciphertext)%sm4.BlockSize != 0 {
		return nil, errors.New("SM4-CBC 密文长度无效")
	}
	plaintext := make([]byte, len(ciphertext))
	mode := cipher.NewCBCDecrypter(block, c.iv)
	mode.CryptBlocks(plaintext, ciphertext)
	unpadded, err := pkcs7Unpad(plaintext, sm4.BlockSize)
	if err != nil {
		return nil, err
	}
	// 同 AES 回退：PKCS7 校验只能挡掉约 255/256 的错误密钥，剩下的会变成乱码明文。
	if !isPlausiblePlaintext(unpadded) {
		return nil, errors.New("解密失败：密文既不是 SM4-GCM 新格式，按旧 CBC 解出的也不是合法明文（密钥/IV 不匹配或数据已损坏）")
	}
	return unpadded, nil
}

// ==================== PKCS7 Padding ====================

// pkcs7Pad 已删除：新写入走 GCM（流式，无需分组填充）。
// pkcs7Unpad 保留，用于解开历史 SM4-CBC 密文。

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("pkcs7: 数据为空")
	}
	padding := int(data[len(data)-1])
	if padding == 0 || padding > blockSize {
		return nil, errors.New("pkcs7: 填充值无效")
	}
	for i := len(data) - padding; i < len(data); i++ {
		if data[i] != byte(padding) {
			return nil, errors.New("pkcs7: 填充内容不一致")
		}
	}
	return data[:len(data)-padding], nil
}

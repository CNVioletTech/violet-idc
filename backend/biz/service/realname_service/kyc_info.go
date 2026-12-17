package realname_service

import (
	"encoding/base64"
	"strings"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
)

// 人工实名材料（tenants.real_name_info / extra）里的证件号保护。
//
// 人工提交这条路径以前是把用户填的 JSON 原样落 jsonb：身份证号明文进库、
// 明文出现在管理端待审列表里，和插件核验那条路径（cert_no 只存掩码、
// 全量号另存 cert_no_enc 密文）完全不是一个标准。
//
// 这里补齐两侧：
//   - 落库前：证件号字段替换成掩码，全量号加密后另存到 <key>_enc（base64 密文）；
//     加密器没配时保持原样并由调用方告警——人工审核还得看得见材料，
//     但至少不会静默丢数据。
//   - 出库时（待审列表）：一律掩码，且剥掉所有 _enc 密文字段，
//     密文不该跟着列表接口跑到浏览器里。

// certNoKeyHints 证件号字段名（归一化后：去掉下划线/连字符、转小写）。
var certNoKeyHints = map[string]bool{
	"idcard": true, "idcardno": true, "idcardnumber": true,
	"certno": true, "certnumber": true, "certificateno": true,
	"idno": true, "idnumber": true, "identityno": true, "identitycard": true,
	"passportno": true, "passportnumber": true,
	"legalpersonidcard": true, "legalidcard": true,
}

func normalizeKey(k string) string {
	r := strings.NewReplacer("_", "", "-", "", " ", "")
	return r.Replace(strings.ToLower(strings.TrimSpace(k)))
}

// IsCertNoKey 判断某个字段名是否装着证件号。
func IsCertNoKey(k string) bool {
	return certNoKeyHints[normalizeKey(k)]
}

// MaskCertNo 证件号掩码（导出版，供其它服务复用同一口径）。
func MaskCertNo(no string) string { return maskCertNo(no) }

// ProtectCertFields 就地处理一份实名材料 map：证件号字段改成掩码，
// 全量号加密后写入 <key>_enc。返回是否真的加密成功（false = 加密器不可用，
// 调用方应告警；此时字段保持原样，不做静默丢弃）。
func ProtectCertFields(m map[string]any) bool {
	if len(m) == 0 {
		return true
	}
	encrypted := true
	for k, v := range m {
		if !IsCertNoKey(k) {
			continue
		}
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}
		enc, err := encryptCertNo(s)
		if err != nil {
			encrypted = false
			continue
		}
		m[k] = maskCertNo(s)
		m[k+"_enc"] = base64.StdEncoding.EncodeToString(enc)
	}
	return encrypted
}

// MaskInfoJSON 把一段实名材料 JSON 里的证件号打码、并剥掉 _enc 密文字段。
// 解析不了（不是 JSON 对象）时返回空串——宁可让管理端少看一段，
// 也不把没经过打码的原文直接透出去。
func MaskInfoJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var m map[string]any
	if err := sonic.UnmarshalString(raw, &m); err != nil {
		return ""
	}
	for k, v := range m {
		if strings.HasSuffix(k, "_enc") {
			delete(m, k)
			continue
		}
		if !IsCertNoKey(k) {
			continue
		}
		if s, ok := v.(string); ok {
			m[k] = maskCertNo(s)
		}
	}
	out, err := sonic.MarshalString(m)
	if err != nil {
		return ""
	}
	return out
}

// decryptCertNo 解开 ProtectCertFields 写下的 <key>_enc（base64(密文)）。
// 与 encryptCertNo 用同一把 cipher；任何一步失败都归到 ErrCipherUnavailable，
// 不把 base64/AES 的内部错误往上抛（对调用方来说都是"这条读不出来"）。
func decryptCertNo(b64 string) (string, error) {
	if globals.RealKycCipher == nil {
		return "", ErrCipherUnavailable
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return "", ErrCipherUnavailable
	}
	plain, err := globals.RealKycCipher.Decrypt(raw)
	if err != nil {
		return "", ErrCipherUnavailable
	}
	return string(plain), nil
}

// RevealInfoJSON 与 MaskInfoJSON 相反：把 <key>_enc 解密后还原成 <key> 的全量号，
// 并剥掉 _enc 字段本身（密文没必要跟着响应走）。
//
// 返回值第二个是"本段里是否真的还原出了至少一个证件号"——上层据此判断
// 是不是要回 ErrFullCertUnavailable（历史数据只有明文/掩码、没有密文时）。
func RevealInfoJSON(raw string) (string, bool, error) {
	if strings.TrimSpace(raw) == "" {
		return "", false, nil
	}
	var m map[string]any
	if err := sonic.UnmarshalString(raw, &m); err != nil {
		return "", false, nil
	}
	revealed := false
	for k, v := range m {
		if !strings.HasSuffix(k, "_enc") {
			continue
		}
		delete(m, k)
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}
		plain, err := decryptCertNo(s)
		if err != nil {
			return "", false, err
		}
		m[strings.TrimSuffix(k, "_enc")] = plain
		revealed = true
	}
	out, err := sonic.MarshalString(m)
	if err != nil {
		return "", false, nil
	}
	return out, revealed, nil
}

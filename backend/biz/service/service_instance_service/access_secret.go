package service_instance_service

// 实例接入信息（extra.access）里的初始密码保护。
//
// 开通/重装拿到的 access_info 里带着这台机器的初始 root 口令，原来是**明文**
// 落进 service_instances.extra 这个 jsonb 列，然后原样跟着实例详情接口回给前端。
// 两个问题各自独立：
//   - 落盘明文：库被拖走 / DBA 顺手一 SELECT，就是一批可直接登录的机器口令；
//     备份、从库、慢查询日志里也都跟着有一份。
//   - 长期可读：初始密码本该是"给你一次，赶紧改掉"，明文留在 extra 里等于
//     它永远可读，用户改没改密码都一样。
//
// 这里补的是第一条：密码字段加密后存 <key>_enc，读取展示时解密回 <key>。
// 用 globals.RealKycCipher 而不是另起一把密钥：多一套密钥就多一份轮换/备份/
// 泄露面，而这里存的同样是"泄漏即失陷"的凭据，保护级别本就该一致。
//
// 加密器没配时**不存密码**（键直接丢掉），只在本次响应里返回一次。
// 明文落盘和"存了但存得跟没加密一样"都不可接受，宁可让用户这一次记牢。

import (
	"context"
	"encoding/base64"
	"strings"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// secretKeyHints 归一化后只要**包含**其中任一片段，就按凭据处理。
//
// 从"精确名单"改成"子串匹配"是因为名单的失败方式是单向的：漏掉一个键名
// （渠道插件下一次多回一个 vnc_pass / api_token / access_key）就是一条明文
// 凭据落库，而这种漏网只会在事故复盘时被发现。反过来，误判一个不敏感的键
// 只是让它多绕一次加解密，对用户完全无感。
//
// pwd 单列是因为它不含 "pass"；key 会顺带命中 public_key/ssh_key 这类
// 本来就不必藏的字段，那点开销换掉"漏一个私钥"的风险，很划算。
var secretKeyHints = []string{"pass", "secret", "token", "key", "pwd"}

var keyNormalizer = strings.NewReplacer("_", "", "-", "", " ", "")

func normalizeAccessKey(k string) string {
	return keyNormalizer.Replace(strings.ToLower(strings.TrimSpace(k)))
}

// isPasswordKey 判断字段名是否装着凭据。
func isPasswordKey(k string) bool {
	n := normalizeAccessKey(k)
	for _, hint := range secretKeyHints {
		if strings.Contains(n, hint) {
			return true
		}
	}
	return false
}

// protectAccessInfo 返回一份**可安全落库**的 access 副本：
// 密码字段加密成 <key>_enc（base64 密文），明文键移除。
//
// 不就地改传入的 map：调用方还要把原始 access（含明文密码）作为本次响应
// 一次性返回给用户，改坏了用户就再也拿不到初始密码了。
func protectAccessInfo(ctx context.Context, access map[string]any) map[string]any {
	return protectAccessMap(ctx, access, 0)
}

// maxAccessDepth 递归深度上限，防御渠道插件返回自引用/超深结构导致栈溢出。
// 真实的 access 结构不会超过两三层。
const maxAccessDepth = 8

// protectAccessMap 递归处理一层 access。
//
// 必须递归：渠道插件回的接入信息不都是平的 —— mofang 之类把面板信息塞进
// access.panel = {url, user, password}，只扫顶层等于这类渠道的密码全部明文落库。
//
// 超过深度上限时**整棵子树丢弃**（返回 nil），不能原样返回：
// 原样返回等于"套得够深就不加密"，而这个结构完全由渠道插件说了算 ——
// 把密码塞进第 9 层 map 就能让它明文落库。真实 access 不超过两三层，
// 到这个深度的一定是异常结构，宁可丢掉接入信息也不能留明文凭据。
func protectAccessMap(ctx context.Context, access map[string]any, depth int) map[string]any {
	if depth > maxAccessDepth {
		hlog.CtxWarnf(ctx, "access: 嵌套层级超过 %d，该子树整体丢弃（可能含未加密凭据）", maxAccessDepth)
		return nil
	}
	if len(access) == 0 {
		return access
	}
	out := make(map[string]any, len(access))
	for k, v := range access {
		if nested, ok := v.(map[string]any); ok {
			if sub := protectAccessMap(ctx, nested, depth+1); sub != nil {
				out[k] = sub
			}
			continue
		}
		if !isPasswordKey(k) {
			out[k] = v
			continue
		}
		s, ok := v.(string)
		if !ok {
			// 只加密字符串值。数字端口号叫 key、布尔开关叫 use_token 之类的字段
			// 同样会命中子串匹配，把它们也吃掉会让接入信息缺字段。
			out[k] = v
			continue
		}
		if s == "" {
			continue
		}
		if globals.RealKycCipher == nil {
			// 没有加密器就不留：明文落盘的代价比"这次没存下来"大得多
			hlog.CtxWarnf(ctx, "access: 加密器未配置(APP_SECURITY_REAL_KYC_*)，"+
				"实例初始密码不落库，仅本次响应返回一次")
			continue
		}
		enc, err := globals.RealKycCipher.Encrypt([]byte(s))
		if err != nil {
			hlog.CtxErrorf(ctx, "access: 初始密码加密失败，不落库: %v", err)
			continue
		}
		out[k+"_enc"] = base64.StdEncoding.EncodeToString(enc)
	}
	return out
}

// revealAccessInfo 就地把 extra.access 里的 <key>_enc 解密还原成 <key>，
// 并剥掉 _enc 本身（密文没必要跟着响应跑）。
//
// 解不开时**只删密文、不写明文**：密钥换过、或这行是别的环境导过来的，
// 那就当作"没有可展示的密码"，绝不把 base64 密文当密码显示给用户。
func revealAccessInfo(m map[string]any) {
	access, ok := m["access"].(map[string]any)
	if !ok || len(access) == 0 {
		return
	}
	revealAccessMap(access, 0)
}

// revealAccessMap 与 protectAccessMap 对称地递归解密一层。
func revealAccessMap(access map[string]any, depth int) {
	if depth > maxAccessDepth {
		return
	}
	for k, v := range access {
		if nested, ok := v.(map[string]any); ok {
			revealAccessMap(nested, depth+1)
			continue
		}
		if !strings.HasSuffix(k, "_enc") {
			continue
		}
		delete(access, k)
		base := strings.TrimSuffix(k, "_enc")
		if !isPasswordKey(base) {
			continue
		}
		s, ok := v.(string)
		if !ok || s == "" || globals.RealKycCipher == nil {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			continue
		}
		plain, err := globals.RealKycCipher.Decrypt(raw)
		if err != nil {
			continue
		}
		access[base] = string(plain)
	}
}

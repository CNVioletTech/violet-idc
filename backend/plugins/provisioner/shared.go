package provisioner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
)

// 几个开通插件共用的小工具。原先写在魔方 / 魔方财务的文件里，Proxmox、PVE 云、HTTP 驱动也在用；
// 上游对接（魔方云、魔方财务、V10、通用上游、xinssl）是商业版功能，社区版构建里那些文件不编译，
// 所以公共部分挪到这里。

// customerContact 租户所有者的联系方式（用作魔方云用户名/邮箱/手机）。
type customerContact struct {
	Email, Phone, Username, TenantName string
}

// truncate 截断上游响应体用于错误信息。
// 按 rune 切：上游返回的是中文 JSON，按字节切会把一个 UTF-8 字符劈成两半，
// 错误信息尾巴上留个乱码字节。
func truncate(b []byte) string {
	r := []rune(string(b))
	if len(r) > 200 {
		return string(r[:200])
	}
	return string(r)
}

func anyToStr(v any) string {
	switch n := v.(type) {
	case nil:
		return ""
	case string:
		return n
	case float64:
		return strconv.FormatInt(int64(n), 10)
	case int64:
		return strconv.FormatInt(n, 10)
	case int:
		return strconv.Itoa(n)
	case bool:
		return strconv.FormatBool(n)
	}
	return fmt.Sprintf("%v", v)
}

func specInt(specs map[string]any, key string) int {
	v, ok := specs[key]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}

// extraInt 从 ProvisionRequest.Extra（商品开通参数）取整数值（值可能是 string/数字）。
func extraInt(extra map[string]any, key string) int {
	if extra == nil {
		return 0
	}
	switch n := extra[key].(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func anyToFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	case string:
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	return 0
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func loadCustomerContact(ctx context.Context, tenantID int64) (*customerContact, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errors.New("mofang: 数据库不可用")
	}
	var c customerContact
	var email, phone, name *string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT u.email, u.phone, u.username, t.name
		  FROM tenants t JOIN users u ON u.id = t.user_id
		 WHERE t.id = $1`, tenantID).Scan(&email, &phone, &c.Username, &name); err != nil {
		return nil, fmt.Errorf("mofang: 读取租户 %d 联系方式失败: %w", tenantID, err)
	}
	if email != nil {
		c.Email = strings.TrimSpace(*email)
	}
	if phone != nil {
		c.Phone = strings.TrimSpace(*phone)
	}
	if name != nil {
		c.TenantName = strings.TrimSpace(*name)
	}
	return &c, nil
}

// upstreamUsername 魔方云用户名：邮箱 → 手机号 → smart_<租户ID>。
// 用联系方式而不是本站用户名：客户在魔方云面板登录时看到的是自己认得的标识，
// 也避免和魔方云里已有的同名用户撞上。
func upstreamUsername(c *customerContact, tenantID int64) string {
	if c != nil && c.Email != "" {
		return strings.ToLower(c.Email)
	}
	if c != nil && c.Phone != "" {
		return c.Phone
	}
	return fmt.Sprintf("smart_%d", tenantID)
}

// randomPassword 16 位，含大小写字母、数字与符号（魔方云未公布规则，按最严格的来）。
func randomPassword() (string, error) {
	const lower, upper, digit, sym = "abcdefghjkmnpqrstuvwxyz", "ABCDEFGHJKLMNPQRSTUVWXYZ", "23456789", "!@#%^*"
	all := lower + upper + digit + sym
	pick := func(set string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return 0, err
		}
		return set[n.Int64()], nil
	}
	buf := make([]byte, 16)
	for i, set := range []string{lower, upper, digit, sym} {
		b, err := pick(set)
		if err != nil {
			return "", err
		}
		buf[i] = b
	}
	for i := 4; i < len(buf); i++ {
		b, err := pick(all)
		if err != nil {
			return "", err
		}
		buf[i] = b
	}
	// 洗牌，别让前四位固定类型
	for i := len(buf) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		j := int(n.Int64())
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf), nil
}

// instanceTenantID 实例所属租户。
func instanceTenantID(ctx context.Context, instanceID int64) (int64, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, errors.New("数据库不可用")
	}
	var tid int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id FROM service_instances WHERE id = $1`, instanceID).Scan(&tid); err != nil {
		return 0, fmt.Errorf("读取实例 %d 归属失败: %w", instanceID, err)
	}
	return tid, nil
}

// mofangPassword 生成 16 位随机初始密码：大小写字母 + 数字 + 符号。
// 魔方云的校验（重装接口原话）：6 位以上，不能以 "/" 开头，只能是大小写字母、数字
// 和 ~!@#$&*()_-+=|{}[];:<>?,./ 里的符号，且必须同时含小写、大写、数字。
// `%` `^` 不在白名单里——线上联调第一次重装就是被这个拒的。符号只取几个
// 不会在 shell/URL 里惹麻烦的；首字符固定用字母，避开 "/" 开头的规则。
func mofangPassword() string {
	const upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	const lower = "abcdefghijkmnpqrstuvwxyz"
	const digit = "23456789"
	const sym = "!@#*_-+="
	all := upper + lower + digit + sym
	buf := make([]byte, 16)
	buf[0] = upper[randIndex(len(upper))]
	buf[1] = lower[randIndex(len(lower))]
	buf[2] = digit[randIndex(len(digit))]
	buf[3] = sym[randIndex(len(sym))]
	for i := 4; i < len(buf); i++ {
		buf[i] = all[randIndex(len(all))]
	}
	for i := len(buf) - 1; i > 0; i-- {
		j := randIndex(i + 1)
		buf[i], buf[j] = buf[j], buf[i]
	}
	// 首字符必须是字母：既满足"不能以 / 开头"，也避免以符号开头在部分面板/脚本里被当成参数
	if !((buf[0] >= 'A' && buf[0] <= 'Z') || (buf[0] >= 'a' && buf[0] <= 'z')) {
		for i := 1; i < len(buf); i++ {
			if (buf[i] >= 'A' && buf[i] <= 'Z') || (buf[i] >= 'a' && buf[i] <= 'z') {
				buf[0], buf[i] = buf[i], buf[0]
				break
			}
		}
	}
	return string(buf)
}

// randIndex [0,n) 的密码学随机数；rand 失败时退回 0（只影响随机性，不影响正确性）。
func randIndex(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

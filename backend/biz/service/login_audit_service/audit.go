// Package login_audit_service 统一写入登录审计（login_records）。
//
// 单独成包是为了绕开导入环：客户登录发生在 biz/middleware，而管理员登录在
// biz/service/admin_service，后者又依赖 biz/middleware 签发令牌 ——
// 审计代码放进任何一侧，另一侧都无法引用。
//
// 审计属于旁路：写失败一律只记 WARN 日志后继续，绝不能因为日志没写进去
// 就把认证通过的人挡在门外，也不能因此把本该拒绝的请求放行。
package login_audit_service

import (
	"context"
	"net/netip"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/useragent"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 登录结果（login_records.result）
const (
	ResultSuccess = int16(1)
	ResultFail    = int16(2)
)

// 登录方式（login_records.login_type）
const (
	LoginTypePassword = int16(0) // 账号密码
	LoginTypeTotp     = int16(1) // 账号密码 + 双因子
	LoginTypeOAuth    = int16(2) // 第三方登录（微信等），没有密码可校验
	// LoginTypeImpersonate 管理员「以该客户登录」签发的会话（biz/handler/crm/impersonate.go）。
	// 单独一个枚举值：客户的登录记录里要能一眼分出哪些会话不是他本人开的。
	LoginTypeImpersonate = int16(3)
	// LoginTypeCode 邮箱 / 手机验证码登录（无密码）。
	LoginTypeCode = int16(4)
	// LoginTypeRegister 注册即登录签发的首个会话（可能来自密码、验证码或第三方注册）。
	LoginTypeRegister = int16(5)
)

// 登录主体（login_records.subject_type）：管理端和客户端共用一张表，
// 靠这一列区分，否则客户的 admin_id 为空时无从判断这行是谁的。
const (
	SubjectAdmin = "admin"
	SubjectUser  = "user"
)

// 失败原因枚举（login_records.fail_reason）。
//
// 这一列只允许取以下常量。登录日志是运维日常翻阅、还能导出的页面，
// 一旦把密码、TOTP 动态码、令牌之类的凭据拼进去，等于把凭据明文摊在所有
// 有日志查看权限的人面前，还会跟着备份一起流出去。
const (
	ReasonAccountNotFound = "account_not_found" // 用户名不存在
	ReasonAccountDisabled = "account_disabled"  // 账号状态为已禁用（status=3，管理员封禁）
	ReasonAccountLocked   = "account_locked"    // 失败次数超限，locked_until 未到期的临时锁
	// ReasonAccountStatusLocked 账号状态为已锁定（status=4）。
	//
	// 不复用 account_locked：那个是失败计数触发的临时锁，30 分钟后自己解开，
	// 客服看到只需要让客户等一会儿；status=4 是管理员/风控显式置的状态，
	// 不会自己过期，必须有人去后台改回来。两者解决办法完全相反，
	// 记成同一个值会把客服导向"再等 30 分钟"这条永远等不到头的路。
	ReasonAccountStatusLocked = "account_status_locked"
	ReasonPasswordIncorrect   = "password_incorrect" // 密码错误
	ReasonTotpInvalid         = "totp_invalid"       // 双因子动态码错误
)

// Event 一次登录尝试的审计事实。
type Event struct {
	// AdminId 为 0 表示主体不是管理员或压根查不到（用户名不存在），落库写 NULL。
	// 客户登录同样填 0：admin_id 上有指向 admins(id) 的外键，客户 ID 写进去必然违反约束。
	AdminId     int64
	Username    string
	SubjectType string
	LoginType   int16
	Result      int16
	FailReason  string
	TenantId    int64
	// Comments 备注（可空）。模拟登录写「管理员 X(id) 以该客户身份登录」，普通登录留空。
	Comments string
}

var recordRepo = repo.NewLoginRecordRepo()

// Record 写一条登录审计。失败只记日志，不返回错误 —— 调用方本就无从补救。
func Record(ctx context.Context, c *app.RequestContext, ev Event) {
	if c == nil {
		return
	}

	os, browser, device := useragent.Parse(string(c.GetHeader("User-Agent")))
	record := &entity.LoginRecord{
		AdminId:     zeronull.Int8(ev.AdminId),
		Username:    sanitizeUsername(ev.Username),
		Os:          zeronull.Text(os),
		Device:      zeronull.Text(device),
		Browser:     zeronull.Text(browser),
		Ip:          ParseClientIP(c.ClientIP()),
		LoginType:   ev.LoginType,
		TenantId:    ev.TenantId,
		Result:      ev.Result,
		FailReason:  zeronull.Text(ev.FailReason),
		SubjectType: ev.SubjectType,
		Comments:    zeronull.Text(ev.Comments),
	}
	if !recordRepo.Create(ctx, record) {
		hlog.CtxWarnf(ctx, "login audit: write login_records failed, subject=%s username=%s result=%d reason=%s",
			ev.SubjectType, ev.Username, ev.Result, ev.FailReason)
	}
}

// RecordFailure 记一次失败登录。
//
// 用户名不存在时 adminId 传 0（列可空，正是为了留住撞库扫号这类最有价值的失败样本）。
func RecordFailure(ctx context.Context, c *app.RequestContext, subjectType string, adminId int64, username, reason string, loginType int16, tenantId int64) {
	Record(ctx, c, Event{
		AdminId:     adminId,
		Username:    username,
		SubjectType: subjectType,
		LoginType:   loginType,
		Result:      ResultFail,
		FailReason:  reason,
		TenantId:    tenantId,
	})
}

// login_records.username 是 varchar(64)
const usernameMaxLen = 64

// sanitizeUsername 把攻击者随手送来的用户名整理成 varchar(64) 一定收得下的样子。
//
// 失败登录记的用户名长度和内容都不可控，任何一种让 INSERT 报错的写法
// 都等于给了对方一个"让自己不被审计"的开关，所以三种情况都要提前挡掉：
//   - 含 0x00：PostgreSQL 直接以 invalid byte sequence for encoding "UTF8" 拒收整条 INSERT
//   - 非法 UTF-8 字节序列：同上（表单绑定不像 encoding/json 那样会替换成 U+FFFD）
//   - 超长：报 value too long
//
// 截断按字符（不是字节）算，varchar(n) 的 n 数的也是字符。
func sanitizeUsername(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	r := []rune(s)
	if len(r) <= usernameMaxLen {
		return s
	}
	return string(r[:usernameMaxLen])
}

// ParseClientIP 把 ClientIP() 的字符串转成 inet 列需要的 netip.Addr。
// 解析不出来时退回 0.0.0.0（列为 NOT NULL），与 pkg/middleware 的操作日志保持一致。
func ParseClientIP(ipStr string) netip.Addr {
	ipStr = strings.TrimSpace(ipStr)
	// 代理链形如 "1.2.3.4, 5.6.7.8" 时取第一跳
	if idx := strings.IndexByte(ipStr, ','); idx >= 0 {
		ipStr = strings.TrimSpace(ipStr[:idx])
	}
	if ip, err := netip.ParseAddr(ipStr); err == nil && ip.IsValid() {
		return ip
	}
	return netip.IPv4Unspecified()
}

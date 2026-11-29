package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/hertz-contrib/jwt"
)

// IdentityKeyJTI 令牌唯一标识（JWT 标准的 jti 声明）。
//
// 没有它就没法做吊销：JWT 是自包含的，签出去之后服务端不留任何记录，
// 登出、改密、管理员强制下线都只是前端把令牌删了而已 ——
// 令牌本身在到期前一直有效，被复制走的那份照样能用。
const IdentityKeyJTI = "jti"

// revokedKeyPrefix 黑名单在缓存里的键前缀。
//
// 存黑名单而不是白名单：正常情况下没人登出，黑名单几乎是空的；
// 白名单则要为每一个活跃令牌维护一条记录，缓存挂掉时会把所有人踢下线。
const revokedKeyPrefix = "auth:revoked:"

// NewJTI 生成一个令牌唯一标识。
//
// 用 crypto/rand 而不是自增/时间戳：jti 会被写进黑名单键，
// 可预测的话攻击者能提前占位，把别人还没签发的令牌先拉黑。
func NewJTI() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand 失败在实践中等于系统熵源坏了。这里退化成时间戳，
		// 让登录仍然可用（吊销能力降级），而不是让所有人登不进来。
		hlog.Errorf("[AUTH] 生成 jti 失败，已退化为时间戳: %v", err)
		return "ts-" + time.Now().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}

// RevokeJTI 把一个令牌标识写进黑名单，TTL 取令牌的剩余有效期。
//
// TTL 必须等于剩余有效期，不能拍一个固定值：
//   - 短了，令牌还没过期黑名单就掉了，登出等于没登出；
//   - 长了，黑名单会无限堆积（登出是高频操作），把缓存撑爆。
//
// expiresAt 为零值时按刷新令牌 TTL 兜底。
func RevokeJTI(ctx context.Context, jti string, expiresAt time.Time) {
	if jti == "" {
		return
	}
	cacheClient := globals.CacheClient
	if cacheClient == nil {
		hlog.CtxWarnf(ctx, "[AUTH] 缓存未初始化，令牌吊销未生效: jti=%s", jti)
		return
	}
	// TTL 取「剩余有效期」与「刷新令牌 TTL」的较大者。
	//
	// 只用剩余有效期是不够的：令牌可以在 MaxRefresh 窗口内换新的，
	// 而刷新出来的令牌沿用同一个 jti（见 jwt_auth.go 的 RefreshHandler 注释）。
	// 黑名单若按旧令牌那点残余时间过期，刷新出来的那张就"洗白"了。
	//
	// 兜底值必须是**刷新令牌 TTL**（= MaxRefresh 窗口）而不是访问令牌 TTL：
	// 一张已登出的令牌能被反复刷新的窗口长度就是 MaxRefresh，黑名单短于它
	// 就意味着"等黑名单过期再来刷新"即可绕过登出。与 pwdChangedTTL() 同一条口径。
	fallback := 168 * time.Hour
	if globals.Cfg != nil && globals.Cfg.Security.JWT.RefreshTokenTTL > 0 {
		fallback = globals.Cfg.Security.JWT.RefreshTokenTTL
	}
	ttl := max(time.Until(expiresAt), fallback)
	if err := cacheClient.Set(ctx, revokedKeyPrefix+jti, "1", ttl); err != nil {
		hlog.CtxErrorf(ctx, "[AUTH] 写入令牌黑名单失败: jti=%s err=%v", jti, err)
	}
}

// IsJTIRevoked 查询令牌是否已被吊销。
//
// 缓存不可用时放行（fail-open）：吊销是在"令牌本来就有效"之上的额外一道闸，
// 而 Redis 抖一下就把全站所有已登录用户踢出去，造成的损失远大于
// 让个别已登出的令牌多活几分钟。缓存故障会打 Error 日志。
func IsJTIRevoked(ctx context.Context, jti string) bool {
	if jti == "" {
		return false
	}
	cacheClient := globals.CacheClient
	if cacheClient == nil {
		return false
	}
	revoked, err := cacheClient.Exists(ctx, revokedKeyPrefix+jti)
	if err != nil {
		hlog.CtxErrorf(ctx, "[AUTH] 查询令牌黑名单失败（已放行）: jti=%s err=%v", jti, err)
		return false
	}
	return revoked
}

// JTIFromClaims 从当前请求的令牌声明里取 jti。
func JTIFromClaims(ctx context.Context, c *app.RequestContext) string {
	claims := jwt.ExtractClaims(ctx, c)
	if claims == nil {
		return ""
	}
	jti, _ := claims[IdentityKeyJTI].(string)
	return jti
}

// tokenExpiry 从声明里取 exp（JWT 标准声明，数值为 Unix 秒）。
func tokenExpiry(claims jwt.MapClaims) time.Time {
	if claims == nil {
		return time.Time{}
	}
	switch exp := claims["exp"].(type) {
	case float64:
		return time.Unix(int64(exp), 0)
	case int64:
		return time.Unix(exp, 0)
	}
	return time.Time{}
}

// RevokeCurrentToken 吊销当前请求所携带的令牌（登出用）。
func RevokeCurrentToken(ctx context.Context, c *app.RequestContext) {
	claims := jwt.ExtractClaims(ctx, c)
	if claims == nil {
		return
	}
	jti, _ := claims[IdentityKeyJTI].(string)
	RevokeJTI(ctx, jti, tokenExpiry(claims))
}

// requestTokenRevoked 判断当前请求的令牌是否已被吊销，供两个 Authorizator 复用。
func requestTokenRevoked(ctx context.Context, c *app.RequestContext) bool {
	return IsJTIRevoked(ctx, JTIFromClaims(ctx, c))
}

// —— 按主体维度失效（改密 / 强制下线 / 禁用 / 删除） ——
//
// jti 黑名单只能点名吊销**见过的**那一张令牌。改密码时，同一个账号手上
// 可能还有若干张服务端从未记录过的令牌（另一台设备、被复制走的那份）。
// 逐张拉黑做不到，于是记一个「该主体的密码改于何时」的时间戳：
// 任何签发时刻不晚于它的令牌一律拒绝——一次写入，全设备下线。
//
// 精度是**微秒**：时间戳记 Unix 微秒，令牌里另带一个签发微秒（IdentityKeyIssuedUs）。
// 原先两边都是整秒、按 <= 比较，改密后同一秒内用新密码登录拿到的新令牌也被判成
// "改密之前签发"，第一次请求就 401（冒烟 6.2-2）。改成 < 又会放过同一秒里、
// 改密之前签出的旧令牌。细到微秒两者都能分清（毫秒在进程内测试里仍会撞上同一刻）。

// IdentityKeyIssuedUs 令牌签发时刻（Unix 微秒）。float64 能精确表示到 2255 年。
//
// 库写的 orig_iat 只到秒，分不清"吊销前一刻"和"吊销后一刻"签的令牌。
// 刷新时库会把全部声明原样拷进新令牌，所以它记的是这条会话最初签发的时刻；
// 刷新本身在改密后会被 refreshAllowed 拦下，不存在"刷新后变新"的绕过。
const IdentityKeyIssuedUs = "iat_us"

// pwdChangedKeyPrefix 改密时间戳在缓存里的键前缀。
const pwdChangedKeyPrefix = "auth:pwdchanged:"

// SubjectUser / SubjectAdmin 主体类型，构成缓存键的中段。
const (
	SubjectUser  = "user"
	SubjectAdmin = "admin"
)

// pwdChangedKey 拼出 auth:pwdchanged:<user|admin>:<id>。
func pwdChangedKey(subject string, id int64) string {
	return pwdChangedKeyPrefix + subject + ":" + strconv.FormatInt(id, 10)
}

// pwdChangedTTL 时间戳的存活时长，取 MaxRefresh（刷新令牌 TTL）。
//
// 超过这个窗口后，改密前签发的令牌无论如何都刷不动、也早已过期，
// 时间戳再留着只是占缓存。
func pwdChangedTTL() time.Duration {
	if globals.Cfg != nil && globals.Cfg.Security.JWT.RefreshTokenTTL > 0 {
		return globals.Cfg.Security.JWT.RefreshTokenTTL
	}
	return 168 * time.Hour
}

// MarkPasswordChanged 记下某主体的改密时刻（Unix 微秒）。改密成功后调用。
func MarkPasswordChanged(ctx context.Context, subject string, id int64) {
	if id <= 0 {
		return
	}
	cacheClient := globals.CacheClient
	if cacheClient == nil {
		hlog.CtxWarnf(ctx, "[AUTH] 缓存未初始化，改密后旧令牌未失效: %s=%d", subject, id)
		return
	}
	now := strconv.FormatInt(time.Now().UnixMicro(), 10)
	if err := cacheClient.Set(ctx, pwdChangedKey(subject, id), now, pwdChangedTTL()); err != nil {
		hlog.CtxErrorf(ctx, "[AUTH] 写入改密时间戳失败: %s=%d err=%v", subject, id, err)
	}
}

// MarkForceLogout 管理员强制下线：作废该主体在此刻之前签发的全部令牌。
//
// 复用改密时间戳那条通道（同一个缓存键），而不是新起一套：两者要表达的是
// 同一件事 —— "该主体此刻之前的所有会话一律作废"，而检查点已经铺齐了
// （authorizeUser / JWTAuthOptional / refreshAllowed 都会比对它）。
// 另起一个键就得在这三处各加一次比对，漏一处就是一条绕过路径。
//
// 为什么强制下线不能只靠 jti 黑名单：黑名单只能点名吊销**服务端见过的**令牌，
// 而在线会话表（pkg/online）每个用户最多保留 10 张令牌、超出按 exp 最早的淘汰。
// 也就是说被踢的人只要在被踢之前连开 11 个会话，最早那张就会被挤出集合，
// ForceLogout 遍历不到它 —— 那张令牌一直有效到自然过期。主体级时间戳
// 与集合上限无关，多少张令牌都一起失效。
//
// 注意 fail-open 与 MarkPasswordChanged 一致：缓存不可用时只记日志。
// 禁用 / 删除账号也走这里（见 subject_active.go）：同时清掉本进程里"账号可用"的缓存，
// 缓存写失败时，鉴权路径上的账号状态检查照样能拦住。
func MarkForceLogout(ctx context.Context, subject string, id int64) {
	MarkPasswordChanged(ctx, subject, id)
	forgetSubjectActive(subject, id)
}

// tokenIssuedBeforePasswordChange 判断令牌是否签发于改密之前。
//
// 与 IsJTIRevoked 一样 fail-open：缓存故障时放行，Redis 抖一下不该把
// 全站已登录用户踢下线。
func tokenIssuedBeforePasswordChange(ctx context.Context, claims jwt.MapClaims, subject string, id int64) bool {
	if id <= 0 || claims == nil {
		return false
	}
	cacheClient := globals.CacheClient
	if cacheClient == nil {
		return false
	}
	// 不区分"键不存在"与"缓存故障"：缓存抽象层没有统一的 miss 错误
	// （Redis 回 redis.Nil、内存实现回 ErrKeyNotFound），而未改密是绝大多数
	// 请求的常态，按错误打日志会把日志刷满。真正的缓存故障由同一次请求里的
	// IsJTIRevoked 打出来，不会被漏掉。两种情况都 fail-open。
	raw, err := cacheClient.Get(ctx, pwdChangedKey(subject, id))
	if err != nil || raw == "" {
		return false
	}
	changedAt, convErr := strconv.ParseInt(raw, 10, 64)
	if convErr != nil {
		return false
	}
	issuedUs := claimsIssuedUs(claims)
	if issuedUs == 0 {
		// 没有签发时刻说明这不是本中间件签出的令牌，无法判定新旧，放行给其它闸处理。
		return false
	}
	return issuedUs <= revokedAtUs(changedAt)
}

// revokedAtUs 缓存里的吊销时刻统一成微秒。
//
// 升级前写进去的是 Unix 秒（还没过 TTL 的旧键）：按那一秒的**最后一微秒**算，
// 那一秒里签发的令牌一律作废——与旧口径一致，宁可多踢不可漏放。
func revokedAtUs(v int64) int64 {
	if v < 1e11 { // 秒级时间戳到 5138 年才会到 1e11，微秒级早已超过
		return v*1_000_000 + 999_999
	}
	return v
}

// claimsIssuedUs 令牌签发时刻（微秒）：优先取 iat_us；没有的（升级前签发的老令牌）
// 退回 orig_iat，按那一秒的**第一微秒**算——与 revokedAtUs 配合，老令牌仍是"同秒一律作废"。
//
// 同一微秒按 <= 判为作废：分不清先后时偏向安全。
// 多实例部署时吊销时刻和签发时刻出自不同机器的时钟，时钟偏差多大，"刚改完密码
// 立刻登录被判失效"的窗口就有多大（原先是整整 1 秒）。
func claimsIssuedUs(claims jwt.MapClaims) int64 {
	switch v := claims[IdentityKeyIssuedUs].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
	}
	return claimsOrigIat(claims) * 1_000_000
}

// claimsOrigIat 取 orig_iat（JWT 库在签发/刷新时写入，Unix 秒）。
//
// 注意库在刷新时会把 orig_iat 重置成刷新时刻（见 jwt_auth.go 的 refreshAllowed），
// 所以它是"这张令牌签于何时"。只给没有 iat_us 的老令牌兜底用。
func claimsOrigIat(claims jwt.MapClaims) int64 {
	switch v := claims["orig_iat"].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0
		}
		return n
	}
	return 0
}

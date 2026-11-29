package online

import (
	"sort"
	"sync"
	"time"
)

// maxSessionTokens 一条会话最多记住多少张令牌。
//
// 有上限是因为这张表只增不减地长：一个用户在手机/网页/客户端上各登一次是 3 张，
// 而每次重新登录（换设备、清缓存、令牌自然过期后重登）都会再添一张，
// 老的那些直到自己过期才会被清掉。不封顶的话，一个反复登录的账号能把
// 单条 UserSession 撑到几千个元素，全都常驻内存。
//
// 10 远超正常人同时在用的设备数；超出时按 exp 最早的先淘汰
// —— 那是最接近过期、吊销价值最低的一张。
const maxSessionTokens = 10

// UserSession 在线用户会话
type UserSession struct {
	UserID     int64     `json:"user_id"`
	Username   string    `json:"username"`
	IP         string    `json:"ip"`
	LoginAt    time.Time `json:"login_at"`
	LastActive time.Time `json:"last_active"`
	// Tokens 是这个用户当前**所有**被观测到的、尚未过期的令牌。
	// 强制下线要靠它们把令牌逐张写进吊销黑名单——只从 sessions 里删一条记录的话，
	// 被踢的人只是从在线列表消失，手上的 JWT 到期前照用不误。
	//
	// 必须是集合而不是"最近一次请求用的那一张"：同一个账号在手机、网页、
	// 另一台电脑上各有一张自包含的 JWT，只记最后一张的话，管理员点「强制下线」
	// 只踢掉了最后活跃的那台设备，其余设备一次都没被打断——而管理员会点这个按钮
	// 的场景（账号被盗、员工离职）恰恰是"别的那几台才是要踢的"。
	//
	// 一律 json:"-"：在线列表是管理端接口，令牌标识没有展示价值，泄出去反而多一个面。
	Tokens []Token `json:"-"`
}

// Token 一次请求所携带令牌的可吊销信息，由调用方（JWT 中间件）从声明里取出。
type Token struct {
	JTI       string
	ExpiresAt time.Time
}

// Tracker 在线用户追踪器
type Tracker struct {
	sessions sync.Map // map[int64]*UserSession (userID -> session)
	ttl      time.Duration
}

// NewTracker 创建追踪器
func NewTracker(ttl time.Duration) *Tracker {
	t := &Tracker{ttl: ttl}
	// 启动清理协程
	go t.cleanup()
	return t
}

// Touch 更新用户活跃时间（每次请求调用）。
//
// tok 可选：带上时会把本次请求令牌的 jti 与到期时间 upsert 进会话的令牌集合，
// 供强制下线逐张拉黑用。做成变参而不是必填，是为了不逼着每个调用点都去解析令牌
// （有些路径压根没有令牌）。
func (t *Tracker) Touch(userID int64, username, ip string, tok ...Token) {
	now := time.Now()
	var cur Token
	if len(tok) > 0 {
		cur = tok[0]
	}
	if v, ok := t.sessions.Load(userID); ok {
		// copy-on-write：不能原地改共享结构体。sync.Map 只保护键值对本身，
		// 不保护存入的 *UserSession 所指对象；原地写 LastActive/IP 会与
		// List/Count/IsOnline/cleanup 的并发读构成数据竞争（time.Time/string 可能读到撕裂值）。
		// 存入一个新副本，读侧永远看到不可变快照。
		old := v.(*UserSession)
		updated := *old
		updated.LastActive = now
		updated.IP = ip
		// 没带令牌信息时保留原集合：否则一次无令牌的 Touch 会把
		// 强制下线所需的 jti 抹掉，管理员再点"强制下线"就成了空操作。
		updated.Tokens = upsertToken(old.Tokens, cur, now)
		t.sessions.Store(userID, &updated)
		return
	}
	t.sessions.Store(userID, &UserSession{
		UserID:     userID,
		Username:   username,
		IP:         ip,
		LoginAt:    now,
		LastActive: now,
		Tokens:     upsertToken(nil, cur, now),
	})
}

// upsertToken 把 tok 并进 cur，返回一个**新**切片。
//
// 返回新切片而不是原地 append：存进 sync.Map 的 *UserSession 是给读侧当
// 不可变快照用的，原地追加可能写到 ForceLogout 正在遍历的那个底层数组。
//
// 顺带把已过期的令牌摘掉：它们对应的 JWT 本来就已经失效，留着只会占位，
// 还会让上限提前打满、把仍然有效的令牌挤出去。
func upsertToken(cur []Token, tok Token, now time.Time) []Token {
	out := make([]Token, 0, len(cur)+1)
	for _, old := range cur {
		if tok.JTI != "" && old.JTI == tok.JTI {
			continue // 同一张令牌：用下面这次带来的 exp 覆盖（刷新会延长 exp）
		}
		if !old.ExpiresAt.IsZero() && !old.ExpiresAt.After(now) {
			continue // 已过期，无需再吊销
		}
		out = append(out, old)
	}
	if tok.JTI != "" {
		out = append(out, tok)
	}
	if len(out) > maxSessionTokens {
		// 超上限按 exp 最早的先淘汰。零值 exp（声明里没有 exp，理论上不该出现）
		// 排在最前，优先被丢——它本来就无法判断还剩多少有效期。
		sort.SliceStable(out, func(i, j int) bool { return out[i].ExpiresAt.Before(out[j].ExpiresAt) })
		out = out[len(out)-maxSessionTokens:]
	}
	return out
}

// Session 取一条会话快照（不存在返回 nil）。存入的是不可变副本，可直接读。
func (t *Tracker) Session(userID int64) *UserSession {
	v, ok := t.sessions.Load(userID)
	if !ok {
		return nil
	}
	return v.(*UserSession)
}

// Remove 移除用户（登出或强制下线）
func (t *Tracker) Remove(userID int64) {
	t.sessions.Delete(userID)
}

// IsOnline 检查用户是否在线
func (t *Tracker) IsOnline(userID int64) bool {
	v, ok := t.sessions.Load(userID)
	if !ok {
		return false
	}
	sess := v.(*UserSession)
	return time.Since(sess.LastActive) < t.ttl
}

// List 获取在线用户列表
func (t *Tracker) List() []*UserSession {
	var list []*UserSession
	now := time.Now()
	t.sessions.Range(func(key, value any) bool {
		sess := value.(*UserSession)
		if now.Sub(sess.LastActive) < t.ttl {
			list = append(list, sess)
		}
		return true
	})
	// 按最后活跃时间倒序
	sort.Slice(list, func(i, j int) bool {
		return list[i].LastActive.After(list[j].LastActive)
	})
	return list
}

// Count 在线用户数
func (t *Tracker) Count() int {
	count := 0
	now := time.Now()
	t.sessions.Range(func(key, value any) bool {
		sess := value.(*UserSession)
		if now.Sub(sess.LastActive) < t.ttl {
			count++
		}
		return true
	})
	return count
}

// cleanup 定期清理过期会话
func (t *Tracker) cleanup() {
	ticker := time.NewTicker(t.ttl)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		t.sessions.Range(func(key, value any) bool {
			sess := value.(*UserSession)
			if now.Sub(sess.LastActive) >= t.ttl {
				t.sessions.Delete(key)
			}
			return true
		})
	}
}

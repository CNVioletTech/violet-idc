package auth_service

import (
	"context"
	"crypto/rand"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// newAccount 建号入参。
type newAccount struct {
	Username string
	Nickname string // 空 = 用户名
	// PasswordHash 已经过 bcrypt 的密码；空串 = 无密码账号（验证码 / 第三方注册），
	// 这类账号以后在个人中心「设置登录密码」补上。
	PasswordHash string
	Email        string // 已归一化；空 = 不绑
	Phone        string // 已归一化；空 = 不绑
}

// createUser 建号并回读。注册、验证码登录自动注册、第三方首次登录共用这一处。
//
// 只管"写进去，写不进去时把原因说成人话"。各入口自己的前置检查
// （开放注册 / 人机验证 / 风控 / 推广码 / 联系方式唯一）留在调用方——
// 第三方登录历来不走开放注册与风控，这里不能替它们做主。
func (s *AuthService) createUser(ctx context.Context, a newAccount) (*entity.User, int) {
	// 先看联系方式有没有被已注销账号占着：FindBy* 过滤了软删，调用方的
	// "未被占用"检查看不见它们，INSERT 却一定撞唯一键，只会得到一句笼统的"创建失败"
	if ret := s.contactsFree(ctx, a.Email, a.Phone); ret != code.Success {
		return nil, ret
	}
	nickname := a.Nickname
	if nickname == "" {
		nickname = a.Username
	}
	u := &entity.User{
		Username: a.Username,
		Nickname: zeronull.Text(nickname),
		Password: a.PasswordHash,
		Email:    zeronull.Text(a.Email),
		Phone:    zeronull.Text(a.Phone),
		// 必须显式写：Create 用固定列清单 INSERT，status 一定会被列进去，
		// 不设就是 Go 零值 0，数据库的 DEFAULT 1 永远不生效
		Status: repo.UserStatusActive,
	}
	if !s.userRepo.Create(ctx, u) {
		// Create 只回 bool，唯一键冲突（同一个手机号 / 邮箱被并发注册，或刚好被注销）
		// 和别的写库失败分不开：回头按唯一键再查一遍，查得出原因就报原因
		if ret := s.contactsFree(ctx, a.Email, a.Phone); ret != code.Success {
			return nil, ret
		}
		if s.accounts.Occupant(ctx, "username", a.Username) != occupantNone {
			return nil, ErrUsernameExists
		}
		hlog.CtxErrorf(ctx, "auth: create user failed username=%s", a.Username)
		return nil, ErrCreateUserFailed
	}
	// 仓储的 Create 不回写自增 ID，按用户名回读
	created := s.userRepo.FindByUsername(ctx, a.Username)
	if created == nil {
		hlog.CtxErrorf(ctx, "auth: created user not found username=%s", a.Username)
		return nil, ErrCreateUserFailed
	}
	return created, code.Success
}

// contactsFree 邮箱 / 手机号是否能用来建号：被正常账号占着回「已被绑定」，
// 被已注销账号占着回「关联的账号已注销」（后者只能人工处理）。空值跳过。
func (s *AuthService) contactsFree(ctx context.Context, email, phone string) int {
	if phone != "" {
		switch s.accounts.Occupant(ctx, "phone", phone) {
		case occupantActive:
			return code.PhoneAlreadyBound
		case occupantDeleted:
			return code.PhoneAccountDeactivated
		}
	}
	if email != "" {
		switch s.accounts.Occupant(ctx, "email", email) {
		case occupantActive:
			return code.EmailAlreadyBound
		case occupantDeleted:
			return code.EmailAccountDeactivated
		}
	}
	return code.Success
}

// autoUsernameAttempts 随机用户名撞车时最多重试几次。
// 36^8 ≈ 2.8 万亿的空间里连撞 5 次，基本只可能是库或随机源出了问题。
const autoUsernameAttempts = 5

// autoUsername 验证码登录自动注册的用户名：u_ + 8 位小写字母数字，查过没人用（含已注销）。
//
// 绝不用手机号 / 邮箱当用户名：密码登录按 用户名 → 邮箱 → 手机号 的顺序找人
// （middleware.findUserByAccount），用户名等于某个手机号时，那个手机号的真正
// 主人就再也没法用"手机号 + 密码"登录了。
func (s *AuthService) autoUsername(ctx context.Context) (string, bool) {
	for i := 0; i < autoUsernameAttempts; i++ {
		name, err := randomUsername()
		if err != nil {
			hlog.CtxErrorf(ctx, "auth: random username: %v", err)
			return "", false
		}
		if s.accounts.Occupant(ctx, "username", name) == occupantNone &&
			s.userRepo.FindByUsername(ctx, name) == nil {
			return name, true
		}
	}
	return "", false
}

const usernameAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

func randomUsername() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, len(b))
	for i := range b {
		// 256 % 36 = 4，前 4 个字符概率略高一点点，对用户名无所谓
		out[i] = usernameAlphabet[int(b[i])%len(usernameAlphabet)]
	}
	return "u_" + string(out), nil
}

// autoNickname 自动注册账号的默认昵称：手机号打码（138****1234），邮箱取 @ 前面。
// 用户名是随机串，不给个看得懂的昵称，控制台右上角就只剩一串 u_xxxxxxxx。
func autoNickname(email, phone string) string {
	if phone != "" {
		r := []rune(phone)
		if len(r) >= 7 {
			return string(r[:3]) + "****" + string(r[len(r)-4:])
		}
		return phone
	}
	if at := strings.LastIndex(email, "@"); at > 0 {
		return email[:at]
	}
	return email
}

// Package contact_service 客户的联系方式：通知该发到哪里、资料里填的有没有核过。
//
// 客户有两套联系方式：账号上绑定的（users.email / phone，注册、绑定时收过验证码）和资料里填的
// （tenants.contact_email / contact_phone，比如财务的邮箱）。资料里填的优先，但只有核过的才发；
// 没填、没核过的退回团队主账号上绑定的那套（#124 plug-04 / cont-11）。
//
// 「没核过」记在 tenants.extra 的 contact_unverified 里，存的是没核过的那个值本身：
//
//	{"contact_unverified": {"email": "a@example.com", "phone": "13800000000"}}
//
// 和现在的联系方式对得上才算没核过。没有这个标记就是核过，所以老客户、迁移来的、管理员填的都不用补数据。
//
// 实名提交会用客户填的新号换掉资料里的号（审核要看）。新号没核过时，原来核过的号另记在同一个标记的
// phone_before 里，通知继续发到那里；新号核过、被清空或被换掉以后，这一项跟着没有。
package contact_service

import (
	"context"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/contact"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
)

// ExtraKey tenants.extra 里「没核过的联系方式」的键。
const ExtraKey = "contact_unverified"

// Contacts 一个客户手里的两套联系方式。
type Contacts struct {
	// Email / Phone 资料里填的
	Email, Phone string
	// EmailUnverified / PhoneUnverified 资料里填的这个值没核过，不往上面发通知
	EmailUnverified, PhoneUnverified bool
	// PhoneBefore 现在的手机没核过时，实名提交之前那个核过的号
	PhoneBefore string
	// AccountEmail / AccountPhone 团队主账号上绑定的
	AccountEmail, AccountPhone string
}

// NotifyEmail 通知发到哪个邮箱：资料里填的、核过的优先，否则用主账号绑定的。都没有返回空串。
func (c Contacts) NotifyEmail() string {
	if c.Email != "" && !c.EmailUnverified {
		return c.Email
	}
	return c.AccountEmail
}

// NotifyPhone 同 NotifyEmail，手机号；现在的没核过、但实名提交之前有核过的，用之前那个。
func (c Contacts) NotifyPhone() string {
	if c.Phone != "" && !c.PhoneUnverified {
		return c.Phone
	}
	if c.PhoneUnverified && c.PhoneBefore != "" {
		return c.PhoneBefore
	}
	return c.AccountPhone
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Load 取客户的联系方式。q 传 nil 用连接池；在事务里调用时传事务，别再另取连接。
func Load(ctx context.Context, q querier, tenantID int64) (Contacts, error) {
	var c Contacts
	if tenantID <= 0 {
		return c, pgx.ErrNoRows
	}
	if q == nil {
		if globals.DB == nil || globals.DB.Pool == nil {
			return c, pgx.ErrNoRows
		}
		q = globals.DB.Pool
	}
	var badEmail, badPhone string
	if err := q.QueryRow(ctx, `
		SELECT TRIM(COALESCE(t.contact_email, '')), TRIM(COALESCE(t.contact_phone, '')),
		       COALESCE(t.extra->'`+ExtraKey+`'->>'email', ''), COALESCE(t.extra->'`+ExtraKey+`'->>'phone', ''),
		       COALESCE(t.extra->'`+ExtraKey+`'->>'phone_before', ''),
		       TRIM(COALESCE(u.email, '')), TRIM(COALESCE(u.phone, ''))
		  FROM tenants t
		  LEFT JOIN users u ON u.id = t.user_id AND u.deleted_at IS NULL
		 WHERE t.id = $1`, tenantID).
		Scan(&c.Email, &c.Phone, &badEmail, &badPhone, &c.PhoneBefore, &c.AccountEmail, &c.AccountPhone); err != nil {
		return Contacts{}, err
	}
	c.EmailUnverified = SameEmail(c.Email, badEmail)
	c.PhoneUnverified = SamePhone(c.Phone, badPhone)
	return c, nil
}

// SameEmail 两个邮箱是不是同一个（不分大小写、忽略首尾空白）。空的不算。
func SameEmail(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && strings.EqualFold(a, b)
}

// SamePhone 两个手机号是不是同一个（忽略空格、横线）。空的不算。
func SamePhone(a, b string) bool {
	a, b = CanonPhone(a), CanonPhone(b)
	return a != "" && a == b
}

// CanonPhone 手机号的比较写法：能归一化的归一化，不是手机号的（座机）只去首尾空白。
func CanonPhone(s string) string {
	if v, ok := contact.NormalizePhone(s); ok {
		return v
	}
	return strings.TrimSpace(s)
}

// Mark tenants.extra 里的「没核过」标记。
type Mark struct {
	Email, Phone string // 没核过的那个值；空串 = 核过
	PhoneBefore  string // 见 Contacts.PhoneBefore；Phone 为空时没有意义，不存
}

// Unverified 从 tenants.extra 里读出标记。
func Unverified(extra any) Mark {
	var k Mark
	m, _ := extraMap(extra)[ExtraKey].(map[string]any)
	k.Email, _ = m["email"].(string)
	k.Phone, _ = m["phone"].(string)
	k.PhoneBefore, _ = m["phone_before"].(string)
	return k
}

// WithUnverified 返回写好标记的 extra（别的键原样保留）；邮箱、手机都核过就去掉标记。
// 改联系方式的地方都要过这里：extra 是整列覆盖写的，漏带标记等于把没核过的变成核过。
func WithUnverified(extra any, k Mark) map[string]any {
	m := extraMap(extra)
	mark := map[string]any{}
	if k.Email != "" {
		mark["email"] = k.Email
	}
	if k.Phone != "" {
		mark["phone"] = k.Phone
		if k.PhoneBefore != "" {
			mark["phone_before"] = k.PhoneBefore
		}
	}
	if len(mark) == 0 {
		delete(m, ExtraKey)
	} else {
		m[ExtraKey] = mark
	}
	return m
}

// extraMap 把 extra 列的各种写法（库里读出来的 map、JSON 文本、protobuf Struct）统一成 map 的一份拷贝。
func extraMap(extra any) map[string]any {
	out := map[string]any{}
	switch v := extra.(type) {
	case nil:
	case map[string]any:
		for k, val := range v {
			out[k] = val
		}
	case string:
		_ = sonic.UnmarshalString(v, &out)
	case []byte:
		_ = sonic.Unmarshal(v, &out)
	case interface{ AsMap() map[string]any }:
		out = v.AsMap()
	}
	if out == nil { // JSON 的 null 会把 map 置空
		out = map[string]any{}
	}
	return out
}

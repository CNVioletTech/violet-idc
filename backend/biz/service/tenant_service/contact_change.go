package tenant_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/contact_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 客户改联系方式的规矩（#124 plug-04）：通知会发到这里，所以新的邮箱、手机要收到验证码才算数。
//   - 没改、清空、和团队主账号绑定的一样：不用验证码；
//   - 改成别的：该渠道启用着就必须带验证码；没启用（发不出验证码，也不会往上面发通知）允许保存，标成没核过；
//   - 管理员在后台改的算核过（见 AdminUpdateTenant）。

// contactCodes 改联系方式时附带的验证码。IDL 里没有这两个字段，单独从请求体里读（和注册接口同一个做法）。
type contactCodes struct {
	Email string `json:"contact_email_code"`
	Phone string `json:"contact_phone_code"`
}

func bindContactCodes(c *app.RequestContext) contactCodes {
	var cc contactCodes
	if c == nil {
		return cc
	}
	if body := c.Request.Body(); len(body) > 0 {
		_ = sonic.Unmarshal(body, &cc)
	}
	if cc.Email == "" {
		cc.Email = c.PostForm("contact_email_code")
	}
	if cc.Phone == "" {
		cc.Phone = c.PostForm("contact_phone_code")
	}
	cc.Email, cc.Phone = strings.TrimSpace(cc.Email), strings.TrimSpace(cc.Phone)
	return cc
}

// contactField 一项联系方式（邮箱或手机）的现状。
type contactField struct {
	ch         verify_code_service.Channel
	current    string // 资料里现在填的
	unverified bool   // 现在填的没核过
	account    string // 团队主账号绑定的
	before     string // 现在填的没核过时，实名提交之前那个核过的（只有手机有）
}

func (f contactField) same(a, b string) bool {
	if f.ch == verify_code_service.ChannelEmail {
		return contact_service.SameEmail(a, b)
	}
	return contact_service.SamePhone(a, b)
}

// contactPlan 一项联系方式打算怎么存。
type contactPlan struct {
	value      string
	unverified bool
	needVerify bool   // 存之前要先核验验证码
	before     string // unverified 时，通知继续发到这个原来核过的号
}

// keep 这一项不动。
func (f contactField) keep() contactPlan {
	return contactPlan{value: f.current, unverified: f.unverified, before: f.before}
}

// plan 决定 next 怎么存，不核验、不消耗验证码。ret 不是 code.Success 时整个请求拒绝。
func (f contactField) plan(next, codeInput string) (contactPlan, int) {
	next = strings.TrimSpace(next)
	if next == "" {
		return contactPlan{}, code.Success
	}
	norm, fmtErr := verify_code_service.NormalizeTarget(f.ch, next)
	if fmtErr == 0 && f.same(norm, f.account) {
		return contactPlan{value: norm}, code.Success
	}
	if f.same(next, f.current) {
		if !f.unverified || codeInput == "" {
			return f.keep(), code.Success // 原样提交
		}
	}
	if !verify_code_service.ChannelAvailable(f.ch) {
		if fmtErr != 0 && f.ch == verify_code_service.ChannelEmail {
			return contactPlan{}, fmtErr
		}
		if fmtErr == 0 {
			next = norm
		}
		return contactPlan{value: next, unverified: true}, code.Success
	}
	if fmtErr != 0 {
		if f.ch == verify_code_service.ChannelSMS && looksLikeLandline(next) {
			return contactPlan{value: next, unverified: true}, code.Success // 座机收不了验证码，也不往上面发短信
		}
		return contactPlan{}, fmtErr
	}
	if codeInput == "" {
		if f.ch == verify_code_service.ChannelEmail {
			return contactPlan{}, code.TenantContactEmailNeedCode
		}
		return contactPlan{}, code.TenantContactPhoneNeedCode
	}
	return contactPlan{value: norm, needVerify: true}, code.Success
}

// looksLikeLandline 是不是座机（含 400 / 800 和国外的写法）：只有数字和常见分隔符，5 到 20 位数字，又不是 1 开头——
// 1 开头的多半是手机号写错了，要提示客户改，不能悄悄收下。
func looksLikeLandline(s string) bool {
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			if digits == 0 && r == '1' {
				return false
			}
			digits++
		case !strings.ContainsRune(" -()（）+", r):
			return false
		}
	}
	return digits >= 5 && digits <= 20
}

// contactFields 按客户现状准备好邮箱、手机两项。查不到主账号时当没有绑定（那就要验证码）。
func contactFields(ctx context.Context, t *entity.Tenant) (email, phone contactField) {
	mark := contact_service.Unverified(t.Extra)
	email = contactField{ch: verify_code_service.ChannelEmail, current: strings.TrimSpace(string(t.ContactEmail))}
	phone = contactField{ch: verify_code_service.ChannelSMS, current: strings.TrimSpace(string(t.ContactPhone))}
	email.unverified = email.same(email.current, mark.Email)
	if phone.unverified = phone.same(phone.current, mark.Phone); phone.unverified {
		phone.before = mark.PhoneBefore
	}
	c, err := contact_service.Load(ctx, nil, t.Id)
	if err != nil {
		hlog.CtxWarnf(ctx, "tenant contact: load account contact failed tenant=%d: %v", t.Id, err)
		return email, phone
	}
	email.account, phone.account = c.AccountEmail, c.AccountPhone
	return email, phone
}

// applyMyContact 客户改联系方式：nextEmail / nextPhone 传 nil 表示不改。通过后写进 t（含「没核过」标记），由调用方存库。
// 两项都先看能不能存，再核验验证码：邮箱的码对了、手机却没带码时，不白白用掉邮箱那个码。
func applyMyContact(ctx context.Context, t *entity.Tenant, nextEmail, nextPhone *string, codes contactCodes) int {
	if nextEmail == nil && nextPhone == nil {
		return code.Success
	}
	email, phone := contactFields(ctx, t)
	pe, pp := email.keep(), phone.keep()
	var ret int
	if nextEmail != nil {
		if pe, ret = email.plan(*nextEmail, codes.Email); ret != code.Success {
			return ret
		}
	}
	if nextPhone != nil {
		if pp, ret = phone.plan(*nextPhone, codes.Phone); ret != code.Success {
			return ret
		}
	}
	if pe.needVerify && !verify_code_service.Verify(ctx, verify_code_service.SceneContact, email.ch, pe.value, codes.Email) {
		return code.VerifyCodeInvalid
	}
	if pp.needVerify && !verify_code_service.Verify(ctx, verify_code_service.SceneContact, phone.ch, pp.value, codes.Phone) {
		return code.VerifyCodeInvalid
	}
	setContact(t, pe, pp)
	return code.Success
}

// realNamePhone 实名提交里的联系电话怎么存（联系邮箱不动，一起返回好让调用方把标记写全）。
// 带了验证码就核验；没带也收下，但标成没核过：实名审核要看到客户填的电话，通知仍然发到核过的地方。
// 原来的号核过，就一起记下来接着用，不然主账号没绑手机的客户从此一条短信都收不到（在资料页自己换号的不记，那是客户不要旧号了）。
func realNamePhone(ctx context.Context, t *entity.Tenant, next, codeInput string) (email, phone contactPlan, ret int) {
	ef, pf := contactFields(ctx, t)
	email = ef.keep()
	phone, ret = pf.plan(next, codeInput)
	if ret != code.Success {
		phone = contactPlan{value: strings.TrimSpace(next), unverified: true}
	}
	if phone.unverified {
		if phone.before = pf.before; !pf.unverified {
			phone.before = pf.current
		}
	}
	if phone.needVerify && !verify_code_service.Verify(ctx, verify_code_service.SceneContact, pf.ch, phone.value, codeInput) {
		return email, phone, code.VerifyCodeInvalid
	}
	return email, phone, code.Success
}

// setContact 把两项联系方式和「没核过」标记写进 t，由调用方存库。
func setContact(t *entity.Tenant, email, phone contactPlan) {
	t.ContactEmail, t.ContactPhone = zeronull.Text(email.value), zeronull.Text(phone.value)
	var mark contact_service.Mark
	if email.unverified {
		mark.Email = email.value
	}
	if phone.unverified {
		mark.Phone, mark.PhoneBefore = phone.value, phone.before
	}
	if contact_service.Unverified(t.Extra) != mark {
		t.Extra = contact_service.WithUnverified(t.Extra, mark)
	}
}

// ContactCodeReq 给待填的联系方式发验证码。
type ContactCodeReq struct {
	Channel string `json:"channel"` // email / sms
	Target  string `json:"target"`
}

// SendContactCode 客户在资料里改联系邮箱 / 手机之前发验证码。needCode=false 表示不用验证，直接保存就行。
func (s *TenantService) SendContactCode(ctx context.Context, c *app.RequestContext, tenantID int64, req ContactCodeReq) (needCode bool, ret int) {
	ch, ok := verify_code_service.ParseChannel(req.Channel)
	if !ok {
		return false, code.InvalidRequest
	}
	target, ret := verify_code_service.NormalizeTarget(ch, req.Target)
	if ret != 0 {
		return false, ret
	}
	t := s.tenantRepo.FindByID(ctx, tenantID)
	if t == nil {
		return false, code.TenantNotFound
	}
	switch t.Status {
	case tenantStatusFrozen:
		return false, code.TenantFrozen
	case tenantStatusClosed:
		return false, code.TenantClosed
	}
	f, phone := contactFields(ctx, t)
	if ch == verify_code_service.ChannelSMS {
		f = phone
	}
	if f.same(target, f.account) || (f.same(target, f.current) && !f.unverified) {
		return false, code.Success
	}
	if !verify_code_service.ChannelAvailable(ch) {
		return true, code.VerifyCodeChannelUnavailable
	}
	if ret := captcha_service.Check(ctx, c, captcha_service.SceneSendCode); ret != code.Success {
		return true, ret
	}
	// 收件人还没证明是本人，称呼不带客户自己填的名称（留空用「用户」）
	return true, verify_code_service.Send(ctx, verify_code_service.SendRequest{
		Channel: ch, Target: target, Scene: verify_code_service.SceneContact, ClientIP: c.ClientIP(),
	})
}

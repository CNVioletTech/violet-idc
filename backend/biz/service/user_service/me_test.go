package user_service

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"

	"github.com/bytedance/sonic"
)

// fullUser 造一个字段填满的用户实体：只有全填了，"哪些字段会被带出去"
// 才测得出来 —— 零值字段序列化成空串，就算漏出去用例也看不见。
func fullUser() *entity.User {
	return &entity.User{
		Id:            42,
		Username:      "alice",
		Password:      "$2a$10$abcdefghijklmnopqrstuv",
		Nickname:      "阿丽",
		RealName:      "张三",
		Avatar:        "https://cdn.example.com/a.png",
		Phone:         "13800000000",
		Email:         "alice@example.com",
		WechatOpenid:  "o_fake_openid",
		WechatUnionid: "u_fake_unionid",
		LastLoginIp:   "1.2.3.4",
		Status:        1,
		Permission:    2,
	}
}

func TestNewMeMapsDisplayFields(t *testing.T) {
	me := newMe(fullUser(), 7)
	if me.UserId != 42 || me.Username != "alice" || me.Nickname != "阿丽" {
		t.Fatalf("字段映射不对: %+v", me)
	}
	if me.Avatar != "https://cdn.example.com/a.png" {
		t.Errorf("头像没带上: %q", me.Avatar)
	}
	if me.TenantId != 7 {
		t.Errorf("tenant_id 应取调用方传入的值（TenantResolver 解析结果），实际 %d", me.TenantId)
	}
	// 没有租户时（TenantResolver 没解析出来）不能凭空造一个。
	if got := newMe(fullUser(), 0); got.TenantId != 0 {
		t.Errorf("无租户时 tenant_id 应为 0，实际 %d", got.TenantId)
	}
}

// 这个接口的响应会散落进营销官网的各种静态页（可能被缓存、被第三方脚本读到）。
// 多带一个字段就是一次数据泄露，所以按**整段 JSON 文本**查，而不是逐字段断言 ——
// 后者在有人给 Me 加字段时不会失败。
func TestMeResponseHasNoSensitiveFields(t *testing.T) {
	me := newMe(fullUser(), 7)
	me.RealNameStatus = 1
	me.Balance = &MeBalance{Cash: "100.0000", Currency: "CNY"}

	raw, err := sonic.MarshalString(me)
	if err != nil {
		t.Fatal(err)
	}

	// 值维度：任何一个敏感值出现在响应里都是泄露，不管挂在哪个键下面。
	for _, leak := range []string{
		"$2a$10$",        // 密码哈希
		"张三",             // 实名姓名
		"13800000000",    // 手机号
		"alice@example.", // 邮箱
		"o_fake_openid",  // 微信 openid
		"u_fake_unionid", // 微信 unionid
		"1.2.3.4",        // 最后登录 IP
	} {
		if strings.Contains(raw, leak) {
			t.Errorf("响应里泄露了敏感值 %q: %s", leak, raw)
		}
	}
	// 键维度：挡住"字段名对了但值恰好是空串"的情况。
	// email / phone 允许出现，但只能是脱敏后的值（上面的值维度已经断言完整值不在）。
	if !strings.Contains(raw, `"phone":"138****0000"`) {
		t.Errorf("手机号应脱敏为 138****0000: %s", raw)
	}
	if !strings.Contains(raw, `"email":"al***@example.com"`) {
		t.Errorf("邮箱应脱敏为 al***@example.com: %s", raw)
	}
	for _, key := range []string{
		"password", "real_name", "id_card", "token",
		"wechat_openid", "wechat_unionid", "last_login_ip", "org_info", "setting",
	} {
		if strings.Contains(raw, `"`+key+`"`) {
			t.Errorf("响应里出现了不该有的字段 %q: %s", key, raw)
		}
	}
	// 该有的必须有，否则官网渲染不出东西。
	for _, key := range []string{
		"user_id", "username", "nickname", "avatar", "tenant_id", "email", "phone",
		"real_name_status", "balance", "has_password",
	} {
		if !strings.Contains(raw, `"`+key+`"`) {
			t.Errorf("响应缺少字段 %q: %s", key, raw)
		}
	}
}

// 余额取不到时整个字段省掉。回 "0" 会被前端当成"余额是 0"，
// 那和"这次没查到余额"是两回事。
func TestMeOmitsBalanceWhenUnavailable(t *testing.T) {
	raw, err := sonic.MarshalString(newMe(fullUser(), 7))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "balance") {
		t.Errorf("没有余额时不该出现 balance 字段: %s", raw)
	}
	// real_name_status 是有默认含义的枚举（0 = 未认证），必须始终返回。
	if !strings.Contains(raw, `"real_name_status"`) {
		t.Errorf("real_name_status 必须始终返回: %s", raw)
	}
}

// has_password 只是个布尔：有密码哈希为 true，无密码账号（验证码 / 第三方注册）为 false。
func TestMeHasPassword(t *testing.T) {
	if !newMe(fullUser(), 0).HasPassword {
		t.Error("有密码哈希的账号 has_password 应为 true")
	}
	u := fullUser()
	u.Password = ""
	if newMe(u, 0).HasPassword {
		t.Error("无密码账号 has_password 应为 false")
	}
}

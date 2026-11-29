package sms

import (
	"errors"
	"strings"
	"testing"
)

// fakeAliyun 模拟阿里云：codeOnly=true 时像「验证码」类模板，变量值有非字母数字就拒。
type fakeAliyun struct {
	codeOnly bool
	calls    []map[string]string
	// second 第二次调用固定返回的错误码（模拟重试后仍失败）
	second string
}

func (f *fakeAliyun) send(_, _, _ string, params map[string]string) (bool, map[string]interface{}) {
	cp := make(map[string]string, len(params))
	for k, v := range params {
		cp[k] = v
	}
	f.calls = append(f.calls, cp)
	if len(f.calls) == 2 && f.second != "" {
		return false, map[string]interface{}{"provider_code": f.second, "provider_message": "x", "request_id": "R2"}
	}
	if f.codeOnly {
		if _, bad := SplitAlnumParams(params); len(bad) > 0 {
			return false, map[string]interface{}{
				"provider_code": CodeParamsIllegal, "provider_message": "模板变量中存在非法字符", "request_id": "R1",
			}
		}
	}
	return true, map[string]interface{}{"provider_code": "OK"}
}

func verifyVars() map[string]string {
	return map[string]string{"code": "123456", "ttl_minutes": "10", "purpose": "登录", "tenant_name": "张三"}
}

// 通知类模板：第一次就成功，变量一个不剔。
func TestNotifyNoRetryWhenAccepted(t *testing.T) {
	f := &fakeAliyun{}
	res, err := sendWithFallback(f.send, "13800000000", "签名", "SMS_1", verifyVars())
	if err != nil || len(f.calls) != 1 || len(res.Dropped) != 0 {
		t.Fatalf("不该重试: err=%v calls=%d res=%+v", err, len(f.calls), res)
	}
	if f.calls[0]["tenant_name"] != "张三" {
		t.Fatal("第一次必须带全量变量，不能预先剔除")
	}
}

// 验证码类模板：第一次被 TEMPLATE_PARAMS_ILLEGAL 拒，只带字母数字变量重试一次后成功。
func TestNotifyRetriesWithAlnumOnly(t *testing.T) {
	f := &fakeAliyun{codeOnly: true}
	res, err := sendWithFallback(f.send, "13800000000", "签名", "SMS_1", verifyVars())
	if err != nil {
		t.Fatalf("重试后应成功: %v", err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("应恰好调用两次，实际 %d", len(f.calls))
	}
	retry := f.calls[1]
	if retry["code"] != "123456" || retry["ttl_minutes"] != "10" {
		t.Fatalf("字母数字变量应保留: %v", retry)
	}
	if _, ok := retry["purpose"]; ok {
		t.Fatalf("中文变量应被剔除: %v", retry)
	}
	if strings.Join(res.Dropped, ",") != "purpose,tenant_name" {
		t.Fatalf("Dropped 不对: %v", res.Dropped)
	}
}

// 重试仍失败：报第一次的原因（点名哪几个变量不合规），附上重试结果，错误码保留。
func TestNotifyRetryStillFails(t *testing.T) {
	f := &fakeAliyun{codeOnly: true, second: CodeMissingParameters}
	_, err := sendWithFallback(f.send, "13800000000", "签名", "SMS_1", verifyVars())
	var se *SendError
	if !errors.As(err, &se) {
		t.Fatalf("应返回 *SendError: %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"purpose=登录", "tenant_name=张三", "${code}", CodeParamsIllegal, "R1", "自动重试一次", CodeMissingParameters} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误信息缺少 %q: %s", want, msg)
		}
	}
	if len(f.calls) != 2 {
		t.Fatalf("只能重试一次，实际调用 %d 次", len(f.calls))
	}
}

// 变量全是字母数字时被拒：不是变量字符的问题，重试没有意义。
func TestNotifyNoRetryWhenAllAlnum(t *testing.T) {
	calls := 0
	send := func(_, _, _ string, _ map[string]string) (bool, map[string]interface{}) {
		calls++
		return false, map[string]interface{}{"provider_code": CodeParamsIllegal}
	}
	_, err := sendWithFallback(send, "1", "s", "t", map[string]string{"code": "1234"})
	if err == nil || calls != 1 {
		t.Fatalf("不该重试: err=%v calls=%d", err, calls)
	}
}

func TestDescribeCommonCodes(t *testing.T) {
	cases := map[string]string{
		CodeTemplateIllegal:   "SMS_9",
		CodeSignatureIllegal:  "我的签名",
		CodeMobileIllegal:     "手机号",
		CodeBusinessLimit:     "频率",
		CodeAmountNotEnough:   "余额不足",
		CodeMissingParameters: "可用变量",
	}
	for c, want := range cases {
		if got := Describe(c, "", "SMS_9", "我的签名", nil); !strings.Contains(got, want) {
			t.Errorf("%s: %q 里应包含 %q", c, got, want)
		}
	}
	if got := Describe("isv.SOMETHING_NEW", "原文说明", "", "", nil); !strings.Contains(got, "原文说明") {
		t.Errorf("不认识的错误码应带上阿里云原文: %q", got)
	}
	// 请求级错误
	e := toSendError(map[string]interface{}{"error": "send sms request error: InvalidAccessKeyId.NotFound"}, "", "", nil)
	if !strings.Contains(e.Error(), "AccessKeyId") {
		t.Errorf("AccessKey 错误应被识别: %q", e.Error())
	}
}

func TestDescribeParamsTruncates(t *testing.T) {
	long := strings.Repeat("长", 50)
	got := Describe(CodeParamsIllegal, "", "", "", map[string]string{"code": "1", "tenant_name": long})
	if strings.Contains(got, long) || !strings.Contains(got, "tenant_name=") {
		t.Fatalf("超长变量值应截断显示: %q", got)
	}
}

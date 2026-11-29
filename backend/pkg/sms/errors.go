package sms

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// 阿里云短信常见的业务错误码（SendSms 响应体里的 Code）。
// 全表见 https://help.aliyun.com/zh/sms/developer-reference/api-error-codes
const (
	CodeOK                 = "OK"
	CodeParamsIllegal      = "isv.TEMPLATE_PARAMS_ILLEGAL"
	CodeMissingParameters  = "isv.TEMPLATE_MISSING_PARAMETERS"
	CodeTemplateIllegal    = "isv.SMS_TEMPLATE_ILLEGAL"
	CodeSignatureIllegal   = "isv.SMS_SIGNATURE_ILLEGAL"
	CodeSignSceneIllegal   = "isv.SMS_SIGNATURE_SCENE_ILLEGAL"
	CodeMobileIllegal      = "isv.MOBILE_NUMBER_ILLEGAL"
	CodeBusinessLimit      = "isv.BUSINESS_LIMIT_CONTROL"
	CodeDayLimit           = "isv.DAY_LIMIT_CONTROL"
	CodeAmountNotEnough    = "isv.AMOUNT_NOT_ENOUGH"
	CodeOutOfService       = "isv.OUT_OF_SERVICE"
	CodeParamLengthLimit   = "isv.PARAM_LENGTH_LIMIT"
	CodeAccountNotExists   = "isv.ACCOUNT_NOT_EXISTS"
	CodeAccountAbnormal    = "isv.ACCOUNT_ABNORMAL"
	CodeSystemError        = "isp.SYSTEM_ERROR"
	codeInvalidAccessKeyID = "InvalidAccessKeyId"
	codeSignatureMismatch  = "SignatureDoesNotMatch"
)

// SendError 一次发送失败。Error() 是给管理员看的中文说明，末尾带阿里云的错误码与
// RequestId——客户拿着这句话找阿里云工单或找我们，都能直接对上号。
// ProviderMessage 保留阿里云原文，供需要的调用方自取。
type SendError struct {
	ProviderCode    string
	ProviderMessage string
	RequestID       string
	// Hint 中文说明（Describe 的结果）
	Hint string
	// Retry 自动重试那一次的结果说明；没重试为空
	Retry string
}

func (e *SendError) Error() string {
	var b strings.Builder
	b.WriteString(e.Hint)
	var tail []string
	// 阿里云原文不进这里：认识的错误码 Hint 已经说清楚了，不认识的 Describe 会把原文放进 Hint。
	// 整句会进通知日志、后台测试发送的提示，越长越没人看完。
	if e.ProviderCode != "" {
		tail = append(tail, e.ProviderCode)
	}
	if e.RequestID != "" {
		tail = append(tail, "RequestId "+e.RequestID)
	}
	if len(tail) > 0 {
		b.WriteString("（" + strings.Join(tail, "，") + "）")
	}
	if e.Retry != "" {
		b.WriteString("；" + e.Retry)
	}
	return b.String()
}

var alnum = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// SplitAlnumParams 把模板变量按"值是不是纯字母数字"分成两份。
// 阿里云「验证码」类模板的变量值只接受 [A-Za-z0-9]，其余一律 isv.TEMPLATE_PARAMS_ILLEGAL。
// rejected 按键名排序，报错时顺序稳定。
func SplitAlnumParams(params map[string]string) (kept map[string]string, rejected []string) {
	kept = make(map[string]string, len(params))
	for k, v := range params {
		if alnum.MatchString(v) {
			kept[k] = v
		} else {
			rejected = append(rejected, k)
		}
	}
	sort.Strings(rejected)
	return kept, rejected
}

// paramPreviewMax 报错里每个变量值最多显示几个字：一段长文本塞进错误信息里没人看得完。
const paramPreviewMax = 20

// describeParams tenant_name=用户、purpose=登录
func describeParams(params map[string]string, keys []string) string {
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := []rune(params[k])
		s := string(v)
		if len(v) > paramPreviewMax {
			s = string(v[:paramPreviewMax]) + "…"
		}
		parts = append(parts, k+"="+s)
	}
	return strings.Join(parts, "、")
}

// Describe 把阿里云的错误码翻成管理员看得懂、知道该去哪改的中文。
// params 是这次上送的模板变量（用来指出哪个变量不合规），tpl / sign 是模板码与签名。
// 不认识的错误码原样给出阿里云的说明。
func Describe(providerCode, providerMessage, tpl, sign string, params map[string]string) string {
	switch providerCode {
	case CodeParamsIllegal:
		if _, rejected := SplitAlnumParams(params); len(rejected) > 0 {
			return fmt.Sprintf("阿里云验证码类模板的变量只能是字母或数字，本次发送的 %s 不符合；请改用通知类模板，或把模板改成只用 ${code}",
				describeParams(params, rejected))
		}
		return "模板变量的值不符合阿里云要求（常见原因：变量里含链接、敏感词，或超出长度）"
	case CodeMissingParameters:
		return fmt.Sprintf("模板 %s 里用到的变量本次没有提供：请对照后台模板编辑框下方的「可用变量」修改阿里云模板，或换一个变量更少的模板", tpl)
	case CodeTemplateIllegal:
		return fmt.Sprintf("短信模板 %s 不可用：请核对模板码是否填对、是否已审核通过、是否属于这个 AccessKey 所在的阿里云账号", tpl)
	case CodeSignatureIllegal:
		return fmt.Sprintf("短信签名「%s」不可用：请核对签名是否填对、是否已审核通过", sign)
	case CodeSignSceneIllegal:
		return fmt.Sprintf("短信签名「%s」与模板 %s 的类型不匹配（如验证码专用签名不能发通知短信）：请在阿里云换用通用签名或对应类型的模板", sign, tpl)
	case CodeMobileIllegal:
		return "收信手机号格式不正确"
	case CodeBusinessLimit, CodeDayLimit:
		return "触发阿里云发送频率限制（同一手机号每分钟、每小时、每天的条数有上限，可在阿里云控制台调整），请稍后再试"
	case CodeAmountNotEnough:
		return "阿里云账户余额不足，请先充值"
	case CodeOutOfService:
		return "阿里云短信业务已停机（通常是账户欠费），请检查阿里云账户"
	case CodeParamLengthLimit:
		return "模板变量的值超出阿里云的长度限制"
	case CodeAccountNotExists, CodeAccountAbnormal:
		return "阿里云账号不存在或状态异常，请检查 AccessKey 所属账号"
	case CodeSystemError:
		return "阿里云短信服务暂时异常，请稍后重试"
	}
	if providerMessage != "" {
		return "阿里云拒绝发送：" + providerMessage
	}
	return "阿里云拒绝发送"
}

// describeRequestError 请求级错误（没拿到业务响应）：AccessKey 填错是最常见的一种。
func describeRequestError(msg string) string {
	switch {
	case strings.Contains(msg, codeInvalidAccessKeyID):
		return "AccessKeyId 不存在或已被禁用，请到插件配置里核对"
	case strings.Contains(msg, codeSignatureMismatch):
		return "AccessKeySecret 不正确，请到插件配置里核对"
	}
	return "请求阿里云失败：" + msg
}

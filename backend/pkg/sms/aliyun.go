package sms

import (
	"encoding/json"
	"fmt"
	"strings"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	dysmsapi20170525 "github.com/alibabacloud-go/dysmsapi-20170525/v5/client"
	util "github.com/alibabacloud-go/tea-utils/v2/service"
	"github.com/alibabacloud-go/tea/tea"
)

// AliSmsClient 封装阿里云短信（Dysmsapi）客户端，提供给业务层更简单的发送接口。
type AliSmsClient struct {
	client *dysmsapi20170525.Client
}

// NewAliSmsClient 使用默认 endpoint（dysmsapi.aliyuncs.com）创建 AliSmsClient。
func NewAliSmsClient(accessKeyId, accessKeySecret string) (*AliSmsClient, error) {
	return NewAliSmsClientWithOptions(accessKeyId, accessKeySecret, "dysmsapi.aliyuncs.com", "")
}

// NewAliSmsClientWithOptions 创建 AliSmsClient，并允许自定义 endpoint/regionId。
// endpoint 为空时将回退到 dysmsapi.aliyuncs.com。
func NewAliSmsClientWithOptions(accessKeyId, accessKeySecret, endpoint, regionId string) (*AliSmsClient, error) {
	config := &openapi.Config{
		AccessKeyId:     tea.String(accessKeyId),
		AccessKeySecret: tea.String(accessKeySecret),
	}
	if endpoint != "" {
		config.Endpoint = tea.String(endpoint)
	} else {
		config.Endpoint = tea.String("dysmsapi.aliyuncs.com")
	}
	if regionId != "" {
		config.RegionId = tea.String(regionId)
	}
	cli, err := dysmsapi20170525.NewClient(config)
	if err != nil {
		return nil, err
	}
	return &AliSmsClient{client: cli}, nil
}

// Send 调用阿里云发送短信。
//
// templateParams 会被序列化为 JSON 并作为 TemplateParam 传给阿里云。
// 返回值为 (success, log)：
// - success=true 表示发送成功
// - success=false 表示发送失败（含请求级错误与阿里云业务返回非 OK）
//
// 失败原因与阿里云返回信息会整理到 log，方便上层写入推送记录的日志字段。
func (s *AliSmsClient) Send(phoneNumbers string, signName string, templateCode string, templateParams map[string]string) (bool, map[string]interface{}) {
	log := map[string]interface{}{}

	var param string
	if templateParams != nil {
		b, err := json.Marshal(templateParams)
		if err != nil {
			log["error"] = fmt.Sprintf("serialize template params error: %v", err)
			return false, log
		}
		param = string(b)
	}

	req := &dysmsapi20170525.SendSmsRequest{
		PhoneNumbers: tea.String(phoneNumbers),
		SignName:     tea.String(signName),
		TemplateCode: tea.String(templateCode),
	}
	if param != "" {
		req.TemplateParam = tea.String(param)
	}

	// 超时必须显式给：darabonba 的 RuntimeOptions 零值等于**不设超时**，
	// 底层 http.Client 也没有 Timeout —— 阿里云网关抽风时这个调用会一直挂着。
	// 短信是同步发的（注册验证码、告警通知都在请求链路上），一条卡死的连接
	// 会连带把调用它的那条请求一起拖住，并发一上来就是连接耗尽。
	// 5s 建连 / 20s 读：发短信是一次轻量 POST，正常在百毫秒级返回。
	runtime := &util.RuntimeOptions{
		ConnectTimeout: tea.Int(5000),
		ReadTimeout:    tea.Int(20000),
	}
	resp, err := s.client.SendSmsWithOptions(req, runtime)
	if err != nil {
		log["error"] = fmt.Sprintf("send sms request error: %v", err)
		return false, log
	}

	if resp == nil || resp.Body == nil {
		log["error"] = "empty response from aliyun"
		return false, log
	}

	providerCode := tea.StringValue(resp.Body.Code)
	providerMessage := tea.StringValue(resp.Body.Message)
	requestId := tea.StringValue(resp.Body.RequestId)

	log["provider_code"] = providerCode
	log["provider_message"] = providerMessage
	log["request_id"] = requestId

	if providerCode != "OK" {
		return false, log
	}

	return true, log
}

// Result Notify 的附加信息。
type Result struct {
	// Dropped 第一次被阿里云以 isv.TEMPLATE_PARAMS_ILLEGAL 拒绝后，重试时去掉的变量名。
	// 非空且返回 nil 错误 = 去掉这些变量后发成功了（模板多半是「验证码」类型）。
	Dropped []string
}

// rawSender 一次真实的 SendSms 调用，返回值同 AliSmsClient.Send。抽出来是为了脱网测重试逻辑。
type rawSender func(phone, sign, tpl string, params map[string]string) (bool, map[string]interface{})

// Notify 发一条模板短信。失败时返回 *SendError：中文说明 + 阿里云错误码 + RequestId。
//
// 阿里云回 isv.TEMPLATE_PARAMS_ILLEGAL 时，只带值为纯字母数字的变量**重试一次**：
// 「验证码」类模板的变量值只认 [A-Za-z0-9]，而我们给每条通知都带了 tenant_name、purpose
// 这类中文变量——模板里只用 ${code} 的验证码模板就这样被整条拒掉。
// 不在第一次就剔：「通知」类模板接受中文值，模板里用到的变量少传一个反而会
// isv.TEMPLATE_MISSING_PARAMETERS，好好的通知短信就发不出去了。
func (s *AliSmsClient) Notify(phone, sign, tpl string, params map[string]string) (Result, error) {
	return sendWithFallback(s.Send, phone, sign, tpl, params)
}

func sendWithFallback(send rawSender, phone, sign, tpl string, params map[string]string) (Result, error) {
	ok, log := send(phone, sign, tpl, params)
	if ok {
		return Result{}, nil
	}
	first := toSendError(log, tpl, sign, params)
	if first.ProviderCode != CodeParamsIllegal {
		return Result{}, first
	}
	kept, rejected := SplitAlnumParams(params)
	if len(rejected) == 0 || len(kept) == 0 {
		// 全是字母数字（不是这个原因）或者剔完一个不剩（模板不可能只靠空参数发出去）：重试没有意义
		return Result{}, first
	}
	res := Result{Dropped: rejected}
	ok, log = send(phone, sign, tpl, kept)
	if ok {
		return res, nil
	}
	second := toSendError(log, tpl, sign, kept)
	first.Retry = "已去掉 " + strings.Join(rejected, "、") + " 自动重试一次，仍失败：" + second.Hint
	if second.ProviderCode != "" {
		first.Retry += "（" + second.ProviderCode + "）"
	}
	return res, first
}

// toSendError 把 Send 返回的日志整理成 SendError。
func toSendError(log map[string]interface{}, tpl, sign string, params map[string]string) *SendError {
	str := func(k string) string {
		v, _ := log[k].(string)
		return v
	}
	e := &SendError{
		ProviderCode:    str("provider_code"),
		ProviderMessage: str("provider_message"),
		RequestID:       str("request_id"),
	}
	switch {
	case e.ProviderCode != "":
		e.Hint = Describe(e.ProviderCode, e.ProviderMessage, tpl, sign, params)
	case str("error") != "":
		e.Hint = describeRequestError(str("error"))
	default:
		e.Hint = "阿里云没有返回结果"
	}
	return e
}

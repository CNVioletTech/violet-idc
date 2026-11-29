package notification

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/sms"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// smsPlugin 短信渠道（阿里云）。
//
// 阿里云短信必须使用已报备的模板：模板码取自 NotifyMessage.Extra["sms_template_code"]，
// 缺省时回退到插件配置的 default_template_code；变量取 NotifyMessage.Vars。
type smsPlugin struct{}

func (smsPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "sms",
		Type:        plugin.TypeNotification,
		Title:       "短信",
		Version:     "1.0.0",
		Description: "阿里云短信通知：到期提醒、余额预警等（需事先报备签名与模板）",
		ConfigSchema: []plugin.ConfigField{
			// AccessKeyId 与 Secret 是一对，单独拿到 Id 也是一条能用来定位/关联
			// 阿里云账号的凭据线索，按密钥对待：列表接口掩码、日志不打
			{Key: "access_key_id", Label: "AccessKeyId", Type: plugin.FieldPassword, Required: true, Secret: true},
			{Key: "access_key_secret", Label: "AccessKeySecret", Type: plugin.FieldPassword, Required: true, Secret: true},
			{Key: "sign_name", Label: "短信签名", Type: plugin.FieldText, Required: true,
				Help: "阿里云里已审核通过的签名；模板请选「通知短信」类型——「验证码」类型的变量值只能是字母或数字，带中文称呼的模板会被拒"},
			{Key: "default_template_code", Label: "默认模板码", Type: plugin.FieldText,
				Help: "未按事件指定模板时使用；不要填验证码类模板（它的变量值只能是字母或数字，大多数通知发不出去）"},
		},
	}
}

func (smsPlugin) cfg() map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("sms")
}

func (p smsPlugin) Send(ctx context.Context, msg plugin.NotifyMessage) error {
	c := p.cfg()
	keyID := strings.TrimSpace(c["access_key_id"])
	secret := strings.TrimSpace(c["access_key_secret"])
	sign := strings.TrimSpace(c["sign_name"])
	if keyID == "" || secret == "" || sign == "" {
		return errors.New("sms: 阿里云短信凭据或签名未配置")
	}
	phone := strings.TrimSpace(msg.To)
	if phone == "" {
		return errors.New("sms: 收信手机号为空")
	}

	tplCode := strings.TrimSpace(c["default_template_code"])
	if msg.Extra != nil {
		if v, ok := msg.Extra["sms_template_code"].(string); ok && strings.TrimSpace(v) != "" {
			tplCode = strings.TrimSpace(v)
		}
	}
	if tplCode == "" {
		return errors.New("sms: 未指定短信模板码")
	}

	client, err := sms.NewAliSmsClient(keyID, secret)
	if err != nil {
		return fmt.Errorf("sms: 初始化客户端失败: %w", err)
	}

	// 阿里云 SDK 的 SendSmsWithOptions 既不吃 ctx 也没配超时
	// （pkg/sms 传的是空 RuntimeOptions），对端不响应时会一直阻塞。
	// 通知是同步调的（Dispatch → 插件 Send），一次卡死会把整条链路挂住，
	// 出账/提醒任务里逐租户发短信时后面的全都发不出去。
	// 这里给调用方一个硬上界：超时就返回，不再等 SDK。
	//
	// 真正的修法是在 pkg/sms 里给 RuntimeOptions 填上
	// ReadTimeout/ConnectTimeout，让底层连接自己断开；本轮不动那个包，
	// 所以退而求其次——通道带缓冲，SDK 迟到的结果有地方放，goroutine 不会永久泄漏。
	done := make(chan error, 1)
	go func() {
		// Notify 在阿里云回 isv.TEMPLATE_PARAMS_ILLEGAL 时会只带字母数字变量重试一次，
		// 失败时的错误已经是给管理员看的中文（带阿里云错误码），直接进通知日志
		res, err := client.Notify(phone, sign, tplCode, msg.Vars)
		if err != nil {
			done <- fmt.Errorf("sms: 发送失败：%w", err)
			return
		}
		if len(res.Dropped) > 0 {
			hlog.CtxWarnf(ctx, "sms: 模板 %s 不接受非字母数字的变量，已去掉 %v 重发成功；建议改用阿里云「通知短信」类模板",
				tplCode, res.Dropped)
		}
		done <- nil
	}()
	timer := time.NewTimer(smsSendTimeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return fmt.Errorf("sms: 发送超时(%s)", smsSendTimeout)
	case <-ctx.Done():
		return fmt.Errorf("sms: 发送被取消: %w", ctx.Err())
	}
}

// smsSendTimeout 单条短信的发送上界。阿里云正常在秒级返回，30s 已经很宽松。
const smsSendTimeout = 30 * time.Second

func init() { plugin.Register(smsPlugin{}) }

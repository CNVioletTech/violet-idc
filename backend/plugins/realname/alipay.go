// Package realname 收敛所有实名认证渠道插件。
// 各插件在 init() 里 plugin.Register 自注册；被 blank import 触发即可。
package realname

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alipay"
	"Printf/backend_template/pkg/plugin"

	alipaysdk "github.com/smartwalle/alipay/v3"
)

// alipayPlugin 支付宝「身份认证」渠道（alipay.user.certify.open.*）。
//
// 插件名不能叫 "alipay"——registry 是全局唯一命名空间，"alipay" 已被支付渠道插件占用，
// 重名会在 init 阶段 panic。
//
// 计费提醒：initialize 按次真实扣费，别在重试路径上重复调用（见 service 层的复用逻辑）。
type alipayPlugin struct{}

func (alipayPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:    "alipay_realname",
		Type:    plugin.TypeRealName,
		Title:   "支付宝实名认证",
		Version: "1.0.0",
		// 「余额」那句是需求表 #18：站长把钱放在余额宝里，核验扣不到费，客户实名做不了。插件卡片显示 Description，
		// 配置弹窗显示 AppID 的 Help，两处都写上。
		Description: "支付宝身份认证：initialize 建单 → certify 生成 H5 核验链接 → query 查结果。按次计费。" +
			"注意：实名认证用的支付宝账户，钱要放在「余额」里，不能放在余额宝、余利宝这类理财产品里，否则可能扣不到核验费，客户就做不了实名。",
		ConfigSchema: []plugin.ConfigField{
			{Key: "app_id", Label: "AppID", Type: plugin.FieldText, Required: true,
				Help: "实名认证每做一次，支付宝按次从这个应用所属的支付宝账户扣费。账户里的钱要放在「余额」里，" +
					"不能放在余额宝、余利宝这类理财产品里，否则可能扣不到费，客户就做不了实名。"},
			{Key: "private_key", Label: "应用私钥", Type: plugin.FieldTextarea, Required: true, Secret: true},
			{Key: "alipay_public_key", Label: "支付宝公钥", Type: plugin.FieldTextarea, Required: true, Secret: true},
			{Key: "gateway_url", Label: "网关地址", Type: plugin.FieldText, Default: "https://openapi.alipay.com/gateway.do"},
			{
				Key: "biz_code", Label: "认证场景", Type: plugin.FieldSelect, Default: string(alipaysdk.CertifyBizCodeFace),
				Options: []plugin.Option{
					{Label: "多因子人脸认证 (FACE)", Value: string(alipaysdk.CertifyBizCodeFace)},
					{Label: "多因子证照认证 (CERT_PHOTO)", Value: string(alipaysdk.CertifyBizCodeCertPhoto)},
					{Label: "多因子证照和人脸认证 (CERT_PHOTO_FACE)", Value: string(alipaysdk.CertifyBizCodeCertPhotoFace)},
					{Label: "多因子快捷认证 (SMART_FACE)", Value: string(alipaysdk.CertifyBizCodeSmartFace)},
				},
				Help: "须与在支付宝侧签约开通的认证场景一致，否则 initialize 会被拒绝",
			},
			{Key: "return_url", Label: "回跳地址", Type: plugin.FieldText, Required: true,
				Help: "用户完成核验后回跳的前端页面，如 https://域名/user/real-name"},

			// ↓ 计费策略。语义与默认值的唯一权威在 realname_service/fee.go 的
			// DefaultFreeTimes / DefaultFeeAmount，这里的 Default 只是表单初值，两边要一致。
			{Key: "free_times", Label: "免费核验次数", Type: plugin.FieldNumber, Default: "1",
				Help: "每个租户可免费发起的在线核验次数（按已发起次数计，不看是否通过）。" +
					"填 0 表示第一次就收费；留空按 1 算"},
			{Key: "fee_amount", Label: "超出后每次收费(元)", Type: plugin.FieldText, Default: "1.00",
				Help: "超出免费次数后，每次发起核验从租户余额扣除的金额。" +
					"支付宝身份认证按次向平台收费 1 元/次，默认即平台成本价；填 0 表示不收费"},
		},
	}
}

// effectiveConfig 合并「插件配置(优先) + 支付宝支付渠道的环境变量(兜底)」。
// 实名与支付通常是同一个 AppID/密钥对，所以凭据兜底复用 APP_ALIPAY_*；
// return_url / biz_code 是实名特有的，只从插件配置取。
func (alipayPlugin) effectiveConfig() (cfg alipay.Config, bizCode, returnURL string) {
	pc := map[string]string{}
	if globals.PluginManager != nil {
		pc = globals.PluginManager.Config("alipay_realname")
	}
	var env config.AlipayConfig
	if globals.Cfg != nil {
		env = globals.Cfg.Alipay
	}
	pick := func(k, fallback string) string {
		if v := strings.TrimSpace(pc[k]); v != "" {
			return v
		}
		return fallback
	}
	cfg = alipay.Config{
		AppID:           pick("app_id", env.AppID),
		PrivateKey:      pick("private_key", env.PrivateKey),
		AlipayPublicKey: pick("alipay_public_key", env.AlipayPublicKey),
		GatewayURL:      pick("gateway_url", env.GatewayURL),
		AppAuthToken:    pick("app_auth_token", env.AppAuthToken),
	}
	bizCode = pick("biz_code", string(alipaysdk.CertifyBizCodeFace))
	returnURL = strings.TrimSpace(pc["return_url"])
	return
}

func (p alipayPlugin) Initialize(ctx context.Context, req plugin.RealNameInitRequest) (*plugin.RealNameInitResult, error) {
	cfg, bizCode, returnURL, err := p.ready()
	if err != nil {
		return nil, err
	}
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return nil, err
	}
	if req.ReturnURL != "" {
		returnURL = req.ReturnURL
	}
	if returnURL == "" {
		return nil, fmt.Errorf("alipay_realname: 未配置回跳地址 return_url")
	}
	rsp, err := c.UserCertifyOpenInitialize(ctx, alipaysdk.UserCertifyOpenInitialize{
		AppAuthToken: cfg.AppAuthToken,
		OuterOrderNo: req.OuterOrderNo,
		BizCode:      alipaysdk.CertifyBizCode(bizCode),
		IdentityParam: alipaysdk.IdentityParam{
			// 支付宝要求固定值，见 SDK certify_type.go 的字段注释
			IdentityType: "CERT_INFO",
			CertType:     "IDENTITY_CARD",
			CertName:     req.CertName,
			CertNo:       req.CertNo,
		},
		MerchantConfig: alipaysdk.MerchantConfig{ReturnURL: returnURL},
	})
	if err != nil {
		return nil, fmt.Errorf("alipay certify initialize: %w", err)
	}
	if rsp.IsFailure() {
		return nil, fmt.Errorf("alipay certify initialize rejected: code=%s sub_code=%s sub_msg=%s", rsp.Code, rsp.SubCode, rsp.SubMsg)
	}
	if strings.TrimSpace(rsp.CertifyId) == "" {
		return nil, fmt.Errorf("alipay certify initialize: 返回的 certify_id 为空")
	}
	return &plugin.RealNameInitResult{CertifyID: rsp.CertifyId}, nil
}

func (p alipayPlugin) CertifyURL(ctx context.Context, certifyID string) (string, error) {
	cfg, _, _, err := p.ready()
	if err != nil {
		return "", err
	}
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return "", err
	}
	// certify 这一步不发 HTTP 请求，只是把签名后的参数拼成一个 GET 地址给用户跳转。
	u, err := c.UserCertifyOpenCertify(alipaysdk.UserCertifyOpenCertify{
		AppAuthToken: cfg.AppAuthToken,
		CertifyId:    certifyID,
	})
	if err != nil {
		return "", fmt.Errorf("alipay certify build url: %w", err)
	}
	return u.String(), nil
}

func (p alipayPlugin) Query(ctx context.Context, certifyID string) (*plugin.RealNameQueryResult, error) {
	cfg, _, _, err := p.ready()
	if err != nil {
		return nil, err
	}
	c, err := alipay.ClientFor(cfg)
	if err != nil {
		return nil, err
	}
	// 用户还没走完流程时支付宝返回的是业务失败，而不是一个「进行中」的正常响应。
	// 这里只把「明确表示尚未完成」的情况降级成 Done=false，其余照常报错，
	// 由调用方保持「审核中」并留给管理端人工兜底。
	//
	// 注意：下面 certifyInProgress 里那组 sub_code / 文案是按支付宝文档写的，
	// 未经真实联调核实（该接口按次计费，本地只跑了 mock 网关）。联调后如有出入，改那里。
	rsp, err := c.UserCertifyOpenQuery(ctx, alipaysdk.UserCertifyOpenQuery{
		AppAuthToken: cfg.AppAuthToken,
		CertifyId:    certifyID,
	})
	if err != nil {
		// SDK 在响应体没带 sign 时，会把业务错误直接当 error 抛出来而不是填进 rsp
		// （见 alipay.Client.decode）。两种形态都要认，否则「进行中」会被当成故障。
		var aerr *alipaysdk.Error
		if errors.As(err, &aerr) && certifyInProgress(aerr.SubCode, aerr.SubMsg) {
			return &plugin.RealNameQueryResult{Done: false}, nil
		}
		return nil, fmt.Errorf("alipay certify query: %w", err)
	}
	if rsp.IsFailure() {
		if certifyInProgress(rsp.SubCode, rsp.SubMsg) {
			return &plugin.RealNameQueryResult{Done: false}, nil
		}
		return nil, fmt.Errorf("alipay certify query rejected: code=%s sub_code=%s sub_msg=%s", rsp.Code, rsp.SubCode, rsp.SubMsg)
	}
	passed := strings.EqualFold(strings.TrimSpace(rsp.Passed), "T")
	reason := strings.TrimSpace(rsp.SubMsg)

	// passed=F 有两种完全不同的含义，响应体本身分不出来：
	//   a) 用户做了核验但没通过（人证不符等）—— 这时会带 fail_reason / sub_msg；
	//   b) 用户压根还没走完流程 —— 这时没有任何失败原因。
	//
	// 线上实测踩过 (b)：用户在电脑上点了认证但没完成（认证页是 alipays://
	// 深度链接，桌面浏览器唤不起 App），query 返回 passed=F 且无原因，
	// 却被判成「未通过」。后果不只是状态错——「未通过」不是「进行中」，
	// 复用窗口随之失效，用户每点一次重试就真调一次 initialize（按次计费）。
	// 实测连续产生了 4 次计费调用。
	//
	// 所以：没有具体失败原因的 passed=F 一律当作「尚未完成」，保持进行中。
	// 宁可让一次真实失败多停留一会儿（23 小时后 certify_id 自然过期），
	// 也不能把「没做完」判成「没通过」——后者会花钱。
	if !passed && reason == "" && strings.TrimSpace(rsp.IdentityInfo) == "" {
		return &plugin.RealNameQueryResult{Done: false}, nil
	}

	res := &plugin.RealNameQueryResult{
		Done:         true,
		Passed:       passed,
		IdentityInfo: rsp.IdentityInfo,
	}
	if !res.Passed {
		res.FailReason = reason
		if res.FailReason == "" {
			res.FailReason = "支付宝身份认证未通过"
		}
	}
	return res, nil
}

// certifyInProgress 判断查询失败是否只是「用户尚未完成核验」。
func certifyInProgress(subCode, subMsg string) bool {
	sc := strings.ToUpper(strings.TrimSpace(subCode))
	switch {
	case strings.Contains(sc, "NOT_FINISH"), // CERTIFY_NOT_FINISH / ACQ.CERTIFY_NOT_FINISH
		strings.Contains(sc, "PROCESSING"),
		strings.Contains(sc, "IN_PROCESS"):
		return true
	}
	return strings.Contains(subMsg, "未完成") || strings.Contains(subMsg, "进行中")
}

// ready 取出可用配置；凭据缺失时给出明确报错，避免把「没配」伪装成「渠道故障」。
func (p alipayPlugin) ready() (cfg alipay.Config, bizCode, returnURL string, err error) {
	cfg, bizCode, returnURL = p.effectiveConfig()
	if strings.TrimSpace(cfg.AppID) == "" || strings.TrimSpace(cfg.PrivateKey) == "" {
		return cfg, bizCode, returnURL, fmt.Errorf("alipay_realname: 未配置 app_id / private_key")
	}
	return cfg, bizCode, returnURL, nil
}

var _ plugin.RealNamePlugin = alipayPlugin{}

func init() { plugin.Register(alipayPlugin{}) }

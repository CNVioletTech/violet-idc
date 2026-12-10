package alipay

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	alipaysdk "github.com/smartwalle/alipay/v3"
)

// HTTPClient 支付宝客户端发请求用的 HTTP 客户端。
//
// SDK 默认用 http.DefaultClient，没有超时：当面付下单（precreate）、换授权令牌这类服务端调用
// 就在客户点「去支付」的请求里同步发，支付宝那边卡住，客户的请求就跟着一直挂着。这里给 20 秒上限。
// 测试把它换成模拟网关（RoundTripper 进程内应答，不连支付宝）；只影响之后新建的客户端。
var HTTPClient = &http.Client{Timeout: 20 * time.Second}

// Config 构建支付宝客户端所需配置（插件按此传入，实现配置驱动）。
type Config struct {
	AppID           string
	PrivateKey      string
	AlipayPublicKey string
	GatewayURL      string
	AppAuthToken    string
}

func (c Config) hash() string {
	h := sha256.Sum256([]byte(c.AppID + "|" + c.PrivateKey + "|" + c.AlipayPublicKey + "|" + c.GatewayURL + "|" + c.AppAuthToken))
	return hex.EncodeToString(h[:])
}

var (
	cacheMu     sync.RWMutex
	clientCache = map[string]*alipaysdk.Client{}
)

// ClientFor 按配置构建（或从缓存取）支付宝客户端。
// 配置变化（哈希不同）时重建，实现"后台改配置即时生效"。
func ClientFor(cfg Config) (*alipaysdk.Client, error) {
	// 支付宝公钥与 app_id/private_key 同级必填：缺了它客户端就没有验签用的公钥，
	// 回调"验签"退化成不验，任何人构造一条 trade_status=TRADE_SUCCESS 都能过。
	if strings.TrimSpace(cfg.AppID) == "" || strings.TrimSpace(cfg.PrivateKey) == "" ||
		strings.TrimSpace(cfg.AlipayPublicKey) == "" {
		return nil, fmt.Errorf("alipay: app_id/private_key/alipay_public_key 为空")
	}
	// 换了 HTTPClient（测试注入模拟网关）的客户端不能和之前缓存的混用
	key := cfg.hash() + fmt.Sprintf("|%p", HTTPClient)

	cacheMu.RLock()
	if c, ok := clientCache[key]; ok {
		cacheMu.RUnlock()
		return c, nil
	}
	cacheMu.RUnlock()

	gatewayURL := strings.TrimSpace(cfg.GatewayURL)
	lower := strings.ToLower(gatewayURL)
	isProduction := !strings.Contains(lower, "alipaydev") && !strings.Contains(lower, "sandbox")

	opts := []alipaysdk.OptionFunc{alipaysdk.WithHTTPClient(HTTPClient)}
	if gatewayURL != "" {
		if isProduction {
			opts = append(opts, alipaysdk.WithProductionGateway(gatewayURL))
		} else {
			opts = append(opts, alipaysdk.WithSandboxGateway(gatewayURL))
		}
	}
	c, err := alipaysdk.New(cfg.AppID, cfg.PrivateKey, isProduction, opts...)
	if err != nil {
		return nil, fmt.Errorf("alipay: create client failed: %w", err)
	}
	if err := c.LoadAliPayPublicKey(strings.TrimSpace(cfg.AlipayPublicKey)); err != nil {
		return nil, fmt.Errorf("alipay: load public key failed: %w", err)
	}

	cacheMu.Lock()
	clientCache[key] = c
	cacheMu.Unlock()
	return c, nil
}

// PaidStatus 判断回调/查单返回的交易状态是否为「已支付」。
func PaidStatus(status alipaysdk.TradeStatus) bool {
	return status == alipaysdk.TradeStatusSuccess || status == alipaysdk.TradeStatusFinished
}

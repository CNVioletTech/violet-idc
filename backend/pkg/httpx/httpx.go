// Package httpx 收敛出站 HTTP 调用的两件公共防护：不跟随重定向、限量读响应体。
//
// 两件事各自都只有三行，散在十几个调用点里的代价不是重复代码，而是**漏掉一个
// 就等于没做**：
//
//   - 重定向：Go 的 http.Client 默认最多跟 10 跳，跟随时会把原请求的
//     Authorization / 自定义签名头一起带走（同 host 时必定带，跨 host 时
//     Go 只剥 Authorization、剥不掉自定义头）。对外部渠道/管理员可填的地址
//     发请求时，这等于把凭据交给了重定向目标；对已经做过 SSRF 校验的地址
//     发请求时，302 到内网就把校验整个绕过了。
//   - 响应体：裸 io.ReadAll 是"对方返回多大就往内存里吃多大"。上游是外部
//     服务（甚至是后台可填的自定义 base_url），一个超大/流式响应就能把进程撑爆。
package httpx

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultMaxRespBytes 单次响应默认最多读入的字节数。
// 本仓所有上游返回的都是 KB 级 JSON，4MB 已经极宽松。
const DefaultMaxRespBytes = 4 << 20 // 4MB

// NoRedirect 直接装进 http.Client.CheckRedirect：收到 3xx 就把这一跳的响应
// 原样返回给调用方，不再自动跟随。
//
// 用 http.ErrUseLastResponse 而不是返回一个普通 error：后者会让 Do 返回
// *url.Error（调用方看到的是"请求失败"），前者让调用方拿到真实的 3xx 状态码，
// 该报错报错、该记录记录。
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// NoKeepAliveTransport 不复用连接的 Transport，其余行为与标准库默认值一致。
//
// **必须从 DefaultTransport 克隆**，不能 &http.Transport{} 起一个新的：
// 零值 Transport 没有 Proxy（客户机器上的 HTTP_PROXY/HTTPS_PROXY 会被忽略，
// 走代理才能出网的环境直接失联）、没有拨号与 TLS 握手超时、也不启用 HTTP/2。
// 这几样都是"平时看不出来、在某个客户环境里突然要命"的东西。
//
// 关掉 keep-alive 的理由见 DoRetry：域名后面挂着十几个 CDN 节点时，
// 复用连接会把后续请求一直钉在同一个（可能是坏的）节点上。
func NoKeepAliveTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = true
	return tr
}

// DoRetry 发请求，网络层失败时换一条新连接重试。
//
// 为什么需要它：授权与更新这两条回连打的是**客户自己的网络到我们的 CDN**，
// 而 CDN 的一个域名后面常有十几个 A 记录。真实案例：客户机器上 curl 一次就通
// （随机挑中一个好节点），程序却每次都超时 —— 挑中了一个"TCP 连得上、
// 但不回响应"的节点，于是干等到超时。一次请求就判定"连不上服务器"，
// 对这种半死节点是最差的策略：重来一次多半就落到别的节点上了。
//
// 每次重试都用新连接（调用方给的 client 应关掉 keep-alive），否则会一直
// 复用那条通往坏节点的连接，重试等于白重。
//
// 只重试**传输层**失败（超时、连接被拒、EOF）。服务器给了响应就返回，
// 哪怕是 5xx —— 那是对端的判断，重试解决不了，还会放大它的负载。
func DoRetry(client *http.Client, req *http.Request, attempts int) (*http.Response, error) {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			// 请求体要能重放。http.NewRequest 对 bytes.Reader/Buffer 会自动
			// 装好 GetBody；装不上的（未知长度的流）就不重试，避免发出半截请求体。
			if req.Body != nil {
				if req.GetBody == nil {
					break
				}
				body, err := req.GetBody()
				if err != nil {
					break
				}
				req.Body = body
			}
			// 退避一下：坏节点常常是瞬时的，紧接着重发容易再撞上同一条路径
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-time.After(time.Duration(i) * 500 * time.Millisecond):
			}
		}
		resp, err := client.Do(req)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		// 调用方主动取消（或整体超时）就别再试了
		if req.Context().Err() != nil {
			break
		}
	}
	return nil, lastErr
}

// ReadLimited 最多从 r 读 max 字节；max <= 0 时用 DefaultMaxRespBytes。
//
// 截断不报错：调用方要的是"够用来解析/记日志的那一段"，超出上限本身就说明
// 对端返回的不是预期结构，后续的 Unmarshal 会失败并带上这段内容做诊断。
// 返回 error 只反映读取过程本身出的问题（连接中断等）。
func ReadLimited(r io.Reader, max int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if max <= 0 {
		max = DefaultMaxRespBytes
	}
	return io.ReadAll(io.LimitReader(r, max))
}

// StripURLError 剥掉 *url.Error 外壳，只留底层原因（超时、连接被重置、DNS 出错……）。
//
// *url.Error.Error() 会把完整请求地址拼进文本，查询串原样保留。协议规定凭据只能放在查询串里的
// （公众号网页授权的 AppSecret、易支付查单的商户 key），这条错误一旦被包装往上抛，就会进日志、
// 甚至回给客户（cr-1210 pay-04 / pay-07）。传输层出错时先过一遍这个再包装。
func StripURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

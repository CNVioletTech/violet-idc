// Package llm 大模型调用抽象。
//
// 绝大多数国产/海外模型（DeepSeek、通义千问 Qwen、智谱 GLM、小米 MiMo、
// Kimi、OpenAI 等）都提供 OpenAI 兼容的 /chat/completions 接口，
// 因此用一个通用客户端即可覆盖，各家差异仅在 base_url 与 model；
// Anthropic Claude 是另一套协议（/v1/messages + x-api-key），单独实现。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"
)

// Message 一轮对话消息。
type Message struct {
	Role    string `json:"role"` // system / user / assistant
	Content string `json:"content"`
}

// Request 生成请求。
type Request struct {
	Model       string
	Messages    []Message
	Temperature float64
	MaxTokens   int
}

// Response 生成结果。
type Response struct {
	Content      string
	PromptTokens int
	OutputTokens int
	Model        string
}

// Client 大模型客户端。
type Client interface {
	Chat(ctx context.Context, req Request) (*Response, error)
}

const defaultTimeout = 60 * time.Second

// ---------- OpenAI 兼容实现（DeepSeek / Qwen / GLM / MiMo / Kimi / OpenAI …）----------

// OpenAICompatible 走 /chat/completions 的通用客户端。
type OpenAICompatible struct {
	BaseURL string // 如 https://api.deepseek.com/v1
	APIKey  string
	Model   string
	Timeout time.Duration
	// Transport 可选：调用方（plugins/ai）在 base_url 是后台自填地址时，
	// 传一个把校验过的 IP 钉死的 Transport（httpx.SafeTransport）进来。
	// 留空则用默认 Transport —— 只有目标是内置厂商域名时才该留空，
	// 因为默认 Transport 发请求时会自己再解析一次域名，
	// 那一次解析可以指向内网（DNS rebinding），SSRF 校验会被绕过。
	Transport http.RoundTripper
}

func (c OpenAICompatible) Chat(ctx context.Context, req Request) (*Response, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return nil, fmt.Errorf("llm: API Key 未配置")
	}
	model := req.Model
	if model == "" {
		model = c.Model
	}
	if model == "" {
		return nil, fmt.Errorf("llm: 模型名未配置")
	}
	body := map[string]any{
		"model":    model,
		"messages": req.Messages,
	}
	if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	raw, _ := json.Marshal(body)

	url := strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)

	data, err := doRequest(httpReq, c.Timeout, c.Transport)
	if err != nil {
		return nil, err
	}
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("llm: 解析响应失败: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("llm: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("llm: 模型未返回内容")
	}
	return &Response{
		Content:      strings.TrimSpace(out.Choices[0].Message.Content),
		PromptTokens: out.Usage.PromptTokens,
		OutputTokens: out.Usage.CompletionTokens,
		Model:        model,
	}, nil
}

// ---------- Anthropic Claude 实现 ----------

// Anthropic 走 /v1/messages 的客户端（协议与 OpenAI 不同）。
type Anthropic struct {
	BaseURL string // 默认 https://api.anthropic.com
	APIKey  string
	Model   string
	Timeout time.Duration
	// Transport 同 OpenAICompatible.Transport。
	Transport http.RoundTripper
}

func (c Anthropic) Chat(ctx context.Context, req Request) (*Response, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return nil, fmt.Errorf("llm: API Key 未配置")
	}
	model := req.Model
	if model == "" {
		model = c.Model
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}

	// Anthropic 的 system 是独立字段，需从 messages 里剥离
	var system string
	msgs := make([]Message, 0, len(req.Messages))
	for _, m := range req.Messages {
		if m.Role == "system" {
			if system != "" {
				system += "\n\n"
			}
			system += m.Content
			continue
		}
		msgs = append(msgs, m)
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 1024 // Anthropic 要求必填
	}
	body := map[string]any{
		"model":      model,
		"messages":   msgs,
		"max_tokens": maxTokens,
	}
	if system != "" {
		body["system"] = system
	}
	if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	raw, _ := json.Marshal(body)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	data, err := doRequest(httpReq, c.Timeout, c.Transport)
	if err != nil {
		return nil, err
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("llm: 解析响应失败: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("llm: %s", out.Error.Message)
	}
	var sb strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			sb.WriteString(c.Text)
		}
	}
	if sb.Len() == 0 {
		return nil, fmt.Errorf("llm: 模型未返回内容")
	}
	return &Response{
		Content:      strings.TrimSpace(sb.String()),
		PromptTokens: out.Usage.InputTokens,
		OutputTokens: out.Usage.OutputTokens,
		Model:        model,
	}, nil
}

func doRequest(req *http.Request, timeout time.Duration, transport http.RoundTripper) ([]byte, error) {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	// 不跟随重定向：请求头里带着 API Key，302 到别处等于把密钥送出去；
	// base_url 还是后台可填的自由文本（见 plugins/ai），跟随重定向会让
	// 已做过的 SSRF 校验形同虚设。
	client := &http.Client{Timeout: timeout, CheckRedirect: httpx.NoRedirect, Transport: transport}
	// 自带 Transport 的场景是"这次请求只许连到校验过的那几个 IP"，
	// 每次构造都会新建一个 Transport，用完必须回收空闲连接。
	if transport != nil {
		defer client.CloseIdleConnections()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm: 请求失败: %w", err)
	}
	defer resp.Body.Close()
	// 限量读：对端是外部服务（还可能是管理员填的自定义 base_url），
	// 裸 ReadAll 意味着对方返回多大就往内存里吃多大，一个流式/超大响应
	// 就能把进程撑爆。正常一次补全的 JSON 响应是 KB 级，4MB 已经极宽松。
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("llm: HTTP %d %s", resp.StatusCode, truncate(data, 300))
	}
	return data, nil
}

func truncate(b []byte, n int) string {
	r := []rune(string(b))
	if len(r) > n {
		return string(r[:n])
	}
	return string(r)
}

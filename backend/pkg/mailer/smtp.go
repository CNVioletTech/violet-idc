// Package mailer 提供最小可用的 SMTP 邮件发送能力（标准库实现，无第三方依赖）。
package mailer

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Config SMTP 配置。
type Config struct {
	Host     string // smtp.example.com
	Port     int    // 465(SSL) / 587(STARTTLS) / 25
	Username string
	Password string
	From     string // 发件人邮箱；留空则用 Username
	FromName string // 发件人显示名
	SSL      bool   // true=直连 SSL(通常 465)，false=明文/STARTTLS(587/25)
	// Encoding 正文的传输编码（Content-Transfer-Encoding）：
	// 空/8bit = UTF-8 原样发；base64 / quoted-printable = 按该编码封装；7bit / binary = 只标头。
	// 有些老邮件网关（尤其企业自建 Exchange、部分国内 ISP）对 8bit 中文正文会乱码
	// 或直接退信，切成 base64 就好——所以做成可配。
	Encoding string
}

// SMTP 超时。dialTimeout 只管建连，sessionTimeout 管整段会话。
const (
	dialTimeout    = 15 * time.Second
	sessionTimeout = 60 * time.Second
)

// tlsConfigFor 生成握手用的 TLS 配置。抽成变量只是为了让单测能换上一份
// 信任自签证书的根池——生产路径上它永远是下面这个默认实现，
// 不提供任何"跳过校验"的配置开关。
var tlsConfigFor = func(host string) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

// encodeHeaderWord 按 RFC 2047 编码邮件头里的非 ASCII 文本。
//
// SMTP 头部按 RFC 5322 只认 7-bit ASCII。中文主题/发件人名直接以 UTF-8 原样
// 写进 Subject / From，各家 MTA 的处理各不相同：轻则收件箱里显示成一串乱码，
// 重则被当成非法头丢弃（部分网关直接 5xx 拒信）。mime.QEncoding 会把非 ASCII
// 折成 =?UTF-8?q?...?= ，纯 ASCII 则原样返回（不给英文主题平白加壳）。
func encodeHeaderWord(v string) string {
	return mime.QEncoding.Encode("UTF-8", v)
}

// hasHeaderInjection 判断字符串能否安全地放进邮件头：
// 除 CR/LF 外，NUL 同样会被部分 MTA 当作截断符。
func hasHeaderInjection(v string) bool {
	return strings.ContainsAny(v, "\r\n\x00")
}

// Send 发送一封纯文本/HTML 邮件。html 为真时按 text/html 发送。
func Send(cfg Config, to []string, subject, body string, html bool) error {
	if cfg.Host == "" || cfg.Port == 0 {
		return errors.New("mailer: SMTP 主机/端口未配置")
	}
	if len(to) == 0 {
		return errors.New("mailer: 收件人为空")
	}
	// 邮件头注入：subject / to 里的 CR、LF 会被 SMTP 解析成新的头部行，
	// 攻击者据此可以追加 Bcc（把邮件抄送到自己邮箱）、替换 Content-Type，
	// 甚至用空行提前结束头部把任意内容塞进正文。这两个字段常来自用户可控数据
	// （工单标题、注册邮箱），一律拒绝而不是静默剥掉——静默改写会掩盖攻击痕迹。
	if hasHeaderInjection(subject) {
		return errors.New("mailer: 邮件主题含非法换行字符")
	}
	for _, addr := range to {
		if hasHeaderInjection(addr) {
			return errors.New("mailer: 收件人地址含非法换行字符")
		}
	}
	if hasHeaderInjection(cfg.From) || hasHeaderInjection(cfg.FromName) {
		return errors.New("mailer: 发件人含非法换行字符")
	}
	from := cfg.From
	if from == "" {
		from = cfg.Username
	}
	if from == "" {
		return errors.New("mailer: 发件人未配置")
	}

	contentType := "text/plain; charset=UTF-8"
	if html {
		contentType = "text/html; charset=UTF-8"
	}
	fromHeader := from
	if cfg.FromName != "" {
		fromHeader = fmt.Sprintf("%s <%s>", encodeHeaderWord(cfg.FromName), from)
	}
	cte, encodedBody, encErr := encodeBody(cfg.Encoding, body)
	if encErr != nil {
		return encErr
	}
	msg := strings.Join([]string{
		"From: " + fromHeader,
		"To: " + strings.Join(to, ", "),
		"Subject: " + encodeHeaderWord(subject),
		"MIME-Version: 1.0",
		"Content-Type: " + contentType,
		"Content-Transfer-Encoding: " + cte,
		"Date: " + time.Now().Format(time.RFC1123Z),
		"",
		encodedBody,
	}, "\r\n")

	addr := net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port))
	var auth smtp.Auth
	if cfg.Username != "" {
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
	}

	// 两条路径统一自己建连接，为的是能装上超时。
	//
	// 原来明文那条走 smtp.SendMail：它内部是裸 net.Dial + 无 deadline 的会话，
	// 对端不响应就永久阻塞。通知是同步调用的（Dispatch → 插件 Send），
	// 一个卡死的 SMTP 服务器能把调用它的那条链路一起挂住；出账/提醒任务里
	// 逐个租户发通知时，第一个卡住后面全都不发了。
	// SSL 那条虽然有 15s 拨号超时，但连上之后的一问一答同样没有 deadline——
	// 只要对端接了连接不说话，照样是永久阻塞。
	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: dialTimeout}
	if cfg.SSL {
		// 隐式 SSL（465）：先建 TLS 连接再握手
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfigFor(cfg.Host))
		if err != nil {
			return fmt.Errorf("mailer: TLS 连接失败: %w", err)
		}
	} else {
		conn, err = dialer.Dial("tcp", addr)
		if err != nil {
			return fmt.Errorf("mailer: 连接失败: %w", err)
		}
	}
	defer conn.Close()
	// 覆盖整段 SMTP 会话（握手 + STARTTLS + 认证 + 投递）的总超时。
	// 不逐步骤续期：一封邮件从连上到写完正文没有理由超过这个量级。
	if err := conn.SetDeadline(time.Now().Add(sessionTimeout)); err != nil {
		return fmt.Errorf("mailer: 设置超时失败: %w", err)
	}

	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return fmt.Errorf("mailer: SMTP 握手失败: %w", err)
	}
	defer c.Quit()

	// 明文端口（587/25）上先试 STARTTLS：能升级就升级，
	// 与原先 smtp.SendMail 的行为保持一致（它也是"服务端支持就升级"）。
	if !cfg.SSL {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsConfigFor(cfg.Host)); err != nil {
				return fmt.Errorf("mailer: STARTTLS 失败: %w", err)
			}
		}
	}

	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("mailer: 认证失败: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		// 多数邮箱服务商要求信封发件人（MAIL FROM）必须是登录账号本人，
		// 「发件邮箱」填了别的地址就回 553 "Mail from must equal authorized user"。
		// 这种情况下用账号做信封发件人再试一次：收件人看到的 From 头还是配置的那个。
		if cfg.Username == "" || strings.EqualFold(from, cfg.Username) || !isSenderRejected(err) {
			return fmt.Errorf("mailer: 设置发件人失败: %w", err)
		}
		if rerr := c.Reset(); rerr != nil {
			return fmt.Errorf("mailer: 设置发件人失败: %w", err)
		}
		if err2 := c.Mail(cfg.Username); err2 != nil {
			return fmt.Errorf("mailer: 设置发件人失败（发件邮箱 %s 被拒后改用账号也失败）: %w", from, err2)
		}
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return fmt.Errorf("mailer: 设置收件人 %s 失败: %w", rcpt, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mailer: 打开数据通道失败: %w", err)
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return fmt.Errorf("mailer: 写入正文失败: %w", err)
	}
	return w.Close()
}

// isSenderRejected 服务端拒绝信封发件人（553/550 一类的策略拒绝），而不是网络错误。
func isSenderRejected(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.HasPrefix(m, "553") || strings.HasPrefix(m, "550") || strings.HasPrefix(m, "501") ||
		strings.Contains(m, "must equal") || strings.Contains(m, "authorized user") ||
		strings.Contains(m, "sender address rejected") || strings.Contains(m, "mail from")
}

// encodeBody 按配置的传输编码封装正文，返回 Content-Transfer-Encoding 值与正文。
func encodeBody(encoding, body string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "8bit", "utf-8", "utf8":
		return "8bit", body, nil
	case "7bit":
		return "7bit", body, nil
	case "binary":
		return "binary", body, nil
	case "base64":
		enc := base64.StdEncoding.EncodeToString([]byte(body))
		// RFC 2045：每行不超过 76 字符
		var sb strings.Builder
		for len(enc) > 76 {
			sb.WriteString(enc[:76])
			sb.WriteString("\r\n")
			enc = enc[76:]
		}
		sb.WriteString(enc)
		return "base64", sb.String(), nil
	case "quoted-printable", "quoted_printable", "qp":
		var sb strings.Builder
		w := quotedprintable.NewWriter(&sb)
		if _, err := w.Write([]byte(body)); err != nil {
			return "", "", fmt.Errorf("mailer: quoted-printable 编码失败: %w", err)
		}
		if err := w.Close(); err != nil {
			return "", "", fmt.Errorf("mailer: quoted-printable 编码失败: %w", err)
		}
		return "quoted-printable", sb.String(), nil
	}
	return "", "", fmt.Errorf("mailer: 不支持的邮件编码 %q（可选 8bit / 7bit / base64 / quoted-printable / binary）", encoding)
}

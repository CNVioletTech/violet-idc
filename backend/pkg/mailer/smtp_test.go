package mailer

import (
	"bufio"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// 这组用例盯的是三种传输形态各自能不能真的把信投出去：
//
//	465 隐式 TLS —— 连上就是 TLS，服务端不会先发明文 220
//	587 STARTTLS —— 先明文，EHLO 后升级；不升级就等于把口令明文发出去
//	25  明文     —— 服务端不宣告 STARTTLS，客户端不能因此报错
//
// 三条路径在 Send 里是两段不同的代码（tls.DialWithDialer / Dial+StartTLS），
// 历史上出过"改了 SSL 开关解析，587 走进隐式 TLS 分支全部超时"这类问题，
// 而这种问题只有把三种服务端都起一遍才看得见。
//
// 用真的 TCP + 真的 TLS 而不是打桩 net.Conn：要验的恰恰是握手顺序本身。

// ---- 自签证书 ----

func selfSignedCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成密钥失败: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("签发证书失败: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("装载证书失败: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return pair, pool
}

// useTestRoots 把 Send 的 TLS 配置换成信任自签根的版本，用例结束自动还原。
func useTestRoots(t *testing.T, pool *x509.CertPool) {
	t.Helper()
	prev := tlsConfigFor
	tlsConfigFor = func(host string) *tls.Config {
		return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: pool}
	}
	t.Cleanup(func() { tlsConfigFor = prev })
}

// ---- SMTP mock ----

// session 记录服务端这一侧观察到的事实。
type session struct {
	mu        sync.Mutex
	cmds      []string
	data      string
	usedTLS   bool // 收到 DATA 时连接是不是 TLS
	startTLS  bool // 走过 STARTTLS 升级
	completed bool
}

func (s *session) snapshot() session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return session{cmds: append([]string(nil), s.cmds...), data: s.data,
		usedTLS: s.usedTLS, startTLS: s.startTLS, completed: s.completed}
}

func (s *session) sawCmd(prefix string) bool {
	for _, c := range s.cmds {
		if strings.HasPrefix(strings.ToUpper(c), prefix) {
			return true
		}
	}
	return false
}

type mockOpts struct {
	implicitTLS   bool // 465：监听器本身就是 TLS
	offerSTARTTLS bool
	tlsCert       tls.Certificate
	// rejectFrom 非空时，MAIL FROM 用这个地址会被 553 拒掉（模拟"发件人须等于登录账号"）
	rejectFrom string
}

// startMock 起一个只服务一条连接的 SMTP mock，返回监听端口与会话记录。
func startMock(t *testing.T, opt mockOpts) (int, *session) {
	t.Helper()
	var ln net.Listener
	var err error
	if opt.implicitTLS {
		ln, err = tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{opt.tlsCert}})
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	st := &session{}
	if opt.implicitTLS {
		st.usedTLS = true
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("mock SMTP 会话未结束")
		}
	})

	go func() {
		defer close(done)
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		serve(conn, st, opt)
	}()
	return ln.Addr().(*net.TCPAddr).Port, st
}

func serve(conn net.Conn, st *session, opt mockOpts) {
	r := bufio.NewReader(conn)
	w := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }

	w("220 mock ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		st.mu.Lock()
		st.cmds = append(st.cmds, cmd)
		st.mu.Unlock()
		up := strings.ToUpper(cmd)

		switch {
		case strings.HasPrefix(up, "EHLO"):
			st.mu.Lock()
			offer := opt.offerSTARTTLS && !st.startTLS && !opt.implicitTLS
			st.mu.Unlock()
			if offer {
				w("250-mock")
				w("250-STARTTLS")
				w("250 AUTH PLAIN LOGIN")
			} else {
				w("250-mock")
				w("250 AUTH PLAIN LOGIN")
			}
		case strings.HasPrefix(up, "STARTTLS"):
			w("220 Ready to start TLS")
			tconn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{opt.tlsCert}})
			if err := tconn.Handshake(); err != nil {
				return
			}
			conn = tconn
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			r = bufio.NewReader(conn)
			w = func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
			st.mu.Lock()
			st.startTLS, st.usedTLS = true, true
			st.mu.Unlock()
		case strings.HasPrefix(up, "AUTH"):
			w("235 2.7.0 Authentication successful")
		case strings.HasPrefix(up, "MAIL FROM"):
			if opt.rejectFrom != "" && strings.Contains(strings.ToLower(cmd), "<"+strings.ToLower(opt.rejectFrom)+">") {
				w("553 Mail from must equal authorized user")
				continue
			}
			w("250 2.1.0 Ok")
		case strings.HasPrefix(up, "RSET"):
			w("250 2.0.0 Ok")
		case strings.HasPrefix(up, "RCPT TO"):
			w("250 2.1.0 Ok")
		case up == "DATA":
			w("354 End data with <CR><LF>.<CR><LF>")
			var sb strings.Builder
			for {
				dl, derr := r.ReadString('\n')
				if derr != nil {
					return
				}
				if dl == ".\r\n" || dl == ".\n" {
					break
				}
				sb.WriteString(dl)
			}
			st.mu.Lock()
			st.data = sb.String()
			st.completed = true
			st.mu.Unlock()
			w("250 2.0.0 Ok: queued")
		case up == "QUIT":
			w("221 2.0.0 Bye")
			return
		default:
			w("250 2.0.0 Ok")
		}
	}
}

// ---- 用例 ----

func TestSendTransportModes(t *testing.T) {
	cert, pool := selfSignedCert(t)
	useTestRoots(t, pool)

	cases := []struct {
		name         string
		opt          mockOpts
		ssl          bool
		wantTLS      bool
		wantStartTLS bool
	}{
		{
			name:    "465 隐式 TLS",
			opt:     mockOpts{implicitTLS: true, tlsCert: cert},
			ssl:     true,
			wantTLS: true,
		},
		{
			name:         "587 STARTTLS",
			opt:          mockOpts{offerSTARTTLS: true, tlsCert: cert},
			ssl:          false,
			wantTLS:      true,
			wantStartTLS: true,
		},
		{
			name:    "25 明文",
			opt:     mockOpts{tlsCert: cert},
			ssl:     false,
			wantTLS: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port, st := startMock(t, tc.opt)
			err := Send(Config{
				Host:     "127.0.0.1",
				Port:     port,
				Username: "u@example.com",
				Password: "p",
				From:     "u@example.com",
				FromName: "运维通知",
				SSL:      tc.ssl,
			}, []string{"rcpt@example.com"}, "服务器到期提醒", "正文", false)
			if err != nil {
				t.Fatalf("发送失败: %v", err)
			}
			got := st.snapshot()
			if !got.completed {
				t.Fatalf("服务端没有收到完整的 DATA，命令序列=%v", got.cmds)
			}
			if got.usedTLS != tc.wantTLS {
				t.Errorf("TLS 状态 = %v，期望 %v（命令序列=%v）", got.usedTLS, tc.wantTLS, got.cmds)
			}
			if got.startTLS != tc.wantStartTLS {
				t.Errorf("STARTTLS 升级 = %v，期望 %v", got.startTLS, tc.wantStartTLS)
			}
			if !got.sawCmd("AUTH") {
				t.Errorf("没有看到 AUTH，命令序列=%v", got.cmds)
			}
			// 中文主题/发件人名必须是 RFC 2047 编码词，不能是裸 UTF-8
			if strings.Contains(got.data, "服务器到期提醒") {
				t.Errorf("Subject 未做 RFC 2047 编码:\n%s", got.data)
			}
			if !strings.Contains(got.data, "Subject: =?UTF-8?q?") {
				t.Errorf("Subject 缺少 RFC 2047 编码词:\n%s", got.data)
			}
			if !strings.Contains(got.data, "From: =?UTF-8?q?") {
				t.Errorf("From 显示名缺少 RFC 2047 编码词:\n%s", got.data)
			}
			if !strings.Contains(got.data, "<u@example.com>") {
				t.Errorf("From 地址部分被编码坏了:\n%s", got.data)
			}
			if !strings.Contains(got.data, "\r\n\r\n正文") {
				t.Errorf("正文缺失:\n%s", got.data)
			}
		})
	}
}

// 纯 ASCII 主题不该被平白套上 =?UTF-8?q?...?= 外壳。
func TestEncodeHeaderWordASCII(t *testing.T) {
	if got := encodeHeaderWord("Invoice #1024 is ready"); got != "Invoice #1024 is ready" {
		t.Errorf("ASCII 主题被改写成 %q", got)
	}
}

// 头注入必须在编码之前挡住：编码会把 CRLF 藏进编码词里，
// 校验放在编码之后就等于校验失效。
func TestSendRejectsHeaderInjection(t *testing.T) {
	err := Send(Config{Host: "127.0.0.1", Port: 2525, Username: "u@example.com"},
		[]string{"rcpt@example.com"}, "标题\r\nBcc: evil@example.com", "正文", false)
	if err == nil || !strings.Contains(err.Error(), "换行") {
		t.Fatalf("含 CRLF 的主题应被拒绝，实际 err=%v", err)
	}
}

// 发件邮箱与账号不一致被 553 拒：改用账号做信封发件人再发，信头 From 保持配置值。
func TestSendFallsBackToUsernameSender(t *testing.T) {
	port, st := startMock(t, mockOpts{rejectFrom: "noreply@example.com"})
	err := Send(Config{Host: "127.0.0.1", Port: port, Username: "user@example.com", Password: "pw",
		From: "noreply@example.com", FromName: "站点"}, []string{"to@example.com"}, "hi", "body", false)
	if err != nil {
		t.Fatalf("应改用账号重试成功: %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.completed {
		t.Fatalf("没投递完成: %v", st.cmds)
	}
	var sawFallback bool
	for _, c := range st.cmds {
		if strings.EqualFold(c, "MAIL FROM:<user@example.com>") {
			sawFallback = true
		}
	}
	if !sawFallback {
		t.Errorf("没有用账号重试 MAIL FROM: %v", st.cmds)
	}
	if !strings.Contains(st.data, "<noreply@example.com>") {
		t.Errorf("信头 From 应保持配置的发件邮箱: %q", st.data)
	}
}

// 正文传输编码
func TestEncodeBody(t *testing.T) {
	body := "你好，世界！=测试 line\r\nsecond"
	cte, out, err := encodeBody("base64", body)
	if err != nil || cte != "base64" {
		t.Fatalf("base64: %v %s", err, cte)
	}
	if got, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(out, "\r\n", "")); string(got) != body {
		t.Errorf("base64 解回不一致: %q", got)
	}
	cte, out, err = encodeBody("quoted-printable", body)
	if err != nil || cte != "quoted-printable" || !strings.Contains(out, "=3D") {
		t.Errorf("qp: %v %s %q", err, cte, out)
	}
	if cte, out, _ := encodeBody("", body); cte != "8bit" || out != body {
		t.Errorf("默认应 8bit 原样: %s", cte)
	}
	if _, _, err := encodeBody("rot13", body); err == nil {
		t.Error("未知编码应报错")
	}
	// 发出去的报文要带 Content-Transfer-Encoding 头
	port, st := startMock(t, mockOpts{})
	if err := Send(Config{Host: "127.0.0.1", Port: port, Username: "u@x", Password: "p", Encoding: "base64"},
		[]string{"to@x"}, "s", "中文正文", false); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !strings.Contains(st.data, "Content-Transfer-Encoding: base64") || strings.Contains(st.data, "中文正文") {
		t.Errorf("报文应为 base64 封装: %q", st.data)
	}
}

package license

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// errTransport 模拟网络不通（服务器根本没回话）。
type errTransport struct{}

func (errTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp: connection refused")
}

// 回连失败要分得清「授权服务器明确拒绝」和「连不上」（联调问题 #5：插件市场刷新时说错了）。
// 拒绝 → *RejectedError（文字还是服务器原话，原来透出 err.Error() 的地方不变）；连不上 → 不是；没激活 → ErrNotActivated。
func TestCheckinErrorKinds(t *testing.T) {
	k := newOSSKit(t)

	m := k.manager(t, "cloud.example.com", "")
	if err := m.Refresh(context.Background()); !errors.Is(err, ErrNotActivated) || IsRejected(err) {
		t.Fatalf("没激活：%v", err)
	}

	tok := k.token(t, licensecore.Payload{Jti: "r1", Edition: "community", Domain: "cloud.example.com",
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix()})
	m.httpClient = &http.Client{Transport: &fakeServer{resp: `{"ok":true,"token":"` + tok + `"}`}}
	if err := m.Activate(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}

	m.httpClient = &http.Client{Transport: &fakeServer{resp: `{"ok":false,"revoked":true,"message":"授权已被吊销"}`}}
	err := m.Refresh(context.Background())
	var rej *RejectedError
	if !errors.As(err, &rej) || !rej.Revoked || err.Error() != "授权已被吊销" {
		t.Fatalf("吊销应是 RejectedError{Revoked}，文字是服务器原话：%#v", err)
	}
	if m.Status().State != StateUnavailable {
		t.Fatalf("吊销后授权不可用：%+v", m.Status())
	}

	m.httpClient = &http.Client{Transport: &fakeServer{resp: `{"ok":false,"message":"域名与授权不符"}`}}
	err = m.Refresh(context.Background())
	if !errors.As(err, &rej) || rej.Revoked || err.Error() != "域名与授权不符" {
		t.Fatalf("别的拒绝也是 RejectedError（不带 Revoked）：%#v", err)
	}

	m.httpClient = &http.Client{Transport: errTransport{}}
	if err := m.Refresh(context.Background()); err == nil || IsRejected(err) || errors.Is(err, ErrNotActivated) {
		t.Fatalf("连不上不是「被拒」：%#v", err)
	} else if !IsUnreachable(err) || IsNotReady(err) || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("网络不通是 UnreachableError，Error() 还是原始错误（写日志用）：%#v", err)
	}
	m.httpClient = &http.Client{Transport: &fakeServer{resp: `<html>502</html>`}}
	if err := m.Refresh(context.Background()); err == nil || IsRejected(err) {
		t.Fatalf("对端返回的不是 JSON（网关报错之类）也不算「被拒」：%#v", err)
	} else if !IsUnreachable(err) {
		t.Fatalf("对端返回的不是 JSON 也算连不上（UnreachableError）：%#v", err)
	}
	m.httpClient = &http.Client{Transport: &fakeServer{resp: `{"ok":true,"token":"not-a-token"}`}}
	if err := m.Refresh(context.Background()); !IsUnreachable(err) || IsRejected(err) {
		t.Fatalf("下发的证书验签不过也算连不上（本地证书照用）：%#v", err)
	}
}

// 2.6.3.1 120-1：本站这边还验证不了（没激活、没配本站域名、没配授权服务器地址）和「连不上」「被拒」分得开，
// 错误文字说清该改哪儿，可以直接给管理员看。
func TestCheckinNotReady(t *testing.T) {
	k := newOSSKit(t)
	ctx := context.Background()

	if err := k.manager(t, "cloud.example.com", "").Refresh(ctx); !IsNotReady(err) || IsUnreachable(err) || IsRejected(err) {
		t.Fatalf("没激活：%#v", err)
	}
	err := k.manager(t, "", "").Activate(ctx, "r1")
	if !errors.Is(err, ErrNeedDomain) || !IsNotReady(err) || IsUnreachable(err) || !strings.Contains(err.Error(), "APP_LICENSE_DOMAIN") {
		t.Fatalf("没配本站域名：%#v", err)
	}
	m, err := New(Options{Product: "smart", PublicKey: k.pub, Domain: "cloud.example.com", StatePath: t.TempDir() + "/license.json"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Activate(ctx, "r1"); !errors.Is(err, ErrNoServerURL) || !IsNotReady(err) || IsUnreachable(err) {
		t.Fatalf("没配授权服务器地址：%#v", err)
	}
}

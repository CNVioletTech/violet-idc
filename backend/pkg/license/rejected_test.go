package license

import (
	"context"
	"errors"
	"net/http"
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
	}
	m.httpClient = &http.Client{Transport: &fakeServer{resp: `<html>502</html>`}}
	if err := m.Refresh(context.Background()); err == nil || IsRejected(err) {
		t.Fatalf("对端返回的不是 JSON（网关报错之类）也不算「被拒」：%#v", err)
	}
}

package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 假 OSS 服务端：按同一套规则独立算一遍签名并比对。
// 不是照抄实现里的函数——那样等于自己验自己，签名写错也测不出来。
func fakeOSS(t *testing.T, bucket, ak, sk string, store map[string][]byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		resource := "/" + bucket + "/" + key
		toSign := strings.Join([]string{
			r.Method, "", r.Header.Get("Content-Type"), r.Header.Get("Date"), resource,
		}, "\n")
		mac := hmac.New(sha1.New, []byte(sk))
		mac.Write([]byte(toSign))
		want := "OSS " + ak + ":" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
		if got := r.Header.Get("Authorization"); got != want {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, "<Error><Code>SignatureDoesNotMatch</Code></Error>")
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			store[key] = b
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(store, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
}

// newTestOSS 把 client 指向测试服务器：实现里用的是
// https://<bucket>.<endpoint>/<key>，测试环境没有这个域名，
// 所以改写 Transport 把请求转到 httptest 的地址上。
func newTestOSS(t *testing.T, srv *httptest.Server, bucket, ak, sk string) *OSSStorage {
	t.Helper()
	o, err := NewOSS("oss-test.example.com", bucket, ak, sk, "https://cdn.example.com")
	if err != nil {
		t.Fatalf("NewOSS: %v", err)
	}
	base := strings.TrimPrefix(srv.URL, "http://")
	o.client.Transport = rewriteTransport{host: base}
	return o
}

type rewriteTransport struct{ host string }

func (rt rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Scheme = "http"
	r.URL.Host = rt.host
	return http.DefaultTransport.RoundTrip(r)
}

func TestOSSUploadDelete(t *testing.T) {
	const bucket, ak, sk = "smart-test", "AK123", "SK456"
	store := map[string][]byte{}
	srv := fakeOSS(t, bucket, ak, sk, store)
	defer srv.Close()
	o := newTestOSS(t, srv, bucket, ak, sk)

	body := "hello object storage"
	info, err := o.Upload(context.Background(), "uploads/2026/a.txt",
		strings.NewReader(body), int64(len(body)), "text/plain")
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	if string(store["uploads/2026/a.txt"]) != body {
		t.Fatalf("服务端收到的内容不对: %q", store["uploads/2026/a.txt"])
	}
	if info.URL != "https://cdn.example.com/uploads/2026/a.txt" {
		t.Fatalf("URL 不对: %s", info.URL)
	}

	if err := o.Delete(context.Background(), "uploads/2026/a.txt"); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if _, ok := store["uploads/2026/a.txt"]; ok {
		t.Fatal("删除后对象仍在")
	}
}

// 含中文/空格的文件名：签名用未转义路径、请求用转义路径，
// 两者搞混时服务端只回一个 SignatureDoesNotMatch，很难查。
func TestOSSUploadNonASCIIKey(t *testing.T) {
	const bucket, ak, sk = "smart-test", "AK123", "SK456"
	store := map[string][]byte{}
	srv := fakeOSS(t, bucket, ak, sk, store)
	defer srv.Close()
	o := newTestOSS(t, srv, bucket, ak, sk)

	key := "uploads/发票 2026.pdf"
	if _, err := o.Upload(context.Background(), key, strings.NewReader("x"), 1, "application/pdf"); err != nil {
		t.Fatalf("含中文与空格的键上传失败: %v", err)
	}
	if _, ok := store[key]; !ok {
		t.Fatalf("服务端未收到对象，实际收到: %v", keysOf(store))
	}
}

// 密钥不对时必须报错，且错误信息要带上服务端返回的原因。
func TestOSSUploadRejectsBadSecret(t *testing.T) {
	const bucket, ak = "smart-test", "AK123"
	store := map[string][]byte{}
	srv := fakeOSS(t, bucket, ak, "correct-secret", store)
	defer srv.Close()
	o := newTestOSS(t, srv, bucket, ak, "wrong-secret")

	_, err := o.Upload(context.Background(), "a.txt", strings.NewReader("x"), 1, "text/plain")
	if err == nil {
		t.Fatal("密钥错误却上传成功")
	}
	if !strings.Contains(err.Error(), "SignatureDoesNotMatch") {
		t.Fatalf("错误信息没带上服务端原因，排查不了: %v", err)
	}
}

func TestNewOSSValidatesConfig(t *testing.T) {
	if _, err := NewOSS("", "b", "ak", "sk", ""); err == nil {
		t.Fatal("缺 endpoint 竟然通过")
	}
	if _, err := NewOSS("e", "b", "ak", "", ""); err == nil {
		t.Fatal("缺 secret 竟然通过")
	}
	// endpoint 带 scheme 是常见写法，要能自动剥掉
	o, err := NewOSS("https://oss-cn-hangzhou.aliyuncs.com/", "b", "ak", "sk", "")
	if err != nil {
		t.Fatalf("带 scheme 的 endpoint 被拒: %v", err)
	}
	if o.endpoint != "oss-cn-hangzhou.aliyuncs.com" {
		t.Fatalf("endpoint 未规整: %q", o.endpoint)
	}
	if o.baseURL != "https://b.oss-cn-hangzhou.aliyuncs.com" {
		t.Fatalf("baseURL 推导不对: %q", o.baseURL)
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

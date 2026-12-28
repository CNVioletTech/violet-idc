package backup

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/storage"

	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

// publicBucket 公开读的桶（官网配图就放在这样的桶里）：不带签名也能读，单独设成私有的对象除外。
type publicBucket struct {
	mu      sync.Mutex
	objs    map[string][]byte
	private map[string]bool
}

func (b *publicBucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/")
	signed := strings.HasPrefix(r.Header.Get("Authorization"), "OSS ")
	body, ok := b.objs[key]
	switch {
	case r.Method == http.MethodPut && signed:
		b.objs[key], _ = io.ReadAll(r.Body)
		b.private[key] = r.Header.Get("x-oss-object-acl") == "private"
	case r.Method == http.MethodGet && !ok:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && (signed || !b.private[key]):
		_, _ = w.Write(body)
	default:
		w.WriteHeader(http.StatusForbidden)
	}
}

func (b *publicBucket) keys() (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.objs {
		out = append(out, k)
	}
	return out
}

// newBucketEnv 数据目录、pg_dump、对象存储都是假的，不连外网、不连库。
func newBucketEnv(t *testing.T) *publicBucket {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pg_dump"), []byte("#!/bin/sh\necho 'CREATE TABLE demo();'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	b := &publicBucket{objs: map[string][]byte{}, private: map[string]bool{}}
	srv := httptest.NewServer(b)
	tr := http.DefaultTransport.(*http.Transport)
	oldDial, oldProxy, oldCfg, oldStore := tr.DialTLSContext, tr.Proxy, globals.Cfg, globals.StorageClient
	tr.Proxy = nil
	tr.DialTLSContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	t.Cleanup(func() {
		srv.Close()
		tr.DialTLSContext, tr.Proxy, globals.Cfg, globals.StorageClient = oldDial, oldProxy, oldCfg, oldStore
	})
	cfg := &config.Config{DataDir: t.TempDir()}
	cfg.Database.URL = "postgres://u@127.0.0.1:1/demo"
	cfg.Project.Version = "2.6.3.3"
	cfg.Storage.Driver = "oss"
	client, err := storage.NewOSS("oss-test.example.com", "shop", "ak", "sk", "https://img.example.com")
	if err != nil {
		t.Fatal(err)
	}
	globals.Cfg, globals.StorageClient = cfg, client
	return b
}

func anonymousGet(t *testing.T, key string) int {
	t.Helper()
	resp, err := http.Get("https://img.example.com/" + key)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

type listed struct {
	Name      string `json:"name"`
	OSSURL    string `json:"oss_url"`
	OSSPublic bool   `json:"oss_public"`
}

func newBackupAPI(t *testing.T) (get func(path string) *ut.ResponseRecorder, list func() map[string]listed) {
	t.Helper()
	e := route.NewEngine(hconfig.NewOptions(nil))
	e.GET("/api/v1/admin/backups", ListHandler)
	e.GET("/api/v1/admin/backups/:name", DownloadHandler)
	get = func(path string) *ut.ResponseRecorder { return ut.PerformRequest(e, "GET", path, nil) }
	list = func() map[string]listed {
		var out struct {
			Data struct {
				List []listed `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(get("/api/v1/admin/backups").Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		m := map[string]listed{}
		for _, it := range out.Data.List {
			m[it.Name] = it
		}
		return m
	}
	return get, list
}

// 传到对象存储的整库备份只有后台能下（#124 base-01）：桶是公开读的，也不能匿名下载。
func TestBackupOSS_OnlyThroughBackend(t *testing.T) {
	b := newBucketEnv(t)
	get, list := newBackupAPI(t)

	it, err := Create(context.Background(), Options{Reason: "manual", UploadOSS: true})
	if err != nil {
		t.Fatal(err)
	}
	keys := b.keys()
	if len(keys) != 1 {
		t.Fatalf("应该传了一份：%v", keys)
	}
	if !regexp.MustCompile(`^backups/db-\d{8}-\d{6}-2\.6\.3\.3-manual-[0-9a-f]{32}\.sql\.gz$`).MatchString(keys[0]) {
		t.Errorf("对象存储里的路径要带随机段：%v", keys)
	}
	if got := anonymousGet(t, keys[0]); got != http.StatusForbidden {
		t.Errorf("匿名打开备份 HTTP %d，应该被拒", got)
	}
	if got := anonymousGet(t, "backups/"+it.Name); got != http.StatusNotFound {
		t.Errorf("按时间和版本号猜网址 HTTP %d，应该没有这个文件", got)
	}

	got := list()[it.Name]
	want := "/api/v1/admin/backups/" + it.Name + "?from=oss"
	if got.OSSURL != want || it.OSSURL != want || got.OSSPublic {
		t.Errorf("列表里的地址应指向后台：%+v / %s", got, it.OSSURL)
	}
	local, err := os.ReadFile(filepath.Join(Dir(), it.Name))
	if err != nil {
		t.Fatal(err)
	}
	r := get(got.OSSURL)
	if r.Code != 200 || r.Body.String() != string(local) || !strings.Contains(r.Header().Get("Content-Disposition"), it.Name) {
		t.Errorf("从对象存储下载：HTTP %d，%d 字节（本机 %d），%q", r.Code, r.Body.Len(), len(local), r.Header().Get("Content-Disposition"))
	}

	// 同一秒里也不会撞：再传一份，路径不一样
	time.Sleep(1100 * time.Millisecond)
	if _, err := Create(context.Background(), Options{Reason: "pre-upgrade", UploadOSS: true}); err != nil {
		t.Fatal(err)
	}
	if keys := b.keys(); len(keys) != 2 || keys[0][len(keys[0])-39:] == keys[1][len(keys[1])-39:] {
		t.Errorf("每份的随机段都要不同：%v", keys)
	}
}

// 以前传的：列表里标出来，后台照样能下；没传过的、对象存储上已经删掉的，都不给内容。
func TestBackupOSS_OldAndMissing(t *testing.T) {
	b := newBucketEnv(t)
	get, list := newBackupAPI(t)
	if err := os.MkdirAll(Dir(), 0o750); err != nil {
		t.Fatal(err)
	}
	put := func(name, record string) {
		if err := os.WriteFile(filepath.Join(Dir(), name), []byte("本机 "+name), 0o640); err != nil {
			t.Fatal(err)
		}
		if record != "" {
			if err := os.WriteFile(filepath.Join(Dir(), name+".oss"), []byte(record), 0o640); err != nil {
				t.Fatal(err)
			}
		}
	}
	const (
		old   = "db-20260901-030000-2.6.3.2-manual.sql.gz"
		plain = "db-20260902-030000-2.6.3.2-manual.sql.gz"
		gone  = "db-20260903-030000-2.6.3.2-manual.sql.gz"
	)
	put(old, "https://img.example.com/backups/"+old)
	put(plain, "")
	put(gone, "https://img.example.com/backups/"+gone)
	b.objs["backups/"+old] = []byte("对象存储 " + old)

	items := list()
	if o := items[old]; !o.OSSPublic || o.OSSURL != "/api/v1/admin/backups/"+old+"?from=oss" {
		t.Errorf("以前传的要标出来：%+v", o)
	}
	if p := items[plain]; p.OSSPublic || p.OSSURL != "" {
		t.Errorf("没传过的不该有地址：%+v", p)
	}
	base := "/api/v1/admin/backups/"
	if r := get(base + old + "?from=oss"); r.Code != 200 || r.Body.String() != "对象存储 "+old {
		t.Errorf("以前传的后台应能下载：%d %s", r.Code, r.Body.String())
	}
	if r := get(base + plain); r.Code != 200 || r.Body.String() != "本机 "+plain {
		t.Errorf("对照：下载本机那份 %d %s", r.Code, r.Body.String())
	}
	if r := get(base + plain + "?from=oss"); r.Code != 404 {
		t.Errorf("没传过的 HTTP %d，应为 404", r.Code)
	}
	if r := get(base + gone + "?from=oss"); !strings.Contains(r.Body.String(), "从对象存储读备份失败") {
		t.Errorf("对象存储上已经没有了，要说清楚：%d %s", r.Code, r.Body.String())
	}
	globals.StorageClient = nil
	if r := get(base + old + "?from=oss"); !strings.Contains(r.Body.String(), "没有配置对象存储") {
		t.Errorf("连不上对象存储要说清楚：%d %s", r.Code, r.Body.String())
	}
}

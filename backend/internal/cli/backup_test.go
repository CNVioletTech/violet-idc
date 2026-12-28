package cli

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"Printf/backend_template/biz/handler/backup"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

// smart backup --oss（#124 base-02）：配置齐了就能传上去；传不上去也要照常清理旧备份、再以失败退出；
// 「没配置」和「配置了但用不了」要说得出是哪一种。假的 pg_dump、本机假对象存储，不连外网。
func TestBackup_OSS(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pg_dump"), []byte("#!/bin/sh\necho '-- dump'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	var status, puts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		puts.Add(1)
		w.WriteHeader(int(status.Load()))
	}))
	t.Cleanup(srv.Close)
	tr := http.DefaultTransport.(*http.Transport)
	oldDial, oldProxy := tr.DialTLSContext, tr.Proxy
	tr.Proxy = nil
	tr.DialTLSContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	oldRes := globals.Resources{Cfg: globals.Cfg, StorageClient: globals.StorageClient}
	t.Cleanup(func() {
		tr.DialTLSContext, tr.Proxy = oldDial, oldProxy
		globals.Cfg, globals.StorageClient = oldRes.Cfg, oldRes.StorageClient
	})

	for _, tc := range []struct {
		name           string
		driver, secret string
		oss            bool
		status         int
		exit, puts     int
		stderr         string
	}{
		{name: "对照：不上传", driver: "oss", secret: "sk", exit: 0},
		{name: "上传成功", driver: "oss", secret: "sk", oss: true, status: 200, exit: 0, puts: 1},
		{name: "对象存储拒绝", driver: "oss", secret: "sk", oss: true, status: 403, exit: 1, puts: 1, stderr: "上传对象存储失败"},
		{name: "没有配置对象存储", driver: "local", oss: true, exit: 1, stderr: "没有配置对象存储"},
		{name: "配置了但不完整", driver: "oss", oss: true, exit: 1, stderr: "配置不完整"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range map[string]string{"DRIVER": tc.driver, "OSS_ENDPOINT": "oss-test.example.com", "OSS_BUCKET": "b", "OSS_ACCESS_KEY_ID": "ak", "OSS_ACCESS_KEY_SECRET": tc.secret} {
				t.Setenv("APP_STORAGE_"+k, v)
			}
			data := t.TempDir()
			t.Setenv("APP_DATA_DIR", data)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			globals.Cfg, globals.StorageClient = cfg, nil
			dir := backup.Dir()
			if err := os.MkdirAll(dir, 0o750); err != nil {
				t.Fatal(err)
			}
			for _, d := range []string{"20260101", "20260102", "20260103"} {
				if err := os.WriteFile(filepath.Join(dir, "db-"+d+"-030000-2.6.3.2-manual.sql.gz"), []byte("x"), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			status.Store(int32(tc.status))
			puts.Store(0)
			oldErr := os.Stderr
			r, w, _ := os.Pipe()
			os.Stderr = w
			exit := Backup(2, tc.oss)
			_ = w.Close()
			os.Stderr = oldErr
			out, _ := io.ReadAll(r)

			if exit != tc.exit || int(puts.Load()) != tc.puts {
				t.Errorf("退出码 %d、上传 %d 次，应该 %d / %d；提示：%s", exit, puts.Load(), tc.exit, tc.puts, out)
			}
			if tc.stderr != "" && !strings.Contains(string(out), tc.stderr) {
				t.Errorf("提示里应该说「%s」，实际：%s", tc.stderr, out)
			}
			left, _ := filepath.Glob(filepath.Join(dir, "*.sql.gz"))
			if len(left) != 2 {
				t.Errorf("要求只留 2 份，剩 %d 份", len(left))
			}
			if _, err := os.Stat(filepath.Join(dir, "db-20260103-030000-2.6.3.2-manual.sql.gz")); err != nil {
				t.Error("清理要留最新的")
			}
		})
	}
}

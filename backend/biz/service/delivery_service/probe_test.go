package delivery_service

import (
	"errors"
	"testing"
)

func TestUpstreamErrText(t *testing.T) {
	cases := map[string]string{
		`mofang login failed: http 401 {"error":"用户名或密码错误","user":"admin"}`: "mofang login failed: http 401（认证失败：检查账号、密码或密钥）",
		`proxmox GET version: http 401 {"data":null}`:                       "proxmox GET version: http 401（认证失败：检查账号、密码或密钥）",
		`proxmox GET nodes: http 500 <html>stack…</html>`:                   "proxmox GET nodes: http 500",
		`httpdriver /health: 上游返回 http 404（服务能连上，但没有实现 GET /health，或地址填错了）`: `httpdriver /health: 上游返回 http 404（服务能连上，但没有实现 GET /health，或地址填错了）`,
		`dial tcp 10.0.0.1:8006: connect: connection refused`:               `dial tcp 10.0.0.1:8006: connect: connection refused`,
	}
	for in, want := range cases {
		if got := upstreamErrText(errors.New(in)); got != want {
			t.Errorf("upstreamErrText(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestGuessFamily(t *testing.T) {
	cases := []struct{ name, group, cat, osType string }{
		{"Windows Server 2022", "", "Windows", "windows"},
		{"win2019-tpl", "", "Windows", "windows"},
		{"Debian 12 x64", "Debian", "Debian", "linux"},
		{"rocky-9-tpl", "", "Rocky Linux", "linux"},
		{"AlmaLinux 9", "", "AlmaLinux", "linux"},
		{"自定义镜像", "宝塔面板", "宝塔面板", "linux"},
		{"something", "", "Linux", "linux"},
	}
	for _, c := range cases {
		cat, _, osType := guessFamily(c.name, c.group)
		if cat != c.cat || osType != c.osType {
			t.Errorf("guessFamily(%q,%q) = %s/%s，想要 %s/%s", c.name, c.group, cat, osType, c.cat, c.osType)
		}
	}
	if u, p := defaultLogin("windows"); u != "administrator" || p != 3389 {
		t.Errorf("Windows 默认账号端口不对: %s %d", u, p)
	}
	if u, p := defaultLogin("linux"); u != "root" || p != 22 {
		t.Errorf("Linux 默认账号端口不对: %s %d", u, p)
	}
}

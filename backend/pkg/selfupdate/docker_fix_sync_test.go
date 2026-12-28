package selfupdate

// 在线更新在 Docker 部署里的落地靠容器入口脚本（deploy/docker/docker-entrypoint.sh）选「镜像 / 卷」里的程序。
// 2.4.0.1 及以前的入口脚本只认三段版本号，四段版本一重启就被覆盖回旧版；给这些老站点的修复脚本
// deploy/docker/fix-entrypoint.sh 内嵌了一份新入口脚本，安装手册又整段收录了修复脚本。
// 三份内容各改各的就会悄悄分叉（手册里给客户的是旧脚本，或修复脚本装进去的是旧入口），这里钉住。

import (
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("读 %s：%v", rel, err)
	}
	return string(b)
}

// codeLines 去掉注释行与空行（修复脚本里内嵌的是去掉注释的入口脚本）
func codeLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		out = append(out, strings.TrimRight(l, " \t"))
	}
	return out
}

// between 取 start 行之后、end 行之前的内容（都按整行匹配）
func between(t *testing.T, s, start, end, what string) string {
	t.Helper()
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != start {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if lines[j] == end {
				return strings.Join(lines[i+1:j], "\n") + "\n"
			}
		}
		t.Fatalf("%s：%q 之后没有结束行 %q", what, start, end)
	}
	t.Fatalf("%s：找不到起始行 %q", what, start)
	return ""
}

func TestDockerFixEmbedsCurrentEntrypoint(t *testing.T) {
	entry := repoFile(t, "deploy/docker/docker-entrypoint.sh")
	fix := repoFile(t, "deploy/docker/fix-entrypoint.sh")
	embedded := between(t, fix, `cat > "$WORK/docker-entrypoint.sh" <<'SMART_ENTRYPOINT'`, "SMART_ENTRYPOINT", "fix-entrypoint.sh 内嵌的入口脚本")

	want, got := codeLines(entry), codeLines(embedded)
	if strings.Join(want, "\n") != strings.Join(got, "\n") {
		for i := 0; i < len(want) || i < len(got); i++ {
			var w, g string
			if i < len(want) {
				w = want[i]
			}
			if i < len(got) {
				g = got[i]
			}
			if w != g {
				t.Fatalf("fix-entrypoint.sh 内嵌的入口脚本和 docker-entrypoint.sh 不一致（去掉注释后第 %d 行）：\n  入口脚本：%q\n  内嵌副本：%q\n"+
					"改了入口脚本就把去掉注释的新内容同步进修复脚本", i+1, w, g)
			}
		}
	}
	// 修复脚本靠这个标志判断入口脚本是不是新版（见 fix-entrypoint.sh 的 new_ep）
	if !strings.Contains(entry, `(\.[0-9]+)?`) {
		t.Fatal(`docker-entrypoint.sh 里没有四段版本号的正则 (\.[0-9]+)?：fix-entrypoint.sh 的 new_ep 会把新入口脚本当成旧的`)
	}
}

func TestInstallManualEmbedsFixScript(t *testing.T) {
	fix := repoFile(t, "deploy/docker/fix-entrypoint.sh")
	doc := repoFile(t, "docs/install/index.html")
	const open = `<pre data-lang="bash" data-sync="deploy/docker/fix-entrypoint.sh">`
	i := strings.Index(doc, open)
	if i < 0 {
		t.Fatalf("安装手册里找不到 %s（「升级与回滚 › Docker 部署」那段脚本全文）", open)
	}
	rest := doc[i+len(open):]
	j := strings.Index(rest, "</pre>")
	if j < 0 {
		t.Fatal("安装手册里那段脚本没有 </pre>")
	}
	block := html.UnescapeString(rest[:j])
	got := between(t, block, "cat > fix-entrypoint.sh <<'SMART_FIX_EOF'", "SMART_FIX_EOF", "安装手册里的脚本全文")
	if got != fix {
		t.Fatal("安装手册（docs/install/index.html，data-sync 那段）收录的脚本和 deploy/docker/fix-entrypoint.sh 不一致：改了脚本要把全文同步进手册（HTML 转义 & < >）")
	}
}

// rel-05 / rel-06 / rel-18：底包版本写死到在维护小版本，源码 Docker 部署对得上现在的目录结构。
func TestDockerfilesAndSourceDeployUpToDate(t *testing.T) {
	files := map[string]string{
		"deploy/docker/Dockerfile.runtime":            repoFile(t, "deploy/docker/Dockerfile.runtime"),
		"deploy/docker/Dockerfile.backend":            repoFile(t, "deploy/docker/Dockerfile.backend"),
		"deploy/docker/Dockerfile.web":                repoFile(t, "deploy/docker/Dockerfile.web"),
		"deploy/docker/docker-compose.prod.yml":       repoFile(t, "deploy/docker/docker-compose.prod.yml"),
		"docs/examples/external-plugin-go/Dockerfile": repoFile(t, "docs/examples/external-plugin-go/Dockerfile"),
	}
	eol := []string{"alpine:3.20", "nginx:1.27", "golang:1.25", "node:20-", "certbot/certbot:latest"}
	for path, body := range files {
		for _, bad := range eol {
			if strings.Contains(body, bad) {
				t.Errorf("%s 里还有停更或未锁版本的底包 %q", path, bad)
			}
		}
	}
	backendDF := files["deploy/docker/Dockerfile.backend"]
	if strings.Contains(backendDF, "web/homepage") {
		t.Error("Dockerfile.backend 不应再复制已经删除的 web/homepage")
	}
	for _, want := range []string{"pnpm run build:ele", "/src/apps/web-ele/dist", "golang:1.27.5-alpine3.24", "alpine:3.24.4", "node:24.24.0-alpine3.24"} {
		if !strings.Contains(backendDF, want) {
			t.Errorf("Dockerfile.backend 缺少 %q", want)
		}
	}
	if !strings.Contains(files["deploy/docker/Dockerfile.web"], "FROM nginx:1.30.9-alpine3.24") {
		t.Error("Dockerfile.web 应该写死 nginx:1.30.9-alpine3.24")
	}
	if !strings.Contains(files["deploy/docker/docker-compose.prod.yml"], "image: certbot/certbot:v5.12.1") {
		t.Error("docker-compose.prod.yml 应该写死 certbot/certbot:v5.12.1")
	}

	// deploy/remote-deploy.sh 不进开源仓库，存在时才检
	remotePath := filepath.Join("..", "..", "deploy", "remote-deploy.sh")
	raw, err := os.ReadFile(remotePath)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatalf("读 deploy/remote-deploy.sh: %v", err)
	}
	remote := string(raw)
	if strings.Contains(remote, "code_eleadmim") {
		t.Error("deploy/remote-deploy.sh 不应再默认指向停用的 code_eleadmim")
	}
	if !strings.Contains(remote, "code_console") {
		t.Error("deploy/remote-deploy.sh 应该默认使用 code_console")
	}
	if !strings.Contains(remote, `(\.[0-9]+)?`) {
		t.Error("deploy/remote-deploy.sh 的 resolve_version 应该识别四段版本号")
	}
	iBuild := strings.Index(remote, "docker-compose.prod.yml --env-file .env build")
	iMark := strings.Index(remote, "touch data/bin/.use-image")
	if iBuild < 0 || iMark < 0 || iMark < iBuild {
		t.Fatalf("deploy/remote-deploy.sh 必须先 build 成功再放 .use-image（build=%d mark=%d）", iBuild, iMark)
	}
}

package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"Printf/backend_template/pkg/httpx"
)

// MaxPackageSize 升级包大小上限。
//
// 不设上限的话，一个坏掉的 URL（比如返回了无限流）能把磁盘写满，
// 那比升级失败严重得多——磁盘满了整个系统都会挂。
const MaxPackageSize = 512 << 20 // 512 MB

// Progress 下载进度，供后台轮询显示。
type Progress struct {
	Total      int64  `json:"total"`
	Downloaded int64  `json:"downloaded"`
	Stage      string `json:"stage"` // downloading | verifying | done | failed
	Message    string `json:"message"`
}

// Downloader 升级包下载器。
type Downloader struct {
	// LocalDev 同 Checker.LocalDev：没内置发布公钥时是否降级为只告警。
	// 默认 false（严格）。
	LocalDev bool
	client   *http.Client
	progress atomic.Pointer[Progress]
}

func NewDownloader() *Downloader {
	return &Downloader{
		// 升级包可能有几百 MB，不能用短超时。
		// 但也不能完全不设——挂住的连接会一直占着。
		// 不跟随重定向：下载地址来自授权/更新服务器的响应，
		// 跟着 302 就等于让对端把请求（含后续的鉴权头）导到任意主机，
		// 而升级包落地后是要被执行的——目标必须是我们自己校验过的那个。
		client: &http.Client{Timeout: 30 * time.Minute, CheckRedirect: httpx.NoRedirect},
	}
}

// Progress 当前进度快照。
func (d *Downloader) Progress() Progress {
	if p := d.progress.Load(); p != nil {
		return *p
	}
	return Progress{}
}

func (d *Downloader) setProgress(p Progress) { d.progress.Store(&p) }

// Download 下载升级包并校验哈希，返回临时文件路径。
//
// 校验**必须**做：不校验的话，下载被中间人调包、或者 CDN 给了个
// 半截文件，都会在替换之后才发现——那时候旧程序已经没了。
func (d *Downloader) Download(ctx context.Context, info *Info, destDir string) (string, error) {
	if info.SHA256 == "" {
		return "", fmt.Errorf("升级包未提供校验哈希，拒绝下载")
	}
	// 版本号会被拼进落盘文件名，必须先确认它是个安全的标识符（见 check.go）。
	// Check() 已经查过一次，这里再查一遍：Download 也可能被别的路径直接调到。
	if !ValidVersion(info.Version) {
		return "", fmt.Errorf("升级包版本号非法: %q", info.Version)
	}
	// 下载地址同样必须是 https：元数据即使是从 https 拿到的，
	// 只要包本身走明文，中间人照样能替换。
	if !isHTTPS(info.URL) {
		return "", fmt.Errorf("升级包下载地址必须是 https://")
	}
	// 验签前置一次：没内置公钥（非 local）或签名一眼就不对时，
	// 不必先把几百 MB 拉下来再拒绝。真正生效的那次校验在哈希通过之后。
	if err := verifyRelease(info, d.LocalDev); err != nil {
		d.setProgress(Progress{Stage: "failed", Message: err.Error()})
		return "", err
	}
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return "", err
	}

	d.setProgress(Progress{Stage: "downloading"})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return "", err
	}
	resp, err := d.client.Do(req)
	if err != nil {
		d.setProgress(Progress{Stage: "failed", Message: err.Error()})
		return "", fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("下载失败: HTTP %d", resp.StatusCode)
		d.setProgress(Progress{Stage: "failed", Message: msg})
		return "", fmt.Errorf("%s", msg)
	}

	tmp, err := os.CreateTemp(destDir, "update-*.partial")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	// 出错时清掉半截文件。留着的话下次看目录会以为包已经下好了。
	success := false
	defer func() {
		tmp.Close()
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	total := resp.ContentLength
	h := sha256.New()
	// 边下边算哈希：下完再读一遍文件要多一次完整 IO，
	// 几百 MB 的包上这个差别是实打实的。
	written, err := copyWithProgress(io.MultiWriter(tmp, h), resp.Body, total, d)
	if err != nil {
		d.setProgress(Progress{Stage: "failed", Message: err.Error()})
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}

	d.setProgress(Progress{Total: total, Downloaded: written, Stage: "verifying"})
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, info.SHA256) {
		msg := fmt.Sprintf("升级包校验失败：期望 %s，实际 %s", info.SHA256, got)
		d.setProgress(Progress{Stage: "failed", Message: msg})
		return "", fmt.Errorf("%s", msg)
	}

	// 发布方验签。**必须在这里再做一次**：上面的 sha256 只证明"下到的字节
	// 和元数据里写的哈希一致"，而元数据整段（url + sha256）都来自更新服务器 ——
	// 服务器说什么哈希，包就是什么哈希，自证自明。签名才是唯一能回答
	// "这个包是不是发布方发的"的东西。
	//
	// 顺序是先算哈希再验签：签名覆盖的是 (version, sha256)，只有确认了
	// 落盘字节的哈希确实等于 info.SHA256，这条签名才把包体真正锁住。
	//
	// 失败即拒绝，临时文件由上面的 defer（success 仍为 false）删掉 ——
	// 一个签名不对的包留在磁盘上，下次有人手工 Apply 就装上了。
	if err := verifyRelease(info, d.LocalDev); err != nil {
		d.setProgress(Progress{Stage: "failed", Message: err.Error()})
		return "", err
	}

	final := filepath.Join(destDir, fmt.Sprintf("update-%s.pkg", info.Version))
	if err := os.Rename(tmpName, final); err != nil {
		return "", err
	}
	success = true
	d.setProgress(Progress{Total: total, Downloaded: written, Stage: "done"})
	return final, nil
}

func copyWithProgress(dst io.Writer, src io.Reader, total int64, d *Downloader) (int64, error) {
	buf := make([]byte, 256<<10)
	var written int64
	lastReport := time.Now()
	for {
		n, err := src.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > MaxPackageSize {
				return written, fmt.Errorf("升级包超过 %d MB 上限，已中止",
					MaxPackageSize>>20)
			}
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return written, werr
			}
			// 限流上报：每次读都写一次 atomic 指针，几百 MB 下来是几千次
			// 无谓的分配。进度条 200ms 一跳足够了。
			if time.Since(lastReport) > 200*time.Millisecond {
				d.setProgress(Progress{Total: total, Downloaded: written, Stage: "downloading"})
				lastReport = time.Now()
			}
		}
		if err == io.EOF {
			return written, nil
		}
		if err != nil {
			return written, err
		}
	}
}

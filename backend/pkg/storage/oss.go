package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"
)

// OSSStorage 对象存储（S3/OSS 兼容签名 V1）。
//
// 手写签名而不是引 SDK：需要的只有 PUT / DELETE 两个动作，
// 而阿里云 OSS、腾讯 COS、MinIO 都兼容这套 Authorization 头，
// 一个 SDK 换来的是几十个间接依赖。项目里 wechatpay、开放 API 也都是手写签名。
//
// 为什么要有它：本地磁盘存储在多副本部署下，A 副本收到的上传 B 副本看不见——
// 用户刚传完的图片刷新一下就 404，而且没有任何报错。
type OSSStorage struct {
	bucket    string
	endpoint  string // 形如 oss-cn-hangzhou.aliyuncs.com（不带 scheme）
	accessKey string
	secretKey string
	baseURL   string
	client    *http.Client
}

// defaultTimeout 一次请求（含收发内容）的默认时限：卡住的连接不能一直占着请求协程。
// 调用方的 ctx 自己带了截止时间的按调用方的来——数据库备份这种大文件，2 分钟传不完。
var defaultTimeout = 2 * time.Minute

// NewOSS 创建对象存储实例。
func NewOSS(endpoint, bucket, accessKeyID, accessKeySecret, baseURL string) (*OSSStorage, error) {
	if endpoint == "" || bucket == "" || accessKeyID == "" || accessKeySecret == "" {
		return nil, errors.New("OSS 配置不完整，请检查 endpoint/bucket/accessKeyID/accessKeySecret")
	}
	// endpoint 允许带 scheme（配置里写 https://... 很常见），统一剥掉
	ep := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://"), "/")
	if baseURL == "" {
		baseURL = "https://" + bucket + "." + ep
	}
	return &OSSStorage{
		bucket:    bucket,
		endpoint:  ep,
		accessKey: accessKeyID,
		secretKey: accessKeySecret,
		baseURL:   strings.TrimSuffix(baseURL, "/"),
		// 时限在 do() 里按请求给（见 defaultTimeout），这里不设总时限。
		// 不跟随重定向：请求带着 OSS 签名头（Authorization），跟随 302 会把它
		// 连同对象内容一起送到重定向目标；endpoint 是后台可填的自由文本。
		client: &http.Client{CheckRedirect: httpx.NoRedirect},
	}, nil
}

// objectURL 拼出对象的请求地址。key 里的每一段单独转义，
// 保留路径分隔符（用 url.PathEscape 会把 / 也转掉）。
func (o *OSSStorage) objectURL(key string) string {
	parts := strings.Split(strings.TrimPrefix(key, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "https://" + o.bucket + "." + o.endpoint + "/" + strings.Join(parts, "/")
}

// sign 生成 Authorization 头。
//
// 签名串格式（OSS/S3 V1）：
//
//	VERB\nContent-MD5\nContent-Type\nDate\nCanonicalizedOSSHeadersCanonicalizedResource
//
// CanonicalizedOSSHeaders 是 x-oss- 开头的头，每个一行「小写名:值\n」，没有就是空的；
// 我们只用到 x-oss-object-acl 这一个（见 UploadPrivate）。
//
// CanonicalizedResource 必须是**未转义**的 /bucket/key —— 用转义后的路径
// 会导致含中文或空格的文件名签名失败，且服务端只回一个 SignatureDoesNotMatch，
// 看不出是这里的问题。
func (o *OSSStorage) sign(method, contentType, date, key, acl string) string {
	resource := "/" + o.bucket + "/" + strings.TrimPrefix(key, "/")
	if acl != "" {
		resource = aclHeader + ":" + acl + "\n" + resource
	}
	toSign := strings.Join([]string{method, "", contentType, date, resource}, "\n")
	mac := hmac.New(sha1.New, []byte(o.secretKey))
	mac.Write([]byte(toSign))
	return "OSS " + o.accessKey + ":" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// aclHeader 单个对象的读写权限，优先于桶的权限。
const aclHeader = "x-oss-object-acl"

func (o *OSSStorage) do(ctx context.Context, method, key, contentType string,
	body io.Reader, size int64, acl string) (*http.Response, error) {
	cancel := context.CancelFunc(func() {})
	if _, ok := ctx.Deadline(); !ok {
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
	}
	req, err := http.NewRequestWithContext(ctx, method, o.objectURL(key), body)
	if err != nil {
		cancel()
		return nil, err
	}
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	req.Header.Set("Authorization", o.sign(method, contentType, date, key, acl))
	if acl != "" {
		req.Header.Set(aclHeader, acl)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
		// 非图片一律标记为下载附件。对象存储的域名往往挂在自有主域下（CNAME），
		// 浏览器直接打开一个 text/html 或 svg 的对象就是同站脚本执行。
		// Content-Disposition 不参与 OSS V1 签名（只有 x-oss-* 会被规范化进签名串），
		// 加这个头不会影响鉴权。
		if method == http.MethodPut && !strings.HasPrefix(contentType, "image/") {
			req.Header.Set("Content-Disposition", "attachment")
		}
	}
	if size > 0 {
		req.ContentLength = size
	}
	resp, err := o.client.Do(req)
	if err != nil {
		cancel()
		return nil, httpx.StripURLError(err) // 私有对象的键不进日志和页面提示
	}
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// cancelOnClose 读完内容再放掉 ctx：读内容的过程也要受时限管。
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelOnClose) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// Upload 上传对象，权限跟着桶走。
func (o *OSSStorage) Upload(ctx context.Context, key string, reader io.Reader,
	size int64, contentType string) (*FileInfo, error) {
	return o.upload(ctx, key, reader, size, contentType, "")
}

// UploadPrivate 上传对象并设成私有：桶是公开读的，匿名也打不开这一个。
// 权限和内容在同一个请求里给，没有「先公开、再改私有」的空档；对象存储不收就整个失败。
func (o *OSSStorage) UploadPrivate(ctx context.Context, key string, reader io.Reader,
	size int64, contentType string) (*FileInfo, error) {
	return o.upload(ctx, key, reader, size, contentType, "private")
}

func (o *OSSStorage) upload(ctx context.Context, key string, reader io.Reader,
	size int64, contentType, acl string) (*FileInfo, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	resp, err := o.do(ctx, http.MethodPut, key, contentType, reader, size, acl)
	if err != nil {
		return nil, fmt.Errorf("OSS 上传失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 带上响应体：OSS 的错误原因（AccessDenied / NoSuchBucket / 签名不符）
		// 只在 XML body 里，光有状态码排查不出来
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("OSS 上传失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return &FileInfo{
		Key:      key,
		Size:     size,
		MimeType: contentType,
		URL:      o.GetURL(key),
	}, nil
}

// Delete 删除对象。对象不存在时 OSS 返回 204，视为成功——
// 删除应当幂等，重试或并发删除不该报错。
func (o *OSSStorage) Delete(ctx context.Context, key string) error {
	resp, err := o.do(ctx, http.MethodDelete, key, "", nil, 0, "")
	if err != nil {
		return fmt.Errorf("OSS 删除失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("OSS 删除失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// GetURL 返回对象的公开访问地址。
func (o *OSSStorage) GetURL(key string) string {
	return o.baseURL + "/" + strings.TrimPrefix(key, "/")
}

// Open 读回一个对象（带签名的 GET，桶不必公开读）。调用方负责 Close。
func (o *OSSStorage) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	resp, err := o.do(ctx, http.MethodGet, key, "", nil, 0, "")
	if err != nil {
		return nil, fmt.Errorf("OSS 读取失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("OSS 读取失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return resp.Body, nil
}

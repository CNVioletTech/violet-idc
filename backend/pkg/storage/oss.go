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
		// 上传大文件可能较慢，但也不能没有上限：卡住的连接会一直占着请求协程
		// 不跟随重定向：请求带着 OSS 签名头（Authorization），跟随 302 会把它
		// 连同对象内容一起送到重定向目标；endpoint 是后台可填的自由文本。
		client: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: httpx.NoRedirect},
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
//	VERB\nContent-MD5\nContent-Type\nDate\nCanonicalizedResource
//
// CanonicalizedResource 必须是**未转义**的 /bucket/key —— 用转义后的路径
// 会导致含中文或空格的文件名签名失败，且服务端只回一个 SignatureDoesNotMatch，
// 看不出是这里的问题。
func (o *OSSStorage) sign(method, contentType, date, key string) string {
	resource := "/" + o.bucket + "/" + strings.TrimPrefix(key, "/")
	toSign := strings.Join([]string{method, "", contentType, date, resource}, "\n")
	mac := hmac.New(sha1.New, []byte(o.secretKey))
	mac.Write([]byte(toSign))
	return "OSS " + o.accessKey + ":" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (o *OSSStorage) do(ctx context.Context, method, key, contentType string,
	body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, o.objectURL(key), body)
	if err != nil {
		return nil, err
	}
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	req.Header.Set("Authorization", o.sign(method, contentType, date, key))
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
	return o.client.Do(req)
}

// Upload 上传对象。
func (o *OSSStorage) Upload(ctx context.Context, key string, reader io.Reader,
	size int64, contentType string) (*FileInfo, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	resp, err := o.do(ctx, http.MethodPut, key, contentType, reader, size)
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
	resp, err := o.do(ctx, http.MethodDelete, key, "", nil, 0)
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
	resp, err := o.do(ctx, http.MethodGet, key, "", nil, 0)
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

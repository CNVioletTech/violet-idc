package license

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/licensecore"
)

// ErrNotActivated 还没激活（本地没有证书，回连时也没给授权码）：没什么可回连的，不是「连不上」，也不是被拒。
var ErrNotActivated = errors.New("尚未激活，请先填写授权码")

// ErrNoServerURL 没配授权服务器地址：本站这边没配好，不是「连不上」。
var ErrNoServerURL = errors.New("未配置授权服务器地址")

// ErrNeedDomain 没配本站域名（APP_LICENSE_DOMAIN）：回连一律要带域名，本站这边没配好。
var ErrNeedDomain = errors.New(MsgNeedDomain)

// IsNotReady 回连之前就知道验证不了：还没激活、没配授权服务器地址或本站域名。
// 错误文字（Error()）说清了该做什么，可以直接给管理员看（2.6.3.1 120-1）。
func IsNotReady(err error) bool {
	return errors.Is(err, ErrNotActivated) || errors.Is(err, ErrNoServerURL) || errors.Is(err, ErrNeedDomain)
}

// UnreachableError 这次没连上授权服务器、或者连上了但回话不能用：网络不通、对端 5xx 或返回的不是 JSON、
// 下发的证书验签不过。本地证书照用（宽限期），既不是被拒，也不是本站没配好（2.6.3.1 120-1）。
// Error() 是原始错误（带对端地址、底层网络错误），只适合写日志，不要原样给页面看。
type UnreachableError struct{ Err error }

func (e *UnreachableError) Error() string { return e.Err.Error() }
func (e *UnreachableError) Unwrap() error { return e.Err }

// IsUnreachable 见 UnreachableError。
func IsUnreachable(err error) bool {
	var u *UnreachableError
	return errors.As(err, &u)
}

// RejectedError 授权服务器连上了、明确拒绝了这份授权（吊销、到期、域名 / 机器不符、授权码无效……）。
//
// 和「连不上」（网络不通、对端 5xx、返回的不是 JSON、证书验签不过）是两回事：
// 前者是授权本身出了问题，要告诉管理员去处理授权；后者只是这次没刷新上，本地证书照用（宽限期）。
// 调用方用 IsRejected 区分，别拿错误文字去猜。Error() 是服务器给的原话，原来直接透出 err.Error() 的地方不受影响。
type RejectedError struct {
	Message string
	// Revoked 服务器说吊销或到期（立即不可用，不享受宽限）
	Revoked bool
}

func (e *RejectedError) Error() string { return e.Message }

// IsRejected err 是不是「授权服务器明确拒绝」。
func IsRejected(err error) bool {
	var r *RejectedError
	return errors.As(err, &r)
}

// Manager 授权管理器。整个进程一个实例。
type Manager struct {
	mu sync.RWMutex

	product   string
	pubKey    ed25519.PublicKey
	serverURL string
	domain    string // 本站域名，用于绑定校验
	machineID string
	version   string
	statePath string // 证书与回连时间的持久化位置

	token   string
	payload *licensecore.Payload
	// service 最近一次回连时服务端附带的售后服务信息，只用来显示（见 service.go）
	service     *Service
	lastCheckin int64
	lastError   string
	revoked     bool
	// revokedJTIs 已被服务商吊销过的证书 jti，单独落盘（见 revokedPath）。
	//
	// 与 revoked 标志的区别：revoked 记在 license.json 里，而 license.json
	// 是"当前证书"的状态文件——把它删掉（或用离线导入覆盖掉）就能把 revoked
	// 抹成 false，被停用的客户重启一次就恢复正常。黑名单是按 jti 记的独立文件，
	// 删掉状态文件不影响它，重新导入同一张证书也一样被拦。
	revokedJTIs map[string]struct{}

	httpClient *http.Client
	stop       chan struct{}
	stopOnce   sync.Once
}

// Options 构造参数。
type Options struct {
	Product   string
	PublicKey string // base64(32 字节原始公钥)，编译期内置
	ServerURL string
	Domain    string
	Version   string
	StatePath string
}

// persisted 落盘内容。
type persisted struct {
	Token       string `json:"token"`
	LastCheckin int64  `json:"last_checkin"`
	LastError   string `json:"last_error"`
	// Revoked 服务器明确答复过「已吊销 / 已到期」。
	//
	// 必须单独记而不是把证书一删了事：留着证书，管理员才看得出是哪份授权被停了、为什么停。
	Revoked bool `json:"revoked"`
	// Service 最近一次回连拿到的售后服务信息（只用来显示）。
	Service *Service `json:"service,omitempty"`
}

// New 构造管理器并从磁盘恢复上次的状态。
func New(o Options) (*Manager, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(o.PublicKey))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("授权公钥无效（应为 base64 的 32 字节）")
	}
	if o.StatePath == "" {
		o.StatePath = "storage/license.json"
	}
	m := &Manager{
		product: o.Product, pubKey: ed25519.PublicKey(raw),
		serverURL: strings.TrimRight(o.ServerURL, "/"),
		domain:    licensecore.NormalizeHost(o.Domain),
		machineID: MachineID(), version: o.Version, statePath: o.StatePath,
		// 超时必须给：回连是在后台协程里跑的，卡住不会有人发现，
		// 但连接会一直占着，久了就是句柄泄漏。
		// 不跟随重定向：回连请求带着机器码与授权码，
		// 302 到别处等于把这两样交给重定向目标。
		// 单次 8 秒、失败换连接重试（httpx.DoRetry）。激活/续签走的是客户网络到
		// 我们的 CDN，那后面十几个节点里挑中半死的一个就会干等到超时 ——
		// 而首次激活失败时客户第一反应是"激活码不对"，排查方向从一开始就是错的。
		httpClient: &http.Client{
			Timeout:       8 * time.Second,
			CheckRedirect: httpx.NoRedirect,
			Transport:     httpx.NoKeepAliveTransport(),
		},
		stop: make(chan struct{}),
	}
	m.load()
	m.loadRevoked()
	return m, nil
}

// revokedPath 吊销黑名单的落盘位置：与状态文件同目录（storage 下）。
func (m *Manager) revokedPath() string {
	return filepath.Join(filepath.Dir(m.statePath), "license-revoked.json")
}

// loadRevoked 读取黑名单。读不到当作空——全新部署本来就没有。
func (m *Manager) loadRevoked() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revokedJTIs = map[string]struct{}{}
	b, err := os.ReadFile(m.revokedPath())
	if err != nil {
		return
	}
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		return
	}
	for _, jti := range list {
		if jti != "" {
			m.revokedJTIs[jti] = struct{}{}
		}
	}
}

// isJTIRevoked 查黑名单。
func (m *Manager) isJTIRevoked(jti string) bool {
	if jti == "" {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.revokedJTIs[jti]
	return ok
}

// rememberRevokedJTI 把一个 jti 记进黑名单并落盘。调用方不得持有 m.mu。
func (m *Manager) rememberRevokedJTI(jti string) {
	if jti == "" {
		return
	}
	m.mu.Lock()
	if m.revokedJTIs == nil {
		m.revokedJTIs = map[string]struct{}{}
	}
	if _, exists := m.revokedJTIs[jti]; exists {
		m.mu.Unlock()
		return
	}
	m.revokedJTIs[jti] = struct{}{}
	m.mu.Unlock()
	m.saveRevoked()
}

// forgetRevokedJTI 把证书从吊销黑名单里拿掉。
//
// 只在**在线回连成功**后调用：服务商恢复授权（误吊销、欠费补缴）后签发的
// 证书 jti 与原来相同（jti 就是授权 ID），不清掉的话 Status 永远命中黑名单，
// 客户端会一直显示"已吊销"。服务器亲口说有效，比本地黑名单可信。
// 离线导入不走这里——那正是黑名单要防的路径。
func (m *Manager) forgetRevokedJTI(jti string) {
	m.mu.Lock()
	if _, exists := m.revokedJTIs[jti]; !exists {
		m.mu.Unlock()
		return
	}
	delete(m.revokedJTIs, jti)
	m.mu.Unlock()
	m.saveRevoked()
}

// saveRevoked 把黑名单落盘（空名单也写，否则删不掉旧记录）。
func (m *Manager) saveRevoked() {
	m.mu.RLock()
	list := make([]string, 0, len(m.revokedJTIs))
	for k := range m.revokedJTIs {
		list = append(list, k)
	}
	path := m.revokedPath()
	m.mu.RUnlock()

	sort.Strings(list) // 稳定顺序，避免每次写盘都产生无意义的差异
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// load 从磁盘恢复。读不到或验不过都不是错误——
// 全新部署本来就没有证书，那是 StateUnlicensed，不是故障。
func (m *Manager) load() {
	b, err := os.ReadFile(m.statePath)
	if err != nil {
		return
	}
	var p persisted
	if err := json.Unmarshal(b, &p); err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastCheckin, m.lastError, m.revoked = p.LastCheckin, p.LastError, p.Revoked
	m.service = p.Service
	if p.Token == "" {
		return
	}
	// 注意：这里只验签名，**不校验过期**。过期的证书仍然要能读出
	// "这是谁的、什么时候到期"给管理员看；到底怎么处理交给状态机。
	pl, err := licensecore.Parse(p.Token, m.pubKey)
	if err != nil {
		m.lastError = "本地证书校验失败: " + err.Error()
		return
	}
	m.token, m.payload = p.Token, pl
}

// save 持久化。
func (m *Manager) save() error {
	m.mu.RLock()
	p := persisted{Token: m.token, LastCheckin: m.lastCheckin,
		LastError: m.lastError, Revoked: m.revoked, Service: m.service}
	path := m.statePath
	m.mu.RUnlock()

	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	// 先写临时文件再改名：直接覆盖时如果进程在写一半时挂掉，
	// 留下的是半个文件——下次启动读不出证书，等于凭空失去授权。
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Status 当前授权状态。
//
// 2.6.3.0 起授权只管在线更新和收费插件：这里推导出的任何状态都不会让别的功能受限。
// 证书里的 edition（社区授权 / 标准版站点授权…）只是标签，哪一类授权都一样收、一样用。
func (m *Manager) Status() Status {
	m.mu.RLock()
	pl, last, lastErr, revoked, svc := m.payload, m.lastCheckin, m.lastError, m.revoked, m.service
	m.mu.RUnlock()

	st := evaluate(pl, last, time.Now(), lastErr)
	st.BuildEdition = edition.Name()
	// 售后服务只跟着一份验过签的证书给（第四批 4）：本地证书验签失败、从没激活时，
	// license.json 里留着的 service 是旧证书那次回连存的，拿它说「在线更新可用 / 购买插件可以」是假话。
	// 授权不可用（吊销、域名不符、证书过期——证书本身验过签）照旧给最后一次记录，界面写明是最后一次的。
	if pl != nil {
		st.Service = svc
	}
	// 服务器明确停用优先于其它一切判断：这不是故障，是服务端的决定，
	// 不该享受宽限期。
	if revoked {
		return off(st, orDefault(lastErr, "授权已被停用")+msgOffTail+"如有疑问请联系服务商。")
	}
	if pl == nil {
		return st
	}
	// 证书本身在吊销黑名单里：即便 license.json 被删掉、revoked 标志丢了，
	// 这张证书也不该再生效。
	if m.isJTIRevoked(pl.Jti) {
		return off(st, "该授权证书已被服务商吊销"+msgOffTail+"如有疑问请联系服务商。")
	}
	// 证书签名有效，但绑定的域名/机器码跟本机对不上：
	// 说明证书被复制到了别的机器上，不认。
	if err := pl.Check(licensecore.CheckContext{
		Product: m.product, Domain: m.domain, MachineID: m.machineID,
		Now: time.Now(),
	}); err != nil {
		switch {
		case errors.Is(err, licensecore.ErrDomain):
			return off(st, "授权绑定的域名（"+pl.Domain+"）与本站域名不符"+msgOffTail+
				"换了域名请到官网用户中心换绑，或把 APP_LICENSE_DOMAIN 改回授权绑定的域名。")
		case errors.Is(err, licensecore.ErrMachine):
			return off(st, "授权绑定的机器与当前服务器不符"+msgOffTail+"如已更换服务器请联系服务商解绑。")
		case errors.Is(err, licensecore.ErrProduct):
			return off(st, "授权证书不属于本产品"+msgOffTail)
		case errors.Is(err, licensecore.ErrExpired):
			// 过期已由 evaluate 处理，这里不覆盖它的文案
		default:
			return off(st, "授权校验失败（"+err.Error()+"）"+msgOffTail)
		}
	}
	return st
}

// off 把状态改成「授权不可用」。宽限期的数字只在宽限中有意义，一并清掉。
func off(st Status, msg string) Status {
	st.State, st.Message = StateUnavailable, msg
	st.GraceUntil, st.DaysLeft = 0, 0
	return st
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// UpdateLicenseID 更新检查带的授权码（X-License-Id）。证书过期、被吊销也照样带上：
// 更新检查用的是授权码本身，由服务端告诉我们为什么不给（license_revoked 之类），不需要证书有效。
func (m *Manager) UpdateLicenseID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.payload == nil {
		return ""
	}
	return m.payload.Jti
}

// Domain 本站域名（规范化后），更新检查与激活上报的就是它。
func (m *Manager) Domain() string { return m.domain }

// MachineIDValue 本机机器码。签发授权时要报给服务商。
func (m *Manager) MachineIDValue() string { return m.machineID }

// Activate 用授权码激活（或换绑）。管理员在后台填授权码时调用。
func (m *Manager) Activate(ctx context.Context, licenseID string) error {
	return m.checkin(ctx, strings.TrimSpace(strings.ToLower(licenseID)))
}

// ImportToken 离线导入证书。客户服务器完全不能出网时，
// 由服务商在授权后台生成一串证书，管理员粘贴进来。
func (m *Manager) ImportToken(token string) error {
	token = strings.TrimSpace(token)
	pl, err := licensecore.Parse(token, m.pubKey)
	if err != nil {
		return fmt.Errorf("证书无效: %w", err)
	}
	if err := pl.Check(licensecore.CheckContext{
		Product: m.product, Domain: m.domain, MachineID: m.machineID, Now: time.Now(),
	}); err != nil {
		return err
	}
	// 导入不能把 revoked 洗掉。
	//
	// 原先无条件 `m.revoked = false`：客户被停用之后，把手上那张（签名依然有效的）
	// 证书原样再导入一次，停用就解除了——离线导入变成了吊销的万能解药。
	// 只有当导入的确实是**另一张**证书（jti 不同，即服务商重新签发过）时，
	// 才有理由认为停用已经解除。
	if m.isJTIRevoked(pl.Jti) {
		return fmt.Errorf("该证书（%s）已被服务商吊销，无法导入。请向服务商索取新的授权证书", pl.Jti)
	}

	m.mu.Lock()
	sameAsRevoked := m.revoked && m.payload != nil && m.payload.Jti == pl.Jti
	m.token, m.payload, m.lastError = token, pl, ""
	if !sameAsRevoked {
		m.revoked = false
	}
	// 离线导入不算一次"成功回连"：把 lastCheckin 置零，
	// 让状态机走"从未联网"分支，不给它开宽限期倒计时。
	m.lastCheckin = 0
	// 服务信息是上一次回连、上一张证书的，换了证书就不作数了
	m.service = nil
	m.mu.Unlock()
	return m.save()
}

// Token 当前证书原文（后台展示/导出用）。
func (m *Manager) Token() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.token
}

type checkinResp struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	Revoked   bool   `json:"revoked"`
	Expired   bool   `json:"expired"`
	// Service 售后服务信息（2.6.3.0 起授权服务器新加的并列字段，只用来显示）
	Service json.RawMessage `json:"service"`
	// ClaimURL 领取免费授权码的页面（服务端给了就记下，成功、被拒都可能带）
	ClaimURL string `json:"claim_url"`
}

// checkin 向授权服务器回连一次。licenseID 为空时用当前证书里的。
func (m *Manager) checkin(ctx context.Context, licenseID string) error {
	m.mu.RLock()
	if licenseID == "" && m.payload != nil {
		licenseID = m.payload.Jti
	}
	url := m.serverURL
	m.mu.RUnlock()

	if licenseID == "" {
		return ErrNotActivated
	}
	if url == "" {
		return ErrNoServerURL
	}
	// 回连一律要带域名（社区授权绑域名、不锁机器，不报域名服务端直接拒绝）：这里先说清楚该改哪儿
	if m.domain == "" {
		m.noteError(MsgNeedDomain)
		return ErrNeedDomain
	}

	body, _ := json.Marshal(map[string]string{
		"license_id": licenseID, "product": m.product,
		"domain": m.domain, "machine_id": m.machineID, "version": m.version,
		// 2.6.3.0 起统一报 oss：哪一类授权（社区码 / 服务附带的站点授权 / 老商业授权）都能激活
		"edition": edition.Name(),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		url+"/v1/license/activate", bytes.NewReader(body))
	if err != nil {
		// 地址本身拼不成请求（格式不对）：也是连不上，原始错误只进日志
		return &UnreachableError{Err: err}
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpx.DoRetry(m.httpClient, req, 3)
	if err != nil {
		// 网络不通。**不动本地证书**——这正是宽限期要覆盖的情况。
		m.noteError("无法连接授权服务器: " + err.Error())
		return &UnreachableError{Err: err}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var r checkinResp
	if err := json.Unmarshal(raw, &r); err != nil {
		m.noteError(fmt.Sprintf("授权服务器返回异常（HTTP %d）", resp.StatusCode))
		return &UnreachableError{Err: fmt.Errorf("授权服务器返回异常: HTTP %d", resp.StatusCode)}
	}
	RememberClaimURL(r.ClaimURL)
	if !r.OK {
		// 明确的拒绝（吊销/到期/绑定不符）与"连不上"是两回事：
		// 前者应当立刻生效，不该享受宽限期。
		if r.Revoked || r.Expired {
			// **保留证书**：留着才能让管理员看出是谁的授权被停了；
			// 状态变成「授权不可用」，收费插件立刻停用，不享受宽限。
			m.mu.Lock()
			m.revoked = true
			m.lastError = r.Message
			var revokedJTI string
			if m.payload != nil {
				revokedJTI = m.payload.Jti
			}
			m.mu.Unlock()
			// 记进独立的黑名单文件：只写 license.json 的话，删掉它就能把
			// revoked 抹掉（重启即恢复），吊销等于可以被客户自己撤销。
			m.rememberRevokedJTI(revokedJTI)
			_ = m.save()
			return &RejectedError{Message: r.Message, Revoked: true}
		}
		m.noteError(r.Message)
		return &RejectedError{Message: r.Message}
	}

	pl, err := licensecore.Parse(r.Token, m.pubKey)
	if err != nil {
		// 服务器给了个验不过的证书。可能是公钥换了、也可能中间被人调包。
		// 无论哪种都不能接受，保留旧证书继续用宽限期。
		m.noteError("服务器下发的证书验签失败: " + err.Error())
		return &UnreachableError{Err: fmt.Errorf("服务器下发的证书验签失败: %w", err)}
	}
	m.mu.Lock()
	m.token, m.payload = r.Token, pl
	// 服务信息跟着这次回连走：老授权服务器不给就清空，不留着上一次的旧值误导人
	m.service = ParseService(r.Service)
	m.lastCheckin, m.lastError, m.revoked = time.Now().Unix(), "", false
	m.mu.Unlock()
	// 服务商在线确认有效：之前被吊销过的话，把黑名单里的记录清掉，
	// 否则恢复授权后仍会因为 jti 相同而一直判成已吊销。
	m.forgetRevokedJTI(pl.Jti)
	return m.save()
}

func (m *Manager) noteError(msg string) {
	m.mu.Lock()
	m.lastError = msg
	m.mu.Unlock()
	_ = m.save()
}

// Refresh 立即回连一次（管理员在后台点「立即验证」）。
func (m *Manager) Refresh(ctx context.Context) error { return m.checkin(ctx, "") }

// Start 启动后台续签循环。
func (m *Manager) Start() {
	go func() {
		// 启动后等一会儿再首次回连：这时数据库/缓存可能还在初始化，
		// 而且大量实例同时重启（比如批量升级）会在同一秒打过来。
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-m.stop:
				return
			case <-timer.C:
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := m.checkin(ctx, "")
			cancel()

			next := CheckinInterval
			if err != nil {
				// 失败后加密重试频率，但不要太密——连不上通常是
				// 网络或对端故障，几分钟一次的重试解决不了问题，
				// 只会把日志刷满。1 小时一次，14 天的宽限期够试 336 回。
				next = time.Hour
			}
			timer.Reset(next)
		}
	}()
}

// Stop 停止后台循环。
func (m *Manager) Stop() { m.stopOnce.Do(func() { close(m.stop) }) }

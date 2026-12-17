package provisioner

// 老财务上游的快照 / 备份 / 救援（2.6.1 #110 B1 / B2）。
//
// 都走客户端接口 `POST provision/custom/{hid}`（模块自定义方法，func 区分），探测结果如下
// （一个老财务 3.x 对接站点，用 API 令牌只读核实过列表和 remoteInfo）：
//
//	func = listSnapBackup                         → data = 快照 + 备份列表（浏览器里 data 是 JSON 字符串，
//	                                                  API 令牌下是数组；项里有 id / type=snap|backup / disk_name /
//	                                                  remarks / status(0 创建中)…，这台 0 条没实测到项，解析要宽松）
//	func = createSnap / createBackup {id, name}   id = 磁盘 id（上游建快照弹窗的下拉），name = 名称 / 备注
//	func = restoreSnap / deleteSnap / restoreBackup / deleteBackup {id}
//	                                               ← 这四个的参数名探测里没有，**推断**：上游页面按列表项的 id
//	                                                  做按钮，传 id = 列表项 id（单测里写明）
//	func = exitRescue                              退出救援
//	func = remoteInfo                              → data.rescue（1 = 在救援系统里）
//
// 进救援走 `provision/default func=rescue_system {system, temp_pass, force}`（同电源那组接口）。
//
// 磁盘 id：host/header 里探测到的 host_data 没有磁盘字段，磁盘列表只在 `GET provision/custom/content?id=&key=snapshot`
// 返回的 HTML 片段里（建快照弹窗的 select[name=id]，「19105 = kvm12469-system」）。先在 host/header 的 data 里
// 宽松找一遍（万一别的上游版本给了），找不到再解析 HTML，系统盘优先；都拿不到时创建报「上游没给磁盘信息」，
// 列表 / 恢复 / 删除照常。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"

	"github.com/bytedance/sonic"
	"golang.org/x/net/html"
)

var (
	_ plugin.SnapshotOperator   = (*mofangFinancePlugin)(nil)
	_ plugin.BackupOperator     = (*mofangFinancePlugin)(nil)
	_ plugin.BackupNoteCreator  = (*mofangFinancePlugin)(nil)
	_ plugin.SnapshotCreateGate = (*mofangFinancePlugin)(nil)
	_ plugin.RescueOperator     = (*mofangFinancePlugin)(nil)
	_ plugin.FeatureGate        = (*mofangFinancePlugin)(nil)
)

// financeSnapshotsEnabled 老财务快照 / 备份的开关。**2.6.1 关着**（12-12 定）：
//
// 12-12 用对接账号的 API 令牌在一个对接站点的真机上试过：
// host/header、host/dedicatedserver 的 data 里没有磁盘信息（data.dcimcloud 只有 nat_acl / nat_web），快照页内容接口
// provision/custom/content?key=snapshot 在 API 令牌下 GET 500、POST 404；不传磁盘 id 调 createSnap 回
// {"status":400,"msg":"参数错误"}，什么都没建。也就是说这条线路建不了快照 / 备份，列表永远是空的。
//
// 关着时：插件经 plugin.FeatureGate 报 snapshot / backup 关，平台按没实现算（/capabilities 为 false、前端不显示
// 「快照与备份」页签、接口回「不支持」），同步时也不把上游配置项里的快照 / 备份数量写进 specs。实现代码和单测都留着，
// 上游能给磁盘 id 以后改成 true 就打开。变量而不是常量：单测要测「打开时」的行为。
var financeSnapshotsEnabled = false

// FeatureOff 实现 plugin.FeatureGate。
func (p *mofangFinancePlugin) FeatureOff(feature string) bool {
	switch feature {
	case plugin.FeatureSnapshot, plugin.FeatureBackup:
		return !financeSnapshotsEnabled
	}
	return false
}

// finNoDiskReason 拿不到磁盘 id：建不了快照 / 备份（给客户看的原话）。
const finNoDiskReason = "上游没给磁盘信息，暂不能创建快照和备份"

// customFunc 调一次 provision/custom/{hid}（模块自定义方法）。
func (p *mofangFinancePlugin) customFunc(ctx context.Context, ext, fn string, extra map[string]any) (*mfapi.Response, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	if _, err := strconv.ParseInt(strings.TrimSpace(ext), 10, 64); err != nil {
		return nil, fmt.Errorf("mofang_finance: 实例未记录合法的上游主机 id，无法执行 %s", fn)
	}
	body := map[string]any{"func": fn, "is_api": 1}
	for k, v := range extra {
		body[k] = v
	}
	r, err := c.Call(ctx, http.MethodPost, "provision/custom/"+strings.TrimSpace(ext), body)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 上游执行 " + fn + " 失败")
	}
	return r, nil
}

// ---------- 快照 / 备份列表 ----------

// finSnapItem listSnapBackup 的一项（宽松解析）。
type finSnapItem struct {
	ID       string
	Backup   bool // type=backup；其余（snap / snapshot / 空）按快照算
	Name     string
	Remarks  string
	Disk     string
	Created  int64
	SizeGB   float64
	Creating bool // status 明确给了 0
}

// financeSnapList 把 listSnapBackup 的 data 解析成列表：data 可能是数组、JSON 字符串、或 {list:[…]}。
func financeSnapList(data any, loc *time.Location) []finSnapItem {
	if s, ok := data.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil
		}
		var v any
		if err := sonic.UnmarshalString(s, &v); err != nil {
			return nil
		}
		data = v
	}
	if m, ok := data.(map[string]any); ok {
		data = nil
		for _, k := range []string{"list", "data", "snapshot"} {
			if l, ok := m[k].([]any); ok {
				data = l
				break
			}
		}
	}
	list, _ := data.([]any)
	out := make([]finSnapItem, 0, len(list))
	for _, itAny := range list {
		it, _ := itAny.(map[string]any)
		if it == nil {
			continue
		}
		id := strings.TrimSpace(anyToStr(firstNonEmpty(it, "id", "snap_id", "backup_id")))
		if id == "" || id == "0" {
			continue
		}
		typ := strings.ToLower(strings.TrimSpace(anyToStr(it["type"])))
		item := finSnapItem{
			ID:      id,
			Backup:  typ == "backup",
			Name:    strings.TrimSpace(anyToStr(it["name"])),
			Remarks: strings.TrimSpace(anyToStr(firstNonEmpty(it, "remarks", "remark", "description"))),
			Disk:    strings.TrimSpace(anyToStr(firstNonEmpty(it, "disk_name", "disk"))),
			Created: finSnapTime(firstNonEmpty(it, "create_time", "created_at", "add_time", "time"), loc),
			SizeGB:  anyToFloat(it["size"]),
		}
		if st, has := it["status"]; has && st != nil && strings.TrimSpace(anyToStr(st)) == "0" {
			item.Creating = true
		}
		out = append(out, item)
	}
	return out
}

// finSnapTime 时间：Unix 秒（数字或数字串），或上游时区的 "2006-01-02 15:04[:05]"。认不出给 0。
func finSnapTime(v any, loc *time.Location) int64 {
	s := strings.TrimSpace(anyToStr(v))
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1e12 { // 毫秒
			n /= 1000
		}
		return n
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// finSnapDesc 列表里给客户看的说明：备注 → 名称，创建中加后缀（与魔方云一致）。
func finSnapDesc(it finSnapItem) string {
	d := firstNonBlank(it.Remarks, it.Name)
	if it.Creating {
		d = strings.TrimSpace(d + "（创建中）")
	}
	return d
}

func (p *mofangFinancePlugin) upstreamLoc() *time.Location {
	loc, err := upstreamLocation(p.cfg()[upstreamTZKey])
	if err != nil {
		return cstZone
	}
	return loc
}

// finSnapCacheTTL 列表短缓存多久。mfapi 对 3 秒内请求体相同的 POST 会先等够 3.4 秒再发（上游防重），
// 而快照页签同时拉快照和备份、恢复 / 删除前平台和插件各核一次归属，都是同一个 listSnapBackup——
// 不缓存的话后一次要白等 3 秒多。任何写操作都会清掉这台机器的缓存。
const finSnapCacheTTL = 3 * time.Second

type finSnapCached struct {
	at    time.Time
	items []finSnapItem
}

// snapItems 拉这台机器的快照 + 备份（一次上游调用两样都有）。同一台机器的并发调用排队，后来的吃缓存。
func (p *mofangFinancePlugin) snapItems(ctx context.Context, ext string) ([]finSnapItem, error) {
	p.snapMu.Lock()
	defer p.snapMu.Unlock()
	if c, ok := p.snapCache[ext]; ok && time.Since(c.at) < finSnapCacheTTL {
		return append([]finSnapItem(nil), c.items...), nil
	}
	r, err := p.customFunc(ctx, ext, "listSnapBackup", nil)
	if err != nil {
		return nil, err
	}
	items := financeSnapList(r.Get("data"), p.upstreamLoc())
	if p.snapCache == nil {
		p.snapCache = map[string]finSnapCached{}
	}
	p.snapCache[ext] = finSnapCached{at: time.Now(), items: items}
	return append([]finSnapItem(nil), items...), nil
}

// forgetSnaps 写操作之后清掉这台机器的列表缓存（下一次列表一定现查）。
func (p *mofangFinancePlugin) forgetSnaps(ext string) {
	p.snapMu.Lock()
	delete(p.snapCache, ext)
	p.snapMu.Unlock()
}

// ownedItem 恢复 / 删除前核对 id 属于这台机器：上游这几个接口只按 id 动手，同一个对接账号下别的客户的快照 id
// 也可能被拿来试，宁可多一次列表调用（fail-closed）。
func (p *mofangFinancePlugin) ownedItem(ctx context.Context, ext, id string, backup bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("mofang_finance: 没给快照 / 备份 id")
	}
	items, err := p.snapItems(ctx, ext)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.ID == id && it.Backup == backup {
			return nil
		}
	}
	what := "快照"
	if backup {
		what = "备份"
	}
	return fmt.Errorf("mofang_finance: %s %s 不属于这台实例", what, id)
}

func (p *mofangFinancePlugin) ListSnapshots(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Snapshot, error) {
	items, err := p.snapItems(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	out := []plugin.Snapshot{}
	for _, it := range items {
		if it.Backup {
			continue
		}
		out = append(out, plugin.Snapshot{Name: it.ID, Description: finSnapDesc(it), CreatedAt: it.Created, Disk: it.Disk})
	}
	return out, nil
}

func (p *mofangFinancePlugin) ListBackups(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Backup, error) {
	items, err := p.snapItems(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	out := []plugin.Backup{}
	for _, it := range items {
		if !it.Backup {
			continue
		}
		out = append(out, plugin.Backup{ID: it.ID, SizeBytes: int64(it.SizeGB * (1 << 30)), CreatedAt: it.Created,
			Note: finSnapDesc(it), Disk: it.Disk})
	}
	return out, nil
}

// ---------- 创建 ----------

// CreateSnapshot 上游只有一个「名称 / 备注」字段：发 description（客户填的备注），没填退回 name。
func (p *mofangFinancePlugin) CreateSnapshot(ctx context.Context, ref plugin.ResourceRef, name, description string) error {
	return p.createSnapBackup(ctx, ref, "createSnap", firstNonBlank(strings.TrimSpace(description), strings.TrimSpace(name)), "快照")
}

func (p *mofangFinancePlugin) CreateBackup(ctx context.Context, ref plugin.ResourceRef) error {
	return p.createSnapBackup(ctx, ref, "createBackup", "", "备份")
}

// CreateBackupWithNote 实现 plugin.BackupNoteCreator：备注填进上游的「名称 / 备注」。
func (p *mofangFinancePlugin) CreateBackupWithNote(ctx context.Context, ref plugin.ResourceRef, note string) error {
	return p.createSnapBackup(ctx, ref, "createBackup", strings.TrimSpace(note), "备份")
}

func (p *mofangFinancePlugin) createSnapBackup(ctx context.Context, ref plugin.ResourceRef, fn, name, what string) error {
	disk, err := p.diskID(ctx, ref.ExternalID)
	if err != nil {
		return err
	}
	if disk == "" {
		return errors.New("上游没给磁盘信息，暂不能创建" + what)
	}
	if name == "" {
		prefix := "snap"
		if fn == "createBackup" {
			prefix = "backup"
		}
		name = prefix + "-" + firstNonBlank(ref.InstanceNo, ref.ExternalID) + "-" + time.Now().In(p.upstreamLoc()).Format("0102-1504")
	}
	_, err = p.customFunc(ctx, ref.ExternalID, fn, map[string]any{"id": disk, "name": name})
	p.forgetSnaps(ref.ExternalID)
	return err
}

// CreateBlockedReason 实现 plugin.SnapshotCreateGate：拿不到磁盘 id 就建不了。
// 上游查询本身失败（网络抖动）不拦，交给创建接口报错。
func (p *mofangFinancePlugin) CreateBlockedReason(ctx context.Context, ref plugin.ResourceRef) string {
	disk, err := p.diskID(ctx, ref.ExternalID)
	if err == nil && disk == "" {
		return finNoDiskReason
	}
	return ""
}

// ---------- 恢复 / 删除 ----------

func (p *mofangFinancePlugin) RollbackSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	return p.snapAction(ctx, ref, "restoreSnap", name, false)
}

func (p *mofangFinancePlugin) DeleteSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	return p.snapAction(ctx, ref, "deleteSnap", name, false)
}

func (p *mofangFinancePlugin) RestoreBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	return p.snapAction(ctx, ref, "restoreBackup", backupID, true)
}

func (p *mofangFinancePlugin) DeleteBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	return p.snapAction(ctx, ref, "deleteBackup", backupID, true)
}

// snapAction 恢复 / 删除：先核对归属，再按推断的参数名 id = 列表项 id 调上游。
func (p *mofangFinancePlugin) snapAction(ctx context.Context, ref plugin.ResourceRef, fn, id string, backup bool) error {
	if err := p.ownedItem(ctx, ref.ExternalID, id, backup); err != nil {
		return err
	}
	_, err := p.customFunc(ctx, ref.ExternalID, fn, map[string]any{"id": strings.TrimSpace(id)})
	p.forgetSnaps(ref.ExternalID)
	return err
}

// ---------- 磁盘 id ----------

// finDisk 一块盘。
type finDisk struct{ ID, Name, Type string }

// pickFinDisk 系统盘优先（type=system，或名字里带 system / 系统），否则第一块。
func pickFinDisk(disks []finDisk) string {
	for _, d := range disks {
		n := strings.ToLower(d.Name + " " + d.Type)
		if strings.Contains(n, "system") || strings.Contains(n, "系统") {
			return d.ID
		}
	}
	if len(disks) > 0 {
		return disks[0].ID
	}
	return ""
}

var finDiskIDRe = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

// financeHeaderDisks 在 host/header 的 data 里宽松找磁盘列表（推断：探测到的 host_data 没有这类字段，
// 万一别的上游版本在 data.disk / data.disks / data.dcimcloud.disk(s) 给了 [{id, name|type}] 就用它）。
func financeHeaderDisks(data map[string]any) []finDisk {
	var cands []any
	for _, k := range []string{"disk", "disks"} {
		cands = append(cands, data[k])
		if hd, ok := data["host_data"].(map[string]any); ok {
			cands = append(cands, hd[k])
		}
		if dc, ok := data["dcimcloud"].(map[string]any); ok {
			cands = append(cands, dc[k])
		}
	}
	var out []finDisk
	for _, c := range cands {
		list, _ := c.([]any)
		for _, itAny := range list {
			it, _ := itAny.(map[string]any)
			if it == nil {
				continue
			}
			id := strings.TrimSpace(anyToStr(it["id"]))
			if !finDiskIDRe.MatchString(id) || id == "0" {
				continue
			}
			out = append(out, finDisk{ID: id, Name: anyToStr(firstNonEmpty(it, "name", "disk_name")), Type: anyToStr(it["type"])})
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// financeHTMLDisks 解析建快照弹窗的 HTML 片段：所有 <select name="id"> 的 <option value>（去重）。
func financeHTMLDisks(doc []byte) []finDisk {
	z := html.NewTokenizer(strings.NewReader(string(doc)))
	var out []finDisk
	seen := map[string]bool{}
	inSelect, inOption := false, false
	var cur *finDisk
	attr := func(t html.Token, key string) string {
		for _, a := range t.Attr {
			if strings.EqualFold(a.Key, key) {
				return a.Val
			}
		}
		return ""
	}
	flush := func() {
		if cur != nil && cur.ID != "" && !seen[cur.ID] {
			seen[cur.ID] = true
			cur.Name = strings.TrimSpace(cur.Name)
			out = append(out, *cur)
		}
		cur, inOption = nil, false
	}
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			flush()
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "select":
				inSelect = strings.TrimSpace(attr(t, "name")) == "id"
			case "option":
				flush()
				if inSelect {
					id := strings.TrimSpace(attr(t, "value"))
					if finDiskIDRe.MatchString(id) && id != "0" {
						cur, inOption = &finDisk{ID: id}, true
					}
				}
			}
		case html.EndTagToken:
			t := z.Token()
			switch t.Data {
			case "option":
				flush()
			case "select":
				flush()
				inSelect = false
			}
		case html.TextToken:
			if inOption && cur != nil {
				cur.Name += string(z.Text())
			}
		}
	}
}

// diskID 这台机器要传给建快照 / 备份的磁盘 id。拿不到返回 ("", nil)；上游调用本身失败才返回 error。
func (p *mofangFinancePlugin) diskID(ctx context.Context, ext string) (string, error) {
	c, err := p.api()
	if err != nil {
		return "", err
	}
	ext = strings.TrimSpace(ext)
	if _, err := strconv.ParseInt(ext, 10, 64); err != nil {
		return "", fmt.Errorf("mofang_finance: 非法的上游主机 id %q", ext)
	}
	headerErr := error(nil)
	if r, err := c.Call(ctx, http.MethodGet, "host/header", map[string]any{"host_id": ext}); err == nil && r.OK() {
		if id := pickFinDisk(financeHeaderDisks(r.Map("data"))); id != "" {
			return id, nil
		}
	} else if err != nil {
		headerErr = err
	}
	doc, err := c.CallText(ctx, http.MethodGet, "provision/custom/content", map[string]any{"id": ext, "key": "snapshot"})
	if err != nil {
		if headerErr != nil {
			return "", headerErr // 两头都连不上：是上游不通，不是没磁盘
		}
		return "", nil // 上游有回应但不给这段页面：按「没给磁盘信息」处理
	}
	return pickFinDisk(financeHTMLDisks(doc)), nil
}

// ---------- 救援系统 ----------

// EnterRescue 实现 plugin.RescueOperator：`provision/default func=rescue_system {system, temp_pass, force}`。
// system 按实例系统名判断（含 win → 1 Windows，其它 → 2 Linux，和上游页面一致）；临时密码由本插件生成，
// 规则同魔方云救援（mofangPassword），只回给客户这一次；force 默认 0。
func (p *mofangFinancePlugin) EnterRescue(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	c, err := p.api()
	if err != nil {
		return "", err
	}
	hd, err := p.hostHeader(ctx, c, ref.ExternalID)
	if err != nil {
		return "", err
	}
	temp := mofangPassword()
	if _, err := p.provisionFunc(ctx, ref.ExternalID, "rescue_system", map[string]any{
		"system": financeRescueSystem(financeOSName(hd)), "temp_pass": temp, "force": 0,
	}); err != nil {
		return "", err
	}
	return temp, nil
}

// ExitRescue 实现 plugin.RescueOperator：`provision/custom func=exitRescue`。
func (p *mofangFinancePlugin) ExitRescue(ctx context.Context, ref plugin.ResourceRef) error {
	_, err := p.customFunc(ctx, ref.ExternalID, "exitRescue", nil)
	return err
}

// financeOSName 实例系统名：host_data.os，没有再看配置项里的操作系统。
func financeOSName(hd map[string]any) string {
	if os := strings.TrimSpace(anyToStr(hd["os"])); os != "" {
		return os
	}
	if list, ok := hd["_config_options"].([]any); ok {
		for _, it := range list {
			if m, ok := it.(map[string]any); ok && anyToStr(m["name_k"]) == "os" {
				return anyToStr(m["sub_name"])
			}
		}
	}
	return ""
}

// financeRescueSystem 救援系统类型：1 = Windows，2 = Linux。
func financeRescueSystem(osName string) int {
	if strings.Contains(strings.ToLower(osName), "win") {
		return 1
	}
	return 2
}

// inRescue 上游 remoteInfo.rescue：1 = 在救援系统里。取不到当不在（不影响别的信息）。
func (p *mofangFinancePlugin) inRescue(ctx context.Context, ext string) bool {
	r, err := p.customFunc(ctx, ext, "remoteInfo", nil)
	if err != nil {
		return false
	}
	return r.Bool("data", "rescue")
}

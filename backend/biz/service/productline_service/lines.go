package productline_service

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 业务线类型
const (
	TypeBuiltin = "builtin" // 内置线：vm / dedicated / baremetal / ssl / generic
	TypeCustom  = "custom"  // 管理员自建：cl-<n>
	TypeFixed   = "fixed"   // 固定线：domain / mail
)

// Line 客户端看到的一条业务线（GET /api/v1/product-lines）。不含任何开通渠道的名称、编码、插件名。
type Line struct {
	Key       string `json:"key"`
	Type      string `json:"type"`
	Kind      string `json:"kind"` // 页面样式
	Name      string `json:"name"`
	Title     string `json:"title"` // 同 name（兼容域名模块先发布的 {key,title,available} 格式）
	Icon      Icon   `json:"icon"`
	SortOrder int    `json:"sort_order"`
	Visible   bool   `json:"visible"`
	// Available 内置 / 自建线：至少一个渠道是启用状态；固定线：对应模块报告能卖
	Available bool `json:"available"`
	// Entry 仅固定线：不能卖、但客户中心入口要留着（收费注册商 / 邮箱服务商授权停了，已有的照常管理，主人 Q84）。
	// 前端按 available || entry 决定菜单和「我的域名 / 邮箱」页面显不显示，新购入口只看 available
	Entry bool `json:"entry,omitempty"`
	// Reason / Detail 仅固定线：不可用的原因（给管理员看）、业务自己的细节（如域名的在售后缀数、能力开关）
	Reason string `json:"reason,omitempty"`
	Detail any    `json:"detail,omitempty"`
	// InstanceCount 客户端：本客户未退订的实例数（访客 0）；管理端：全平台未退订的实例数
	InstanceCount int64 `json:"instance_count"`
	// LegacyKeys 归到这条线的渠道的旧 key（rt-<id>），只有 id：前端拿它把旧链接、旧菜单定制换到新 key
	LegacyKeys []string `json:"legacy_keys"`
}

// Channel 管理端：归到某条业务线的一个开通渠道（= 资源类型）。
type Channel struct {
	ResourceTypeId  int64  `json:"resource_type_id"`
	Key             string `json:"key"` // rt-<id>
	Code            string `json:"code"`
	Name            string `json:"name"`
	ProvisionerType string `json:"provisioner_type"`
	Status          int16  `json:"status"`
	ProductCount    int64  `json:"product_count"`
	OnSaleCount     int64  `json:"on_sale_count"`
	InstanceCount   int64  `json:"instance_count"`
	Assign          string `json:"assign"`    // auto 自动归的 / manual 管理员指定的
	AutoLine        string `json:"auto_line"` // 不指定时会自动归到哪条内置线
}

// AdminLine 管理端的一条业务线：多了图标是否自定义过、归到它的渠道。
type AdminLine struct {
	Line
	IconCustomized bool      `json:"icon_customized"`
	Channels       []Channel `json:"channels"`
}

type rtRow struct {
	ID, Sort                    int64
	Code, Name, Icon, Prov      string
	Status                      int16
	Products, OnSale, Instances int64
}

type setting struct {
	Kind       string
	Visible    bool
	Name, Icon string
	Sort       int
	Customized bool
}

func loadSettings(ctx context.Context) map[string]setting {
	out := map[string]setting{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT line_key, kind, visible, name, icon, sort_order, customized FROM product_line_settings`)
	if err != nil {
		hlog.CtxWarnf(ctx, "product line: load settings: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var s setting
		if rows.Scan(&k, &s.Kind, &s.Visible, &s.Name, &s.Icon, &s.Sort, &s.Customized) == nil {
			out[k] = s
		}
	}
	return out
}

func rtKey(id int64) string { return "rt-" + strconv.FormatInt(id, 10) }

var customKeyRe = regexp.MustCompile(`^cl-[1-9][0-9]{0,8}$`)

// IsCustomKey "cl-3" 这种自建业务线的 key（不判断存不存在）。
func IsCustomKey(key string) bool { return customKeyRe.MatchString(key) }

func parseRTKey(key string) (int64, bool) {
	if !strings.HasPrefix(key, "rt-") {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(key, "rt-"), 10, 64)
	return id, err == nil && id > 0
}

// channelLine 渠道归到哪条线：指定的线存在就用指定的，否则自动。返回 (线 key, 是否手动)。
func channelLine(r rtRow, settings map[string]setting) (string, bool) {
	if s, ok := settings[rtKey(r.ID)]; ok {
		k := strings.TrimSpace(s.Kind)
		if _, isBuiltin := builtinByKey(k); isBuiltin {
			return k, true
		}
		if IsCustomKey(k) {
			if _, exists := settings[k]; exists {
				return k, true
			}
		}
	}
	return AutoKind(r.Code, r.Name, r.Prov), false
}

// loadChannels 全部未删除的开通渠道（含商品数）。tenantID > 0：实例数只算该客户；admin：算全平台；
// 两者都不是（访客）：不统计实例数。
func loadChannels(ctx context.Context, tenantID int64, admin bool) ([]rtRow, error) {
	counts := map[int64]int64{}
	if tenantID > 0 || admin {
		countSQL := `
			SELECT p.resource_type_id, COUNT(*)
			  FROM service_instances si JOIN products p ON p.id = si.product_id
			 WHERE si.deleted_at IS NULL AND si.status <> 4`
		args := []any{}
		if tenantID > 0 {
			countSQL += ` AND si.tenant_id = $1`
			args = append(args, tenantID)
		}
		rows, err := globals.DB.Pool.Query(ctx, countSQL+` GROUP BY 1`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, n int64
			if rows.Scan(&id, &n) == nil {
				counts[id] = n
			}
		}
		rows.Close()
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT rt.id, rt.code, rt.name, COALESCE(rt.icon, ''), rt.provisioner_type, COALESCE(rt.sort_order, 0),
		       COALESCE(rt.status, 1),
		       COALESCE(pc.total, 0), COALESCE(pc.on_sale, 0)
		  FROM cloud_resource_types rt
		  LEFT JOIN (
		        SELECT resource_type_id, COUNT(*) AS total, COUNT(*) FILTER (WHERE status = 1) AS on_sale
		          FROM products WHERE deleted_at IS NULL GROUP BY resource_type_id
		  ) pc ON pc.resource_type_id = rt.id
		 WHERE rt.deleted_at IS NULL
		 ORDER BY rt.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []rtRow{}
	for rows.Next() {
		var r rtRow
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.Icon, &r.Prov, &r.Sort, &r.Status, &r.Products, &r.OnSale); err != nil {
			continue
		}
		r.Instances = counts[r.ID]
		out = append(out, r)
	}
	return out, rows.Err()
}

// computed 一次算好的全部业务线（内置 + 自建 + 固定），管理端视图；客户端视图由它裁出来。
type computed struct {
	lines    []AdminLine
	sellable map[string]bool // 有启用中的渠道挂着在售商品
}

// compute 汇总业务线。settings 由调用方传入（同一次请求只读一次）。
func compute(ctx context.Context, tenantID int64, admin bool, settings map[string]setting) computed {
	channels, err := loadChannels(ctx, tenantID, admin)
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: load channels: %v", err)
	}
	byLine := map[string][]rtRow{}
	assign := map[int64]bool{}
	for _, r := range channels {
		k, manual := channelLine(r, settings)
		byLine[k] = append(byLine[k], r)
		assign[r.ID] = manual
	}

	out := computed{sellable: map[string]bool{}}
	build := func(l *AdminLine, rows []rtRow) {
		l.LegacyKeys = []string{}
		l.Channels = []Channel{}
		for _, r := range rows {
			l.InstanceCount += r.Instances
			if r.Status == 1 {
				l.Available = true
				if r.OnSale > 0 {
					out.sellable[l.Key] = true
				}
			}
			l.LegacyKeys = append(l.LegacyKeys, rtKey(r.ID))
			a := "auto"
			if assign[r.ID] {
				a = "manual"
			}
			l.Channels = append(l.Channels, Channel{
				ResourceTypeId: r.ID, Key: rtKey(r.ID), Code: r.Code, Name: r.Name, ProvisionerType: r.Prov,
				Status: r.Status, ProductCount: r.Products, OnSaleCount: r.OnSale, InstanceCount: r.Instances,
				Assign: a, AutoLine: AutoKind(r.Code, r.Name, r.Prov),
			})
		}
	}

	for _, b := range BuiltinLines {
		rows := byLine[b.Key]
		l := AdminLine{Line: Line{Key: b.Key, Type: TypeBuiltin, Kind: b.Key, Name: b.Name, SortOrder: b.Sort, Visible: true}}
		build(&l, rows)
		icon := ""
		if s, ok := settings[b.Key]; ok && s.Customized {
			if strings.TrimSpace(s.Name) != "" {
				l.Name = s.Name
			}
			icon, l.SortOrder, l.Visible = s.Icon, s.Sort, s.Visible
		} else {
			icon, l.Name, l.Visible = legacyDefaults(b, rows, settings)
		}
		l.Icon, l.IconCustomized = resolveIcon(icon, b.Key)
		l.Title = l.Name
		out.lines = append(out.lines, l)
	}

	for key, s := range settings {
		if !IsCustomKey(key) {
			continue
		}
		kind := s.Kind
		if !validCustomKind(kind) {
			kind = KindGeneric
		}
		l := AdminLine{Line: Line{Key: key, Type: TypeCustom, Kind: kind, Name: s.Name, SortOrder: s.Sort, Visible: s.Visible}}
		build(&l, byLine[key])
		l.Icon, l.IconCustomized = resolveIcon(s.Icon, kind)
		l.Title = l.Name
		out.lines = append(out.lines, l)
	}

	for _, l := range fixedLinesView(ctx, tenantID, admin, settings) {
		out.lines = append(out.lines, l)
	}
	sortLines(out.lines)
	return out
}

// legacyDefaults 内置线还没有自己的设置时的名称、图标、是否显示（从 2.5 升级的兼容）：
//   - 只含一个渠道、且这个渠道在 2.5 的「产品线配置」里配过图标（资源类型的 icon 非空）：
//     名称和图标沿用这个渠道的——那是管理员当时给客户起的线名。没配过图标的渠道名多半是
//     接入点 / 上游名（「魔方云·海外主控」、上游站点的域名），不能带给客户；
//   - 2.5 里设成「不显示」的资源类型线：这条业务线的渠道全部不显示，业务线才默认不显示。
func legacyDefaults(b builtinLine, rows []rtRow, settings map[string]setting) (icon, name string, visible bool) {
	name, visible = b.Name, true
	if len(rows) == 1 && strings.TrimSpace(rows[0].Icon) != "" && strings.TrimSpace(rows[0].Name) != "" {
		icon, name = rows[0].Icon, rows[0].Name
	}
	if len(rows) > 0 {
		hidden := 0
		for _, r := range rows {
			if s, ok := settings[rtKey(r.ID)]; ok && !s.Visible {
				hidden++
			}
		}
		visible = hidden < len(rows)
	}
	return icon, name, visible
}

// resolveIcon 库里存的图标串 → Icon；空或认不出来按种类给默认，第二个返回值是「管理员配过」。
func resolveIcon(raw, kind string) (Icon, bool) {
	ic := parseIcon(raw, kind)
	return ic, strings.TrimSpace(raw) != "" && (isBuiltinIcon(strings.TrimSpace(raw)) || isImageURL(strings.TrimSpace(raw)))
}

// fixedLinesView 固定业务线（含可用性与数量）。tenantID > 0 算该客户的数量，= 0 时 admin 为真算全平台。
func fixedLinesView(ctx context.Context, tenantID int64, admin bool, settings map[string]setting) []AdminLine {
	out := []AdminLine{}
	for _, f := range fixedList() {
		kind := fixedKindOf(f)
		l := AdminLine{Line: Line{Key: f.Key, Type: TypeFixed, Kind: kind, Name: f.Title, SortOrder: f.Sort, Visible: true, LegacyKeys: []string{}},
			Channels: []Channel{}}
		icon, customIcon := fixedIconOf(f), false
		if s, ok := settings[f.Key]; ok {
			l.Visible = s.Visible
			if s.Customized {
				if s.Name != "" {
					l.Name = s.Name
				}
				if s.Icon != "" {
					icon, customIcon = s.Icon, true
				}
				l.SortOrder = s.Sort
			}
		}
		l.Title = l.Name
		l.Icon = parseIcon(icon, kind)
		l.IconCustomized = customIcon
		st := f.Status(ctx)
		l.Available, l.Entry, l.Reason, l.Detail = st.Available, st.Entry, st.Reason, st.Detail
		switch {
		case tenantID > 0 && f.Count != nil:
			l.InstanceCount = f.Count(ctx, tenantID)
		case tenantID <= 0 && admin && f.AdminCount != nil:
			l.InstanceCount = f.AdminCount(ctx)
		}
		out = append(out, l)
	}
	return out
}

var typeRank = map[string]int{TypeBuiltin: 0, TypeCustom: 1, TypeFixed: 2}

func builtinRank(key string) int {
	for i, b := range BuiltinLines {
		if b.Key == key {
			return i
		}
	}
	return len(BuiltinLines)
}

func customNum(key string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(key, "cl-"))
	return n
}

// sortLines 排序值小的在前；同值时内置线（按固定顺序）→ 自建线（按建的先后）→ 固定线。
func sortLines(list []AdminLine) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		if a.Type != b.Type {
			return typeRank[a.Type] < typeRank[b.Type]
		}
		switch a.Type {
		case TypeBuiltin:
			return builtinRank(a.Key) < builtinRank(b.Key)
		case TypeCustom:
			return customNum(a.Key) < customNum(b.Key)
		}
		return a.Key < b.Key
	})
}

// List 客户端 / 访客的业务线（GET /api/v1/product-lines，tenantID = 0 为访客）。
//
// 内置线、自建线（管理员设为显示的）在下面情况才出现：
//   - 登录客户在这条线任一渠道下有实例（哪怕渠道已停用、商品已下架——客户得能管自己的机器）；
//   - 或这条线有启用中的渠道挂着在售商品（能买）。
//
// 一个渠道都没有的线不出现。固定线（域名、企业邮箱…）：管理员设为显示的都返回，带 available——
// **前端按 available 决定显不显示**（与域名模块先发布的口径一致：不可用的也列出来，reason 说明原因）。
func List(ctx context.Context, tenantID int64) []Line {
	settings := loadSettings(ctx)
	c := compute(ctx, tenantID, false, settings)
	out := []Line{}
	for _, l := range c.lines {
		if !l.Visible {
			continue
		}
		if l.Type != TypeFixed && (len(l.Channels) == 0 || !(l.InstanceCount > 0 || c.sellable[l.Key])) {
			continue
		}
		out = append(out, l.Line)
	}
	return out
}

// AdminList 管理端：全部业务线（含隐藏的、没有渠道的内置线、不可用的固定线），每条带归到它的渠道。
func AdminList(ctx context.Context) []AdminLine {
	return compute(ctx, 0, true, loadSettings(ctx)).lines
}

// Get 管理端取一条。
func Get(ctx context.Context, key string) (*AdminLine, int) {
	for _, l := range AdminList(ctx) {
		if l.Key == key {
			l := l
			return &l, code.Success
		}
	}
	return nil, code.ProductLineNotFound
}

// ==================== 给其他模块用：渠道 ↔ 业务线 ====================

// ChannelLineKeys 每个未删除的开通渠道（资源类型 id）归到哪条业务线（key）。
// 实例列表、操作记录、搜索、过户、host-briefs 用它把 resource_type_id 换成业务线 key。
func ChannelLineKeys(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	settings := loadSettings(ctx)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, code, name, provisioner_type FROM cloud_resource_types WHERE deleted_at IS NULL`)
	if err != nil {
		hlog.CtxWarnf(ctx, "product line: channel lines: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var r rtRow
		if rows.Scan(&r.ID, &r.Code, &r.Name, &r.Prov) == nil {
			out[r.ID], _ = channelLine(r, settings)
		}
	}
	return out
}

// LineKeyOf 一个渠道归到哪条业务线；渠道不存在（已删除）时按 generic（「其他」）给，免得前端拿到空 key。
func LineKeyOf(lines map[int64]string, resourceTypeID int64) string {
	if resourceTypeID <= 0 {
		return ""
	}
	if k, ok := lines[resourceTypeID]; ok {
		return k
	}
	return KindGeneric
}

// ResourceTypesOfLine 按业务线筛实例：这条线所有渠道的资源类型 id。
// known = false 表示 key 认不出来（调用方返回空列表，不报错）。旧 key rt-<id> 也认（只筛这一个渠道）。
func ResourceTypesOfLine(ctx context.Context, key string) (ids []int64, known bool) {
	key = strings.TrimSpace(key)
	if id, ok := parseRTKey(key); ok {
		return []int64{id}, true
	}
	_, isBuiltin := builtinByKey(key)
	if !isBuiltin && !IsCustomKey(key) {
		return nil, false
	}
	if IsCustomKey(key) {
		if _, exists := loadSettings(ctx)[key]; !exists {
			return nil, false
		}
	}
	for id, k := range ChannelLineKeys(ctx) {
		if k == key {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, true
}

// ==================== 管理端增删改 ====================

// SaveReq 新建 / 修改业务线。修改时字段为 nil 表示不改。
type SaveReq struct {
	Name      *string `json:"name"`
	Icon      *string `json:"icon"` // 内置图标 key 或上传图片地址；"" = 默认
	Kind      *string `json:"kind"` // 仅自建线：页面样式 vm / dedicated / generic
	SortOrder *int    `json:"sort_order"`
	Visible   *bool   `json:"visible"`
}

func (r SaveReq) validate() int {
	if r.Name != nil {
		n := strings.TrimSpace(*r.Name)
		if n == "" || utf8.RuneCountInString(n) > 64 {
			return code.ProductLineNameRequired
		}
	}
	if r.Icon != nil && !ValidIcon(*r.Icon) {
		return code.ProductLineIconInvalid
	}
	return code.Success
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}

// Create 新建自建业务线（key = cl-<n>）。不建开通渠道：渠道仍在后台「分类与资源类型」里建，再改归属到这条线。
func Create(ctx context.Context, req SaveReq) (*AdminLine, int) {
	if req.Name == nil {
		return nil, code.ProductLineNameRequired
	}
	if ret := req.validate(); ret != code.Success {
		return nil, ret
	}
	kind := strings.TrimSpace(deref(req.Kind))
	if !validCustomKind(kind) {
		return nil, code.ProductLineKindInvalid
	}
	visible := true
	if req.Visible != nil {
		visible = *req.Visible
	}
	var key string
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		// 串行化取号：两个管理员同时新建不会撞同一个 cl-<n>
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(72740)`); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(MAX(substring(line_key FROM 4)::int), 0) + 1
			  FROM product_line_settings WHERE line_key ~ '^cl-[1-9][0-9]{0,8}$'`).Scan(&n); err != nil {
			return err
		}
		key = "cl-" + strconv.Itoa(n)
		_, err := tx.Exec(ctx, `
			INSERT INTO product_line_settings (line_key, kind, visible, name, icon, sort_order, customized, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, true, NOW(), NOW())`,
			key, kind, visible, strings.TrimSpace(*req.Name), strings.TrimSpace(deref(req.Icon)), derefInt(req.SortOrder))
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: create: %v", err)
		return nil, code.ProductLineSaveFailed
	}
	return Get(ctx, key)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(i *int) int {
	if i == nil {
		return 0
	}
	return *i
}

// rawIcon 当前显示的图标在库里该怎么存：默认图标存空串（以后改了默认图标也跟着变）。
func rawIcon(l *AdminLine) string {
	if !l.IconCustomized {
		return ""
	}
	return l.Icon.Value
}

// Update 改业务线自己的名称、图标、排序、显示；自建线还能改页面样式。
// 改的是业务线的设置，不再改资源类型本身的名称、图标（那是后台的渠道名）。
func Update(ctx context.Context, key string, req SaveReq) (*AdminLine, int) {
	if ret := req.validate(); ret != code.Success {
		return nil, ret
	}
	cur, ret := Get(ctx, key)
	if ret != code.Success {
		return nil, ret
	}
	kindReq := strings.TrimSpace(deref(req.Kind))
	switch cur.Type {
	case TypeCustom:
		if req.Kind != nil && !validCustomKind(kindReq) {
			return nil, code.ProductLineKindInvalid
		}
	default:
		// 内置线、固定线的页面样式固定：传了且不同就报错
		if req.Kind != nil && kindReq != "" && kindReq != cur.Kind {
			return nil, code.ProductLineKindInvalid
		}
	}
	name, icon, sortOrder, visible := cur.Name, rawIcon(cur), cur.SortOrder, cur.Visible
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
	}
	if req.Icon != nil {
		icon = strings.TrimSpace(*req.Icon)
	}
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}
	if req.Visible != nil {
		visible = *req.Visible
	}
	kind := ""
	if cur.Type == TypeCustom {
		kind = cur.Kind
		if req.Kind != nil {
			kind = kindReq
		}
	}
	// 第一次改时以当前显示的值（含 2.5 兼容带过来的名称、图标、隐藏）打底，之后以这一行为准
	_, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO product_line_settings (line_key, kind, visible, name, icon, sort_order, customized, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, true, NOW(), NOW())
		ON CONFLICT (line_key) DO UPDATE SET
		  kind = EXCLUDED.kind, visible = EXCLUDED.visible, name = EXCLUDED.name, icon = EXCLUDED.icon,
		  sort_order = EXCLUDED.sort_order, customized = true, updated_at = NOW()`,
		key, kind, visible, name, icon, sortOrder)
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: update %s: %v", key, err)
		return nil, code.ProductLineSaveFailed
	}
	return Get(ctx, key)
}

// Delete 只能删自建业务线；还有渠道归在它下面时拒绝（先把渠道改归别的线）。内置线、固定线可以隐藏，不能删。
func Delete(ctx context.Context, key string) int {
	key = strings.TrimSpace(key)
	if _, isBuiltin := builtinByKey(key); isBuiltin {
		return code.ProductLineFixedUndeletable
	}
	if _, isFixed := fixedByKey(key); isFixed {
		return code.ProductLineFixedUndeletable
	}
	if !IsCustomKey(key) {
		return code.ProductLineNotFound
	}
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var inUse bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM product_line_settings s
			                 JOIN cloud_resource_types rt ON s.line_key = 'rt-' || rt.id
			                WHERE s.kind = $1 AND rt.deleted_at IS NULL)`, key).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			result = code.ProductLineInUse
			return nil
		}
		tag, err := tx.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			result = code.ProductLineNotFound
			return nil
		}
		// 已删除渠道上残留的归属一并清掉，免得以后同号的新线把它们认回去
		_, err = tx.Exec(ctx, `UPDATE product_line_settings SET kind = '', updated_at = NOW() WHERE line_key LIKE 'rt-%' AND kind = $1`, key)
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: delete %s: %v", key, err)
		return code.ProductLineSaveFailed
	}
	return result
}

// AssignChannel 改开通渠道的归属：line 为内置线或自建线的 key，"" = 恢复自动。返回改完后的整份列表。
func AssignChannel(ctx context.Context, resourceTypeID int64, line string) ([]AdminLine, int) {
	line = strings.TrimSpace(line)
	if line != "" {
		if _, isBuiltin := builtinByKey(line); !isBuiltin {
			if !IsCustomKey(line) {
				if _, isFixed := fixedByKey(line); isFixed {
					return nil, code.ProductLineKindInvalid // 固定线不能当归属
				}
				return nil, code.ProductLineNotFound
			}
			if _, exists := loadSettings(ctx)[line]; !exists {
				return nil, code.ProductLineNotFound
			}
		}
	}
	var exists bool
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_resource_types WHERE id = $1 AND deleted_at IS NULL)`,
		resourceTypeID).Scan(&exists); err != nil {
		hlog.CtxErrorf(ctx, "product line: assign channel %d: %v", resourceTypeID, err)
		return nil, code.ProductLineSaveFailed
	}
	if !exists {
		return nil, code.ProductLineNotFound
	}
	// visible 列在渠道行上只剩 2.5 兼容的意义（见 legacyDefaults），这里不动它
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO product_line_settings (line_key, kind, visible, created_at, updated_at)
		VALUES ($1, $2, true, NOW(), NOW())
		ON CONFLICT (line_key) DO UPDATE SET kind = EXCLUDED.kind, updated_at = NOW()`,
		rtKey(resourceTypeID), line); err != nil {
		hlog.CtxErrorf(ctx, "product line: assign channel %d: %v", resourceTypeID, err)
		return nil, code.ProductLineSaveFailed
	}
	return AdminList(ctx), code.Success
}

// KindItem / Options 管理端表单的可选项。
type KindItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Options 内置图标与自建业务线能选的页面样式。
func Options() map[string]any {
	kinds := make([]KindItem, 0, len(CustomKinds))
	for _, k := range CustomKinds {
		kinds = append(kinds, KindItem{Key: k, Label: KindLabels[k]})
	}
	return map[string]any{"icons": BuiltinIcons, "kinds": kinds}
}

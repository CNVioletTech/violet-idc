package productline_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 产品线类型
const (
	TypeResource = "resource_type"
	TypeFixed    = "fixed"
)

// Line 一条产品线。
type Line struct {
	Key            string `json:"key"`  // rt-<id> / domain / mail，筛选与跳转都用它
	Type           string `json:"type"` // resource_type / fixed
	ResourceTypeId int64  `json:"resource_type_id"`
	Code           string `json:"code"`
	Name           string `json:"name"`
	Title          string `json:"title"` // 同 name（兼容域名模块先发布的 {key,title,available} 格式）
	Icon           Icon   `json:"icon"`
	Kind           string `json:"kind"`
	KindSource     string `json:"kind_source"` // manual（管理员手选）/ auto（自动识别）/ fixed（固定线）
	SortOrder      int    `json:"sort_order"`
	Visible        bool   `json:"visible"`
	// Available 资源类型线：资源类型是启用状态；固定线：对应模块报告可用
	Available bool `json:"available"`
	// Reason / Detail 仅固定线：不可用的原因（给管理员看）、业务自己的细节（如域名的在售后缀数、能力开关）
	Reason string `json:"reason,omitempty"`
	Detail any    `json:"detail,omitempty"`
	// InstanceCount 客户端：本客户未退订的实例数；管理端：全平台未退订的实例数
	InstanceCount int64 `json:"instance_count"`
	// 以下仅管理端
	ProductCount    int64  `json:"product_count"`
	OnSaleCount     int64  `json:"on_sale_count"`
	ProvisionerType string `json:"provisioner_type,omitempty"`
	Status          int16  `json:"status,omitempty"`
	AutoKind        string `json:"auto_kind,omitempty"`
}

type rtRow struct {
	ID, Sort               int64
	Code, Name, Icon, Prov string
	Status                 int16
	Products, OnSale       int64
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

// ParseKey "rt-12" → (12, "", true)；"domain" → (0, "domain", true)。
func ParseKey(key string) (rtID int64, fixed string, ok bool) {
	key = strings.TrimSpace(key)
	if strings.HasPrefix(key, "rt-") {
		id, err := strconv.ParseInt(strings.TrimPrefix(key, "rt-"), 10, 64)
		return id, "", err == nil && id > 0
	}
	if _, found := fixedByKey(key); found {
		return 0, key, true
	}
	return 0, "", false
}

// resourceLines 全部未删除的资源类型线（含统计）。
// tenantID > 0：实例数只算该客户；admin：算全平台；两者都不是（访客）：不统计实例数。
func resourceLines(ctx context.Context, tenantID int64, admin bool, settings map[string]setting) ([]Line, error) {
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
		 WHERE rt.deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Line{}
	for rows.Next() {
		var r rtRow
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.Icon, &r.Prov, &r.Sort, &r.Status, &r.Products, &r.OnSale); err != nil {
			continue
		}
		s, has := settings[rtKey(r.ID)]
		auto := AutoKind(r.Code, r.Name, r.Prov)
		l := Line{
			Key: rtKey(r.ID), Type: TypeResource, ResourceTypeId: r.ID, Code: r.Code, Name: r.Name,
			Kind: auto, KindSource: "auto", SortOrder: int(r.Sort), Visible: true, Available: r.Status == 1,
			InstanceCount: counts[r.ID], ProductCount: r.Products, OnSaleCount: r.OnSale,
			ProvisionerType: r.Prov, Status: r.Status, AutoKind: auto,
		}
		if has {
			l.Visible = s.Visible
			if s.Kind != "" {
				l.Kind, l.KindSource = s.Kind, "manual"
			}
		}
		l.Title = l.Name
		l.Icon = parseIcon(r.Icon, l.Kind)
		out = append(out, l)
	}
	return out, nil
}

// fixedLinesView 固定产品线（含可用性与数量）。tenantID > 0 算该客户的数量，= 0 时 admin 为真算全平台。
func fixedLinesView(ctx context.Context, tenantID int64, admin bool, settings map[string]setting) []Line {
	out := []Line{}
	for _, f := range fixedList() {
		kind := fixedKindOf(f)
		l := Line{
			Key: f.Key, Type: TypeFixed, Code: f.Key, Name: f.Title, Kind: kind, KindSource: "fixed",
			SortOrder: f.Sort, Visible: true, AutoKind: kind,
		}
		icon := fixedIconOf(f)
		if s, ok := settings[f.Key]; ok {
			l.Visible = s.Visible
			if s.Customized {
				if s.Name != "" {
					l.Name = s.Name
				}
				if s.Icon != "" {
					icon = s.Icon
				}
				l.SortOrder = s.Sort
			}
		}
		l.Title = l.Name
		l.Icon = parseIcon(icon, kind)
		st := f.Status(ctx)
		l.Available, l.Reason, l.Detail = st.Available, st.Reason, st.Detail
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

func sortLines(list []Line) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].SortOrder != list[j].SortOrder {
			return list[i].SortOrder < list[j].SortOrder
		}
		if list[i].Type != list[j].Type {
			return list[i].Type == TypeResource
		}
		return list[i].ResourceTypeId < list[j].ResourceTypeId
	})
}

// List 客户端 / 访客的产品线（GET /api/v1/product-lines，tenantID = 0 为访客）。
//
// 资源类型线（管理员设为显示的）在下面情况才出现：
//   - 登录客户名下有这条线的实例（哪怕资源类型已停用、商品已下架——客户得能管自己的机器）；
//   - 或资源类型启用中且至少有一个在售商品（能买）。
//
// 两者都不沾的（测试建的、还没配商品的类型）不显示，免得侧栏堆满空产品线。
// 固定线（域名、企业邮箱…）：管理员设为显示的都返回，带 available——**前端按 available 决定显不显示**
// （与域名模块先发布的口径一致：不可用的也列出来，reason 说明原因）。
func List(ctx context.Context, tenantID int64) []Line {
	settings := loadSettings(ctx)
	out := []Line{}
	all, err := resourceLines(ctx, tenantID, false, settings)
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: list: %v", err)
	}
	for _, l := range all {
		if !l.Visible || !(l.InstanceCount > 0 || (l.Available && l.OnSaleCount > 0)) {
			continue
		}
		out = append(out, clientView(l))
	}
	for _, l := range fixedLinesView(ctx, tenantID, false, settings) {
		if l.Visible {
			out = append(out, clientView(l))
		}
	}
	sortLines(out)
	return out
}

// clientView 去掉只给管理端看的字段。
func clientView(l Line) Line {
	l.ProductCount, l.OnSaleCount, l.ProvisionerType, l.Status, l.AutoKind = 0, 0, "", 0, ""
	return l
}

// AdminList 管理端：全部产品线（含隐藏、停用、不可用的）。
func AdminList(ctx context.Context) ([]Line, int) {
	settings := loadSettings(ctx)
	all, err := resourceLines(ctx, 0, true, settings)
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: admin list: %v", err)
		return []Line{}, code.Success
	}
	all = append(all, fixedLinesView(ctx, 0, true, settings)...)
	sortLines(all)
	return all, code.Success
}

// ==================== 管理端增删改 ====================

// SaveReq 新建 / 修改产品线。修改时字段为 nil 表示不改。
type SaveReq struct {
	Name            *string `json:"name"`
	Code            *string `json:"code"`             // 仅新建：资源类型编码，留空自动生成
	ProvisionerType *string `json:"provisioner_type"` // 仅新建：对接模块
	Icon            *string `json:"icon"`             // 内置图标 key 或上传图片地址；"" = 默认
	Kind            *string `json:"kind"`             // vm / dedicated / ssl / generic；"" = 自动识别
	SortOrder       *int    `json:"sort_order"`
	Visible         *bool   `json:"visible"`
}

func validKind(k string) bool {
	if k == "" {
		return true
	}
	for _, x := range PanelKinds {
		if x == k {
			return true
		}
	}
	return false
}

func (r SaveReq) validate() int {
	if r.Name != nil {
		n := strings.TrimSpace(*r.Name)
		if n == "" {
			return code.ProductLineNameRequired
		}
		if utf8.RuneCountInString(n) > 64 {
			return code.ProductLineNameRequired
		}
	}
	if r.Icon != nil && !ValidIcon(*r.Icon) {
		return code.ProductLineIconInvalid
	}
	if r.Kind != nil && !validKind(strings.TrimSpace(*r.Kind)) {
		return code.ProductLineKindInvalid
	}
	return code.Success
}

func upsertSetting(ctx context.Context, q pgx.Tx, key string, kind *string, visible *bool) error {
	_, err := q.Exec(ctx, `
		INSERT INTO product_line_settings (line_key, kind, visible, created_at, updated_at)
		VALUES ($1, COALESCE($2::text, ''), COALESCE($3::boolean, true), NOW(), NOW())
		ON CONFLICT (line_key) DO UPDATE SET
		  kind = COALESCE($2::text, product_line_settings.kind),
		  visible = COALESCE($3::boolean, product_line_settings.visible),
		  updated_at = NOW()`, key, trimPtr(kind), visible)
	return err
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}

func randomCode() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "line_" + hex.EncodeToString(b)
}

// Create 新建一条产品线 = 新建一个资源类型（再记上展示配置）。
func Create(ctx context.Context, req SaveReq) (*Line, int) {
	if req.Name == nil {
		return nil, code.ProductLineNameRequired
	}
	if ret := req.validate(); ret != code.Success {
		return nil, ret
	}
	prov := strings.TrimSpace(deref(req.ProvisionerType))
	if prov == "" {
		return nil, code.ProductLineProvisionerRequired
	}
	codeVal := strings.TrimSpace(deref(req.Code))
	if codeVal == "" {
		codeVal = randomCode()
	}
	var id int64
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO cloud_resource_types (code, name, icon, provisioner_type, sort_order, status, created_at, updated_at)
			VALUES ($1, $2, NULLIF($3, ''), $4, $5, 1, NOW(), NOW()) RETURNING id`,
			codeVal, strings.TrimSpace(*req.Name), strings.TrimSpace(deref(req.Icon)), prov, derefInt(req.SortOrder)).Scan(&id); err != nil {
			return err
		}
		return upsertSetting(ctx, tx, rtKey(id), req.Kind, req.Visible)
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, code.ProductLineCodeExists
		}
		hlog.CtxErrorf(ctx, "product line: create: %v", err)
		return nil, code.ProductLineSaveFailed
	}
	return Get(ctx, rtKey(id))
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

// Get 管理端取一条。
func Get(ctx context.Context, key string) (*Line, int) {
	list, _ := AdminList(ctx)
	for i := range list {
		if list[i].Key == key {
			return &list[i], code.Success
		}
	}
	return nil, code.ProductLineNotFound
}

// Update 改名称 / 图标 / 种类 / 排序 / 是否显示。
//
// 资源类型线：名称、图标、排序直接改在资源类型上（后台「资源类型」页看到的是同一份）；
// 种类、是否显示记在 product_line_settings。固定线：全部记在 product_line_settings。
func Update(ctx context.Context, key string, req SaveReq) (*Line, int) {
	if ret := req.validate(); ret != code.Success {
		return nil, ret
	}
	rtID, fixed, ok := ParseKey(key)
	if !ok {
		return nil, code.ProductLineNotFound
	}
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		if rtID > 0 {
			tag, err := tx.Exec(ctx, `
				UPDATE cloud_resource_types SET
				  name = COALESCE($2::text, name),
				  icon = CASE WHEN $3::text IS NULL THEN icon ELSE NULLIF($3::text, '') END,
				  sort_order = COALESCE($4::int, sort_order),
				  updated_at = NOW()
				 WHERE id = $1 AND deleted_at IS NULL`, rtID, trimPtr(req.Name), trimPtr(req.Icon), req.SortOrder)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				result = code.ProductLineNotFound
				return nil
			}
			return upsertSetting(ctx, tx, key, req.Kind, req.Visible)
		}
		// 固定线：种类固定，不接受改；其余字段第一次改时以登记时的默认值打底
		f, _ := fixedByKey(fixed)
		if req.Kind != nil && strings.TrimSpace(*req.Kind) != "" && strings.TrimSpace(*req.Kind) != fixedKindOf(f) {
			result = code.ProductLineKindInvalid
			return nil
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO product_line_settings (line_key, kind, visible, name, icon, sort_order, customized, created_at, updated_at)
			VALUES ($1, '', COALESCE($2::boolean, true), COALESCE($3::text, $6::text), COALESCE($4::text, $7::text),
			        COALESCE($5::int, $8::int), true, NOW(), NOW())
			ON CONFLICT (line_key) DO UPDATE SET
			  visible = COALESCE($2::boolean, product_line_settings.visible),
			  name = COALESCE($3::text, CASE WHEN product_line_settings.customized THEN product_line_settings.name ELSE $6::text END),
			  icon = COALESCE($4::text, CASE WHEN product_line_settings.customized THEN product_line_settings.icon ELSE $7::text END),
			  sort_order = COALESCE($5::int, CASE WHEN product_line_settings.customized THEN product_line_settings.sort_order ELSE $8::int END),
			  customized = true,
			  updated_at = NOW()`,
			fixed, req.Visible, trimPtr(req.Name), trimPtr(req.Icon), req.SortOrder, f.Title, fixedIconOf(f), f.Sort)
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: update %s: %v", key, err)
		return nil, code.ProductLineSaveFailed
	}
	if result != code.Success {
		return nil, result
	}
	return Get(ctx, key)
}

// Delete 删一条产品线 = 软删资源类型。还有商品（未删除）或实例在用时拒绝；固定线不能删。
func Delete(ctx context.Context, key string) int {
	rtID, fixed, ok := ParseKey(key)
	if !ok {
		return code.ProductLineNotFound
	}
	if fixed != "" {
		return code.ProductLineFixedUndeletable
	}
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var inUse bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM products WHERE resource_type_id = $1 AND deleted_at IS NULL)
			    OR EXISTS (SELECT 1 FROM service_instances si JOIN products p ON p.id = si.product_id
			                WHERE p.resource_type_id = $1 AND si.deleted_at IS NULL)`, rtID).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			result = code.ProductLineInUse
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE cloud_resource_types SET deleted_at = NOW() WHERE id = $1 AND deleted_at IS NULL`, rtID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			result = code.ProductLineNotFound
			return nil
		}
		_, err = tx.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, key)
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "product line: delete %s: %v", key, err)
		return code.ProductLineSaveFailed
	}
	return result
}

// KindItem / Options 管理端表单的可选项。
type KindItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Options 内置图标与可手选的面板种类。
func Options() map[string]any {
	kinds := make([]KindItem, 0, len(PanelKinds))
	for _, k := range PanelKinds {
		kinds = append(kinds, KindItem{Key: k, Label: KindLabels[k]})
	}
	return map[string]any{"icons": BuiltinIcons, "kinds": kinds}
}

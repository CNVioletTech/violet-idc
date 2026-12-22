// Package route_service 线路（后台改造第三步一期）：线路增删改查、四个开关、商品可售范围、
// 选购页「地域 → 可用区 → 线路」、接入点影响面里的线路，以及两个迁移小工具（商业版，tools_pro.go）。
//
// 边界（改之前先看任务单）：
//   - 开通位置不变：线路只决定「能不能买、买的是哪条」，开通仍按商品开通参数走；
//   - 下单 / 续费 / 升级 / 出账里的判定不在本包：在 biz/service/route_policy（下单链路只依赖那个小包）；
//   - 版本归属统一问 edition.RouteHas（pkg/edition/route.go），这里不各自判断。
//
// 命名：代码里线路一律叫 route，line 已经指「业务线」（productline_service、line_key）。
package route_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgconn"
)

// Fail 业务失败：错误码 + 可选的具体原因（接在文案后面）。
type Fail = route_policy.Fail

func fail(c int) *Fail                 { return &Fail{Code: c} }
func failDetail(c int, d string) *Fail { return &Fail{Code: c, Detail: clip(d, 280)} }

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// RouteView 管理端看到的一条线路。
type RouteView struct {
	ID         int64  `json:"id"`
	ZoneID     int64  `json:"zone_id"`
	ZoneName   string `json:"zone_name"`
	RegionID   int64  `json:"region_id"`
	RegionName string `json:"region_name"`
	Name       string `json:"name"`
	Code       string `json:"code"`
	Subtitle   string `json:"subtitle"`
	// BusinessLines 适用业务线 line_key，空数组 = 全部
	BusinessLines  []string          `json:"business_lines"`
	UpstreamParams map[string]string `json:"upstream_params"`
	UpstreamLabels map[string]string `json:"upstream_labels"`
	ShowFront      bool              `json:"show_front"`
	AllowNew       bool              `json:"allow_new"`
	AllowUpgrade   bool              `json:"allow_upgrade"`
	AllowRenew     bool              `json:"allow_renew"`
	// Visibility 0 不限 / 1 仅会员 / 2 仅代理商
	Visibility int16 `json:"visibility"`
	// VisibilityEffective 本构建里这个可见范围是否生效（社区版里库里留着的 1 / 2 为 false：谁都看不到）
	VisibilityEffective bool `json:"visibility_effective"`
	// RetainDays 停机后保留天数，null = 跟随全站
	RetainDays *int32 `json:"retain_days"`
	SortOrder  int32  `json:"sort_order"`
	// Status 1 启用 / 2 停用
	Status int16 `json:"status"`

	// 可用区当前状态（只读，供列表提示「可用区维护中 / 售罄」）
	ZoneStatus        int16  `json:"zone_status"`
	RegionStatus      int16  `json:"region_status"`
	ZoneStorefront    string `json:"zone_storefront_status"`
	ZoneEndpointID    int64  `json:"zone_endpoint_id"`
	ZoneEndpointTitle string `json:"zone_endpoint_title"`

	// ProductCount 勾了这条线路的商品数；ActiveInstances 归在这条线路上、还没终止的实例数
	ProductCount    int64  `json:"product_count"`
	ActiveInstances int64  `json:"active_instances"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// Capabilities 本构建里线路的哪些功能有（前端据此隐藏「仅会员 / 仅代理商」与迁移小工具）。
type Capabilities struct {
	VisibilityMember bool `json:"visibility_member"`
	VisibilityAgent  bool `json:"visibility_agent"`
	MigrateTools     bool `json:"migrate_tools"`
	RetainDays       bool `json:"retain_days"`
}

// Globals 列表页顶部要显示的全站值。
type Globals struct {
	// RetainDays 全站的停机保留天数（系统配置 billing.retain_days，没配用环境变量，默认 7）
	RetainDays int `json:"retain_days"`
}

// CurrentCapabilities 本构建的线路功能。
func CurrentCapabilities() Capabilities {
	return Capabilities{
		VisibilityMember: edition.RouteHas(edition.RouteVisibilityMember),
		VisibilityAgent:  edition.RouteHas(edition.RouteVisibilityAgent),
		MigrateTools:     edition.RouteHas(edition.RouteMigrateTools),
		RetainDays:       edition.RouteHas(edition.RouteRetainDays),
	}
}

// GlobalRetainDays 全站保留天数（与出账引擎同一口径：config 表优先，否则环境变量）。
func GlobalRetainDays(ctx context.Context) int {
	days := 7
	if globals.Cfg != nil {
		days = globals.Cfg.Billing.RetainDays
	}
	if !dbReady() {
		return days
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT value FROM config WHERE key = 'billing.retain_days'`).Scan(&v); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
			days = n
		}
	}
	return days
}

// GlobalGraceDays 全站欠费宽限天数（与出账引擎同一口径：config 表优先，否则环境变量）。线路影响面预估欠费终止时用
// （管理员 / 流量暂停的机器欠费后先算宽限期再算保留期，见 repo.OverdueRetainFromSQL）。
func GlobalGraceDays(ctx context.Context) int {
	days := 3
	if globals.Cfg != nil {
		days = globals.Cfg.Billing.GraceDays
	}
	if !dbReady() {
		return days
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT value FROM config WHERE key = 'billing.grace_days'`).Scan(&v); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
			days = n
		}
	}
	return days
}

// CurrentGlobals 全站值。
func CurrentGlobals(ctx context.Context) Globals { return Globals{RetainDays: GlobalRetainDays(ctx)} }

func viewOf(in *route_policy.Info) RouteView {
	return RouteView{
		ID: in.ID, ZoneID: in.ZoneID, ZoneName: in.ZoneName, RegionID: in.RegionID, RegionName: in.RegionName,
		Name: in.Name, Code: in.Code, Subtitle: in.Subtitle,
		BusinessLines: in.BusinessLines, UpstreamParams: in.UpstreamParams, UpstreamLabels: in.UpstreamLabels,
		ShowFront: in.ShowFront, AllowNew: in.AllowNew, AllowUpgrade: in.AllowUpgrade, AllowRenew: in.AllowRenew,
		Visibility: in.Visibility, VisibilityEffective: visibilityEffective(in.Visibility),
		RetainDays: in.RetainDays, SortOrder: in.SortOrder, Status: in.Status,
		ZoneStatus: in.ZoneStatus, RegionStatus: in.RegionStatus, ZoneStorefront: in.ZoneStorefront,
		ZoneEndpointID: in.ZoneEndpointID, ZoneEndpointTitle: in.ZoneEndpointTitle,
	}
}

func visibilityEffective(v int16) bool {
	switch v {
	case entity.RouteVisibleAll:
		return true
	case entity.RouteVisibleMember:
		return edition.RouteHas(edition.RouteVisibilityMember)
	case entity.RouteVisibleReseller:
		return edition.RouteHas(edition.RouteVisibilityAgent)
	}
	return false
}

// ListFilter 列表筛选。
type ListFilter struct {
	ZoneID       int64
	RegionID     int64
	BusinessLine string // 只列适用这条业务线的（含「全部业务线」的线路）
	Status       int16
	Keyword      string
	Page, Limit  int
}

// List 线路列表（分页）。
func List(ctx context.Context, f ListFilter) ([]RouteView, int64, *Fail) {
	if !dbReady() {
		return nil, 0, fail(code.SystemError)
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.Limit <= 0 {
		f.Limit = 20
	}
	if f.Limit > 200 {
		f.Limit = 200
	}
	where := []string{"r.deleted_at IS NULL"}
	args := []any{}
	// add 追加一个条件：cond 里的 {} 换成这个参数的占位符（同一个参数可以出现多次）
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "{}", "$"+strconv.Itoa(len(args))))
	}
	if f.ZoneID > 0 {
		add("r.zone_id = {}", f.ZoneID)
	}
	if f.RegionID > 0 {
		add("r.zone_id IN (SELECT id FROM resource_domains WHERE parent_id = {})", f.RegionID)
	}
	if bl := strings.TrimSpace(f.BusinessLine); bl != "" {
		add("(r.business_lines = '[]'::jsonb OR r.business_lines @> jsonb_build_array({}::text))", bl)
	}
	if f.Status > 0 {
		add("r.status = {}", f.Status)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		add("(r.name ILIKE {} OR r.code ILIKE {} OR r.subtitle ILIKE {})", "%"+kw+"%")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM routes r WHERE `+cond, args...).Scan(&total); err != nil {
		if route_policy.IsUndefinedTable(err) {
			return []RouteView{}, 0, nil
		}
		hlog.CtxErrorf(ctx, "route: 列表计数失败: %v", err)
		return nil, 0, fail(code.SystemError)
	}
	args = append(args, f.Limit, (f.Page-1)*f.Limit)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT r.id FROM routes r
		LEFT JOIN resource_domains z ON z.id = r.zone_id
		WHERE `+cond+` ORDER BY COALESCE(z.parent_id, 0), r.zone_id, r.sort_order, r.id
		LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "route: 列表查询失败: %v", err)
		return nil, 0, fail(code.SystemError)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	infos := route_policy.LoadMany(ctx, ids)
	counts := usageCounts(ctx, ids)
	ts := timesOf(ctx, ids)
	out := make([]RouteView, 0, len(ids))
	for _, id := range ids {
		in := infos[id]
		if in == nil {
			continue
		}
		v := viewOf(in)
		v.ProductCount, v.ActiveInstances = counts[id][0], counts[id][1]
		v.CreatedAt, v.UpdatedAt = ts[id][0], ts[id][1]
		out = append(out, v)
	}
	return out, total, nil
}

// usageCounts 每条线路：勾了它的（没删的）商品数、归在它上面没终止的实例数。
func usageCounts(ctx context.Context, ids []int64) map[int64][2]int64 {
	out := map[int64][2]int64{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT r.id,
		       (SELECT COUNT(*) FROM product_routes pr JOIN products p ON p.id = pr.product_id AND p.deleted_at IS NULL
		         WHERE pr.route_id = r.id),
		       (SELECT COUNT(*) FROM service_instance_routes sir JOIN service_instances si ON si.id = sir.service_instance_id
		         WHERE sir.route_id = r.id AND si.deleted_at IS NULL AND si.status <> 4)
		  FROM routes r WHERE r.id = ANY($1)`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "route: 统计线路引用失败: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, p, i int64
		if rows.Scan(&id, &p, &i) == nil {
			out[id] = [2]int64{p, i}
		}
	}
	return out
}

// timesOf 创建 / 更新时间（YYYY-MM-DD HH:mm:ss，服务器时区）。
func timesOf(ctx context.Context, ids []int64) map[int64][2]string {
	out := map[int64][2]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'),
		to_char(updated_at, 'YYYY-MM-DD HH24:MI:SS') FROM routes WHERE id = ANY($1)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var c, u string
		if rows.Scan(&id, &c, &u) == nil {
			out[id] = [2]string{c, u}
		}
	}
	return out
}

// Get 线路详情（已删除的按不存在）。
func Get(ctx context.Context, id int64) (*RouteView, *Fail) {
	in, err := route_policy.Load(ctx, id)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if in == nil || in.Deleted {
		return nil, fail(code.RouteNotFound)
	}
	v := viewOf(in)
	c := usageCounts(ctx, []int64{id})[id]
	v.ProductCount, v.ActiveInstances = c[0], c[1]
	t := timesOf(ctx, []int64{id})[id]
	v.CreatedAt, v.UpdatedAt = t[0], t[1]
	return &v, nil
}

// NullableInt 区分「没传」「传了 null」「传了数」的整数（保留天数：null = 跟随全站）。
type NullableInt struct {
	Set   bool
	Valid bool
	Value int32
}

// UnmarshalJSON 实现 json.Unmarshaler（sonic 同样认）。
func (n *NullableInt) UnmarshalJSON(b []byte) error {
	n.Set = true
	s := strings.TrimSpace(string(b))
	if s == "null" || s == `""` {
		n.Valid = false
		return nil
	}
	s = strings.Trim(s, `"`)
	v, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return err
	}
	n.Valid, n.Value = true, int32(v)
	return nil
}

// Input 新建 / 修改线路。修改时没传的字段不改。
type Input struct {
	ZoneID         *int64             `json:"zone_id"`
	Name           *string            `json:"name"`
	Code           *string            `json:"code"`
	Subtitle       *string            `json:"subtitle"`
	BusinessLines  *[]string          `json:"business_lines"`
	UpstreamParams *map[string]string `json:"upstream_params"`
	UpstreamLabels *map[string]string `json:"upstream_labels"`
	ShowFront      *bool              `json:"show_front"`
	AllowNew       *bool              `json:"allow_new"`
	AllowUpgrade   *bool              `json:"allow_upgrade"`
	AllowRenew     *bool              `json:"allow_renew"`
	Visibility     *int16             `json:"visibility"`
	RetainDays     NullableInt        `json:"retain_days"`
	SortOrder      *int32             `json:"sort_order"`
	Status         *int16             `json:"status"`
}

// row 写库用的完整一行。
type row struct {
	ZoneID                                   int64
	Name, Code, Subtitle                     string
	BusinessLines                            []string
	UpstreamParams, UpstreamLabels           map[string]string
	ShowFront, AllowNew, AllowUpgrade, Renew bool
	Visibility                               int16
	RetainDays                               *int32
	SortOrder                                int32
	Status                                   int16
}

var upstreamKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// zoneOK 可用区存在、没删、是「有上级的行」（与第二步同一个判定，不看 type）。
func zoneOK(ctx context.Context, id int64) bool {
	if id <= 0 {
		return false
	}
	var parent int64
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(parent_id, 0) FROM resource_domains WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&parent)
	return err == nil && parent > 0
}

// validLineKeys 现在有的业务线 key（内置、自建、固定线）。
func validLineKeys(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	for _, l := range productline_service.AdminList(ctx) {
		out[l.Key] = true
	}
	for _, b := range productline_service.BuiltinLines {
		out[b.Key] = true
	}
	return out
}

// apply 把输入并到 r 上并校验。
func apply(ctx context.Context, r *row, in Input, creating bool) *Fail {
	if in.ZoneID != nil {
		if !zoneOK(ctx, *in.ZoneID) {
			return fail(code.RouteZoneInvalid)
		}
		r.ZoneID = *in.ZoneID
	} else if creating {
		return fail(code.RouteZoneInvalid)
	}
	if in.Name != nil {
		r.Name = strings.TrimSpace(*in.Name)
	}
	if r.Name == "" {
		return fail(code.RouteNameRequired)
	}
	if utf8.RuneCountInString(r.Name) > 64 {
		return failDetail(code.RouteInvalidRequest, "名称不能超过 64 个字")
	}
	if in.Code != nil {
		r.Code = strings.TrimSpace(*in.Code)
	}
	if r.Code == "" {
		r.Code = newCode()
	}
	if len(r.Code) > 64 || strings.Contains(r.Code, "~") {
		return failDetail(code.RouteInvalidRequest, "编码不能超过 64 个字符，也不能含「~」")
	}
	if in.Subtitle != nil {
		r.Subtitle = strings.TrimSpace(*in.Subtitle)
		if utf8.RuneCountInString(r.Subtitle) > 255 {
			return failDetail(code.RouteInvalidRequest, "副标题不能超过 255 个字")
		}
	}
	if in.BusinessLines != nil {
		valid := validLineKeys(ctx)
		seen := map[string]bool{}
		lines := []string{}
		for _, k := range *in.BusinessLines {
			k = strings.TrimSpace(k)
			if k == "" || seen[k] {
				continue
			}
			if !valid[k] {
				return failDetail(code.RouteBusinessLineInvalid, k)
			}
			seen[k] = true
			lines = append(lines, k)
		}
		sort.Strings(lines)
		r.BusinessLines = lines
	}
	if r.BusinessLines == nil {
		r.BusinessLines = []string{}
	}
	if in.UpstreamParams != nil {
		params := map[string]string{}
		if len(*in.UpstreamParams) > 20 {
			return failDetail(code.RouteUpstreamInvalid, "最多 20 个参数")
		}
		for k, v := range *in.UpstreamParams {
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if !upstreamKeyRe.MatchString(k) {
				return failDetail(code.RouteUpstreamInvalid, "参数名「"+clip(k, 40)+"」只能是小写字母开头的小写字母、数字、下划线")
			}
			if utf8.RuneCountInString(v) > 255 {
				return failDetail(code.RouteUpstreamInvalid, "参数「"+k+"」的值太长")
			}
			if v != "" {
				params[k] = v
			}
		}
		r.UpstreamParams = params
	}
	if r.UpstreamParams == nil {
		r.UpstreamParams = map[string]string{}
	}
	if in.UpstreamLabels != nil {
		r.UpstreamLabels = map[string]string{}
		for k, v := range *in.UpstreamLabels {
			if _, ok := r.UpstreamParams[k]; ok {
				r.UpstreamLabels[k] = clip(v, 128)
			}
		}
	} else if r.UpstreamLabels != nil {
		// 参数删了的键，名称快照一起去掉
		for k := range r.UpstreamLabels {
			if _, ok := r.UpstreamParams[k]; !ok {
				delete(r.UpstreamLabels, k)
			}
		}
	}
	if r.UpstreamLabels == nil {
		r.UpstreamLabels = map[string]string{}
	}
	if in.ShowFront != nil {
		r.ShowFront = *in.ShowFront
	}
	if in.AllowNew != nil {
		r.AllowNew = *in.AllowNew
	}
	if in.AllowUpgrade != nil {
		r.AllowUpgrade = *in.AllowUpgrade
	}
	if in.AllowRenew != nil {
		r.Renew = *in.AllowRenew
	}
	if in.Visibility != nil {
		switch *in.Visibility {
		case entity.RouteVisibleAll:
		case entity.RouteVisibleMember:
			if !edition.RouteHas(edition.RouteVisibilityMember) {
				return fail(code.RouteVisibilityUnsupported)
			}
		case entity.RouteVisibleReseller:
			if !edition.RouteHas(edition.RouteVisibilityAgent) {
				return fail(code.RouteVisibilityUnsupported)
			}
		default:
			return fail(code.RouteVisibilityInvalid)
		}
		r.Visibility = *in.Visibility
	}
	if in.RetainDays.Set {
		if !in.RetainDays.Valid {
			r.RetainDays = nil
		} else {
			if in.RetainDays.Value < 1 || in.RetainDays.Value > 365 {
				return fail(code.RouteRetainDaysInvalid)
			}
			v := in.RetainDays.Value
			r.RetainDays = &v
		}
	}
	if in.SortOrder != nil {
		r.SortOrder = *in.SortOrder
	}
	if in.Status != nil {
		if *in.Status != entity.RouteStatusEnabled && *in.Status != entity.RouteStatusDisabled {
			return fail(code.RouteStatusInvalid)
		}
		r.Status = *in.Status
	}
	return nil
}

func newCode() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "route-" + hex.EncodeToString(b)
}

func jsonText(v any) string {
	s, err := sonic.MarshalString(v)
	if err != nil {
		return "null"
	}
	return s
}

// Create 新建线路，返回 id。四个开关默认全开，可见范围默认不限，状态默认启用。
func Create(ctx context.Context, in Input) (int64, *Fail) {
	if !dbReady() {
		return 0, fail(code.SystemError)
	}
	r := &row{ShowFront: true, AllowNew: true, AllowUpgrade: true, Renew: true, Status: entity.RouteStatusEnabled}
	if f := apply(ctx, r, in, true); f != nil {
		return 0, f
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO routes (zone_id, name, code, subtitle, business_lines, upstream_params, upstream_labels,
		                    show_front, allow_new, allow_upgrade, allow_renew, visibility, retain_days, sort_order, status)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7::jsonb, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING id`,
		r.ZoneID, r.Name, r.Code, r.Subtitle, jsonText(r.BusinessLines), jsonText(r.UpstreamParams), jsonText(r.UpstreamLabels),
		r.ShowFront, r.AllowNew, r.AllowUpgrade, r.Renew, r.Visibility, r.RetainDays, r.SortOrder, r.Status).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, fail(code.RouteCodeExists)
		}
		hlog.CtxErrorf(ctx, "route: 新建失败: %v", err)
		return 0, fail(code.RouteSaveFailed)
	}
	return id, nil
}

func rowOf(in *route_policy.Info) *row {
	labels := map[string]string{}
	for k, v := range in.UpstreamLabels {
		labels[k] = v
	}
	params := map[string]string{}
	for k, v := range in.UpstreamParams {
		params[k] = v
	}
	return &row{ZoneID: in.ZoneID, Name: in.Name, Code: in.Code, Subtitle: in.Subtitle,
		BusinessLines: append([]string{}, in.BusinessLines...), UpstreamParams: params, UpstreamLabels: labels,
		ShowFront: in.ShowFront, AllowNew: in.AllowNew, AllowUpgrade: in.AllowUpgrade, Renew: in.AllowRenew,
		Visibility: in.Visibility, RetainDays: in.RetainDays, SortOrder: in.SortOrder, Status: in.Status}
}

// Update 修改线路（没传的字段不改）。换了可用区、业务线或上游参数时，重查勾了它的每个商品，
// 有商品因此不再满足一期的开通位置限制就整单拒绝（说明是哪个商品、为什么）。
func Update(ctx context.Context, id int64, in Input) *Fail {
	_, f := UpdateWithImpact(ctx, id, in)
	return f
}

// UpdateWithImpact 同 Update，保存成功后另外返回这次修改的影响面（只是提示，不拦，见 change_impact.go）。
func UpdateWithImpact(ctx context.Context, id int64, in Input) (*ChangeImpact, *Fail) {
	cur, r, f := prepareUpdate(ctx, id, in)
	if f != nil {
		return nil, f
	}
	if f := saveUpdate(ctx, id, r); f != nil {
		return nil, f
	}
	return impactOf(ctx, id, cur, r.UpstreamParams, r.RetainDays, r.Renew), nil
}

// prepareUpdate 读出现在的线路、并上输入、做全部校验（不写库）。
func prepareUpdate(ctx context.Context, id int64, in Input) (*route_policy.Info, *row, *Fail) {
	cur, err := route_policy.Load(ctx, id)
	if err != nil {
		return nil, nil, fail(code.SystemError)
	}
	if cur == nil || cur.Deleted {
		return nil, nil, fail(code.RouteNotFound)
	}
	r := rowOf(cur)
	if f := apply(ctx, r, in, false); f != nil {
		return nil, nil, f
	}
	if r.ZoneID != cur.ZoneID || in.BusinessLines != nil || in.UpstreamParams != nil {
		if f := recheckProducts(ctx, id, r); f != nil {
			return nil, nil, f
		}
	}
	return cur, r, nil
}

func saveUpdate(ctx context.Context, id int64, r *row) *Fail {
	var err error
	_, err = globals.DB.Pool.Exec(ctx, `
		UPDATE routes SET zone_id = $2, name = $3, code = $4, subtitle = $5, business_lines = $6::jsonb,
		       upstream_params = $7::jsonb, upstream_labels = $8::jsonb, show_front = $9, allow_new = $10,
		       allow_upgrade = $11, allow_renew = $12, visibility = $13, retain_days = $14, sort_order = $15,
		       status = $16, updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL`,
		id, r.ZoneID, r.Name, r.Code, r.Subtitle, jsonText(r.BusinessLines), jsonText(r.UpstreamParams), jsonText(r.UpstreamLabels),
		r.ShowFront, r.AllowNew, r.AllowUpgrade, r.Renew, r.Visibility, r.RetainDays, r.SortOrder, r.Status)
	if err != nil {
		if isUniqueViolation(err) {
			return fail(code.RouteCodeExists)
		}
		hlog.CtxErrorf(ctx, "route: 修改 %d 失败: %v", id, err)
		return fail(code.RouteSaveFailed)
	}
	return nil
}

// recheckProducts 线路改了可用区 / 业务线 / 上游参数后，勾了它的商品是否仍满足限制。
func recheckProducts(ctx context.Context, routeID int64, next *row) *Fail {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT pr.product_id FROM product_routes pr JOIN products p ON p.id = pr.product_id AND p.deleted_at IS NULL
		 WHERE pr.route_id = $1 ORDER BY pr.product_id`, routeID)
	if err != nil {
		return fail(code.SystemError)
	}
	var pids []int64
	for rows.Next() {
		var p int64
		if rows.Scan(&p) == nil {
			pids = append(pids, p)
		}
	}
	rows.Close()
	if len(pids) == 0 {
		return nil
	}
	// 新的可用区的信息（接入点、名称）
	var zoneName, epTitle string
	var zoneEP int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(z.name, ''), COALESCE(zs.endpoint_id, 0), COALESCE(pe.title, '')
		  FROM resource_domains z LEFT JOIN zone_settings zs ON zs.zone_id = z.id
		  LEFT JOIN provisioner_endpoints pe ON pe.id = zs.endpoint_id WHERE z.id = $1`, next.ZoneID).
		Scan(&zoneName, &zoneEP, &epTitle)
	var problems []string
	for _, pid := range pids {
		pc, routes, _, err := route_policy.ScopeNow(ctx, pid)
		if err != nil || pc == nil {
			return fail(code.SystemError)
		}
		// 先看改之前这个商品是不是本来就满足（本来就不满足的，不因为这次修改拦管理员）
		before := route_policy.CheckScope(pc, routes)
		for _, x := range routes {
			if x.ID == routeID {
				x.ZoneID, x.ZoneName, x.ZoneEndpointID, x.ZoneEndpointTitle = next.ZoneID, zoneName, zoneEP, epTitle
				x.BusinessLines, x.UpstreamParams = next.BusinessLines, next.UpstreamParams
			}
		}
		after := route_policy.CheckScope(pc, routes)
		if !after.OK && !(!before.OK && sameFailures(before, after)) {
			names := map[int64]string{}
			for _, x := range routes {
				names[x.ID] = x.Name
			}
			problems = append(problems, "商品「"+pc.Name+"」："+after.Reasons(names))
		}
	}
	if len(problems) > 0 {
		return failDetail(code.RouteZoneChangeConflict, strings.Join(problems, "；"))
	}
	return nil
}

func sameFailures(a, b *route_policy.ScopeResult) bool {
	bad := func(s *route_policy.ScopeResult) map[int64]bool {
		m := map[int64]bool{}
		for _, c := range s.Checks {
			if !c.OK {
				m[c.RouteID] = true
			}
		}
		return m
	}
	ma, mb := bad(a), bad(b)
	for id := range mb {
		if !ma[id] {
			return false
		}
	}
	return true
}

// SwitchesInput 快捷修改四个开关与状态（列表上的开关列）。没传的不改。
type SwitchesInput struct {
	ShowFront    *bool  `json:"show_front"`
	AllowNew     *bool  `json:"allow_new"`
	AllowUpgrade *bool  `json:"allow_upgrade"`
	AllowRenew   *bool  `json:"allow_renew"`
	Status       *int16 `json:"status"`
}

// SetSwitches 只改开关与状态，不动其它字段（单独授权：能拨开关 ≠ 能改线路）。
func SetSwitches(ctx context.Context, id int64, in SwitchesInput) *Fail {
	_, f := SetSwitchesWithImpact(ctx, id, in)
	return f
}

// SetSwitchesWithImpact 同 SetSwitches，保存成功后另外返回影响面（关「续费」时有多少台实例受影响；只是提示，不拦）。
func SetSwitchesWithImpact(ctx context.Context, id int64, in SwitchesInput) (*ChangeImpact, *Fail) {
	// 改之前的样子（算影响面用）；读不到不影响保存
	before, _ := route_policy.Load(ctx, id)
	if f := setSwitches(ctx, id, in); f != nil {
		return nil, f
	}
	if before == nil {
		return &ChangeImpact{Notices: []string{}}, nil
	}
	renew := before.AllowRenew
	if in.AllowRenew != nil {
		renew = *in.AllowRenew
	}
	return impactOf(ctx, id, before, before.UpstreamParams, before.RetainDays, renew), nil
}

func setSwitches(ctx context.Context, id int64, in SwitchesInput) *Fail {
	if in.Status != nil && *in.Status != entity.RouteStatusEnabled && *in.Status != entity.RouteStatusDisabled {
		return fail(code.RouteStatusInvalid)
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE routes SET show_front = COALESCE($2, show_front), allow_new = COALESCE($3, allow_new),
		       allow_upgrade = COALESCE($4, allow_upgrade), allow_renew = COALESCE($5, allow_renew),
		       status = COALESCE($6, status), updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL`, id, in.ShowFront, in.AllowNew, in.AllowUpgrade, in.AllowRenew, in.Status)
	if err != nil {
		if route_policy.IsUndefinedTable(err) {
			return fail(code.RouteNotFound)
		}
		hlog.CtxErrorf(ctx, "route: 修改开关 %d 失败: %v", id, err)
		return fail(code.RouteSaveFailed)
	}
	if tag.RowsAffected() == 0 {
		return fail(code.RouteNotFound)
	}
	return nil
}

// Delete 删除线路（软删，编码改成 code~id 腾出来）。还有未终止的实例、或被没删的商品勾着时拒绝。
func Delete(ctx context.Context, id int64) *Fail {
	cur, err := route_policy.Load(ctx, id)
	if err != nil {
		return fail(code.SystemError)
	}
	if cur == nil || cur.Deleted {
		return fail(code.RouteNotFound)
	}
	c := usageCounts(ctx, []int64{id})[id]
	if c[0] > 0 || c[1] > 0 {
		return failDetail(code.RouteInUse, "勾选它的商品 "+strconv.FormatInt(c[0], 10)+" 个、未终止的实例 "+strconv.FormatInt(c[1], 10)+" 台")
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return fail(code.RouteSaveFailed)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE routes SET deleted_at = NOW(), code = code || '~' || id::text, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, id); err != nil {
		return fail(code.RouteSaveFailed)
	}
	// 已删除商品上残留的勾选一起清掉
	if _, err := tx.Exec(ctx, `DELETE FROM product_routes WHERE route_id = $1`, id); err != nil {
		return fail(code.RouteSaveFailed)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(code.RouteSaveFailed)
	}
	return nil
}

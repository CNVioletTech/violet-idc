package delivery_service

// 地域与可用区。
//
// 复用 resource_domains 这张表（不改列、不迁移老数据）：
//   - 地域 = 没有上级的行（parent_id 为空 / 0）；
//   - 可用区 = 挂在某个上级下面的行。老数据里子级的 type 也是 region（旧建表接口写死的），
//     照样按可用区管理，type 不动；新建的地域 type=region，新建的可用区 type=zone。
//
// 可用区的「去哪开通」「这里的规矩」存在 zone_settings（主键 = resource_domains.id）。
// 这一步绑定的接入点和上游位置只录入和展示，开通仍按商品的开通参数走。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Compliance 可用区三项合规设置与生效结果。
type Compliance struct {
	RealName    zone_policy.Item `json:"realname"`
	ICP         zone_policy.Item `json:"icp"`
	IPWhitelist zone_policy.Item `json:"ip_whitelist"`
}

// ZoneInfo 管理端可用区。
type ZoneInfo struct {
	ID         int64  `json:"id"`
	RegionID   int64  `json:"region_id"`
	RegionName string `json:"region_name"`
	Name       string `json:"name"`
	Code       string `json:"code"`
	// Type resource_domains.type 原值（老数据是 region，新建的是 zone），只展示
	Type string `json:"type"`
	// Status resource_domains.status：1可用 2维护 3下线（与旧资源域接口同一个字段）
	Status    int16 `json:"status"`
	SortOrder int   `json:"sort_order"`

	EndpointID     int64           `json:"endpoint_id"`
	EndpointTitle  string          `json:"endpoint_title"`
	EndpointPlugin string          `json:"endpoint_plugin"`
	EndpointHealth *EndpointHealth `json:"endpoint_health"`
	// UpstreamParams 上游位置：插件参数键 → 值（键见接入点「上游位置候选」接口的 fields）
	UpstreamParams map[string]string `json:"upstream_params"`
	// UpstreamLabels 同样的键 → 名称快照
	UpstreamLabels map[string]string `json:"upstream_labels"`

	Address          string     `json:"address"`
	StorefrontStatus string     `json:"storefront_status"`
	MaxPurchaseYears int        `json:"max_purchase_years"`
	Compliance       Compliance `json:"compliance"`

	ImageCount int64  `json:"image_count"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

// RegionInfo 管理端地域（带下面的可用区）。
type RegionInfo struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Code      string     `json:"code"`
	Type      string     `json:"type"`
	Country   string     `json:"country"`
	City      string     `json:"city"`
	Status    int16      `json:"status"`
	SortOrder int        `json:"sort_order"`
	Zones     []ZoneInfo `json:"zones"`
	CreatedAt string     `json:"created_at"`
	UpdatedAt string     `json:"updated_at"`
}

// GlobalCompliance 全站合规开关 + 实名检查是否在本构建生效。
type GlobalCompliance struct {
	zone_policy.Globals
	// RealNameGateEnabled 下单实名检查在本构建是否生效（社区版为 false：可以设置，但不会拦）
	RealNameGateEnabled bool `json:"realname_gate_enabled"`
}

func readGlobal(ctx context.Context) GlobalCompliance {
	return GlobalCompliance{Globals: zone_policy.ReadGlobals(ctx), RealNameGateEnabled: zone_policy.RealNameGateEnabled()}
}

// domainRow resource_domains 一行（只取这里用到的列）。
type domainRow struct {
	ID        int64
	ParentID  int64
	Code      string
	Name      string
	Type      string
	Country   string
	City      string
	Status    int16
	SortOrder int
	CreatedAt pgtype.Timestamptz
	UpdatedAt pgtype.Timestamptz
}

const domainCols = `id, COALESCE(parent_id, 0), code, name, type, COALESCE(country, ''), COALESCE(city, ''),
	status, sort_order, created_at, updated_at`

func scanDomain(row pgx.Row) (*domainRow, error) {
	var d domainRow
	if err := row.Scan(&d.ID, &d.ParentID, &d.Code, &d.Name, &d.Type, &d.Country, &d.City,
		&d.Status, &d.SortOrder, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return nil, err
	}
	return &d, nil
}

func loadDomain(ctx context.Context, id int64) (*domainRow, error) {
	return scanDomain(globals.DB.Pool.QueryRow(ctx,
		`SELECT `+domainCols+` FROM resource_domains WHERE id = $1 AND deleted_at IS NULL`, id))
}

func allDomains(ctx context.Context) ([]*domainRow, error) {
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT `+domainCols+` FROM resource_domains WHERE deleted_at IS NULL ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domainRow
	for rows.Next() {
		d, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func zoneSettingsMap(ctx context.Context, ids []int64) map[int64]*entity.ZoneSetting {
	out := map[int64]*entity.ZoneSetting{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT zone_id, endpoint_id, upstream_params, upstream_labels,
		       address, storefront_status, max_purchase_years, realname_policy, icp_policy, ip_whitelist_policy
		  FROM zone_settings WHERE zone_id = ANY($1)`, ids)
	if err != nil {
		if !isUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "delivery: 读可用区设置失败: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s entity.ZoneSetting
		if rows.Scan(&s.ZoneId, &s.EndpointId, &s.UpstreamParams, &s.UpstreamLabels, &s.Address, &s.StorefrontStatus,
			&s.MaxPurchaseYears, &s.RealnamePolicy, &s.IcpPolicy, &s.IpWhitelistPolicy) == nil {
			out[s.ZoneId] = &s
		}
	}
	return out
}

func defaultSetting(zoneID int64) *entity.ZoneSetting {
	return &entity.ZoneSetting{ZoneId: zoneID, StorefrontStatus: entity.ZoneStorefrontVisible,
		UpstreamParams: map[string]string{}, UpstreamLabels: map[string]string{},
		RealnamePolicy: entity.ZonePolicyInherit, IcpPolicy: entity.ZonePolicyInherit, IpWhitelistPolicy: entity.ZonePolicyInherit}
}

// buildZones 把一批可用区行拼成 ZoneInfo（设置、接入点、镜像数、合规结论）。
func buildZones(ctx context.Context, zones []*domainRow, byID map[int64]*domainRow, g GlobalCompliance) []ZoneInfo {
	ids := make([]int64, 0, len(zones))
	for _, z := range zones {
		ids = append(ids, z.ID)
	}
	settings := zoneSettingsMap(ctx, ids)
	epIDs := []int64{}
	for _, s := range settings {
		if s.EndpointId > 0 {
			epIDs = append(epIDs, s.EndpointId)
		}
	}
	type epInfo struct{ title, plugin string }
	eps := map[int64]epInfo{}
	if len(epIDs) > 0 {
		if rows, err := globals.DB.Pool.Query(ctx, `SELECT id, title, plugin_name FROM provisioner_endpoints WHERE id = ANY($1)`, epIDs); err == nil {
			for rows.Next() {
				var (
					id   int64
					info epInfo
				)
				if rows.Scan(&id, &info.title, &info.plugin) == nil {
					eps[id] = info
				}
			}
			rows.Close()
		}
	}
	var health map[int64]*EndpointHealth
	if len(epIDs) > 0 && edition.DeliveryHas(edition.DeliveryEndpointProbe) {
		health = healthFor(ctx, epIDs)
	}
	imgCount := map[int64]int64{}
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT zone_id, COUNT(*) FROM os_image_zones WHERE zone_id = ANY($1) GROUP BY zone_id`, ids); err == nil {
		for rows.Next() {
			var (
				id int64
				n  int64
			)
			if rows.Scan(&id, &n) == nil {
				imgCount[id] = n
			}
		}
		rows.Close()
	}
	out := make([]ZoneInfo, 0, len(zones))
	for _, z := range zones {
		s := settings[z.ID]
		if s == nil {
			s = defaultSetting(z.ID)
		}
		zi := ZoneInfo{
			ID: z.ID, RegionID: z.ParentID, Name: z.Name, Code: z.Code, Type: z.Type, Status: z.Status,
			SortOrder: z.SortOrder, EndpointID: s.EndpointId,
			UpstreamParams: nonNilMap(s.UpstreamParams), UpstreamLabels: nonNilMap(s.UpstreamLabels),
			Address: s.Address, StorefrontStatus: s.StorefrontStatus, MaxPurchaseYears: s.MaxPurchaseYears,
			Compliance: Compliance{
				RealName:    zone_policy.Resolve(s.RealnamePolicy, g.RealName),
				ICP:         zone_policy.Resolve(s.IcpPolicy, g.ICP),
				IPWhitelist: zone_policy.Resolve(s.IpWhitelistPolicy, g.IPWhitelist),
			},
			ImageCount: imgCount[z.ID],
			CreatedAt:  fmtTime(z.CreatedAt), UpdatedAt: fmtTime(z.UpdatedAt),
		}
		if p := byID[z.ParentID]; p != nil {
			zi.RegionName = p.Name
		}
		if e, ok := eps[s.EndpointId]; ok {
			zi.EndpointTitle, zi.EndpointPlugin = e.title, e.plugin
		}
		if health != nil {
			zi.EndpointHealth = health[s.EndpointId]
		}
		out = append(out, zi)
	}
	return out
}

// ListRegions 地域树：每个地域带它下面的可用区，外加全站合规开关。
func ListRegions(ctx context.Context) ([]RegionInfo, GlobalCompliance, *Fail) {
	g := readGlobal(ctx)
	all, err := allDomains(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 读地域失败: %v", err)
		return nil, g, fail(code.SystemError)
	}
	byID := map[int64]*domainRow{}
	for _, d := range all {
		byID[d.ID] = d
	}
	var zones []*domainRow
	for _, d := range all {
		if d.ParentID > 0 {
			zones = append(zones, d)
		}
	}
	zinfos := buildZones(ctx, zones, byID, g)
	byRegion := map[int64][]ZoneInfo{}
	for _, z := range zinfos {
		byRegion[z.RegionID] = append(byRegion[z.RegionID], z)
	}
	out := []RegionInfo{}
	for _, d := range all {
		if d.ParentID > 0 {
			continue
		}
		r := RegionInfo{ID: d.ID, Name: d.Name, Code: d.Code, Type: d.Type, Country: d.Country, City: d.City,
			Status: d.Status, SortOrder: d.SortOrder, Zones: byRegion[d.ID],
			CreatedAt: fmtTime(d.CreatedAt), UpdatedAt: fmtTime(d.UpdatedAt)}
		if r.Zones == nil {
			r.Zones = []ZoneInfo{}
		}
		out = append(out, r)
	}
	return out, g, nil
}

// ZoneFilter 可用区列表筛选。
type ZoneFilter struct {
	RegionID         int64
	EndpointID       int64
	StorefrontStatus string
	Keyword          string
}

// ListZones 可用区列表（平铺）。
func ListZones(ctx context.Context, f ZoneFilter) ([]ZoneInfo, GlobalCompliance, *Fail) {
	g := readGlobal(ctx)
	all, err := allDomains(ctx)
	if err != nil {
		return nil, g, fail(code.SystemError)
	}
	byID := map[int64]*domainRow{}
	for _, d := range all {
		byID[d.ID] = d
	}
	kw := strings.ToLower(strings.TrimSpace(f.Keyword))
	var zones []*domainRow
	for _, d := range all {
		if d.ParentID <= 0 || (f.RegionID > 0 && d.ParentID != f.RegionID) {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(d.Name), kw) && !strings.Contains(strings.ToLower(d.Code), kw) {
			continue
		}
		zones = append(zones, d)
	}
	list := buildZones(ctx, zones, byID, g)
	out := list[:0]
	for _, z := range list {
		if f.EndpointID > 0 && z.EndpointID != f.EndpointID {
			continue
		}
		if f.StorefrontStatus != "" && z.StorefrontStatus != f.StorefrontStatus {
			continue
		}
		out = append(out, z)
	}
	return out, g, nil
}

// GetZone 一个可用区。
func GetZone(ctx context.Context, id int64) (*ZoneInfo, GlobalCompliance, *Fail) {
	g := readGlobal(ctx)
	z, err := loadDomain(ctx, id)
	if err != nil || z.ParentID <= 0 {
		return nil, g, fail(code.ZoneNotFound)
	}
	byID := map[int64]*domainRow{z.ID: z}
	if p, err := loadDomain(ctx, z.ParentID); err == nil {
		byID[p.ID] = p
	}
	list := buildZones(ctx, []*domainRow{z}, byID, g)
	return &list[0], g, nil
}

// RegionInput 新建 / 修改地域。修改时 nil = 不改。
type RegionInput struct {
	Name      *string `json:"name"`
	Code      *string `json:"code"`
	Country   *string `json:"country"`
	City      *string `json:"city"`
	Status    *int16  `json:"status"`
	SortOrder *int    `json:"sort_order"`
}

// ZoneInput 新建 / 修改可用区。修改时 nil = 不改。
type ZoneInput struct {
	RegionID   *int64  `json:"region_id"`
	Name       *string `json:"name"`
	Code       *string `json:"code"`
	Status     *int16  `json:"status"`
	SortOrder  *int    `json:"sort_order"`
	EndpointID *int64  `json:"endpoint_id"`
	// UpstreamParams 非 nil 时整体替换上游位置（传 {} 清空）；键必须是接入点插件标了可用区级位置的参数
	UpstreamParams *map[string]string `json:"upstream_params"`
	// UpstreamLabels 名称快照，键是 UpstreamParams 的子集（多出来的键丢掉）
	UpstreamLabels    map[string]string `json:"upstream_labels"`
	Address           *string           `json:"address"`
	StorefrontStatus  *string           `json:"storefront_status"`
	MaxPurchaseYears  *int              `json:"max_purchase_years"`
	RealnamePolicy    *string           `json:"realname_policy"`
	IcpPolicy         *string           `json:"icp_policy"`
	IPWhitelistPolicy *string           `json:"ip_whitelist_policy"`
}

func newCode(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

func validStatus(s int16) bool { return s >= 1 && s <= 3 }

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// CreateRegion 新建地域（type=region，没有上级）。
func CreateRegion(ctx context.Context, in RegionInput) (int64, *Fail) {
	name := strings.TrimSpace(deref(in.Name))
	if name == "" {
		return 0, fail(code.ZoneNameRequired)
	}
	c := strings.TrimSpace(deref(in.Code))
	if c == "" {
		c = newCode("region")
	}
	status := int16(1)
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return 0, fail(code.DeliveryInvalidRequest)
		}
		status = *in.Status
	}
	sort := 0
	if in.SortOrder != nil {
		sort = *in.SortOrder
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO resource_domains (parent_id, code, name, type, country, city, sort_order, status, created_at, updated_at)
		VALUES (NULL, $1, $2, 'region', NULLIF($3, ''), NULLIF($4, ''), $5, $6, NOW(), NOW()) RETURNING id`,
		c, name, strings.TrimSpace(deref(in.Country)), strings.TrimSpace(deref(in.City)), sort, status).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, fail(code.ZoneCodeExists)
		}
		hlog.CtxErrorf(ctx, "delivery: 新建地域失败: %v", err)
		return 0, fail(code.ZoneSaveFailed)
	}
	return id, nil
}

// UpdateRegion 修改地域。
func UpdateRegion(ctx context.Context, id int64, in RegionInput) *Fail {
	d, err := loadDomain(ctx, id)
	if err != nil || d.ParentID > 0 {
		return fail(code.RegionNotFound)
	}
	sets, args := []string{}, []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return fail(code.ZoneNameRequired)
		}
		add("name", n)
	}
	if in.Code != nil && strings.TrimSpace(*in.Code) != "" {
		add("code", strings.TrimSpace(*in.Code))
	}
	if in.Country != nil {
		args = append(args, strings.TrimSpace(*in.Country))
		sets = append(sets, "country = NULLIF($"+itoa(len(args))+", '')")
	}
	if in.City != nil {
		args = append(args, strings.TrimSpace(*in.City))
		sets = append(sets, "city = NULLIF($"+itoa(len(args))+", '')")
	}
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return fail(code.DeliveryInvalidRequest)
		}
		add("status", *in.Status)
	}
	if in.SortOrder != nil {
		add("sort_order", *in.SortOrder)
	}
	if len(sets) == 0 {
		return nil
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE resource_domains SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $1`, args...); err != nil {
		if isUniqueViolation(err) {
			return fail(code.ZoneCodeExists)
		}
		hlog.CtxErrorf(ctx, "delivery: 修改地域 %d 失败: %v", id, err)
		return fail(code.ZoneSaveFailed)
	}
	return nil
}

// domainInUse 资源域还有子级、资源池或在用实例。
func domainInUse(ctx context.Context, id int64) (children, pools, instances int64, err error) {
	err = globals.DB.Pool.QueryRow(ctx, `
		SELECT (SELECT COUNT(*) FROM resource_domains WHERE parent_id = $1 AND deleted_at IS NULL),
		       (SELECT COUNT(*) FROM resource_pools WHERE domain_id = $1),
		       (SELECT COUNT(*) FROM service_instances WHERE domain_id = $1 AND deleted_at IS NULL AND status <> 4)`, id).
		Scan(&children, &pools, &instances)
	return
}

// DeleteRegion 删除地域（软删）。下面还有可用区时拒绝。
func DeleteRegion(ctx context.Context, id int64) *Fail {
	d, err := loadDomain(ctx, id)
	if err != nil || d.ParentID > 0 {
		return fail(code.RegionNotFound)
	}
	children, pools, inst, err := domainInUse(ctx, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 检查地域 %d 引用失败，拒绝删除: %v", id, err)
		return fail(code.ZoneSaveFailed)
	}
	if children > 0 {
		return fail(code.RegionHasZones)
	}
	if pools > 0 || inst > 0 {
		return fail(code.ZoneInUse)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE resource_domains SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id); err != nil {
		return fail(code.ZoneSaveFailed)
	}
	return nil
}

// normalizeSetting 把输入合并进设置行并校验。
func normalizeSetting(ctx context.Context, s *entity.ZoneSetting, in ZoneInput) *Fail {
	if in.EndpointID != nil {
		if *in.EndpointID != s.EndpointId && in.UpstreamParams == nil {
			// 换了接入点而没给新位置：旧位置属于旧接入点，清掉免得张冠李戴
			s.UpstreamParams, s.UpstreamLabels = map[string]string{}, map[string]string{}
		}
		s.EndpointId = *in.EndpointID
	}
	if s.EndpointId < 0 {
		return fail(code.ZoneEndpointInvalid)
	}
	var ep *endpointRow
	if s.EndpointId > 0 {
		e, f := loadEndpoint(ctx, s.EndpointId)
		if f != nil {
			return fail(code.ZoneEndpointInvalid)
		}
		ep = e
	}
	if in.UpstreamParams != nil {
		params, labels, f := cleanUpstream(ep, *in.UpstreamParams, in.UpstreamLabels)
		if f != nil {
			return f
		}
		s.UpstreamParams, s.UpstreamLabels = params, labels
	} else if s.EndpointId == 0 {
		s.UpstreamParams, s.UpstreamLabels = map[string]string{}, map[string]string{}
	}
	if in.Address != nil {
		s.Address = clip(*in.Address, 255)
	}
	if in.StorefrontStatus != nil {
		switch *in.StorefrontStatus {
		case entity.ZoneStorefrontVisible, entity.ZoneStorefrontSoldOut, entity.ZoneStorefrontHidden:
			s.StorefrontStatus = *in.StorefrontStatus
		default:
			return fail(code.ZoneStorefrontInvalid)
		}
	}
	if in.MaxPurchaseYears != nil {
		if *in.MaxPurchaseYears < 0 || *in.MaxPurchaseYears > 10 {
			return fail(code.ZoneYearsInvalid)
		}
		s.MaxPurchaseYears = *in.MaxPurchaseYears
	}
	for _, p := range []struct {
		in  *string
		out *string
	}{{in.RealnamePolicy, &s.RealnamePolicy}, {in.IcpPolicy, &s.IcpPolicy}, {in.IPWhitelistPolicy, &s.IpWhitelistPolicy}} {
		if p.in == nil {
			continue
		}
		switch *p.in {
		case entity.ZonePolicyInherit, entity.ZonePolicyOn, entity.ZonePolicyOff:
			*p.out = *p.in
		default:
			return fail(code.ZonePolicyInvalid)
		}
	}
	return nil
}

func upsertSetting(ctx context.Context, tx pgx.Tx, s *entity.ZoneSetting) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO zone_settings (zone_id, endpoint_id, upstream_params, upstream_labels, address, storefront_status,
		       max_purchase_years, realname_policy, icp_policy, ip_whitelist_policy, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, NOW(), NOW())
		ON CONFLICT (zone_id) DO UPDATE SET
		       endpoint_id = EXCLUDED.endpoint_id, upstream_params = EXCLUDED.upstream_params,
		       upstream_labels = EXCLUDED.upstream_labels, address = EXCLUDED.address,
		       storefront_status = EXCLUDED.storefront_status, max_purchase_years = EXCLUDED.max_purchase_years,
		       realname_policy = EXCLUDED.realname_policy, icp_policy = EXCLUDED.icp_policy,
		       ip_whitelist_policy = EXCLUDED.ip_whitelist_policy, updated_at = NOW()`,
		s.ZoneId, s.EndpointId, nonNilMap(s.UpstreamParams), nonNilMap(s.UpstreamLabels),
		s.Address, s.StorefrontStatus, s.MaxPurchaseYears, s.RealnamePolicy, s.IcpPolicy, s.IpWhitelistPolicy)
	return err
}

// CreateZone 新建可用区（type=zone，挂在 region_id 下）+ 设置。
func CreateZone(ctx context.Context, in ZoneInput) (int64, *Fail) {
	if in.RegionID == nil || *in.RegionID <= 0 {
		return 0, fail(code.RegionNotFound)
	}
	region, err := loadDomain(ctx, *in.RegionID)
	if err != nil || region.ParentID > 0 {
		return 0, fail(code.RegionNotFound)
	}
	name := strings.TrimSpace(deref(in.Name))
	if name == "" {
		return 0, fail(code.ZoneNameRequired)
	}
	c := strings.TrimSpace(deref(in.Code))
	if c == "" {
		c = newCode("zone")
	}
	status := int16(1)
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return 0, fail(code.DeliveryInvalidRequest)
		}
		status = *in.Status
	}
	sort := 0
	if in.SortOrder != nil {
		sort = *in.SortOrder
	}
	s := defaultSetting(0)
	if f := normalizeSetting(ctx, s, in); f != nil {
		return 0, f
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return 0, fail(code.ZoneSaveFailed)
	}
	defer tx.Rollback(ctx)
	var id int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO resource_domains (parent_id, code, name, type, sort_order, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'zone', $4, $5, NOW(), NOW()) RETURNING id`, region.ID, c, name, sort, status).Scan(&id); err != nil {
		if isUniqueViolation(err) {
			return 0, fail(code.ZoneCodeExists)
		}
		hlog.CtxErrorf(ctx, "delivery: 新建可用区失败: %v", err)
		return 0, fail(code.ZoneSaveFailed)
	}
	s.ZoneId = id
	if err := upsertSetting(ctx, tx, s); err != nil {
		hlog.CtxErrorf(ctx, "delivery: 保存可用区 %d 设置失败: %v", id, err)
		return 0, fail(code.ZoneSaveFailed)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fail(code.ZoneSaveFailed)
	}
	return id, nil
}

// UpdateZone 修改可用区（基本信息 + 设置，nil 字段不改）。
func UpdateZone(ctx context.Context, id int64, in ZoneInput) *Fail {
	z, err := loadDomain(ctx, id)
	if err != nil || z.ParentID <= 0 {
		return fail(code.ZoneNotFound)
	}
	s := zoneSettingsMap(ctx, []int64{id})[id]
	if s == nil {
		s = defaultSetting(id)
	}
	if f := normalizeSetting(ctx, s, in); f != nil {
		return f
	}
	sets, args := []string{}, []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if in.RegionID != nil && *in.RegionID != z.ParentID {
		r, err := loadDomain(ctx, *in.RegionID)
		if err != nil || r.ParentID > 0 {
			return fail(code.RegionNotFound)
		}
		add("parent_id", r.ID)
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return fail(code.ZoneNameRequired)
		}
		add("name", n)
	}
	if in.Code != nil && strings.TrimSpace(*in.Code) != "" {
		add("code", strings.TrimSpace(*in.Code))
	}
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return fail(code.DeliveryInvalidRequest)
		}
		add("status", *in.Status)
	}
	if in.SortOrder != nil {
		add("sort_order", *in.SortOrder)
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return fail(code.ZoneSaveFailed)
	}
	defer tx.Rollback(ctx)
	if len(sets) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE resource_domains SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $1`, args...); err != nil {
			if isUniqueViolation(err) {
				return fail(code.ZoneCodeExists)
			}
			hlog.CtxErrorf(ctx, "delivery: 修改可用区 %d 失败: %v", id, err)
			return fail(code.ZoneSaveFailed)
		}
	}
	if err := upsertSetting(ctx, tx, s); err != nil {
		hlog.CtxErrorf(ctx, "delivery: 保存可用区 %d 设置失败: %v", id, err)
		return fail(code.ZoneSaveFailed)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(code.ZoneSaveFailed)
	}
	return nil
}

// DeleteZone 删除可用区（软删）+ 它的设置与镜像开放关系。还有在用实例、子级、资源池时拒绝。
func DeleteZone(ctx context.Context, id int64) *Fail {
	z, err := loadDomain(ctx, id)
	if err != nil || z.ParentID <= 0 {
		return fail(code.ZoneNotFound)
	}
	children, pools, inst, err := domainInUse(ctx, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 检查可用区 %d 引用失败，拒绝删除: %v", id, err)
		return fail(code.ZoneSaveFailed)
	}
	if children > 0 || pools > 0 || inst > 0 {
		return fail(code.ZoneInUse)
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return fail(code.ZoneSaveFailed)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE resource_domains SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id); err != nil {
		return fail(code.ZoneSaveFailed)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM zone_settings WHERE zone_id = $1`, id); err != nil {
		return fail(code.ZoneSaveFailed)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM os_image_zones WHERE zone_id = $1`, id); err != nil {
		return fail(code.ZoneSaveFailed)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(code.ZoneSaveFailed)
	}
	return nil
}

// StorefrontZone 选购页看到的可用区。
type StorefrontZone struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	RegionID         int64  `json:"region_id"`
	RegionName       string `json:"region_name"`
	StorefrontStatus string `json:"storefront_status"`
	// SoldOut 售罄：前端置灰、不让选（这一步下单接口不按它拦）
	SoldOut          bool `json:"sold_out"`
	MaxPurchaseYears int  `json:"max_purchase_years"`
	Requirements     struct {
		// RealName 下单前要完成实名（社区版恒为 false：没有实名功能，也不会拦）
		RealName bool `json:"realname"`
		// ICP 需要备案（这一步只提示，不拦下单）
		ICP bool `json:"icp"`
		// IPWhitelist 需要 IP 白名单（这一步只提示，不拦下单）
		IPWhitelist bool `json:"ip_whitelist"`
	} `json:"requirements"`
	// RealNameSatisfied 当前登录客户已实名；没登录为 null
	RealNameSatisfied *bool `json:"realname_satisfied"`
}

// StorefrontZones 选购页可用区：状态可用、前台没隐藏的可用区，带各自的要求。
// loggedIn=false 表示访客（RealNameSatisfied 回 null）。
func StorefrontZones(ctx context.Context, regionID int64, tenantRealName int16, loggedIn bool) ([]StorefrontZone, *Fail) {
	return StorefrontZonesFor(ctx, regionID, 0, tenantRealName, loggedIn)
}

// StorefrontZonesFor 同 StorefrontZones；productID > 0 时实名要求叠加这个商品的「实名要求」（商业版，
// 商品设了必须 / 不需要的以商品为准，见 zone_policy/product.go）。
func StorefrontZonesFor(ctx context.Context, regionID, productID int64, tenantRealName int16, loggedIn bool) ([]StorefrontZone, *Fail) {
	all, err := allDomains(ctx)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	byID := map[int64]*domainRow{}
	for _, d := range all {
		byID[d.ID] = d
	}
	var zones []*domainRow
	for _, d := range all {
		if d.ParentID <= 0 || d.Status != 1 || (regionID > 0 && d.ParentID != regionID) {
			continue
		}
		if p := byID[d.ParentID]; p == nil || p.Status != 1 {
			continue
		}
		zones = append(zones, d)
	}
	g := readGlobal(ctx)
	infos := buildZones(ctx, zones, byID, g)
	productRealName := zone_policy.ProductRealNamePolicy(ctx, productID)
	out := []StorefrontZone{}
	for _, z := range infos {
		if z.StorefrontStatus == entity.ZoneStorefrontHidden {
			continue
		}
		sz := StorefrontZone{ID: z.ID, Name: z.Name, RegionID: z.RegionID, RegionName: z.RegionName,
			StorefrontStatus: z.StorefrontStatus, SoldOut: z.StorefrontStatus == entity.ZoneStorefrontSoldOut,
			MaxPurchaseYears: z.MaxPurchaseYears}
		sz.Requirements.RealName = zone_policy.ApplyProductRealName(productRealName, z.Compliance.RealName).Required && g.RealNameGateEnabled
		sz.Requirements.ICP = z.Compliance.ICP.Required
		sz.Requirements.IPWhitelist = z.Compliance.IPWhitelist.Required
		if loggedIn {
			v := zone_policy.RealNameVerified(tenantRealName)
			sz.RealNameSatisfied = &v
		}
		out = append(out, sz)
	}
	return out, nil
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// cleanUpstream 校验并清洗上游位置：去掉空值；键必须是接入点插件标了可用区级位置（Placement=zone）的参数。
// 插件在本构建里不存在（社区版里的商业插件）时没法核对键名，原样收下（只是录入）。
func cleanUpstream(ep *endpointRow, params, labels map[string]string) (map[string]string, map[string]string, *Fail) {
	outP, outL := map[string]string{}, map[string]string{}
	for k, v := range params {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		if len(k) > 64 || len(v) > 255 {
			return nil, nil, fail(code.ZoneUpstreamInvalid)
		}
		outP[k] = v
	}
	if len(outP) == 0 {
		return outP, outL, nil
	}
	if ep == nil {
		return nil, nil, fail(code.ZoneUpstreamInvalid) // 没绑接入点就谈不上上游位置
	}
	if p, ok := plugin.Get(ep.PluginName); ok {
		allowed := map[string]bool{}
		for _, f := range plugin.PlacementFields(p.Manifest(), plugin.PlacementZone) {
			allowed[f.Key] = true
		}
		for k := range outP {
			if !allowed[k] {
				return nil, nil, failDetail(code.ZoneUpstreamInvalid, "「"+k+"」不是这个接入点的可用区位置参数")
			}
		}
	}
	for k, v := range labels {
		if _, ok := outP[k]; ok {
			outL[k] = clip(v, 255)
		}
	}
	return outP, outL, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func itoa(n int) string { return strconv.Itoa(n) }

// TenantRealNameStatus 租户的实名状态；tenantID<=0（访客）或查不到时第二个返回值为 false。
func TenantRealNameStatus(ctx context.Context, tenantID int64) (int16, bool) {
	if tenantID <= 0 || !dbReady() {
		return 0, false
	}
	var st int16
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT real_name_status FROM tenants WHERE id = $1`, tenantID).Scan(&st); err != nil {
		return 0, false
	}
	return st, true
}

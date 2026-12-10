package delivery_service

// 接入点列表的附加字段、影响面、上游位置候选。

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype"
)

// EndpointHealth 接入点通讯状态（列表、影响面里展示）。
type EndpointHealth struct {
	// Status unknown（还没探过）/ ok / error / timeout / unsupported
	Status              string `json:"status"`
	LatencyMs           int    `json:"latency_ms"`
	LastError           string `json:"last_error"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	LastProbeAt         string `json:"last_probe_at"`
	LastSuccessAt       string `json:"last_success_at"`
	LastSource          string `json:"last_source"`
}

// ZoneRef 可用区简要信息。
type ZoneRef struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	RegionID         int64  `json:"region_id"`
	RegionName       string `json:"region_name"`
	StorefrontStatus string `json:"storefront_status"`
}

// EndpointKey 列表里一行接入点（provendpoint.List 传进来，配置是明文，只用来取 API 地址）。
type EndpointKey struct {
	ID         int64
	PluginName string
	Config     map[string]string
}

// EndpointExtras 接入点列表每行附加的交付字段。
type EndpointExtras struct {
	PluginTitle string `json:"plugin_title"`
	// APIURL 配置里的接口地址（base_url / api_url），列表「API 地址」列
	APIURL string `json:"api_url"`
	// 该类型接入点支持哪些交付能力（前端据此决定按钮是否可点）
	ProbeSupported       bool `json:"probe_supported"`
	LocationSupported    bool `json:"location_supported"`
	ImageImportSupported bool `json:"image_import_supported"`
	// Health 通讯状态；定时探测这项功能不在本版本时为 null
	Health *EndpointHealth `json:"health"`
	// Zones 绑定了这个接入点的可用区
	Zones      []ZoneRef `json:"zones"`
	ImageCount int64     `json:"image_count"`
	// LastImageImportAt 最近一次从这个接入点导入镜像的时间（「上次同步」列），没导入过为空
	LastImageImportAt string `json:"last_image_import_at"`
}

// PluginCapabilities 插件类型支持的交付能力（纯类型断言，不发请求）。
func PluginCapabilities(name string) (title string, probe, location, images bool) {
	p, ok := plugin.Get(name)
	if !ok {
		return name, false, false, false
	}
	title = p.Manifest().Title
	_, probe = p.(plugin.EndpointProber)
	_, hasOptions := p.(plugin.OptionSource)
	location = hasOptions && len(plugin.PlacementFields(p.Manifest(), plugin.PlacementZone)) > 0
	_, images = p.(plugin.ImageCatalog)
	return title, probe, location, images
}

func fmtTime(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.In(time.Local).Format("2006-01-02 15:04:05")
}

// EndpointExtrasFor 批量取接入点列表的附加字段。查询失败只记日志、字段留空：
// 列表是接入点的增删改入口，不能因为附加信息查不到就整页打不开。
func EndpointExtrasFor(ctx context.Context, eps []EndpointKey) map[int64]*EndpointExtras {
	out := make(map[int64]*EndpointExtras, len(eps))
	ids := make([]int64, 0, len(eps))
	for _, e := range eps {
		title, probe, loc, img := PluginCapabilities(e.PluginName)
		x := &EndpointExtras{PluginTitle: title, ProbeSupported: probe, LocationSupported: loc,
			ImageImportSupported: img, Zones: []ZoneRef{}}
		x.APIURL = strings.TrimSpace(e.Config["base_url"])
		if x.APIURL == "" {
			x.APIURL = strings.TrimSpace(e.Config["api_url"])
		}
		out[e.ID] = x
		ids = append(ids, e.ID)
	}
	if len(ids) == 0 || !dbReady() {
		return out
	}
	if edition.DeliveryHas(edition.DeliveryEndpointProbe) {
		for id, h := range healthFor(ctx, ids) {
			if x := out[id]; x != nil {
				x.Health = h
			}
		}
		for _, x := range out {
			if x.Health == nil {
				x.Health = &EndpointHealth{Status: "unknown"}
				if !x.ProbeSupported {
					x.Health.Status = "unsupported"
				}
			}
		}
	}
	for eid, zs := range zonesByEndpoint(ctx, ids) {
		if x := out[eid]; x != nil {
			x.Zones = zs
		}
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT endpoint_id, COUNT(*), MAX(imported_at) FROM os_images
		 WHERE endpoint_id = ANY($1) GROUP BY endpoint_id`, ids)
	if err != nil {
		if !isUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "delivery: 统计接入点镜像失败: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id int64
			n  int64
			at pgtype.Timestamptz
		)
		if rows.Scan(&id, &n, &at) == nil {
			if x := out[id]; x != nil {
				x.ImageCount, x.LastImageImportAt = n, fmtTime(at)
			}
		}
	}
	return out
}

func healthFor(ctx context.Context, ids []int64) map[int64]*EndpointHealth {
	out := map[int64]*EndpointHealth{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT endpoint_id, status, latency_ms, last_error, consecutive_failures, last_probe_at, last_success_at, last_source
		  FROM provisioner_endpoint_health WHERE endpoint_id = ANY($1)`, ids)
	if err != nil {
		if !isUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "delivery: 读接入点通讯状态失败: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id     int64
			h      EndpointHealth
			pa, sa pgtype.Timestamptz
		)
		if rows.Scan(&id, &h.Status, &h.LatencyMs, &h.LastError, &h.ConsecutiveFailures, &pa, &sa, &h.LastSource) == nil {
			h.LastProbeAt, h.LastSuccessAt = fmtTime(pa), fmtTime(sa)
			out[id] = &h
		}
	}
	return out
}

func zonesByEndpoint(ctx context.Context, ids []int64) map[int64][]ZoneRef {
	out := map[int64][]ZoneRef{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT zs.endpoint_id, d.id, d.name, COALESCE(p.id, 0), COALESCE(p.name, ''), zs.storefront_status
		  FROM zone_settings zs
		  JOIN resource_domains d ON d.id = zs.zone_id AND d.deleted_at IS NULL
		  LEFT JOIN resource_domains p ON p.id = d.parent_id AND p.deleted_at IS NULL
		 WHERE zs.endpoint_id = ANY($1)
		 ORDER BY d.sort_order, d.id`, ids)
	if err != nil {
		if !isUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "delivery: 读接入点绑定的可用区失败: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			eid int64
			z   ZoneRef
		)
		if rows.Scan(&eid, &z.ID, &z.Name, &z.RegionID, &z.RegionName, &z.StorefrontStatus) == nil {
			out[eid] = append(out[eid], z)
		}
	}
	return out
}

// ImpactProduct 影响面里的商品。
type ImpactProduct struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Status 1上架 2下架 3维护
	Status int16 `json:"status"`
}

// Impact 接入点的影响面：它一旦断了，会波及哪些可用区、商品、实例。
type Impact struct {
	EndpointID int64           `json:"endpoint_id"`
	Title      string          `json:"title"`
	PluginName string          `json:"plugin_name"`
	Health     *EndpointHealth `json:"health"`
	Zones      []ZoneRef       `json:"zones"`
	// Products 开通参数里选了这个接入点的商品（未删除的）
	Products []ImpactProduct `json:"products"`
	// OnSaleProducts 其中上架中的商品数
	OnSaleProducts int `json:"on_sale_products"`
	// ActiveInstances 路由到这个接入点、还没终止的实例数（与删除接入点时的引用检查同一口径，另加主机行上的接入点）
	ActiveInstances int64 `json:"active_instances"`
	// InstancesByStatus 按实例状态细分：0待开通 1运行中 2已暂停 3已过期
	InstancesByStatus map[string]int64 `json:"instances_by_status"`
	ImageCount        int64            `json:"image_count"`
	// Routes 绑定这个接入点的可用区里的线路（第三步一期加的）
	Routes []route_service.ImpactRoute `json:"routes"`
	// ScopeProducts 可售范围和这个接入点有关的商品（商品选了它，或勾的线路所在可用区绑了它），
	// 逐个标出现在是否仍满足一期的开通位置限制；不满足的，客户买那几条线路会被拒单
	ScopeProducts []route_service.ImpactScopeProduct `json:"scope_products"`
}

// EndpointImpact 影响面。
func EndpointImpact(ctx context.Context, id int64) (*Impact, *Fail) {
	e, f := loadEndpoint(ctx, id)
	if f != nil {
		return nil, f
	}
	out := &Impact{EndpointID: e.ID, Title: e.Title, PluginName: e.PluginName,
		Zones: []ZoneRef{}, Products: []ImpactProduct{}, InstancesByStatus: map[string]int64{}}
	if h := healthFor(ctx, []int64{id})[id]; h != nil && edition.DeliveryHas(edition.DeliveryEndpointProbe) {
		out.Health = h
	}
	if zs := zonesByEndpoint(ctx, []int64{id})[id]; zs != nil {
		out.Zones = zs
	}
	idText := strconv.FormatInt(id, 10)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, name, status FROM products
		 WHERE deleted_at IS NULL AND provision_params->>'endpoint_id' = $1
		 ORDER BY status, id`, idText)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 影响面查商品失败: %v", err)
		return nil, fail(code.SystemError)
	}
	for rows.Next() {
		var p ImpactProduct
		if rows.Scan(&p.ID, &p.Name, &p.Status) == nil {
			out.Products = append(out.Products, p)
			if p.Status == 1 {
				out.OnSaleProducts++
			}
		}
	}
	rows.Close()
	// 实例：extra.endpoint_id（删除接入点时的引用检查用的就是它）或主机行上的接入点。
	// 按文本比较，不做 ::bigint 转换——某行 extra 里有非数字时整条查询不至于报错。
	rows, err = globals.DB.Pool.Query(ctx, `
		SELECT si.status, COUNT(*) FROM service_instances si
		 WHERE si.deleted_at IS NULL AND si.status <> 4
		   AND (si.extra->>'endpoint_id' = $1
		        OR EXISTS (SELECT 1 FROM service_instance_hosts h WHERE h.service_instance_id = si.id AND h.endpoint_id = $2))
		 GROUP BY si.status`, idText, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 影响面查实例失败: %v", err)
		return nil, fail(code.SystemError)
	}
	for rows.Next() {
		var (
			st int16
			n  int64
		)
		if rows.Scan(&st, &n) == nil {
			out.InstancesByStatus[strconv.Itoa(int(st))] = n
			out.ActiveInstances += n
		}
	}
	rows.Close()
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM os_images WHERE endpoint_id = $1`, id).Scan(&out.ImageCount)
	out.Routes, out.ScopeProducts = []route_service.ImpactRoute{}, []route_service.ImpactScopeProduct{}
	if edition.RouteHas(edition.RouteManage) {
		out.Routes, out.ScopeProducts = route_service.EndpointImpact(ctx, id)
	}
	return out, nil
}

// PlacementField 可用区级位置参数（插件商品开通参数里标了 Placement=zone 的字段）。
type PlacementField struct {
	Key       string          `json:"key"`
	Label     string          `json:"label"`
	Type      string          `json:"type"`
	Required  bool            `json:"required"`
	Remote    bool            `json:"remote"`
	DependsOn []string        `json:"depends_on"`
	Options   []plugin.Option `json:"options"`
	Help      string          `json:"help,omitempty"`
}

// LocationsResult 上游位置候选。
type LocationsResult struct {
	// Supported 这个接入点的插件有没有可用区级位置参数；false 时这个接入点不需要（也没法）选位置
	Supported bool `json:"supported"`
	// Fields 位置参数（按声明顺序；depends_on 是要先选的上级键）
	Fields []PlacementField `json:"fields"`
	// Key 本次拉的是哪个键的候选；不传 key 只回 fields
	Key  string          `json:"key"`
	List []plugin.Option `json:"list"`
}

// UpstreamLocations 上游位置候选：哪些键算位置，看插件给商品开通参数打的 Placement=zone 标记；
// 候选项走插件已有的 OptionSource.Options(键, 已选的上级)，与商品编辑页的动态下拉是同一个调用。
// params 是已选的上级值（如拉 node 时带 region）。
func UpstreamLocations(ctx context.Context, endpointID int64, key string, params map[string]string) (*LocationsResult, *Fail) {
	e, f := loadEndpoint(ctx, endpointID)
	if f != nil {
		return nil, f
	}
	bound, f := savedPlugin(ctx, e)
	if f != nil {
		return nil, f
	}
	out := &LocationsResult{Fields: []PlacementField{}, List: []plugin.Option{}, Key: key}
	var target *PlacementField
	for _, cf := range plugin.PlacementFields(bound.Manifest(), plugin.PlacementZone) {
		pf := PlacementField{Key: cf.Key, Label: cf.Label, Type: string(cf.Type), Required: cf.Required,
			Remote: cf.Remote, DependsOn: cf.DependsOn, Options: cf.Options, Help: cf.Help}
		if pf.DependsOn == nil {
			pf.DependsOn = []string{}
		}
		if pf.Options == nil {
			pf.Options = []plugin.Option{}
		}
		out.Fields = append(out.Fields, pf)
		if cf.Key == key {
			target = &out.Fields[len(out.Fields)-1]
		}
	}
	out.Supported = len(out.Fields) > 0
	if key == "" {
		return out, nil
	}
	if target == nil {
		return nil, fail(code.EndpointLocationUnsupported)
	}
	if !target.Remote {
		out.List = target.Options // 静态选项（或空：前端按文本框录入）
		return out, nil
	}
	src, ok := bound.(plugin.OptionSource)
	if !ok {
		return out, nil
	}
	dep := map[string]string{}
	for _, d := range target.DependsOn {
		if v := strings.TrimSpace(params[d]); v != "" {
			dep[d] = v
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	list, err := src.Options(cctx, key, dep)
	if err != nil {
		return nil, failUpstream(ctx, code.EndpointUpstreamFailed, "列上游位置候选", err, e.Config)
	}
	if list != nil {
		out.List = list
	}
	return out, nil
}

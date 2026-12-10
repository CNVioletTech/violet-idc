package delivery_service

// 镜像按接入点导入、镜像版本与系统类别管理。
//
// 镜像目录 os_images 与商品「同步该节点镜像」用的 cloud_images 互不相干（那个按钮照旧整节点替换
// cloud_images），客户端读镜像这一步也还是读 cloud_images。

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// 默认登录账号与端口（导入时按系统类型填，之后可逐条改）。
const (
	windowsUser = "administrator"
	windowsPort = 3389
	linuxUser   = "root"
	linuxPort   = 22
)

// osFamilies 按名称认系统类别：key 是图标键，name 是类别名。顺序有讲究（先认具体发行版）。
var osFamilies = []struct{ key, name string }{
	{"windows", "Windows"}, {"debian", "Debian"}, {"ubuntu", "Ubuntu"}, {"centos", "CentOS"},
	{"rocky", "Rocky Linux"}, {"alma", "AlmaLinux"}, {"fedora", "Fedora"}, {"opensuse", "openSUSE"},
	{"arch", "Arch Linux"}, {"alpine", "Alpine"}, {"freebsd", "FreeBSD"},
	{"anolis", "Anolis OS"}, {"opencloudos", "OpenCloudOS"}, {"euler", "openEuler"}, {"oracle", "Oracle Linux"},
}

// guessFamily 从镜像名 / 上游分组认系统类别；认不出：有上游分组用分组名，否则归「Linux」。
func guessFamily(name, group string) (catName, icon, osType string) {
	s := strings.ToLower(group + " " + name)
	for _, f := range osFamilies {
		if strings.Contains(s, f.key) {
			if f.key == "windows" {
				return f.name, f.key, "windows"
			}
			return f.name, f.key, "linux"
		}
	}
	if strings.Contains(s, "win") {
		return "Windows", "windows", "windows"
	}
	if g := strings.TrimSpace(group); g != "" {
		return clip(g, 64), "linux", "linux"
	}
	return "Linux", "linux", "linux"
}

func defaultLogin(osType string) (string, int) {
	if osType == "windows" {
		return windowsUser, windowsPort
	}
	return linuxUser, linuxPort
}

// boundLocations 绑定了这个接入点的可用区，以及它们记下的上游位置（去重）。
func boundLocations(ctx context.Context, endpointID int64) (zoneIDs []int64, locs []map[string]string, err error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT zs.zone_id, zs.upstream_params
		  FROM zone_settings zs JOIN resource_domains d ON d.id = zs.zone_id AND d.deleted_at IS NULL
		 WHERE zs.endpoint_id = $1 ORDER BY zs.zone_id`, endpointID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var (
			zid int64
			loc map[string]string
		)
		if err := rows.Scan(&zid, &loc); err != nil {
			return nil, nil, err
		}
		zoneIDs = append(zoneIDs, zid)
		if len(loc) == 0 {
			continue
		}
		key := locKey(loc)
		if !seen[key] {
			seen[key] = true
			locs = append(locs, loc)
		}
	}
	return zoneIDs, locs, rows.Err()
}

// locKey 位置的稳定键（按参数名排序拼起来），用来去重。
func locKey(loc map[string]string) string {
	keys := make([]string, 0, len(loc))
	for k := range loc {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + loc[k] + ";")
	}
	return b.String()
}

// listUpstreamImages 列出接入点的上游镜像：对每个绑定的上游位置各列一次再按 ID 去重；
// 没有任何位置时不带位置列一次（镜像是全局的插件照样能列，按位置列的插件会说明原因）。
// 用开通链路缓存的插件实例（savedPlugin），不新登录。
func listUpstreamImages(ctx context.Context, e *endpointRow) ([]plugin.UpstreamImage, []int64, *Fail) {
	bound, f := savedPlugin(ctx, e)
	if f != nil {
		return nil, nil, f
	}
	catalog, ok := bound.(plugin.ImageCatalog)
	if !ok {
		return nil, nil, fail(code.EndpointImagesUnsupported)
	}
	zoneIDs, locs, err := boundLocations(ctx, e.ID)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 读接入点 %d 绑定的可用区失败: %v", e.ID, err)
		return nil, nil, fail(code.SystemError)
	}
	if len(locs) == 0 {
		locs = []map[string]string{{}}
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	seen := map[string]bool{}
	var out []plugin.UpstreamImage
	for _, loc := range locs {
		imgs, err := catalog.ListImages(cctx, loc)
		if err != nil {
			return nil, nil, failUpstream(ctx, code.EndpointUpstreamFailed, "列上游镜像", err, e.Config)
		}
		for _, im := range imgs {
			im.ID = strings.TrimSpace(im.ID)
			if im.ID == "" || seen[im.ID] {
				continue
			}
			seen[im.ID] = true
			out = append(out, im)
		}
	}
	return out, zoneIDs, nil
}

// UpstreamImage 上游镜像预览（带本地是否已导入）。
type UpstreamImageItem struct {
	plugin.UpstreamImage
	Imported bool  `json:"imported"`
	ImageID  int64 `json:"image_id"`
}

// PreviewUpstreamImages 「从接入点导入」弹窗里先看一眼上游有哪些镜像、哪些已经导入过。
func PreviewUpstreamImages(ctx context.Context, endpointID int64) ([]UpstreamImageItem, *Fail) {
	e, f := loadEndpoint(ctx, endpointID)
	if f != nil {
		return nil, f
	}
	imgs, _, f := listUpstreamImages(ctx, e)
	if f != nil {
		return nil, f
	}
	local := localUpstreamIDs(ctx, e.ID)
	out := make([]UpstreamImageItem, 0, len(imgs))
	for _, im := range imgs {
		it := UpstreamImageItem{UpstreamImage: im}
		if id, ok := local[im.ID]; ok {
			it.Imported, it.ImageID = true, id
		}
		out = append(out, it)
	}
	return out, nil
}

func localUpstreamIDs(ctx context.Context, endpointID int64) map[string]int64 {
	out := map[string]int64{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT upstream_id, id FROM os_images WHERE endpoint_id = $1 AND upstream_id <> ''`, endpointID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			uid string
			id  int64
		)
		if rows.Scan(&uid, &id) == nil {
			out[uid] = id
		}
	}
	return out
}

// ImportResult 导入结果。
type ImportResult struct {
	EndpointID int64 `json:"endpoint_id"`
	// Listed 上游一共列出多少个镜像
	Listed int `json:"listed"`
	// Created 本次新建了多少条；Existing 已经导入过、这次没动的
	Created  int `json:"created"`
	Existing int `json:"existing"`
	// MissingUpstream 本地有、这次上游没列出来的（可能上游下架了；不自动删，留给管理员处理）
	MissingUpstream int     `json:"missing_upstream"`
	CreatedIDs      []int64 `json:"created_ids"`
	// ZoneIDs 新建的镜像开放给了哪些可用区（绑定了这个接入点的全部可用区）
	ZoneIDs []int64 `json:"zone_ids"`
}

// ImportImages 从接入点导入镜像：上游有、本地还没有的各建一条，开放给绑定该接入点的可用区。
// 已导入过的不动（名称、类别、账号端口、开放范围都可能被管理员改过）。
func ImportImages(ctx context.Context, endpointID int64, systemDiskGB int) (*ImportResult, *Fail) {
	if systemDiskGB < 1 || systemDiskGB > 10240 {
		return nil, fail(code.OsImageDiskInvalid)
	}
	e, f := loadEndpoint(ctx, endpointID)
	if f != nil {
		return nil, f
	}
	imgs, zoneIDs, f := listUpstreamImages(ctx, e)
	if f != nil {
		return nil, f
	}
	res := &ImportResult{EndpointID: e.ID, Listed: len(imgs), CreatedIDs: []int64{}, ZoneIDs: zoneIDs}
	if res.ZoneIDs == nil {
		res.ZoneIDs = []int64{}
	}
	local := localUpstreamIDs(ctx, e.ID)
	upstreamSeen := map[string]bool{}
	for _, im := range imgs {
		upstreamSeen[im.ID] = true
	}
	for uid := range local {
		if !upstreamSeen[uid] {
			res.MissingUpstream++
		}
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, fail(code.OsImageSaveFailed)
	}
	defer tx.Rollback(ctx)
	catCache := map[string]int64{}
	for i, im := range imgs {
		if _, ok := local[im.ID]; ok {
			res.Existing++
			continue
		}
		catName, icon, osType := guessFamily(im.Name, im.Group)
		switch strings.ToLower(strings.TrimSpace(im.OSType)) {
		case "windows":
			osType = "windows"
		case "linux":
			if osType != "windows" {
				osType = "linux"
			}
		}
		catID, ok := catCache[catName]
		if !ok {
			if catID, err = ensureCategory(ctx, tx, catName, icon, osType); err != nil {
				hlog.CtxErrorf(ctx, "delivery: 建系统类别 %q 失败: %v", catName, err)
				return nil, fail(code.OsImageSaveFailed)
			}
			catCache[catName] = catID
		}
		user, port := defaultLogin(osType)
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO os_images (endpoint_id, plugin_name, upstream_id, upstream_name, upstream_group, name, category_id,
			       os_type, default_username, default_port, system_disk_gb, sort, visible, imported_at, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12, true, NOW(), NOW(), NOW())
			ON CONFLICT (endpoint_id, upstream_id) WHERE upstream_id <> '' DO NOTHING
			RETURNING id`,
			e.ID, e.PluginName, clip(im.ID, 128), clip(im.Name, 255), clip(im.Group, 128), clip(im.Name, 255), catID,
			osType, user, port, systemDiskGB, i).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			res.Existing++ // 并发导入时另一边先建了
			continue
		}
		if err != nil {
			hlog.CtxErrorf(ctx, "delivery: 导入镜像 %s 失败: %v", im.ID, err)
			return nil, fail(code.OsImageSaveFailed)
		}
		for _, zid := range zoneIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO os_image_zones (image_id, zone_id, created_at) VALUES ($1, $2, NOW())
				ON CONFLICT DO NOTHING`, id, zid); err != nil {
				return nil, fail(code.OsImageSaveFailed)
			}
		}
		res.Created++
		res.CreatedIDs = append(res.CreatedIDs, id)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fail(code.OsImageSaveFailed)
	}
	return res, nil
}

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ensureCategory 按名字找系统类别，没有就建。
func ensureCategory(ctx context.Context, q queryer, name, icon, osType string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM os_image_categories WHERE name = $1`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	err = q.QueryRow(ctx, `
		INSERT INTO os_image_categories (name, os_type, icon, sort, visible, created_at, updated_at)
		VALUES ($1, $2, $3, COALESCE((SELECT MAX(sort) + 1 FROM os_image_categories), 0), true, NOW(), NOW())
		ON CONFLICT (name) DO NOTHING RETURNING id`, name, osType, icon).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = q.QueryRow(ctx, `SELECT id FROM os_image_categories WHERE name = $1`, name).Scan(&id)
	}
	return id, err
}

// ImageInfo 镜像版本（列表 / 详情）。
type ImageInfo struct {
	entity.OsImage
	CategoryName  string    `json:"category_name"`
	EndpointTitle string    `json:"endpoint_title"`
	Zones         []ZoneRef `json:"zones"`
}

// ImageFilter 镜像列表筛选。
type ImageFilter struct {
	EndpointID int64
	CategoryID int64
	ZoneID     int64
	Visible    *bool
	OsType     string
	Keyword    string
	Page       int
	Limit      int
}

const imageCols = `i.id, i.endpoint_id, i.plugin_name, i.upstream_id, i.upstream_name, i.upstream_group, i.name, i.category_id,
	i.os_type, i.default_username, i.default_port, i.system_disk_gb, i.sort, i.visible, i.imported_at, i.created_at, i.updated_at,
	COALESCE(c.name, ''), COALESCE(e.title, '')`

func scanImage(row pgx.Row) (*ImageInfo, error) {
	var (
		it       ImageInfo
		imp      pgtype.Timestamptz
		cre, upd pgtype.Timestamptz
	)
	if err := row.Scan(&it.Id, &it.EndpointId, &it.PluginName, &it.UpstreamId, &it.UpstreamName, &it.UpstreamGroup, &it.Name,
		&it.CategoryId, &it.OsType, &it.DefaultUsername, &it.DefaultPort, &it.SystemDiskGb, &it.Sort, &it.Visible,
		&imp, &cre, &upd, &it.CategoryName, &it.EndpointTitle); err != nil {
		return nil, err
	}
	if imp.Valid {
		it.ImportedAt.Scan(imp.Time)
	}
	_ = it.CreatedAt.Scan(cre.Time)
	_ = it.UpdatedAt.Scan(upd.Time)
	it.Zones = []ZoneRef{}
	return &it, nil
}

// ListImages 镜像版本列表（分页）。
func ListImages(ctx context.Context, f ImageFilter) ([]*ImageInfo, int64, *Fail) {
	where, args := []string{"TRUE"}, []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	if f.EndpointID > 0 {
		where = append(where, "i.endpoint_id = "+arg(f.EndpointID))
	}
	if f.CategoryID > 0 {
		where = append(where, "i.category_id = "+arg(f.CategoryID))
	}
	if f.ZoneID > 0 {
		where = append(where, "EXISTS (SELECT 1 FROM os_image_zones z WHERE z.image_id = i.id AND z.zone_id = "+arg(f.ZoneID)+")")
	}
	if f.Visible != nil {
		where = append(where, "i.visible = "+arg(*f.Visible))
	}
	if f.OsType != "" {
		where = append(where, "i.os_type = "+arg(f.OsType))
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		p := arg("%" + kw + "%")
		where = append(where, "(i.name ILIKE "+p+" OR i.upstream_name ILIKE "+p+" OR i.upstream_id ILIKE "+p+")")
	}
	from := ` FROM os_images i LEFT JOIN os_image_categories c ON c.id = i.category_id
	          LEFT JOIN provisioner_endpoints e ON e.id = i.endpoint_id WHERE ` + strings.Join(where, " AND ")
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "delivery: 统计镜像失败: %v", err)
		return nil, 0, fail(code.SystemError)
	}
	page, limit := pageOf(f.Page, f.Limit)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+imageCols+from+
		` ORDER BY c.sort NULLS LAST, i.category_id, i.sort, i.id LIMIT `+arg(limit)+` OFFSET `+arg((page-1)*limit), args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 列镜像失败: %v", err)
		return nil, 0, fail(code.SystemError)
	}
	list := []*ImageInfo{}
	for rows.Next() {
		it, err := scanImage(rows)
		if err != nil {
			rows.Close()
			return nil, 0, fail(code.SystemError)
		}
		list = append(list, it)
	}
	rows.Close()
	fillImageZones(ctx, list)
	return list, total, nil
}

func pageOf(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	return page, limit
}

func fillImageZones(ctx context.Context, list []*ImageInfo) {
	if len(list) == 0 {
		return
	}
	ids := make([]int64, 0, len(list))
	byID := map[int64]*ImageInfo{}
	for _, it := range list {
		ids = append(ids, it.Id)
		byID[it.Id] = it
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT z.image_id, d.id, d.name, COALESCE(p.id, 0), COALESCE(p.name, '')
		  FROM os_image_zones z JOIN resource_domains d ON d.id = z.zone_id AND d.deleted_at IS NULL
		  LEFT JOIN resource_domains p ON p.id = d.parent_id
		 WHERE z.image_id = ANY($1) ORDER BY d.sort_order, d.id`, ids)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			iid int64
			z   ZoneRef
		)
		if rows.Scan(&iid, &z.ID, &z.Name, &z.RegionID, &z.RegionName) == nil {
			if it := byID[iid]; it != nil {
				it.Zones = append(it.Zones, z)
			}
		}
	}
}

// GetImage 一条镜像。
func GetImage(ctx context.Context, id int64) (*ImageInfo, *Fail) {
	it, err := scanImage(globals.DB.Pool.QueryRow(ctx, `SELECT `+imageCols+` FROM os_images i
		LEFT JOIN os_image_categories c ON c.id = i.category_id
		LEFT JOIN provisioner_endpoints e ON e.id = i.endpoint_id WHERE i.id = $1`, id))
	if err != nil {
		return nil, fail(code.OsImageNotFound)
	}
	fillImageZones(ctx, []*ImageInfo{it})
	return it, nil
}

// ImageInput 修改镜像（nil = 不改）。ZoneIDs 非 nil 时整体替换开放的可用区（传空数组 = 全部收回）。
type ImageInput struct {
	Name            *string  `json:"name"`
	CategoryID      *int64   `json:"category_id"`
	OsType          *string  `json:"os_type"`
	DefaultUsername *string  `json:"default_username"`
	DefaultPort     *int     `json:"default_port"`
	SystemDiskGB    *int     `json:"system_disk_gb"`
	Sort            *int     `json:"sort"`
	Visible         *bool    `json:"visible"`
	ZoneIDs         *[]int64 `json:"zone_ids"`
}

// UpdateImage 修改一条镜像。
func UpdateImage(ctx context.Context, id int64, in ImageInput) *Fail {
	if _, f := GetImage(ctx, id); f != nil {
		return f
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
		add("name", clip(n, 255))
	}
	if in.CategoryID != nil {
		if *in.CategoryID > 0 {
			var one int
			if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM os_image_categories WHERE id = $1`, *in.CategoryID).Scan(&one); err != nil {
				return fail(code.OsImageCategoryNotFound)
			}
		}
		add("category_id", *in.CategoryID)
	}
	if in.OsType != nil {
		if *in.OsType != "linux" && *in.OsType != "windows" {
			return fail(code.DeliveryInvalidRequest)
		}
		add("os_type", *in.OsType)
	}
	if in.DefaultUsername != nil {
		add("default_username", clip(*in.DefaultUsername, 64))
	}
	if in.DefaultPort != nil {
		if *in.DefaultPort < 0 || *in.DefaultPort > 65535 {
			return fail(code.DeliveryInvalidRequest)
		}
		add("default_port", *in.DefaultPort)
	}
	if in.SystemDiskGB != nil {
		if *in.SystemDiskGB < 1 || *in.SystemDiskGB > 10240 {
			return fail(code.OsImageDiskInvalid)
		}
		add("system_disk_gb", *in.SystemDiskGB)
	}
	if in.Sort != nil {
		add("sort", *in.Sort)
	}
	if in.Visible != nil {
		add("visible", *in.Visible)
	}
	var zoneIDs []int64
	if in.ZoneIDs != nil {
		zoneIDs = dedupe(*in.ZoneIDs)
		if f := checkZones(ctx, zoneIDs); f != nil {
			return f
		}
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return fail(code.OsImageSaveFailed)
	}
	defer tx.Rollback(ctx)
	if len(sets) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE os_images SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $1`, args...); err != nil {
			hlog.CtxErrorf(ctx, "delivery: 修改镜像 %d 失败: %v", id, err)
			return fail(code.OsImageSaveFailed)
		}
	}
	if in.ZoneIDs != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM os_image_zones WHERE image_id = $1 AND NOT (zone_id = ANY($2))`, id, zoneIDs); err != nil {
			return fail(code.OsImageSaveFailed)
		}
		for _, zid := range zoneIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO os_image_zones (image_id, zone_id, created_at) VALUES ($1, $2, NOW()) ON CONFLICT DO NOTHING`, id, zid); err != nil {
				return fail(code.OsImageSaveFailed)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(code.OsImageSaveFailed)
	}
	return nil
}

func dedupe(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := []int64{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// checkZones 每个 ID 都得是现存的可用区（有上级的资源域）。
func checkZones(ctx context.Context, ids []int64) *Fail {
	if len(ids) == 0 {
		return nil
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM resource_domains
		WHERE id = ANY($1) AND deleted_at IS NULL AND COALESCE(parent_id, 0) > 0`, ids).Scan(&n); err != nil {
		return fail(code.SystemError)
	}
	if n != len(ids) {
		return fail(code.OsImageZoneInvalid)
	}
	return nil
}

// SetImageVisible 显示 / 隐藏一条镜像。
func SetImageVisible(ctx context.Context, id int64, visible bool) *Fail {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE os_images SET visible = $2, updated_at = NOW() WHERE id = $1`, id, visible)
	if err != nil {
		return fail(code.OsImageSaveFailed)
	}
	if tag.RowsAffected() == 0 {
		return fail(code.OsImageNotFound)
	}
	return nil
}

// CategoryInfo 系统类别（带镜像数）。
type CategoryInfo struct {
	entity.OsImageCategory
	ImageCount int64 `json:"image_count"`
}

// ListCategories 全部系统类别。
func ListCategories(ctx context.Context) ([]CategoryInfo, *Fail) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT c.id, c.name, c.os_type, c.icon, c.sort, c.visible, c.created_at, c.updated_at,
		       (SELECT COUNT(*) FROM os_images i WHERE i.category_id = c.id)
		  FROM os_image_categories c ORDER BY c.sort, c.id`)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 列系统类别失败: %v", err)
		return nil, fail(code.SystemError)
	}
	defer rows.Close()
	out := []CategoryInfo{}
	for rows.Next() {
		var (
			c        CategoryInfo
			cre, upd pgtype.Timestamptz
		)
		if err := rows.Scan(&c.Id, &c.Name, &c.OsType, &c.Icon, &c.Sort, &c.Visible, &cre, &upd, &c.ImageCount); err != nil {
			return nil, fail(code.SystemError)
		}
		_ = c.CreatedAt.Scan(cre.Time)
		_ = c.UpdatedAt.Scan(upd.Time)
		out = append(out, c)
	}
	return out, nil
}

// CategoryInput 新建 / 修改系统类别（修改时 nil = 不改）。
type CategoryInput struct {
	Name    *string `json:"name"`
	OsType  *string `json:"os_type"`
	Icon    *string `json:"icon"`
	Sort    *int    `json:"sort"`
	Visible *bool   `json:"visible"`
}

// CreateCategory 手工建一个系统类别。
func CreateCategory(ctx context.Context, in CategoryInput) (int64, *Fail) {
	name := clip(deref(in.Name), 64)
	if name == "" {
		return 0, fail(code.ZoneNameRequired)
	}
	osType := deref(in.OsType)
	if osType == "" {
		_, _, osType = guessFamily(name, "")
	}
	if osType != "linux" && osType != "windows" {
		return 0, fail(code.DeliveryInvalidRequest)
	}
	icon := clip(deref(in.Icon), 32)
	if icon == "" {
		_, icon, _ = guessFamily(name, "")
	}
	visible := true
	if in.Visible != nil {
		visible = *in.Visible
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO os_image_categories (name, os_type, icon, sort, visible, created_at, updated_at)
		VALUES ($1, $2, $3, COALESCE($4, (SELECT COALESCE(MAX(sort) + 1, 0) FROM os_image_categories)), $5, NOW(), NOW())
		RETURNING id`, name, osType, icon, in.Sort, visible).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, fail(code.OsImageCategoryExists)
		}
		return 0, fail(code.OsImageSaveFailed)
	}
	return id, nil
}

// UpdateCategory 修改系统类别。
func UpdateCategory(ctx context.Context, id int64, in CategoryInput) *Fail {
	sets, args := []string{}, []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if in.Name != nil {
		n := clip(*in.Name, 64)
		if n == "" {
			return fail(code.ZoneNameRequired)
		}
		add("name", n)
	}
	if in.OsType != nil {
		if *in.OsType != "linux" && *in.OsType != "windows" {
			return fail(code.DeliveryInvalidRequest)
		}
		add("os_type", *in.OsType)
	}
	if in.Icon != nil {
		add("icon", clip(*in.Icon, 32))
	}
	if in.Sort != nil {
		add("sort", *in.Sort)
	}
	if in.Visible != nil {
		add("visible", *in.Visible)
	}
	if len(sets) == 0 {
		var one int
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM os_image_categories WHERE id = $1`, id).Scan(&one); err != nil {
			return fail(code.OsImageCategoryNotFound)
		}
		return nil
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE os_image_categories SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $1`, args...)
	if err != nil {
		if isUniqueViolation(err) {
			return fail(code.OsImageCategoryExists)
		}
		return fail(code.OsImageSaveFailed)
	}
	if tag.RowsAffected() == 0 {
		return fail(code.OsImageCategoryNotFound)
	}
	return nil
}

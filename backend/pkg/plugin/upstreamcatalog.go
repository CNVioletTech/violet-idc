package plugin

import "context"

// 上游商品目录：批量导入（后台「从上游批量导入」）先列出上游的全部商品，按上游分组摆好，
// 运营勾选后再逐个用 ProductCatalogSource 读全貌、建「跟随上游」商品。

// 本地业务线种类（与 productline_service 内置业务线的 key 一致）。插件把上游的商品类型
// 归成其中一种，后台据此建议商品进哪个资源类型（开通渠道），也就进了哪条业务线。
const (
	CatalogKindVM        = "vm"        // 云服务器
	CatalogKindDedicated = "dedicated" // 物理服务器
	CatalogKindSSL       = "ssl"       // 证书
	CatalogKindGeneric   = "generic"   // 其他
)

// UpstreamCatalogGroup 上游的一个商品分组。
type UpstreamCatalogGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ParentID / ParentName 上一级分组（V10 的一级分组）；上游没有或拿不到时为空。
	ParentID   string `json:"parent_id,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
}

// UpstreamCatalogItem 上游目录里的一个商品。
type UpstreamCatalogItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// GroupID 所属分组；空 = 上游没给分组（后台归到「未分组」）。
	GroupID string `json:"group_id"`
	// Type 上游原始类型：V10 是承接模块（mf_cloud / mf_dcim / idcsmart_common），老财务是商品 type
	// （dcimcloud / dcim / …）；拿不到为空。TypeName 给人看。
	Type     string `json:"type"`
	TypeName string `json:"type_name"`
	// Kind 归到哪种本地业务线（CatalogKind*）；认不出为空，由调用方按「其他」处理。
	Kind string `json:"kind"`
	// Price / Cycle 目录上的标价与周期（上游币，只供参考；导入时按全貌重新算）。
	Price string `json:"price,omitempty"`
	Cycle string `json:"cycle,omitempty"`
	// Params 建本地商品时写进 provision_params 的上游商品参数（上游商品 id、承接模块…），
	// 也是读全貌（ProductCatalogSource.GetUpstreamProduct）要的参数。
	Params map[string]string `json:"params"`
	// Unsupported 非空 = 这个商品不能「跟随上游」导入，写明原因（列表里照样列出来，不让勾）。
	Unsupported string `json:"unsupported,omitempty"`
}

// UpstreamCatalog 上游目录。
type UpstreamCatalog struct {
	Currency string                 `json:"currency"` // 上游标价币种；拿不到为空
	Groups   []UpstreamCatalogGroup `json:"groups"`
	Items    []UpstreamCatalogItem  `json:"items"`
	// Warnings 目录读得不全的地方（老版本没有分组接口、分组名拿不到…），给运营看。
	Warnings []string `json:"warnings"`
}

// UpstreamCatalogLister 可选能力：列出上游全部商品（带分组与类型），批量导入用。
// 只有同时实现了 ProductCatalogSource 的渠道才会出现在批量导入里。
type UpstreamCatalogLister interface {
	ListUpstreamCatalog(ctx context.Context) (*UpstreamCatalog, error)
	// UpstreamProductRef 从本地商品的开通参数认出它对应的上游商品 id（判重：同一个上游商品
	// 不建第二个本地商品）。认不出回空。
	UpstreamProductRef(params map[string]any) string
}

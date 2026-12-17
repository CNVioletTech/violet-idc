package provisioner

// 魔方云的交付模块能力（探测 / 镜像目录），全部只读。
// 可用区的上游位置候选走商品开通参数里标了 Placement 的字段（mofang.go 的清单）。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

var (
	_ plugin.EndpointProber = (*mofangPlugin)(nil)
	_ plugin.ImageCatalog   = (*mofangPlugin)(nil)
)

// ProbeEndpoint 登录换令牌（配了固定 access-token 就不登录）+ GET v1/areas 第一页。
// 登录不算写操作；区域列表是商品开通参数里「区域」下拉用的同一个只读接口。
func (p *mofangPlugin) ProbeEndpoint(ctx context.Context) error {
	if strings.TrimSpace(p.cfg()["base_url"]) == "" {
		return errors.New("mofang: base_url 未配置")
	}
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/areas?per_page=1", nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		// 响应体只进日志（可能带账号信息），回给界面的是接口和状态码
		hlog.CtxWarnf(ctx, "mofang probe v1/areas: http %d %s", status, truncate(data))
		return fmt.Errorf("mofang v1/areas: 上游返回 http %d", status)
	}
	return nil
}

// ListImages 魔方云的镜像挂在节点上：
//   - loc 有 node：列这个节点的镜像；
//   - 只有 region：列该区域下全部节点的镜像（按镜像 ID 去重）；
//   - 都没有：报错，让管理员先给可用区绑定上游位置。
func (p *mofangPlugin) ListImages(ctx context.Context, loc map[string]string) ([]plugin.UpstreamImage, error) {
	nodes := []string{}
	if n := strings.TrimSpace(loc["node"]); n != "" {
		nodes = append(nodes, n)
	} else if r := strings.TrimSpace(loc["region"]); r != "" {
		opts, err := p.Options(ctx, "node", map[string]string{"region": r})
		if err != nil {
			return nil, err
		}
		for _, o := range opts {
			nodes = append(nodes, o.Value)
		}
	} else {
		return nil, errors.New("魔方云的镜像按节点列出：请先给可用区绑定这个接入点的区域或节点")
	}
	seen := map[string]bool{}
	out := []plugin.UpstreamImage{}
	for _, node := range nodes {
		groups, err := p.nodeImageGroups(ctx, node)
		if err != nil {
			return nil, err
		}
		for _, im := range groups {
			if seen[im.ID] {
				continue
			}
			seen[im.ID] = true
			out = append(out, im)
		}
	}
	return out, nil
}

// nodeImageGroups 与 nodeImageOptions 同一个接口（v1/node_images），但保留分组名，
// 镜像名不拼分组前缀（导入后分组进「系统类别」，名字进「镜像版本」）。
func (p *mofangPlugin) nodeImageGroups(ctx context.Context, node string) ([]plugin.UpstreamImage, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/node_images?type=node&id="+url.QueryEscape(node), nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		hlog.CtxWarnf(ctx, "mofang node_images: http %d %s", status, truncate(data))
		return nil, fmt.Errorf("mofang node_images: 上游返回 http %d", status)
	}
	out := []plugin.UpstreamImage{}
	for _, g := range extractList(data) {
		gname := anyToStr(g["name"])
		for _, img := range toMapSlice(g["image"]) {
			id := anyToStr(img["id"])
			if id == "" {
				continue
			}
			name := anyToStr(img["name"])
			if name == "" {
				name = id
			}
			out = append(out, plugin.UpstreamImage{ID: id, Name: name, Group: gname})
		}
	}
	return out, nil
}

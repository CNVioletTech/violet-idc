package provisioner

// Proxmox VE 的交付模块能力（探测 / 镜像目录），全部只读。
// 可用区的上游位置候选走商品开通参数里标了 Placement 的字段（proxmox.go 的清单）。

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

var (
	_ plugin.EndpointProber = (*proxmoxPlugin)(nil)
	_ plugin.ImageCatalog   = (*proxmoxPlugin)(nil)
)

// ProbeEndpoint GET /version：最轻的带令牌调用，令牌不对 PVE 回 401。
func (p *proxmoxPlugin) ProbeEndpoint(ctx context.Context) error {
	data, err := p.pveDo(ctx, http.MethodGet, "version", nil)
	if err != nil {
		return err
	}
	var v struct {
		Version string `json:"version"`
	}
	_ = sonic.Unmarshal(data, &v)
	if v.Version == "" {
		return errors.New("proxmox version: 响应里没有版本号，地址可能不是 PVE API")
	}
	return nil
}

// ListImages 集群里全部模板（template=1 的虚拟机）。vmid 集群内唯一，不需要节点。
func (p *proxmoxPlugin) ListImages(ctx context.Context, _ map[string]string) ([]plugin.UpstreamImage, error) {
	data, err := p.pveDo(ctx, http.MethodGet, "cluster/resources?type=vm", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.UpstreamImage, 0, 8)
	for _, it := range list {
		if anyToStr(it["template"]) != "1" {
			continue
		}
		vmid := anyToStr(it["vmid"])
		if vmid == "" {
			continue
		}
		name := anyToStr(it["name"])
		if name == "" {
			name = "vm-" + vmid
		}
		out = append(out, plugin.UpstreamImage{ID: vmid, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

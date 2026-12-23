package provisioner

// 魔方云：过户以后把机器改到新主人的用户名下（plugin.OwnerChanger）。只在开了「按客户归属开通」时用得上（默认关）。
//
// 接口照官方 V10 对接模块的产品转移写：
//
//	PUT v1/clouds/{id}/users {uid, vpc_ips} → {taskid}   vpc_ips：VPC 网络的机器传原来那个 VPC 的网段，经典网络传空
//	GET v1/tasks/{taskid}                  → {status}    0、1 进行中，2 成功，其余失败
//	GET v1/clouds/{id}                     → {user_id, network:[{vpc}]}

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

var _ plugin.OwnerChanger = (*mofangPlugin)(nil)

// OwnedByCustomer 实现 plugin.OwnerChanger。
func (p *mofangPlugin) OwnedByCustomer() bool { return p.perCustomer() }

// ChangeOwner 实现 plugin.OwnerChanger。
func (p *mofangPlugin) ChangeOwner(ctx context.Context, ref plugin.ResourceRef, tenantID int64, taskID string) (plugin.OwnerChange, error) {
	if taskID != "" {
		data, status, err := p.httpDo(ctx, http.MethodGet, "v1/tasks/"+url.PathEscape(taskID), nil)
		switch {
		case err != nil:
			return plugin.OwnerChange{TaskID: taskID}, err
		case status == http.StatusNotFound:
			// 任务记录没了：按机器现在的主人判断
		case status < 200 || status >= 300:
			return plugin.OwnerChange{TaskID: taskID}, fmt.Errorf("mofang: 查改归属任务 %s: http %d %s", taskID, status, truncate(data))
		default:
			switch st := anyToStr(mofangObject(data)["status"]); st {
			case "0", "1":
				return plugin.OwnerChange{TaskID: taskID}, nil
			case "2":
			case "":
				return plugin.OwnerChange{TaskID: taskID}, fmt.Errorf("mofang: 改归属任务 %s 的回包里没有状态: %s", taskID, truncate(data))
			default:
				return plugin.OwnerChange{}, fmt.Errorf("mofang: 改归属任务 %s 没做成（status=%s），原因看魔方云的任务日志", taskID, st)
			}
		}
	}
	uid, err := p.customerClientID(ctx, tenantID)
	if err != nil {
		return plugin.OwnerChange{}, err
	}
	if uid <= 0 {
		return plugin.OwnerChange{}, errors.New("mofang: 没有拿到新主人的魔方云用户")
	}
	d := p.detail(ctx, ref.ExternalID)
	if d == nil {
		return plugin.OwnerChange{}, fmt.Errorf("mofang: 读不到机器 %s 现在的主人", ref.ExternalID)
	}
	if anyToStr(d["user_id"]) == strconv.Itoa(uid) {
		return plugin.OwnerChange{Done: true}, nil
	}
	ips, err := p.vpcIPs(ctx, d)
	if err != nil {
		return plugin.OwnerChange{}, err
	}
	data, status, err := p.httpDo(ctx, http.MethodPut, "v1/clouds/"+ref.ExternalID+"/users", map[string]any{"uid": uid, "vpc_ips": ips})
	if err != nil {
		return plugin.OwnerChange{}, err
	}
	if status < 200 || status >= 300 {
		return plugin.OwnerChange{}, fmt.Errorf("mofang: 改归属失败: http %d %s", status, truncate(data))
	}
	return plugin.OwnerChange{TaskID: anyToStr(mofangObject(data)["taskid"])}, nil
}

// vpcIPs 机器所在 VPC 的网段；不在 VPC 里的返回空。
func (p *mofangPlugin) vpcIPs(ctx context.Context, d map[string]any) (string, error) {
	nets, _ := d["network"].([]any)
	if len(nets) == 0 {
		return "", nil
	}
	first, _ := nets[0].(map[string]any)
	vpc := int64(anyToFloat(first["vpc"]))
	if vpc <= 0 {
		return "", nil
	}
	data, err := p.getJSON(ctx, fmt.Sprintf("v1/vpc_networks/%d", vpc))
	if err != nil {
		return "", err
	}
	return anyToStr(mofangObject(data)["ips"]), nil
}

// mofangObject 响应对象；外层套了一层 data 的取里面那层。
func mofangObject(data []byte) map[string]any {
	var obj map[string]any
	if sonic.Unmarshal(data, &obj) != nil {
		return map[string]any{}
	}
	if d, ok := obj["data"].(map[string]any); ok {
		return d
	}
	return obj
}

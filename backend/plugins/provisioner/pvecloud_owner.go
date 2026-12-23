package provisioner

// PVE Cloud：过户以后把机器改到新主人的用户名下（plugin.OwnerChanger）。
//
//	GET  /api/v1/users/by-external?source=smart&id=<租户>  → {id, tenantId}
//	GET  /api/v1/instances/{id}                           → {tenantId, status}
//	POST /api/v1/instances/{id}/transfer {userId}         → {taskId}（管理员接口）
//	GET  /api/v1/tasks/{taskId}                           → {status}
//
// 改归属是异步任务：关机 → 换到新主人的网络 → 重新分配内网 IP → 开机，最后才换主人；期间实例状态是 transferring。
// 上游没有防重：正在改的时候再调会再起一个，所以发起前先看实例状态。已经是这个主人的上游回 400。
// 上游改失败时实例标成 error、主人不变。这个状态下再改，上游不会先关机、也不会再开机，机器的网络会不对，
// 所以不自动重发，请人到上游处理好再重试。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.OwnerChanger = (*pvecloudPlugin)(nil)

// OwnedByCustomer 实现 plugin.OwnerChanger。
func (p *pvecloudPlugin) OwnedByCustomer() bool { return p.perCustomer() }

// ChangeOwner 实现 plugin.OwnerChanger。
func (p *pvecloudPlugin) ChangeOwner(ctx context.Context, ref plugin.ResourceRef, tenantID int64, taskID string) (plugin.OwnerChange, error) {
	if taskID != "" {
		t, err := p.getTask(ctx, taskID)
		switch {
		case err != nil && pvErrStatus(err) != http.StatusNotFound:
			return plugin.OwnerChange{TaskID: taskID}, err
		case err != nil:
			// 任务记录没了（被清理）：按实例现在的状态判断
		default:
			switch strings.ToLower(t.Status) {
			case "success":
			case "failed", "cancelled":
				return plugin.OwnerChange{}, fmt.Errorf("%w：PVE Cloud 改归属没做完（%s），机器在上游可能是错误状态，请到 PVE Cloud 处理好再点「手动重试」",
					plugin.ErrNeedsManual, firstNonBlank(t.Error, t.Message, t.Status))
			default:
				return plugin.OwnerChange{TaskID: taskID}, nil
			}
		}
	}
	userID, upTenant, err := p.customerUser(ctx, tenantID)
	if err != nil {
		return plugin.OwnerChange{}, err
	}
	inst, err := p.instance(ctx, ref.ExternalID)
	if err != nil {
		return plugin.OwnerChange{}, err
	}
	switch status := strings.ToLower(inst.Status); {
	case status == "transferring":
		return plugin.OwnerChange{}, nil // 正在改（上次发起的回包丢了，或别人在改）：等它做完再看
	case upTenant != "" && inst.TenantID == upTenant:
		return plugin.OwnerChange{Done: true}, nil
	case status == "error":
		return plugin.OwnerChange{}, fmt.Errorf("%w：机器在 PVE Cloud 是错误状态，请到 PVE Cloud 处理好再点「手动重试」", plugin.ErrNeedsManual)
	case status == "creating" || status == "deleting":
		return plugin.OwnerChange{}, fmt.Errorf("pvecloud: 实例 %s 状态是 %s，暂时不能改归属", ref.ExternalID, status)
	}
	var r struct {
		TaskID string `json:"taskId"`
	}
	if err := p.postInto(ctx, http.MethodPost, "/api/v1/instances/"+ref.ExternalID+"/transfer", map[string]any{"userId": userID}, "", &r); err != nil {
		if pvErrStatus(err) == http.StatusBadRequest && strings.Contains(pvErrMessage(err), "already belongs") {
			return plugin.OwnerChange{Done: true}, nil
		}
		return plugin.OwnerChange{}, err
	}
	return plugin.OwnerChange{TaskID: r.TaskID}, nil
}

// customerUser 租户在 PVE Cloud 的用户 id 和它的 tenantId（实例的归属按 tenantId 比）；没有用户先建。
// 不走本地映射：映射里没有 tenantId，上游删过重建的话也是旧的。
func (p *pvecloudPlugin) customerUser(ctx context.Context, tenantID int64) (userID, upTenant string, err error) {
	if tenantID <= 0 {
		return "", "", errors.New("pvecloud: 改归属需要租户 ID")
	}
	extID := strconv.FormatInt(tenantID, 10)
	u, err := p.externalUser(ctx, extID)
	if err != nil {
		return "", "", err
	}
	if u.ID == "" {
		if _, err := p.createCustomerUser(ctx, tenantID); err != nil {
			return "", "", err
		}
		if u, err = p.externalUser(ctx, extID); err != nil {
			return "", "", err
		}
		if u.ID == "" {
			return "", "", errors.New("pvecloud: 客户用户建好了却查不到")
		}
	}
	saveProvisionerAccountStr(ctx, tenantID, pvecloudName, p.endpointKey(), u.ID, u.Username)
	return u.ID, u.TenantID, nil
}

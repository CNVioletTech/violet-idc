package approval_service

// 审批流程的数据结构（两个版本都有）：步骤、流程、库里的一行、步骤的展示。审批引擎拿它们拍进度快照、核对第几步，
// 社区版固定 1 步、不限角色（factoryFlow）。
//
// 读、存多步配置（approval_flows）和让多步生效的那部分在 flow_pro.go（商业版），社区版换成 flow_community.go 的桩：
// 一律出厂配置、多步不生效、库里留着的多步配置和快照都不用（主人 2026-12-03 定：多步配置的实现不进开源社区版源码）。

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
)

// 每类最多几步。
const maxSteps = 3

// Step 一步审核：名称 + 哪些角色能审（空 = 谁能审跟改造前一样：持有该类原审批权限点的角色）。
type Step struct {
	Name    string  `json:"name"`
	RoleIDs []int64 `json:"role_ids"`
}

// Flow 一类审批的流程。
type Flow struct {
	Steps             []Step `json:"steps"`
	AllowSameApprover bool   `json:"allow_same_approver"`
}

// factoryFlow 出厂配置：1 步、不限角色（按原权限点）、可以连审——行为与改造前一致。
func factoryFlow() Flow {
	return Flow{Steps: []Step{{Name: "审核", RoleIDs: []int64{}}}, AllowSameApprover: true}
}

func (f Flow) total() int { return len(f.Steps) }

func (f Flow) step(n int) Step {
	if n < 1 || n > len(f.Steps) {
		return Step{RoleIDs: []int64{}}
	}
	return f.Steps[n-1]
}

func (f Flow) stepsJSON() string {
	b, err := sonic.MarshalString(f.Steps)
	if err != nil {
		return "[]"
	}
	return b
}

// parseSteps 读库里存的步骤；不合规（空、超过 3 步、解析失败）一律回 nil，调用方回落出厂配置。
func parseSteps(raw string) []Step {
	var s []Step
	if err := sonic.UnmarshalString(raw, &s); err != nil || len(s) < 1 || len(s) > maxSteps {
		return nil
	}
	for i := range s {
		if s[i].RoleIDs == nil {
			s[i].RoleIDs = []int64{}
		}
		if s[i].Name == "" {
			s[i].Name = defaultStepName(i+1, len(s))
		}
	}
	return s
}

func defaultStepName(n, total int) string {
	if total == 1 {
		return "审核"
	}
	return "第 " + strconv.Itoa(n) + " 步"
}

// flowRow 库里的一行配置。
type flowRow struct {
	Flow
	Exists    bool
	UpdatedBy int64
	UpdatedAt time.Time
}

// RoleRef 角色的 ID 与名称（已删除的角色名称后标「已删除」，配置里留着但没人能用它审）。
type RoleRef struct {
	Id      int64  `json:"id"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}

// roleNames 批量取角色名称（含已软删的）。
func roleNames(ctx context.Context, ids []int64) map[int64]RoleRef {
	out := map[int64]RoleRef{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, name, deleted FROM roles WHERE id = ANY($1)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var r RoleRef
		if rows.Scan(&r.Id, &r.Name, &r.Deleted) == nil {
			out[r.Id] = r
		}
	}
	return out
}

// StepView 配置页 / 详情里的一步。
type StepView struct {
	Step    int       `json:"step"`
	Name    string    `json:"name"`
	RoleIDs []int64   `json:"role_ids"`
	Roles   []RoleRef `json:"roles"`
	// AnyoneWithPermission 没配角色：持有该类原审批权限点的角色都能审（出厂即如此）
	AnyoneWithPermission bool `json:"anyone_with_permission"`
}

func stepViews(ctx context.Context, f Flow) []StepView {
	var ids []int64
	for _, s := range f.Steps {
		ids = append(ids, s.RoleIDs...)
	}
	names := roleNames(ctx, ids)
	out := make([]StepView, 0, len(f.Steps))
	for i, s := range f.Steps {
		v := StepView{Step: i + 1, Name: s.Name, RoleIDs: s.RoleIDs, Roles: []RoleRef{}, AnyoneWithPermission: len(s.RoleIDs) == 0}
		for _, id := range s.RoleIDs {
			r, ok := names[id]
			if !ok {
				r = RoleRef{Id: id, Name: "#" + strconv.FormatInt(id, 10), Deleted: true}
			}
			v.Roles = append(v.Roles, r)
		}
		out = append(out, v)
	}
	return out
}

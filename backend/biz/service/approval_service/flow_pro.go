package approval_service

// 多步审核配置（商业版）：读、存每类的审批流程（approval_flows），让配置的多步生效。
// 社区版构建里换成 flow_community.go 的桩（一律出厂 1 步、多步不生效），这个文件不进开源社区版的源码
// （主人 2026-12-03 定）。审批引擎本身（engine.go、query.go）两个版本共用，只经 loadFlow / multiStepOn 拿配置。

import (
	"context"
	"unicode/utf8"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5"
)

// multiStepOn 多步配置在本构建里生不生效（商业版看版本表；社区版恒为 false，见 flow_community.go）。
func multiStepOn() bool { return edition.FinanceHas(edition.FinanceApprovalMultiStep) }

// loadFlow 一类审批当前生效的配置。没配过 / 配坏了回落出厂配置（社区版的实现见 flow_community.go）。
func loadFlow(ctx context.Context, bizType string) (flowRow, error) {
	out := flowRow{Flow: factoryFlow()}
	if !multiStepOn() {
		return out, nil
	}
	var raw string
	var allow bool
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT steps::text, allow_same_approver, updated_by, updated_at FROM approval_flows WHERE biz_type = $1`, bizType).
		Scan(&raw, &allow, &out.UpdatedBy, &out.UpdatedAt)
	if err == pgx.ErrNoRows {
		return out, nil
	}
	if err != nil {
		if isUndefinedTable(err) {
			return out, nil
		}
		return out, err
	}
	out.Exists = true
	if steps := parseSteps(raw); steps != nil {
		out.Steps, out.AllowSameApprover = steps, allow
	}
	return out, nil
}

// FlowView 配置页的一类。
type FlowView struct {
	Type              string     `json:"type"`
	Title             string     `json:"title"`
	Steps             []StepView `json:"steps"`
	AllowSameApprover bool       `json:"allow_same_approver"`
	IsDefault         bool       `json:"is_default"` // 没配过，用的是出厂配置
	RejectSupported   bool       `json:"reject_supported"`
	ApproveAuthority  string     `json:"approve_authority"` // 步骤没配角色时按这个权限点
	RejectAuthority   string     `json:"reject_authority"`
	InProgress        int64      `json:"in_progress"` // 已经开始审、还没走完的单据数（它们按开始时的配置走完）
	UpdatedBy         int64      `json:"updated_by"`
	UpdatedAt         string     `json:"updated_at"`
}

func flowView(ctx context.Context, k *Kind, fr flowRow) FlowView {
	v := FlowView{
		Type: k.Type, Title: k.Title, Steps: stepViews(ctx, fr.Flow), AllowSameApprover: fr.AllowSameApprover,
		IsDefault: !fr.Exists, RejectSupported: k.RejectSupported(),
		ApproveAuthority: k.ApproveAuthority, RejectAuthority: k.RejectAuthority, UpdatedBy: fr.UpdatedBy,
	}
	if fr.Exists {
		v.UpdatedAt = fmtTime(fr.UpdatedAt)
	}
	// 进行中：进度表里还在审、原单据也还是待审的
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM approval_progress p JOIN (`+k.listSQL+`) u ON u.biz_id = p.biz_id
		WHERE p.biz_type = $1 AND p.status = 'pending' AND u.status = 'pending'`, k.Type).Scan(&v.InProgress)
	return v
}

// ListFlows GET /admin/approval-flows：本构建里每一类的流程配置。
func ListFlows(ctx context.Context) ([]FlowView, *Fail) {
	if !multiStepOn() {
		return nil, fail(code.ApprovalFlowUnavailable)
	}
	out := []FlowView{}
	for _, k := range availableKinds() {
		fr, err := loadFlow(ctx, k.Type)
		if err != nil {
			return nil, fail(code.ApprovalSaveFailed)
		}
		out = append(out, flowView(ctx, k, fr))
	}
	return out, nil
}

// SaveFlowReq PUT /admin/approval-flows/:type 的请求体。
type SaveFlowReq struct {
	Steps             []Step `json:"steps"`
	AllowSameApprover *bool  `json:"allow_same_approver"` // 不传：单步 = 可以连审（出厂值），多步 = 不可以（已保存的多步配置保留原值）
}

// CanEditFlows 这个人能不能改审批流程：只有超级管理员能改（主人 2026-12-03 定，安全检查第 8 条）。
// 流程决定「谁来审、几步、能否连审」，有流程配置权限点的人要是能改，就能把自己的角色配进每一步、再打开连审，
// 多步审核形同虚设。查看照旧按「审批流程-查看」权限点。配置页据此（列表接口的 can_edit）隐藏非超管的保存按钮。
func CanEditFlows(ctx context.Context, c *app.RequestContext) bool {
	a := loadActor(ctx, c)
	return a != nil && a.Super
}

// SaveFlow 保存一类的流程配置。只影响还没开始审的单据：已经审过一步的按开始时拍下的快照走完。
// 只有超级管理员能改（CanEditFlows），不管有没有「审批流程-修改」权限点；改动由管理端操作日志记下（谁、什么时候、改成什么），
// approval_flows.updated_by 也记着最后改的人。
func SaveFlow(ctx context.Context, c *app.RequestContext, bizType string, req SaveFlowReq) (*FlowView, *Fail) {
	if !multiStepOn() {
		return nil, fail(code.ApprovalFlowUnavailable)
	}
	if !CanEditFlows(ctx, c) {
		return nil, fail(code.ApprovalFlowSuperOnly)
	}
	operatorID := utils.CurrentAdminID(c)
	k := kindFor(bizType)
	if k == nil {
		return nil, fail(code.ApprovalTypeUnknown)
	}
	if len(req.Steps) < 1 || len(req.Steps) > maxSteps {
		return nil, fail(code.ApprovalFlowStepsInvalid)
	}
	steps := make([]Step, 0, len(req.Steps))
	var all []int64
	for i, s := range req.Steps {
		name := clip(s.Name, 1000)
		if utf8.RuneCountInString(name) > 32 {
			return nil, fail(code.ApprovalFlowNameTooLong)
		}
		if name == "" {
			name = defaultStepName(i+1, len(req.Steps))
		}
		seen := map[int64]bool{}
		ids := []int64{}
		for _, id := range s.RoleIDs {
			if id <= 0 {
				return nil, fail(code.ApprovalFlowRoleInvalid)
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		all = append(all, ids...)
		steps = append(steps, Step{Name: name, RoleIDs: ids})
	}
	// 角色必须存在且没删
	if len(all) > 0 {
		names := roleNames(ctx, all)
		for _, id := range all {
			if r, ok := names[id]; !ok || r.Deleted {
				return nil, fail(code.ApprovalFlowRoleInvalid)
			}
		}
	}
	// 能否连审：传了按传的。不传时（安全检查第 6 条）——单步和出厂一样可以（只有一步，连审无从谈起）；
	// 多步默认不可以，同一个人审完第 1 步再审第 2 步，多步就形同虚设。这一类已经保存过多步配置的，不传就保留
	// 原来存的值，不被这次保存改掉。
	allow := len(steps) == 1
	if req.AllowSameApprover != nil {
		allow = *req.AllowSameApprover
	} else if len(steps) > 1 {
		var stored bool
		var storedSteps int
		if err := globals.DB.Pool.QueryRow(ctx, `
			SELECT allow_same_approver, jsonb_array_length(steps) FROM approval_flows WHERE biz_type = $1`, k.Type).
			Scan(&stored, &storedSteps); err == nil && storedSteps > 1 {
			allow = stored
		}
	}
	f := Flow{Steps: steps, AllowSameApprover: allow}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO approval_flows (biz_type, steps, allow_same_approver, updated_by, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, $4, NOW(), NOW())
		ON CONFLICT (biz_type) DO UPDATE
		   SET steps = EXCLUDED.steps, allow_same_approver = EXCLUDED.allow_same_approver,
		       updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		k.Type, f.stepsJSON(), allow, operatorID); err != nil {
		return nil, fail(code.ApprovalSaveFailed)
	}
	fr, err := loadFlow(ctx, k.Type)
	if err != nil {
		return nil, fail(code.ApprovalSaveFailed)
	}
	v := flowView(ctx, k, fr)
	return &v, nil
}

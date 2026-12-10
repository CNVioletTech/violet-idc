package approval_service

// 社区版：没有多步审核配置。每类固定 1 步、不限角色（出厂配置），库里留着的多步配置（approval_flows）
// 和已开始审的多步快照都不生效。读、存多步配置的实现在 flow_pro.go（商业版），不进开源社区版的源码。

import "context"

// multiStepOn 社区版恒为 false。
func multiStepOn() bool { return false }

// loadFlow 社区版一律出厂配置，不读 approval_flows。
func loadFlow(context.Context, string) (flowRow, error) {
	return flowRow{Flow: factoryFlow()}, nil
}

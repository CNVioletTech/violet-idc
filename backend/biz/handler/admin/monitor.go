package admin

import (
	"context"
	"runtime"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
)

// GetSystemInfo 获取系统监控信息
func GetSystemInfo(ctx context.Context, c *app.RequestContext) {
	// CPU
	cpuPercent, _ := cpu.Percent(time.Second, false)
	cpuCount, _ := cpu.Counts(true)

	// Memory
	vmem, _ := mem.VirtualMemory()

	// Disk
	diskInfo, _ := disk.Usage("/")

	// Host
	hostInfo, _ := host.Info()

	// Go runtime
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	utils.Ok(ctx, c, code.Success, map[string]any{
		"cpu": map[string]any{
			"cores":   cpuCount,
			"percent": cpuPercent,
		},
		"memory": map[string]any{
			"total":   vmem.Total,
			"used":    vmem.Used,
			"free":    vmem.Free,
			"percent": vmem.UsedPercent,
		},
		"disk": map[string]any{
			"total":   diskInfo.Total,
			"used":    diskInfo.Used,
			"free":    diskInfo.Free,
			"percent": diskInfo.UsedPercent,
		},
		"host": map[string]any{
			"hostname": hostInfo.Hostname,
			"os":       hostInfo.OS,
			"platform": hostInfo.Platform,
			"uptime":   hostInfo.Uptime,
		},
		"go": map[string]any{
			"version":    runtime.Version(),
			"goroutines": runtime.NumGoroutine(),
			"alloc":      m.Alloc,
			"sys":        m.Sys,
			"gc_count":   m.NumGC,
		},
	})
}

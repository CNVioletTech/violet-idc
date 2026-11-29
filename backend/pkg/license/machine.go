// Package license 授权客户端：离线验证 + 定期回连续签 + 宽限期 + 只读降级。
package license

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"sort"
	"strings"
)

// MachineID 生成本机机器码。
//
// 要求是"同一台机器每次算出来一样，换一台就不一样"。难点全在**稳定性**上：
// 容器重建、网卡热插拔、云主机迁移都不该让机器码变——一变就等于授权失效，
// 客户半夜被叫醒。所以优先用最不易变的来源，逐级降级：
//
//  1. /etc/machine-id —— systemd 装机时生成，重启不变。容器里由镜像或
//     宿主挂载决定（docker-compose.prod.yml 以只读挂载了宿主的那份）
//  2. 主板序列号 —— 物理机最稳，但容器/云主机里通常读不到
//  3. 首个非回环网卡 MAC —— **只在前两项都读不到时才用**。容器里的 MAC
//     每次重建都换（docker 按分配到的 IP 派生 MAC），混进去等于
//     "每次 docker compose up --build 授权就失效"
//
// 混合多个因子再哈希：任何单一因子读不到时仍能算出值，
// 而不是直接失败。哈希是为了不把主板序列号这类硬件信息明文发出去。
func MachineID() string {
	var parts []string

	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil {
			if v := strings.TrimSpace(string(b)); v != "" {
				parts = append(parts, "mid:"+v)
				break
			}
		}
	}

	// DMI 主板/产品 UUID。容器里一般没有权限或文件不存在，读不到就跳过。
	for _, p := range []string{
		"/sys/class/dmi/id/product_uuid",
		"/sys/class/dmi/id/board_serial",
	} {
		if b, err := os.ReadFile(p); err == nil {
			v := strings.TrimSpace(string(b))
			// 虚拟机常见的全零/占位值没有区分度，用了等于所有机器同一个码
			if v != "" && v != "None" && !strings.HasPrefix(v, "00000000-0000") {
				parts = append(parts, "dmi:"+v)
				break
			}
		}
	}

	if len(parts) == 0 {
		if mac := firstMAC(); mac != "" {
			parts = append(parts, "mac:"+mac)
		}
	}

	if len(parts) == 0 {
		// 全都读不到（极端受限的容器）。用主机名兜底——区分度差，
		// 但总好过返回空串让所有机器共用一个码。
		h, _ := os.Hostname()
		parts = append(parts, "host:"+h)
	}

	sort.Strings(parts) // 顺序无关，避免因来源顺序变化算出不同值
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return "MC-" + hex.EncodeToString(sum[:])[:16]
}

func firstMAC() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	// 按名字排序：内核给出的顺序不保证稳定，排序后同一台机器每次取到同一块网卡
	sort.Slice(ifaces, func(i, j int) bool { return ifaces[i].Name < ifaces[j].Name })
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 || len(ifc.HardwareAddr) == 0 {
			continue
		}
		name := ifc.Name
		// 这些是虚拟网卡，随容器/网络配置来去，拿来当机器码会漂移
		if strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") ||
			strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "virbr") ||
			strings.HasPrefix(name, "cni") || strings.HasPrefix(name, "flannel") ||
			strings.HasPrefix(name, "tun") || strings.HasPrefix(name, "tap") {
			continue
		}
		return ifc.HardwareAddr.String()
	}
	return ""
}

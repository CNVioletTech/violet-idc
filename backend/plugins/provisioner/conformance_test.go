package provisioner

import (
	"testing"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/conformance"
)

// TestProxmoxConformance 用假 PVE 跑一致性套件：新接渠道照这个写一份即可。
func TestProxmoxConformance(t *testing.T) {
	srv, _, _ := newPVEServer(t)
	defer srv.Close()
	conformance.Run(t, newTestProxmox(srv.URL), plugin.ProvisionRequest{
		InstanceNo: "CONF-PVE-1",
		Specs:      map[string]any{"cpu": 2, "memory_gb": 4, "disk_gb": 40},
		Extra:      map[string]any{"node": "pve1", "template": "100", "storage": "local-lvm", "bridge": "vmbr0"},
	}, conformance.Options{})
}

package plugin

import "testing"

func TestIsCustomerAccessKey(t *testing.T) {
	for k, want := range map[string]bool{
		"main_ip": true, "password": true, "password_enc": true, "ci_password": true, "ci_password_enc": true,
		"mainip": true, "rootpassword_enc": true, "panel": true, "panel_url": true, "os_icon": true, "ips": true,
		"upstream_order_id": false, "upstream_name": false, "upstream_invoice_id": false, "node": false, "vmid": false,
		"security_group": false, "downstream_host_id": false, "reused": false, "": false, "_enc": false,
	} {
		if got := IsCustomerAccessKey(k); got != want {
			t.Errorf("IsCustomerAccessKey(%q) = %v，应为 %v", k, got, want)
		}
	}
}

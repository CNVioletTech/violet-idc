package provisioner

import (
	"strings"
	"testing"
)

func TestUpstreamUsername(t *testing.T) {
	if got := upstreamUsername(&customerContact{Email: "A@B.com", Phone: "13800000000"}, 7); got != "a@b.com" {
		t.Fatalf("email first: %s", got)
	}
	if got := upstreamUsername(&customerContact{Phone: "13800000000"}, 7); got != "13800000000" {
		t.Fatalf("phone fallback: %s", got)
	}
	if got := upstreamUsername(&customerContact{}, 7); got != "smart_7" {
		t.Fatalf("tenant fallback: %s", got)
	}
}

func TestPanelURLAndEndpointKey(t *testing.T) {
	p := (&mofangPlugin{}).WithConfig(map[string]string{"base_url": "https://cloud.example.com/AbCd1234/"}).(*mofangPlugin)
	if got := p.panelURL(); got != "https://cloud.example.com/user/" {
		t.Fatalf("panel url: %s", got)
	}
	if got := p.endpointKey(); got != "cloud.example.com/AbCd1234" {
		t.Fatalf("endpoint key: %s", got)
	}
	p2 := (&mofangPlugin{}).WithConfig(map[string]string{"base_url": "https://x.y", "customer_panel_url": "https://panel.y/"}).(*mofangPlugin)
	if p2.panelURL() != "https://panel.y/" {
		t.Fatal("configured panel url should win")
	}
	if p2.perCustomer() {
		t.Fatal("per_customer default off")
	}
}

func TestRandomPassword(t *testing.T) {
	pw, err := randomPassword()
	if err != nil || len(pw) != 16 {
		t.Fatalf("pw=%q err=%v", pw, err)
	}
	for _, set := range []string{"abcdefghjkmnpqrstuvwxyz", "ABCDEFGHJKLMNPQRSTUVWXYZ", "23456789", "!@#%^*"} {
		if !strings.ContainsAny(pw, set) {
			t.Fatalf("missing class %q in %q", set, pw)
		}
	}
}

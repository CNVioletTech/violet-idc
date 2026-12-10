package edition

import "testing"

func TestDeliveryHas(t *testing.T) {
	for _, k := range []string{DeliveryEndpointTest, DeliveryEndpointProbe, DeliveryEndpointImpact, DeliveryZones, DeliveryImages, DeliveryTasks} {
		if !DeliveryHas(k) {
			t.Errorf("%s 两个版本都该有", k)
		}
	}
	// 下单实名检查跟着实名功能走：商业版有、社区版没有
	if DeliveryHas(DeliveryRealNameGate) != !IsCommunity() {
		t.Errorf("下单实名检查：社区版=%v 时 DeliveryHas=%v", IsCommunity(), DeliveryHas(DeliveryRealNameGate))
	}
	if DeliveryHas("delivery.no_such_thing") {
		t.Error("没登记的键应一律 false")
	}
	if len(DeliveryCapabilities()) != 7 {
		t.Errorf("功能表应有 7 项，得到 %v", DeliveryCapabilities())
	}
}

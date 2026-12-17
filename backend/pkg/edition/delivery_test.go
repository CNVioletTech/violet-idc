package edition

import "testing"

func TestDeliveryHas(t *testing.T) {
	for _, k := range []string{DeliveryEndpointTest, DeliveryEndpointProbe, DeliveryEndpointImpact, DeliveryZones, DeliveryImages, DeliveryTasks, DeliveryRealNameGate} {
		if !DeliveryHas(k) {
			t.Errorf("%s 应该有（只有一个版本，登记了的全部都有）", k)
		}
	}
	if DeliveryHas("delivery.no_such_thing") {
		t.Error("没登记的键应一律 false")
	}
	if len(DeliveryCapabilities()) != 7 {
		t.Errorf("功能表应有 7 项，得到 %v", DeliveryCapabilities())
	}
}

package cart_service

import "testing"

func TestAllocateDiscount(t *testing.T) {
	// 适用行 0、2：100 + 50 = 150，抵扣 10 → 6.67 / 3.33（末行吃余数，合计精确）
	got := allocateDiscount("10.00", []string{"100.00", "999.00", "50.00"}, []int{0, 2})
	if got[0] != "6.67" || got[2] != "3.33" || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	if len(allocateDiscount("0.00", []string{"1"}, []int{0})) != 0 {
		t.Fatal("无抵扣不应分摊")
	}
	// 取整后前面的行已经分完，末行只拿剩下的（不会出现负数，合计仍精确）
	got = allocateDiscount("0.02", []string{"0.01", "0.01", "0.01"}, []int{0, 1, 2})
	if got[0] != "0.01" || got[1] != "0.01" || got[2] != "0.00" {
		t.Fatalf("got %v", got)
	}
}

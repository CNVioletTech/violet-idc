package live

import "testing"

func TestNotify(t *testing.T) {
	Send = nil
	Notify(ModuleOrders, 1, 2) // 未注入时不能 panic

	var got Event
	Send = func(ev Event) { got = ev }
	Notify(ModuleTickets, 7, 9)
	if got.Module != ModuleTickets || got.TenantID != 7 || got.ID != 9 || got.At == 0 {
		t.Fatalf("事件不对: %+v", got)
	}
}

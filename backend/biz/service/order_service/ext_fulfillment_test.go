package order_service

import "testing"

// 一张订单里同时有域名行、邮箱行时，总状态由各业务的分项合出来，谁后写都不会盖掉别人的结果。
func TestMergeFulfillment(t *testing.T) {
	for _, c := range []struct {
		parts map[string]string
		want  string
	}{
		{nil, ""},
		{map[string]string{"domain": FulfillDone}, FulfillDone},
		{map[string]string{"domain": FulfillDone, "mail": FulfillProcessing}, FulfillProcessing},
		{map[string]string{"domain": FulfillSuspended, "mail": FulfillDone}, FulfillSuspended},
		{map[string]string{"domain": FulfillProcessing, "mail": FulfillSuspended}, FulfillProcessing},
		{map[string]string{"domain": FulfillDone, "mail": FulfillDone}, FulfillDone},
		{map[string]string{"domain": FulfillFailed, "mail": FulfillFailed}, FulfillFailed},
		{map[string]string{"domain": FulfillDone, "mail": FulfillFailed}, FulfillPartial},
		{map[string]string{"domain": FulfillPartial, "mail": FulfillDone}, FulfillPartial},
		{map[string]string{"domain": FulfillPartial}, FulfillPartial},
	} {
		if got := MergeFulfillment(c.parts); got != c.want {
			t.Errorf("MergeFulfillment(%v) = %q, want %q", c.parts, got, c.want)
		}
	}
}

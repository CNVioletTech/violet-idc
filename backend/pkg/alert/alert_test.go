package alert

import (
	"context"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// 告警必须真的被计数：这是运维配 rate()>0 告警的判据，
// 只打日志在没有日志告警的环境等于静默失败。
func TestMoneyfIncrementsCounter(t *testing.T) {
	before := testutil.ToFloat64(failures.WithLabelValues(ScenarioProvisionFailed))
	Moneyf(context.Background(), ScenarioProvisionFailed, "order=%d 测试", 123)
	after := testutil.ToFloat64(failures.WithLabelValues(ScenarioProvisionFailed))
	if after != before+1 {
		t.Fatalf("计数器未递增: before=%v after=%v", before, after)
	}
}

// 场景标签不得重复/为空，否则告警无法区分来源
func TestScenariosDistinct(t *testing.T) {
	all := []string{ScenarioProvisionFailed, ScenarioGatewayOrderFailed, ScenarioCouponRedeemFailed,
		ScenarioCommissionSettle, ScenarioRechargeCreditFail, ScenarioWithdrawPayoutFail,
		ScenarioReferralIndexMissing, ScenarioCommissionReverseShort, ScenarioMQConnectionLost, ScenarioRemoteSyncFailed, ScenarioDuplicatePayment}
	seen := map[string]bool{}
	for _, s := range all {
		if strings.TrimSpace(s) == "" {
			t.Fatal("场景标签为空")
		}
		if seen[s] {
			t.Fatalf("场景标签重复: %s", s)
		}
		seen[s] = true
	}
}

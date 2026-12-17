package provisioner

import "testing"

// 商业版的转售 / 证书渠道：魔方云、魔方 V10、老魔方财务、通用上游、XinSSL。
func TestDialGuard_ProPluginsBlockPrivateAtDial(t *testing.T) {
	saved := mofangTransport
	mofangTransport = nil // 走默认传输层（测试别处可能换成进程内假上游）
	defer func() { mofangTransport = saved }()
	runDialGuard(t, []string{"mofang", "zjmf", "mofang_finance", "upstream", "xinssl"})
}

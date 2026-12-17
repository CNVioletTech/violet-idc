package provisioner

// 两个魔方进货插件（zjmf / mofang_finance）共用的小工具：
// 下游身份（回推地址 / 令牌 / 下游主机 id）、JSON 参数解析、周期名映射。

import (
	"strings"

	"Printf/backend_template/pkg/interop/dsid"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// downstreamIdentity 魔方上游要求下游在下单时报上「我是谁」：
//
//   - downstream_url   下游地址，上游开通/暂停/续费后会往 {url}/console/v1/upstream/sync 回推
//   - downstream_token 下游给这台主机起的令牌，上游存进 host.downstream_info
//   - downstream_host_id / downstream_id 下游主机 id
//
// 上游用 token + host_id 判重（DELETE /console/v1/cart 探针），所以两者必须**可重算**：
// 同一实例重试开通时算出同一对值，上游才认得出「这单已经下过」。
// token 由接入点密钥 + 实例编号派生，不落库也不会撞。
type downstreamIdentity struct {
	URL      string
	Token    string
	HostID   int64
	ClientID int64
}

func newDownstreamIdentity(cfg map[string]string, secret string, req plugin.ProvisionRequest) downstreamIdentity {
	clientID := req.TenantID
	if clientID <= 0 {
		clientID = 1
	}
	u := strings.TrimRight(strings.TrimSpace(cfg["downstream_url"]), "/")
	if u == "" {
		// 上游把它当字符串存并尝试回推；给一个明确不可达的占位，日志里一眼能看出没配。
		// 配了的话应当是 https://本站域名/zjmf/downstream（本站在那里接收回推，见
		// biz/handler/zjmfcompat/downstream.go）。
		u = "https://downstream.invalid"
	}
	return downstreamIdentity{
		URL:      u,
		Token:    dsid.Token(secret, req.InstanceNo),
		HostID:   dsid.HostID(req.InstanceNo),
		ClientID: clientID,
	}
}

// accessDownstreamHostID 开通结果里带上下游主机 id（落到主机行 raw.downstream_host_id），
// 上游回推状态时按它找回实例。键名与 dsid 包及回推接收端约定一致。
const accessDownstreamHostID = "downstream_host_id"

// parseJSONObject 商品参数里的 JSON 对象（配置项、字段映射…）；空串 / 非对象返回空 map。
func parseJSONObject(v any) map[string]any {
	out := map[string]any{}
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			out[k] = val
		}
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return out
		}
		_ = sonic.Unmarshal([]byte(s), &out)
		if out == nil {
			out = map[string]any{}
		}
	}
	return out
}

// applySpecMap 按「本地规格 code → 上游键」映射，把客户选的规格并进上游配置项。
// 未映射的规格键不透传：上游模块的键名各不相同，乱传只会被拒。
func applySpecMap(target map[string]any, specMap map[string]any, specs map[string]any) {
	for local, up := range specMap {
		key := strings.TrimSpace(anyToStr(up))
		if key == "" {
			continue
		}
		v, ok := specs[local]
		if !ok || v == nil {
			continue
		}
		// 数据盘选「不加」（0）：整个 data_disk 不发。魔方云对 data_disk[0][size]=0
		// 会报「数据盘配置不存在」，不发才是"没有数据盘"。
		if strings.HasPrefix(key, "data_disk") && strings.TrimSpace(anyToStr(v)) == "0" {
			continue
		}
		// `a.b` = 上游要的是嵌套结构（魔方云的系统盘是 system_disk[size]）
		parts := strings.Split(key, ".")
		cur := target
		for i, part := range parts {
			if i == len(parts)-1 {
				cur[part] = v
				break
			}
			next, _ := cur[part].(map[string]any)
			if next == nil {
				next = map[string]any{}
				cur[part] = next
			}
			cur = next
		}
	}
}

// firstListInt 取数组第一个正整数（上游 host_ids / hostid 都是数组）。
func firstListInt(l []any) int64 {
	for _, it := range l {
		if n := int64(anyToFloat(it)); n > 0 {
			return n
		}
	}
	return 0
}

// splitIPs 上游用逗号串给附加 IP；也可能已经是数组。
func splitIPs(v any) []string {
	var out []string
	switch t := v.(type) {
	case []any:
		for _, it := range t {
			if s := strings.TrimSpace(anyToStr(it)); s != "" {
				out = append(out, s)
			}
		}
	case []string:
		for _, s := range t {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	case string:
		for _, s := range strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == ';' }) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// mfCycleNames 魔方两代系统共用的周期词汇（ResModuleLogic::localCycle）。
// 键是英文（老财务的 billingcycle / 我们本地的 billing_cycle），值是 v10 的中文周期名。
var mfCycleNames = map[string]string{
	"ontrial":      "试用",
	"onetime":      "一次性",
	"hour":         "小时",
	"day":          "天",
	"monthly":      "月付",
	"quarterly":    "季付",
	"semiannually": "半年付",
	"annually":     "年付",
	"biennially":   "两年付",
	"triennially":  "三年付",
	"fourly":       "四年付",
	"fively":       "五年付",
	"sixly":        "六年付",
	"sevenly":      "七年付",
	"eightly":      "八年付",
	"ninely":       "九年付",
	"tenly":        "十年付",
}

// mfCycleFromLocal 把本地周期名规整成魔方词汇。
//
// 本地口径是 hourly / monthly / quarterly / semi_annually / annually（见
// repo.service_instance_repo 的周期字符串），魔方那边半年付写作 semiannually、
// 小时/天写作 hour/day；对不上的原样返回，由调用方决定怎么兜底。
func mfCycleFromLocal(cycle string) string {
	switch c := strings.ToLower(strings.TrimSpace(cycle)); c {
	case "hourly":
		return "hour"
	case "daily":
		return "day"
	case "yearly", "year":
		return "annually"
	case "semi_annually", "semi-annually", "halfyearly", "semiannual":
		return "semiannually"
	default:
		return c
	}
}

// mfCycleSeconds 魔方周期词汇 → 时长（秒）。上游的价目表/周期列表都带时长，
// 按时长匹配比按运营自定义的周期名可靠得多。不认识的周期返回 0。
func mfCycleSeconds(cycle string) int64 {
	const day = int64(86400)
	switch mfCycleFromLocal(cycle) {
	case "hour":
		return 3600
	case "day":
		return day
	case "monthly":
		return 30 * day
	case "quarterly":
		return 90 * day
	case "semiannually":
		return 180 * day
	case "annually":
		return 365 * day
	case "biennially":
		return 730 * day
	case "triennially":
		return 1095 * day
	case "fourly":
		return 4 * 365 * day
	case "fively":
		return 5 * 365 * day
	}
	return 0
}

// mfCycleMonths 魔方周期词汇 → 月数（小时/天付为 0）。v10 的周期列表按 num+unit 给。
func mfCycleMonths(cycle string) int {
	switch mfCycleFromLocal(cycle) {
	case "monthly":
		return 1
	case "quarterly":
		return 3
	case "semiannually":
		return 6
	case "annually":
		return 12
	case "biennially":
		return 24
	case "triennially":
		return 36
	case "fourly":
		return 48
	case "fively":
		return 60
	}
	return 0
}

// mfSecondsClose 两个时长是否算同一个周期：月按 28~31 天都算，允许 ±2 天的口径差。
func mfSecondsClose(a, b int64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= 2*86400
}

// mfHostStatusToResource 魔方主机状态 → 平台 ResourceStatus.Status。
// 两代系统词汇相同：Unpaid / Pending / Active / Suspended / Deleted / Failed / Cancelled。
func mfHostStatusToResource(s string) string {
	switch strings.TrimSpace(s) {
	case "Active":
		return "running"
	case "Suspended":
		return "suspended"
	case "Pending", "Unpaid":
		return "operating"
	case "Deleted", "Cancelled", "Terminated":
		return "terminated"
	case "Failed":
		return "failed"
	}
	return "unknown"
}

// mfHostGone 上游已经不再管这台机器（退订 / 取消），Terminate 对它应幂等成功。
func mfHostGone(s string) bool {
	switch strings.TrimSpace(s) {
	case "Deleted", "Cancelled", "Terminated":
		return true
	}
	return false
}

// mergeCustomFields 把下单时填的自定义字段并进要发给上游的字段表。
//
// 商品参数里配死的值（self_defined_field / customfield）是默认值，客户实际填的优先。
// 键就是上游的字段 id（多级转售时下游传来的就是我们的字段 id，我们再往上传）。
func mergeCustomFields(target map[string]any, raw any) {
	for k, v := range parseJSONObject(raw) {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok && s == "" {
			continue
		}
		target[k] = v
	}
}

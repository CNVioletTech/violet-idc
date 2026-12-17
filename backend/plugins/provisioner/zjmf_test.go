package provisioner

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/conformance"
	"Printf/backend_template/plugins/provisioner/mfapi"

	"github.com/bytedance/sonic"
)

// fakeZJMF 模拟一套 v10 上游：按 zjmf-supplier-protocol 文档里核出的请求/响应形状响应。
type fakeZJMF struct {
	flowQueries []url.Values
	t           *testing.T
	mu          sync.Mutex
	logins      int
	calls       []string
	byToken     map[string]*fzHost
	hosts       map[int64]*fzHost
	orders      map[int64]*fzHost
	nextHost    int64
	nextOrder   int64
	renewOrders map[int64]int64 // renew order id → host id
	failPayOnce bool
	hostReads   map[int64]int
	upgraded    map[string]string // 变配提交的配置项
	upgradeOrd  map[int64]bool    // 变配订单 id
	pendingCart map[string]string // 最近一次加购的商品/周期（settle 时落到主机上）
	cartForms   []url.Values      // 每次加购上游收到的表单（线路测试核对上游收到的 line_id）

	// 续费到期日（RenewUntil 测试用）
	renewPays            int  // 续费单付款次数
	failRenewPayAt       int  // 第几次续费付款失败（不生效），0 = 不失败
	dropRenewPayRespOnce bool // 下一次续费付款生效了，但回包报错（模拟回包丢了）
	renewCalendar        bool // 续费按日历往后推（1个月 / 包季 / 1年 = 1 / 3 / 12 个月）；默认按价目的固定秒数
	freezeRenewDue       bool // 续费付款成功但到期日不变（模拟没生效 / 上游不马上更新）
	failDetailAfterPay   bool // 每次续费付款后，下一次读主机详情失败
	failDetailOnce       bool
	renewLagReads        int   // >0：续费付款后的新到期日要再被读这么多次主机详情才看得到（模拟上游异步处理）
	pendingDue           int64 // 已付款、还没生效的新到期日
	pendingLeft          int
}

// fzCycleMonths 假上游按日历续时，各周期是几个月。
var fzCycleMonths = map[string]int{"1个月": 1, "包季": 3, "1年": 12}

// fzRenewStep 假上游续一期后到期日（Unix 秒）怎么往后推：按日历或按价目的固定秒数。
func fzRenewStep(due int64, cycle string, calendar bool) int64 {
	if calendar {
		return time.Unix(due, 0).In(cstZone).AddDate(0, fzCycleMonths[cycle], 0).Unix()
	}
	return due + fzCycleSecs[cycle]
}

type fzHost struct {
	id, orderID int64
	paid        bool
	status      string
	notes       string
	renewed     int
	lastCycle   string
	productID   string
	durationID  string // 魔方云商品下单时的 duration_id
	due         int64  // 到期时间（Unix 秒），0 = 默认 1800000000；续费付款生效时按周期时长往后推
	dueRaw      any    // 非 nil 时主机详情里 due_time 原样回它（测格式）
	omitDue     bool   // 主机详情里不给 due_time
}

// fzCycleSecs 假上游续费价目里各周期的时长。
var fzCycleSecs = map[string]int64{"1个月": 2592000, "包季": 7776000, "1年": 31536000}

func (h *fzHost) dueTime() int64 {
	if h.due == 0 {
		return 1800000000
	}
	return h.due
}

func fzForm(r *http.Request) url.Values {
	if r.Method == http.MethodGet {
		return r.URL.Query()
	}
	body, _ := io.ReadAll(r.Body)
	v, _ := url.ParseQuery(string(body))
	return v
}

func (f *fakeZJMF) write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	b, _ := sonic.Marshal(v)
	_, _ = w.Write(b)
}

func (f *fakeZJMF) fail(w http.ResponseWriter, msg string) {
	f.write(w, map[string]any{"status": 400, "msg": msg})
}

func (f *fakeZJMF) hostByPath(path, prefix, suffix string) *fzHost {
	s := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	id, _ := strconv.ParseInt(s, 10, 64)
	return f.hosts[id]
}

func (f *fakeZJMF) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	form := fzForm(r)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	p := r.URL.Path
	switch {
	case p == "/api/v1/auth":
		f.logins++
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			f.t.Errorf("auth content-type = %q", r.Header.Get("Content-Type"))
		}
		if form.Get("username") != "buyer@test.local" || form.Get("password") != "tok32" {
			f.fail(w, "api_account_or_password_error")
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "ok", "data": map[string]any{"jwt": "J1"}})
		return
	case p == "/api/v1/product":
		f.write(w, map[string]any{"status": 200, "data": map[string]any{
			"list":          []any{map[string]any{"id": 1, "name": "Test VPS", "price": "1.00", "cycle": "月付"}},
			"currency_code": "CNY"}})
		return
	// 商品 1 是通用产品，商品 2 是魔方云：模块由 resource 接口给出（真实 v10 就是这么探的）
	case p == "/api/v1/product/1/resource":
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"module": "idcsmart_common", "version": "2.1.0"}})
		return
	case p == "/api/v1/product/2/resource":
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"module": "mf_cloud", "version": "3.0.0"}})
		return
	}
	if r.Header.Get("Authorization") != "Bearer J1" {
		f.write(w, map[string]any{"status": 401, "msg": "login_expired"})
		return
	}
	switch {
	case p == "/console/v1/cart" && r.Method == http.MethodDelete:
		tok := form.Get("downstream_token")
		if tok == "" || form.Get("downstream_host_id") == "" || form.Get("downstream_url") == "" {
			f.fail(w, "缺少 downstream 身份")
			return
		}
		if h, ok := f.byToken[tok]; ok {
			if h.paid {
				f.fail(w, "订单已开通,请勿重新开通")
				return
			}
			f.write(w, map[string]any{"status": 200, "msg": "clear_cart_success", "data": map[string]any{"order_id": h.orderID}})
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "clear_cart_success"})
	case p == "/console/v1/cart" && r.Method == http.MethodPost:
		f.cartForms = append(f.cartForms, form)
		switch form.Get("product_id") {
		case "1": // 通用产品：周期是 config_options[cycle]
			if form.Get("qty") != "1" || form.Get("config_options[cpu]") != "2" || form.Get("config_options[cycle]") == "" {
				f.fail(w, "购物车参数不对: "+form.Encode())
				return
			}
			f.pendingCart = map[string]string{"product_id": "1", "cycle": form.Get("config_options[cycle]")}
		case "2": // 魔方云：真实 v10 校验 network_type 必填、duration_id 必须存在
			if form.Get("config_options[network_type]") != "normal" {
				f.fail(w, "please_select_network_type")
				return
			}
			if d := form.Get("config_options[duration_id]"); d != "37" && d != "40" {
				f.fail(w, "duration_not_found")
				return
			}
			f.pendingCart = map[string]string{"product_id": "2", "duration_id": form.Get("config_options[duration_id]"),
				"system_disk": form.Get("config_options[system_disk][size]"), "system_disk_type": form.Get("config_options[system_disk][disk_type]"),
				"data_disk": form.Get("config_options[data_disk][0][size]"), "data_disk_type": form.Get("config_options[data_disk][0][disk_type]")}
		default:
			f.fail(w, "product_is_not_exist")
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "ok"})
	case p == "/console/v1/product/2/remf_cloud/order_page":
		// 系统盘两种类型各一段区间（value 恒 0），数据盘一个固定档位；都配了磁盘类型
		f.write(w, map[string]any{"status": 200, "data": map[string]any{
			"system_disk": []any{
				map[string]any{"id": 6, "type": "step", "value": 0, "min_value": 20, "max_value": 100, "step": 1, "other_config": map[string]any{"disk_type": "SSD"}},
				map[string]any{"id": 8, "type": "step", "value": 0, "min_value": 101, "max_value": 500, "step": 1, "other_config": map[string]any{"disk_type": "NVMe"}},
			},
			"data_disk": []any{map[string]any{"id": 7, "type": "radio", "value": 50, "other_config": map[string]any{"disk_type": "HDD"}}},
		}})
	case p == "/console/v1/product/2/remf_cloud/duration":
		if form.Get("is_downstream") != "1" {
			f.fail(w, "not downstream")
			return
		}
		f.write(w, map[string]any{"status": 200, "data": []any{
			map[string]any{"id": 37, "name": "1个月", "num": 1, "unit": "month", "price": "0.00"},
			map[string]any{"id": 40, "name": "包年", "num": 12, "unit": "month", "price": "0.00"},
		}})
	case p == "/console/v1/cart/settle":
		if form.Get("positions[0]") != "0" {
			f.fail(w, "positions 缺失")
			return
		}
		tok := form.Get("downstream_token")
		if tok == "" {
			f.fail(w, "settle 缺少 downstream_token")
			return
		}
		f.nextHost++
		f.nextOrder++
		h := &fzHost{id: 455 + f.nextHost, orderID: 900 + f.nextOrder, status: "Unpaid",
			productID: f.pendingCart["product_id"], durationID: f.pendingCart["duration_id"]}
		if h.productID == "" {
			h.productID = "1"
		}
		f.byToken[tok] = h
		f.hosts[h.id] = h
		f.orders[h.orderID] = h
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"order_id": h.orderID, "amount": "1.00", "host_ids": []any{h.id}}})
	case strings.HasSuffix(p, "/upgrade_config") && strings.HasPrefix(p, "/console/v1/reidcsmart_common/host/"):
		hid := strings.TrimSuffix(strings.TrimPrefix(p, "/console/v1/reidcsmart_common/host/"), "/upgrade_config")
		if _, ok := f.hosts[mustInt(hid)]; !ok {
			f.fail(w, "主机不存在")
			return
		}
		f.upgraded = map[string]string{}
		for k, v := range form {
			if strings.HasPrefix(k, "configoption[") && len(v) > 0 {
				f.upgraded[strings.TrimSuffix(strings.TrimPrefix(k, "configoption["), "]")] = v[0]
			}
		}
		f.nextOrder++
		oid := int64(7000) + f.nextOrder
		if f.upgradeOrd == nil {
			f.upgradeOrd = map[int64]bool{}
		}
		f.upgradeOrd[oid] = true
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"id": oid, "amount": "20.00"}})
	case strings.HasSuffix(p, "/common_config/order") && strings.HasPrefix(p, "/console/v1/remf_cloud/"):
		h := f.hostByPath(p, "/console/v1/remf_cloud/", "/common_config/order")
		if h == nil {
			f.fail(w, "主机不存在")
			return
		}
		// 真实 v10：顶层 cpu/memory/bw，不认 configoption[...]
		f.upgraded = map[string]string{}
		for _, k := range []string{"cpu", "memory", "bw", "flow"} {
			if v := form.Get(k); v != "" {
				f.upgraded[k] = v
			}
		}
		if len(f.upgraded) == 0 {
			f.fail(w, "mf_cloud_not_change_config")
			return
		}
		f.nextOrder++
		oid := int64(7000) + f.nextOrder
		if f.upgradeOrd == nil {
			f.upgradeOrd = map[int64]bool{}
		}
		f.upgradeOrd[oid] = true
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"id": oid, "amount": "20.00"}})
	case p == "/console/v1/pay":
		if form.Get("gateway") != "credit" {
			f.fail(w, "gateway 必须是 credit")
			return
		}
		id, _ := strconv.ParseInt(form.Get("id"), 10, 64)
		if f.failPayOnce {
			f.failPayOnce = false
			f.fail(w, "client_credit_is_not_enough")
			return
		}
		if h, ok := f.orders[id]; ok {
			h.paid = true
			h.status = "Pending"
			f.write(w, map[string]any{"status": 200, "msg": "buy_success", "code": "Paid"})
			return
		}
		if hid, ok := f.renewOrders[id]; ok {
			f.renewPays++
			if f.failRenewPayAt > 0 && f.renewPays == f.failRenewPayAt {
				f.fail(w, "client_credit_is_not_enough")
				return
			}
			h := f.hosts[hid]
			h.renewed++
			switch {
			case f.freezeRenewDue:
			case f.renewLagReads > 0:
				f.pendingDue, f.pendingLeft = fzRenewStep(h.dueTime(), h.lastCycle, f.renewCalendar), f.renewLagReads
			default:
				h.due = fzRenewStep(h.dueTime(), h.lastCycle, f.renewCalendar)
			}
			if f.failDetailAfterPay {
				f.failDetailOnce = true
			}
			if f.dropRenewPayRespOnce {
				f.dropRenewPayRespOnce = false
				f.fail(w, "网络超时") // 付款已经生效，回包丢了
				return
			}
			f.write(w, map[string]any{"status": 200, "msg": "buy_success", "code": "Paid"})
			return
		}
		if f.upgradeOrd[id] {
			f.write(w, map[string]any{"status": 200, "msg": "buy_success", "code": "Paid"})
			return
		}
		f.fail(w, "订单不存在")
	case p == "/console/v1/credit":
		id, _ := strconv.ParseInt(form.Get("id"), 10, 64)
		_, isRenew := f.renewOrders[id]
		if (!isRenew && !f.upgradeOrd[id]) || form.Get("use") != "1" {
			f.fail(w, "credit 参数不对")
			return
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"id": id}})
	case strings.HasPrefix(p, "/console/v1/order/"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(p, "/console/v1/order/"), 10, 64)
		h, ok := f.orders[id]
		if !ok {
			f.fail(w, "订单不存在")
			return
		}
		st := "Unpaid"
		if h.paid {
			st = "Paid"
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"id": id, "status": st, "items": []any{map[string]any{"host_id": h.id}}}})
	case p == "/console/v1/host" && r.Method == http.MethodGet:
		var list []any
		for _, h := range f.hosts {
			list = append(list, map[string]any{"id": h.id, "status": h.status, "name": "vm-" + strconv.FormatInt(h.id, 10), "client_notes": h.notes})
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"list": list, "count": len(list)}})
	case strings.HasSuffix(p, "/notes") && r.Method == http.MethodPut:
		h := f.hostByPath(p, "/console/v1/host/", "/notes")
		if h == nil {
			f.fail(w, "产品不存在")
			return
		}
		h.notes = firstNonBlank(form.Get("notes"), form.Get("client_notes"))
		f.write(w, map[string]any{"status": 200})
	case strings.HasSuffix(p, "/ip"):
		if f.hostByPath(p, "/console/v1/host/", "/ip") == nil {
			f.fail(w, "产品不存在")
			return
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"dedicate_ip": "1.2.3.4", "assign_ip": "5.6.7.8,9.9.9.9", "ip_num": 3}})
	// 云主机详情走 reserver 路径（console/v1/remf_cloud/{id}），内存/系统盘按 GB 给
	case strings.HasPrefix(p, "/console/v1/remf_cloud/") && !strings.Contains(strings.TrimPrefix(p, "/console/v1/remf_cloud/"), "/"):
		if f.hostByPath(p, "/console/v1/remf_cloud/", "") == nil {
			f.fail(w, "产品不存在")
			return
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{
			"ip": "1.2.3.4", "username": "root", "password": "pw123", "power_status": "on",
			"image": map[string]any{"name": "Debian 12"}, "cpu": 2, "memory": 2, "system_disk": 40, "bw": 10}})
	case strings.HasSuffix(p, "/module/suspend"):
		h := f.hostByPath(p, "/console/v1/host/", "/module/suspend")
		if h == nil || form.Get("suspend_type") == "" {
			f.fail(w, "suspend 参数不对")
			return
		}
		h.status = "Suspended"
		f.write(w, map[string]any{"status": 200})
	case strings.HasSuffix(p, "/module/unsuspend"):
		h := f.hostByPath(p, "/console/v1/host/", "/module/unsuspend")
		if h == nil {
			f.fail(w, "产品不存在")
			return
		}
		h.status = "Active"
		f.write(w, map[string]any{"status": 200})
	case p == "/console/v1/refund":
		id, _ := strconv.ParseInt(form.Get("host_id"), 10, 64)
		h, ok := f.hosts[id]
		if !ok || form.Get("type") != "Immediate" {
			f.fail(w, "refund 参数不对")
			return
		}
		if h.status == "Deleted" {
			f.fail(w, "已存在退款申请")
			return
		}
		h.status = "Deleted"
		f.write(w, map[string]any{"status": 200})
	case strings.HasSuffix(p, "/renew") && r.Method == http.MethodGet:
		if f.hostByPath(p, "/console/v1/host/", "/renew") == nil {
			f.fail(w, "产品不存在")
			return
		}
		// 周期名是上游运营自定义的（"1个月"/"包季"），只能按 duration 秒数认
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"host": []any{
			map[string]any{"price": "1.00", "price_save": "1.00", "billing_cycle": "1个月", "duration": 2592000},
			map[string]any{"price": "2.70", "price_save": "3.00", "billing_cycle": "包季", "duration": 7776000},
			map[string]any{"price": "10.00", "price_save": "12.00", "billing_cycle": "1年", "duration": 31536000},
		}}})
	case strings.HasSuffix(p, "/renew") && r.Method == http.MethodPost:
		h := f.hostByPath(p, "/console/v1/host/", "/renew")
		if h == nil {
			f.fail(w, "产品不存在")
			return
		}
		h.lastCycle = form.Get("billing_cycle")
		f.nextOrder++
		oid := 7000 + f.nextOrder
		f.renewOrders[oid] = h.id
		f.write(w, map[string]any{"status": 200, "code": "Unpaid", "data": map[string]any{"id": oid}})
	case strings.HasSuffix(p, "/chart") && strings.HasPrefix(p, "/console/v1/remf_cloud/"):
		// 真实 v10 的 chart 接口（2026-09 实测）：按分钟采样，time 为秒
		q := r.URL.Query()
		if st, _ := strconv.ParseInt(q.Get("start_time"), 10, 64); st > 1e11 {
			f.write(w, map[string]any{"status": 200, "data": map[string]any{"list": []any{}}})
			return
		}
		var list []any
		switch q.Get("type") {
		case "cpu":
			list = []any{map[string]any{"time": 1788418380, "value": 12.5}, map[string]any{"time": 1788418440, "value": 30}}
		case "memory":
			list = []any{map[string]any{"time": 1788418380, "total": 2048, "used": 1024}}
		case "disk_io":
			list = []any{map[string]any{"time": 1788418380, "read_bytes": 0, "write_bytes": 1160.5, "read_iops": 0, "write_iops": 0.17}}
		case "bw":
			list = []any{map[string]any{"time": 1788418380, "in_bw": 800, "out_bw": 320}}
		default:
			f.write(w, map[string]any{"status": 400, "msg": "图表类型错误"})
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "请求成功", "data": map[string]any{"list": list}})
	case strings.HasSuffix(p, "/flow_data") && strings.HasPrefix(p, "/console/v1/remf_cloud/"):
		// 真实 v10 的口径（2026-09 实测）：start_time/end_time 为**秒**，返回 data.list，
		// 条目 time 是字符串（按小时 "2026-09-03 14:00:00" / 按天 "2026-09-01"），unit=B。
		f.flowQueries = append(f.flowQueries, r.URL.Query())
		st, _ := strconv.ParseInt(r.URL.Query().Get("start_time"), 10, 64)
		if st > 1e11 { // 毫秒 → 上游当成未来时间，回空
			f.write(w, map[string]any{"status": 200, "msg": "请求成功", "data": map[string]any{"list": []any{}, "unit": "B"}})
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "请求成功", "data": map[string]any{
			"unit": "B",
			"list": []any{
				map[string]any{"time": "2026-09-03 15:00:00", "in": 300, "out": 30},
				map[string]any{"time": "2026-09-03 14:00:00", "in": 1629667, "out": 730806},
			},
		}})
	case strings.HasPrefix(p, "/console/v1/host/"):
		h := f.hostByPath(p, "/console/v1/host/", "")
		if h == nil {
			f.fail(w, "产品不存在")
			return
		}
		if f.failDetailOnce {
			f.failDetailOnce = false
			f.fail(w, "系统繁忙") // 续费付款后紧接着读主机详情失败
			return
		}
		if f.pendingDue != 0 {
			if f.pendingLeft == 0 {
				h.due, f.pendingDue = f.pendingDue, 0
			} else {
				f.pendingLeft--
			}
		}
		// 支付后先 Pending，被读过一次就 Active（模拟上游异步开通）
		f.hostReads[h.id]++
		if h.status == "Pending" && f.hostReads[h.id] > 1 {
			h.status = "Active"
		}
		host := map[string]any{
			"id": h.id, "status": h.status, "name": "vm-" + strconv.FormatInt(h.id, 10), "product_id": h.productID,
			"billing_cycle_name": "月付", "due_time": h.dueTime(), "client_notes": h.notes}
		if h.dueRaw != nil {
			host["due_time"] = h.dueRaw
		}
		if h.omitDue {
			delete(host, "due_time")
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"host": host}})
	default:
		f.fail(w, "unknown "+r.Method+" "+p)
	}
}

func newFakeZJMF(t *testing.T) (*fakeZJMF, *httptest.Server) {
	t.Helper()
	f := &fakeZJMF{t: t, byToken: map[string]*fzHost{}, hosts: map[int64]*fzHost{}, orders: map[int64]*fzHost{},
		renewOrders: map[int64]int64{}, hostReads: map[int64]int{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return f, srv
}

func TestZJMF_MetricsHistoryRealV10Shape(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	cfg := zjmfTestConfig(srv.URL, false)
	cfg["upstream_module"] = "mf_cloud"
	p := (&zjmfPlugin{}).WithConfig(cfg).(*zjmfPlugin)

	pts, err := p.MetricsHistory(context.Background(), plugin.ResourceRef{ExternalID: "18706"}, plugin.TimeframeHour)
	if err != nil {
		t.Fatalf("MetricsHistory: %v", err)
	}
	if len(f.flowQueries) != 1 {
		t.Fatalf("应调用一次 flow_data, got %d", len(f.flowQueries))
	}
	if st := f.flowQueries[0].Get("start_time"); len(st) != 10 {
		t.Fatalf("start_time 必须是秒（10 位）, got %q", st)
	}
	// chart 两个分钟点（1788418380/1788418440）+ flow_data 两个小时点 = 4 个时间戳
	if len(pts) != 4 {
		t.Fatalf("应合并出 4 个点, got %d: %+v", len(pts), pts)
	}
	for i := 1; i < len(pts); i++ {
		if pts[i-1].Time >= pts[i].Time {
			t.Fatal("应按时间升序")
		}
	}
	byTime := map[int64]plugin.MetricPoint{}
	for _, pt := range pts {
		byTime[pt.Time] = pt
	}
	m := byTime[1788418380]
	if m.CPU != 12.5 || m.MemTotal != 2048*1024*1024 || m.MemUsed != 1024*1024*1024 {
		t.Fatalf("cpu/内存解析错: %+v", m)
	}
	if m.DiskWrite != 1160.5 || m.DiskWriteIOPS != 0.17 {
		t.Fatalf("磁盘 IO 解析错: %+v", m)
	}
	if m.NetIn != 100 || m.NetOut != 40 { // bit/s → 字节/秒
		t.Fatalf("带宽应按 bit/s 换算成字节/秒: in=%v out=%v", m.NetIn, m.NetOut)
	}
	if m.HasTraffic {
		t.Fatal("分钟采样点不该带流量总量")
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	h, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-09-03 14:00:00", loc)
	tp := byTime[h.Unix()]
	if !tp.HasTraffic || tp.NetInBytes != 1629667 || tp.NetOutBytes != 730806 {
		t.Fatalf("流量总量点解析错（unit=B 不该换算）: %+v", tp)
	}
}

func zjmfTestConfig(base string, passthrough bool) map[string]string {
	cfg := map[string]string{
		"base_url":       base,
		"username":       "buyer@test.local",
		"api_token":      "tok32",
		"downstream_url": "https://smart.example.com",
	}
	if passthrough {
		cfg["suspend_passthrough"] = "1"
	}
	return cfg
}

func zjmfTestRequest(no string) plugin.ProvisionRequest {
	return plugin.ProvisionRequest{
		TenantID:     7,
		InstanceNo:   no,
		Specs:        map[string]any{"cpu": 2, "memory_gb": 2},
		BillingCycle: "monthly",
		Extra: map[string]any{
			"upstream_product_id": "1",
			"config_options":      `{"cycle":"monthly"}`,
			"spec_map":            `{"cpu":"cpu"}`,
		},
	}
}

func shortReplayWindow(t *testing.T) {
	t.Helper()
	old := mfapi.SetReplayWindowForTest(0)
	t.Cleanup(func() { mfapi.SetReplayWindowForTest(old) })
}

func TestZJMF_Conformance(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, true)).(plugin.ProvisionerPlugin)
	conformance.Run(t, p, zjmfTestRequest("INS-ZJMF-1"), conformance.Options{RequireMainIP: true})
	if f.logins != 1 {
		t.Fatalf("同一接入点应只登录一次（JWT 缓存），实际 %d", f.logins)
	}
}

func TestZJMF_ProvisionFlowAndIdempotency(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)

	res, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-2"))
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if res.Status != "provisioning" || res.ExternalID != "456" {
		t.Fatalf("result = %+v", res)
	}
	// 第一步先探商品模块（决定周期字段怎么给），之后照魔方下游的顺序走
	want := []string{"GET /api/v1/product/1/resource", "POST /api/v1/auth", "DELETE /console/v1/cart", "POST /console/v1/cart", "POST /console/v1/cart/settle", "PUT /console/v1/host/456/notes", "POST /console/v1/pay"}
	if got := strings.Join(f.calls, ","); got != strings.Join(want, ",") {
		t.Fatalf("调用顺序 = %v\nwant %v", f.calls, want)
	}
	// 上游备注里写了本地实例编号，跨进程也能认回来
	if f.hosts[456].notes != "smart:INS-ZJMF-2" {
		t.Fatalf("上游备注 = %q", f.hosts[456].notes)
	}

	// 全新插件实例（模拟进程重启后重试）：探针回「已开通」→ 靠上游主机备注找回同一台
	p2 := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	res2, err := p2.Provision(ctx, zjmfTestRequest("INS-ZJMF-2"))
	if err != nil {
		t.Fatalf("重试 Provision: %v", err)
	}
	if res2.ExternalID != "456" {
		t.Fatalf("重试应找回同一台: %s", res2.ExternalID)
	}
	if len(f.hosts) != 1 {
		t.Fatalf("不应重复开机，上游主机数 = %d", len(f.hosts))
	}

	// 通用产品没有机器详情：Describe 只有主机名与 IP，不再对 remf_cloud 乱打一枪
	if info, err := p.Describe(ctx, plugin.ResourceRef{ExternalID: "456"}); err != nil || info == nil || info.Access[plugin.AccessPassword] != nil {
		t.Fatalf("通用产品 Describe: info=%+v err=%v", info, err)
	}

	// 魔方云商品（模块由 resource 接口探出）：轮询 Pending → Active，Describe 带登录信息与规格
	cloud := zjmfTestRequest("INS-ZJMF-2C")
	cloud.Extra = map[string]any{"upstream_product_id": "2", "config_options": `{"duration_id":"37"}`, "spec_map": `{"cpu":"cpu"}`}
	resC, err := p.Provision(ctx, cloud)
	if err != nil {
		t.Fatalf("魔方云开通: %v", err)
	}
	cref := plugin.ResourceRef{ExternalID: resC.ExternalID}
	done, info, err := p.ProvisionProgress(ctx, cref)
	if err != nil || done {
		t.Fatalf("第一次轮询应未完成: done=%v err=%v", done, err)
	}
	done, info, err = p.ProvisionProgress(ctx, cref)
	if err != nil || !done || info == nil {
		t.Fatalf("第二次轮询应完成: done=%v info=%v err=%v", done, info, err)
	}
	access := plugin.NormalizeAccess(info.Access)
	if plugin.AccessString(access, plugin.AccessMainIP) != "1.2.3.4" || plugin.AccessString(access, plugin.AccessPassword) != "pw123" ||
		len(plugin.AccessStrings(access, plugin.AccessIPs)) != 2 || info.PowerStatus != plugin.PowerOn || info.OSName != "Debian 12" || info.CPU != 2 {
		t.Fatalf("Describe 映射不对: %+v access=%v", info, access)
	}
	if info.MemoryMB != 2048 || info.DiskGB != 40 {
		t.Fatalf("内存/磁盘换算不对: %dMB %dGB", info.MemoryMB, info.DiskGB)
	}
	if sp, _ := info.Raw["specs"].(map[string]string); sp["image"] != "Debian 12" || sp["bw"] != "10" {
		t.Fatalf("规格没带出来: %v", info.Raw["specs"])
	}
	if _, has := info.Raw["mf_cloud"].(map[string]any)["password"]; has {
		t.Fatal("Raw 里不能带密码")
	}

	st, err := p.QueryStatus(ctx, cref)
	if err != nil || st.Status != "running" {
		t.Fatalf("QueryStatus = %+v err=%v", st, err)
	}
	// 不透传：本地停机不打上游
	n := len(f.calls)
	if err := p.Suspend(ctx, cref, "欠费"); err != nil || len(f.calls) != n {
		t.Fatalf("未开透传时 Suspend 不应调上游: err=%v calls=%v", err, f.calls[n:])
	}
}

func TestZJMF_RecoversUnpaidOrder(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	f.failPayOnce = true
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-3")); err == nil || !strings.Contains(err.Error(), "client_credit_is_not_enough") {
		t.Fatalf("余额不足应报上游原话: %v", err)
	}
	f.calls = nil
	res, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-3"))
	if err != nil {
		t.Fatalf("重试: %v", err)
	}
	if res.ExternalID != "456" {
		t.Fatalf("应复用上游未付订单的主机: %s", res.ExternalID)
	}
	want := "DELETE /console/v1/cart,GET /console/v1/order/901,POST /console/v1/pay"
	if got := strings.Join(f.calls, ","); got != want {
		t.Fatalf("重试路径 = %s\nwant %s", got, want)
	}
	if !f.hosts[456].paid {
		t.Fatal("重试后订单应已支付")
	}
}

func TestZJMF_Renew(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-4")); err != nil {
		t.Fatal(err)
	}
	var r plugin.Renewer = p
	if err := r.Renew(ctx, plugin.ResourceRef{ExternalID: "456"}, "quarterly", 2); err != nil {
		t.Fatalf("Renew: %v", err)
	}
	h := f.hosts[456]
	if h.renewed != 2 || h.lastCycle != "包季" {
		t.Fatalf("应按时长匹配上游周期并续 2 次: renewed=%d cycle=%q", h.renewed, h.lastCycle)
	}
	// 本地周期在上游价目里没有 → 报错，绝不静默续成别的周期（客户续一年上游只多一个月）
	if err := r.Renew(ctx, plugin.ResourceRef{ExternalID: "456"}, "triennially", 1); err == nil || !strings.Contains(err.Error(), "没有对应项") {
		t.Fatalf("找不到对应周期应报错: %v", err)
	}
	if h.renewed != 2 {
		t.Fatalf("报错时不应续费: renewed=%d", h.renewed)
	}
	// 商品参数 renew_cycle 指定了就用它
	var rp plugin.RenewerWithParams = p
	if err := rp.RenewWithParams(ctx, plugin.ResourceRef{ExternalID: "456"}, "annually", 1, map[string]any{"renew_cycle": "1个月"}); err != nil {
		t.Fatalf("renew_cycle: %v", err)
	}
	if h.lastCycle != "1个月" || h.renewed != 3 {
		t.Fatalf("renew_cycle 应直接生效: cycle=%q renewed=%d", h.lastCycle, h.renewed)
	}
}

func TestZJMF_CycleMappingForCloudProduct(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	cloudReq := func(no, cycle string, extra map[string]any) plugin.ProvisionRequest {
		req := zjmfTestRequest(no)
		req.BillingCycle = cycle
		req.Extra = map[string]any{"upstream_product_id": "2", "config_options": `{"data_center_id":"1"}`, "spec_map": `{"cpu":"cpu"}`}
		for k, v := range extra {
			req.Extra[k] = v
		}
		return req
	}
	// 年付：没有手填 duration_id，按上游周期列表的时长匹配到 40；network_type 自动补
	res, err := p.Provision(ctx, cloudReq("INS-CLOUD-1", "annually", nil))
	if err != nil {
		t.Fatalf("年付开通: %v", err)
	}
	if h := f.hosts[mustInt(res.ExternalID)]; h.durationID != "40" {
		t.Fatalf("年付应映射到上游周期 40，实际 %q", h.durationID)
	}
	if res.AccessInfo[accessDownstreamHostID] == nil {
		t.Fatal("开通结果应带 downstream_host_id（回推接收端靠它找实例）")
	}
	// 跟随上游导入的商品：核心层给了 upstream_cycle_id，优先用它，不再打周期列表
	f.calls = nil
	if _, err := p.Provision(ctx, cloudReq("INS-CLOUD-2", "monthly", map[string]any{"upstream_cycle_id": "37"})); err != nil {
		t.Fatalf("月付开通: %v", err)
	}
	for _, c := range f.calls {
		if strings.HasSuffix(c, "/duration") {
			t.Fatalf("有 upstream_cycle_id 时不该再查周期列表: %v", f.calls)
		}
	}
	// 本地半年付上游没有 → 明确报错，不能默默买默认周期
	_, err = p.Provision(ctx, cloudReq("INS-CLOUD-3", "semi_annually", nil))
	if err == nil || !strings.Contains(err.Error(), "没有对应的计费周期") {
		t.Fatalf("匹配不到周期应报错: %v", err)
	}
	if len(f.hosts) != 2 {
		t.Fatalf("报错时不应下单: %d", len(f.hosts))
	}
}

// 上游磁盘行配了磁盘类型：下单时按容量从上游行里反查，补上 system_disk[disk_type] /
// data_disk[0][disk_type]——不带的话上游按空串匹配，一律「系统盘配置不存在」。
func TestZJMF_ProvisionFillsDiskType(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	req := zjmfTestRequest("INS-DISK-1")
	req.Extra = map[string]any{"upstream_product_id": "2", "upstream_cycle_id": "37",
		"spec_map": `{"cpu":"cpu","system_disk_size":"system_disk.size","data_disk_size":"data_disk.0.size"}`}
	req.Specs = map[string]any{"cpu": "2", "system_disk_size": "300", "data_disk_size": "50"}
	if _, err := p.Provision(context.Background(), req); err != nil {
		t.Fatalf("开通: %v", err)
	}
	got := f.pendingCart
	if got["system_disk"] != "300" || got["system_disk_type"] != "NVMe" {
		t.Errorf("系统盘 300G 落在 NVMe 那段区间，应补 disk_type=NVMe：%v", got)
	}
	if got["data_disk"] != "50" || got["data_disk_type"] != "HDD" {
		t.Errorf("数据盘 50G 应补 disk_type=HDD：%v", got)
	}

	// 没有磁盘的配置不多读下单页
	f.calls = nil
	req = zjmfTestRequest("INS-DISK-2")
	req.Extra = map[string]any{"upstream_product_id": "2", "upstream_cycle_id": "37", "spec_map": `{"cpu":"cpu"}`}
	if _, err := p.Provision(context.Background(), req); err != nil {
		t.Fatalf("开通: %v", err)
	}
	for _, c := range f.calls {
		if strings.HasSuffix(c, "/order_page") {
			t.Fatalf("配置里没有磁盘时不该读下单页: %v", f.calls)
		}
	}
}

func TestZJMF_CommonProductCycleFromLocal(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	req := zjmfTestRequest("INS-COMMON-Q")
	req.BillingCycle = "quarterly"
	req.Extra["config_options"] = `{}` // 没手填 cycle：按本地周期给
	if _, err := p.Provision(ctx, req); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if f.pendingCart["cycle"] != "quarterly" {
		t.Fatalf("通用产品应把本地周期翻成 config_options[cycle]: %v", f.pendingCart)
	}
}

func TestMfCycleFromLocal(t *testing.T) {
	for local, want := range map[string]string{
		"monthly": "monthly", "quarterly": "quarterly", "semi_annually": "semiannually",
		"annually": "annually", "hourly": "hour", "yearly": "annually",
	} {
		if got := mfCycleFromLocal(local); got != want {
			t.Errorf("mfCycleFromLocal(%s) = %s, want %s", local, got, want)
		}
	}
	if mfCycleSeconds("semi_annually") != 180*86400 || mfCycleMonths("semi_annually") != 6 {
		t.Error("半年付的时长/月数不对")
	}
}

func TestZJMF_TerminateIdempotentAndOptions(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-5")); err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{ExternalID: "456"}
	if err := p.Terminate(ctx, ref, "退订"); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	if f.hosts[456].status != "Deleted" {
		t.Fatalf("上游应收到退款申请: %s", f.hosts[456].status)
	}
	if err := p.Terminate(ctx, ref, "退订"); err != nil {
		t.Fatalf("Terminate 第二次应幂等: %v", err)
	}
	if err := p.Terminate(ctx, plugin.ResourceRef{ExternalID: "abc"}, ""); err == nil {
		t.Fatal("非法 ExternalID 应拒绝")
	}
	// 只有"已申请/不可再次"这类原话才算幂等成功；别的带"已"字的拒绝照样报错
	if zjmfRefundAlreadyFiled("产品已申请停用,不可再次申请") != true || zjmfRefundAlreadyFiled("余额已冻结，无法退订") {
		t.Fatal("退订幂等判断不对")
	}
	opts, err := p.Options(ctx, "upstream_product_id", nil)
	if err != nil || len(opts) != 1 || opts[0].Value != "1" || !strings.Contains(opts[0].Label, "Test VPS") {
		t.Fatalf("Options = %+v err=%v", opts, err)
	}
	if _, err := p.Options(ctx, "other", nil); err == nil {
		t.Fatal("未知字段应报错")
	}
}

func TestZJMF_ManifestAndConfigGuards(t *testing.T) {
	p := &zjmfPlugin{}
	m := p.Manifest()
	if m.Name != "zjmf" || m.Type != plugin.TypeProvisioner {
		t.Fatalf("manifest = %+v", m)
	}
	var found bool
	for _, f := range m.ProductParamSchema {
		if f.Key == "upstream_product_id" && f.Remote {
			found = true
		}
	}
	if !found {
		t.Fatal("upstream_product_id 应为远程选项")
	}
	bound := p.WithConfig(map[string]string{"base_url": "http://x"}).(*zjmfPlugin)
	if _, err := bound.Provision(context.Background(), zjmfTestRequest("X")); err == nil || !strings.Contains(err.Error(), "未配置") {
		t.Fatalf("缺凭据应报配置错误: %v", err)
	}
	ok := p.WithConfig(zjmfTestConfig("http://127.0.0.1:1", false)).(*zjmfPlugin)
	if _, err := ok.Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "X", Extra: map[string]any{}}); err == nil || !strings.Contains(err.Error(), "上游商品") {
		t.Fatalf("缺上游商品应报错: %v", err)
	}
}

func mustInt(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// 变配：规格按 spec_map 翻成上游配置项 → 上游下单 → 抵扣 → 支付
func TestZJMFChangePlan(t *testing.T) {
	f, srv := newFakeZJMF(t)
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	ctx := context.Background()
	res, err := p.Provision(ctx, zjmfTestRequest("SI-UP-1"))
	if err != nil {
		t.Fatalf("开通: %v", err)
	}
	ref := plugin.ResourceRef{InstanceID: 1, InstanceNo: "SI-UP-1", ExternalID: res.ExternalID}
	_ = f
	params := map[string]any{"config_options": `{"cycle":"monthly"}`, "spec_map": `{"cpu":"cpu","memory_gb":"memory"}`}
	if err := p.ChangePlanWithParams(ctx, ref, map[string]any{"cpu": 4, "memory_gb": 8}, params); err != nil {
		t.Fatalf("变配: %v", err)
	}
	if f.upgraded["cpu"] != "4" || f.upgraded["memory"] != "8" {
		t.Fatalf("上游收到的配置项不对: %v", f.upgraded)
	}
	// 没有映射到任何配置项时要明确报错，而不是发一个空变配
	if err := p.ChangePlanWithParams(ctx, ref, map[string]any{"cpu": 4}, map[string]any{}); err == nil {
		t.Fatal("空配置项应报错")
	}

	// 魔方云商品：走 remf_cloud/{hid}/common_config/order，顶层 cpu/memory/bw
	cloud := zjmfTestRequest("SI-UP-2")
	cloud.Extra = map[string]any{"upstream_product_id": "2", "config_options": `{"duration_id":"37"}`, "spec_map": `{"cpu":"cpu","memory_gb":"memory","disk":"system_disk.size"}`}
	res2, err := p.Provision(ctx, cloud)
	if err != nil {
		t.Fatalf("魔方云开通: %v", err)
	}
	ref2 := plugin.ResourceRef{InstanceID: 2, InstanceNo: "SI-UP-2", ExternalID: res2.ExternalID}
	f.upgraded = nil
	if err := p.ChangePlanWithParams(ctx, ref2, map[string]any{"cpu": 8, "memory_gb": 16}, cloud.Extra); err != nil {
		t.Fatalf("魔方云变配: %v", err)
	}
	if f.upgraded["cpu"] != "8" || f.upgraded["memory"] != "16" {
		t.Fatalf("魔方云变配应发顶层 cpu/memory: %v", f.upgraded)
	}
	// 改了系统盘：常规配置接口不管，必须报错而不是只改 CPU 当成功
	err = p.ChangePlanWithParams(ctx, ref2, map[string]any{"cpu": 8, "disk": 100}, cloud.Extra)
	if err == nil || !strings.Contains(err.Error(), "system_disk") {
		t.Fatalf("不支持的部件应明确报错: %v", err)
	}
}

// 探测走现有会话读主机列表（复查 S2）：第一次没有令牌才登录，之后复用令牌，不再每次强制登录；
// 账号密钥错时报错。
func TestZJMF_ProbeReusesSession(t *testing.T) {
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	for i := 0; i < 3; i++ {
		if err := p.ProbeEndpoint(ctx); err != nil {
			t.Fatalf("第 %d 次探测: %v", i+1, err)
		}
	}
	f.mu.Lock()
	logins, calls := f.logins, strings.Join(f.calls, ",")
	f.mu.Unlock()
	if logins != 1 {
		t.Fatalf("三次探测应只登录 1 次（复用令牌），得到 %d 次: %s", logins, calls)
	}
	if strings.Count(calls, "GET /console/v1/host") != 3 {
		t.Fatalf("每次探测应读一次主机列表: %s", calls)
	}

	bad := zjmfTestConfig(srv.URL, false)
	bad["api_token"] = "wrong"
	if err := (&zjmfPlugin{}).WithConfig(bad).(*zjmfPlugin).ProbeEndpoint(ctx); err == nil {
		t.Fatal("密钥错时探测应报错")
	}
}

// 「先看上游到期日，不够才续」（复查 M3）：上游已经够了不续；只续差的期数；续到一半失败重试只补剩下的；
// 付款成功但回包丢了重试不重复续；读不到到期日不盲续；期数超上限转人工；due_time 的解析。
func TestZJMF_RenewUntil(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeZJMF(t)
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-RU")); err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{ExternalID: "456"}
	h := f.hosts[456]
	day := 24 * time.Hour
	due := func() time.Time { return time.Unix(h.dueTime(), 0) }
	target := func(until time.Time, periods int) plugin.RenewTarget {
		return plugin.RenewTarget{Until: until, BillingCycle: "monthly", Periods: periods}
	}

	// 1. 上游已经够了（上游自己续过）：不续
	out, err := p.RenewUntil(ctx, ref, target(due().Add(-day), 1))
	if err != nil || out.Periods != 0 || h.renewed != 0 {
		t.Fatalf("上游已经够了不应续: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 2. 差 85 天、一期 30 天：只续 3 期
	start := due()
	out, err = p.RenewUntil(ctx, ref, target(start.Add(85*day), 3))
	if err != nil || out.Periods != 3 || h.renewed != 3 || !due().Equal(start.Add(90*day)) || !out.UpstreamBefore.Equal(start) {
		t.Fatalf("差 85 天应续 3 期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 3. 续到一半失败（第 2 期付款失败）→ 重试只补剩下的
	start, f.renewPays, f.failRenewPayAt = due(), 0, 2
	until := start.Add(75 * day) // 要 3 期
	if _, err := p.RenewUntil(ctx, ref, target(until, 3)); err == nil {
		t.Fatal("第 2 期付款失败应报错")
	}
	if h.renewed != 4 {
		t.Fatalf("失败前应已续上 1 期: renewed=%d", h.renewed)
	}
	f.failRenewPayAt = 0
	out, err = p.RenewUntil(ctx, ref, target(until, 3))
	if err != nil || out.Periods != 2 || h.renewed != 6 || !due().Equal(start.Add(90*day)) {
		t.Fatalf("重试应只补剩下的 2 期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 4. 付款成功但回包丢了 → 重试读到上游已延期，不重复续
	start, f.dropRenewPayRespOnce = due(), true
	until = start.Add(20 * day) // 要 1 期
	if _, err := p.RenewUntil(ctx, ref, target(until, 1)); err == nil {
		t.Fatal("回包丢了应报错（让任务重试）")
	}
	out, err = p.RenewUntil(ctx, ref, target(until, 1))
	if err != nil || out.Periods != 0 || h.renewed != 7 {
		t.Fatalf("重试时上游已延期，不应再续: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 4b. 上游只比目标早 30 分钟（不到容差，复查 N1；due_time 是 Unix 秒，容差 1 小时，#100）：算够，不续。
	// 早 1 小时以上的现在要续（以前 1 天以内都算够），见 renew_tolerance_exact_test.go
	if out, err := p.RenewUntil(ctx, ref, target(due().Add(30*time.Minute), 1)); err != nil || out.Periods != 0 || h.renewed != 7 {
		t.Fatalf("只差 30 分钟不应续: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 5. 超上限（复查 N3 按时间算）：上游比本地续费前的到期早 13 个月 → 不续，转人工
	out, err = p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: due().AddDate(0, 14, 0), LocalFrom: due().AddDate(0, 13, 0),
		BillingCycle: "monthly", Periods: 1})
	if !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 7 {
		t.Fatalf("上游落后 13 个月应转人工且不续: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}

	// 6. 读不到到期日：字段缺失 / 认不出 → 转人工、不续；读详情失败 → 普通错误（重试）、不续
	h.omitDue = true
	if _, err := p.RenewUntil(ctx, ref, target(due().Add(40*day), 1)); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 7 {
		t.Fatalf("due_time 缺失应转人工且不续: err=%v renewed=%d", err, h.renewed)
	}
	h.omitDue, h.dueRaw = false, "2026-x"
	if _, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(0, 1, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 7 {
		t.Fatalf("due_time 认不出应转人工且不续: err=%v renewed=%d", err, h.renewed)
	}
	// 远得不合理（复查 N4）：due_time 是毫秒（读出来几万年以后）→ 转人工、不当成「已经够了」
	h.dueRaw = float64(due().Unix() * 1000)
	if out, err := p.RenewUntil(ctx, ref, target(due().AddDate(0, 1, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 7 {
		t.Fatalf("due_time 远得不合理应转人工且不续: out=%+v err=%v", out, err)
	}
	h.dueRaw = nil
	gone := plugin.ResourceRef{ExternalID: "999"}
	if _, err := p.RenewUntil(ctx, gone, target(time.Now(), 1)); err == nil || errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("读主机详情失败应是普通错误（退避重试）: %v", err)
	}

	// 7. due_time=0：上游不按到期管，不续
	h.dueRaw = 0
	if out, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(1, 0, 0), 1)); err != nil || !out.NoExpiry || h.renewed != 7 {
		t.Fatalf("due_time=0 应不续: out=%+v err=%v", out, err)
	}
	h.dueRaw = nil
}

func TestV10DueTime(t *testing.T) {
	for _, c := range []struct {
		in   any
		want int64
		ok   bool
	}{
		{float64(1800000000), 1800000000, true}, {"1800000000", 1800000000, true}, {float64(0), 0, true},
		{"", 0, true}, {nil, 0, true}, {"2026-12-03", 0, false}, {float64(-1), 0, false}, {true, 0, false},
	} {
		got, ok := v10DueTime(c.in)
		if ok != c.ok || (ok && c.want != 0 && got.Unix() != c.want) || (ok && c.want == 0 && !got.IsZero()) {
			t.Errorf("v10DueTime(%v) = %v %v，想要 %d %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

package zjmfcompat

// #124 追加：同一把密钥同时开两台，步骤交错时各下各的单、各扣一次款。
//
// 真实路由 + 真实数据库；两台各走一个 server（同一份缓存、同一个库），等于两个副本。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app/server"
)

// cartFace 一种下游的下单步骤：路径、身份的叫法、加购表单都不一样。
type cartFace struct {
	name                            string
	clearMethod, clear, add, settle string
	hostField, cycleField           string
	product                         string
	order                           func(r supplierResp) int64 // 结算回包里的订单
	pay                             func(s *supplierFx, tok string, orderID int64, id map[string]string) supplierResp
	paid                            int // 付款成功的 status
	config, custom                  string
	alreadyUnpaid                   func(r supplierResp) int64 // 清购物车时说「已经有未付订单」
}

var cartFaces = []cartFace{
	{
		name: "V10", clearMethod: "DELETE", clear: "/console/v1/cart", add: "/console/v1/cart", settle: "/console/v1/cart/settle",
		hostField: "downstream_host_id", cycleField: "config_options[cycle]", product: "product_id",
		config: "config_options[%s]", custom: "self_defined_field[%s]",
		order: func(r supplierResp) int64 { return num(r.Data, "order_id") },
		pay: func(s *supplierFx, tok string, orderID int64, _ map[string]string) supplierResp {
			return s.call("POST", "/console/v1/pay", tok, map[string]string{"id": fmt.Sprint(orderID), "gateway": "credit"})
		},
		paid:          200,
		alreadyUnpaid: func(r supplierResp) int64 { return num(r.Data, "order_id") },
	},
	{
		name: "老财务", clearMethod: "POST", clear: "/cart/clear", add: "/cart/add_to_shop", settle: "/cart/settle",
		hostField: "downstream_id", cycleField: "billingcycle", product: "pid",
		config: "configoption[%s]", custom: "customfield[%s]",
		order: func(r supplierResp) int64 { return num(r.Data, "invoiceid") },
		pay: func(s *supplierFx, tok string, orderID int64, id map[string]string) supplierResp {
			f := map[string]string{"invoiceid": fmt.Sprint(orderID), "use_credit": "1", "enough": "0"}
			for k, v := range id {
				f[k] = v
			}
			return s.call("POST", "/apply_credit", tok, f)
		},
		paid:          statusFinPaid,
		alreadyUnpaid: func(r supplierResp) int64 { return num(r.top(), "invoiceid") },
	},
}

// cartBuyer 一台要开的下游主机：自己的商品、价格、配置。
type cartBuyer struct {
	s       *supplierFx
	face    cartFace
	tok     string
	id      map[string]string // 下游报的身份；空 = 不报
	product int64
	spec    string
	orderID int64
}

func (s *supplierFx) buyer(face cartFace, tok string, host int, price, spec string) *cartBuyer {
	s.f.T.Helper()
	b := &cartBuyer{s: s, face: face, tok: tok, product: s.f.Product("manual", nil, price), spec: spec}
	s.f.SelectSpec(b.product, "node", spec)
	if host > 0 {
		b.id = map[string]string{
			"downstream_url": "https://down.example.com", "downstream_token": fmt.Sprintf("tok-%s-%d", s.f.Sfx, host),
			face.hostField: fmt.Sprint(host),
		}
	}
	return b
}

// on 换一个副本来接后面的请求：另起一个 server，缓存和库是同一份。
func (b *cartBuyer) on(h *server.Hertz) *cartBuyer {
	s := *b.s
	s.h = h
	b.s = &s
	return b
}

func (b *cartBuyer) clear() supplierResp {
	return b.s.call(b.face.clearMethod, b.face.clear, b.tok, b.id)
}

func (b *cartBuyer) add() supplierResp {
	return b.s.call("POST", b.face.add, b.tok, map[string]string{
		b.face.product: fmt.Sprint(b.product), "qty": "1", b.face.cycleField: "monthly",
		fmt.Sprintf(b.face.config, "node"): b.spec, fmt.Sprintf(b.face.custom, "label"): b.spec,
	})
}

func (b *cartBuyer) settle() supplierResp {
	r := b.s.call("POST", b.face.settle, b.tok, b.id)
	if r.Status == 200 {
		b.orderID = b.face.order(r)
	}
	return r
}

func (b *cartBuyer) pay() supplierResp { return b.face.pay(b.s, b.tok, b.orderID, b.id) }

// buy 从头到尾走一遍，哪一步失败就停在哪一步（下游也是这样）。
func (b *cartBuyer) buy() (step string, r supplierResp) {
	if r = b.clear(); r.Status != 200 {
		return "清购物车", r
	}
	if r = b.add(); r.Status != 200 {
		return "加购物车", r
	}
	if r = b.settle(); r.Status != 200 {
		return "结算", r
	}
	if r = b.pay(); r.Status != b.face.paid {
		return "付款", r
	}
	return "", r
}

// check 这台的订单：商品、金额、配置、自定义字段、下游主机编号都得是自己的，并且付过了。
func (b *cartBuyer) check(t *testing.T, who, amount string) {
	t.Helper()
	var product int64
	var status int16
	var amountOK bool
	var node, label, host string
	err := globals.DB.Pool.QueryRow(b.s.f.Ctx, `
		SELECT i.product_id, o.status, o.payable_amount = $3::numeric,
		       COALESCE(o.extra->'zjmf'->'config_options'->>'node', ''), COALESCE(o.extra->'custom_fields'->>'label', ''),
		       COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_host_id', '')
		  FROM orders o JOIN order_items i ON i.order_id = o.id WHERE o.id = $1 AND o.tenant_id = $2`,
		b.orderID, b.s.Tenant, amount).Scan(&product, &status, &amountOK, &node, &label, &host)
	if err != nil {
		t.Errorf("%s 没有订单（%d）: %v", who, b.orderID, err)
		return
	}
	if product != b.product || node != b.spec || label != b.spec || !amountOK {
		t.Errorf("%s 开成了别人的配置：商品 %d（应为 %d）、配置 %q / %q（应为 %q）、金额对不对 %v", who, product, b.product, node, label, b.spec, amountOK)
	}
	if host != b.id[b.face.hostField] {
		t.Errorf("%s 的订单记到了下游主机 %q 名下（应为 %q）", who, host, b.id[b.face.hostField])
	}
	if status != orderPaid {
		t.Errorf("%s 的订单没付上：状态 %d", who, status)
	}
}

// wallet 给代理商一个 1000 元的账户，返回「余额 / 首购单数 / 已付单数」。
func (s *supplierFx) wallet() func() string {
	s.f.T.Helper()
	acc := s.f.ID(`INSERT INTO asset_accounts (tenant_id, type, name, balance, status) VALUES ($1, 'cash', '现金', 1000, 1) RETURNING id`, s.Tenant)
	s.f.Later(fmt.Sprintf(`DELETE FROM asset_accounts WHERE id = %d`, acc))
	for _, tbl := range []string{"payments", "transaction_records"} {
		s.f.Later(fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = %d`, tbl, s.Tenant))
	}
	s.f.Later(fmt.Sprintf(`DELETE FROM asset_transactions WHERE account_id = %d`, acc))
	return func() string {
		s.f.T.Helper()
		var v string
		if err := globals.DB.Pool.QueryRow(s.f.Ctx, `
			SELECT (SELECT trim_scale(balance)::text FROM asset_accounts WHERE id = $1) || ' / ' ||
			       (SELECT count(*) FROM orders WHERE tenant_id = $2 AND type = 'new') || ' / ' ||
			       (SELECT count(*) FROM orders WHERE tenant_id = $2 AND type = 'new' AND status = $3)`, acc, s.Tenant, orderPaid).Scan(&v); err != nil {
			s.f.T.Fatal(err)
		}
		return v
	}
}

// top 老财务有的字段放在最外层，不在 data 里。
func (r supplierResp) top() map[string]any {
	var m map[string]any
	_ = sonic.UnmarshalString(r.Raw, &m)
	return m
}

func anotherReplica() *server.Hertz {
	h := server.New()
	Register(h)
	return h
}

// 清 A、加 A、清 B、加 B、结 A、结 B：A 只能拿到 A 的配置，B 也不能扑空。
func TestSupplyCart_TwoOrdersInterleaved(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("cart%d", i))
			money := s.wallet()
			tok := s.token()
			a := s.buyer(face, tok, 501, "100.00", "配置甲")
			b := s.buyer(face, tok, 502, "250.00", "配置乙").on(anotherReplica())

			if r := a.clear(); r.Status != 200 {
				t.Fatalf("A 清购物车: %s", r)
			}
			if r := a.add(); r.Status != 200 {
				t.Fatalf("A 加购物车: %s", r)
			}
			bAdded, bDone := make(chan struct{}), make(chan string, 1)
			go func() {
				fail := func(step string, r supplierResp) { bDone <- step + ": " + r.String() }
				if r := b.clear(); r.Status != 200 {
					close(bAdded)
					fail("清购物车", r)
					return
				}
				r := b.add()
				close(bAdded)
				if r.Status != 200 {
					fail("加购物车", r)
					return
				}
				time.Sleep(300 * time.Millisecond) // 让 A 先结算
				if r := b.settle(); r.Status != 200 {
					fail("结算", r)
					return
				}
				if r := b.pay(); r.Status != b.face.paid {
					fail("付款", r)
					return
				}
				bDone <- ""
			}()
			select { // B 能插进来就让它先加完；在排队就不等它
			case <-bAdded:
			case <-time.After(700 * time.Millisecond):
			}
			if r := a.settle(); r.Status != 200 {
				t.Errorf("A 结算: %s", r)
			} else if r := a.pay(); r.Status != face.paid {
				t.Errorf("A 付款: %s", r)
			}
			select {
			case msg := <-bDone:
				if msg != "" {
					t.Errorf("B 没开成：%s", msg)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("B 一直没走完")
			}
			a.check(t, "A", "100")
			b.check(t, "B", "250")
			if got := money(); got != "650 / 2 / 2" {
				t.Errorf("两台应各扣一次款，余额 / 订单 / 已付 = %s，应为 650 / 2 / 2", got)
			}
		})
	}
}

// 不报下游主机编号的旧接法：单独下单照常，先不先清购物车都行。
func TestSupplyCart_WithoutHostID(t *testing.T) {
	for i, face := range cartFaces {
		for _, clearFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s_先清购物车=%v", face.name, clearFirst), func(t *testing.T) {
				s := newSupplier(t, fmt.Sprintf("old%d%v", i, clearFirst))
				money := s.wallet()
				b := s.buyer(face, s.token(), 0, "100.00", "旧接法")
				if clearFirst {
					if r := b.clear(); r.Status != 200 {
						t.Fatalf("清购物车: %s", r)
					}
				}
				if r := b.add(); r.Status != 200 {
					t.Fatalf("加购物车: %s", r)
				}
				if r := b.settle(); r.Status != 200 {
					t.Fatalf("结算: %s", r)
				}
				if r := b.pay(); r.Status != face.paid {
					t.Fatalf("付款: %s", r)
				}
				b.check(t, "旧接法", "100")
				if got := money(); got != "900 / 1 / 1" {
					t.Errorf("应只开一台、扣一次款: %s", got)
				}
				// 马上再下一单也行：上一单结算完就把位置让出来了
				next := s.buyer(face, b.tok, 0, "50.00", "再来一台")
				if step, r := next.buy(); step != "" {
					t.Fatalf("接着下第二单，%s: %s", step, r)
				}
				next.check(t, "第二单", "50")
			})
		}
	}
}

// 同一台主机重来：没付的付原来那单，付过的说已开通，都不会多开一台。
func TestSupplyCart_SameHostRetryKeepsOneOrder(t *testing.T) {
	for i, face := range cartFaces {
		t.Run(face.name, func(t *testing.T) {
			s := newSupplier(t, fmt.Sprintf("again%d", i))
			money := s.wallet()
			b := s.buyer(face, s.token(), 601, "100.00", "重试")
			// 上一次加完购物车就断了：马上重来，不用等
			if r := b.clear(); r.Status != 200 {
				t.Fatalf("清购物车: %s", r)
			}
			if r := b.add(); r.Status != 200 {
				t.Fatalf("加购物车: %s", r)
			}
			start := time.Now()
			if r := b.clear(); r.Status != 200 || time.Since(start) > 2*time.Second {
				t.Fatalf("同一台重来不该排队（等了 %s）: %s", time.Since(start), r)
			}
			if r := b.add(); r.Status != 200 {
				t.Fatalf("再加购物车: %s", r)
			}
			if r := b.settle(); r.Status != 200 {
				t.Fatalf("结算: %s", r)
			}
			// 结算完没付就断了
			if r := b.clear(); r.Status != 200 || face.alreadyUnpaid(r) != b.orderID {
				t.Errorf("应回原来那张未付订单 %d: %s", b.orderID, r)
			}
			if r := b.pay(); r.Status != face.paid {
				t.Fatalf("付款: %s", r)
			}
			if r := b.clear(); r.Status != 400 || r.Msg != "订单已开通,请勿重新开通" {
				t.Errorf("付过的应回已开通: %s", r)
			}
			b.check(t, "重试的这台", "100")
			if got := money(); got != "900 / 1 / 1" {
				t.Errorf("应只有一单、扣一次款: %s", got)
			}
		})
	}
}

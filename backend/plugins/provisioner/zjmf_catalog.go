package provisioner

// 「跟随上游」定价要的上游商品全貌：名称、周期价、每个档位在每个周期下的价格。
//
// v10 的下单页接口（order_page / line）只给档位，不给价；价格藏在算价接口里：
//
//	POST console/v1/product/{pid}/config_option  (is_downstream=1)
//	  → data.preview[{name,value,price,key}]   每个部件（cpu/memory/system_disk/bw/image…）单独一条
//	  → data.price                              整机价（含周期基础价）
//
// 所以档位价是**算出来的**：固定其它部件，逐个档位调算价，从 preview 里把
// 这一部件的价读出来。v10 的部件价格彼此独立（PriceModel 按 rel_type+rel_id+duration_id
// 单独存），组合不影响单价，这么取是准的。带宽/附加 IP/数据盘这类按量的，按上游的每段
// 区间各取两端两点：线性的算出每单位价；分段配价的（step 型是分段累加：整段
// (max-min+1)×单价 累加，末段 (值-min+1)×单价）换算成本地阶梯 unit×数量+flat。
//
// is_downstream=1 时上游回的是**扣掉我们客户等级折扣之后**的价——正是我们的进货价。
//
// 出参口径（与 plugin.UpstreamCycle / UpstreamPrice 的约定一致）：
//   - 周期价 = 默认配置的整机价：select 规格第一档 + 必填 number 规格最小值 + 「时长」行的
//     周期基础价，各部件价由我们自己从第 0 轮算价结果求和；可选的数据盘不计。
//     不用 duration 接口的 price（is_downstream=1 下恒为 0），也不用 data.price。
//   - 档位价 = 相对默认档的差价（默认档 0）；必填按量规格落成 [min,∞) 的差价阶梯；
//     可选按量规格（数据盘）保持绝对价；按线路的带宽都减默认线路默认档的价。
//     于是任意配置的总价 = 周期价 + Σ差价 = 上游绝对价，本地计价引擎不用知道这些。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"Printf/backend_template/pkg/htmlsan"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"

	"github.com/shopspring/decimal"
)

// GetUpstreamProduct 实现 plugin.ProductCatalogSource。
func (p *zjmfPlugin) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	pid := strings.TrimSpace(anyToStr(params["upstream_product_id"]))
	if pid == "" {
		return nil, fmt.Errorf("zjmf: 未选择上游商品")
	}
	mod := p.moduleFor(ctx, params, "")
	if !isVMModule(mod) {
		return nil, fmt.Errorf("zjmf: 「跟随上游」暂只支持云主机/物理机商品（%s 的%w）", mod, plugin.ErrCatalogUnsupported)
	}

	out := &plugin.UpstreamProduct{ID: pid, Currency: "CNY"}
	// 名称/描述：商品详情接口无需登录；拿不到也不拦，名字让运营自己填
	if r, err := c.CallNoAuth(ctx, http.MethodGet, "api/v1/product/"+pid, nil); err == nil && r.OK() {
		out.Name = r.Str("data", "product", "name")
		// V10 存描述时 htmlspecialchars 过、还是整页 HTML，图标是站内相对地址：规整成正常片段再进库
		out.Description = htmlsan.NormalizeUpstreamHTML(r.Str("data", "product", "description"), c.BaseURL)
	}
	// 上游标价币种在商品目录接口上（详情里没有）
	if r, err := c.CallNoAuth(ctx, http.MethodGet, "api/v1/product", nil); err == nil && r.OK() {
		if cc := strings.ToUpper(strings.TrimSpace(r.Str("data", "currency_code"))); cc != "" {
			out.Currency = cc
		}
	}

	specs, disks, err := p.listSpecs(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("zjmf: 上游商品没有可选配置项")
	}
	out.Specs = specs

	base := "console/v1/product/" + pid + "/re" + mod
	defaults := catalogDefaultConfig(specs)
	defaultText := defaultConfigText(specs, defaults)

	// 周期：上游按当前配置回周期列表。它的 price 字段不用——is_downstream=1 下对没配
	// 子客户等级价的账号恒为 0，配了也只是「周期基础价」而非整机价；整机价下面自己算。
	// 上游磁盘配了类型（SSD 之类）时，发出去的每份配置都要按容量补上 disk_type，
	// 不然上游一律回「系统盘配置不存在」。默认配置本身不补：各轮会换容量，类型可能跟着变。
	withDisks := func(cfg map[string]any) map[string]any {
		if !disks.typed() {
			return cfg
		}
		cfg = cloneConfig(cfg)
		disks.fill(cfg)
		return cfg
	}
	dur, err := c.Call(ctx, http.MethodPost, base+"/duration", withDownstream(withDisks(cloneConfig(defaults))))
	if err != nil {
		return nil, err
	}
	if !dur.OK() {
		return nil, dur.Error("zjmf: 读取上游计费周期失败")
	}
	for _, dAny := range dur.List("data") {
		d, _ := dAny.(map[string]any)
		id := anyToStr(d["id"])
		if id == "" {
			continue
		}
		cy := plugin.UpstreamCycle{
			ID:            id,
			Name:          firstNonEmptyStr(anyToStr(d["name_show"]), anyToStr(d["name"])),
			Price:         "0.00",
			DefaultConfig: defaultText,
		}
		num := int(anyToFloat(d["num"]))
		switch strings.ToLower(anyToStr(d["unit"])) {
		case "month":
			cy.Months, cy.Seconds = num, int64(num)*30*86400
		case "year":
			cy.Months, cy.Seconds = num*12, int64(num)*365*86400
		case "day":
			cy.Seconds = int64(num) * 86400
		case "hour":
			cy.Seconds = int64(num) * 3600
		}
		out.Cycles = append(out.Cycles, cy)
	}
	if len(out.Cycles) == 0 {
		return nil, fmt.Errorf("zjmf: 上游商品没有可用的计费周期")
	}

	// 档位价：逐周期、逐档位调算价。每个采样点对上游发**两次**：
	//   成本价：is_downstream=1，上游按我们这个下游账号的客户等级折扣算，就是进货价；
	//   标准价：额外带 price_basis=standard，上游把客户等级清空后算，就是官网挂牌价
	//           （v10 10.6.3 起的官方参数，DurationModel 里 price_basis != 'agent' 就清空 clientLevel）。
	// 两次并行发，但共用 reqGate 这个闸门：在途请求总数仍是 catalogConcurrency，
	// 不会因为多要一份标准价就把上游打成限流；代价是对上游的调用次数翻倍。
	// 老版本上游没有 price_basis，会忽略它（回的还是成本价，数值与成本价相同，这不算"不支持"）；
	// 只有它真报错（非 2xx / status 非 200）才当不支持，整份标准价降级留空。
	reqGate := make(chan struct{}, catalogConcurrency)
	var stdBroken atomic.Bool
	askPrice := func(cfg map[string]any, std bool) (*pricePoint, error) {
		body := map[string]any{"product_id": pid, "qty": 1, "is_downstream": 1, "config_options": withDisks(cfg)}
		if std {
			body["price_basis"] = "standard"
		}
		r, err := func() (*mfapi.Response, error) {
			reqGate <- struct{}{}
			defer func() { <-reqGate }()
			return c.Call(ctx, http.MethodPost, "console/v1/product/"+pid+"/config_option", body)
		}()
		if err != nil {
			return nil, err
		}
		if !r.OK() {
			return nil, r.Error("zjmf: 上游算价失败")
		}
		pt := &pricePoint{byKey: map[string]string{}}
		for _, itAny := range r.List("data", "preview") {
			it, _ := itAny.(map[string]any)
			k := previewKey(it)
			if k == "" {
				continue
			}
			if k == "duration" {
				pt.base = money.Normalize(anyToStr(it["price"]))
				continue
			}
			pt.byKey[k] = money.Normalize(anyToStr(it["price"]))
		}
		// 整机总价 data.price 也放进部件表，键是 totalPriceKey（部件 key 不会带空格，撞不上）
		pt.byKey[totalPriceKey] = money.Normalize(r.Str("data", "price"))
		return pt, nil
	}
	// priceOf 一个采样点的两份价。成本价拿不到是硬错误；标准价拿不到只降级（回 nil），
	// 并且从此不再对上游要标准价——一次不支持，次次都不支持，白打一倍的接口。
	priceOf := func(cycleID string, cfg map[string]any) (*pricePoint, *pricePoint, error) {
		cfg["duration_id"] = cycleID
		var cost, std *pricePoint
		var costErr, stdErr error
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); cost, costErr = askPrice(cfg, false) }()
		if !stdBroken.Load() {
			wg.Add(1)
			go func() { defer wg.Done(); std, stdErr = askPrice(cfg, true) }()
		}
		wg.Wait()
		if costErr != nil {
			return nil, nil, costErr
		}
		if stdErr != nil {
			stdBroken.Store(true)
			std = nil
		}
		return cost, std, nil
	}

	var mu sync.Mutex
	// manualWarn 价格读不出、要运营手填的那几种提醒：给人看的一句话 + 结构化标记（UpstreamProduct.ManualPrice）
	manualWarn := func(sp plugin.ProductSpec, reason, msg string) {
		mu.Lock()
		out.Warnings = append(out.Warnings, msg)
		out.MarkManualPrice(sp.Code, reason)
		mu.Unlock()
	}
	priceErr := func(msg string) {
		mu.Lock()
		out.PriceErrors = append(out.PriceErrors, msg)
		mu.Unlock()
	}
	type priceKey struct{ code, value string }
	prices := map[priceKey]*plugin.UpstreamPrice{}
	// std=true 时写的是标准价那一套字段（StdPrices / StdTiers），口径与成本价完全一样。
	record := func(std bool, code, value string, perUnit bool, cycleID, price string) {
		mu.Lock()
		defer mu.Unlock()
		k := priceKey{code, value}
		up := prices[k]
		if up == nil {
			up = &plugin.UpstreamPrice{SpecCode: code, Value: value, PerUnit: perUnit, Prices: map[string]string{}}
			prices[k] = up
		}
		if std {
			if up.StdPrices == nil {
				up.StdPrices = map[string]string{}
			}
			up.StdPrices[cycleID] = price
			return
		}
		up.Prices[cycleID] = price
	}
	recordTiers := func(std bool, code, cycleID string, tiers []plugin.UpstreamTier) {
		mu.Lock()
		defer mu.Unlock()
		k := priceKey{code, ""}
		up := prices[k]
		if up == nil {
			up = &plugin.UpstreamPrice{SpecCode: code, Prices: map[string]string{}}
			prices[k] = up
		}
		if std {
			if up.StdTiers == nil {
				up.StdTiers = map[string][]plugin.UpstreamTier{}
			}
			up.StdTiers[cycleID] = tiers
			return
		}
		if up.Tiers == nil {
			up.Tiers = map[string][]plugin.UpstreamTier{}
		}
		up.Tiers[cycleID] = tiers
	}
	// select 规格：各档绝对价 → 相对默认档（第一档）的差价。默认档没拿到价就整项跳过
	// （round 0 失败已记 PriceErrors；结果里没这一项已给过手填提醒）。
	settleSelect := func(std bool, sp plugin.ProductSpec, sampled []string, cycleID, ref string) {
		if ref == "" {
			return
		}
		refD := money.Parse(ref)
		for i, v := range sampled {
			if v == "" || i >= len(sp.Options) {
				continue
			}
			record(std, sp.Code, sp.Options[i].Value, false, cycleID, money.Format(money.Parse(v).Sub(refD)))
		}
	}
	// 按量规格算完一轮采样后落成阶梯；推不出来的才提醒手填。
	// 必填的（带宽、附加 IP）落成相对默认量的差价阶梯：inDefaults 时默认量就是本项的最小采样点，
	// 差价在最小值处严格为 0；不在默认配置里的（其它线路的带宽）减的是默认线路默认档的价 ref，
	// 切线路时基础价里那份默认带宽价才能被正确抵掉。可选的（数据盘 0=不加）保持绝对价。
	settleNumber := func(std bool, sp plugin.ProductSpec, pts []float64, sampled []string, cycleID string, first bool, ref string, inDefaults bool) {
		for _, v := range sampled {
			if v == "" {
				return // 某个采样点算价失败，PriceErrors 里已经记了
			}
		}
		unit, tiers, err := numberPricing(sp, pts, sampled)
		if err != nil {
			if first {
				manualWarn(sp, fmt.Sprintf("价格推不出单价或阶梯（%v）", err),
					fmt.Sprintf("「%s」的价格推不出单价或阶梯（%v），需手填", specWarnName(sp, specs), err))
			}
			return
		}
		if numberOptional(sp) {
			recordTiers(std, sp.Code, cycleID, tiers)
			return
		}
		if len(tiers) == 0 {
			tiers = linearTiers(sp, pts, unit, sampled[0])
		}
		recordTiers(std, sp.Code, cycleID, shiftTiers(tiers, pts[0], ref, inDefaults))
	}

	// 参与逐档算价的只有真正标价的部件。区域/线路只是选址；镜像动辄几十个
	// （一个商品 69 个系统是常态），逐个算价会打上百次接口，而镜像几乎都是免费的——
	// 付费镜像给一条提醒让运营手填。
	var selects, numbers, conditional []plugin.ProductSpec
	maxOpts := 0
	for _, sp := range specs {
		if unpricedSpec(sp) {
			continue
		}
		// 带条件的项（按线路的带宽）不能混进逐档轮询：轮询里 line_id 也在换档，
		// 得按它自己的条件单独算
		if len(sp.When) > 0 {
			conditional = append(conditional, sp)
			continue
		}
		switch sp.Type {
		case "select":
			if len(sp.Options) > 0 {
				selects = append(selects, sp)
				if len(sp.Options) > maxOpts {
					maxOpts = len(sp.Options)
				}
			}
		case "number":
			numbers = append(numbers, sp)
		}
	}
	if paid := p.paidImages(ctx, c, base, defaults); len(paid) > 0 {
		out.Warnings = append(out.Warnings, "上游有付费镜像（"+strings.Join(paid, "、")+"），镜像加价需手填")
		out.MarkManualPrice("image_id", "上游有付费镜像（"+strings.Join(paid, "、")+"）")
	}
	// 按量规格的采样点：每段区间两端各一点。分段配价的带宽通常两三段，采样四六次；
	// 与 select 的逐档轮询并在同一批请求里（第 i 轮 number 取第 i 个采样点），不另外加调用。
	// 可选规格（数据盘）第 0 轮不发键（= 不加，默认配置里没有它），采样点整体后移一轮。
	samplesOf := map[string][]float64{}
	sampleOffset := map[string]int{}
	maxSamples := 0
	for _, sp := range numbers {
		pts := numberSamplePoints(sp)
		samplesOf[sp.Code] = pts
		if numberOptional(sp) {
			sampleOffset[sp.Code] = 1
		}
		if n := len(pts) + sampleOffset[sp.Code]; n > maxSamples {
			maxSamples = n
		}
	}

	runCycle := func(ci int) {
		cy := &out.Cycles[ci]
		// 第 i 轮：每个 select 规格都取自己的第 i 个档位（不够长的停在最后一个），
		// 每个 number 规格取自己的第 i 个采样点（同样停在最后一个）；一次算价同时读出
		// 所有部件这一档的价，调用次数 = 档位数 / 采样点数里最多的那个。
		// 第 0 轮就是默认配置（select 取第一档、必填 number 取最小采样点、可选 number 不发）——
		// 它的各部件价之和就是整机价，也是所有差价的基准。上游对 3 秒内的同样请求会当成
		// 重复请求拒掉，客户端要干等，所以各轮的请求体都不一样。
		rounds := maxOpts
		if maxSamples > rounds {
			rounds = maxSamples
		}
		newSamples := func() *cycleSamples {
			s := &cycleSamples{sel: map[string][]string{}, num: map[string][]string{}, round0: map[string]string{}, ok: true}
			for _, sp := range selects {
				s.sel[sp.Code] = make([]string, len(sp.Options))
			}
			for _, sp := range numbers {
				s.num[sp.Code] = make([]string, len(samplesOf[sp.Code]))
			}
			return s
		}
		cost, stdS := newSamples(), newSamples()
		numMissing := map[string]bool{} // 算价结果里根本没有这一项（按成本价那份判定）
		for i := 0; i < rounds; i++ {
			cfg := cloneConfig(defaults)
			for _, sp := range selects {
				opt := sp.Options[min(i, len(sp.Options)-1)]
				setConfigValue(cfg, sp, opt.Value)
			}
			for _, sp := range numbers {
				pts := samplesOf[sp.Code]
				idx := i - sampleOffset[sp.Code]
				if idx < 0 {
					deleteConfigValue(cfg, sp)
					continue
				}
				setConfigValue(cfg, sp, fmtNum(pts[min(idx, len(pts)-1)]))
			}
			costPt, stdPt, err := priceOf(cy.ID, cfg)
			if err != nil {
				priceErr(fmt.Sprintf("周期「%s」第 %d 档算价失败：%v", cy.Name, i+1, err))
				continue
			}
			if stdPt == nil {
				stdS.ok = false
			}
			// 两份采样按同一套规则拆开；提醒只按成本价那份报一次，不然同一句话报两遍
			fill := func(s *cycleSamples, pt *pricePoint, warnOn bool) {
				if pt == nil {
					return
				}
				if i == 0 {
					s.round0 = pt.byKey
				}
				for _, sp := range selects {
					if i >= len(sp.Options) {
						continue
					}
					price, ok := pt.byKey[previewKeyForSpec(sp)]
					if !ok && optionalSpecNone(sp, sp.Options[i].Value) {
						// 数据盘选「不加」：没发这个部件，算价结果里自然没有它，价就是 0
						price, ok = "0.00", true
					}
					if !ok {
						if warnOn && ci == 0 && i == 0 && !unpricedSpec(sp) {
							manualWarn(sp, "上游算价结果里没有这一项", fmt.Sprintf("上游算价结果里没有「%s」这一项，它的档位价需手填", specWarnName(sp, specs)))
						}
						continue
					}
					s.sel[sp.Code][i] = price
				}
				for _, sp := range numbers {
					idx := i - sampleOffset[sp.Code]
					if idx < 0 || idx >= len(samplesOf[sp.Code]) {
						continue
					}
					price, ok := pt.byKey[previewKeyForSpec(sp)]
					if !ok {
						if warnOn {
							numMissing[sp.Code] = true
						}
						continue
					}
					s.num[sp.Code][idx] = price
				}
			}
			fill(cost, costPt, true)
			fill(stdS, stdPt, false)
			if i == 0 {
				cy.Price = machinePrice(costPt.byKey, costPt.base)
				if stdPt != nil {
					cy.StdPrice = machinePrice(stdPt.byKey, stdPt.base)
				}
			}
		}
		settleAll := func(s *cycleSamples, std bool) {
			if std && (!s.ok || stdBroken.Load()) {
				return
			}
			for _, sp := range selects {
				settleSelect(std, sp, s.sel[sp.Code], cy.ID, s.sel[sp.Code][0])
			}
			for _, sp := range numbers {
				if numMissing[sp.Code] {
					if !std && ci == 0 {
						manualWarn(sp, "上游算价结果里没有这一项", fmt.Sprintf("上游算价结果里没有「%s」这一项，它的单价需手填", specWarnName(sp, specs)))
					}
					continue
				}
				settleNumber(std, sp, samplesOf[sp.Code], s.num[sp.Code], cy.ID, !std && ci == 0, "", true)
			}
		}
		settleAll(cost, false)
		settleAll(stdS, true)

		// 条件项：把条件（line_id=某线路）压进默认配置再算。select 每档一次，number 每个采样点一次。
		// 差价基准是默认配置里同一部件（同一上游键）的价：默认线路的带宽档进了整机价，
		// 各线路的档位都减它。默认配置里没有同名部件（某线路独有的加购项）时基准为 0，差价即绝对价。
		for _, sp := range conditional {
			key := previewKeyForSpec(sp)
			refOf := func(s *cycleSamples) string {
				if v := s.round0[key]; v != "" {
					return v
				}
				return "0.00"
			}
			ref, stdRef := refOf(cost), refOf(stdS)
			inDefaults := sp.WhenMatches(defaults)
			withWhen := func() map[string]any {
				cfg := cloneConfig(defaults)
				for k, v := range sp.When {
					cfg[k] = v
				}
				// 默认配置里可能带着"默认线路"的同名项（bw）；先清掉，下面按本项的值填
				delete(cfg, firstSeg(sp.UpstreamKey, sp.Code))
				return cfg
			}
			// 本项就在默认配置里、要算的又正是默认值：与第 0 轮是同一份请求，直接复用结果
			// （上游 3 秒内同样的请求会当成重复拒掉）
			fromRound0 := func(s *cycleSamples, v string) (string, bool) {
				if !inDefaults || getConfigValue(defaults, sp) != v {
					return "", false
				}
				price, ok := s.round0[key]
				return price, ok
			}
			pick := func(pt *pricePoint, v string) (string, bool) {
				price, ok := pt.byKey[key]
				if !ok && optionalSpecNone(sp, v) {
					price, ok = "0.00", true
				}
				return price, ok
			}
			stdOK := stdS.ok && !stdBroken.Load()
			switch sp.Type {
			case "select":
				sampled := make([]string, len(sp.Options))
				stdSampled := make([]string, len(sp.Options))
				for j, opt := range sp.Options {
					price, hit := fromRound0(cost, opt.Value)
					stdPrice, stdHit := fromRound0(stdS, opt.Value)
					if !hit {
						cfg := withWhen()
						setConfigValue(cfg, sp, opt.Value)
						costPt, stdPt, err := priceOf(cy.ID, cfg)
						if err != nil {
							priceErr(fmt.Sprintf("周期「%s」「%s」档位 %s 算价失败：%v", cy.Name, specWarnName(sp, specs), opt.Label, err))
							continue
						}
						price, hit = pick(costPt, opt.Value)
						stdPrice, stdHit = "", false
						if stdPt != nil {
							stdPrice, stdHit = pick(stdPt, opt.Value)
						}
					}
					if !hit {
						if ci == 0 {
							manualWarn(sp, "上游算价结果里没有这一项", fmt.Sprintf("上游算价结果里没有「%s」这一项，它的档位价需手填", specWarnName(sp, specs)))
						}
						break
					}
					sampled[j] = price
					if !stdHit {
						stdOK = false
					}
					stdSampled[j] = stdPrice
				}
				if len(sampled) > 0 && sampled[0] != "" {
					settleSelect(false, sp, sampled, cy.ID, ref)
				}
				if stdOK && len(stdSampled) > 0 && stdSampled[0] != "" {
					settleSelect(true, sp, stdSampled, cy.ID, stdRef)
				}
			case "number":
				pts := numberSamplePoints(sp)
				sampled := make([]string, len(pts))
				stdSampled := make([]string, len(pts))
				failed := false
				for j, v := range pts {
					price, hit := fromRound0(cost, fmtNum(v))
					stdPrice, stdHit := fromRound0(stdS, fmtNum(v))
					if !hit {
						cfg := withWhen()
						setConfigValue(cfg, sp, fmtNum(v))
						costPt, stdPt, err := priceOf(cy.ID, cfg)
						if err != nil {
							priceErr(fmt.Sprintf("周期「%s」「%s」取 %s 算价失败：%v", cy.Name, specWarnName(sp, specs), fmtNum(v), err))
							failed = true
							break
						}
						price, hit = pick(costPt, fmtNum(v))
						stdPrice, stdHit = "", false
						if stdPt != nil {
							stdPrice, stdHit = pick(stdPt, fmtNum(v))
						}
					}
					if !hit {
						if ci == 0 {
							manualWarn(sp, "上游算价结果里没有这一项", fmt.Sprintf("上游算价结果里没有「%s」这一项，它的单价需手填", specWarnName(sp, specs)))
						}
						failed = true
						break
					}
					sampled[j] = price
					if !stdHit {
						stdOK = false
					}
					stdSampled[j] = stdPrice
				}
				if !failed {
					settleNumber(false, sp, pts, sampled, cy.ID, ci == 0, ref, inDefaults)
					if stdOK {
						settleNumber(true, sp, pts, stdSampled, cy.ID, false, stdRef, inDefaults)
					}
				}
			}
		}
	}
	// 各周期彼此独立（请求体不同，不会撞上游 3 秒防重），并行跑：一个 6 周期 × 8 档
	// 的商品串行要打五六十次接口，一分钟打不完，前面的 nginx 60 秒就断了——
	// 内测客户「预览价用不了」就是这么来的。并发压在 catalogConcurrency，别把上游打成限流。
	runParallel(len(out.Cycles), catalogConcurrency, runCycle)
	// 标准价：只要有一次请求被上游拒了，整份就不可信——留空并说明，别让"按标准价九折"
	// 悄悄退化成"按成本价九折"卖成亏本价。
	if stdBroken.Load() {
		for i := range out.Cycles {
			out.Cycles[i].StdPrice = ""
		}
		for _, up := range prices {
			up.StdPrices, up.StdTiers = nil, nil
		}
		out.Warnings = append(out.Warnings, "上游不支持标准价（price_basis），标准价按成本价显示")
	} else {
		out.StdPriceSupported = true
	}
	// 各周期各报一次同一句话（按线路的带宽更是每条线路各报一次），去重后再给运营看
	out.Warnings = dedupeSorted(out.Warnings)
	out.PriceErrors = dedupeSorted(out.PriceErrors)

	for _, up := range prices {
		out.Prices = append(out.Prices, *up)
	}
	sortUpstreamPrices(out.Prices)
	return out, nil
}

// totalPriceKey 一次采样回的部件表里放整机总价用的键。
const totalPriceKey = " total"

// catalogConcurrency 同时压在上游身上的算价请求数上限。成本价与标准价两份请求共用
// 这个额度——多要一份标准价只是让总请求数翻倍，不该让瞬时并发也翻倍去撞上游限流。
const catalogConcurrency = 3

// pricePoint 一次算价采样的结果：各部件价（键是 previewKey）+「时长」行的周期基础价。
type pricePoint struct {
	byKey map[string]string
	base  string
}

// cycleSamples 一个周期跑完一轮采样后，某一种价（成本价 / 标准价）的全部样本。
// ok=false 表示这份口径中途缺样本（标准价被上游拒了），不能拿去结算。
type cycleSamples struct {
	sel    map[string][]string // select 规格 code → 每档的绝对价（"" = 这一档没拿到）
	num    map[string][]string // number 规格 code → 每个采样点的价
	round0 map[string]string   // 默认配置下各部件的价：差价的基准
	ok     bool
}

// machinePrice 默认配置的整机价 = 算价结果里各部件价之和 + 「时长」行的周期基础价。
// 不用 data.price：它含的是这一次请求里发了的所有部件，而我们要的是"默认配置"的价。
func machinePrice(byKey map[string]string, basePrice string) string {
	total := money.Parse(basePrice)
	for k, v := range byKey {
		if k == totalPriceKey {
			continue
		}
		total = total.Add(money.Parse(v))
	}
	return money.Format(total)
}

// linearTiers 线性按量价换成单段阶梯 [min, ∞) unit×数量；整个规格只有一个取值时
// 单价拆不出来（p/lo 四位小数乘回去未必是 p），整段当固定费。
func linearTiers(sp plugin.ProductSpec, pts []float64, unit, pLo string) []plugin.UpstreamTier {
	segs := numberSegments(sp)
	if len(segs) == 1 && segs[0].Max <= segs[0].Min {
		return []plugin.UpstreamTier{{Start: fmtNum(pts[0]), Unit: "0.0000", Flat: money.Format(money.Parse(pLo))}}
	}
	return []plugin.UpstreamTier{{Start: fmtNum(pts[0]), Unit: money.Format4(money.Parse(unit)), Flat: "0.00"}}
}

// shiftTiers 把绝对价阶梯改成相对默认量的差价阶梯：每段 flat 减去基准价。
// inDefaults 时基准 = 本地阶梯在最小量 lo 处算出的价（用落库后的 4 位单价、2 位固定费算，
// 计价引擎对默认配置得出的差价才严格为 0）；否则基准是调用方给的 ref（默认线路默认档的价）。
func shiftTiers(tiers []plugin.UpstreamTier, lo float64, ref string, inDefaults bool) []plugin.UpstreamTier {
	if len(tiers) == 0 {
		return tiers
	}
	refD := money.Parse(ref)
	if inDefaults {
		t0 := tiers[0]
		refD = money.Parse(t0.Unit).Mul(decimal.NewFromFloat(lo)).Add(money.Parse(t0.Flat))
	}
	out := make([]plugin.UpstreamTier, len(tiers))
	for i, t := range tiers {
		t.Flat = money.Format(money.Parse(t.Flat).Sub(refD))
		out[i] = t
	}
	return out
}

// numberOptional 可加可不加的按量规格（数据盘 Min=0，0=不加）：默认配置不含它，价保持绝对价。
func numberOptional(sp plugin.ProductSpec) bool {
	if sp.Type != "number" {
		return false
	}
	segs := numberSegments(sp)
	return len(segs) > 0 && sp.Min < segs[0].Min
}

// defaultConfigText 整机价对应的默认配置给运营看：「1核·1GB·30GB·1Mbps」。
// 只列标价部件；可选规格（数据盘）不在默认配置里，不列。
func defaultConfigText(specs []plugin.ProductSpec, defaults map[string]any) string {
	var parts []string
	for _, sp := range specs {
		if unpricedSpec(sp) || !sp.WhenMatches(defaults) {
			continue
		}
		switch sp.Type {
		case "select":
			if len(sp.Options) == 0 || optionalSpecNone(sp, sp.Options[0].Value) {
				continue
			}
			parts = append(parts, strings.TrimSpace(firstNonEmptyStr(sp.Options[0].Label, sp.Options[0].Value+sp.Unit)))
		case "number":
			if numberOptional(sp) {
				continue
			}
			parts = append(parts, fmtNum(numberSamplePoints(sp)[0])+sp.Unit)
		}
	}
	return strings.Join(parts, "·")
}

// runParallel 并发执行 n 个任务，最多 limit 个同时跑；全部结束才返回。
func runParallel(n, limit int, fn func(i int)) {
	if limit <= 0 {
		limit = 1
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, limit)
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			fn(i)
		}(i)
	}
	wg.Wait()
}

// firstSeg 上游键的第一段（system_disk.size → system_disk）。
func firstSeg(upstreamKey, code string) string {
	key := upstreamKey
	if key == "" {
		key = code
	}
	if i := strings.Index(key, "."); i > 0 {
		key = key[:i]
	}
	return key
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// sortUpstreamPrices 按规格、档位值排序，出参稳定。
func sortUpstreamPrices(ps []plugin.UpstreamPrice) {
	sort.Slice(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		if a.SpecCode != b.SpecCode {
			return a.SpecCode < b.SpecCode
		}
		return anyToFloat(a.Value) < anyToFloat(b.Value)
	})
}

// catalogDefaultConfig 按每个规格的默认值拼一份可算价的配置：select 第一档、必填 number 最小值；
// 可选的按量规格（数据盘 0=不加）不发键——这就是整机价对应的「默认配置」。
func catalogDefaultConfig(specs []plugin.ProductSpec) map[string]any {
	cfg := map[string]any{
		// 4.2 起算价必填；只有 VPC 网络的商品才会不是 normal，那种商品下单页也不会走这条路
		"network_type": "normal",
	}
	for _, sp := range specs {
		// 带条件的项（其它线路的带宽）只在条件满足时才进默认配置；
		// 线路项排在带宽前面，此时 cfg 里已有 line_id
		if !sp.WhenMatches(cfg) || numberOptional(sp) {
			continue
		}
		v := sp.Default
		if v == "" && sp.Type == "number" {
			v = fmtNum(sp.Min)
		}
		if v == "" && len(sp.Options) > 0 {
			v = sp.Options[0].Value
		}
		if v != "" {
			setConfigValue(cfg, sp, v)
		}
	}
	return cfg
}

// optionalSpecNone 可加可不加的部件（数据盘）选了「不加」。
// 上游对 data_disk[0][size]=0 报「数据盘配置不存在」，不发这个键才是"没有数据盘"。
func optionalSpecNone(sp plugin.ProductSpec, v string) bool {
	key := sp.UpstreamKey
	if key == "" {
		key = sp.Code
	}
	return strings.HasPrefix(key, "data_disk") && strings.TrimSpace(v) == "0"
}

// setConfigValue 把规格值写进上游配置；UpstreamKey 带点的是嵌套（system_disk.size）。
func setConfigValue(cfg map[string]any, sp plugin.ProductSpec, v string) {
	key := sp.UpstreamKey
	if key == "" {
		key = sp.Code
	}
	if optionalSpecNone(sp, v) {
		delete(cfg, "data_disk")
		return
	}
	parts := strings.Split(key, ".")
	m := cfg
	for _, part := range parts[:len(parts)-1] {
		sub, _ := m[part].(map[string]any)
		if sub == nil {
			sub = map[string]any{}
			m[part] = sub
		}
		m = sub
	}
	m[parts[len(parts)-1]] = v
}

// deleteConfigValue 把规格从上游配置里去掉（可选部件"不加"）。
func deleteConfigValue(cfg map[string]any, sp plugin.ProductSpec) {
	key := sp.UpstreamKey
	if key == "" {
		key = sp.Code
	}
	// 可选部件都是整个数组/对象一起发（data_disk[0][size]），去掉第一段即可
	delete(cfg, firstSeg(key, sp.Code))
}

// getConfigValue 读上游配置里这个规格现在的值；没有回空串。
func getConfigValue(cfg map[string]any, sp plugin.ProductSpec) string {
	key := sp.UpstreamKey
	if key == "" {
		key = sp.Code
	}
	parts := strings.Split(key, ".")
	m := cfg
	for _, part := range parts[:len(parts)-1] {
		sub, _ := m[part].(map[string]any)
		if sub == nil {
			return ""
		}
		m = sub
	}
	v, ok := m[parts[len(parts)-1]]
	if !ok || v == nil {
		return ""
	}
	return anyToStr(v)
}

func cloneConfig(cfg map[string]any) map[string]any {
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if sub, ok := v.(map[string]any); ok {
			out[k] = cloneConfig(sub)
		} else {
			out[k] = v
		}
	}
	return out
}

func withDownstream(cfg map[string]any) map[string]any {
	cfg["is_downstream"] = 1
	return cfg
}

// previewKey 算价结果一行对应哪个部件。新版带 key 字段；老版只能按名字认。
// 「时长」行从来不带 key，名字随上游账号语言变（时长 / 時長 / Duration / duration），
// 按名字认一律不分大小写。
func previewKey(it map[string]any) string {
	if k := strings.TrimSpace(anyToStr(it["key"])); k != "" {
		return k
	}
	name := strings.TrimSpace(anyToStr(it["name"]))
	lower := strings.ToLower(name)
	for _, d := range []string{"时长", "時長", "duration"} {
		if strings.Contains(lower, d) {
			return "duration"
		}
	}
	switch lower {
	case "cpu":
		return "cpu"
	case "内存", "memory":
		return "memory"
	case "系统盘", "system disk":
		return "system_disk"
	case "带宽", "bandwidth":
		return "bw"
	case "操作系统", "operating system", "镜像":
		return "image"
	case "附加ip", "ip", "ipv4数量":
		return "ip_num"
	}
	// 上游开了免费数据盘时会 push 一行 "1个数据盘" 不带 key（DurationModel 兼容分支）
	if strings.Contains(name, "数据盘") || strings.Contains(lower, "data disk") {
		return "data_disk"
	}
	return ""
}

// specWarnName 告警里怎么称呼一个规格：带条件的（按线路的带宽）把线路名带上，
// 不然两条线路的带宽都叫「带宽」，运营看到两条一模一样的提示不知道在说谁。
func specWarnName(sp plugin.ProductSpec, specs []plugin.ProductSpec) string {
	if len(sp.When) == 0 {
		return sp.Name
	}
	keys := make([]string, 0, len(sp.When))
	for k := range sp.When {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		v := sp.When[k]
		label := v
		for _, o := range specs {
			if o.Code != k {
				continue
			}
			for _, opt := range o.Options {
				if opt.Value == v && strings.TrimSpace(opt.Label) != "" {
					label = opt.Label
				}
			}
		}
		if k == "line_id" && !strings.Contains(label, "线路") {
			label += " 线路"
		}
		parts = append(parts, label)
	}
	return sp.Name + "（" + strings.Join(parts, "、") + "）"
}

// dedupeSorted 去重并排序，出参稳定。
func dedupeSorted(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// unpricedSpec 上游本来就不单独标价的规格（区域、线路只是选址），
// 算价结果里没有它们是正常的，不用提醒运营手填。
func unpricedSpec(sp plugin.ProductSpec) bool {
	switch sp.Code {
	case "data_center_id", "line_id", "image_id":
		return true
	}
	return false
}

// paidImages 上游镜像列表里标了收费的镜像名。
func (p *zjmfPlugin) paidImages(ctx context.Context, c *mfapi.Client, base string, cfg map[string]any) []string {
	img, err := c.Call(ctx, http.MethodGet, base+"/image", map[string]any{
		"is_downstream": 1, "data_center_id": cfg["data_center_id"], "line_id": cfg["line_id"],
	})
	if err != nil || !img.OK() {
		return nil
	}
	var paid []string
	for _, gAny := range img.List("data", "list") {
		g, _ := gAny.(map[string]any)
		imgs, _ := g["image"].([]any)
		for _, iAny := range imgs {
			im, _ := iAny.(map[string]any)
			if anyToStr(im["charge"]) == "1" && money.IsPositive(money.Normalize(anyToStr(im["price"]))) {
				paid = append(paid, anyToStr(im["name"]))
			}
		}
	}
	return paid
}

// previewKeyForSpec 本地规格在算价结果里叫什么。
func previewKeyForSpec(sp plugin.ProductSpec) string {
	key := sp.UpstreamKey
	if key == "" {
		key = sp.Code
	}
	if i := strings.Index(key, "."); i > 0 {
		key = key[:i]
	}
	switch key {
	case "image_id":
		return "image"
	case "data_center_id":
		return "country"
	case "line_id":
		return "line"
	}
	return key
}

// numberSegments 按量规格的各段区间：上游给了分段就用分段，否则整个 [Min, Max] 一段。
// 可选规格（数据盘 Min=0，0=不加）从最小正值起：0 视为 0 元，不用问上游。
func numberSegments(sp plugin.ProductSpec) []plugin.SpecSegment {
	if len(sp.Segments) > 0 {
		return sp.Segments
	}
	lo := sp.Min
	if lo <= 0 {
		lo = sp.Step
	}
	if lo <= 0 {
		lo = 1
	}
	hi := sp.Max
	if hi < lo {
		hi = lo
	}
	return []plugin.SpecSegment{{Min: lo, Max: hi, Step: sp.Step}}
}

// numberSamplePoints 采样点：每段的两端（单点段只取一点），升序。
func numberSamplePoints(sp plugin.ProductSpec) []float64 {
	var pts []float64
	for _, sg := range numberSegments(sp) {
		pts = append(pts, sg.Min)
		if sg.Max > sg.Min {
			pts = append(pts, sg.Max)
		}
	}
	return pts
}

// numberPricing 按采样点的价推导按量规格的定价。
//
// 每段两点 (lo, p_lo) (hi, p_hi) 解出该段 unit = (p_hi-p_lo)/(hi-lo)、flat = p_lo - unit×lo；
// 所有段 flat≈0 且 unit 一致就是线性，回每单位价；否则回阶梯 [lo_k, lo_{k+1})。
// 可选规格（Min 小于首段起点，0=不加）总是回阶梯：0 落不进任何阶梯就按 0 元算，
// 而 per_unit 计价项对 0 会按最小数量 1 收一单位的钱。
// 采样点数与段对不上、单价为负（上游返回不一致）时报错，让运营手填。
func numberPricing(sp plugin.ProductSpec, pts []float64, prices []string) (string, []plugin.UpstreamTier, error) {
	segs := numberSegments(sp)
	if len(pts) != len(prices) {
		return "", nil, fmt.Errorf("采样点 %d 个、价格 %d 个", len(pts), len(prices))
	}
	type seg struct {
		lo, hi     float64
		unit, flat decimal.Decimal
	}
	var derived []seg
	i := 0
	for _, sg := range segs {
		if i >= len(pts) || pts[i] != sg.Min {
			return "", nil, fmt.Errorf("采样点与区间对不上")
		}
		pLo := money.Parse(prices[i])
		i++
		d := seg{lo: sg.Min, hi: sg.Max}
		if sg.Max > sg.Min {
			if i >= len(pts) || pts[i] != sg.Max {
				return "", nil, fmt.Errorf("采样点与区间对不上")
			}
			pHi := money.Parse(prices[i])
			i++
			d.unit = pHi.Sub(pLo).Div(decimal.NewFromFloat(sg.Max - sg.Min))
			d.flat = pLo.Sub(d.unit.Mul(decimal.NewFromFloat(sg.Min)))
		} else {
			// 单点段：只有一个价，没法拆单价，整段当固定费
			d.unit, d.flat = decimal.Zero, pLo
		}
		if d.unit.IsNegative() {
			return "", nil, fmt.Errorf("区间 %s-%s 数量越大越便宜，上游返回不一致", fmtNum(sg.Min), fmtNum(sg.Max))
		}
		derived = append(derived, d)
	}
	if len(derived) == 0 {
		return "", nil, fmt.Errorf("没有可用区间")
	}
	tol := decimal.NewFromFloat(0.011) // 上游价保留两位，允许一分钱取整误差
	optional := sp.Min < segs[0].Min
	linear := !optional
	for _, d := range derived {
		if d.flat.Abs().GreaterThan(tol) || d.unit.Sub(derived[0].unit).Abs().GreaterThan(decimal.NewFromFloat(0.00011)) {
			linear = false
			break
		}
	}
	if linear {
		if derived[0].hi == derived[0].lo && derived[0].lo > 0 && len(derived) == 1 {
			// 整个规格只有一个取值：单价 = 价/数量（与旧口径一致）
			return money.Format4(derived[0].flat.Div(decimal.NewFromFloat(derived[0].lo))), nil, nil
		}
		return money.Format4(derived[0].unit), nil, nil
	}
	tiers := make([]plugin.UpstreamTier, 0, len(derived))
	for k, d := range derived {
		t := plugin.UpstreamTier{Start: fmtNum(d.lo), Unit: money.Format4(d.unit), Flat: money.Format(d.flat)}
		if k+1 < len(derived) {
			t.End = fmtNum(derived[k+1].lo)
		}
		tiers = append(tiers, t)
	}
	return "", tiers, nil
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

var _ plugin.ProductCatalogSource = (*zjmfPlugin)(nil)

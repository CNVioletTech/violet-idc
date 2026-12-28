package migration_service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/billingcycle"
	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/password"
	"Printf/backend_template/pkg/snowflake"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Options 一次导入的口径。
type Options struct {
	// 以下三项是每次运行时由调用方设置的，不随任务口径持久化
	JobID      int64 `json:"-"`
	OperatorID int64 `json:"-"`
	DryRun     bool  `json:"-"`

	IncludeDeletedHosts bool   // 已删除/已取消的实例也导（作为已终止实例）
	ImportProducts      bool   // 商品/分组/价目表；关闭后实例与订单挂到占位商品（等级型商品仍会参与代理等级映射）
	ImportOrders        bool   // 历史订单进 orders
	ImportTickets       bool   // 工单
	ImportArticles      bool   // 知识库/公告
	ImportAdmins        bool   // 管理员（密码重置）
	ImportPromos        bool   // 优惠码
	ImportHistory       bool   // 账单/余额流水/支付流水进只读历史表
	BookBalances        bool   // 期初余额调账入账
	PasswordPolicy      string // bridge：旧哈希随用户保存，登录时校验后换 bcrypt；reset：不保存旧哈希
	AuthCode            string // 来源站点的 AUTHCODE（bridge 用）
	Currency            string // 默认 CNY
	SourceLabel         string // 报告里显示的来源名，如「魔方财务 3.7.6」
	// MapAgentTiers 老财务把「代理等级」当商品卖（银牌代理-用云8折…）：打开后这类商品映射成
	// 本平台的代理商等级（reseller_levels），持有它的客户成为对应等级的代理商（resellers），
	// 不再当作服务实例导入。识别规则：商品类型 other 且名称含 AgentTierKeyword，或所在分组名含该词。
	MapAgentTiers    bool
	AgentTierKeyword string // 默认「代理」

	// RebuildProductSpecs 重跑任务时，按来源重建**已导入**商品的规格与规格计价（区域/节点等开通参数
	// 只补缺的键），并按同一映射翻译这些商品下已导入实例的规格快照。给早期版本导入的商品补规格价、
	// 补魔方云口径用；会覆盖这些商品现有的规格模板和迁移生成的计价项（运营手加的计价项不动），
	// 基础价、上下架、分类、资源类型不动。默认关。
	RebuildProductSpecs bool

	// Progress 进度回调（阶段, 已处理, 总数），可为 nil。函数不能进 JSON：不加 "-" 会让整个
	// Options 序列化失败，任务口径静默丢成 {}（后台接口 /sources 也会 500）。
	Progress func(stage string, done, total int) `json:"-"`
}

// DefaultOptions 默认全导、期初余额入账、密码桥接。
func DefaultOptions() Options {
	return Options{
		ImportProducts: true,
		ImportOrders:   true, ImportTickets: true, ImportArticles: true, ImportAdmins: true, ImportPromos: true,
		ImportHistory: true, BookBalances: true, PasswordPolicy: "bridge", Currency: "CNY",
		MapAgentTiers: true, AgentTierKeyword: "代理",
	}
}

// tierInfo 一个「代理等级型商品」→ 本平台代理商等级。
type tierInfo struct {
	product *migrate.Product
	rate    string // 采购折扣率 0.8 = 8 折；解析不出为 "1"
	levelID int64
}

var tierRateRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*折`)

// tierRateFromName 「用云8折」→ 0.80，「85折」→ 0.85，「5折代理」→ 0.50；没有折扣字样 → 1。
func tierRateFromName(name string) string {
	m := tierRateRe.FindStringSubmatch(name)
	if len(m) < 2 {
		return "1"
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil || f <= 0 {
		return "1"
	}
	switch {
	case f == 10: // 「10折」= 不打折
		return "1"
	case f > 10: // 「85折」
		f /= 100
	default: // 「8折」「8.5折」
		f /= 10
	}
	if f <= 0 || f >= 1 {
		return "1"
	}
	return strconv.FormatFloat(f, 'f', 4, 64)
}

// isAgentTierProduct 识别代理等级型商品。
func (w *writer) isAgentTierProduct(p *migrate.Product, categoryName string) bool {
	if !w.opt.MapAgentTiers || p == nil {
		return false
	}
	kw := w.opt.AgentTierKeyword
	if kw == "" {
		kw = "代理"
	}
	if strings.EqualFold(p.Type, "other") && strings.Contains(p.Name, kw) {
		return true
	}
	return strings.Contains(categoryName, kw) && strings.Contains(p.Name, kw)
}

// Counter 一类对象的计数。
type Counter struct {
	Created int `json:"created"`
	Matched int `json:"matched"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// Issue 一条需要人看的记录。
type Issue struct {
	Level   string `json:"level"` // warn / error
	Entity  string `json:"entity"`
	Code    string `json:"code,omitempty"` // 需要前端单独归类的问题，见 IssueXxx；空 = 普通提醒
	SrcID   int64  `json:"src_id,omitempty"`
	Message string `json:"message"`
}

// Report 导入结果。
type Report struct {
	DryRun        bool                `json:"dry_run"`
	System        string              `json:"system"`
	Version       string              `json:"version"`
	Counts        map[string]*Counter `json:"counts"`
	Issues        []Issue             `json:"issues"`
	IssuesTotal   int                 `json:"issues_total"`
	ErrorsTotal   int                 `json:"errors_total"`   // 其中错误级别的条数
	BalanceBooked string              `json:"balance_booked"` // 本次入账余额合计
	BalanceCount  int                 `json:"balance_count"`
	Drift         *Drift              `json:"drift,omitempty"` // 已导入、但和这份备份对不上的（重跑才有）
	StartedAt     time.Time           `json:"started_at"`
	FinishedAt    time.Time           `json:"finished_at"`
	Endpoints     []string            `json:"endpoints,omitempty"` // 建出来的接入点（需人工核对凭据）
}

const maxIssues = 500

func (r *Report) count(entity string) *Counter {
	c, ok := r.Counts[entity]
	if !ok {
		c = &Counter{}
		r.Counts[entity] = c
	}
	return c
}

func (r *Report) issue(level, entity string, srcID int64, msg string) {
	r.issueCode(level, entity, srcID, "", msg)
}

// issueCode 记一条。清单有上限，满了以后错误挤掉最后一条提醒：提醒多的站不能把错误淹没掉。
func (r *Report) issueCode(level, entity string, srcID int64, code, msg string) {
	r.IssuesTotal++
	if level == "error" {
		r.ErrorsTotal++
	}
	if len(r.Issues) >= maxIssues {
		if level != "error" {
			return
		}
		i := len(r.Issues) - 1
		for i >= 0 && r.Issues[i].Level == "error" {
			i--
		}
		if i < 0 {
			return
		}
		r.Issues = append(r.Issues[:i], r.Issues[i+1:]...)
	}
	r.Issues = append(r.Issues, Issue{Level: level, Entity: entity, SrcID: srcID, Code: code, Message: msg})
}

// writer 一次导入的上下文。
type writer struct {
	ctx    context.Context // 写库用，不随取消中断：一条要么写全、要么没写
	stop   context.Context // 取消信号，只在两条之间看，见 progress
	ds     *migrate.Dataset
	opt    Options
	links  *linkStore
	report *Report
	sys    string
	// 来源 id → 本地 id（含本次 dry-run 的占位 id）
	groups, admins, categories, endpoints, products, tenants, users, hosts, orders, depts map[int64]int64
	// 魔方3 一级分组（独立表，与 categories 的来源 id 各自编号）→ 本地分类 id
	firstCategories map[int64]int64
	// 本地资产账户：tenant → account
	accounts map[int64]int64
	// 全部账号的索引（认人用），以及已查到的 用户 → 租户
	known        *accountIndex
	tenantByUser map[int64]int64
	resourceType map[string]int64
	fakeID       int64
	balanceTotal string
	// 代理等级型商品（来源商品 id → 等级）
	tiers map[int64]*tierInfo
	// 来源商品 id → 规格迁移方案（实例规格快照按它翻译）
	specPlans map[int64]*specPlan
	// 本地接入点 id → 名称（按接入点建资源类型用）
	endpointTitles map[int64]string
	// goneCategories 登记过、但本地分类已经被删掉的来源分组。不拿它当目标，
	// 等本次真有新商品 / 新子分组要放进去时再重建，见 reviveCategory
	goneCategories map[linkKey]categoryStep
	// defaultCategoryID 「迁移商品」兜底分类，本次任务内缓存（以前是包级变量，跨任务沿用，
	// 站长删掉它以后同一进程再跑迁移，新商品还会挂回删掉的那个）
	defaultCategoryID int64
}

// Run 把 Dataset 写进库。dry-run 只读不写，返回同样形状的报告。
func Run(ctx context.Context, ds *migrate.Dataset, opt Options) (*Report, error) {
	if ds == nil {
		return nil, errors.New("空数据集")
	}
	if opt.Currency == "" {
		opt.Currency = "CNY"
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errors.New("数据库未初始化")
	}
	if !opt.DryRun {
		release, err := claimSource(ctx, opt.JobID, string(ds.System))
		if err != nil {
			return nil, err
		}
		defer release()
	}
	links, err := loadLinks(ctx, ds.System, opt.JobID, opt.DryRun)
	if err != nil {
		return nil, err
	}
	w := &writer{
		ctx: context.WithoutCancel(ctx), stop: ctx, ds: ds, opt: opt, links: links, sys: string(ds.System),
		report: &Report{DryRun: opt.DryRun, System: string(ds.System), Version: ds.Version, Counts: map[string]*Counter{}, StartedAt: time.Now(), BalanceBooked: "0"},
		groups: map[int64]int64{}, admins: map[int64]int64{}, categories: map[int64]int64{}, firstCategories: map[int64]int64{}, endpoints: map[int64]int64{},
		products: map[int64]int64{}, tenants: map[int64]int64{}, users: map[int64]int64{}, hosts: map[int64]int64{},
		orders: map[int64]int64{}, depts: map[int64]int64{}, accounts: map[int64]int64{}, resourceType: map[string]int64{},
		fakeID: -1, balanceTotal: "0", tiers: map[int64]*tierInfo{},
		specPlans: map[int64]*specPlan{}, endpointTitles: map[int64]string{},
		goneCategories: map[linkKey]categoryStep{}, tenantByUser: map[int64]int64{},
	}
	for _, wmsg := range ds.Warnings {
		w.report.issue("warn", "dataset", 0, wmsg)
	}
	steps := []struct {
		name string
		fn   func() error
	}{
		{"groups", w.writeGroups},
		{"admins", w.writeAdmins},
		{"categories", w.writeCategories},
		{"endpoints", w.writeEndpoints},
		{"products", w.writeProducts},
		{"clients", w.writeClients},
		{"resellers", w.writeResellers},
		{"hosts", w.writeHosts},
		{"orders", w.writeOrders},
		{"tickets", w.writeTickets},
		{"history", w.writeHistory},
		{"articles", w.writeArticles},
		{"promos", w.writePromos},
	}
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			return w.report, err
		}
		if err := s.fn(); err != nil {
			w.report.FinishedAt = time.Now()
			return w.report, fmt.Errorf("%s: %w", s.name, err)
		}
	}
	w.report.FinishedAt = time.Now()
	w.report.BalanceBooked = w.balanceTotal
	return w.report, nil
}

// ---- 小工具 ----

// progress 每处理一条之前调一次：报进度；任务被取消了返回错误，停在两条之间。
func (w *writer) progress(stage string, done, total int) error {
	if err := w.stop.Err(); err != nil {
		return err
	}
	if w.opt.Progress != nil && (done == total || done%50 == 0) {
		w.opt.Progress(stage, done, total)
	}
	return nil
}

func (w *writer) nextFake() int64 {
	w.fakeID--
	return w.fakeID
}

// tx 创建 + 登记同一事务；dry-run 时不开事务只跑 fn(nil)。
func (w *writer) tx(fn func(tx pgx.Tx) error) error {
	if w.opt.DryRun {
		return fn(nil)
	}
	tx, err := globals.DB.Pool.Begin(w.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(w.ctx) //nolint:errcheck
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(w.ctx)
}

// queryRowID 执行 RETURNING id 的插入；dry-run 返回占位 id。
func (w *writer) insertID(tx pgx.Tx, sql string, args ...any) (int64, error) {
	if w.opt.DryRun || tx == nil {
		return w.nextFake(), nil
	}
	var id int64
	if err := tx.QueryRow(w.ctx, sql, args...).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func (w *writer) exec(tx pgx.Tx, sql string, args ...any) error {
	if w.opt.DryRun || tx == nil {
		return nil
	}
	_, err := tx.Exec(w.ctx, sql, args...)
	return err
}

func jsonArg(v any) string {
	if v == nil {
		return "{}"
	}
	b, err := sonic.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func jsonList(v any) string {
	if v == nil {
		return "[]"
	}
	b, err := sonic.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func tsArg(unix int64) any {
	if unix <= 0 {
		return nil
	}
	return time.Unix(unix, 0)
}

func tsOrNow(unix int64) time.Time {
	if unix <= 0 {
		return time.Now()
	}
	return time.Unix(unix, 0)
}

func trunc(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n])
	}
	return string(r)
}

func nz(s string) string { return strings.TrimSpace(s) }

func randomPassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "Mig!" + hex.EncodeToString(b)
}

func encryptSecret(s string) string {
	if s == "" || globals.RealKycCipher == nil {
		return ""
	}
	enc, err := globals.RealKycCipher.Encrypt([]byte(s))
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(enc)
}

func (w *writer) srcRef(table string, id int64) string {
	return fmt.Sprintf("%s:%s#%d", w.sys, table, id)
}

// ---- 客户分组 ----

func (w *writer) writeGroups() error {
	c := w.report.count("groups")
	for i, g := range w.ds.Groups {
		if id := w.links.get("client_group", g.SrcID); id != 0 {
			w.groups[g.SrcID] = id
			c.Matched++
			continue
		}
		name := trunc(g.Name, 60)
		if name == "" {
			name = "分组" + strconv.FormatInt(g.SrcID, 10)
		}
		// 同名分组直接复用
		var existing int64
		_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM customer_groups WHERE name = $1 LIMIT 1`, name).Scan(&existing)
		if existing > 0 {
			w.groups[g.SrcID] = existing
			c.Matched++
			_ = w.links.put(w.ctx, nil, "client_group", g.SrcID, "customer_groups", existing, LinkMatched)
			continue
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO customer_groups (name, color, remark, sort_order, status, created_at, updated_at)
				VALUES ($1, 'primary', $2, $3, 1, NOW(), NOW()) RETURNING id`, name, trunc(fmt.Sprintf("迁移自 %s；折扣 %d%%", w.opt.SourceLabel, g.Discount), 255), i)
			if err != nil {
				return err
			}
			w.groups[g.SrcID] = id
			return w.links.put(w.ctx, tx, "client_group", g.SrcID, "customer_groups", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "groups", g.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

// ---- 管理员 ----

func (w *writer) writeAdmins() error {
	c := w.report.count("admins")
	if !w.opt.ImportAdmins {
		c.Skipped = len(w.ds.Admins)
		return nil
	}
	for _, a := range w.ds.Admins {
		if id := w.links.get("admin", a.SrcID); id != 0 {
			w.admins[a.SrcID] = id
			c.Matched++
			continue
		}
		username := trunc(a.Username, 64)
		if username == "" {
			c.Skipped++
			continue
		}
		var existing int64
		_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM admins WHERE username = $1 AND deleted = false LIMIT 1`, username).Scan(&existing)
		if existing > 0 {
			w.admins[a.SrcID] = existing
			c.Matched++
			w.report.issue("warn", "admins", a.SrcID, "管理员 "+username+" 已存在，沿用现有账号")
			_ = w.links.put(w.ctx, nil, "admin", a.SrcID, "admins", existing, LinkMatched)
			continue
		}
		hash, err := password.HashPassword(randomPassword())
		if err != nil {
			return err
		}
		err = w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO admins (username, password, nickname, phone, email, status, remark, extra, created_at, updated_at)
				VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''), NULLIF($5,''), $6, $7, $8::jsonb, NOW(), NOW()) RETURNING id`,
				username, hash, trunc(a.Nickname, 64), trunc(a.Phone, 32), trunc(a.Email, 128), a.Status,
				"迁移自 "+w.opt.SourceLabel+"，密码已重置，请通过找回密码设置",
				jsonArg(map[string]any{"source": w.sys, "source_id": a.SrcID, "is_sales": a.IsSales}))
			if err != nil {
				return err
			}
			w.admins[a.SrcID] = id
			return w.links.put(w.ctx, tx, "admin", a.SrcID, "admins", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "admins", a.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

// ---- 商品分类 ----

// categoryLinkTable 分类的登记名。魔方3 的一级分组是独立的表，id 与商品分组各自编号，
// 必须分开登记，否则一级分组 3 和商品分组 3 会互相「命中」。
func categoryLinkTable(cat *migrate.Category) string {
	if cat.First {
		return "category_first"
	}
	return "category"
}

// categoryStep 一个待写入的分组，以及它最终挂到哪个分组下面（nil = 一级）。
type categoryStep struct {
	cat    *migrate.Category
	parent *migrate.Category
}

// planCategories 分类的写入顺序与上级归属（纯函数，便于测试）。
//
//   - 上级按来源结构解析：ParentIsFirst 的去一级分组表里找，否则在同表里找；找不到按一级。
//   - 本平台分类最多两级：同表结构里上级自己还有上级的，挂到最顶上那一级
//     （V10 本身只有两级，这是兜底，免得迁移绕过后台的层级校验）。
//   - 一级在前、二级在后，同级保持来源顺序。
//   - 魔方3 的一级分组只在有子分组本次要新建时才建：已经迁移过的子分组不会改挂上级
//     （已迁移的数据不动），这时再建一级分组只会多出一个空分组。已登记过的照常命中。
func planCategories(cats []*migrate.Category, linked func(*migrate.Category) bool) []categoryStep {
	firsts := map[int64]*migrate.Category{}
	groups := map[int64]*migrate.Category{}
	for _, c := range cats {
		if c.First {
			firsts[c.SrcID] = c
		} else {
			groups[c.SrcID] = c
		}
	}
	parentOf := func(c *migrate.Category) *migrate.Category {
		if c.First || c.ParentSrcID == 0 {
			return nil
		}
		if c.ParentIsFirst {
			return firsts[c.ParentSrcID]
		}
		// 同表：一路往上找到顶（防环），顶就是它的上级
		var top *migrate.Category
		seen := map[int64]bool{c.SrcID: true}
		for cur := groups[c.ParentSrcID]; cur != nil && !seen[cur.SrcID]; cur = groups[cur.ParentSrcID] {
			seen[cur.SrcID] = true
			top = cur
		}
		return top
	}

	var firstSteps, rootSteps, childSteps []categoryStep
	needFirst := map[int64]bool{}
	for _, c := range cats {
		if c.First {
			continue
		}
		p := parentOf(c)
		if p == nil {
			rootSteps = append(rootSteps, categoryStep{cat: c})
			continue
		}
		if p.First && !linked(c) {
			needFirst[p.SrcID] = true
		}
		childSteps = append(childSteps, categoryStep{cat: c, parent: p})
	}
	for _, c := range cats {
		if c.First && (needFirst[c.SrcID] || linked(c)) {
			firstSteps = append(firstSteps, categoryStep{cat: c})
		}
	}
	out := append(firstSteps, rootSteps...)
	return append(out, childSteps...)
}

// categoryID 已写入（或命中）的分组在本地的 id。
func (w *writer) categoryID(cat *migrate.Category) int64 {
	if cat.First {
		return w.firstCategories[cat.SrcID]
	}
	return w.categories[cat.SrcID]
}

func (w *writer) setCategoryID(cat *migrate.Category, id int64) {
	if cat.First {
		w.firstCategories[cat.SrcID] = id
	} else {
		w.categories[cat.SrcID] = id
	}
}

func (w *writer) writeCategories() error {
	c := w.report.count("categories")
	plan := planCategories(w.ds.Categories, func(cat *migrate.Category) bool {
		return w.links.has(categoryLinkTable(cat), cat.SrcID)
	})
	alive, err := w.aliveLinkedCategories()
	if err != nil {
		return err
	}
	for _, st := range plan {
		cat := st.cat
		linkTable := categoryLinkTable(cat)
		// 已迁移过的原样命中，不回头改上级/角标/描述（已迁移的数据不动）
		if id := w.links.get(linkTable, cat.SrcID); id != 0 {
			if !alive[id] {
				// 本地分类已经被删了：不能再拿它当目标——新商品挂上去，商品「上架」了却哪儿都看不到，
				// 后台分类列表里也找不到这个分类。也不马上重建：站长删掉的空分类不该每跑一次迁移就冒出来，
				// 有新商品要放进去时再建（reviveCategory）。
				w.goneCategories[linkKey{linkTable, cat.SrcID}] = st
				c.Skipped++
				continue
			}
			w.setCategoryID(cat, id)
			c.Matched++
			continue
		}
		if _, err := w.createCategory(st, false); err != nil {
			c.Failed++
			w.report.issue("error", "categories", cat.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

// aliveLinkedCategories 登记过的分类里，本地还在（没被删）的那些。
func (w *writer) aliveLinkedCategories() (map[int64]bool, error) {
	var ids []int64
	for k, v := range w.links.m {
		if (k.table == "category" || k.table == "category_first") && v.targetID > 0 {
			ids = append(ids, v.targetID)
		}
	}
	alive := map[int64]bool{}
	if len(ids) == 0 {
		return alive, nil
	}
	rows, err := globals.DB.Pool.Query(w.ctx, `SELECT id FROM product_categories WHERE id = ANY($1) AND deleted_at IS NULL`, ids)
	if err != nil {
		return nil, fmt.Errorf("核对已迁移的分类: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		alive[id] = true
	}
	return alive, rows.Err()
}

// createCategory 新建一个分组并登记。revive=true 是重建已被删掉的分类：编码另取一个
// （编码唯一键连软删的行也算），登记改指到新分类、记到本次任务名下。
func (w *writer) createCategory(st categoryStep, revive bool) (int64, error) {
	cat := st.cat
	linkTable := categoryLinkTable(cat)
	code := fmt.Sprintf("mig-%s-%d", w.sys, cat.SrcID)
	if cat.First {
		code = fmt.Sprintf("mig-%s-g1-%d", w.sys, cat.SrcID)
	}
	if revive {
		code = w.freeCategoryCode(code)
	}
	var parent any
	if st.parent != nil {
		pid := w.categoryID(st.parent)
		if pid == 0 {
			// 上级也是被删掉的：有子分组要新建，就把上级一起重建，层级不丢
			pid = w.reviveCategory(categoryLinkTable(st.parent), st.parent.SrcID)
		}
		if pid != 0 {
			parent = pid
		}
	}
	status := 1
	if cat.Hidden {
		status = 2 // product_categories.status: 1启用 2停用（0 不是合法值）
	}
	// 描述在购买页当副标题用，只放来源的标语；来源说明看编码（mig-…）和迁移报告
	var badge, desc any
	if b := trunc(cat.Badge, 64); b != "" {
		badge = b
	}
	if d := strings.TrimSpace(cat.Description); d != "" {
		desc = d
	}
	var id int64
	err := w.tx(func(tx pgx.Tx) error {
		var err error
		id, err = w.insertID(tx, `INSERT INTO product_categories (parent_id, name, code, badge, description, sort_order, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW()) RETURNING id`,
			parent, trunc(firstNonBlank(cat.Name, code), 120), code, badge, desc, cat.Order, status)
		if err != nil {
			return err
		}
		w.setCategoryID(cat, id)
		if revive {
			return w.links.relink(w.ctx, tx, linkTable, cat.SrcID, "product_categories", id)
		}
		return w.links.put(w.ctx, tx, linkTable, cat.SrcID, "product_categories", id, LinkCreated)
	})
	if err != nil {
		w.setCategoryID(cat, 0)
		return 0, err
	}
	return id, nil
}

// reviveCategory 重建一个登记过、但本地已被删掉的分类（本次有新东西要放进去时才调）。
// 不在 goneCategories 里（没登记过 / 本地还在 / 已经重建过）返回 0。只试一次：失败了调用方按原来的兜底走。
func (w *writer) reviveCategory(table string, srcID int64) int64 {
	key := linkKey{table, srcID}
	st, ok := w.goneCategories[key]
	if !ok {
		return 0
	}
	delete(w.goneCategories, key)
	c := w.report.count("categories")
	id, err := w.createCategory(st, true)
	if err != nil {
		c.Failed++
		w.report.issue("error", "categories", srcID, "重建已删除的分类失败: "+err.Error())
		return 0
	}
	c.Skipped--
	c.Created++
	w.report.issue("warn", "categories", srcID, fmt.Sprintf("「%s」在本系统的分类已被删除，这次有新商品要放进去，已按来源重新建了一个（编号 %d）",
		firstNonBlank(st.cat.Name, strconv.FormatInt(srcID, 10)), id))
	return id
}

// freeCategoryCode 分类编码有唯一键（软删的行也占着），重建时在原编码后面加 -r2、-r3… 取第一个没人用的。
func (w *writer) freeCategoryCode(base string) string {
	for i := 1; i <= 50; i++ {
		code := base
		if i > 1 {
			code = fmt.Sprintf("%s-r%d", base, i)
		}
		var n int
		if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT COUNT(*) FROM product_categories WHERE code = $1`, code).Scan(&n); err != nil || n == 0 {
			return code
		}
	}
	return fmt.Sprintf("%s-r%d", base, time.Now().UnixNano()%1e9)
}

// ---- 接入点：上游 → 进货插件接入点；自家魔方云服务器 → mofang 接入点 ----

func (w *writer) writeEndpoints() error {
	c := w.report.count("endpoints")
	create := func(srcTable string, srcID int64, plugin, title string, cfg map[string]string) {
		if id := w.links.get(srcTable, srcID); id != 0 {
			w.endpoints[endpointKey(srcTable, srcID)] = id
			w.endpointTitles[id] = title
			if !w.opt.DryRun {
				var t, tok string
				if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT title, COALESCE(config->>'access_token', '') FROM provisioner_endpoints WHERE id = $1`, id).Scan(&t, &tok); err == nil {
					if t != "" {
						w.endpointTitles[id] = t // 运营改过名就用改后的
					}
					// 早期版本把 3.x 的 accesshash（设置文本）当 access-token 写进了魔方云接入点：
					// 插件见到它就不走账号密码，填对密码也登录不上。不像令牌的一律清掉。
					if plugin == "mofang" && tok != "" && !migrate.LooksLikeToken(tok) {
						if _, err := globals.DB.Pool.Exec(w.ctx, `UPDATE provisioner_endpoints SET config = config - 'access_token', updated_at = NOW() WHERE id = $1`, id); err == nil {
							w.report.issue("warn", "endpoints", srcID, fmt.Sprintf("「%s」的 access-token 是早期迁移误填的设置文本，已清掉，改用账号密码登录", w.endpointTitles[id]))
						}
					}
				}
			}
			c.Matched++
			return
		}
		cfg["_migrated_from"] = w.srcRef(srcTable, srcID)
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled, created_at, updated_at)
				VALUES ($1, $2, $3::jsonb, true, NOW(), NOW()) RETURNING id`, plugin, trunc(title, 100), jsonArg(cfg))
			if err != nil {
				return err
			}
			w.endpoints[endpointKey(srcTable, srcID)] = id
			w.endpointTitles[id] = trunc(title, 100)
			return w.links.put(w.ctx, tx, srcTable, srcID, "provisioner_endpoints", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "endpoints", srcID, err.Error())
			return
		}
		c.Created++
		w.report.Endpoints = append(w.report.Endpoints, fmt.Sprintf("%s: %s", plugin, title))
	}
	// 凭据解不开（魔方财务 3.x 的加密方式拿不到）：留空并点名，绝不把密文当密码写进去——
	// 那样接入点看着「已配置」，实际每次调用都登录失败。
	unreadable := func(kind string, srcID int64, title string) {
		w.report.issue("warn", "endpoints", srcID, fmt.Sprintf("%s「%s」的密码在来源里是加密的，解不开，已留空：请到「插件管理 → 接入点」手动填写，否则续费、开关机都会失败", kind, title))
	}
	for _, u := range w.ds.Upstreams {
		title := "上游·" + firstNonBlank(u.Name, u.URL)
		if u.SecretUnreadable && (u.Kind == migrate.UpstreamMofangFinance || u.Kind == migrate.UpstreamZJMF) && w.links.get("upstream", u.SrcID) == 0 {
			unreadable("上游", u.SrcID, title)
		}
		switch u.Kind {
		case migrate.UpstreamMofangFinance:
			create("upstream", u.SrcID, "mofang_finance", title,
				map[string]string{"base_url": u.URL, "username": u.Username, "api_password": u.Secret})
		case migrate.UpstreamZJMF:
			create("upstream", u.SrcID, "zjmf", title,
				map[string]string{"base_url": u.URL, "username": u.Username, "api_token": u.Secret})
		default:
			c.Skipped++
			w.report.issue("warn", "endpoints", u.SrcID, "上游类型 "+u.Kind+" 暂无对应插件，未建接入点")
		}
	}
	for _, s := range w.ds.Servers {
		switch strings.ToLower(s.Module) {
		case "dcimcloud", "mf_cloud", "mofang":
			title := "魔方云·" + firstNonBlank(s.Name, s.URL)
			cfg := map[string]string{"base_url": s.URL, "username": s.Username, "password": s.Password}
			// 魔方云插件见到 access-token 就不再走账号密码登录：只有真像令牌的才填
			if migrate.LooksLikeToken(s.Hash) {
				cfg["access_token"] = strings.TrimSpace(s.Hash)
			}
			if s.PasswordUnreadable && cfg["access_token"] == "" && w.links.get("server", s.SrcID) == 0 {
				unreadable("魔方云", s.SrcID, title)
			}
			create("server", s.SrcID, "mofang", title, cfg)
		default:
			c.Skipped++
		}
	}
	return nil
}

func endpointKey(table string, id int64) int64 {
	if table == "server" {
		return -id // 与 upstream 的 id 空间分开
	}
	return id
}

// ---- 商品 ----

// resourceTypeNames 迁移建的资源类型显示名（编码仍是 mig_<插件>，老数据靠它复用）。
var resourceTypeNames = map[string]string{
	"manual":         "手动开通",
	"mofang":         "魔方云",
	"mofang_finance": "魔方财务上游（老财务）",
	"zjmf":           "魔方 V10 上游",
}

// ensureResourceType 商品的资源类型。魔方云按接入点各建一个（名称 = 接入点名，如「魔方云·国内主控」），
// 两套魔方云在商品列表里才分得清；其它渠道一个插件一个。
func (w *writer) ensureResourceType(provisioner string, endpointID int64) (int64, error) {
	code, name := "mig_"+provisioner, firstNonBlank(resourceTypeNames[provisioner], provisioner)
	desc := "数据迁移自动创建"
	if provisioner == "mofang" && endpointID > 0 {
		code = "mofang_ep" + strconv.FormatInt(endpointID, 10)
		name = firstNonBlank(w.endpointTitles[endpointID], name)
		desc = "魔方云接入点 #" + strconv.FormatInt(endpointID, 10) + "（数据迁移按接入点创建）"
	}
	if id, ok := w.resourceType[code]; ok {
		return id, nil
	}
	var id int64
	// 编码有唯一索引（含软删行）：先按编码找，软删了的也认回来，免得重跑撞唯一键
	err := globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM cloud_resource_types WHERE code = $1 ORDER BY (deleted_at IS NULL) DESC LIMIT 1`, code).Scan(&id)
	if err != nil || id == 0 {
		if w.opt.DryRun {
			id = w.nextFake()
		} else if err := globals.DB.Pool.QueryRow(w.ctx, `INSERT INTO cloud_resource_types (code, name, description, provisioner_type, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 1, NOW(), NOW()) RETURNING id`, code, trunc(name, 60), desc, provisioner).Scan(&id); err != nil {
			return 0, err
		}
	} else if !w.opt.DryRun {
		_, _ = globals.DB.Pool.Exec(w.ctx, `UPDATE cloud_resource_types SET deleted_at = NULL, updated_at = NOW() WHERE id = $1 AND deleted_at IS NOT NULL`, id)
	}
	w.resourceType[code] = id
	return id, nil
}

// productRoute 商品的开通渠道：上游接入点 / 魔方云接入点 / 手工。
func (w *writer) productRoute(p *migrate.Product) (provisioner string, endpointID int64) {
	if p.UpstreamSrcID > 0 {
		for _, u := range w.ds.Upstreams {
			if u.SrcID == p.UpstreamSrcID {
				if ep := w.endpoints[endpointKey("upstream", u.SrcID)]; ep != 0 {
					return u.Kind, ep
				}
			}
		}
		return "manual", 0
	}
	if p.ServerSrcID > 0 {
		if ep := w.endpoints[endpointKey("server", p.ServerSrcID)]; ep != 0 {
			return "mofang", ep
		}
	}
	return "manual", 0
}

func (w *writer) writeProducts() error {
	c := w.report.count("products")
	total := len(w.ds.Products)
	catName := map[int64]string{}
	for _, cat := range w.ds.Categories {
		if cat.First {
			continue // 一级分组与商品分组 id 各自编号；商品只挂商品分组
		}
		catName[cat.SrcID] = cat.Name
	}
	for i, p := range w.ds.Products {
		if err := w.progress("products", i+1, total); err != nil {
			return err
		}
		tier := w.isAgentTierProduct(p, catName[p.CategorySrcID])
		if tier {
			w.tiers[p.SrcID] = &tierInfo{product: p, rate: tierRateFromName(p.Name)}
		}
		if !w.opt.ImportProducts {
			c.Skipped++ // 等级识别照做（上面），商品本身不建
			continue
		}
		provisioner, endpointID := w.productRoute(p)
		if tier {
			provisioner, endpointID = "manual", 0
		}
		plan := buildSpecPlan(p, provisioner == "mofang")
		w.specPlans[p.SrcID] = plan
		if id := w.links.get("product", p.SrcID); id != 0 {
			w.products[p.SrcID] = id
			c.Matched++
			if w.opt.RebuildProductSpecs && !tier {
				w.rebuildProductSpecs(id, p, plan, endpointID)
				continue
			}
			// 重跑时补齐历史遗漏：早期版本没写规格模板，这里只在完全没有规格时补，不动其它字段
			if len(p.ConfigOptions) > 0 && !w.opt.DryRun {
				var n int
				if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT COUNT(*) FROM spec_templates WHERE product_id = $1 AND deleted_at IS NULL`, id).Scan(&n); err == nil && n == 0 {
					if err := w.tx(func(tx pgx.Tx) error {
						if err := w.retireSpecTemplates(tx, id); err != nil { // 软删残留的编码会撞唯一键
							return err
						}
						return w.writeSpecPlan(tx, id, plan, p.SrcID)
					}); err != nil {
						w.report.issue("warn", "products", p.SrcID, "补写规格失败: "+err.Error())
					}
				}
			}
			continue
		}
		for _, msg := range plan.Warnings {
			w.report.issue("warn", "products", p.SrcID, msg)
		}
		rtID, err := w.ensureResourceType(provisioner, endpointID)
		if err != nil {
			return err
		}
		catID := w.categories[p.CategorySrcID]
		if catID == 0 {
			// 来源分组登记过、本地分类却被删了：新商品要放进去，按来源重建（不挂到删掉的分类上）
			catID = w.reviveCategory("category", p.CategorySrcID)
		}
		if catID == 0 {
			catID, err = w.defaultCategory()
			if err != nil {
				return err
			}
		}
		cycles := []string{}
		seen := map[string]bool{}
		for _, pr := range p.Prices {
			if pr.Cycle != "" && !seen[pr.Cycle] {
				seen[pr.Cycle] = true
				cycles = append(cycles, pr.Cycle)
			}
		}
		if len(cycles) == 0 {
			cycles = []string{"monthly"}
		}
		provParams := map[string]any{}
		if endpointID != 0 {
			provParams["endpoint_id"] = strconv.FormatInt(endpointID, 10)
		}
		switch provisioner {
		case "mofang_finance":
			provParams["upstream_pid"] = strconv.FormatInt(p.UpstreamPID, 10)
			provParams["billingcycle"] = cycles[0]
		case "zjmf":
			provParams["upstream_product_id"] = strconv.FormatInt(p.UpstreamPID, 10)
		}
		for k, v := range plan.Params { // 魔方云的区域/节点/系统盘等
			if _, ok := provParams[k]; !ok {
				provParams[k] = v
			}
		}
		status := 1
		if p.Hidden || p.Retired || tier {
			// products.status: 1上架 2下架 3草稿；代理等级型商品不再售卖：等级由代理商体系管
			status = 2
		}
		extra := map[string]any{
			"source": w.sys, "source_id": p.SrcID, "source_type": p.Type, "module": p.Module, "pay_type": p.PayType,
			"hidden": p.Hidden, "retired": p.Retired, "stock_control": p.StockControl, "stock": p.Stock,
			"config_options": p.ConfigOptions, "custom_fields": p.CustomFields, "raw": p.Raw, "agent_tier": tier,
		}
		code := fmt.Sprintf("mig-%s-%d", w.sys, p.SrcID)
		err = w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO products (category_id, resource_type_id, name, code, description, detail, billing_types, billing_cycles,
				setup_fee, auto_provision, sort_order, status, extra, provision_params, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, '["prepaid"]'::jsonb, $7::jsonb, 0, $8, $9, $10, $11::jsonb, $12::jsonb, NOW(), NOW()) RETURNING id`,
				catID, rtID, trunc(firstNonBlank(p.Name, code), 120), code, p.Description, p.Description, jsonList(storeCycles(cycles)), provisioner != "manual", p.Order, status, jsonArg(extra), jsonArg(provParams))
			if err != nil {
				return err
			}
			w.products[p.SrcID] = id
			// 先写计价方案，规格计价项要挂在方案上。
			// 续费价留空（#116）：续费退回实例现价，也就是魔方里每台的 amount（含配置项加价、改价、优惠）。
			// 以前写成商品价，方案有续费价就盖过实例现价，迁来的机器续费多收 / 少收，余额够现价也可能续不上。
			for j, pr := range p.Prices {
				if pr.Cycle == "" {
					continue
				}
				if err := w.exec(tx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, renewal_price, currency, priority, status, extra, created_at, updated_at)
					VALUES ($1, $2, 'prepaid', $3, $4, NULL, $5, $6, 1, $7::jsonb, NOW(), NOW())`,
					id, cycleLabel(pr.Cycle), storeCycle(pr.Cycle), money.Normalize(pr.Price), w.opt.Currency, j, jsonArg(map[string]any{"setup_fee": pr.SetupFee, "source": w.sys})); err != nil {
					return err
				}
			}
			if err := w.writeSpecPlan(tx, id, plan, p.SrcID); err != nil {
				return err
			}
			return w.links.put(w.ctx, tx, "product", p.SrcID, "products", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "products", p.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

// rebuildProductSpecs 重建一个已导入商品的规格与迁移生成的规格计价（口径 RebuildProductSpecs）。
// 已删除的商品跳过；基础价、上下架、分类、资源类型不动；开通参数只补缺的键（含接入点：
// 2.3.4 之前后台编辑商品会把接入点抹掉，开通就走了插件全局配置）。
func (w *writer) rebuildProductSpecs(productID int64, p *migrate.Product, pl *specPlan, endpointID int64) {
	rc := w.report.count("spec_rebuild")
	if !w.opt.DryRun {
		var alive bool
		if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT deleted_at IS NULL FROM products WHERE id = $1`, productID).Scan(&alive); err != nil || !alive {
			rc.Skipped++
			return
		}
	}
	for _, msg := range pl.Warnings {
		w.report.issue("warn", "products", p.SrcID, msg)
	}
	err := w.tx(func(tx pgx.Tx) error {
		if err := w.retireSpecTemplates(tx, productID); err != nil {
			return err
		}
		if err := w.exec(tx, `DELETE FROM pricing_items WHERE metadata->>'source' = 'migration'
			AND plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, productID); err != nil {
			return err
		}
		params := map[string]any{}
		for k, v := range pl.Params {
			params[k] = v
		}
		if endpointID != 0 {
			params["endpoint_id"] = strconv.FormatInt(endpointID, 10)
		}
		if len(params) > 0 {
			// 运营已经填过的键（比如手选了区域/节点）优先：jsonb 右侧覆盖左侧；
			// 值是空串的键等于没填（后台下拉选「默认」存的就是空串），先去掉再合并
			if err := w.exec(tx, `UPDATE products SET provision_params = $2::jsonb || (COALESCE(provision_params, '{}'::jsonb) - COALESCE(
					(SELECT array_agg(key) FROM jsonb_each(COALESCE(provision_params, '{}'::jsonb)) WHERE value IN ('""'::jsonb, 'null'::jsonb)), '{}'::text[])),
				updated_at = NOW() WHERE id = $1`,
				productID, jsonArg(params)); err != nil {
				return err
			}
		}
		return w.writeSpecPlan(tx, productID, pl, p.SrcID)
	})
	if err != nil {
		rc.Failed++
		w.report.issue("error", "products", p.SrcID, "重建规格失败: "+err.Error())
		return
	}
	rc.Created++
}

// retranslateHostSpecs 重建规格时把已导入实例的规格快照按同一映射翻译（memory→memory_gb 等）。
// 读库里当前那份再翻，已翻过的键不在映射表里，重复执行不会再变。
func (w *writer) retranslateHostSpecs(instanceID int64, h *migrate.Host, pl *specPlan) {
	if pl == nil || (!pl.changesHostSpecs() && !pl.hasQuantity()) {
		return
	}
	var raw []byte
	if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT COALESCE(specs, '{}'::jsonb) FROM service_instances WHERE id = $1 AND deleted_at IS NULL`, instanceID).Scan(&raw); err != nil {
		return
	}
	cur := map[string]any{}
	if err := sonic.Unmarshal(raw, &cur); err != nil {
		return
	}
	changedHere, last := w.platformChanges(instanceID)
	next, notes := rebuildHostSpecs(cur, h.Specs, h.SpecOptionIDs, pl, changedHere, last)
	if len(notes) > 0 {
		head := "重建规格：按来源实例改了取值（后台手改过的也会被改回，请核对）："
		if changedHere {
			head = "重建规格：实例在本平台变配过，取值保留现状、没按来源改，请核对："
		}
		w.report.issue("warn", "hosts", h.SrcID, head+strings.Join(notes, "；"))
	}
	if reflect.DeepEqual(cur, next) {
		return
	}
	nb, _ := sonic.Marshal(next)
	if _, err := globals.DB.Pool.Exec(w.ctx, `UPDATE service_instances SET specs = $2::jsonb, updated_at = NOW() WHERE id = $1`, instanceID, string(nb)); err != nil {
		w.report.issue("warn", "hosts", h.SrcID, "翻译实例规格失败: "+err.Error())
	}
}

// platformChanges 实例在本平台有没有升降配过，以及每次变配后各键的最新取值（按时间叠起来）。
//
// 两个来源：付了款的变配单（order_items.specs_snapshot 是变配后的整份规格；迁移进来的魔方
// 订单登记在 migration_links 里，排除）和 pricing_snapshots（差价为 0 直接生效的升配、降配
// 不建订单，只记快照，specs 可能只有改了的那几个键）。查询出错按「变配过、取值未知」处理：
// 宁可不改，也别拿备份里的旧值盖掉本平台的升级。
func (w *writer) platformChanges(instanceID int64) (bool, map[string]any) {
	rows, err := globals.DB.Pool.Query(w.ctx, `
		SELECT specs FROM (
			SELECT oi.specs_snapshot AS specs, COALESCE(o.paid_at, o.created_at) AS at
			  FROM order_items oi JOIN orders o ON o.id = oi.order_id
			 WHERE oi.service_instance_id = $1 AND oi.type IN ('upgrade', 'downgrade') AND o.status = 1
			   AND NOT EXISTS (SELECT 1 FROM migration_links ml WHERE ml.target_table = 'orders' AND ml.target_id = o.id)
			UNION ALL
			SELECT COALESCE(ps.plan_snapshot->'specs', '{}'::jsonb), ps.created_at
			  FROM pricing_snapshots ps
			 WHERE ps.service_instance_id = $1 AND ps.plan_snapshot->>'change_type' IN ('upgrade', 'downgrade')
		) x ORDER BY at`, instanceID)
	if err != nil {
		hlog.CtxWarnf(w.ctx, "migration: 查实例 %d 的变配记录失败: %v", instanceID, err)
		return true, nil
	}
	defer rows.Close()
	changed := false
	last := map[string]any{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return true, nil
		}
		changed = true
		m := map[string]any{}
		if sonic.Unmarshal(raw, &m) == nil {
			for k, v := range m {
				last[k] = v
			}
		}
	}
	if rows.Err() != nil {
		return true, nil
	}
	return changed, last
}

// specCode 规格的机器码：来源没有 code，用「英文名或 opt<来源id>」保证唯一可读。
func specCode(name string, srcID int64) string {
	code := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		case r == ' ', r == '-', r == '_':
			return '_'
		}
		return -1
	}, name)
	code = strings.Trim(code, "_")
	if code == "" {
		return "opt" + strconv.FormatInt(srcID, 10)
	}
	return trunc(code, 40)
}

// placeholderProduct 历史订单里没有对应商品的明细（充值、实名、滞纳金…）挂在它下面。
func (w *writer) placeholderProduct() (int64, error) {
	if id, ok := w.resourceType["_placeholder_product"]; ok {
		return id, nil
	}
	code := "mig-" + w.sys + "-unknown"
	var id int64
	if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM products WHERE code = $1 AND deleted_at IS NULL LIMIT 1`, code).Scan(&id); err != nil || id == 0 {
		if w.opt.DryRun {
			id = w.nextFake()
		} else {
			catID, err := w.defaultCategory()
			if err != nil {
				return 0, err
			}
			rtID, err := w.ensureResourceType("manual", 0)
			if err != nil {
				return 0, err
			}
			if err := globals.DB.Pool.QueryRow(w.ctx, `INSERT INTO products (category_id, resource_type_id, name, code, description, billing_types, billing_cycles, setup_fee, auto_provision, sort_order, status, extra, provision_params, created_at, updated_at)
				VALUES ($1, $2, '历史订单项（无对应商品）', $3, $4, '["prepaid"]'::jsonb, '["onetime"]'::jsonb, 0, false, 9999, 2, $5::jsonb, '{}'::jsonb, NOW(), NOW()) RETURNING id`,
				catID, rtID, code, "迁移自 "+w.opt.SourceLabel+"：充值、实名、滞纳金等没有商品的历史订单项挂在这里，不可购买", jsonArg(map[string]any{"source": w.sys, "placeholder": true})).Scan(&id); err != nil {
				return 0, err
			}
		}
	}
	w.resourceType["_placeholder_product"] = id
	return id, nil
}

func (w *writer) defaultCategory() (int64, error) {
	if w.defaultCategoryID != 0 {
		return w.defaultCategoryID, nil
	}
	code := "mig-" + w.sys + "-default"
	var id int64
	// 被删过、重建过的兜底分类编码带 -rN 后缀（见 freeCategoryCode），也认
	if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM product_categories
		WHERE (code = $1 OR left(code, length($1) + 2) = $1 || '-r') AND deleted_at IS NULL ORDER BY id DESC LIMIT 1`, code).Scan(&id); err == nil && id > 0 {
		w.defaultCategoryID = id
		return id, nil
	}
	if w.opt.DryRun {
		w.defaultCategoryID = w.nextFake()
		return w.defaultCategoryID, nil
	}
	if err := globals.DB.Pool.QueryRow(w.ctx, `INSERT INTO product_categories (name, code, description, sort_order, status, created_at, updated_at)
		VALUES ($1, $2, $3, 999, 1, NOW(), NOW()) RETURNING id`, "迁移商品", w.freeCategoryCode(code), "迁移自 "+w.opt.SourceLabel+"，来源分类缺失的商品放这里").Scan(&id); err != nil {
		return 0, err
	}
	w.defaultCategoryID = id
	return id, nil
}

// storeCycle 迁移写进库的周期用本平台的规范写法（#116 R11）：魔方的半年付 semiannually 写成 semi_annually，
// 别名照 pricing_service.NormalizeCycle（即 pkg/billingcycle 的别名表）；表里没有的（daily / biennially / triennially /
// onetime …）原样。以前原样写，手动续费、续费预览不认 semiannually，半年付只续 1 个月。
// 写实例、计价方案、商品周期列表时用它；给老财务上游的开通参数（provision_params.billingcycle）是上游的写法，不用它。
func storeCycle(c string) string {
	if n := billingcycle.Normalize(c); n != "" {
		return n
	}
	return c
}

// storeCycles 商品的周期列表逐个换成 storeCycle，去重、保序。
func storeCycles(cycles []string) []string {
	out := make([]string, 0, len(cycles))
	seen := map[string]bool{}
	for _, c := range cycles {
		if c = storeCycle(c); !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

func cycleLabel(c string) string {
	switch c {
	case "monthly":
		return "月付"
	case "quarterly":
		return "季付"
	case "semiannually":
		return "半年付"
	case "annually":
		return "年付"
	case "biennially":
		return "两年付"
	case "triennially":
		return "三年付"
	case "hourly":
		return "小时"
	case "daily":
		return "天"
	case "onetime":
		return "一次性"
	case "free":
		return "免费"
	case "ontrial":
		return "试用"
	}
	return c
}

// ---- 客户：用户 + 租户 + 现金账户 + 期初余额 ----

func (w *writer) writeClients() error {
	c := w.report.count("clients")
	bc := w.report.count("balances")
	total := len(w.ds.Clients)
	if err := w.loadAccounts(); err != nil {
		return err
	}
	booked, err := w.loadBookedBalances()
	if err != nil {
		return err
	}
	for i, cl := range w.ds.Clients {
		if err := w.progress("clients", i+1, total); err != nil {
			return err
		}
		tenantID := w.links.get("client", cl.SrcID)
		if tenantID != 0 {
			w.tenants[cl.SrcID] = tenantID
			w.users[cl.SrcID] = w.userOfTenant(tenantID)
			c.Matched++
		} else {
			id, matched, err := w.importClient(cl)
			if err != nil {
				c.Failed++
				var refused *accountRefusal
				if errors.As(err, &refused) {
					w.report.issueCode("error", "clients", cl.SrcID, refused.code, refused.msg)
				} else {
					w.report.issue("error", "clients", cl.SrcID, err.Error())
				}
				continue
			}
			tenantID = id
			if matched {
				c.Matched++
			} else {
				c.Created++
			}
		}
		if b, ok := booked[cl.SrcID]; ok && w.opt.BookBalances {
			w.checkBalance(cl, b)
		}
		// 期初余额：每个来源客户只入一次账（登记 balance）
		if w.opt.BookBalances && !isZero(cl.Credit) && !w.links.has("client_balance", cl.SrcID) {
			accountID := w.cashAccount(tenantID)
			if accountID == 0 {
				bc.Failed++
				w.report.issue("error", "balances", cl.SrcID, "找不到现金账户，余额未入账")
				continue
			}
			// 入账和登记同一个事务：只入了账没登记的，重跑会再入一次
			err := w.tx(func(tx pgx.Tx) error {
				if tx != nil {
					remark := w.srcRef("client", cl.SrcID)
					if err := repo.AdminAdjustAssetAccountInTx(w.ctx, tx, &repo.AdjustAggregateReq{
						AccountId: accountID, Amount: money.Normalize(cl.Credit), OperatorID: w.opt.OperatorID,
						Reason: "迁移期初余额（" + w.opt.SourceLabel + "）", Remark: &remark,
					}); err != nil {
						return err
					}
				}
				return w.links.putOnce(w.ctx, tx, "client_balance", cl.SrcID, "asset_accounts", accountID, LinkBalance)
			})
			if errors.Is(err, errAlreadyLinked) {
				bc.Skipped++
				w.report.issue("warn", "balances", cl.SrcID, "期初余额刚由另一个迁移任务入过账，这次没有重复入，请核对这位客户的余额")
				continue
			}
			if err != nil {
				hlog.CtxErrorf(w.ctx, "migration: 客户 %d 期初余额入账: %v", cl.SrcID, err)
				bc.Failed++
				w.report.issue("error", "balances", cl.SrcID, "调账失败，余额 "+cl.Credit+" 未入账")
				continue
			}
			bc.Created++
			w.report.BalanceCount++
			w.balanceTotal = money.Add(w.balanceTotal, money.Normalize(cl.Credit))
		}
	}
	return nil
}

func isZero(s string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err != nil || f == 0
}

// importClient 没登记过的老客户：邮箱 / 手机对上已有账号就沿用（matched），否则新建。
func (w *writer) importClient(cl *migrate.Client) (tenantID int64, matched bool, err error) {
	a, by, err := w.findAccount(cl)
	if err != nil {
		return 0, false, err
	}
	if a == nil {
		tenantID, err = w.createClient(cl)
		return tenantID, false, err
	}
	if tenantID, err = w.adoptAccount(cl, a, by); err != nil {
		return 0, false, err
	}
	w.users[cl.SrcID], w.tenants[cl.SrcID] = a.uid, tenantID
	return tenantID, true, w.links.put(w.ctx, nil, "client", cl.SrcID, "tenants", tenantID, LinkMatched)
}

func (w *writer) userOfTenant(tenantID int64) int64 {
	var uid int64
	_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT user_id FROM tenants WHERE id = $1`, tenantID).Scan(&uid)
	return uid
}

func (w *writer) cashAccount(tenantID int64) int64 {
	if id, ok := w.accounts[tenantID]; ok {
		return id
	}
	var id int64
	_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM asset_accounts WHERE tenant_id = $1 AND type = 'cash' ORDER BY priority DESC, id LIMIT 1`, tenantID).Scan(&id)
	if id == 0 && !w.opt.DryRun && tenantID > 0 {
		_ = globals.DB.Pool.QueryRow(w.ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount, total_recharged, total_consumed, credit_limit, priority, status, created_at, updated_at)
			VALUES ($1, 'cash', $2, '现金账户', 0, 0, 0, 0, 0, 0, 1, NOW(), NOW()) RETURNING id`, tenantID, w.opt.Currency).Scan(&id)
	}
	if id == 0 && w.opt.DryRun {
		id = w.nextFake()
	}
	w.accounts[tenantID] = id
	return id
}

// createClient 用户 + 租户 + 现金账户（余额 0，之后走调账）。
func (w *writer) createClient(cl *migrate.Client) (int64, error) {
	username := w.freeUsername(cl)
	email := w.loginContact(cl, clientEmail(cl), w.known.email, "邮箱")
	phone := w.loginContact(cl, clientPhone(cl), w.known.phone, "手机号")
	hash, err := password.HashPassword(randomPassword())
	if err != nil {
		return 0, err
	}
	userExtra := map[string]any{"source": w.sys, "source_id": cl.SrcID}
	if w.opt.PasswordPolicy == "bridge" && cl.PasswordHash != "" && cl.PasswordScheme != migrate.PasswordUnknown {
		lp := map[string]any{"scheme": string(cl.PasswordScheme), "hash": cl.PasswordHash}
		if cl.PasswordScheme == migrate.PasswordBcrypt {
			hash = cl.PasswordHash // bcrypt 直接沿用
			lp = nil
		} else if w.opt.AuthCode != "" {
			if enc := encryptSecret(w.opt.AuthCode); enc != "" {
				lp["authcode_enc"] = enc
			} else {
				lp["authcode"] = w.opt.AuthCode
			}
		}
		if lp != nil {
			userExtra["legacy_password"] = lp
		}
	}
	// users.status: 1正常 2未激活 3禁用 4锁定 5待验证
	// tenants.status: 1正常 2冻结 3欠费 4注销
	// 两张表语义不同，源端「停用」要各自落到自己的合法值上，0 在两边都不是合法值
	userStatus, tenantStatus := 1, 1
	if cl.Status == 0 || cl.Status == 2 {
		userStatus, tenantStatus = 3, 2
	}
	tenantType := 1
	if nz(cl.Company) != "" {
		tenantType = 2
	}
	tenantExtra := map[string]any{
		"source": w.sys, "source_id": cl.SrcID, "country": cl.Country, "province": cl.Province, "city": cl.City, "address": cl.Address,
		"language": cl.Language, "api_open": cl.APIOpen, "auto_renew": cl.AutoRenew, "raw": cl.Raw,
	}
	var userID, tenantID int64
	err = w.tx(func(tx pgx.Tx) error {
		uid, err := w.insertID(tx, `INSERT INTO users (username, nickname, password, email, phone, status, permission, last_login_ip, last_login_at, remark, extra, created_at, updated_at)
			VALUES ($1, $2, $3, NULLIF($4,''), NULLIF($5,''), $6, 2, NULLIF($7,''), $8, $9, $10::jsonb, $11, NOW()) RETURNING id`,
			username, trunc(firstNonBlank(cl.Company, cl.Username), 64), hash, email, phone, userStatus,
			trunc(cl.LastLoginIP, 64), tsArg(cl.LastLoginAt), "迁移自 "+w.opt.SourceLabel, jsonArg(userExtra), tsOrNow(cl.CreatedAt))
		if err != nil {
			return err
		}
		tid, err := w.insertID(tx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, contact_email, contact_phone, credit_limit, balance_alert_threshold,
			remark, extra, company_name, currency, tax_id, sales_admin_id, group_id, source, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 0, NULLIF($5,''), NULLIF($6,''), $7, 0, $8, $9::jsonb, NULLIF($10,''), $11, NULLIF($12,''), $13, $14, $15, $16, NOW()) RETURNING id`,
			uid, trunc(firstNonBlank(cl.Company, cl.Username), 100), tenantType, tenantStatus, trunc(cl.Email, 128), trunc(cl.Phone, 32), money.Normalize(cl.CreditLimit),
			trunc(cl.Notes, 1000), jsonArg(tenantExtra), trunc(cl.Company, 100), w.opt.Currency, trunc(cl.TaxID, 64),
			w.admins[cl.SalesAdminSrcID], w.groups[cl.GroupSrcID], w.sys, tsOrNow(cl.CreatedAt))
		if err != nil {
			return err
		}
		aid, err := w.insertID(tx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount, total_recharged, total_consumed, credit_limit, priority, status, created_at, updated_at)
			VALUES ($1, 'cash', $2, '现金账户', 0, 0, 0, 0, 0, 0, 1, NOW(), NOW()) RETURNING id`, tid, w.opt.Currency)
		if err != nil {
			return err
		}
		w.users[cl.SrcID], w.tenants[cl.SrcID], w.accounts[tid] = uid, tid, aid
		userID, tenantID = uid, tid
		return w.links.put(w.ctx, tx, "client", cl.SrcID, "tenants", tid, LinkCreated)
	})
	if err != nil {
		delete(w.users, cl.SrcID)
		delete(w.tenants, cl.SrcID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" { // 账号索引是开跑时读的，之后刚注册的不在里面
			return 0, fmt.Errorf("客户 %s 没有导入：导入过程中有人用同样的用户名、邮箱或手机注册了账号，重跑一次就能对上（%s）", cl.Username, pg.ConstraintName)
		}
		return 0, err
	}
	w.known.add(&account{uid: userID, srcID: cl.SrcID}, username, email, phone)
	w.tenantByUser[userID] = tenantID
	return tenantID, nil
}

// ---- 代理等级：等级型商品 → reseller_levels，持有者 → resellers ----

func (w *writer) writeResellers() error {
	if !w.opt.MapAgentTiers || len(w.tiers) == 0 {
		return nil
	}
	lc := w.report.count("agent_tiers")
	rc := w.report.count("resellers")
	// 1. 等级
	for srcID, t := range w.tiers {
		if id := w.links.get("tier_level", srcID); id != 0 {
			t.levelID = id
			lc.Matched++
			continue
		}
		name := trunc(t.product.Name, 60)
		var existing int64
		_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM reseller_levels WHERE name = $1 LIMIT 1`, name).Scan(&existing)
		if existing > 0 {
			t.levelID = existing
			lc.Matched++
			_ = w.links.put(w.ctx, nil, "tier_level", srcID, "reseller_levels", existing, LinkMatched)
			continue
		}
		if t.rate == "1" {
			w.report.issue("warn", "agent_tiers", srcID, "商品「"+t.product.Name+"」名称里没有「N折」，等级折扣按 1（不打折）建，请到代理商等级里改")
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO reseller_levels (name, discount, remark, status, created_at, updated_at)
				VALUES ($1, $2::numeric, $3, 1, NOW(), NOW()) RETURNING id`, name, t.rate, trunc("迁移自 "+w.opt.SourceLabel+" 的商品 "+w.srcRef("product", srcID), 200))
			if err != nil {
				return err
			}
			t.levelID = id
			return w.links.put(w.ctx, tx, "tier_level", srcID, "reseller_levels", id, LinkCreated)
		})
		if err != nil {
			lc.Failed++
			w.report.issue("error", "agent_tiers", srcID, err.Error())
			continue
		}
		lc.Created++
	}
	// 2. 每个客户的等级：客户分组名 ⊂ 等级名 优先；否则取最近一台 Active 的等级型实例；再否则 Suspended/Pending 的
	groupName := map[int64]string{}
	for _, g := range w.ds.Groups {
		groupName[g.SrcID] = strings.TrimSpace(g.Name)
	}
	type pick struct {
		tier   *tierInfo
		status int16 // resellers.status：1 待审核 2 已通过 4 已停用
		at     int64
	}
	picks := map[int64]*pick{} // client src id → 选定等级
	better := func(cur *pick, cand *pick) bool {
		if cur == nil {
			return true
		}
		if cand.status != cur.status {
			return cand.status == 2 // 已通过的优先
		}
		return cand.at > cur.at
	}
	for _, h := range w.ds.Hosts {
		t := w.tiers[h.ProductSrcID]
		if t == nil {
			continue
		}
		var st int16
		switch h.Status {
		case migrate.HostActive:
			st = 2
		case migrate.HostPending, migrate.HostUnpaid:
			st = 1
		case migrate.HostSuspended:
			st = 4
		default:
			continue
		}
		cand := &pick{tier: t, status: st, at: firstPositive(h.ActiveAt, h.CreatedAt)}
		if better(picks[h.ClientSrcID], cand) {
			picks[h.ClientSrcID] = cand
		}
	}
	for _, cl := range w.ds.Clients {
		gn := groupName[cl.GroupSrcID]
		if gn == "" {
			continue
		}
		for _, t := range w.tiers {
			if strings.HasPrefix(strings.TrimSpace(t.product.Name), gn) {
				picks[cl.SrcID] = &pick{tier: t, status: 2, at: 1 << 62} // 分组是人工打的标签，优先级最高
				break
			}
		}
	}
	// 3. 写 resellers（一租户一条：已有的只更新等级，登记为 matched，撤回不删）
	for _, cl := range w.ds.Clients {
		pk := picks[cl.SrcID]
		if pk == nil || pk.tier.levelID == 0 {
			continue
		}
		tenantID := w.tenants[cl.SrcID]
		if tenantID == 0 {
			continue
		}
		if w.links.has("client_reseller", cl.SrcID) {
			rc.Matched++
			continue
		}
		var existing int64
		_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM resellers WHERE tenant_id = $1`, tenantID).Scan(&existing)
		if existing > 0 {
			if !w.opt.DryRun {
				_, _ = globals.DB.Pool.Exec(w.ctx, `UPDATE resellers SET level_id = $2, status = CASE WHEN status = 2 THEN 2 ELSE $3 END, updated_at = NOW() WHERE id = $1`, existing, pk.tier.levelID, pk.status)
			}
			rc.Matched++
			_ = w.links.put(w.ctx, nil, "client_reseller", cl.SrcID, "resellers", existing, LinkMatched)
			continue
		}
		no := "RS" + strings.ToUpper(strconv.FormatInt(time.Now().UnixNano(), 36))
		info := map[string]any{"company_name": cl.Company, "contact": cl.Username, "phone": cl.Phone, "description": "迁移自 " + w.opt.SourceLabel + "：" + pk.tier.product.Name}
		var approvedAt any
		if pk.status == 2 || pk.status == 4 {
			approvedAt = tsOrNow(pk.at)
			if pk.at >= 1<<62 {
				approvedAt = tsOrNow(cl.CreatedAt)
			}
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO resellers (reseller_no, tenant_id, level_id, status, company_info, approved_at, settle_mode, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5::jsonb, $6, 'prepaid', NOW(), NOW()) RETURNING id`, no, tenantID, pk.tier.levelID, pk.status, jsonArg(info), approvedAt)
			if err != nil {
				return err
			}
			return w.links.put(w.ctx, tx, "client_reseller", cl.SrcID, "resellers", id, LinkCreated)
		})
		if err != nil {
			rc.Failed++
			w.report.issue("error", "resellers", cl.SrcID, err.Error())
			continue
		}
		rc.Created++
	}
	return nil
}

// ---- 实例 ----

// markMigratedSuspension 迁移进来时就是暂停状态的实例，记一份给客户看的暂停原因（#100，extra.suspension，见 pkg/suspendreason），
// 客户看到「实例迁移过来时就是暂停状态，请联系客服」。老系统的暂停原因原文（extra.suspend_reason）可能是管理员写的内部说明，不拿来用。
func markMigratedSuspension(extra map[string]any, status int16) {
	if status == repo.ServiceInstanceStatusSuspended {
		extra[suspendreason.ExtraKey] = suspendreason.Value(suspendreason.CodeMigrated, "")
	}
}

func (w *writer) writeHosts() error {
	c := w.report.count("hosts")
	total := len(w.ds.Hosts)
	productByID := map[int64]*migrate.Product{}
	for _, p := range w.ds.Products {
		productByID[p.SrcID] = p
	}
	dues, err := w.loadImportedDues()
	if err != nil {
		return err
	}
	for i, h := range w.ds.Hosts {
		if err := w.progress("hosts", i+1, total); err != nil {
			return err
		}
		if id := w.links.get("host", h.SrcID); id != 0 {
			w.hosts[h.SrcID] = id
			c.Matched++
			if d, ok := dues[h.SrcID]; ok {
				w.checkDue(h, d)
			}
			if w.opt.RebuildProductSpecs && !w.opt.DryRun {
				w.retranslateHostSpecs(id, h, w.specPlans[h.ProductSrcID])
			}
			continue
		}
		gone := h.Status == migrate.HostDeleted || h.Status == migrate.HostCancelled || h.Status == migrate.HostFailed
		if gone && !w.opt.IncludeDeletedHosts {
			c.Skipped++
			continue
		}
		if w.tiers[h.ProductSrcID] != nil {
			c.Skipped++ // 代理等级型「实例」已映射成代理商等级，不当服务实例导
			continue
		}
		tenantID := w.tenants[h.ClientSrcID]
		if tenantID == 0 {
			c.Skipped++
			w.report.issue("warn", "hosts", h.SrcID, "找不到所属客户，实例未导入")
			continue
		}
		productID := w.products[h.ProductSrcID]
		if productID == 0 && !w.opt.ImportProducts {
			// 没导商品：实例挂到占位商品上，商品由管理员事后重建并改挂
			pid, err := w.placeholderProduct()
			if err != nil {
				return err
			}
			productID = pid
		}
		if productID == 0 {
			c.Skipped++
			w.report.issue("warn", "hosts", h.SrcID, "找不到所属商品，实例未导入")
			continue
		}
		p := productByID[h.ProductSrcID]
		provisioner, endpointID, externalID := w.hostRoute(h, p)
		var status int16
		var terminatedAt, suspendedAt any
		switch h.Status {
		case migrate.HostActive:
			status = repo.ServiceInstanceStatusActive
		case migrate.HostSuspended:
			status = repo.ServiceInstanceStatusSuspended
			suspendedAt = tsArg(h.SuspendedAt)
		case migrate.HostPending, migrate.HostUnpaid:
			status = repo.ServiceInstanceStatusPending
		default:
			status = repo.ServiceInstanceStatusTerminated
			terminatedAt = tsArg(firstPositive(h.TerminatedAt, h.DueAt, h.CreatedAt))
		}
		// 魔方里是 Active、迁移时已经过了到期时间的，照样落成运行中（#116）：交给到期处理——开了自动续费的续上，
		// 没开的置过期并停机，保留期从置过期那一刻算。以前直接落成已过期，到期处理不再看它，开着自动续费也永远不续；
		// 过期回收又按到期日算保留期，过期好几天的迁进来第一轮就被终止、上游被释放。
		specs := map[string]any{}
		for k, v := range h.Specs {
			specs[k] = v
		}
		for k, v := range h.CustomFields {
			specs[k] = v
		}
		specs = translateHostSpecs(specs, h.SpecOptionIDs, w.specPlans[h.ProductSrcID])
		if h.OS != "" {
			specs["os"] = h.OS
		}
		extra := map[string]any{
			"source": w.sys, "source_id": h.SrcID, "provisioner": provisioner, "endpoint_id": endpointID, "external_id": externalID,
			"module": moduleOf(p), "upstream_token": h.UpstreamToken, "source_status": h.Status, "first_payment": h.FirstPayment,
			"suspend_type": h.SuspendType, "suspend_reason": h.SuspendReason, "raw": h.Raw,
			"imported_due": max(h.DueAt, 0), // 重跑时比对用，见 checkDue
		}
		markMigratedSuspension(extra, status)
		billingCycle := storeCycle(firstNonBlank(h.BillingCycle, "monthly"))
		identifier := "INS" + strconv.FormatUint(snowflake.MustNextID(), 10)
		name := trunc(firstNonBlank(h.Name, nameOf(p), identifier), 200)
		provisionStatus := "none"
		if externalID != "" && provisioner != "manual" {
			provisionStatus = "active"
		}
		power := "unknown"
		if v, _ := h.Raw["power_status"].(string); v != "" {
			power = v
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type, billing_cycle, current_price, auto_renew,
				purchased_at, expires_at, next_billing_at, current_cycle_end, billing_status, suspended_at, terminated_at, termination_reason, admin_notes, extra, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5::jsonb, $6, 'prepaid', $7, $8, $9, $10, $11, $11, $11, 'normal', $12, $13, NULLIF($14,''), NULLIF($15,''), $16::jsonb, $17, NOW()) RETURNING id`,
				tenantID, productID, name, identifier, jsonArg(specs), status, billingCycle, money.Normalize(h.RenewAmount), h.AutoRenew,
				tsArg(firstPositive(h.ActiveAt, h.CreatedAt)), tsArg(h.DueAt), suspendedAt, terminatedAt, trunc(h.SuspendReason, 500),
				trunc(strings.TrimSpace(strings.Join(nonEmpty(h.Notes, h.ClientNotes), "\n")), 2000), jsonArg(extra), tsOrNow(h.CreatedAt))
			if err != nil {
				return err
			}
			w.hosts[h.SrcID] = id
			raw := map[string]any{"source": w.sys, "source_id": h.SrcID}
			for k, v := range h.Raw {
				if k != "password_enc_legacy" {
					raw[k] = v
				}
			}
			if err := w.exec(tx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, main_ip, extra_ips, hostname, username, password_enc, port, os_name, power_status, provision_status, raw, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, NOW(), NOW())
				ON CONFLICT (service_instance_id) DO NOTHING`,
				id, provisioner, endpointID, externalID, trunc(h.MainIP, 64), jsonList(nonNilStrings(h.ExtraIPs)), trunc(h.Name, 200), trunc(h.Username, 64),
				encryptSecret(h.Password), h.Port, trunc(h.OS, 100), power, provisionStatus, jsonArg(raw)); err != nil {
				return err
			}
			return w.links.put(w.ctx, tx, "host", h.SrcID, "service_instances", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "hosts", h.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

// hostRoute 实例的开通渠道与远端 id。
func (w *writer) hostRoute(h *migrate.Host, p *migrate.Product) (string, int64, string) {
	if h.UpstreamSrcID > 0 {
		for _, u := range w.ds.Upstreams {
			if u.SrcID == h.UpstreamSrcID {
				if ep := w.endpoints[endpointKey("upstream", u.SrcID)]; ep != 0 {
					ext := ""
					if h.UpstreamHostID > 0 {
						ext = strconv.FormatInt(h.UpstreamHostID, 10)
					}
					return u.Kind, ep, ext
				}
			}
		}
	}
	serverID := h.ServerSrcID
	if serverID == 0 && p != nil {
		serverID = p.ServerSrcID
	}
	if serverID > 0 {
		if ep := w.endpoints[endpointKey("server", serverID)]; ep != 0 {
			ext := ""
			if v, ok := h.Raw["cloud_instance_id"]; ok {
				ext = fmt.Sprint(v)
			}
			return "mofang", ep, ext
		}
	}
	return "manual", 0, ""
}

func moduleOf(p *migrate.Product) string {
	if p == nil {
		return ""
	}
	return p.Module
}

func nameOf(p *migrate.Product) string {
	if p == nil {
		return ""
	}
	return p.Name
}

// ---- 订单 ----

// orders.status（列注释：0待支付 1已支付 2已取消 3已退款 4已关闭）
const (
	orderPaid     int16 = 1
	orderRefunded int16 = 3
	orderClosed   int16 = 4
)

// IssueOrderNoPayTime 已支付订单没有付款时间（整批汇总成一条）
const IssueOrderNoPayTime = "order_no_pay_time"

// orderState 历史订单在本平台的状态和实付。没付的写成已关闭：写成待支付客户就能在这边付钱，
// 而老系统那边未必还认。已退款的保留实付，和本平台自己的退款单一致。
func orderState(o *migrate.Order) (status int16, paid string) {
	switch o.Status {
	case "Paid":
		return orderPaid, money.Normalize(o.Amount)
	case "Refunded":
		return orderRefunded, money.Normalize(o.Amount)
	}
	return orderClosed, "0"
}

func (w *writer) writeOrders() error {
	c := w.report.count("orders")
	if !w.opt.ImportOrders {
		c.Skipped = len(w.ds.Orders)
		return nil
	}
	total := len(w.ds.Orders)
	productName := map[int64]string{}
	for _, p := range w.ds.Products {
		productName[p.SrcID] = p.Name
	}
	hostProduct := map[int64]int64{}
	for _, h := range w.ds.Hosts {
		hostProduct[h.SrcID] = h.ProductSrcID
	}
	noPayTime := 0
	for i, o := range w.ds.Orders {
		if err := w.progress("orders", i+1, total); err != nil {
			return err
		}
		if id := w.links.get("order", o.SrcID); id != 0 {
			w.orders[o.SrcID] = id
			c.Matched++
			continue
		}
		tenantID := w.tenants[o.ClientSrcID]
		if tenantID == 0 {
			c.Skipped++
			continue
		}
		status, paid := orderState(o)
		extra := map[string]any{"source": w.sys, "source_id": o.SrcID, "imported": true, "promo_code": o.PromoCode, "raw": o.Raw}
		if status == orderPaid {
			// 老系统早就办完了。不带这个标记，开通对账会把最近两天付款的当成漏办的再办一遍（续费单会多延一期）
			extra["provisioned_at"] = time.Now().Format("2006-01-02 15:04:05.999999-07")
		}
		orderNo := trunc(firstNonBlank(o.No, strconv.FormatInt(o.SrcID, 10)), 40)
		orderNo = "M" + strings.ToUpper(strings.TrimPrefix(w.sys, "mofang")[:1]) + "-" + orderNo
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, discount_amount, payable_amount, paid_amount, payment_method, paid_at, remark, extra, currency, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, 0, $5, $6, NULLIF($7,''), $8, NULLIF($9,''), $10::jsonb, $11, $12, NOW()) RETURNING id`,
				tenantID, orderNo, firstNonBlank(o.Type, "new"), status, money.Normalize(o.Amount), paid, trunc(o.Gateway, 50), tsArg(o.PaidAt), trunc(o.Notes, 1000),
				jsonArg(extra), w.opt.Currency, tsOrNow(o.CreatedAt))
			if err != nil {
				return err
			}
			w.orders[o.SrcID] = id
			for _, it := range o.Items {
				pid := w.products[hostProduct[it.HostSrcID]]
				if pid == 0 {
					pid = w.products[it.ProductSrcID]
				}
				if pid == 0 {
					// 充值 / 实名 / 滞纳金这类没有商品的明细：挂到占位商品上（order_items.product_id 有外键）
					var err error
					if pid, err = w.placeholderProduct(); err != nil {
						return err
					}
				}
				var siID any
				if hid := w.hosts[it.HostSrcID]; hid > 0 {
					siID = hid
				}
				pname := firstNonBlank(it.Description, productName[hostProduct[it.HostSrcID]], "历史订单项")
				if err := w.exec(tx, `INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot, quantity, unit_price, amount, type, billing_type, created_at)
					VALUES ($1, $2, $3, $4, '{}'::jsonb, $5::jsonb, 1, $6, $6, $7, 'prepaid', $8)`,
					id, siID, pid, trunc(pname, 120), jsonArg(map[string]any{"source": w.sys, "source_item_id": it.SrcID}), money.Normalize(it.Amount), trunc(firstNonBlank(it.Type, "history"), 32), tsOrNow(o.CreatedAt)); err != nil {
					return err
				}
			}
			return w.links.put(w.ctx, tx, "order", o.SrcID, "orders", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "orders", o.SrcID, err.Error())
			continue
		}
		if status == orderPaid && o.PaidAt <= 0 {
			noPayTime++
		}
		c.Created++
	}
	if noPayTime > 0 {
		w.report.issueCode("warn", "orders", 0, IssueOrderNoPayTime, fmt.Sprintf("%d 张已支付订单在老系统里查不到付款时间，付款时间留空；收入报表按付款时间统计，不会算上它们", noPayTime))
	}
	return nil
}

// ---- 工单 ----

func (w *writer) writeTickets() error {
	c := w.report.count("tickets")
	if !w.opt.ImportTickets {
		c.Skipped = len(w.ds.Tickets)
		return nil
	}
	dc := w.report.count("ticket_categories")
	for i, d := range w.ds.TicketDepts {
		if id := w.links.get("ticket_dept", d.SrcID); id != 0 {
			w.depts[d.SrcID] = id
			dc.Matched++
			continue
		}
		name := trunc(firstNonBlank(d.Name, "部门"+strconv.FormatInt(d.SrcID, 10)), 60)
		var existing int64
		_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id FROM ticket_categories WHERE name = $1 LIMIT 1`, name).Scan(&existing)
		if existing > 0 {
			w.depts[d.SrcID] = existing
			dc.Matched++
			_ = w.links.put(w.ctx, nil, "ticket_dept", d.SrcID, "ticket_categories", existing, LinkMatched)
			continue
		}
		status := 1
		if d.Hidden {
			status = 2
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO ticket_categories (name, sort_order, status, created_at, updated_at) VALUES ($1, $2, $3, NOW(), NOW()) RETURNING id`, name, i, status)
			if err != nil {
				return err
			}
			w.depts[d.SrcID] = id
			return w.links.put(w.ctx, tx, "ticket_dept", d.SrcID, "ticket_categories", id, LinkCreated)
		})
		if err != nil {
			dc.Failed++
			w.report.issue("error", "ticket_categories", d.SrcID, err.Error())
			continue
		}
		dc.Created++
	}
	total := len(w.ds.Tickets)
	for i, t := range w.ds.Tickets {
		if err := w.progress("tickets", i+1, total); err != nil {
			return err
		}
		if w.links.has("ticket", t.SrcID) {
			c.Matched++
			continue
		}
		tenantID := w.tenants[t.ClientSrcID]
		if tenantID == 0 {
			c.Skipped++
			continue
		}
		userID := w.users[t.ClientSrcID]
		status := int16(1)
		var closedAt any
		switch t.Status {
		case "closed":
			status = 4
			closedAt = tsArg(firstPositive(t.LastReplyAt, t.CreatedAt))
		case "pending":
			status = 2
		}
		priority := int16(2)
		switch strings.ToLower(t.Priority) {
		case "high", "urgent", "3", "紧急", "高":
			priority = 3
		case "low", "1", "低":
			priority = 1
		}
		var relatedType string
		var relatedID int64
		if hid := w.hosts[t.HostSrcID]; hid > 0 {
			relatedType, relatedID = "service_instance", hid
		}
		no := trunc(firstNonBlank(t.No, "MIG"+strconv.FormatInt(t.SrcID, 10)), 32)
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO tickets (ticket_no, tenant_id, user_id, category_id, title, content, priority, status, assigned_admin_id, related_type, related_id, last_reply_at, closed_at, rating, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, NOW()) RETURNING id`,
				no, tenantID, userID, w.depts[t.DeptSrcID], trunc(firstNonBlank(t.Title, "(无标题)"), 200), t.Content, priority, status, w.admins[t.AdminSrcID],
				relatedType, relatedID, tsArg(t.LastReplyAt), closedAt, t.Rating, tsOrNow(t.CreatedAt))
			if err != nil {
				return err
			}
			for _, r := range t.Replies {
				replierType, replierID, name := int16(1), userID, ""
				if r.ByAdmin {
					replierType, replierID, name = 2, w.admins[r.AdminSrcID], r.AdminName
				}
				if err := w.exec(tx, `INSERT INTO ticket_replies (ticket_id, replier_type, replier_id, replier_name, content, attachments, created_at)
					VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)`, id, replierType, replierID, trunc(name, 64), r.Content, jsonList(nonNilStrings(r.Attachments)), tsOrNow(r.CreatedAt)); err != nil {
					return err
				}
			}
			return w.links.put(w.ctx, tx, "ticket", t.SrcID, "tickets", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "tickets", t.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

// ---- 只读历史：账单 / 余额流水 / 支付流水 ----

func (w *writer) writeHistory() error {
	c := w.report.count("history")
	if !w.opt.ImportHistory {
		c.Skipped = len(w.ds.Invoices) + len(w.ds.CreditLogs) + len(w.ds.Transactions)
		return nil
	}
	put := func(kind string, srcID, clientSrcID int64, occurred int64, amount, title, status string, payload any) {
		if w.links.has("history_"+kind, srcID) {
			c.Matched++
			return
		}
		tenantID := w.tenants[clientSrcID]
		if tenantID == 0 {
			c.Skipped++
			return
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO legacy_records (tenant_id, source_system, kind, source_id, occurred_at, amount, title, status, payload, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, NOW()) RETURNING id`,
				tenantID, w.sys, kind, srcID, tsOrNow(occurred), money.Normalize(amount), trunc(title, 200), trunc(status, 32), jsonArg(payload))
			if err != nil {
				return err
			}
			return w.links.put(w.ctx, tx, "history_"+kind, srcID, "legacy_records", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "history", srcID, kind+": "+err.Error())
			return
		}
		c.Created++
	}
	total := len(w.ds.Invoices) + len(w.ds.CreditLogs) + len(w.ds.Transactions)
	done := 0
	for _, inv := range w.ds.Invoices {
		done++
		if err := w.progress("history", done, total); err != nil {
			return err
		}
		put("invoice", inv.SrcID, inv.ClientSrcID, inv.CreatedAt, inv.Total, firstNonBlank("账单 "+inv.No, "账单"), inv.Status, inv)
	}
	for _, cl := range w.ds.CreditLogs {
		done++
		if err := w.progress("history", done, total); err != nil {
			return err
		}
		put("credit", cl.SrcID, cl.ClientSrcID, cl.CreatedAt, cl.Amount, firstNonBlank(cl.Description, cl.Type, "余额变动"), cl.Type, cl)
	}
	for _, t := range w.ds.Transactions {
		done++
		if err := w.progress("history", done, total); err != nil {
			return err
		}
		put("transaction", t.SrcID, t.ClientSrcID, t.CreatedAt, t.Amount, firstNonBlank(t.Gateway+" "+t.TransNo, "支付"), "", t)
	}
	return nil
}

// ---- 内容 / 优惠码 ----

func (w *writer) writeArticles() error {
	c := w.report.count("articles")
	if !w.opt.ImportArticles {
		c.Skipped = len(w.ds.Articles)
		return nil
	}
	for _, a := range w.ds.Articles {
		if w.links.has("article", a.SrcID) {
			c.Matched++
			continue
		}
		status := 1
		if a.Hidden {
			status = 2
		}
		err := w.tx(func(tx pgx.Tx) error {
			var id int64
			var err error
			if a.Kind == "announcement" {
				id, err = w.insertID(tx, `INSERT INTO announcements (title, version, content, category, status, published_at, created_at, updated_at)
					VALUES ($1, 'migrated', $2, $3, $4, $5, $5, NOW()) RETURNING id`, trunc(firstNonBlank(a.Title, "(无标题)"), 200), a.Content, w.sys, status, tsOrNow(a.CreatedAt))
			} else {
				id, err = w.insertID(tx, `INSERT INTO kb_articles (category, title, content, status, created_at, updated_at)
					VALUES ($1, $2, $3, $4, $5, NOW()) RETURNING id`, trunc(a.Kind, 50), trunc(firstNonBlank(a.Title, "(无标题)"), 200), a.Content, status, tsOrNow(a.CreatedAt))
			}
			if err != nil {
				return err
			}
			target := "kb_articles"
			if a.Kind == "announcement" {
				target = "announcements"
			}
			return w.links.put(w.ctx, tx, "article", a.SrcID, target, id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "articles", a.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

func (w *writer) writePromos() error {
	c := w.report.count("promos")
	if !w.opt.ImportPromos {
		c.Skipped = len(w.ds.PromoCodes)
		return nil
	}
	for _, p := range w.ds.PromoCodes {
		if w.links.has("promo", p.SrcID) {
			c.Matched++
			continue
		}
		typ := "discount_amount"
		if p.Type == "percent" {
			typ = "discount_rate"
		}
		if p.Type == "override" || p.Type == "free" {
			c.Skipped++
			w.report.issue("warn", "promos", p.SrcID, "优惠码 "+p.Code+" 类型 "+p.Type+" 没有对应体系，未导入")
			continue
		}
		var products []int64
		for _, pid := range p.Products {
			if id := w.products[pid]; id > 0 {
				products = append(products, id)
			}
		}
		status := 1
		if !p.Enabled {
			status = 2 // coupon_templates.status: 1启用 2停用 3已过期
		}
		err := w.tx(func(tx pgx.Tx) error {
			id, err := w.insertID(tx, `INSERT INTO coupon_templates (name, type, value, applicable_products, max_uses_total, max_uses_per_user, used_count, valid_from, valid_to, status, extra, created_at, updated_at)
				VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8, $9, $10, $11::jsonb, NOW(), NOW()) RETURNING id`,
				trunc(p.Code, 60), typ, money.Normalize(p.Value), jsonList(products), p.MaxUses, boolToInt(!p.Recurring), p.Used, tsArg(p.StartAt), tsArg(p.EndAt), status,
				jsonArg(map[string]any{"source": w.sys, "source_id": p.SrcID, "code": p.Code, "notes": p.Notes}))
			if err != nil {
				return err
			}
			return w.links.put(w.ctx, tx, "promo", p.SrcID, "coupon_templates", id, LinkCreated)
		})
		if err != nil {
			c.Failed++
			w.report.issue("error", "promos", p.SrcID, err.Error())
			continue
		}
		c.Created++
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func firstPositive(vals ...int64) int64 {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func nonEmpty(vals ...string) []string {
	var out []string
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// logf 统一日志前缀。
func logf(ctx context.Context, f string, a ...any) { hlog.CtxInfof(ctx, "migration: "+f, a...) }

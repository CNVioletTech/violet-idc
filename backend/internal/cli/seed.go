// 空系统初始化与开发种子数据（smart seed）。
//
//	smart seed          空系统：只建权限点与超管（随机密码），生产部署用这个
//	smart seed --demo   另带演示用户/租户/商品/优惠券，本地开发与前端联调用
//
// 幂等：按自然键（username/code/path）先查后插，重复执行不产生副本，
// **且绝不重置已存在账号的密码**。
//
// 权限点、超管角色、超管账号这三样的实现在 internal/bootstrap —— 首次启动
// 自动初始化走的是同一份代码，不能出现"命令行装出来的系统和自动装的不一样"。
package cli

import (
	"Printf/backend_template/internal/configrows"
	"context"
	"fmt"
	"log"
	"time"

	"Printf/backend_template/internal/bootstrap"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/password"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	adminUsername = bootstrap.AdminUsername
	// demoAdminPassword 仅用于带演示数据的开发模式（--demo）。
	// 空系统模式走随机密码，绝不用这个固定值。
	demoAdminPassword = "Admin@123456"
	demoUsername      = "demo"
	demoPassword      = "Demo@123456"

	// passwordUnchanged 标记「账号已存在、密码未改动」，与真实密码区分开。
	passwordUnchanged = "(未改动)"
)

// Seed 初始化数据库内容，返回进程退出码。
//
// demo=false 是空系统模式（生产部署）：只建权限点与超管，不造任何演示数据 ——
// 演示商品、演示租户、优惠券一旦进了生产库，清起来比建起来麻烦得多，
// 而且很容易漏掉一两条被客户看见。
//
// iKnow：非 local 环境要显式确认。这段逻辑随主程序进了生产机器，
// 也就是说任何一条手滑的命令都能改写 RBAC 菜单快照（现有角色的授权集合会被覆盖）。
// 加一道确认，让"误执行"和"真要执行"在命令行上区分得开。
func Seed(demo, iKnow bool) int {
	if err := globals.Init(); err != nil {
		fmt.Printf("初始化失败（需要可用的 APP_DATABASE_URL）: %v\n", err)
		return 1
	}
	defer globals.Close()

	if env := globals.Cfg.Project.Env; env != "local" && !iKnow {
		fmt.Printf("拒绝执行：当前 APP_PROJECT_ENV=%s（非 local）。\n"+
			"seed 会改写 RBAC 菜单与超管账号，确认无误请加 --i-know 重跑。\n", env)
		return 1
	}

	ctx := context.Background()
	db := globals.DB.Pool

	res, err := bootstrap.EnsureMinimal(ctx, db)
	if err != nil {
		fmt.Printf("初始化失败: %v\n", err)
		return 1
	}
	roleID := res.RoleID
	pw := res.Password
	if pw == "" {
		pw = passwordUnchanged
	}
	if demo && res.FreshInstall {
		// 开发模式用固定密码，方便联调；改回来要单独设，因为账号已经建好了。
		if err := resetAdminPassword(ctx, db, res.AdminID, demoAdminPassword); err != nil {
			fmt.Printf("设置演示密码失败: %v\n", err)
			return 1
		}
		pw = demoAdminPassword
	} else if err := res.MarkMustChangePassword(ctx, db); err != nil {
		log.Printf("警告: 打改密码标记失败（不影响使用）: %v", err)
	}
	log.Printf("权限点就绪: %d 个；角色 super_admin (id=%d)", res.MenuCount, roleID)

	if !demo {
		fmt.Println("========================================")
		fmt.Println("空系统初始化完成（--minimal）：")
		fmt.Printf("  管理端: %s / %s\n", adminUsername, pw)
		if pw == passwordUnchanged {
			fmt.Println("  说明:   该账号已存在，密码保持原样未改动")
		} else {
			fmt.Println("  注意:   这段密码只显示这一次，请立即保存并在首次登录后修改")
		}
		fmt.Println("  数据:   无商品、无租户、无订单 —— 全部在后台配置")
		// backend.env 模板里 APP_SECURITY_SUPER_ADMIN_ROLE_ID 是注释掉的，说明写着
		// "首次 seed 会打印出来"，但这条提示原先只在非 minimal 分支有，
		// 而 remote-deploy.sh 的 SEED=1 走的正是 --minimal —— 部署者永远看不到它。
		// 留空不影响使用（超管靠 role 的菜单快照拿到全部权限点），但对不上文档会让人以为漏配了。
		fmt.Printf("  可选:   配置文件设置 APP_SECURITY_SUPER_ADMIN_ROLE_ID=%d 可让该角色绕过细粒度权限校验（留空亦可正常使用）\n", roleID)
		fmt.Println("========================================")
		return 0
	}

	tenantID := seedDemoTenant(ctx, db)
	productID := seedCatalog(ctx, db)
	seedCoupons(ctx, db, tenantID)
	// 放在优惠券之后：官网活动页要引用上面建好的两张券
	siteProducts := seedSiteDemo(ctx, db)
	seedBillingConfigs(ctx, db)

	fmt.Println("========================================")
	fmt.Println("种子数据就绪：")
	fmt.Printf("  管理端: %s / %s (super_admin, role_id=%d)\n", adminUsername, pw, roleID)
	fmt.Printf("  提示:   .env 设置 APP_SECURITY_SUPER_ADMIN_ROLE_ID=%d 可让该角色绕过细粒度权限校验\n", roleID)
	fmt.Printf("  用户端: %s / %s (演示租户, 现金余额 1000, 赠送 50)\n", demoUsername, demoPassword)
	fmt.Printf("  商品:   云服务器 ECS-Demo (product_id=%d, 预付费月付 99 起, 含按量计价项与阶梯)\n", productID)
	fmt.Println("  优惠券: WELCOME10 (满100减10) / DISC90 (9折)")
	fmt.Printf("  官网:   已灌演示内容（%d 个商品、轮播、活动、解决方案、机房节点、新闻、帮助文档），打开 / 查看\n", siteProducts)
	fmt.Println("========================================")
	return 0
}

// resetAdminPassword 把刚建好的超管密码换成开发用的固定值（只在 --demo 首次建号时走）。
func resetAdminPassword(ctx context.Context, db *pgxpool.Pool, adminID int64, plain string) error {
	hashed, err := password.HashPassword(plain)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE admins SET password = $2, updated_at = NOW() WHERE id = $1`, adminID, hashed)
	return err
}

// upsertID 按查询取 ID，不存在则执行插入语句取 RETURNING id
func upsertID(ctx context.Context, db *pgxpool.Pool, selectSQL string, selectArgs []any, insertSQL string, insertArgs []any) int64 {
	var id int64
	if err := db.QueryRow(ctx, selectSQL, selectArgs...).Scan(&id); err == nil && id > 0 {
		return id
	}
	if err := db.QueryRow(ctx, insertSQL, insertArgs...).Scan(&id); err != nil {
		log.Fatalf("seed insert failed: %v\nSQL: %s", err, insertSQL)
	}
	return id
}

// seedDemoTenant 演示用户 + 租户 + 现金/赠送账户
func seedDemoTenant(ctx context.Context, db *pgxpool.Pool) int64 {
	hashed, err := password.HashPassword(demoPassword)
	if err != nil {
		log.Fatalf("hash demo password: %v", err)
	}
	userID := upsertID(ctx, db,
		`SELECT id FROM users WHERE username = $1`, []any{demoUsername},
		`INSERT INTO users (username, password, status, permission, nickname, sex)
		 VALUES ($1, $2, 1, 0, '演示用户', 0) RETURNING id`,
		[]any{demoUsername, hashed})
	// 同 seedAdmin：只保证账号可用，不重置已有密码。
	// 演示租户虽然是开发用的，但 seed 可能被误对着有真实数据的库跑。
	if _, err := db.Exec(ctx,
		`UPDATE users SET status = 1, updated_at = NOW() WHERE id = $1`, userID); err != nil {
		log.Fatalf("update demo user: %v", err)
	}
	tenantID := upsertID(ctx, db,
		`SELECT id FROM tenants WHERE user_id = $1`, []any{userID},
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, '演示租户', 1, 1, 0, 0, 10) RETURNING id`, []any{userID})
	// 现金 1000 (priority 1) / 赠送 50 (priority 0, 优先扣减)
	upsertID(ctx, db,
		`SELECT id FROM asset_accounts WHERE tenant_id = $1 AND type = 'cash'`, []any{tenantID},
		`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', '现金账户', 1000, 0, 1000, 0, 0, 1, 1) RETURNING id`, []any{tenantID})
	upsertID(ctx, db,
		`SELECT id FROM asset_accounts WHERE tenant_id = $1 AND type = 'gift'`, []any{tenantID},
		`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'gift', 'CNY', '赠送余额', 50, 0, 50, 0, 0, 0, 1) RETURNING id`, []any{tenantID})
	log.Printf("演示租户就绪: %s (tenant_id=%d)", demoUsername, tenantID)
	return tenantID
}

// seedCatalog 云服务器示例商品 + 计价方案（基础价/按量计价项/阶梯）
func seedCatalog(ctx context.Context, db *pgxpool.Pool) int64 {
	crtID := upsertID(ctx, db,
		`SELECT id FROM cloud_resource_types WHERE code = 'demo_vm'`, nil,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		 VALUES ('demo_vm', '虚拟机', 'manual', 0, 1) RETURNING id`, nil)
	catID := upsertID(ctx, db,
		`SELECT id FROM product_categories WHERE code = 'compute'`, nil,
		`INSERT INTO product_categories (parent_id, name, code, sort_order, status)
		 VALUES (NULL, '计算', 'compute', 0, 1) RETURNING id`, nil)
	productID := upsertID(ctx, db,
		`SELECT id FROM products WHERE code = 'ecs-demo'`, nil,
		`INSERT INTO products (category_id, resource_type_id, name, code, description, billing_types,
		   setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($1, $2, '云服务器 ECS-Demo', 'ecs-demo', '演示用云服务器，支持包周期与按量计费',
		   '["prepaid","postpaid"]'::jsonb, '0', 1, 99, true, 0, 1) RETURNING id`,
		[]any{catID, crtID})
	planID := upsertID(ctx, db,
		`SELECT id FROM pricing_plans WHERE product_id = $1 AND name = '标准计价'`, []any{productID},
		`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		 VALUES ($1, '标准计价', 'prepaid', 'monthly', 99, 'CNY', 10, 1) RETURNING id`, []any{productID})

	type itemSeed struct {
		code, value, priceType, unitPrice, unit, freeQuota string
	}
	items := []itemSeed{
		{"cpu", "CPU 核数", "per_unit", "30", "核", "0"},
		{"memory_gb", "内存(GB)", "per_unit", "10", "GB", "0"},
		{"cpu_hours", "CPU 小时(按量)", "per_unit", "0.5", "小时", "0"},
		{"bandwidth_gb", "带宽流量(GB)", "tiered", "0.8", "GB", "10"},
	}
	var bwItemID int64
	for _, it := range items {
		id := upsertID(ctx, db,
			`SELECT id FROM pricing_items WHERE plan_id = $1 AND spec_code = $2`, []any{planID, it.code},
			`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, free_quota, unit)
			 VALUES ($1, $2, $3, $4, $5::numeric, 0, 1, $6::numeric, $7) RETURNING id`,
			[]any{planID, it.code, it.value, it.priceType, it.unitPrice, it.freeQuota, it.unit})
		if it.code == "bandwidth_gb" {
			bwItemID = id
		}
	}
	// 带宽阶梯: 0-100GB 0.80 / 100-500GB 0.60 / 500GB+ 0.40
	tiers := [][3]string{{"0", "100", "0.80"}, {"100", "500", "0.60"}, {"500", "", "0.40"}}
	for _, t := range tiers {
		var end any
		if t[1] != "" {
			end = t[1]
		}
		upsertID(ctx, db,
			`SELECT id FROM pricing_tiers WHERE pricing_item_id = $1 AND tier_start = $2::numeric`, []any{bwItemID, t[0]},
			`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
			 VALUES ($1, $2::numeric, $3::numeric, $4::numeric, 0) RETURNING id`,
			[]any{bwItemID, t[0], end, t[2]})
	}
	// 规格模板：决定购买/升降配表单上可调的规格项，code 必须与 pricing_items.spec_code 对齐，
	// 否则计价引擎匹配不到该规格（按量项 cpu_hours/bandwidth_gb 由用量上报驱动，不作为可选规格）
	type specSeed struct {
		name, code, unit, def string
		min, max, step        string
		sort                  int
	}
	specs := []specSeed{
		{"CPU", "cpu", "核", "2", "1", "64", "1", 1},
		{"内存", "memory_gb", "GB", "4", "1", "256", "1", 2},
	}
	for _, sp := range specs {
		upsertID(ctx, db,
			`SELECT id FROM spec_templates WHERE product_id = $1 AND code = $2`, []any{productID, sp.code},
			`INSERT INTO spec_templates (product_id, name, code, input_type, unit, required,
			   min_value, max_value, step, default_value, sort_order, status)
			 VALUES ($1, $2, $3, 'input', $4, true, $5::numeric, $6::numeric, $7::numeric, $8, $9, 1) RETURNING id`,
			[]any{productID, sp.name, sp.code, sp.unit, sp.min, sp.max, sp.step, sp.def, sp.sort})
	}

	log.Printf("商品目录就绪: ecs-demo (product_id=%d, plan_id=%d)", productID, planID)
	return productID
}

// seedCoupons 优惠券模板 + 发给演示租户的券码
func seedCoupons(ctx context.Context, db *pgxpool.Pool, tenantID int64) {
	validTo := time.Now().AddDate(1, 0, 0)
	tplFull := upsertID(ctx, db,
		`SELECT id FROM coupon_templates WHERE name = '新客满减券'`, nil,
		`INSERT INTO coupon_templates (name, type, value, min_order_amount, max_uses_total, max_uses_per_user,
		   used_count, issued_count, stackable, valid_from, valid_to, status)
		 VALUES ('新客满减券', 'discount_amount', 10, 100, 1000, 1, 0, 0, false, NOW(), $1, 1) RETURNING id`,
		[]any{validTo})
	tplRate := upsertID(ctx, db,
		`SELECT id FROM coupon_templates WHERE name = '九折券'`, nil,
		`INSERT INTO coupon_templates (name, type, value, min_order_amount, max_uses_total, max_uses_per_user,
		   used_count, issued_count, stackable, valid_from, valid_to, status)
		 VALUES ('九折券', 'discount_rate', 10, 0, 1000, 1, 0, 0, false, NOW(), $1, 1) RETURNING id`,
		[]any{validTo})
	for code, tpl := range map[string]int64{"WELCOME10": tplFull, "DISC90": tplRate} {
		upsertID(ctx, db,
			`SELECT id FROM coupons WHERE code = $1`, []any{code},
			`INSERT INTO coupons (template_id, tenant_id, code, status, valid_from, valid_to)
			 VALUES ($1, $2, $3, 1, NOW(), $4) RETURNING id`,
			[]any{tpl, tenantID, code, validTo})
	}
	log.Printf("优惠券就绪: WELCOME10 / DISC90")
}

// seedBillingConfigs 催收/风控/日志保留等可调参数进「系统配置」页（清单在 internal/configrows）。
func seedBillingConfigs(ctx context.Context, db *pgxpool.Pool) {
	configrows.Ensure(ctx, db)
}

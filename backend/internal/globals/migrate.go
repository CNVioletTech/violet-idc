package globals

import (
	"context"
	"fmt"
	"log"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/jackc/pgx/v5/pgconn"
)

// DefaultMigrationEntities 返回模板默认迁移实体集合。
func DefaultMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.Admin{},
		&entity.Config{},
		&entity.LoginRecord{},
		&entity.Menu{},
		&entity.MenuForm{},
		&entity.Message{},
		&entity.NotificationConfig{},
		&entity.NotificationPushRecord{},
		&entity.NotificationTemplate{},
		&entity.OperationRecord{},
		&entity.Organization{},
		&entity.Real{},
		&entity.Role{},
		&entity.User{},
	}
}

// RunMigrations 执行数据库迁移
// 根据配置决定是否在服务器启动前执行迁移
func RunMigrations(cfg *config.Config) error {
	return RunMigrationsWithDB(cfg, DB)
}

// RunMigrationsWithDB 使用指定数据库连接执行迁移。
func RunMigrationsWithDB(cfg *config.Config, db *postgres.Postgres) error {
	return RunMigrationsWithEntities(cfg, db, nil)
}

// RunMigrationsWithEntities 使用指定实体集合执行迁移；entities 为空时使用默认集合。
func RunMigrationsWithEntities(cfg *config.Config, db *postgres.Postgres, entities []migrate.Entity) error {
	if !cfg.Database.AutoMigrate {
		log.Println("数据库自动迁移已禁用（APP_DATABASE_AUTO_MIGRATE=false）")
		return nil
	}
	if db == nil || db.Pool == nil {
		return fmt.Errorf("database is not initialized")
	}

	log.Println("开始执行数据库迁移...")

	if len(entities) == 0 {
		entities = DefaultMigrationEntities()
	}

	// 使用现有的数据库连接池执行迁移
	ctx := context.Background()
	if err := migrate.RunMigrationWithPool(ctx, db.Pool, migrate.RunMigrationOptions{
		Entities:       entities,
		EnsureDatabase: cfg.Database.EnsureDatabase,
		DryRun:         false,
	}); err != nil {
		return err
	}

	log.Println("数据库迁移完成！")

	if err := RunLegacyFixups(ctx, db.Pool); err != nil {
		return fmt.Errorf("历史遗留清理失败: %w", err)
	}
	return nil
}

// RunLegacyFixups 清理历史版本遗留、实体元数据已不再声明的库内对象。
// auto-migration 只做加法，不会删除存量库中已废弃的约束——全新建库不受影响，
// 但老库（如实体清理前建的）会一直带着废弃对象，统一在迁移后兜底清理。
//
// 每个 DO 块开头都有 `SET LOCAL statement_timeout = 0`，因为这些语句走的是
// 普通业务连接池（db.Pool），身上带着 30s 的 statement_timeout
// （见 pkg/postgres.New）。而这里跑的是全表 UPDATE（users.status 回填）和
// 逐表 DDL（触发器挂载）—— 存量库上分分钟超过 30s，被掐断后 RunLegacyFixups
// 返回错误，整个启动流程就此失败，而失败原因（"canceling statement due to
// statement timeout"）看起来像是数据库出了问题，而不是"这活儿本来就该跑久点"。
//
// SET LOCAL 而不是 SET：作用域是当前事务（DO 块自成一个事务），
// 块一结束就恢复。连接归还给池时不会带着"无超时"这个设置去服务在线请求
// —— 那会让 30s 兜底对某些连接静默失效。锁等待仍有 lock_timeout 兜着，
// 不会变成无限期堵在别人的长事务后面。
func RunLegacyFixups(ctx context.Context, pool interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}) error {
	fixups := []struct{ name, sql string }{
		{
			// data_templates 早期版本带 creator 外键，实体清理后 proto 已无该定义；
			// 实体不声明任何外键，故存量库上该表的全部 FK 均视为遗留，逐个删除
			name: "data_templates 遗留外键",
			sql: `DO $$
DECLARE c text;
BEGIN
  SET LOCAL statement_timeout = 0;
  -- 干活不限时，但等锁要有上限：statement_timeout 去掉之后，唯一还能让这里
  -- 无限期卡住的就是锁等待（另一实例正在跑 DDL）。30s 与原先 statement_timeout
  -- 的兜底时长一致，行为不变——超时报错、启动失败，下次启动重来（本块幂等）。
  SET LOCAL lock_timeout = '30s';
  IF to_regclass('public.data_templates') IS NULL THEN RETURN; END IF;
  FOR c IN SELECT conname FROM pg_constraint
           WHERE conrelid = 'public.data_templates'::regclass AND contype = 'f'
  LOOP
    EXECUTE format('ALTER TABLE data_templates DROP CONSTRAINT %I', c);
    RAISE NOTICE '已删除遗留外键: %', c;
  END LOOP;
END $$;`,
		},
		{
			// 自助注册/OAuth 建号长期漏设 status：生成的 Create 用固定列清单 INSERT，
			// status 一定被写进去，传的是 Go 零值 0，于是数据库的 DEFAULT 1 从来没生效过。
			// 根因已在建号路径修掉，这里回填存量。
			//
			// 只动 0（STATUS_UNSPECIFIED，本来就不是任何有意义的状态）。
			// 2/3/4 是管理员/风控有意置的未激活、禁用、锁定，碰一下就是把封禁的号放回来。
			// WHERE status = 0 天然幂等：回填完再跑一次匹配不到行。
			name: "users.status 遗留零值回填",
			sql: `DO $$
DECLARE n bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  IF to_regclass('public.users') IS NULL THEN RETURN; END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_schema = 'public' AND table_name = 'users' AND column_name = 'status')
  THEN RETURN; END IF;
  UPDATE users SET status = 1 WHERE status = 0;
  GET DIAGNOSTICS n = ROW_COUNT;
  IF n > 0 THEN RAISE NOTICE '已回填 users.status 零值行数: %', n; END IF;
END $$;`,
		},
		{
			// 迁移导入器（migration_service/writer.go）长期把「源端隐藏/停售/停用」
			// 写成 status = 0，但这四张表的 status 里 0 都不是合法值
			// （products: 1上架 2下架 3草稿；其余三张: 1启用 2停用）。
			// 后果是管理端「状态」列渲染成一个裸的 0，状态筛选也永远筛不到这些行。
			// 商品复制（clone_product.go）同样写过 0。根因都已修掉，这里回填存量。
			//
			// 一律回填成 2（下架/停用）而不是 1：这些行的本意就是「不可售/不启用」，
			// 而且全库对这四张表的判定都是 `status = 1`（没有 `status <> 2` 这类
			// 反向包含的写法），所以 0 → 2 对线上行为是无变化的，只是让状态值合法。
			//
			// WHERE status = 0 天然幂等；不碰 1/2/3，管理员有意置的状态不受影响。
			name: "商品体系 status 遗留零值回填",
			sql: `DO $$
DECLARE t text; n bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  FOREACH t IN ARRAY ARRAY['products', 'product_categories', 'spec_templates', 'coupon_templates']
  LOOP
    IF to_regclass('public.' || t) IS NULL THEN CONTINUE; END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema = 'public' AND table_name = t AND column_name = 'status')
    THEN CONTINUE; END IF;
    EXECUTE format('UPDATE %I SET status = 2 WHERE status = 0', t);
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n > 0 THEN RAISE NOTICE '已回填 %.status 零值行数: %', t, n; END IF;
  END LOOP;
END $$;`,
		},
		{
			// 2026-09-13 内测反馈：租户端退订后机器从租户端/后台/CRM 详情页全部消失。
			// 根因是用户端退订与退款终止两条路径除了 status=4 还顺手写了 deleted_at
			// （软删除），而所有列表/详情查询硬过滤 deleted_at IS NULL。管理端终止从来
			// 只置 status=4，那才是正确口径。代码已改，这里把存量"被误软删的已终止实例"
			// 恢复可见。
			//
			// 只动 status=4 且 terminated_at 非空的行：这正是那两条 UPDATE 的写入组合；
			// 走 repo.Delete()/postgres.SoftDelete 真删的记录 status 不会是 4、
			// terminated_at 也是空的，不受影响。WHERE deleted_at IS NOT NULL 天然幂等。
			name: "已终止实例误软删回填",
			sql: `DO $$
DECLARE n bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  IF to_regclass('public.service_instances') IS NULL THEN RETURN; END IF;
  UPDATE service_instances SET deleted_at = NULL
   WHERE status = 4 AND deleted_at IS NOT NULL AND terminated_at IS NOT NULL;
  GET DIAGNOSTICS n = ROW_COUNT;
  IF n > 0 THEN RAISE NOTICE '已恢复误软删的已终止实例行数: %', n; END IF;
END $$;`,
		},
		{
			// 跟随上游建的商品，描述是从上游原样抄的（只在建商品时抄一次，同步不再改）。
			// 魔方 V10 / 老财务存描述时 htmlspecialchars 过、还是整页 HTML，选购页上就显示成
			// 一串 <!DOCTYPE html> <html> … 源码（客户反馈）。插件侧已改成进库前
			// 规整（htmlsan.NormalizeUpstreamHTML），这里按同一规则还原存量：解一层实体
			// （PHP htmlspecialchars 只出这 5 种，&amp; 最后解）、去整页外壳、站内相对地址补成上游地址。
			//
			// 只动「没有真正的 <、却有 &lt;」的描述：运营手写的正常 HTML 一定带 <，碰不到；
			// 还原后带 <，再跑一遍不会命中（幂等）。
			name: "上游商品描述转义还原",
			sql: `DO $$
DECLARE n bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  -- plugins 表不走迁移，是插件管理器启动时才建的（plugin_store.go）：全新库第一次启动到这里
  -- 还没有它，直接引用会让启动失败。全新库也没有要还原的商品，缺任何一张表就跳过
  IF to_regclass('public.products') IS NULL OR to_regclass('public.cloud_resource_types') IS NULL
     OR to_regclass('public.provisioner_endpoints') IS NULL OR to_regclass('public.plugins') IS NULL THEN
    RETURN;
  END IF;
  WITH src AS (
    SELECT p.id,
           replace(replace(replace(replace(replace(replace(p.description,
             '&lt;', '<'), '&gt;', '>'), '&quot;', '"'), '&#039;', ''''), '&#39;', ''''), '&amp;', '&') AS d,
           rtrim(COALESCE(NULLIF(pe.config->>'base_url', ''), pl.config->>'base_url', ''), '/') AS base
      FROM products p
      LEFT JOIN cloud_resource_types rt ON rt.id = p.resource_type_id
      LEFT JOIN provisioner_endpoints pe ON pe.id::text = p.provision_params->>'endpoint_id' AND pe.plugin_name = rt.provisioner_type
      LEFT JOIN plugins pl ON pl.name = rt.provisioner_type AND rt.provisioner_type IN ('zjmf', 'mofang_finance')
     WHERE p.description NOT LIKE '%<%' AND p.description LIKE '%&lt;%'
  ), cleaned AS (
    SELECT id, base,
           btrim(regexp_replace(regexp_replace(d,
             '^\s*(<!doctype[^>]*>)?\s*(<html[^>]*>)?\s*(<head[^>]*>.*</head\s*>)?\s*(<body[^>]*>)?', '', 'i'),
             '(</body\s*>)?\s*(</html\s*>)?\s*$', '', 'i'), E' \t\r\n') AS d
      FROM src
  )
  UPDATE products p
     SET description = CASE WHEN c.base ~* '^https?://'
           THEN regexp_replace(c.d, '(\s(src|href)\s*=\s*["''])/([^/"''])', '\1' || c.base || '/\3', 'gi')
           ELSE c.d END
    FROM cleaned c WHERE p.id = c.id;
  GET DIAGNOSTICS n = ROW_COUNT;
  IF n > 0 THEN RAISE NOTICE '已还原被转义的上游商品描述: %', n; END IF;
END $$;`,
		},
		{
			// 2.6.2.1（#116）之前，从魔方财务 3.x / 业务系统 v10 迁移建的计价方案把续费价写成了商品价
			// （migration_service/writer.go）。方案有续费价就盖过实例现价，迁来的机器续费不按魔方里每台的原价
			// （shd_host.amount → current_price）收：改过价、有优惠的多收，带配置项加价的少收，余额够现价也可能续不上。
			// 根因已修（迁移不再写续费价），这里清掉存量：只动迁移建的方案（extra.source）里续费价等于商品价的，
			// 站长改过的（不等于商品价）不动。
			//
			// 只跑一次（在 migrations 表记一行 data_2621_migrated_renewal_price）：之后站长自己把续费价设成和商品价一样，
			// 每次启动都清掉就成了改他的配置。
			name: "迁移方案续费价回退实例现价",
			sql: `DO $$
DECLARE n bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  IF to_regclass('public.pricing_plans') IS NULL OR to_regclass('public.migrations') IS NULL THEN RETURN; END IF;
  IF EXISTS (SELECT 1 FROM public.migrations WHERE version = 'data_2621_migrated_renewal_price') THEN RETURN; END IF;
  UPDATE pricing_plans SET renewal_price = NULL, updated_at = NOW()
   WHERE extra->>'source' IN ('mofang3', 'zjmf10')
     AND renewal_price IS NOT NULL AND renewal_price = base_price;
  GET DIAGNOSTICS n = ROW_COUNT;
  INSERT INTO public.migrations (version, name, checksum)
  VALUES ('data_2621_migrated_renewal_price', '2.6.2.1 迁移方案续费价回退实例现价（清了 ' || n || ' 条）', '2621')
  ON CONFLICT (version) DO NOTHING;
  IF n > 0 THEN RAISE NOTICE '已清空迁移方案里等于商品价的续费价: %', n; END IF;
END $$;`,
		},
		{
			// 2.6.2.1（#116）之前，迁移时魔方里是 Active、但已经过了到期时间的实例被直接落成「已过期」（status=3），
			// 到期处理不再看它；过期回收又按到期日算保留期，过期好几天的迁进来第一轮就会被终止、上游被释放。
			// 新版迁移改成落运行中交给到期处理，保留期从「被标成已过期的那一刻」（extra.expired_since）算。
			// 已经迁完的站：给这批实例把标过期时间补成升级这一刻，重新有完整的保留期。不改状态、不扣钱、不去上游。
			//
			// 怎么认这一批（都要满足）：
			//   - migration_links 有这台的登记（来源 mofang3 / zjmf10 的 host）：登记是和实例同一个事务写的，created_at 就是迁移那一刻；
			//   - 到期日不晚于登记时间（迁移那一刻已过期）、来源状态是 Active：迁移写成 3 的只有这一种；
			//   - 现在仍是已过期（status=3）：老版本到期处理只看 1/2，过期回收会改成 4，所以还是 3 就是之后没被动过；
			//     迁移以后续过费的，到期日会晚于登记时间，不在其列；
			//   - 还没有 expired_since：新版到期处理置过期时会写，补过一次也有了，天然只补一次。
			name: "迁移时已过期实例补标过期时间",
			sql: `DO $$
DECLARE n bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  IF to_regclass('public.service_instances') IS NULL OR to_regclass('public.migration_links') IS NULL THEN RETURN; END IF;
  UPDATE service_instances si
     SET extra = jsonb_set(COALESCE(si.extra, '{}'::jsonb), '{expired_since}', to_jsonb(NOW())),
         updated_at = NOW()
    FROM migration_links ml
   WHERE ml.target_table = 'service_instances' AND ml.target_id = si.id
     AND ml.source_table = 'host' AND ml.source_system IN ('mofang3', 'zjmf10')
     AND si.deleted_at IS NULL AND si.status = 3
     AND si.extra->>'source_status' = 'Active'
     AND si.expires_at IS NOT NULL AND si.expires_at <= ml.created_at
     AND NOT (COALESCE(si.extra, '{}'::jsonb) ? 'expired_since');
  GET DIAGNOSTICS n = ROW_COUNT;
  IF n > 0 THEN RAISE NOTICE '已给迁移时就已过期的实例补标过期时间（重新计保留期）: %', n; END IF;
END $$;`,
		},
		{
			// 2.6.2.1（#116 R11）之前，迁移把魔方的周期原样写进库，半年付是 semiannually；本平台的规范写法是 semi_annually，
			// 2.6.2.1 之前手动续费、续费预览不认 semiannually，半年付只续 1 个月。新版迁移写入就存规范写法，已经迁完的站在这里改过来：
			// 实例、计价方案的 billing_cycle，商品的 billing_cycles（jsonb 数组，去重保序）。实例和方案一起改：续费价按「商品 + 周期」
			// 找方案（renewal_policy），两边写法要一样。商品开通参数里的 billingcycle 是给老财务上游的（它的写法就是 semiannually），不动。
			// semiannually 只有迁移会写；WHERE 只挑它，改完就没有了，天然幂等。
			name: "迁移来的半年付周期写法（semiannually → semi_annually）",
			sql: `DO $$
DECLARE a bigint; b bigint; c bigint;
BEGIN
  SET LOCAL statement_timeout = 0;
  SET LOCAL lock_timeout = '30s'; -- 理由同上：不限时长，但不无限等锁
  IF to_regclass('public.service_instances') IS NULL OR to_regclass('public.pricing_plans') IS NULL
     OR to_regclass('public.products') IS NULL THEN RETURN; END IF;
  UPDATE service_instances SET billing_cycle = 'semi_annually', updated_at = NOW() WHERE billing_cycle = 'semiannually';
  GET DIAGNOSTICS a = ROW_COUNT;
  UPDATE pricing_plans SET billing_cycle = 'semi_annually', updated_at = NOW() WHERE billing_cycle = 'semiannually';
  GET DIAGNOSTICS b = ROW_COUNT;
  UPDATE products p
     SET billing_cycles = (SELECT jsonb_agg(x.v ORDER BY x.o) FROM (
           SELECT DISTINCT ON (y.v) y.v, y.o FROM (
             SELECT CASE WHEN e = '"semiannually"'::jsonb THEN '"semi_annually"'::jsonb ELSE e END AS v, o
               FROM jsonb_array_elements(p.billing_cycles) WITH ORDINALITY AS t(e, o)) y
           ORDER BY y.v, y.o) x),
         updated_at = NOW()
   WHERE jsonb_typeof(p.billing_cycles) = 'array' AND p.billing_cycles @> '["semiannually"]'::jsonb;
  GET DIAGNOSTICS c = ROW_COUNT;
  IF a + b + c > 0 THEN RAISE NOTICE '迁移来的半年付周期写法改成 semi_annually：实例 %、计价方案 %、商品 %', a, b, c; END IF;
END $$;`,
		},
		{
			// updated_at 的数据库侧兜底。pkg/postgres.Update() 不维护 updated_at
			// （见该函数上方注释：曾经那行 Set 是空操作，改成生效会打挂 17 个调用点），
			// 各 repo 靠自觉写显式 Set("updated_at", pgq.Expr("NOW()"))。
			// 靠自觉的后果是任何绕过 repo 的路径都刷不新：裸 SQL、orm.Model[T].Updates()、
			// 手工 psql 订正、以及将来新写的代码。把不变量落到数据库，代码写不写都成立。
			//
			// 用 now()（= transaction_timestamp）而不是 clock_timestamp()，
			// 与代码侧 NOW() 取值一致：同一事务内两条路径写出来的时间戳完全相同。
			name: "updated_at 触发器函数",
			sql: `CREATE OR REPLACE FUNCTION public.touch_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $fn$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$fn$;`,
		},
		{
			// 扫 pg_catalog 决定挂哪些表，不读 FullMigrationEntities：
			// 本项目已经踩过两次"新实体忘了进迁移清单"，扫 catalog 天然免疫，
			// 而且微服务模式下各服务只迁移实体子集，扫出来的正好是该库真实存在的表。
			//
			// 覆写条件写在 WHEN 子句而不是函数体里，两个理由：
			//  1. 语义——只有调用方没动 updated_at 时才代劳。代码里已有的
			//     显式 Set("updated_at", NOW()) 不会被二次覆盖；数据订正时
			//     手工写进去的历史时间戳也不会被抹成 now()。
			//  2. 性能——WHEN 为假时 PostgreSQL 根本不进 plpgsql。本地 10 万行
			//     批量 UPDATE 实测（PG 16.14，9 次取中位数）：
			//       不带 updated_at（触发器开火）  3184ms → 4278ms  (+34%)
			//       带 updated_at=NOW()（WHEN 假） 3085ms → 3362ms  (+9%)
			//       同样带 NOW() 但把判断挪进函数体 3085ms → 4100ms  (+33%)
			//     本项目有 96 处显式 Set，走的正是第二行那条路径。
			//
			// 注意条件式的固有代价：它无法区分"没设"和"设成了和原值一样"。
			// 想显式保留原值（SET updated_at = updated_at）是做不到的——见下面
			// kb_articles 的排除理由。
			name: "updated_at 触发器挂载",
			sql: `DO $fixup$
DECLARE
  t record;
  n int := 0;
  blocked text := '';
BEGIN
  SET LOCAL statement_timeout = 0;
  -- CREATE TRIGGER 取 SHARE ROW EXCLUSIVE 锁：读不受影响，但和写互斥。
  -- 宁可这次装不上（下次启动重试，本块幂等），也不能排在长写事务后面，
  -- 把后续所有写请求堵在锁队列里。实测占锁场景下本块 5.1s 返回并跳过该表。
  SET LOCAL lock_timeout = '5s';
  FOR t IN
    SELECT c.oid, c.relname
      FROM pg_class c
      JOIN pg_namespace ns ON ns.oid = c.relnamespace
     WHERE ns.nspname = 'public'
       AND c.relkind IN ('r', 'p')
       AND NOT c.relispartition          -- 分区表挂父表即可，PG 会自动下发到分区
       -- 排除清单（有 updated_at 列但不该由触发器维护的表）：
       --   kb_articles: updated_at 作为"文章更新时间"直接回给终端用户
       --   （ticket_service.toKbInfo），而公开详情接口每次浏览都执行
       --   UPDATE kb_articles SET views = views + 1（public_kb.go）。
       --   挂上以后"更新时间"会退化成"最后一次被谁看过"。views 是访问计数，
       --   不是内容变更；而条件式触发器又没法让那条 SQL 显式保住原值。
       AND c.relname <> ALL (ARRAY['kb_articles'])
       AND EXISTS (SELECT 1 FROM pg_attribute a
                    WHERE a.attrelid = c.oid AND a.attname = 'updated_at'
                      AND a.attnum > 0 AND NOT a.attisdropped)
       -- 已挂过就不再执行 DDL：第二次跑整个块一条 DDL 都不发，也就不取任何锁
       AND NOT EXISTS (SELECT 1 FROM pg_trigger tg
                        WHERE tg.tgrelid = c.oid
                          AND tg.tgname = 'trg_touch_updated_at'
                          AND NOT tg.tgisinternal)
     ORDER BY c.relname
  LOOP
    BEGIN
      EXECUTE format('CREATE OR REPLACE TRIGGER trg_touch_updated_at BEFORE UPDATE ON public.%I FOR EACH ROW WHEN (NEW.updated_at IS NOT DISTINCT FROM OLD.updated_at) EXECUTE FUNCTION public.touch_updated_at()', t.relname);
      n := n + 1;
    EXCEPTION WHEN lock_not_available THEN
      blocked := blocked || ' ' || t.relname;
    END;
  END LOOP;
  IF n > 0 THEN RAISE NOTICE '已挂载 updated_at 触发器: % 张表', n; END IF;
  IF blocked <> '' THEN RAISE WARNING 'updated_at 触发器锁等待超时，下次启动重试:%', blocked; END IF;
END
$fixup$;`,
		},
		{
			// 2.6.3.0 拿掉了经典版控制台（/classic/，基于买来的 EleAdmin 模板）。原来「全站用哪套控制台」
			// 存在 config 表 console.ui（new / classic）；现在只剩一套，这一行没人读了，删掉免得
			// 后台「系统配置」里还挂着一个不起作用的开关。切到过经典版的站点升级后自动就是新控制台。
			//
			// 只删这一个键；没有这一行时匹配不到，天然幂等。
			name: "经典版控制台的全站设置（config.console.ui）",
			sql: `DO $$
DECLARE n bigint;
BEGIN
  SET LOCAL lock_timeout = '30s';
  IF to_regclass('public.config') IS NULL THEN RETURN; END IF;
  DELETE FROM config WHERE key = 'console.ui';
  GET DIAGNOSTICS n = ROW_COUNT;
  IF n > 0 THEN RAISE NOTICE '已删除经典版控制台的全站设置 console.ui'; END IF;
END $$;`,
		},
	}
	for _, f := range fixups {
		if _, err := pool.Exec(ctx, f.sql); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return nil
}

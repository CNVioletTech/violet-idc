-- 线路（后台改造第三步一期：线路 / 商品可售范围 / 下单记线路）回滚脚本
--
-- 什么时候用：换回不带线路的旧版本二进制之后，想把这一期留下的数据和权限点清干净。
-- 不跑也没关系：这一期只**新建**了三张表（routes / product_routes / service_instance_routes），
-- 没有给任何已有的表加列、改列、删列，也没有改任何已有的数据；旧版本二进制不认识这三张表，直接忽略它们。
--
-- 为什么没有给 service_instances / cart_items 加列：旧版本对这两张表有 `RETURNING *` + 严格按列名扫描
-- （postgres.RowToStructByName），表里多出一列，旧版本建实例、加购物车就会报错——那就回滚不了了。
-- 所以实例的线路记在新表 service_instance_routes，购物车 / 订单项的线路记在规格里的内部键 _route_id / _domain_id。
--
-- 注意：
--   1. **顺序：先停掉新版本的进程 → 跑这个脚本 → 再启动旧版本。**
--   2. 会清空全部线路、商品的可售范围、实例归属的线路——这些数据只有这一期的代码用。
--      换回旧版本后：勾过线路的商品回到老模式（不选线路就能买），线路的开关、可见范围、保留天数覆盖都不再生效，
--      按全站规则和商品原来的设置执行。
--   3. **只清数据，不删表**（三张空表留着，旧版本不认识它们、直接忽略；迁移记录也留着）。原因：
--      订单项快照（order_items.specs_snapshot）里的 _route_id 是历史记录、不动，而 routes.id 是自增列。
--      如果把 routes 表删掉，以后再升级回新版本时表会重建、编号重新从 1 开始，新建的线路就会拿到旧编号——
--      历史订单的线路名会错位到无关的新线路上；回滚前下单、回滚后才付款的订单开通时，实例还会被归到那条无关的新线路上，
--      开始受它的续费 / 升级开关和保留天数约束。只清数据时自增序列不动，以后新建的线路编号接着往后排，不会和旧编号撞。
--      **所以不要手工 DROP 这三张表，也不要 TRUNCATE … RESTART IDENTITY。** 如果已经删过表（比如跑过本脚本的旧版本）
--      又要升级回来：升级后、新建线路之前，先把自增序列推过历史上用过的最大编号（脚本末尾注释里有现成的语句）。
--   4. 再升级回新版本后：三张表是空的，线路要重新建、可售范围要重新勾；历史订单 / 实例上的线路名显示为空
--      （它们指向的线路已经不在了，不会指到别的线路上）。
--   5. 实例的 domain_id 是老列，「归线路」工具顺带补上的可用区不动（旧版本照样显示）。
--   6. 购物车车行规格里的 _route_id / _domain_id：旧版本结算时会剔除 _ 开头的键，留着也不影响；
--      下面第 2 段顺手去掉，免得旧版本的购物车列表里多出两个看不懂的键。
--      （车行里由线路注入的规格值，如魔方 V10 的 line_id，是商品自己的规格，留着：旧版本结算时照常带给上游。）
--
-- 用法：psql "$APP_DATABASE_URL" -v ON_ERROR_STOP=1 -f docs/route_rollback.sql

BEGIN;

-- 1. 清空三张新表的数据（不删表、不重置自增序列，原因见上面第 3 条）。表不存在就跳过。
DO $$
BEGIN
  IF to_regclass('public.service_instance_routes') IS NOT NULL THEN
    DELETE FROM public.service_instance_routes;
  END IF;
  IF to_regclass('public.product_routes') IS NOT NULL THEN
    DELETE FROM public.product_routes;
  END IF;
  IF to_regclass('public.routes') IS NOT NULL THEN
    DELETE FROM public.routes;
  END IF;
END $$;

-- 2. 购物车车行规格里这一期写的两个内部键
UPDATE public.cart_items
   SET specs = specs - '_route_id' - '_domain_id', updated_at = NOW()
 WHERE jsonb_typeof(specs) = 'object' AND (specs ? '_route_id' OR specs ? '_domain_id');

-- 3. 接口权限点（与 tools/seed/seedmenu/zz_route.go 一致），以及角色快照里对它们的引用
CREATE TEMP TABLE _route_auth (authority text PRIMARY KEY) ON COMMIT DROP;
INSERT INTO _route_auth VALUES
  ('admin:routes:get'), ('admin:routes:post'), ('admin:routes::get'), ('admin:routes::put'), ('admin:routes::delete'),
  ('admin:routes::switches:put'),
  ('admin:products::routes:get'), ('admin:products::routes:put'), ('admin:orders:route-options:get'),
  ('admin:products::routes:from-specs:preview:post'), ('admin:products::routes:from-specs:post'),
  ('admin:route-assignments:preview:post'), ('admin:route-assignments:post');

UPDATE public.roles r
   SET menu = COALESCE((SELECT jsonb_agg(e) FROM jsonb_array_elements(r.menu) e
                         WHERE COALESCE(e->>'authority', '') NOT IN (SELECT authority FROM _route_auth)), '[]'::jsonb),
       updated_at = NOW()
 WHERE jsonb_typeof(r.menu) = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e WHERE e->>'authority' IN (SELECT authority FROM _route_auth));
DELETE FROM public.menus WHERE menu_type = 1 AND authority IN (SELECT authority FROM _route_auth);

COMMIT;

-- ---------------------------------------------------------------------------------------------
-- 附：routes 表已经被删过（跑过本脚本删表的旧版本，或手工 DROP 过）又要升级回新版本时，
-- 在新版本迁移完、**新建任何线路之前**执行下面这句，把自增序列推过历史上用过的最大线路编号：
--
--   SELECT setval(pg_get_serial_sequence('public.routes', 'id'),
--                 GREATEST((SELECT COALESCE(MAX(id), 0) FROM public.routes),
--                          (SELECT COALESCE(MAX((specs_snapshot->>'_route_id')::bigint), 0) FROM public.order_items
--                            WHERE jsonb_typeof(specs_snapshot) = 'object' AND specs_snapshot->>'_route_id' ~ '^[0-9]+$')) + 1,
--                 false);
-- ---------------------------------------------------------------------------------------------

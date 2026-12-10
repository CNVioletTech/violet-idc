-- 交付模块（后台改造批次 B：接入点探测 / 地域与可用区 / 镜像 / 开通任务）回滚脚本
--
-- 什么时候用：换回不带交付模块的旧版本二进制之后，想把这一批留下的表和配置清干净。
-- 不跑也没关系：这批只**新增**了表和配置行，没有改、没有删任何已有的列和数据，
-- 旧版本二进制不认识这些表，会直接忽略它们。
--
-- 注意：
--   0. **顺序：先停掉新版本的进程 → 跑这个脚本 → 再启动旧版本。** 下面第一段（作废还没做完的暂停 /
--      解除暂停、被取代的旧变配）必须在旧版本启动之前做，理由见 docs/lifecycle_rollback.sql（同一段 SQL）。
--   1. 新版本启动时会按实体清单把表重新建回来，所以跑之前要先停掉新版本。
--   2. 会删掉可用区设置、镜像目录、接入点通讯状态、开通任务的备注与关闭记录——这些数据只有这一批的代码用。
--   3. resource_domains（地域与可用区本身）是老表，新版本在上面新建的地域 / 可用区行不会被删除；
--      provision_tasks 是老表，这一批没有改它。
--
-- 用法：psql "$APP_DATABASE_URL" -v ON_ERROR_STOP=1 -f docs/delivery_rollback.sql

BEGIN;

-- 0. 生命周期同步：旧版本执行器不核对本地状态，回滚前作废还没做完的暂停 / 解除暂停和被取代的旧变配
--    （与 docs/lifecycle_rollback.sql 相同；可以重复跑）
UPDATE public.provision_tasks
   SET status = 'cancelled', last_error = '回滚前作废：旧版本执行器不核对本地状态，暂停 / 解除暂停可能乱序',
       finished_at = NOW(), locked_by = '', updated_at = NOW()
 WHERE verb IN ('suspend', 'unsuspend')
   AND status IN ('queued', 'running', 'failed');
UPDATE public.provision_tasks t
   SET status = 'cancelled', last_error = '回滚前作废：已有更新的变配任务，旧版本执行器可能乱序',
       finished_at = NOW(), locked_by = '', updated_at = NOW()
 WHERE t.verb = 'changeplan'
   AND t.status IN ('queued', 'running', 'failed')
   AND EXISTS (SELECT 1 FROM public.provision_tasks n
                WHERE n.service_instance_id = t.service_instance_id AND n.verb = 'changeplan'
                  AND n.id > t.id AND n.status <> 'cancelled');

DROP TABLE IF EXISTS public.provisioner_endpoint_health;
DROP TABLE IF EXISTS public.zone_settings;
DROP TABLE IF EXISTS public.os_image_zones;
DROP TABLE IF EXISTS public.os_images;
DROP TABLE IF EXISTS public.os_image_categories;
DROP TABLE IF EXISTS public.provision_task_reviews;

-- 自动迁移的执行记录（表删了，记录留着会误导排查）
DELETE FROM public.migrations
 WHERE version ~ '_(provisioner_endpoint_health|zone_settings|os_image_zones|os_images|os_image_categories|provision_task_reviews)$';

-- 出厂配置行
DELETE FROM public.site_configs
 WHERE config_key IN ('compliance.realname_required', 'compliance.icp_required', 'compliance.ip_whitelist');
DELETE FROM public.config WHERE key = 'delivery.endpoint_probe_minutes';
DELETE FROM public.config WHERE key = 'delivery.endpoint_probe_login';

-- 接口权限点（与 tools/seed/seedmenu/zz_delivery.go 一致），以及角色快照里对它们的引用
CREATE TEMP TABLE _dlv_auth (authority text PRIMARY KEY) ON COMMIT DROP;
INSERT INTO _dlv_auth VALUES
  ('admin:provisioner-endpoints:test:post'), ('admin:provisioner-endpoints:test-all:post'),
  ('admin:provisioner-endpoints::test:post'), ('admin:provisioner-endpoints::impact:get'),
  ('admin:provisioner-endpoints::upstream-locations:get'),
  ('admin:regions:get'), ('admin:regions:post'), ('admin:regions::put'), ('admin:regions::delete'),
  ('admin:zones:get'), ('admin:zones:post'), ('admin:zones::get'), ('admin:zones::put'), ('admin:zones::delete'),
  ('admin:os-images:get'), ('admin:os-images:upstream:get'), ('admin:os-images:import:post'),
  ('admin:os-images::put'), ('admin:os-images::visibility:put'),
  ('admin:os-image-categories:get'), ('admin:os-image-categories:post'),
  ('admin:os-image-categories::put'), ('admin:os-image-categories::visibility:put'),
  ('admin:provision-tasks:get'), ('admin:provision-tasks::get'), ('admin:provision-tasks::retry:post'),
  ('admin:provision-tasks::note:put'), ('admin:provision-tasks::close:post');

UPDATE public.roles r
   SET menu = COALESCE((SELECT jsonb_agg(e) FROM jsonb_array_elements(r.menu) e
                         WHERE COALESCE(e->>'authority', '') NOT IN (SELECT authority FROM _dlv_auth)), '[]'::jsonb),
       updated_at = NOW()
 WHERE jsonb_typeof(r.menu) = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e WHERE e->>'authority' IN (SELECT authority FROM _dlv_auth));
DELETE FROM public.menus WHERE menu_type = 1 AND authority IN (SELECT authority FROM _dlv_auth);

COMMIT;

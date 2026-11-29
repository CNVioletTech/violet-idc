-- 官网内容 / 模板管理 / 开发文档 的后台菜单
--
-- 菜单由后端下发（登录后 fetchUserInfo 返回），前端按 component 字段动态加载
-- /src/views/<component>/index.vue。没有菜单记录页面就进不去。
--
-- 幂等：按 path 判重，可重复执行。
-- 用法：psql "$DSN" -f docs/seed_site_menus.sql

BEGIN;

-- 一级菜单：站点管理
INSERT INTO menus (parent_id, title, path, component, menu_type, sort_number, icon, hide, created_at, updated_at)
SELECT 0, '站点管理', '/site', '', 0, 90, 'HomeFilled', false, NOW(), NOW()
WHERE NOT EXISTS (SELECT 1 FROM menus WHERE path = '/site' AND parent_id = 0);

-- 二级：官网内容
INSERT INTO menus (parent_id, title, path, component, menu_type, sort_number, hide, created_at, updated_at)
SELECT (SELECT id FROM menus WHERE path = '/site' AND parent_id = 0 ORDER BY id LIMIT 1),
       '官网内容', '/site/content', '/site/content', 0, 0, false, NOW(), NOW()
WHERE NOT EXISTS (SELECT 1 FROM menus WHERE path = '/site/content');

-- 二级：模板管理
INSERT INTO menus (parent_id, title, path, component, menu_type, sort_number, hide, created_at, updated_at)
SELECT (SELECT id FROM menus WHERE path = '/site' AND parent_id = 0 ORDER BY id LIMIT 1),
       '模板管理', '/site/template', '/site/template', 0, 1, false, NOW(), NOW()
WHERE NOT EXISTS (SELECT 1 FROM menus WHERE path = '/site/template');

-- 二级：开发文档
INSERT INTO menus (parent_id, title, path, component, menu_type, sort_number, hide, created_at, updated_at)
SELECT (SELECT id FROM menus WHERE path = '/site' AND parent_id = 0 ORDER BY id LIMIT 1),
       '开发文档', '/site/docs', '/site/docs', 0, 2, false, NOW(), NOW()
WHERE NOT EXISTS (SELECT 1 FROM menus WHERE path = '/site/docs');

COMMIT;

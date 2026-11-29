-- menus 表垃圾数据清理（2026-08）：
--   1. zmdmap 演示菜单树（7 份重复导入的 demo 残留）
--   2. 重复的权限点行（同 authority 多行，保留最小 id）
--   3. 名字为空且无管理员绑定的空壳角色
-- 全部软删（deleted=true），可回滚；清理后跑一次 tools/seed 重建 super_admin 菜单快照。
BEGIN;

-- 1. zmdmap 演示树
UPDATE menus SET deleted = true, updated_at = NOW()
WHERE deleted = false AND (path LIKE '/zmdmap%' OR component LIKE '%zmdmap%');

-- 2. 重复权限点（同 authority 保留最小 id）
UPDATE menus SET deleted = true, updated_at = NOW()
WHERE id IN (
  SELECT id FROM (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY authority ORDER BY id) rn
    FROM menus WHERE deleted = false AND COALESCE(authority, '') <> ''
  ) t WHERE rn > 1
);

-- 3. 空壳角色（名字空 + 无管理员绑定）
UPDATE roles SET deleted = true, updated_at = NOW()
WHERE deleted = false AND COALESCE(name, '') = ''
  AND id NOT IN (SELECT DISTINCT role_id FROM admins WHERE role_id IS NOT NULL);

SELECT '菜单存活行' AS what, COUNT(*) FROM menus WHERE deleted = false
UNION ALL SELECT '存活权限点', COUNT(*) FROM menus WHERE deleted = false AND COALESCE(authority,'') <> ''
UNION ALL SELECT '存活角色', COUNT(*) FROM roles WHERE deleted = false;
COMMIT;

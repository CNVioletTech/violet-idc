#!/bin/bash

set -euo pipefail

# 护栏：这个脚本会 DELETE + 覆盖固定 ID 的行，只允许在本地开发库上跑。
# 生产库的 APP_PROJECT_ENV 不是 local，跑到就直接拒绝。
# 本地使用：APP_PROJECT_ENV=local bash storage/scripts/seed_test_data.sh
[ "${APP_PROJECT_ENV:-}" = "local" ] || { echo "refuse: APP_PROJECT_ENV != local"; exit 1; }

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/../.."

DB_URL="${APP_DATABASE_URL:-}"
if [ -z "$DB_URL" ] && [ -f .env ]; then
  DB_URL="$(grep -E '^APP_DATABASE_URL=' .env | tail -n1 | cut -d= -f2-)"
fi

if [ -z "$DB_URL" ]; then
  echo "APP_DATABASE_URL is not set and .env is missing." >&2
  exit 1
fi

if ! command -v psql >/dev/null 2>&1; then
  echo "psql is required but not installed." >&2
  exit 1
fi

read -r DB_USER DB_PASS DB_HOST DB_PORT DB_NAME < <(python3 - <<'PY' "$DB_URL"
from urllib.parse import urlparse, unquote
import sys

url = sys.argv[1]
u = urlparse(url)
user = unquote(u.username or "")
pwd = unquote(u.password or "")
host = u.hostname or ""
port = u.port or 5432
db = (u.path or "").lstrip("/")
print(f"{user}\t{pwd}\t{host}\t{port}\t{db}")
PY
)

if [ -z "$DB_USER" ] || [ -z "$DB_HOST" ] || [ -z "$DB_NAME" ]; then
  echo "Failed to parse database URL: $DB_URL" >&2
  exit 1
fi

PGPASSWORD="$DB_PASS" psql -v ON_ERROR_STOP=1 -h "$DB_HOST" -p "$DB_PORT" -U "$DB_USER" -d "$DB_NAME" <<'SQL'
BEGIN;

-- Remove prior seed rows to avoid unique conflicts.
-- 只按 seed/test 专用标识删：原先还带着 id = 1、username IN ('admin')、
-- email IN ('admin@example.com') 这些条件，一旦对着真实库跑就会删掉真正的超级管理员。
DELETE FROM log WHERE request_id = 'req-seed-1';
DELETE FROM messages WHERE title = '测试消息';
DELETE FROM menus WHERE path = '/test' OR title = '测试菜单';
DELETE FROM admins WHERE username = 'admin_test' OR email = 'admin_test@example.com';
DELETE FROM users WHERE username IN ('user_seed','user_test') OR email = 'user_seed@example.com';
DELETE FROM "role" WHERE code = 'role_test';
DELETE FROM departments WHERE code = 'DEPT_SEED';

-- Departments (optional but useful for FK targets).
INSERT INTO departments (
  id, name, code, parent_id, path, sort, status, created_at, updated_at, deleted
) VALUES (
  1, 'Seed Dept', 'DEPT_SEED', NULL, '', 0, 1, NOW(), NOW(), false
) ON CONFLICT (id) DO UPDATE SET
  name = EXCLUDED.name,
  code = EXCLUDED.code,
  status = EXCLUDED.status,
  updated_at = NOW(),
  deleted = false;

-- Menus
INSERT INTO menus (
  id, type, title, name, path, parent_id, tenant_id, sort_number,
  hide, keep_alive, affix, breadcrumb, iframe, created_at, updated_at, deleted
) VALUES (
  1, 2, 'Seed Menu', 'seed_menu', '/seed', 0, 1, 0,
  false, true, false, true, false, NOW(), NOW(), false
) ON CONFLICT (id) DO UPDATE SET
  title = EXCLUDED.title,
  name = EXCLUDED.name,
  path = EXCLUDED.path,
  updated_at = NOW(),
  deleted = false;

-- Roles (menu holds JSON array of menu IDs)
INSERT INTO "role" (
  id, code, name, comments, deleted, tenant_id, user_id, menu, created_at, updated_at
) VALUES (
  1, 'admin', '管理员', 'seed', false, 1, 0, '[1]'::jsonb, NOW(), NOW()
) ON CONFLICT (id) DO UPDATE SET
  code = EXCLUDED.code,
  name = EXCLUDED.name,
  comments = EXCLUDED.comments,
  deleted = false,
  menu = EXCLUDED.menu,
  updated_at = NOW();

-- Menu forms
INSERT INTO menu_forms (
  id, menu_id, "schema", extra_info, created_at, updated_at, deleted
) VALUES (
  1, 1, '{}'::jsonb, '{}'::jsonb, NOW(), NOW(), false
) ON CONFLICT (id) DO UPDATE SET
  menu_id = EXCLUDED.menu_id,
  "schema" = EXCLUDED."schema",
  extra_info = EXCLUDED.extra_info,
  updated_at = NOW(),
  deleted = false;

-- Users
-- 同 admins：不指定 id，冲突键用 username（uk_users_username）。
-- 写死 id=1 + ON CONFLICT (id) 会把库里真正的 1 号用户整个覆盖掉。
INSERT INTO users (
  username, password, status, permission, created_at, updated_at, deleted
) VALUES (
  'user_seed', 'password', 1, 2, NOW(), NOW(), false
) ON CONFLICT (username) DO UPDATE SET
  password = EXCLUDED.password,
  status = EXCLUDED.status,
  permission = EXCLUDED.permission,
  updated_at = NOW(),
  deleted = false;

-- Admins
--
-- 不指定 id，冲突键用 username。
-- 原先是 `id = 1 ... ON CONFLICT (id) DO UPDATE`，也就是：不管 id=1 上坐着谁，
-- 一律把它的 username 和 password 覆盖成 'admin'/'password'。
-- 而 tools/seed 建出来的超级管理员恰恰就是 id=1——在本地开发库上跑一次这个脚本，
-- 超管密码就被换成了明文 'password'，且不会有任何提示。
-- 用户名也从 'admin' 改成 'admin_test'，与上面 DELETE 的清理条件对齐
-- （原先删的是 admin_test、插的是 admin，脚本自己前后对不上，反复执行会越积越多）。
INSERT INTO admins (
  username, password, status, created_at, updated_at, deleted
) VALUES (
  'admin_test', 'password', 1, NOW(), NOW(), false
) ON CONFLICT (username) DO UPDATE SET
  password = EXCLUDED.password,
  status = EXCLUDED.status,
  updated_at = NOW(),
  deleted = false;

-- Messages
--
-- creator_id/admin_id/target_id 是指向 admins/users 的外键，不能再写死 1：
-- 上面两条 INSERT 已经改成由序列分配 id，写死 1 会撞 FK 约束
-- （而且 1 号很可能是真实的超管/用户，指过去也是错的）。按用户名回查。
INSERT INTO messages (
  id, type, status, title, creator_id, admin_id, target_id, created_at, updated_at
) VALUES (
  1, 'notice', 0, 'seed message',
  (SELECT id FROM admins WHERE username = 'admin_test'),
  (SELECT id FROM admins WHERE username = 'admin_test'),
  (SELECT id FROM users  WHERE username = 'user_seed'),
  NOW(), NOW()
) ON CONFLICT (id) DO UPDATE SET
  type = EXCLUDED.type,
  status = EXCLUDED.status,
  title = EXCLUDED.title,
  creator_id = EXCLUDED.creator_id,
  admin_id = EXCLUDED.admin_id,
  target_id = EXCLUDED.target_id,
  updated_at = NOW();

-- Logs
-- user_id/admin_id 同为外键，理由同 messages。
INSERT INTO log (
  id, request_id, user_id, admin_id, ip, method, route, created_at
) VALUES (
  1, 'req-seed-1',
  (SELECT id FROM users  WHERE username = 'user_seed'),
  (SELECT id FROM admins WHERE username = 'admin_test'),
  '127.0.0.1', 'GET', '/seed', NOW()
) ON CONFLICT (id) DO UPDATE SET
  request_id = EXCLUDED.request_id,
  user_id = EXCLUDED.user_id,
  admin_id = EXCLUDED.admin_id,
  ip = EXCLUDED.ip,
  method = EXCLUDED.method,
  route = EXCLUDED.route,
  created_at = EXCLUDED.created_at;

COMMIT;

-- Reset sequences to avoid conflicts on next insert.
SELECT setval(pg_get_serial_sequence('departments','id'), GREATEST((SELECT max(id) FROM departments), 1));
SELECT setval(pg_get_serial_sequence('menus','id'), GREATEST((SELECT max(id) FROM menus), 1));
SELECT setval(pg_get_serial_sequence('menu_forms','id'), GREATEST((SELECT max(id) FROM menu_forms), 1));
SELECT setval(pg_get_serial_sequence('users','id'), GREATEST((SELECT max(id) FROM users), 1));
SELECT setval(pg_get_serial_sequence('admins','id'), GREATEST((SELECT max(id) FROM admins), 1));
SELECT setval(pg_get_serial_sequence('messages','id'), GREATEST((SELECT max(id) FROM messages), 1));
SELECT setval(pg_get_serial_sequence('log','id'), GREATEST((SELECT max(id) FROM log), 1));
SELECT setval(pg_get_serial_sequence('role','id'), GREATEST((SELECT max(id) FROM "role"), 1));
SQL

echo "Seed data inserted successfully."

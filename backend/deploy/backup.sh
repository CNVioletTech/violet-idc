#!/usr/bin/env bash
# 数据库备份（在服务器上运行，或由 cron 调用）。
#
#   ./deploy/backup.sh                    # 备份到 /opt/smart/backups
#   BACKUP_DIR=/data/bak ./deploy/backup.sh
#   KEEP_DAYS=14 ./deploy/backup.sh       # 改保留天数（默认 30）
#   PG_CONTAINER=my-pg ./deploy/backup.sh # 容器名不是 smart-postgres 时指定
#
# 装进 crontab（每天 03:30，避开出账 01:00 与自动扣款 02:00）：
#   30 3 * * * /opt/smart/backend/deploy/backup.sh >> /var/log/smart-backup.log 2>&1
#
# 恢复：别把备份直接灌进正在用的库，表都还在，会报几百个错、数据一行没变。
#   用安装包装的站：sudo /opt/smart/release/restore.sh smart-20260820-0330.sql.gz
#   源码部署的站：照 docs/install 的「备份与恢复 › 恢复」手工做（新建一个库灌进去，再改名换上来）
set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-/opt/smart/backups}"
KEEP_DAYS="${KEEP_DAYS:-30}"
DB_NAME="${DB_NAME:-backend_template}"
DB_USER="${DB_USER:-backend}"
COMPOSE_FILE="${COMPOSE_FILE:-/opt/smart/backend/deploy/docker/docker-compose.prod.yml}"

# 定位 postgres 容器。顺序：显式指定 → 固定容器名 → compose 查询。
#
# 优先用固定容器名：compose 文件里写了 container_name: smart-postgres，
# 名字不随项目目录变，而且这条路径不需要任何环境变量。
#
# compose 查询只作兜底，且**必须带 --env-file**：docker-compose.prod.yml 里
# 引用了 ${DB_PASSWORD} 等变量，不带 env 文件时 `docker compose ps` 会直接报
# "DB_PASSWORD is not set" 并以非 0 退出 —— 这正是这段代码此前开箱即坏的原因
#（脚本 set -e，第一步就退出，备份一次都没跑成）。
ENV_FILE="${ENV_FILE:-/opt/smart/.env}"
if [ -n "${PG_CONTAINER:-}" ]; then
  CONTAINER="$PG_CONTAINER"
elif [ "$(docker inspect -f '{{.State.Running}}' smart-postgres 2>/dev/null || true)" = "true" ]; then
  CONTAINER="smart-postgres"
elif [ -f "$COMPOSE_FILE" ]; then
  COMPOSE_ARGS=(-f "$COMPOSE_FILE")
  # 写成 if 而不是 `[ -f x ] && ...`：后者在文件不存在时整条语句返回 1，
  # 而脚本开了 set -e —— 没有 .env 的机器上会在这里直接退出。
  if [ -f "$ENV_FILE" ]; then
    COMPOSE_ARGS+=(--env-file "$ENV_FILE")
  fi
  CONTAINER="$(docker compose "${COMPOSE_ARGS[@]}" ps -q postgres 2>/dev/null || true)"
fi
if [ -z "${CONTAINER:-}" ]; then
  echo "找不到 postgres 容器。指定 PG_CONTAINER=<容器名或ID>，或用 COMPOSE_FILE/ENV_FILE 指向 compose 与 .env 文件" >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"
STAMP="$(date +%Y%m%d-%H%M)"
OUT="$BACKUP_DIR/smart-$STAMP.sql.gz"

# 先写临时文件再改名：备份中途被中断时，目录里不会留下一个看着像成功、
# 实际是半截的 .sql.gz —— 那种文件在真要恢复的时候才发现坏掉是最糟的。
TMP="$OUT.partial"
trap 'rm -f "$TMP"' EXIT

echo "==> 备份 $DB_NAME → $OUT"
docker exec "$CONTAINER" pg_dump -U "$DB_USER" -d "$DB_NAME" --clean --if-exists \
  | gzip -9 > "$TMP"

# pg_dump 走管道时它自己的退出码会被 gzip 盖掉，靠 pipefail 捕获；
# 再加一道体积检查，挡住"命令成功但产出是空的"这种情况。
SIZE=$(stat -c%s "$TMP" 2>/dev/null || stat -f%z "$TMP")
if [ "$SIZE" -lt 1024 ]; then
  echo "备份文件只有 ${SIZE} 字节，判定为失败" >&2
  exit 1
fi

mv "$TMP" "$OUT"
trap - EXIT
echo "==> 完成：$(du -h "$OUT" | cut -f1)"

# 清理过期备份
DELETED=$(find "$BACKUP_DIR" -name 'smart-*.sql.gz' -mtime "+$KEEP_DAYS" -print -delete | wc -l)
[ "$DELETED" -gt 0 ] && echo "==> 已清理 $DELETED 个超过 ${KEEP_DAYS} 天的备份"

# 最后列出现有备份，便于在 cron 日志里一眼看出「备份还在不在做」
echo "==> 当前备份：$(find "$BACKUP_DIR" -name 'smart-*.sql.gz' | wc -l) 个"

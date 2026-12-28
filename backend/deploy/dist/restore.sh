#!/usr/bin/env bash
# 用备份恢复数据库（Docker 部署）。装好以后在 /opt/smart/release/restore.sh。
#
#   sudo /opt/smart/release/restore.sh /opt/smart/data/backups/db-20260907-0330.sql.gz
#
# 认两种备份：后台「平台运维 › 数据备份」里的，和安装手册里定时脚本做的（.sql.gz，解压过的 .sql 也行）。
#
# 不会删你现在的库，也不会往它里面灌东西：
#   1. 检查备份文件是完整的；
#   2. 让你看清楚、输入 RESTORE 确认；
#   3. 停后端，把备份灌进一个新建的空库，遇到一个错就整个撤销；
#   4. 核对新库没问题，再把现在的库改名留着、新库换上来；
#   5. 启动后端。
# 第 4 步之前任何一步失败，都会用原来的库把后端重新启动，数据和恢复前一样。
# 恢复成功以后，原来的库还在（名字是 backend_template_before_<时间>），确认没问题了再自己删。
#
# 只恢复数据库。上传文件、.env、backend.env 要另外还原，见安装手册「备份与恢复」。
set -euo pipefail

SMART_ROOT=${SMART_ROOT:-/opt/smart}
PG=smart-postgres
DB=backend_template
DBUSER=backend
STAMP=$(date +%Y%m%d_%H%M%S)
NEW_DB=${DB}_restore_$STAMP
OLD_DB=${DB}_before_$STAMP

say()  { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m!!\033[0m %s\n' "$*" >&2; exit 1; }

# 用法：sql <库> <语句>
sql() { docker exec "$PG" psql -U "$DBUSER" -d "$1" -XAt -v ON_ERROR_STOP=1 -c "$2"; }
compose() { docker compose -f "$SMART_ROOT/release/deploy/docker-compose.yml" --env-file "$SMART_ROOT/.env" "$@"; }
summary() {
  sql "$1" "SELECT '客户 ' || (SELECT count(*) FROM users) || ' 个，订单 ' || (SELECT count(*) FROM orders) || ' 个，管理员 ' || (SELECT count(*) FROM admins) || ' 个，账户余额合计 ' || (SELECT COALESCE(sum(balance), 0) FROM asset_accounts)"
}
backend_ready() {
  local _
  for _ in $(seq 1 150); do
    if docker exec smart-backend wget -qO- http://127.0.0.1:8848/health >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  return 1
}

# ---------------------------------------------------------------- 1. 检查
[ $# -eq 1 ] || die "用法：sudo $0 <备份文件>，比如 $SMART_ROOT/data/backups/ 下面的 .sql.gz"
FILE=$1
[ ! -d "$FILE" ] || die "需要给的是备份文件，不是目录：$FILE"
[ -f "$FILE" ] && [ -s "$FILE" ] || die "找不到备份文件，或者它是空的：$FILE"
[ -f "$SMART_ROOT/.env" ] || die "$SMART_ROOT 里没有 .env，这台机器还没装好。先跑安装脚本，再来恢复。"
COMPOSE_FILE=$SMART_ROOT/release/deploy/docker-compose.yml
[ -f "$COMPOSE_FILE" ] || die "找不到编排文件 ${COMPOSE_FILE}（这套目录不是安装包部署或 release/ 缺失），什么都没动。"
docker exec "$PG" pg_isready -U "$DBUSER" -q || die "数据库容器 $PG 没在运行。先启动它：docker start $PG"

case "$FILE" in
  *.gz)
    gzip -t "$FILE" 2>/dev/null || die "备份文件是坏的（压缩包不完整），什么都没动。换一份备份。"
    cat_dump() { gzip -dc "$FILE"; } ;;
  *) cat_dump() { cat "$FILE"; } ;;
esac

say "检查备份文件"
# 头、尾、管理员表三样都在才算完整：备份做到一半磁盘满了的文件，压缩包可能是好的，内容却缺一截
CHECK=$(cat_dump | LC_ALL=C awk '
  { size += length($0) + 1 }
  /^-- PostgreSQL database dump$/ { head = 1 }
  /^-- PostgreSQL database dump complete$/ { tail = 1 }
  /^CREATE TABLE public\.admins / { admins = 1 }
  /^\\c(onnect)? / || /^(CREATE|DROP) DATABASE / { jump = 1 }
  END { if (jump) print "jump 0"; else printf "%d%d%d %.0f\n", head, tail, admins, size }')
RAW_BYTES=${CHECK#* }
case "$CHECK" in
  111\ *) ;;
  # pg_dump -C / pg_dumpall 做的备份会自己切换到原来的库，绕开新建的库直接写进正在用的那个
  jump*)  die "这份备份里带着切换数据库的命令，不能用这个脚本恢复，什么都没动。请用后台「数据备份」或安装手册里的备份命令做的文件。" ;;
  11*)    die "这不是本系统的数据库备份（里面没有管理员表），什么都没动。" ;;
  1*)     die "备份文件不完整（没有结尾），什么都没动。换一份备份。" ;;
  *)      die "这不是数据库备份文件，什么都没动。" ;;
esac

# 恢复时新旧两个库同时存在。灌进去以后连索引大约是文本的两三倍
NEED_MB=$((RAW_BYTES * 3 / 1048576 + 200))
FREE_MB=$(docker exec "$PG" df -Pm /var/lib/postgresql/data | awk 'NR == 2 { print $4 }')
if [ -n "$FREE_MB" ] && [ "$FREE_MB" -lt "$NEED_MB" ]; then
  die "磁盘不够：大约需要 ${NEED_MB} MB，只剩 ${FREE_MB} MB。先腾出空间，什么都没动。"
fi

# ---------------------------------------------------------------- 2. 确认
echo
echo "   备份文件:   ${FILE}（$(date -r "$FILE" '+%Y-%m-%d %H:%M')，$(du -h "$FILE" | cut -f1)）"
echo "   现在的库:   $(summary "$DB" 2>/dev/null || echo '读不出来（表不全或者已经坏了）')"
echo
warn "恢复以后，这份备份之后发生的事库里都没有了：新客户、新订单、付款、开通的机器。这些要对着支付平台和上游后台逐条补。"
warn "恢复过程中网站打不开。现在的库不会删，会改名成 $OLD_DB 留着。"
printf '确认恢复请输入 RESTORE 后回车，输入别的就退出：'
ANSWER=
read -r ANSWER || true
[ "$ANSWER" = RESTORE ] || die "没有确认，什么都没动。"

# ---------------------------------------------------------------- 3. 灌进新库
STAGE=before
on_exit() {
  local rc=$?
  trap - EXIT
  if [ "$STAGE" = loading ]; then
    # 只删这次刚建的、没灌成的那个库，名字里带着这次的时间
    sql postgres "DROP DATABASE IF EXISTS \"$NEW_DB\" WITH (FORCE)" >/dev/null 2>&1 || true
    docker start smart-backend >/dev/null 2>&1 || true
    if backend_ready; then
      warn "没有恢复。原来的库没动过，后端已经用它重新启动。"
    else
      warn "没有恢复。原来的库没动过，但后端还没起来，看一下日志：docker logs --tail 50 smart-backend"
    fi
  fi
  exit "$rc"
}
trap on_exit EXIT
trap 'exit 130' INT TERM HUP

STAGE=loading
say "停止后端"
docker stop smart-backend >/dev/null || die "后端停不下来，见上方输出"

say "把备份灌进新建的库 $NEW_DB"
sql postgres "CREATE DATABASE \"$NEW_DB\" OWNER \"$DBUSER\"" >/dev/null || die "建不了新库，见上方输出"
# 新一点的 pg_dump 会写 \restrict / \unrestrict 两行，老一点的 psql 不认、会当成错误停下：不认的话去掉这两行
if printf '\\restrict a\n\\unrestrict a\n' | docker exec -i "$PG" psql -U "$DBUSER" -d postgres -Xq -v ON_ERROR_STOP=1 >/dev/null 2>&1; then
  dump_for_psql() { cat_dump; }
else
  dump_for_psql() { cat_dump | LC_ALL=C sed -E '/^\\(un)?restrict [A-Za-z0-9]+$/d'; }
fi
# ON_ERROR_STOP + 单事务：要么整份灌进去，要么一点都不留
dump_for_psql | docker exec -i "$PG" psql -U "$DBUSER" -d "$NEW_DB" -Xq -v ON_ERROR_STOP=1 --single-transaction >/dev/null ||
  die "备份没能完整灌进去，原因见上方第一条报错。"
sql "$NEW_DB" "ANALYZE" >/dev/null || die "新库整理统计信息失败，见上方输出"
[ "$(sql "$NEW_DB" "SELECT count(*) > 0 FROM admins")" = t ] || die "这份备份里一个管理员都没有，恢复了也登不进后台。"
RESTORED=$(summary "$NEW_DB") || die "恢复出来的库读不出数据，见上方输出"

# ---------------------------------------------------------------- 4. 换上来
say "换上恢复好的库，原来的改名留着"
sql postgres "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname IN ('$DB', '$NEW_DB') AND pid <> pg_backend_pid()" >/dev/null || true
# 两次改名放在一个事务里：不会出现原来的已经改走、新的没换上来
sql postgres "BEGIN; ALTER DATABASE \"$DB\" RENAME TO \"$OLD_DB\"; ALTER DATABASE \"$NEW_DB\" RENAME TO \"$DB\"; COMMIT;" >/dev/null ||
  die "改名没成功，见上方输出（多半是还有别的程序连着数据库，关掉它再试）"
STAGE="done"

# ---------------------------------------------------------------- 5. 启动
say "启动后端"
docker start smart-backend >/dev/null 2>&1 || true
compose up -d || true
UNDO="docker stop smart-backend && docker exec $PG psql -U $DBUSER -d postgres -v ON_ERROR_STOP=1 -c 'ALTER DATABASE \"$DB\" RENAME TO \"$NEW_DB\"' -c 'ALTER DATABASE \"$OLD_DB\" RENAME TO \"$DB\"' && docker start smart-backend"
if ! backend_ready; then
  docker logs --tail 40 smart-backend >&2 || true
  warn "备份已经换上了，但后端 300 秒内没起来，见上方日志。要换回恢复前的库，执行："
  echo "   $UNDO" >&2
  exit 1
fi
compose up -d || warn "后端已经起来了，但有别的容器没起来，原因见上方输出。"

echo
say "恢复好了：$RESTORED"
echo "   恢复前的库还在，名字是 $OLD_DB"
echo "   不对，想换回去:   $UNDO"
echo "   确认没问题，想删掉它腾地方（删了就找不回来）:"
echo "     docker exec $PG psql -U $DBUSER -d postgres -c 'DROP DATABASE \"$OLD_DB\"'"

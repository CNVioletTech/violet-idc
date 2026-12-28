#!/usr/bin/env bash
# 假的 docker，给 install.sh / restore.sh 的测试用：镜像、容器、数据库都是 $FAKE 目录里的文件。
# 容器启动时跑的是包里真的 docker-entrypoint.sh，选哪一份程序由它说了算。
#
#   $FAKE/img/<名字>/{server,entrypoint}   本机有的镜像
#   $FAKE/ctr                              后端容器是用哪份镜像建的（内容是镜像里程序的校验和）
#   $FAKE/running                          后端进程的版本；没有这个文件就是没在跑
#   $FAKE/db/<库名>                        数据库的内容
#   $FAKE/admins                           管理员表的样子：none / fresh / used
#   $FAKE/calls                            调用记录
#   $FAKE/fail                             这次要弄坏哪一步：build / build-web / pull / load / rename / broken-start / stuck
set -u
echo "$*" >> "$FAKE/calls"
fail() { grep -qx "$1" "$FAKE/fail" 2>/dev/null; }
sum() { cksum < "$1" | tr -d ' '; }
BIN=$SMART_ROOT/data/bin

boot() { # 启动后端容器
  rm -f "$FAKE/running"
  fail broken-start && return 0
  local out
  out=$(APP_BIN_DIR=$BIN sh "$FAKE/ctr.d/entrypoint" 2>&1)
  echo "$out" >> "$FAKE/logs"
  echo "$out" | sed -n 's/^RUNNING //p' > "$FAKE/running"
}
create() { # 用现在的 smart-backend 镜像建容器
  rm -rf "$FAKE/ctr.d"; cp -R "$FAKE/img/smart-backend" "$FAKE/ctr.d"
  sed "s#^IMAGE_BIN=.*#IMAGE_BIN=$FAKE/ctr.d/server#" "$FAKE/img/smart-backend/entrypoint" > "$FAKE/ctr.d/entrypoint"
  sum "$FAKE/img/smart-backend/server" > "$FAKE/ctr"
}
build() {
  local ctx=${BACKEND_BUILD_CONTEXT:-$(sed -n 's/^BACKEND_BUILD_CONTEXT=//p' "$SMART_ROOT/.env")}
  if fail build; then echo "failed to solve: 拉不到基础镜像" >&2; return 1; fi
  mkdir -p "$FAKE/img/smart-backend"
  cp "$ctx/bin/server" "$FAKE/img/smart-backend/server"
  cp "$ctx/deploy/docker-entrypoint.sh" "$FAKE/img/smart-backend/entrypoint"
  if fail build-web; then echo "failed to solve: 拉不到基础镜像（web）" >&2; return 1; fi
  mkdir -p "$FAKE/img/smart-web"; cp "$ctx/VERSION" "$FAKE/img/smart-web/server"
}
up() {
  if [ ! -f "$FAKE/ctr" ] || [ "$(cat "$FAKE/ctr")" != "$(sum "$FAKE/img/smart-backend/server")" ]; then create; boot
  elif [ ! -s "$FAKE/running" ]; then boot; fi
}
psql_() {
  local db="" q="" stop=0 tx=0
  while [ $# -gt 0 ]; do
    case "$1" in
      -d) db=$2; shift 2 ;;
      -v) [ "$2" = "ON_ERROR_STOP=1" ] && stop=1; shift 2 ;;
      -vON_ERROR_STOP=1) stop=1; shift ;;
      --single-transaction|-1) tx=1; shift ;;
      -*c) q=$2; shift 2 ;;
      *) shift ;;
    esac
  done
  if [ -z "$q" ]; then # 从标准输入灌
    local body; body=$(cat)
    case "$body" in
      *'\restrict'*) if fail old-psql; then echo 'invalid command \restrict' >&2; return 3; fi ;;
    esac
    [ "$db" = postgres ] && return 0
    case "$body" in
      *BAD-ROW*)
        echo 'ERROR: 这一行灌不进去' >&2
        # 模拟真实 psql：没有 --single-transaction 时前面的行已落盘；没有 ON_ERROR_STOP=1 时继续执行并返回 0
        if [ "$tx" = 0 ] || [ "$stop" = 0 ]; then
          echo "$body" | sed -n 's/^-- DATA //p' > "$FAKE/db/$db"
        fi
        [ "$stop" = 1 ] && return 3
        return 0 ;;
    esac
    echo "$body" | sed -n 's/^-- DATA //p' > "$FAKE/db/$db"
    return 0
  fi
  case "$q" in
    *"must_change_password"*) cat "$FAKE/admins" ;;
    *"admin.entry_code"*) echo TESTENTRY ;;
    "SELECT count(*) > 0 FROM admins") [ -s "$FAKE/db/$db" ] && echo t || echo f ;;
    "SELECT '客户 '"*) [ -s "$FAKE/db/$db" ] || return 1; cat "$FAKE/db/$db" ;;
    "CREATE DATABASE"*) : > "$FAKE/db/$(echo "$q" | cut -d'"' -f2)" ;;
    "DROP DATABASE"*) rm -f "$FAKE/db/$(echo "$q" | cut -d'"' -f2)" ;;
    "BEGIN; ALTER DATABASE"*)
      if fail rename; then echo 'ERROR: 库正在被使用' >&2; return 1; fi
      mv "$FAKE/db/$(echo "$q" | cut -d'"' -f2)" "$FAKE/db/$(echo "$q" | cut -d'"' -f4)"
      mv "$FAKE/db/$(echo "$q" | cut -d'"' -f6)" "$FAKE/db/$(echo "$q" | cut -d'"' -f8)" ;;
  esac
}
exec_() {
  while [ $# -gt 0 ]; do case "$1" in -*) shift ;; *) break ;; esac; done
  local c=$1; shift
  case "$c $*" in
    "smart-postgres pg_isready"*) return 0 ;;
    "smart-postgres df "*) printf 'Filesystem 1M-blocks Used Available Capacity Mounted\nx 100000 1 %s 1%% /\n' "$(cat "$FAKE/free" 2>/dev/null || echo 90000)" ;;
    "smart-postgres psql "*) shift; psql_ "$@" ;;
    "smart-web "*) [ -s "$FAKE/running" ] ;;
    "smart-backend wget "*/health) [ -s "$FAKE/running" ] ;;
    "smart-backend wget "*/site/version) [ -s "$FAKE/running" ] && printf '{"code":10000,"data":{"edition":"oss","version":"%s"}}\n' "$(cat "$FAKE/running")" ;;
    "smart-backend /app/storage/bin/server --version") [ -f "$FAKE/ctr" ] && "$BIN/server" --version ;;
    "smart-backend /app/storage/bin/server admin reset-password") echo "管理员 admin 的密码已重置（只显示这一次）："; echo; echo "    NEW-PASSWORD"; echo "reset" >> "$FAKE/resets" ;;
    *"/app/seed "*) seed ;;
    *) echo "假 docker 不认识：exec $c $*" >&2; return 1 ;;
  esac
}
seed() {
  if [ "$(cat "$FAKE/admins")" = none ]; then echo fresh > "$FAKE/admins"; echo "  管理端: admin / SEED-PASSWORD"
  else echo "  管理端: admin / (未改动)"; fi
}

case "$1" in
  info|logs) [ "$1" = logs ] && cat "$FAKE/logs" 2>/dev/null; exit 0 ;;
  load) cat >/dev/null; if fail load; then exit 1; fi
    # 离线包自带构建好的镜像
    if [ -d "$FAKE/prebuilt" ]; then for i in "$FAKE"/prebuilt/*; do cp -R "$i" "$FAKE/img/"; done; fi; exit 0 ;;
  pull) if fail pull; then echo "拉不到 $2" >&2; exit 1; fi; mkdir -p "$FAKE/img/${2//\//_}"; exit 0 ;;
  tag) [ -d "$FAKE/img/$2" ] || exit 1; rm -rf "$FAKE/img/$3"; cp -R "$FAKE/img/$2" "$FAKE/img/$3"; exit 0 ;;
  rmi) shift; for i in "$@"; do rm -rf "$FAKE/img/$i"; done; exit 0 ;;
  image)
    shift
    # docker image inspect [-f <fmt>] <name>
    img=""; has_fmt=0
    while [ $# -gt 0 ]; do
      case "$1" in
        inspect) shift ;;
        -f|--format) has_fmt=1; shift 2 ;;
        *) img=$1; shift ;;
      esac
    done
    [ -d "$FAKE/img/${img//\//_}" ] || exit 1
    [ "$has_fmt" = 1 ] && echo "sha256:fake-${img//\//_}"
    exit 0 ;;
  inspect) [ -f "$FAKE/ctr" ] && echo sha256:fake; exit $? ;;
  run) shift; case "$*" in
      *certonly*) echo certonly >> "$FAKE/certs"; d=$(echo "$*" | sed 's/.* -d \([^ ]*\).*/\1/'); mkdir -p "$SMART_ROOT/data/letsencrypt/live/$d"; echo cert > "$SMART_ROOT/data/letsencrypt/live/$d/fullchain.pem" ;;
      *--version*) "$BIN/server" --version ;;
    esac; exit 0 ;;
  stop) rm -f "$FAKE/running"; exit 0 ;;
  start|restart) fail stuck || boot; exit 0 ;;
  exec) shift; exec_ "$@"; exit $? ;;
  compose) shift ;;
  *) echo "假 docker 不认识：$*" >&2; exit 1 ;;
esac
while [ $# -gt 0 ]; do case "$1" in -f|--env-file|-p) shift 2 ;; *) break ;; esac; done
case "$1" in
  version) ;;
  build) build ;;
  config) printf 'smart-backend\nsmart-web\npostgres:16-alpine\ncertbot/certbot:v0\n' ;;
  up) case " $* " in *" --build "*) build || exit 1 ;; esac; up ;;
  down) rm -rf "$FAKE/ctr" "$FAKE/ctr.d" "$FAKE/running" ;;
  exec) shift; [ "$1" = -T ] && shift; exec_ "smart-$1" "${@:2}" ;;
  restart|stop) ;;
  *) echo "假 docker 不认识：compose $*" >&2; exit 1 ;;
esac

#!/bin/sh
# 修复 Docker 部署「在线更新成功、一重启又回到旧版本」。宿主机上用 root 跑：
#
#   sh fix-entrypoint.sh            # 自动找到后端容器，换入口脚本、固化进镜像，需要时重启
#   sh fix-entrypoint.sh --check    # 只检查，不改任何东西
#   CONTAINER=<容器名> sh fix-entrypoint.sh   # 一台机器上有多套时指定是哪一个
#   BACKUP_DIR=<目录> sh fix-entrypoint.sh    # 旧入口脚本的备份放哪（默认 $HOME）
#
# 原因：2.4.0.1 及以前的 Docker 安装包（以及更早源码部署编出的镜像）里，容器入口脚本
# /app/docker-entrypoint.sh 只认三段版本号。2.4.0.0 起版本号是四段，入口脚本把卷里新程序的
# 版本读成 0.0.0，判定镜像里的旧程序更新，于是每次容器启动都用镜像里的旧程序把新程序覆盖掉。
# 后台看到的是「升级成功」，重启后版本号却没变（或提示「需要重启服务才能生效」）。
#
# 做的事：从容器的挂载找到程序卷（容器内 /app/storage/bin）→ 把入口脚本换成新版（认四段版本号，
# 内容与 deploy/docker/docker-entrypoint.sh 一致，去掉了注释）→ 在原镜像上叠一层把新入口脚本
# 固化进去（容器以后被重建也不会回退）→ 卷里已经是新程序就重启后端，否则提示去后台再点一次在线更新。
# 不下载、不替换程序，不动数据库和配置。重复执行是安全的。
set -eu

MODE=fix
case "${1:-}" in
  "") ;;
  --check) MODE=check ;;
  -h|--help) sed -n '2,/^set -eu/p' "$0" | sed '$d'; exit 0 ;;
  *) echo "看不懂的参数：$1（只认 --check）" >&2; exit 2 ;;
esac

say() { printf '%s\n' "$*"; }
die() { printf '!! %s\n' "$*" >&2; exit 1; }

command -v docker >/dev/null 2>&1 || die "找不到 docker 命令：这台机器不是 Docker 部署（宝塔 / 单文件部署不需要这个修复）"
docker info >/dev/null 2>&1 || die "连不上 docker（请用 root 或 docker 组用户运行）"

# ---- 1. 找后端容器：挂了 /app/storage/bin、入口是 docker-entrypoint.sh 的那个 ----
mount_src() { docker inspect -f '{{range .Mounts}}{{if eq .Destination "/app/storage/bin"}}{{.Source}}{{end}}{{end}}' "$1" 2>/dev/null; }
if [ -n "${CONTAINER:-}" ]; then
  C=$CONTAINER
  docker inspect "$C" >/dev/null 2>&1 || die "没有叫 $C 的容器"
  [ -n "$(mount_src "$C")" ] || die "容器 $C 没有挂载 /app/storage/bin，不是本系统的后端容器"
else
  C=""; N=0
  for name in $(docker ps -a --format '{{.Names}}'); do
    [ -n "$(mount_src "$name")" ] || continue
    docker inspect -f '{{json .Config.Entrypoint}}' "$name" | grep -q 'docker-entrypoint.sh' || continue
    N=$((N + 1)); C=$name; say "   找到后端容器：$name"
  done
  [ "$N" -gt 0 ] || die "没找到后端容器（挂载了 /app/storage/bin 的容器）。确认是 Docker 一键包部署；容器名不是默认的可以用 CONTAINER=<名字> 指定"
  [ "$N" -eq 1 ] || die "找到 $N 个后端容器，请用 CONTAINER=<容器名> sh $0 指定要修的那个"
fi
BIN=$(mount_src "$C")
IMG=$(docker inspect -f '{{.Config.Image}}' "$C")
EP=$(docker inspect -f '{{index .Config.Entrypoint 0}}' "$C")
RUNNING=$(docker inspect -f '{{.State.Running}}' "$C")
PROJECT=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$C" 2>/dev/null || true)
CFILES=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project.config_files"}}' "$C" 2>/dev/null || true)
say "==> 后端容器 ${C}（镜像 ${IMG}，运行中：${RUNNING}）"
say "    程序卷：$BIN → /app/storage/bin；入口脚本：$EP"
case "$CFILES" in ""|"<no value>") CFILES="" ;; esac
case "$PROJECT" in ""|"<no value>") ;; *) say "    compose 项目：${PROJECT}${CFILES:+（${CFILES}）}" ;; esac
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$C" | grep -q '^APP_FORCE_IMAGE_BIN=1$' &&
  say "!! 容器设置了 APP_FORCE_IMAGE_BIN=1：每次启动都强制用镜像里的程序，在线更新永远落不了地。修完请从 .env / compose 里去掉它"

# ---- 2. 现状 ----
new_ep() { grep -q '(\\.\[0-9\]+)?' "$1"; }   # 新版入口脚本的标志：版本号正则带可选的第四段
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
docker cp "$C:$EP" "$WORK/old-entrypoint.sh" >/dev/null 2>&1 || die "从容器里读不出入口脚本 $EP"
CUR_OK=no; new_ep "$WORK/old-entrypoint.sh" && CUR_OK=yes
IMG_OK=no
if docker run --rm --entrypoint cat "$IMG" "$EP" > "$WORK/img-entrypoint.sh" 2>/dev/null; then
  new_ep "$WORK/img-entrypoint.sh" && IMG_OK=yes
fi
vers() { "$@" 2>/dev/null | awk '{print $2}'; }
IMG_VER=$(vers docker run --rm --entrypoint /app/server "$IMG" --version)
VOL_VER=""; RUN_VER=""
if [ "$RUNNING" = true ]; then
  VOL_VER=$(vers docker exec "$C" /app/storage/bin/server --version)
  PORT=$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$C" | sed -n 's/^APP_SERVER_PORT=//p' | head -1)
  RUN_VER=$(docker exec "$C" wget -qO- "http://127.0.0.1:${PORT:-8848}/api/v1/site/version" 2>/dev/null |
    sed -n 's/.*"version":"\([^"]*\)".*/\1/p' | head -1)
fi
say "    容器里的入口脚本：$([ $CUR_OK = yes ] && echo 已是新版 || echo 旧版（只认三段版本号）)"
say "    镜像里的入口脚本：$([ $IMG_OK = yes ] && echo 已是新版 || echo 旧版（只认三段版本号）)"
say "    镜像自带程序 ${IMG_VER:-?}；卷里的程序 ${VOL_VER:-?（容器没在运行）}；正在运行 ${RUN_VER:-?}"

if [ "$MODE" = check ]; then
  if [ $CUR_OK = yes ] && [ $IMG_OK = yes ]; then say "==> 不需要修复"; else say "==> 需要修复：sh $0"; fi
  exit 0
fi

# ---- 3. 换入口脚本 ----
cat > "$WORK/docker-entrypoint.sh" <<'SMART_ENTRYPOINT'
#!/bin/sh
set -eu
IMAGE_BIN=/app/server
BIN_DIR=${APP_BIN_DIR:-/app/storage/bin}
RUN_BIN=$BIN_DIR/server
version_of() {
    v=$("$1" --version 2>/dev/null | awk '{print $2}' | sed 's/^v//; s/[-+].*$//' | grep -E '^[0-9]+\.[0-9]+\.[0-9]+(\.[0-9]+)?$' || true)
    [ -n "$v" ] || { echo 0.0.0.0; return; }
    case "$v" in *.*.*.*) echo "$v" ;; *) echo "$v.0" ;; esac
}
newer() {
    [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n -k3,3n -k4,4n | tail -1)" = "$1" ]
}
install_from_image() {
    cp "$IMAGE_BIN" "$RUN_BIN.tmp" && chmod 755 "$RUN_BIN.tmp" && mv "$RUN_BIN.tmp" "$RUN_BIN"
}
kept_by_rollback() {
    [ -s "$KEEP_MARK" ] && [ -x "$RUN_BIN" ] || return 1
    [ "$(cat "$KEEP_MARK")" = "$(sha256sum "$IMAGE_BIN" | awk '{print $1}')" ] || return 1
    [ "$(version_of "$RUN_BIN")" != 0.0.0.0 ]
}
mkdir -p "$BIN_DIR"
FORCE_MARK=$BIN_DIR/.use-image
KEEP_MARK=$BIN_DIR/.keep-rollback
if [ "${APP_FORCE_IMAGE_BIN:-0}" = 1 ]; then
    echo "[entrypoint] APP_FORCE_IMAGE_BIN=1，强制使用镜像里的 $(version_of "$IMAGE_BIN")（每次启动都会覆盖卷）"
    install_from_image
    rm -f "$FORCE_MARK" "$KEEP_MARK"
elif [ -f "$FORCE_MARK" ]; then
    echo "[entrypoint] 本次部署要求以镜像为准：装入 $(version_of "$IMAGE_BIN")，覆盖卷里的 $([ -x "$RUN_BIN" ] && version_of "$RUN_BIN" || echo 空)"
    install_from_image
    rm -f "$FORCE_MARK" "$KEEP_MARK"
elif [ ! -x "$RUN_BIN" ]; then
    echo "[entrypoint] 卷里没有二进制，从镜像放入 $(version_of "$IMAGE_BIN")"
    install_from_image
    rm -f "$KEEP_MARK"
elif kept_by_rollback; then
    echo "[entrypoint] 后台回滚过，继续使用卷里的二进制 $(version_of "$RUN_BIN")（镜像 $(version_of "$IMAGE_BIN")）"
else
    rm -f "$KEEP_MARK"
    img=$(version_of "$IMAGE_BIN")
    cur=$(version_of "$RUN_BIN")
    if newer "$img" "$cur"; then
        echo "[entrypoint] 镜像版本 $img 比卷里的 $cur 新，用镜像覆盖"
        install_from_image
    elif [ "$img" = "$cur" ] && ! cmp -s "$IMAGE_BIN" "$RUN_BIN"; then
        echo "[entrypoint] 镜像与卷里同为 $cur 但内容不同，用镜像覆盖"
        install_from_image
    else
        echo "[entrypoint] 使用卷里的二进制 ${cur}（镜像 ${img}）"
    fi
fi
exec "$RUN_BIN" "$@"
SMART_ENTRYPOINT
chmod 755 "$WORK/docker-entrypoint.sh"
sh -n "$WORK/docker-entrypoint.sh" || die "新入口脚本语法检查没过（脚本被改坏了？），什么都没动"
BK=${BACKUP_DIR:-${HOME:-/tmp}}/smart-entrypoint-backup-$(date +%Y%m%d-%H%M%S)
if [ $CUR_OK = no ]; then
  mkdir -p "$BK" && cp "$WORK/old-entrypoint.sh" "$BK/docker-entrypoint.sh.old"
  docker cp "$WORK/docker-entrypoint.sh" "$C:$EP"
  say "==> 已换掉容器里的入口脚本（旧的留在 $BK/）"
fi

# ---- 4. 固化进镜像：容器被重建（改了 compose / .env 后 up -d）时用的还是新入口脚本 ----
if [ $IMG_OK = no ]; then
  case "$IMG" in
    sha256:*|"") say "!! 容器的镜像没有名字（${IMG}），跳过固化。以后重建容器前，请先用新版本的安装包重新跑一次 install.sh" ;;
    *)
      U=$(docker inspect -f '{{.Config.User}}' "$IMG")
      mkdir -p "$WORK/img"
      cp "$WORK/docker-entrypoint.sh" "$WORK/img/docker-entrypoint.sh"
      { echo "FROM $IMG"; echo "USER root"; echo "COPY docker-entrypoint.sh $EP"; echo "RUN chmod 755 $EP";
        [ -n "$U" ] && echo "USER $U"; } > "$WORK/img/Dockerfile"
      docker build -q -t "$IMG" "$WORK/img" > "$WORK/build.log" 2>&1 ||
        { cat "$WORK/build.log" >&2; die "固化进镜像失败（容器里的入口脚本已经换好，docker restart 不受影响）"; }
      say "==> 已把新入口脚本固化进镜像 $IMG"
      ;;
  esac
fi

# ---- 5. 让新程序生效 ----
newer() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n -k3,3n -k4,4n | tail -1)" = "$1" ]; }
if [ "$RUNNING" = true ] && [ -n "$VOL_VER" ] && [ -n "$RUN_VER" ] && newer "$VOL_VER" "$RUN_VER"; then
  say "==> 卷里已是新程序 ${VOL_VER}（正在运行 ${RUN_VER}），重启后端让它生效"
  docker restart "$C" >/dev/null
  got=""
  for i in $(seq 1 36); do
    sleep 5
    got=$(docker exec "$C" wget -qO- "http://127.0.0.1:${PORT:-8848}/api/v1/site/version" 2>/dev/null |
      sed -n 's/.*"version":"\([^"]*\)".*/\1/p' | head -1)
    [ "$got" = "$VOL_VER" ] && break
  done
  docker logs --since 5m "$C" 2>&1 | grep '\[entrypoint\]' | tail -1
  [ "$got" = "$VOL_VER" ] || die "等了 3 分钟还不是 ${VOL_VER}（当前：${got:-没响应}）。看 docker logs --tail 100 $C"
  say "==> 完成：已是 $got"
elif [ $CUR_OK = yes ] && [ $IMG_OK = yes ]; then
  say "==> 入口脚本本来就是新版，不需要修复。在线更新没生效的话，原因不在这里：看 docker logs $C 里 [entrypoint] 开头的那行"
else
  say "==> 入口脚本已修好。到管理后台「系统管理 › 在线更新」再点一次升级，这次重启后就会是新版本"
fi

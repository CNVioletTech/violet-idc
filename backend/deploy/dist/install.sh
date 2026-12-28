#!/usr/bin/env bash
# 紫薇 IDC 业务管理系统离线安装 / 升级 / 回滚脚本（随 make dist 产出的安装包分发）。
#
#   tar xzf smart-<版本>-linux-amd64.tar.gz
#   cd smart-<版本>-linux-amd64
#   sudo ./install.sh
#
# 同一台机器重复执行是安全的：口令与密钥只在首次生成，之后保留；
# 换新版本的包再跑一次就是升级（数据库自动迁移，数据目录不动）。
# 升级先构建镜像，构建不成功就停下，正在跑的旧版本不受影响，修好以后重跑同一条命令。
#
# 包比正在跑的版本旧时**不会降级**：只处理配置和证书（比如填好域名，拿首装时的老包重跑签证书），程序不动。
# 要回滚必须明说：
#
#   sudo ROLLBACK=1 ./install.sh                    在旧版本的包里跑
#   sudo ROLLBACK=1 ./install.sh <旧包解开后的目录>    用这个包的脚本去装旧包。旧包是 2.6.3.3 及以前的只能这样装：
#                                                   它自带的脚本不认 ROLLBACK，会显示「完成」，程序其实没换
#
# 可选环境变量：
#   SMART_ROOT=/opt/smart      安装目录（数据、配置、镜像构建上下文都在这下面）
#   HTTP_PORT=80 HTTPS_PORT=443  宿主端口（只在首次生成 .env 时写入，之后改 .env）
#   SEED=1                     强制重跑初始化（首次安装会自动做）
#   ROLLBACK=1                 允许换成比正在跑的更旧的版本。跨版本（代或功能位不同，如 2.6 回 2.5）
#                              要先照升级说明做完回滚前的步骤，再写 ROLLBACK=cross
#
# 需要：Linux x86_64、docker（含 compose 插件）、root。
set -euo pipefail

SMART_ROOT=${SMART_ROOT:-/opt/smart}
SELF_DIR=$(cd "$(dirname "$0")" && pwd)
PKG_DIR=$SELF_DIR
RELEASE_DIR=$SMART_ROOT/release
STAGE_DIR=$RELEASE_DIR.new
COMPOSE_FILE=$RELEASE_DIR/deploy/docker-compose.yml
BIN_DIR=$SMART_ROOT/data/bin
ROLLBACK=${ROLLBACK:-0}

say()  { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m!!\033[0m %s\n' "$*" >&2; exit 1; }

if [ $# -gt 0 ]; then
  PKG_DIR=$(cd "$1" 2>/dev/null && pwd) || die "找不到目录 $1（要给的是安装包解开后的目录）"
fi
[ -f "$PKG_DIR/dist.conf" ] || die "$PKG_DIR 不是安装包目录：缺少 dist.conf"
# shellcheck disable=SC1091
. "$PKG_DIR/dist.conf"

# ---------------------------------------------------------------- 小工具
# ver4：从「smart 2.6.3.2 (提交号)」里取版本号，三段的补成四段；读不出来什么都不打印。
# 和 deploy/docker/docker-entrypoint.sh 的 version_of 同一个口径。
ver4() {
  local v
  v=$(awk '{print $2}' | sed 's/^v//; s/[-+].*$//' | grep -E '^[0-9]+\.[0-9]+\.[0-9]+(\.[0-9]+)?$' | head -1 || true)
  case "$v" in "") ;; *.*.*.*) echo "$v" ;; *) echo "$v.0" ;; esac
}
# older A B：A 比 B 旧返回 0
older() {
  [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n -k3,3n -k4,4n | head -1)" = "$1" ]
}
line_of() { echo "$1" | cut -d. -f1,2; }
# env_get 键 文件：读一行配置，没有就是空（剥去双引号、单引号、回车和空格）
env_get() { sed -n "s/^$1=//p" "$2" | tail -1 | tr -d '"'"'"'\r '; }
# env_set 键 值 文件：改一行配置，没有就加在最后
env_set() {
  local tmp
  tmp=$(mktemp "$3.XXXXXX")
  K=$1 V=$2 awk 'index($0, ENVIRON["K"] "=") == 1 { if (!done) print ENVIRON["K"] "=" ENVIRON["V"]; done = 1; next }
    { print } END { if (!done) print ENVIRON["K"] "=" ENVIRON["V"] }' "$3" > "$tmp"
  cat "$tmp" > "$3"
  rm -f "$tmp"
}
compose() { docker compose -f "$COMPOSE_FILE" --env-file "$SMART_ROOT/.env" "$@"; }
psql_q() { docker exec smart-postgres psql -U backend -d backend_template -XAtc "$1" 2>/dev/null; }

# installed_version：现在装着的程序是哪一版（data/bin/server，容器下次启动跑的就是它）。
# 没装过什么都不打印；装着但读不出版本号打印 ?。
# 只在容器里执行它，不在宿主机上直接跑：data/bin 是容器里的普通用户能写的目录，不能拿 root 去执行里面的文件。
installed_version() {
  [ -f "$BIN_DIR/server" ] || return 0
  local v img
  v=$(docker exec smart-backend /app/storage/bin/server --version 2>/dev/null | ver4 || true)
  if [ -z "$v" ]; then
    img=$(docker inspect -f '{{.Image}}' smart-backend 2>/dev/null || true)
    # 容器被 docker compose down 删掉时，只要本机还有 smart-backend 镜像就能照样读出卷内真实版本
    [ -n "$img" ] || img=$(docker image inspect -f '{{.Id}}' smart-backend 2>/dev/null || true)
    if [ -n "$img" ]; then
      v=$(docker run --rm --network none --entrypoint /app/storage/bin/server \
        -v "$BIN_DIR:/app/storage/bin:ro" "$img" --version 2>/dev/null | ver4 || true)
    fi
  fi
  echo "${v:-?}"
}
# running_version：正在运行的进程自己报的版本号，不看文件，也不看 .env。
# backend.env 里写了 APP_PROJECT_VERSION 时进程报的是它，不作数，改问程序文件。
running_version() {
  local v=""
  if ! grep -q '^APP_PROJECT_VERSION=.' "$SMART_ROOT/backend.env"; then
    v=$(docker exec smart-backend wget -qO- http://127.0.0.1:8848/api/v1/site/version 2>/dev/null \
      | sed -n 's/.*"version":"\([^"]*\)".*/smart \1/p' | ver4 || true)
  fi
  [ -n "$v" ] || v=$(docker exec smart-backend /app/storage/bin/server --version 2>/dev/null | ver4 || true)
  echo "${v:-?}"
}
backend_ready() {
  local _
  for _ in $(seq 1 150); do
    if docker exec smart-backend wget -qO- http://127.0.0.1:8848/health >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  return 1
}
web_ready() {
  local _
  for _ in $(seq 1 45); do
    if docker exec smart-web wget -qO- http://127.0.0.1:8080/healthz >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  return 1
}

# ---------------------------------------------------------------- 前置检查
[ "$(uname -s)/$(uname -m)" = "Linux/x86_64" ] || die "只支持 Linux x86_64，当前 $(uname -s)/$(uname -m)"
command -v docker >/dev/null || die "未安装 docker：https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || die "docker compose 插件不可用（需要 docker compose v2）"
docker info >/dev/null 2>&1 || die "docker 守护进程未运行或当前用户无权限"
[ -x "$PKG_DIR/bin/server" ] || die "安装包不完整：缺少 bin/server"
PKG_VER=$(echo "smart ${VERSION:-}" | ver4)
[ -n "$PKG_VER" ] || die "安装包里的版本号读不出来：${VERSION:-空}"
if [ "$(id -u)" != 0 ]; then
  warn "不是 root：数据目录属主无法设置为容器内用户（uid 100），上传/日志可能写不进去。建议 sudo 执行。"
fi

# ---------------------------------------------------------------- 这次要做什么
# ROLLBACK 严格解析：0/空/false/no 不回滚；1/true/yes 同版本线回滚；cross 跨版本回滚；其余报错退出
ROLLBACK_KIND=none
case "$(printf '%s' "$ROLLBACK" | tr '[:upper:]' '[:lower:]')" in
  ""|0|false|no) ROLLBACK_KIND=none ;;
  1|true|yes)    ROLLBACK_KIND=same ;;
  cross)         ROLLBACK_KIND=cross ;;
  *) die "不认识的 ROLLBACK=${ROLLBACK}（回滚请写 ROLLBACK=1，跨版本写 ROLLBACK=cross，不回滚留空或写 0）" ;;
esac

# install 首次安装 / upgrade 升级或重装同版本 / rollback 回滚 / config 包比在跑的旧：只处理配置和证书
MODE=install
CUR_FROM_ENV=0
CUR_VER=$(installed_version)
if [ "$CUR_VER" = "?" ]; then
  CUR_FROM_ENV=1
  if [ -f "$SMART_ROOT/.env" ]; then
    # 程序文件坏了，或者容器和镜像都不在了：拿上次安装时记下的版本号顶上，别把新的当旧的换掉
    CUR_VER=$(echo "smart $(env_get APP_VERSION "$SMART_ROOT/.env")" | ver4 || true)
    CUR_VER=${CUR_VER:-?}
    warn "读不出现在装着的程序是哪一版，按上次安装时记下的 ${CUR_VER} 算。"
  fi
fi
if [ "$CUR_VER" = "?" ]; then
  MODE=upgrade
  if [ "$ROLLBACK_KIND" != none ]; then MODE=rollback; fi
elif [ -n "$CUR_VER" ]; then
  MODE=upgrade
  if older "$PKG_VER" "$CUR_VER"; then
    MODE=config
    if [ "$ROLLBACK_KIND" != none ]; then
      if [ "$(line_of "$PKG_VER")" != "$(line_of "$CUR_VER")" ] && [ "$ROLLBACK_KIND" != cross ]; then
        die "从 $CUR_VER 回滚到 $PKG_VER 是跨版本回滚，不能直接换程序：新版留下的任务会被旧版接着执行，可能停掉客户的机器。先照升级说明里的回滚步骤做完（停后端、按顺序跑回滚 SQL），再用 ROLLBACK=cross 重跑。现在什么都没动。"
      fi
      MODE=rollback
    fi
  elif [ "$CUR_FROM_ENV" = 1 ] && [ "$ROLLBACK_KIND" != none ]; then
    # 容器和本地镜像都不在、退回读 .env 时，.env 的旧号可能落后于在线更新过的卷内程序：
    # 明确写了 ROLLBACK 就按回滚放 .use-image，避免启起来后仍被卷内新版压住。
    if [ "$(line_of "$PKG_VER")" != "$(line_of "$CUR_VER")" ] && [ "$ROLLBACK_KIND" != cross ]; then
      die "从 $CUR_VER 回滚到 $PKG_VER 是跨版本回滚，不能直接换程序：先照升级说明里的回滚步骤做完（停后端、按顺序跑回滚 SQL），再用 ROLLBACK=cross 重跑。现在什么都没动。"
    fi
    MODE=rollback
  fi
fi
case "$MODE" in
  install)  say "首次安装 $VERSION → $SMART_ROOT" ;;
  upgrade)  say "升级：${CUR_VER} → ${VERSION}（${SMART_ROOT}）" ;;
  rollback)
    say "回滚：$CUR_VER → ${VERSION}（${SMART_ROOT}）"
    warn "只换程序，数据库不会跟着退回去。回滚后报字段对不上的错，要用升级前的备份恢复，见安装手册「升级与回滚」。" ;;
  config)
    warn "这个包是 ${VERSION}，正在跑的是 ${CUR_VER}。包更旧，程序不动，这次只处理配置和证书。"
    if [ "$PKG_DIR" != "$SELF_DIR" ]; then
      warn "想回滚到 $VERSION 的话，要明确写：sudo ROLLBACK=1 ./install.sh $1"
    else
      warn "想回滚到 $VERSION 的话，要明确写：sudo ROLLBACK=1 ./install.sh"
    fi
    [ -f "$COMPOSE_FILE" ] || die "找不到 ${COMPOSE_FILE}，没法只处理配置。请用 $CUR_VER 或更新的安装包来跑。" ;;
esac

# ---------------------------------------------------------------- 目录
# uploads/logs/templates/nats/bin/license 由后端容器以非 root 的 app 用户（uid 100 gid 101）写；
# postgres/redis 有各自的属主约定；letsencrypt/certbot-www 由 certbot（root）写、nginx（uid 101）读。
mkdir -p "$SMART_ROOT"/data/{postgres,redis,uploads,logs,templates,nats,bin,license,backups,letsencrypt,certbot-www}
chown -R 100:101 "$SMART_ROOT"/data/{uploads,logs,templates,nats,bin,license,backups} 2>/dev/null || true

# ---------------------------------------------------------------- 环境文件
cd "$SMART_ROOT"
umask 077
gen() { head -c "$1" /dev/urandom | base64 | tr -d '/+=' | head -c "$1"; }

if [ ! -f .env ]; then
  say "生成 $SMART_ROOT/.env"
  cat > .env <<ENV
# ===== 由 install.sh 首次生成；之后的安装/升级只改 APP_VERSION，其余保留 =====
DB_PASSWORD=$(gen 24)
REDIS_PASSWORD=$(gen 32)

# 宿主端口。80/443 被占用时改这里，然后 docker compose up -d
HTTP_PORT=${HTTP_PORT:-80}
HTTPS_PORT=${HTTPS_PORT:-443}

# ===== HTTPS（Let's Encrypt 自动签发）=====
# DOMAIN 必须已解析到本机公网 IP 且 80 端口可从公网访问；EMAIL 用于到期提醒。
# 任一为空 → 不启用 TLS，站点以 http 提供。填好后重跑 ./install.sh 自动签发。
# DOMAIN 同时是**授权绑定的域名**（install.sh 会同步到 backend.env 的
# APP_LICENSE_DOMAIN）：启用了授权就必须填，否则安装会中止。
DOMAIN=
EMAIL=

# ===== 前置 CDN（可选）=====
# CDN 回源节点网段，空格分隔。nginx 只对这些对端信任 X-Forwarded-For。
TRUSTED_PROXY_CIDRS=

# alpine apk 镜像源（构建运行镜像时用）。海外机器可留空
APK_MIRROR=mirrors.aliyun.com

# ===== 以下由 install.sh 维护，不要手改 =====
SMART_ROOT=$SMART_ROOT
BACKEND_BUILD_CONTEXT=$RELEASE_DIR
BACKEND_DOCKERFILE=deploy/Dockerfile.runtime
WEB_BUILD_CONTEXT=$RELEASE_DIR/deploy/web
ENV
fi
grep -q '^SMART_ROOT=' .env || printf 'SMART_ROOT=%s\n' "$SMART_ROOT" >> .env
grep -q '^BACKEND_BUILD_CONTEXT=' .env || printf 'BACKEND_BUILD_CONTEXT=%s\nBACKEND_DOCKERFILE=deploy/Dockerfile.runtime\nWEB_BUILD_CONTEXT=%s/deploy/web\n' "$RELEASE_DIR" "$RELEASE_DIR" >> .env

# ---- 授权域名 ----
# 客户已经为 TLS 在 .env 里填过一次 DOMAIN，没有理由让他在 backend.env 里
# 再填一遍 APP_LICENSE_DOMAIN —— 之前正是因为要填两遍，第二处一直空着，
# 授权退化成"只绑机器码"，同一份授权复制到别的站点照样能用。
# 这里统一从 .env 的 DOMAIN 取值，每次安装都同步过去。
DOMAIN_V=$(env_get DOMAIN .env)

if [ ! -f backend.env ]; then
  say "生成 $SMART_ROOT/backend.env（JWT/KYC 密钥已随机生成）"
  # 只有打包时同时给了授权服务器地址与授权公钥（编进二进制）才默认启用授权：
  # 启用了却没有公钥，程序会拒绝启动（pkg/license 不允许"启用但不校验"）。
  LICENSE_ENABLED=false
  if [ -n "${LICENSE_SERVER_URL:-}" ] && [ "${LICENSE_PUBLIC_KEY_BUILTIN:-0}" = 1 ]; then
    LICENSE_ENABLED=true
  fi
  # 启用授权就必须有域名：后端 setupLicense 对空域名是 fail-closed（拒绝启动）。
  # 在这里先拦下来，给一句能照着做的话，而不是让人去 docker logs 里读启动失败。
  if [ "$LICENSE_ENABLED" = true ] && [ -z "$DOMAIN_V" ]; then
    die "请先在 $SMART_ROOT/.env 里填写 DOMAIN=你的域名（授权与域名绑定，且用于签发 HTTPS 证书），然后重新运行 ./install.sh"
  fi
  cat > backend.env <<ENV
# 变量名必须与程序配置项完全一致：写错不会报错，只会静默退回默认值。
# install.sh 每次都会用 bin/envcheck 校验这个文件。
APP_PROJECT_ENV=production
APP_DATABASE_AUTO_MIGRATE=true
APP_SECURITY_SECURE_ENABLED=true
APP_SECURITY_JWT_SECRET=$(gen 48)
APP_SECURITY_JWT_ADMIN_SECRET=$(gen 48)
APP_SECURITY_REAL_KYC_ALGORITHM=AES-256-CFB
APP_SECURITY_REAL_KYC_KEY=$(gen 32)
APP_SECURITY_REAL_KYC_IV=$(gen 16)
APP_SECURITY_CORS_ENABLED=false
APP_SECURITY_RATE_LIMIT_ENABLED=true
APP_MODULE_BILLING_ENABLED=true
APP_BILLING_JOBS_ENABLED=true
APP_OBSERVABILITY_METRICS_ENABLED=false
APP_SERVER_SWAGGER_ENABLED=false

# ===== 授权与在线更新 =====
# 授权服务器地址由供应商提供；激活码在控制台「系统 → 授权」里填。
# APP_LICENSE_DOMAIN 由 install.sh 从 .env 的 DOMAIN 同步过来，不要手改。
APP_LICENSE_ENABLED=$LICENSE_ENABLED
APP_LICENSE_SERVER_URL=${LICENSE_SERVER_URL:-}
APP_LICENSE_DOMAIN=$DOMAIN_V
# 更新通道：stable / beta
APP_UPDATE_CHANNEL=stable

# ===== 支付 / 实名 / 通知 / 开通渠道：不在这里填 =====
# 全部在控制台「插件管理」里配置，保存即生效。只有第三方社交登录是环境变量：
#   APP_OAUTH_<PROVIDER>_ENABLED=true / _CLIENT_ID= / _CLIENT_SECRET=
ENV
fi
# 已有 backend.env 的升级安装：域名可能是客户这次才填的，同步过去。
# 只在 .env 里确实有 DOMAIN 时才动，避免把已填好的值清空。
if [ -n "$DOMAIN_V" ]; then
  env_set APP_LICENSE_DOMAIN "$DOMAIN_V" backend.env
fi

chmod 600 .env backend.env

say "校验 backend.env 变量名"
if [ "$MODE" = config ]; then
  # 手上的检查工具比正在跑的程序旧，新版才有的变量它不认识：只提醒，不拦
  "$PKG_DIR/bin/envcheck" "$SMART_ROOT/backend.env" ||
    warn "上面这几个变量名旧包的检查工具不认识。是 $CUR_VER 新加的就不用管，否则请核对一下拼写。"
else
  "$PKG_DIR/bin/envcheck" "$SMART_ROOT/backend.env" || die "backend.env 校验未通过，见上方输出"
fi

# ---------------------------------------------------------------- 准备镜像
# 顺序很要紧：先在旁边的 release.new 里把镜像准备好，成功了才换 release/ 目录、改 .env 里的版本号、动容器。
# 任何一步没成功就停，旧版本照常跑，不会出现「显示完成、其实没换」或者「程序一半新一半旧」。
keep_old_images() {
  local n
  for n in smart-backend smart-web; do
    docker tag "$n" "$n:before-install" >/dev/null 2>&1 || true
  done
}
# 构建成功一半时 smart-backend 这个名字已经指向新镜像：把名字还给旧镜像，免得以后随手一条 compose up 换上半套新程序
put_back() {
  local n
  for n in smart-backend smart-web; do
    docker tag "$n:before-install" "$n" >/dev/null 2>&1 || true
  done
  drop_kept
  rm -rf "$STAGE_DIR"
}
drop_kept() { docker rmi smart-backend:before-install smart-web:before-install >/dev/null 2>&1 || true; }

compose_new() {
  BACKEND_BUILD_CONTEXT=$STAGE_DIR BACKEND_DOCKERFILE=deploy/Dockerfile.runtime WEB_BUILD_CONTEXT=$STAGE_DIR/deploy/web \
    APP_VERSION=$VERSION GIT_COMMIT=${GIT_COMMIT:-} \
    docker compose -f "$STAGE_DIR/deploy/docker-compose.yml" --env-file "$SMART_ROOT/.env" "$@"
}
# 在 if 里调用，set -e 不管用：每一步都要自己 || return 1
prepare_images() {
  local i
  if [ -f "$PKG_DIR/images.tar.gz" ]; then
    say "导入离线包自带的镜像"
    gunzip -c "$PKG_DIR/images.tar.gz" | docker load || return 1
  fi
  if [ "${IMAGES_PREBUILT:-0}" = 1 ]; then
    # 离线包带的是构建好的镜像，这台机器上不再构建，也就不需要联网
    for i in smart-backend smart-web; do
      docker tag "$i:$VERSION" "$i" || return 1
      docker rmi "$i:$VERSION" >/dev/null 2>&1 || true
    done
  else
    say "构建镜像（首次或换了基础镜像时要从网上拉，几分钟）"
    compose_new build || return 1
  fi
  # 数据库、缓存这些现成的镜像：本机没有的现在就拉好，别等到换容器的时候才发现拉不到
  for i in $(compose_new config --images 2>/dev/null | sort -u); do
    docker image inspect "$i" >/dev/null 2>&1 || docker pull "$i" || return 1
  done
}

if [ "$MODE" != config ]; then
  rm -rf "$STAGE_DIR"
  # umask 022：nginx 配置要让镜像里的非 root 用户读得到。
  # 不把几百 MB 的离线镜像包 images.tar.gz 拷进 release/：导入完就用不到了，留着白占磁盘。
  ( umask 022 && mkdir -p "$STAGE_DIR" && for f in "$PKG_DIR"/* "$PKG_DIR"/.[!.]* "$PKG_DIR"/..?*; do
      [ -e "$f" ] || continue
      [ "$(basename "$f")" = images.tar.gz ] && continue
      cp -r "$f" "$STAGE_DIR"/
    done )
  # 回滚到还没有恢复脚本的旧包：把这一份带过去，回滚以后要恢复数据库时用得上
  if [ ! -f "$STAGE_DIR/restore.sh" ] && [ -f "$SELF_DIR/restore.sh" ]; then
    ( umask 022 && cp "$SELF_DIR/restore.sh" "$STAGE_DIR/restore.sh" )
  fi
  # 构建上下文只需要这些；images.tar.gz 几百 MB 不该每次都送给 docker daemon
  printf 'images.tar.gz\n*.tar.gz\n' > "$STAGE_DIR/.dockerignore"

  keep_old_images
  trap put_back EXIT
  if ! prepare_images; then
    put_back
    trap - EXIT
    warn "镜像没有准备好，原因见上面的输出。最常见的是拉不到基础镜像（国内服务器请先给 Docker 配一个能用的镜像加速地址），或者磁盘满了。"
    if [ "$MODE" = install ]; then
      die "还没有装上。处理好以后，重跑同一条命令接着装：sudo ./install.sh"
    fi
    die "没有换成 ${VERSION}。网站不受影响，$CUR_VER 还在照常运行，配置和数据都没动。处理好以后，重跑同一条命令就行。"
  fi
  trap - EXIT

  say "放置发布文件到 $RELEASE_DIR"
  rm -rf "$RELEASE_DIR" && mv "$STAGE_DIR" "$RELEASE_DIR"
  env_set APP_VERSION "$VERSION" .env
  env_set GIT_COMMIT "${GIT_COMMIT:-}" .env

  # 告诉容器入口脚本用哪一份程序（见 deploy/docker-entrypoint.sh）：
  # 回滚要明说「以镜像为准」，不然它看到 data/bin 里的程序更新，会继续用新的；
  # 后台回滚留下的标记这时作废，不然它会守着卷里那份旧的，升级换不上去。
  rm -f "$BIN_DIR/.keep-rollback"
  if [ "$MODE" = rollback ]; then
    : > "$BIN_DIR/.use-image"
    chown 100:101 "$BIN_DIR/.use-image" 2>/dev/null || true
  fi
fi

# ---------------------------------------------------------------- 启动
say "启动"
# web 依赖 backend 健康；首次启动要建库迁移，可能超过 compose 的等待。
# 这里不让 up 的等待失败终止安装：自己等健康，之后再 up 一次把 web 拉起来。
compose up -d || true

say "等待后端就绪"
not_ready() {
  docker logs smart-backend --tail 40 >&2 || true
  if [ "$MODE" = upgrade ] && [ "$CUR_VER" != "?" ]; then
    warn "要先恢复服务的话，用 $CUR_VER 的安装包回滚，见安装手册「升级与回滚」。"
  fi
  die "后端未在 300 秒内就绪，见上方日志"
}
backend_ready || not_ready
compose up -d || die "后端已经起来了，但有别的容器没起来，原因见上方输出。处理好以后重跑同一条命令。"

# 核对真正在跑的是哪一版，不看 .env、也不看镜像标签。
RUN_VER=$(running_version)
if [ "$MODE" != config ]; then
  if [ "$RUN_VER" != "$PKG_VER" ]; then
    # 镜像和上次一样时 up 不会重建容器，入口脚本没机会重新选程序：重启一次再看
    docker restart smart-backend >/dev/null
    backend_ready || not_ready
    RUN_VER=$(running_version)
  fi
  rm -f "$BIN_DIR/.use-image"
  if [ "$RUN_VER" != "$PKG_VER" ]; then
    docker logs smart-backend 2>&1 | grep '\[entrypoint\]' | tail -3 >&2 || true
    die "没有换成功：要装的是 ${VERSION}，正在跑的还是 ${RUN_VER}。网站能访问，但不要当成已经装好。把上面几行发给供应商。"
  fi
  drop_kept
fi
web_ready || { docker logs smart-web --tail 40 >&2 || true; die "后端是好的，但网页入口（smart-web）没起来，见上方日志"; }

# ---------------------------------------------------------------- 首次初始化
# 后端第一次启动、发现库里一个管理员都没有时，自己会把权限和超管建好，密码只打在容器日志里，夹在上万行建表输出中间。
# 所以这里不能再指望 seed 打印密码（它看到的是「账号已存在」），改成：确认这个超管从没有人登录过、
# 还挂着「初始密码」标记，就在最后给它换一个新密码并显示出来。只要有人用过，一律不碰。
NEW_ADMIN=0
admin_state() {
  psql_q "SELECT CASE WHEN count(*) = 0 THEN 'none'
    WHEN count(*) = 1 AND bool_and(username = 'admin' AND last_login_at IS NULL
      AND COALESCE(extra ->> 'must_change_password', '') = 'true') THEN 'fresh'
    ELSE 'used' END FROM admins WHERE deleted = false" || echo unknown
}
if [ ! -f .seeded ] || [ "${SEED:-0}" = 1 ]; then
  STATE=$(admin_state)
  BEFORE_STATE=$STATE
  if [ "$STATE" = none ] || [ "${SEED:-0}" = 1 ]; then
    say "初始化空系统（超管账号、菜单权限）"
    SEED_OUT=$(compose exec -T backend /app/seed --minimal --i-know 2>&1) || { printf '%s\n' "$SEED_OUT" >&2; die "初始化失败，见上方输出"; }
    STATE=$(admin_state)
  fi
  case "$STATE" in
    fresh)
      # 首装（尚无 .seeded）或管理员表原本为空由本次 SEED=1 补建：展示一次性初始密码
      if [ ! -f .seeded ] || [ "$BEFORE_STATE" = none ]; then NEW_ADMIN=1; fi ;;
    used)  touch .seeded; say "库里本来就有管理员账号，密码没有动过，用原来的登录。" ;;
    *)     warn "没能确认管理员账号的状态。登不进去时在这台服务器上执行：docker exec smart-backend /app/storage/bin/server admin reset-password" ;;
  esac
fi

# ---------------------------------------------------------------- TLS
EMAIL_V=$(env_get EMAIL .env)
HTTP_PORT_V=$(env_get HTTP_PORT .env)
if [ -n "$DOMAIN_V" ] && [ -n "$EMAIL_V" ]; then
  LIVE="$SMART_ROOT/data/letsencrypt/live/$DOMAIN_V"
  if [ -s "$LIVE/fullchain.pem" ]; then
    say "证书已存在（${DOMAIN_V}），续期由 certbot 容器负责"
  else
    say "首次签发证书 $DOMAIN_V"
    # 和续期容器用同一个镜像，版本只在编排文件里写一处
    CERTBOT_IMAGE=$(compose config --images 2>/dev/null | grep '^certbot/certbot' | head -1 || true)
    [ -n "$CERTBOT_IMAGE" ] || die "编排文件里找不到 certbot 镜像：$COMPOSE_FILE"
    if docker run --rm \
        -v "$SMART_ROOT/data/letsencrypt:/etc/letsencrypt" \
        -v "$SMART_ROOT/data/certbot-www:/var/www/certbot" \
        "$CERTBOT_IMAGE" certonly --webroot -w /var/www/certbot \
        -d "$DOMAIN_V" --email "$EMAIL_V" --agree-tos --no-eff-email --non-interactive; then
      docker run --rm --entrypoint sh -v "$SMART_ROOT/data/letsencrypt:/etc/letsencrypt" "$CERTBOT_IMAGE" -c \
        'chown -R 101:101 /etc/letsencrypt/live /etc/letsencrypt/archive && chmod -R u=rwX,g=,o= /etc/letsencrypt/live /etc/letsencrypt/archive'
      compose restart web
    else
      warn "证书签发失败（域名未解析到本机 / 80 端口不通 / 频率限制）。站点仍以 http 可用，修好后重跑本脚本。"
    fi
  fi
fi

# 管理端登录入口码：登录接口藏在 /console/e/<入口码> 后面（不带码的请求一律 404，
# 扫描器看不到后台）。程序首次启动生成并存在数据库里，这里读出来告诉安装的人。
ENTRY_CODE=$(psql_q "SELECT value FROM config WHERE key='admin.entry_code' AND deleted_at IS NULL" | tr -d '[:space:]' || true)

echo
case "$MODE" in
  config)   say "配置和证书处理完了。程序没有换，正在跑的还是 ${RUN_VER}。" ;;
  rollback) say "已回滚，正在跑的是 ${RUN_VER}（原来是 ${CUR_VER}）。" ;;
  *)        say "完成，正在跑的是 ${RUN_VER}。" ;;
esac
if [ -n "$DOMAIN_V" ] && [ -s "$SMART_ROOT/data/letsencrypt/live/$DOMAIN_V/fullchain.pem" ]; then
  BASE="https://$DOMAIN_V"
else
  port_suffix=""; [ "${HTTP_PORT_V:-80}" != 80 ] && port_suffix=":$HTTP_PORT_V"
  BASE="http://<服务器IP>$port_suffix"
fi
echo "   官网:       $BASE/"
echo "   管理端登录: $BASE/console/e/${ENTRY_CODE:-<入口码见后台日志>}   ← 只有带入口码的地址能打开登录页，请保存"
echo "   用户端:     $BASE/console/"
echo "   配置:   $SMART_ROOT/.env（端口/域名）  $SMART_ROOT/backend.env（授权服务器等）"
echo "   日志:   docker logs -f smart-backend"
echo "   升级:   解开新版本安装包再跑一次 ./install.sh；或在控制台「系统 → 在线更新」一键升级"
echo "   回滚:   在旧版本的包里跑 sudo ROLLBACK=1 ./install.sh，先看安装手册「升级与回滚」"
echo "   恢复备份: sudo $RELEASE_DIR/restore.sh <备份文件>"
echo "   忘了管理员密码: docker exec smart-backend /app/storage/bin/server admin reset-password"

if [ "$NEW_ADMIN" = 1 ]; then
  echo
  say "管理员账号 admin 的初始密码如下，登录地址是上面的「管理端登录」"
  if docker exec smart-backend /app/storage/bin/server admin reset-password; then
    touch .seeded
    warn "这段密码只显示这一次，脚本不会存下来，请现在就记好。容器日志里首次启动打印的那一段已经作废。"
  else
    warn "没能生成密码。请在这台服务器上执行：docker exec smart-backend /app/storage/bin/server admin reset-password"
  fi
fi

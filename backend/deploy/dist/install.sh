#!/usr/bin/env bash
# 紫薇 IDC 业务管理系统离线安装 / 升级脚本（随 make dist 产出的安装包分发）。
#
#   tar xzf smart-<版本>-linux-amd64.tar.gz
#   cd smart-<版本>-linux-amd64
#   sudo ./install.sh
#
# 同一台机器重复执行是安全的：口令与密钥只在首次生成，之后保留；
# 换新版本的包再跑一次就是升级（数据库自动迁移，数据目录不动）。
#
# 可选环境变量：
#   SMART_ROOT=/opt/smart      安装目录（数据、配置、镜像构建上下文都在这下面）
#   HTTP_PORT=80 HTTPS_PORT=443  宿主端口（只在首次生成 .env 时写入，之后改 .env）
#   SEED=1                     强制重跑初始化（首次安装会自动跑）
#
# 需要：Linux x86_64、docker（含 compose 插件）、root。
set -euo pipefail

SMART_ROOT=${SMART_ROOT:-/opt/smart}
PKG_DIR=$(cd "$(dirname "$0")" && pwd)
RELEASE_DIR=$SMART_ROOT/release
COMPOSE_FILE=$RELEASE_DIR/deploy/docker-compose.yml
# shellcheck disable=SC1091
. "$PKG_DIR/dist.conf"

say()  { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m!!\033[0m %s\n' "$*" >&2; exit 1; }

# ---------------------------------------------------------------- 前置检查
[ "$(uname -s)/$(uname -m)" = "Linux/x86_64" ] || die "只支持 Linux x86_64，当前 $(uname -s)/$(uname -m)"
command -v docker >/dev/null || die "未安装 docker：https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || die "docker compose 插件不可用（需要 docker compose v2）"
docker info >/dev/null 2>&1 || die "docker 守护进程未运行或当前用户无权限"
[ -x "$PKG_DIR/bin/server" ] || die "安装包不完整：缺少 bin/server"
if [ "$(id -u)" != 0 ]; then
  warn "不是 root：数据目录属主无法设置为容器内用户（uid 100），上传/日志可能写不进去。建议 sudo 执行。"
fi

say "紫薇 IDC 业务管理系统 $VERSION → $SMART_ROOT"

# ---------------------------------------------------------------- 目录
# uploads/logs/templates/nats/bin/license 由后端容器以非 root 的 app 用户（uid 100 gid 101）写；
# postgres/redis 有各自的属主约定；letsencrypt/certbot-www 由 certbot（root）写、nginx（uid 101）读。
mkdir -p "$SMART_ROOT"/data/{postgres,redis,uploads,logs,templates,nats,bin,license,backups,letsencrypt,certbot-www}
chown -R 100:101 "$SMART_ROOT"/data/{uploads,logs,templates,nats,bin,license,backups} 2>/dev/null || true

# ---------------------------------------------------------------- 放置发布文件
say "放置发布文件到 $RELEASE_DIR"
rm -rf "$RELEASE_DIR.new"
mkdir -p "$RELEASE_DIR.new"
cp -r "$PKG_DIR"/. "$RELEASE_DIR.new"/
rm -rf "$RELEASE_DIR" && mv "$RELEASE_DIR.new" "$RELEASE_DIR"
# 构建上下文只需要这些；images.tar.gz 几百 MB 不该每次都送给 docker daemon
cat > "$RELEASE_DIR/.dockerignore" <<'IGN'
images.tar.gz
*.tar.gz
IGN

# ---------------------------------------------------------------- 离线镜像
if [ -f "$RELEASE_DIR/images.tar.gz" ]; then
  say "导入基础镜像（离线包自带）"
  gunzip -c "$RELEASE_DIR/images.tar.gz" | docker load
fi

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
APP_VERSION=$VERSION
GIT_COMMIT=$GIT_COMMIT
ENV
fi
# 每次安装都刷新版本号与构建上下文（升级包路径不变，但版本号变了）
sed -i "s|^APP_VERSION=.*|APP_VERSION=$VERSION|; s|^GIT_COMMIT=.*|GIT_COMMIT=$GIT_COMMIT|" .env
grep -q '^SMART_ROOT=' .env || printf 'SMART_ROOT=%s\n' "$SMART_ROOT" >> .env
grep -q '^BACKEND_BUILD_CONTEXT=' .env || printf 'BACKEND_BUILD_CONTEXT=%s\nBACKEND_DOCKERFILE=deploy/Dockerfile.runtime\nWEB_BUILD_CONTEXT=%s/deploy/web\n' "$RELEASE_DIR" "$RELEASE_DIR" >> .env

# ---- 授权域名 ----
# 客户已经为 TLS 在 .env 里填过一次 DOMAIN，没有理由让他在 backend.env 里
# 再填一遍 APP_LICENSE_DOMAIN —— 之前正是因为要填两遍，第二处一直空着，
# 授权退化成"只绑机器码"，同一份授权复制到别的站点照样能用。
# 这里统一从 .env 的 DOMAIN 取值，每次安装都同步过去。
DOMAIN_V="$(grep -E '^DOMAIN=' .env | tail -1 | cut -d= -f2- | tr -d '"\r ')"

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
# 超管角色 ID 由首次初始化打印，填进来可让该角色绕过细粒度权限校验（留空亦可用）
# APP_SECURITY_SUPER_ADMIN_ROLE_ID=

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
  if grep -q '^APP_LICENSE_DOMAIN=' backend.env; then
    sed -i "s|^APP_LICENSE_DOMAIN=.*|APP_LICENSE_DOMAIN=$DOMAIN_V|" backend.env
  else
    printf 'APP_LICENSE_DOMAIN=%s\n' "$DOMAIN_V" >> backend.env
  fi
fi

chmod 600 .env backend.env

say "校验 backend.env 变量名"
"$RELEASE_DIR/bin/envcheck" "$SMART_ROOT/backend.env" || die "backend.env 校验未通过，见上方输出"

# ---------------------------------------------------------------- 构建并启动
COMPOSE="docker compose -f $COMPOSE_FILE --env-file $SMART_ROOT/.env"
say "构建镜像并启动（首次要拉基础镜像，几分钟）"
# web 依赖 backend 健康；首次启动要建库迁移，可能超过 compose 的等待。
# 这里不让 up 的等待失败终止安装：自己等健康，之后再 up 一次把 web 拉起来。
$COMPOSE up -d --build || true

say "等待后端就绪"
ok=0
for _ in $(seq 1 150); do
  if docker exec smart-backend wget -qO- http://127.0.0.1:8848/health >/dev/null 2>&1; then ok=1; break; fi
  sleep 2
done
if [ "$ok" != 1 ]; then
  docker logs smart-backend --tail 40 >&2 || true
  die "后端未在 300 秒内就绪，见上方日志"
fi
$COMPOSE up -d

# ---------------------------------------------------------------- 首次初始化
if [ ! -f "$SMART_ROOT/.seeded" ] || [ "${SEED:-0}" = 1 ]; then
  say "初始化空系统（超管账号、菜单权限）"
  $COMPOSE exec backend /app/seed --minimal --i-know
  touch "$SMART_ROOT/.seeded"
  warn "上面的管理端密码只显示这一次，请立即保存。"
fi

# ---------------------------------------------------------------- TLS
EMAIL_V="$(grep -E '^EMAIL=' .env | tail -1 | cut -d= -f2- | tr -d '"\r ')"
HTTP_PORT_V="$(grep -E '^HTTP_PORT=' .env | tail -1 | cut -d= -f2- | tr -d '"\r ')"
if [ -n "$DOMAIN_V" ] && [ -n "$EMAIL_V" ]; then
  LIVE="$SMART_ROOT/data/letsencrypt/live/$DOMAIN_V"
  if [ -s "$LIVE/fullchain.pem" ]; then
    say "证书已存在（${DOMAIN_V}），续期由 certbot 容器负责"
  else
    say "首次签发证书 $DOMAIN_V"
    if docker run --rm \
        -v "$SMART_ROOT/data/letsencrypt:/etc/letsencrypt" \
        -v "$SMART_ROOT/data/certbot-www:/var/www/certbot" \
        certbot/certbot certonly --webroot -w /var/www/certbot \
        -d "$DOMAIN_V" --email "$EMAIL_V" --agree-tos --no-eff-email --non-interactive; then
      docker run --rm -v "$SMART_ROOT/data/letsencrypt:/etc/letsencrypt" alpine:3.20 sh -c \
        'chown -R 101:101 /etc/letsencrypt/live /etc/letsencrypt/archive && chmod -R u=rwX,g=,o= /etc/letsencrypt/live /etc/letsencrypt/archive'
      $COMPOSE restart web
    else
      warn "证书签发失败（域名未解析到本机 / 80 端口不通 / 频率限制）。站点仍以 http 可用，修好后重跑本脚本。"
    fi
  fi
fi

# 管理端登录入口码：登录接口藏在 /console/e/<入口码> 后面（不带码的请求一律 404，
# 扫描器看不到后台）。程序首次启动生成并存在数据库里，这里读出来告诉安装的人。
ENTRY_CODE="$(docker exec smart-postgres psql -U backend -d backend_template -tAc \
  "SELECT value FROM config WHERE key='admin.entry_code' AND deleted_at IS NULL" 2>/dev/null | tr -d '[:space:]')"

echo
say "完成。"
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

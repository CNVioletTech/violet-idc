#!/bin/sh
# 后端容器入口：让"在线更新"在容器里也能落地。
#
# 问题：pkg/selfupdate 的 Apply 是"下载新二进制 → 原子替换自己 → 重启"。
# 而镜像里 /app/server 是 root 属主、进程以 app 用户跑，替换必然失败；
# 就算能替换，容器一重建又回到镜像版本。
#
# 做法：真正运行的二进制放在卷 /app/storage/bin/server（宿主 /opt/smart/data/bin）。
#   - 卷里没有 → 从镜像拷一份；
#   - 卷里有且比镜像**新**（在线更新过）→ 用卷里的，镜像的那份只是回滚底座；
#   - 镜像比卷里的新（重新 --build 部署了新版本）→ 用镜像的覆盖卷；
#   - 同版本号但内容不同（没改 APP_VERSION 就重部署）→ 以镜像为准。
# 版本用 `server --version` 输出的语义化版本比较；dev/解析失败视为 0.0.0。
# 2.6.3.0 起只有一个版本，不再有「卷里是在线切换来的商业版、镜像是社区版」这种要特殊照顾的情况，
# 选哪份只看版本号和内容。
#
# 上面这套"按版本号选"有一个真实咬过人的缺口：**镜像的版本号来自
# /opt/smart/.env 的 APP_VERSION，而它是首次部署写下的占位，谁也不会想起去改**。
# 于是线上在线更新到 1.9.2 之后，再用 remote-deploy.sh 推新代码，镜像仍自报 1.0.1，
# 判定"镜像不比卷新"→ 继续跑卷里的旧二进制：**推上去的代码不生效**，
# 而现场只有下面那行 "使用卷里的二进制" 的日志，没人会往这上面想。
#
# 所以给"我就是要用镜像这份"留两个出口：
#
#   $BIN_DIR/.use-image   一次性标记文件，装完即删。remote-deploy.sh 每次部署都放一个，
#                         正是它要表达的意思——源码部署 = 以我这次构建的为准。
#                         install.sh 回滚（ROLLBACK=1）时也放，旧镜像才压得过卷里的新程序。
#   APP_FORCE_IMAGE_BIN=1 环境变量，**每次启动都强制**。等于关掉在线更新的落地
#                         （更新完的二进制在下次重启时会被镜像覆盖回去），
#                         排障时临时用，不要长期留在 .env 里。
#
# 反过来还有「我就是要用卷里这份旧的」：后台「在线更新 › 回滚到上一版本」把卷里的换回旧版，
# 镜像要是比它新，按版本号选就会一重启又盖回新版。所以回滚时程序会放一个标记（pkg/selfupdate 的 KeepRollback）：
#
#   $BIN_DIR/.keep-rollback   内容是回滚那一刻镜像里那份程序的 sha256。镜像还是那一份就继续用卷里的；
#                             镜像换过了（又装了新的安装包）标记作废，照常按版本号选。
#                             卷里的程序坏了（读不出版本号）也不认，用镜像里的顶上。
#
# 更新后的重启：selfupdate 换完文件后进程自行退出（APP_UPDATE_AUTO_RESTART=true），
# compose 的 restart: unless-stopped 把容器拉起来，再次经过这里 → 用卷里的新二进制。
set -eu

IMAGE_BIN=/app/server
BIN_DIR=${APP_BIN_DIR:-/app/storage/bin}
RUN_BIN=$BIN_DIR/server

# version_of 打印二进制自报的版本号（"smart 2.6.3.0 (abc)" → 2.6.3.0；2.6.2.0 及以前的社区版是
# "smart 2.5.0.0 社区版 (abc)"，同样取第二段），失败打印 0.0.0.0。
# 2.4.0.0 起版本号是四段；三段的老版本按第四段为 0 处理。
# grep 一行都没匹配上时返回 1：set -e 下不加 || true 会让 version_of 当场退出、走不到兜底，
# 外面的 img=$(version_of …) 跟着失败，整个入口脚本退出，容器起不来（2.6.3.1）。
version_of() {
    v=$("$1" --version 2>/dev/null | awk '{print $2}' | sed 's/^v//; s/[-+].*$//' | grep -E '^[0-9]+\.[0-9]+\.[0-9]+(\.[0-9]+)?$' || true)
    [ -n "$v" ] || { echo 0.0.0.0; return; }
    case "$v" in *.*.*.*) echo "$v" ;; *) echo "$v.0" ;; esac
}

# newer A B：A 比 B 新返回 0
newer() {
    [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n -k3,3n -k4,4n | tail -1)" = "$1" ]
}

install_from_image() {
    cp "$IMAGE_BIN" "$RUN_BIN.tmp" && chmod 755 "$RUN_BIN.tmp" && mv "$RUN_BIN.tmp" "$RUN_BIN"
}

# kept_by_rollback：后台回滚过、镜像还是当时那份、卷里的程序也是好的，返回 0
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
    # 一次性：装完就把标记删掉，之后恢复按版本号比较，
    # 否则每次重启都覆盖，在线更新永远落不了地。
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

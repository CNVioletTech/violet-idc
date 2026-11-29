#!/bin/sh
# web 容器入口：按"证书在不在"渲染配置，再起 nginx。
#
# 解决的是首次部署的鸡生蛋问题：Let's Encrypt 签发前要先能访问
# http://<域名>/.well-known/acme-challenge/，也就是**必须先有一个跑起来的
# nginx**；而 nginx 配置里一旦写死 ssl_certificate 指向还不存在的文件，
# 启动就直接失败。于是：没证书就只起 80（完整站点），有证书才加 443 并把
# 80 改成跳转。任何情况下 nginx 都能起来，这是硬要求 —— 起不来就没有
# 校验通道，也就永远签不出证书。
#
# 另一半问题是**时序**：证书是在 nginx 启动之后才签发出来的，续期则发生在
# 60~90 天后。所以下面还挂了一个后台循环，定期重渲染并在配置变化时 reload，
# 不需要人工重启容器。
set -eu

SNIPPETS=/etc/nginx/snippets
TEMPLATE=$SNIPPETS/tls-server.tmpl
TLS_CONF=/etc/nginx/conf.d/tls.conf
HTTP_MODE=$SNIPPETS/http-mode.conf
# 可选的第二个站点（授权服务器）：AUTH_DOMAIN 非空时渲染，见 render_auth。
AUTH_CONF=/etc/nginx/conf.d/auth.conf
# 授权服务器的附属域名（裸域跳转、换域名后的旧域名），见 render_auth_extra。
AUTH_EXTRA_CONF=/etc/nginx/conf.d/auth-extra.conf
# 可选的第三个站点（PVE 云平台）：PVE_DOMAIN 非空时渲染，整站反代到 PVE_UPSTREAM
# （宿主机上的 pve-cloud master，如 192.0.2.10:8090），含 WebSocket（VNC/SSH）。
PVE_CONF=/etc/nginx/conf.d/pve.conf
# 可选的第四个站点（紫薇反作弊 ace）：ACE_DOMAIN 非空时渲染，整站反代到 ACE_UPSTREAM
# （ace 项目的 ace-web 容器，join 了 smart_default 网络，默认 ace-web:80）。
ACE_CONF=/etc/nginx/conf.d/ace.conf
# 可选的第五个站点（紫薇电竞陪练平台系统的演示环境）：COMPANION_DOMAIN 非空时渲染，整站反代到
# COMPANION_UPSTREAM（宿主机上演示环境自己的 nginx，如 192.0.2.10:2080；那边再分发静态页和后端）。
COMPANION_CONF=/etc/nginx/conf.d/companion.conf

# any_tls_ready：三个站点里任一有证书 → 8443 归 TLS server，不能再明文监听。
any_tls_ready() {
    tls_ready "${DOMAIN:-}" || tls_ready "${AUTH_DOMAIN:-}" || tls_ready "${PVE_DOMAIN:-}" || tls_ready "${ACE_DOMAIN:-}" || tls_ready "${COMPANION_DOMAIN:-}"
}

# render 按当前证书状态生成 http-mode.conf 与 tls.conf。
# 有变化返回 0，无变化返回 1（调用方据此决定要不要 reload）。
render() {
    tmp_mode=$(mktemp)
    tmp_tls=$(mktemp)

    if tls_ready "${DOMAIN:-}"; then
        # 80：非 CDN-https 的请求 301 到 https；CDN 以 80 回源且声明 https 的
        # 请求照常服务（见 realip.conf 里 $need_redirect 的注释）。server 级 `if`
        # 配 return 是 nginx 明确支持的用法；/healthz 与 ACME 已在 map 里豁免。
        cat > "$tmp_mode" <<'EOF'
if ($need_redirect) {
    return 301 https://$host$request_uri;
}
include /etc/nginx/snippets/site.conf;
EOF
        sed "s|__DOMAIN__|${DOMAIN}|g" "$TEMPLATE" > "$tmp_tls"
    else
        # 没证书：80 就是完整站点。此时 tls.conf 必须**不存在**，
        # 留着一个指向不存在证书的 server 会让 nginx 起不来。
        #
        # 两个域名都没证书时，8443（宿主 443）也以**明文** http 提供同一站点。
        # 前置 CDN 把回源端口配成 443 而回源协议配成 http 时（实测就是这样），
        # 它会往 443 发明文请求；443 不监听它就直接 502，并不会退回 80。
        # 有任一证书时 8443 归 TLS server 所有，同一端口不能既明文又 ssl。
        {
            # default_server 不能省：第二站点（auth.conf）也监听 8443，而 conf.d
            # 按字母序加载、auth.conf 排在 default.conf 前面 —— 不标默认的话
            # 8443 上 Host 不匹配任何 server_name 的请求（含主站域名本身，
            # 因为主站 server_name 是 _）全部落到授权服务器上。
            if ! tls_ready "${AUTH_DOMAIN:-}" && ! tls_ready "${PVE_DOMAIN:-}" && ! tls_ready "${ACE_DOMAIN:-}" && ! tls_ready "${COMPANION_DOMAIN:-}"; then
                echo "listen 8443 default_server;"
            fi
            echo "include $SNIPPETS/site.conf;"
        } > "$tmp_mode"
        : > "$tmp_tls"
    fi

    changed=1
    if ! cmp -s "$tmp_mode" "$HTTP_MODE"; then
        mv "$tmp_mode" "$HTTP_MODE"
        changed=0
    else
        rm -f "$tmp_mode"
    fi
    if [ -s "$tmp_tls" ]; then
        if ! cmp -s "$tmp_tls" "$TLS_CONF"; then
            mv "$tmp_tls" "$TLS_CONF"
            changed=0
        else
            rm -f "$tmp_tls"
        fi
    else
        rm -f "$tmp_tls"
        if [ -f "$TLS_CONF" ]; then
            rm -f "$TLS_CONF"
            changed=0
        fi
    fi
    if render_auth; then
        changed=0
    fi
    if render_auth_extra; then
        changed=0
    fi
    if render_pve; then
        changed=0
    fi
    if render_ace; then
        changed=0
    fi
    if render_companion; then
        changed=0
    fi
    return $changed
}

# render_auth 渲染 AUTH_DOMAIN 对应的站点：一个独立的 server_name，整站
# 反代到 AUTH_UPSTREAM（授权服务器容器）。与主站共用同一对 80/443 监听，
# 靠 server_name 区分；证书按域名各签各的，所以"主站有证书、这边还没有"
# 是允许的中间状态 —— 这边就先以 http 反代，证书到位后自动切 https。
#
# 有变化返回 0，无变化返回 1（含"AUTH_DOMAIN 为空且文件本来就不存在"）。
render_auth() {
    render_site "$AUTH_CONF" "${AUTH_DOMAIN:-}" "${AUTH_UPSTREAM:-auth:8080}" auth_upstream auth_proxy_block
}

# render_auth_extra 渲染授权服务器的附属域名，两类：
#
#   AUTH_REDIRECT_DOMAINS  整站 301 到 https://$AUTH_DOMAIN（如裸域 example.com → www）。
#   AUTH_LEGACY_DOMAINS    换域名之前的旧地址（如 auth.old-example.com）。页面照样 301 到新域名，
#                          但 /v1/ 与 /dl/ **继续反代、不跳转**：已装机的 Smart / PVE 把授权服务器
#                          地址写在自己的配置文件里，授权回连、在线更新、插件市场、下载更新包都还打到
#                          旧域名上；支付渠道对下单时给出的回调地址也会一直重试。301 对这些请求没用 ——
#                          Go 的 http 客户端跟 301 会把 POST 改成 GET，回连直接失败。
#
# 都是空格分隔、可以写多个；AUTH_DOMAIN 为空时一概不渲染（没有跳转目标）。
# 证书同样按域名各查各的：有就加一个 443 server，没有就只走 80/明文。
# 有变化返回 0，无变化返回 1。
render_auth_extra() {
    tmp=$(mktemp)
    if [ -n "${AUTH_DOMAIN:-}" ] && [ -n "${AUTH_UPSTREAM:-auth:8080}" ]; then
        for xdom in ${AUTH_REDIRECT_DOMAINS:-}; do auth_extra_site "$xdom" redirect; done
        for xdom in ${AUTH_LEGACY_DOMAINS:-}; do auth_extra_site "$xdom" legacy; done
    fi > "$tmp"
    if [ ! -s "$tmp" ]; then
        rm -f "$tmp"
        if [ -f "$AUTH_EXTRA_CONF" ]; then
            rm -f "$AUTH_EXTRA_CONF"
            return 0
        fi
        return 1
    fi
    if cmp -s "$tmp" "$AUTH_EXTRA_CONF"; then
        rm -f "$tmp"
        return 1
    fi
    mv "$tmp" "$AUTH_EXTRA_CONF"
    return 0
}

# auth_extra_site <域名> <redirect|legacy>，输出该域名的 80（及有证书时的 443）server。
# 变量名故意不用 d/tls：sh 没有局部变量，tls_ready 会改写全局的 d
# （any_tls_ready 调完 d 就成了主站域名，整段 server_name 全写错）。
auth_extra_site() {
    xd=$1; xmode=$2
    for xtls in 0 1; do
        if [ "$xtls" = 1 ] && ! tls_ready "$xd"; then
            continue
        fi
        echo "server {"
        if [ "$xtls" = 0 ]; then
            echo "    listen 8080;"
            # 所有站点都没证书时 8443 也明文服务，理由见 render 里的同名注释。
            if ! any_tls_ready; then
                echo "    listen 8443;"
            fi
        else
            echo "    listen 8443 ssl;"
            echo "    http2 on;"
            echo "    ssl_certificate     /etc/letsencrypt/live/$xd/fullchain.pem;"
            echo "    ssl_certificate_key /etc/letsencrypt/live/$xd/privkey.pem;"
            echo "    ssl_protocols TLSv1.2 TLSv1.3;"
            echo "    ssl_prefer_server_ciphers off;"
            echo "    ssl_session_cache shared:SSL:10m;"
            echo "    ssl_session_timeout 1d;"
            echo "    ssl_session_tickets off;"
        fi
        echo "    server_name $xd;"
        echo "    location = /healthz { access_log off; add_header Content-Type text/plain; return 200 \"ok\\n\"; }"
        echo "    location ^~ /.well-known/acme-challenge/ { root /var/www/certbot; default_type \"text/plain\"; access_log off; }"
        if [ "$xmode" = legacy ]; then
            # 与改名前一样：有证书时 80 上非 CDN-https 的请求先升到 https（仍是旧域名，接口照常可用）。
            if [ "$xtls" = 0 ] && tls_ready "$xd"; then
                echo "    if (\$need_redirect) { return 301 https://\$host\$request_uri; }"
            fi
            echo "    client_max_body_size 4g;"
            echo "    proxy_request_buffering off;"
            auth_proxy_location "^~ /v1/"
            auth_proxy_location "^~ /dl/"
        fi
        echo "    location / { return 301 https://$AUTH_DOMAIN\$request_uri; }"
        echo "}"
    done
}

render_pve() {
    render_site "$PVE_CONF" "${PVE_DOMAIN:-}" "${PVE_UPSTREAM:-}" pve_upstream pve_proxy_block
}

render_ace() {
    render_site "$ACE_CONF" "${ACE_DOMAIN:-}" "${ACE_UPSTREAM:-ace-web:80}" ace_upstream ace_proxy_block
}

render_companion() {
    render_site "$COMPANION_CONF" "${COMPANION_DOMAIN:-}" "${COMPANION_UPSTREAM:-}" companion_upstream companion_proxy_block
}

# render_site <conf 文件> <域名> <上游> <map 变量名> <反代块函数>
# 一个独立 server_name 的整站反代，与主站共用 80/443 监听；证书按域名各签各的，
# "主站有证书、这边还没有"是允许的中间状态：先 http 反代，证书到位后自动切 https。
# 有变化返回 0，无变化返回 1（含"域名为空且文件本来就不存在"）。
render_site() {
    conf=$1; domain=$2; up=$3; var=$4; blockfn=$5
    if [ -z "$domain" ] || [ -z "$up" ]; then
        if [ -f "$conf" ]; then
            rm -f "$conf"
            return 0
        fi
        return 1
    fi
    tmp=$(mktemp)
    {
        # map 放在 http 上下文（conf.d/*.conf 正是被 include 到 http 里的）。
        # 用变量的理由与 default.conf 里的 $smart_backend 一样：上游晚起/重建换 IP
        # 时 nginx 不会起不来 / 不会一直 502。
        echo "map \$host \$$var { default \"$up\"; }"
        if [ "$var" = pve_upstream ]; then
            echo "map \$http_upgrade \$pve_connection_upgrade { default upgrade; '' close; }"
        fi
        echo "server {"
        echo "    listen 8080;"
        # 所有站点都没证书时 8443 也明文服务，理由见 render 里的同名注释。
        if ! any_tls_ready; then
            echo "    listen 8443;"
        fi
        echo "    server_name $domain;"
        echo "    location = /healthz { access_log off; add_header Content-Type text/plain; return 200 \"ok\\n\"; }"
        echo "    location ^~ /.well-known/acme-challenge/ { root /var/www/certbot; default_type \"text/plain\"; access_log off; }"
        if tls_ready "$domain"; then
            echo "    if (\$need_redirect) { return 301 https://\$host\$request_uri; }"
        fi
        "$blockfn"
        echo "}"
        if tls_ready "$domain"; then
            echo "server {"
            echo "    listen 8443 ssl;"
            echo "    http2 on;"
            echo "    server_name $domain;"
            echo "    ssl_certificate     /etc/letsencrypt/live/$domain/fullchain.pem;"
            echo "    ssl_certificate_key /etc/letsencrypt/live/$domain/privkey.pem;"
            echo "    ssl_protocols TLSv1.2 TLSv1.3;"
            echo "    ssl_prefer_server_ciphers off;"
            echo "    ssl_session_cache shared:SSL:10m;"
            echo "    ssl_session_timeout 1d;"
            echo "    ssl_session_tickets off;"
            echo "    location = /healthz { access_log off; add_header Content-Type text/plain; return 200 \"ok\\n\"; }"
            echo "    location ^~ /.well-known/acme-challenge/ { root /var/www/certbot; default_type \"text/plain\"; access_log off; }"
            echo "    add_header Strict-Transport-Security \"max-age=31536000\" always;"
            "$blockfn"
            echo "}"
        fi
    } > "$tmp"
    if cmp -s "$tmp" "$conf"; then
        rm -f "$tmp"
        return 1
    fi
    mv "$tmp" "$conf"
    return 0
}

# 紫薇反作弊整站反代：检测客户端的证据分片最大 8MB，审核员上传的人工附件最大 50MB。
# X-Real-IP 必须带上：ace-web 只信任内网来的这个头，拿它记玩家与接入方的来源 IP。
ace_proxy_block() {
    cat <<'ACEBLOCK'
    client_max_body_size 64m;
    proxy_request_buffering off;
    location / {
        proxy_pass http://$ace_upstream;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $client_scheme;
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
ACEBLOCK
}

# 陪练平台演示环境整站反代：在线客服、聊天是长轮询（最长约 2 分钟），考核录屏、安装包上传要放大请求体。
# X-Real-IP / X-Forwarded-Proto 必须带上：那边的 nginx 只对 Docker 网段信任 X-Real-IP，据此还原客户端 IP。
companion_proxy_block() {
    cat <<'COMPANIONBLOCK'
    client_max_body_size 600m;
    proxy_request_buffering off;
    location / {
        proxy_pass http://$companion_upstream;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $client_scheme;
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
COMPANIONBLOCK
}

# PVE 云平台整站反代：控制台 noVNC / Web SSH 走 WebSocket，必须透传 Upgrade；
# 镜像上传/SFTP 大文件，请求体不缓冲、超时给足。
pve_proxy_block() {
    cat <<'PVEBLOCK'
    client_max_body_size 8g;
    proxy_request_buffering off;
    location / {
        proxy_pass http://$pve_upstream;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $pve_connection_upgrade;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $client_scheme;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
PVEBLOCK
}

# 授权服务器整站反代。X-Forwarded-* 必须带上：它按 X-Forwarded-For 记回连
# 来源 IP（AUTH_TRUST_PROXY=1），少了就全记成 nginx 容器的内网地址。
auth_proxy_block() {
    cat <<'EOF'
    # 升级包上传（/v1/admin/files）与下载（/dl/）都是几十到几百 MB：
    # 请求体上限放到 4g，上传不在 nginx 落盘缓冲（直接流给上游边收边算哈希），
    # 读超时给足，否则大包传到一半 nginx 就把连接掐了。
    client_max_body_size 4g;
    proxy_request_buffering off;
EOF
    auth_proxy_location /
}

# auth_proxy_location <location 参数> 一段反代到授权服务器的 location（整站与旧域名的接口共用）。
auth_proxy_location() {
    echo "    location $1 {"
    cat <<'EOF'
        proxy_pass http://$auth_upstream;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $client_scheme;
        proxy_set_header X-Proxy-Trusted $from_cdn;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
EOF
}

# tls_ready <域名> 证书三件事都齐了才算数：域名非空、两个证书文件都在且非空。
# 非空判断（-s）不是多余的：certbot 中途失败会留下 0 字节的文件，
# 那种情况下 nginx 会以一个语焉不详的 SSL 错误启动失败。
tls_ready() {
    d="${1:-}"
    [ -n "$d" ] || return 1
    [ -s "/etc/letsencrypt/live/$d/fullchain.pem" ] || return 1
    [ -s "/etc/letsencrypt/live/$d/privkey.pem" ] || return 1
    # 私钥必须**读得到**。容器里 nginx 以非 root（uid 101）运行，而 certbot
    # 建出来的 privkey.pem 是 root:root 0600 —— 部署脚本与 certbot 的
    # --deploy-hook 会把属主改过来，这里再确认一次。改不过来就退回纯 http，
    # 总好过 nginx 起不来导致全站不可用。
    if [ ! -r "/etc/letsencrypt/live/$d/privkey.pem" ]; then
        echo "[nginx-entrypoint] $d 的私钥存在但当前用户读不到（uid $(id -u)），退回纯 http" >&2
        return 1
    fi
    return 0
}

# 前置 CDN / 负载均衡时的真实客户端 IP。
#
# TRUSTED_PROXY_CIDRS 列出**回源节点**的网段（空格分隔）。只有当直连对端落在
# 这些网段里，nginx 才用它带来的 X-Forwarded-For 改写 $remote_addr —— 于是
# 写给后端的 X-Real-IP、访问日志、限流分桶看到的都是真实用户 IP，而不是
# CDN 节点。不在名单里的对端（有人绕过 CDN 直连源站）带什么头都不信，
# 这就是为什么不能简单写 0.0.0.0/0。
#
# real_ip_recursive on：XFF 里可能是 "client, cdn-node1"，递归剥掉所有可信
# 节点后取最右边那个不可信的，才是客户端。
# 只在启动时渲染一次：这个值来自容器环境变量，运行期不会变。
#
# 同一份名单还决定 http→https 跳转要不要豁免。CDN 自己终结 TLS 之后可能以
# **明文 80** 回源（回源协议配错、或 CDN 就只支持 http 回源），这时源站若无条件
# 把 80 跳到 https，CDN 把 301 原样转给浏览器 → 浏览器再走 https → CDN 又回源 80
# → 无限重定向，全站打不开。所以：直连对端是可信 CDN 节点、且它声明
# X-Forwarded-Proto=https 的请求，视同 https 直接服务，并把 https 作为
# X-Forwarded-Proto 传给后端（后端拼支付回调/跳转 URL 要用）。
# 不可信对端带这个头没用 —— $from_cdn 按 $realip_remote_addr（改写前的真实对端）判定。
{
    echo "geo \$realip_remote_addr \$from_cdn {"
    echo "    default 0;"
    for c in ${TRUSTED_PROXY_CIDRS:-}; do echo "    $c 1;"; done
    echo "}"
    for c in ${TRUSTED_PROXY_CIDRS:-}; do echo "set_real_ip_from $c;"; done
    if [ -n "${TRUSTED_PROXY_CIDRS:-}" ]; then
        echo "real_ip_header X-Forwarded-For;"
        echo "real_ip_recursive on;"
    fi
    cat <<'EOF'
map "$from_cdn:$http_x_forwarded_proto" $via_cdn_https { default 0; "1:https" 1; }
map $via_cdn_https $client_scheme { default $scheme; 1 https; }
# 健康检查与 ACME 校验永远不跳转（否则 compose healthcheck 判不健康、续期死锁）
map $uri $redirect_exempt { default 0; "/healthz" 1; "~^/\.well-known/acme-challenge/" 1; }
map "$redirect_exempt$via_cdn_https" $need_redirect { default 0; "00" 1; }
EOF
} > /etc/nginx/conf.d/realip.conf
if [ -n "${TRUSTED_PROXY_CIDRS:-}" ]; then
    echo "[nginx-entrypoint] 信任来自 [$TRUSTED_PROXY_CIDRS] 的 X-Forwarded-For / X-Forwarded-Proto"
fi

render || true
if [ -f "$TLS_CONF" ]; then
    echo "[nginx-entrypoint] 证书就位（$DOMAIN），启用 443 并把 80 跳转到 https"
else
    echo "[nginx-entrypoint] 未找到证书${DOMAIN:+（域名 $DOMAIN）}，仅以 http/80 提供服务"
fi
if [ -n "${AUTH_DOMAIN:-}" ]; then
    if tls_ready "$AUTH_DOMAIN"; then
        echo "[nginx-entrypoint] 第二站点 $AUTH_DOMAIN → ${AUTH_UPSTREAM:-auth:8080}（https）"
    else
        echo "[nginx-entrypoint] 第二站点 $AUTH_DOMAIN → ${AUTH_UPSTREAM:-auth:8080}（暂无证书，http）"
    fi
fi

for d in ${AUTH_REDIRECT_DOMAINS:-}; do
    echo "[nginx-entrypoint] $d → 301 https://${AUTH_DOMAIN:-（AUTH_DOMAIN 为空，不生效）}"
done
for d in ${AUTH_LEGACY_DOMAINS:-}; do
    echo "[nginx-entrypoint] 旧授权域名 $d：/v1/ 与 /dl/ 照常反代，其余 301 到 https://${AUTH_DOMAIN:-（AUTH_DOMAIN 为空，不生效）}"
done

if [ -n "${PVE_DOMAIN:-}" ]; then
    if tls_ready "$PVE_DOMAIN"; then
        echo "[nginx-entrypoint] 第三站点 $PVE_DOMAIN → ${PVE_UPSTREAM:-}（https）"
    else
        echo "[nginx-entrypoint] 第三站点 $PVE_DOMAIN → ${PVE_UPSTREAM:-}（暂无证书，http）"
    fi
fi

if [ -n "${ACE_DOMAIN:-}" ]; then
    if tls_ready "$ACE_DOMAIN"; then
        echo "[nginx-entrypoint] 第四站点 $ACE_DOMAIN → ${ACE_UPSTREAM:-ace-web:80}（https）"
    else
        echo "[nginx-entrypoint] 第四站点 $ACE_DOMAIN → ${ACE_UPSTREAM:-ace-web:80}（暂无证书，http）"
    fi
fi

if [ -n "${COMPANION_DOMAIN:-}" ]; then
    if tls_ready "$COMPANION_DOMAIN"; then
        echo "[nginx-entrypoint] 第五站点 $COMPANION_DOMAIN → ${COMPANION_UPSTREAM:-}（https）"
    else
        echo "[nginx-entrypoint] 第五站点 $COMPANION_DOMAIN → ${COMPANION_UPSTREAM:-}（暂无证书，http）"
    fi
fi

# 后台守护：证书签发晚于本次启动、以及 60 天后的自动续期，都靠它生效。
# 每小时看一次，配置变了才重写 + reload；证书文件原地更新（续期）时
# 配置内容不变，所以每天再无条件 reload 一次让 nginx 重新读证书文件。
(
    n=0
    while sleep 3600; do
        n=$((n + 1))
        if render; then
            echo "[nginx-entrypoint] 证书状态变化，重载配置"
            nginx -t && nginx -s reload || echo "[nginx-entrypoint] 重载失败，保持原配置" >&2
        elif [ $((n % 24)) -eq 0 ]; then
            nginx -s reload 2>/dev/null || true
        fi
    done
) &

exec nginx -g 'daemon off;'

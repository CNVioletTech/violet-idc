# 紫薇 IDC 业务管理系统单文件部署

这个包里只有两个文件：

```
smart        主程序（控制台、官网、商店模板、文案全在里面）
smart.conf   配置文件（要改的只有数据库和域名两处）
```

需要你自己准备的只有 **PostgreSQL 14 或更高版本**。缓存、消息队列都不需要。

完整教程（带宝塔面板截图）见「安装部署手册 → 宝塔面板部署」。下面是命令行版。

## 1. 准备数据库

装好 PostgreSQL（14 及以上，宝塔在软件商店里装）。**建库、建用户、授权都不用你做**：
把库名/用户名/密码想好填进 `smart.conf`（下一步），程序**第一次启动时会自己准备好**。

你只需要给程序一个「有授权能力的身份」，二选一：

| 你的情况 | 要做什么 |
|---|---|
| 程序以 **root** 运行（systemd 默认、面板运行用户填 root） | 什么都不用做，程序直接用本机的 `postgres` 超级用户 |
| 程序以 **www** 运行（宝塔 Go 项目默认） | `smart.conf` 里填一行超级用户连接串（见下），**用完程序自己删掉这行** |

```ini
APP_DATABASE_SUPERUSER_URL=postgres://postgres:超级用户口令@127.0.0.1:5432/postgres
```

> 为什么要这一步：PostgreSQL 15 起 `public` 模式不再允许普通用户建表，而面板建库
> 通常只给库级 `GRANT ALL ON DATABASE`，不含建表权限 —— 表现是连得上、读得到，
> 一建表就报 `permission denied for schema public`。而授权只能由有权限的身份来做，
> 应用账号给不了自己权限，上面两条就是把这个身份交给程序的两种方式。

想在启动前先确认，或事后手动补一次：

```bash
./smart initdb --check                                            # 只看不改
sudo ./smart initdb                                               # 用本机 postgres 超级用户修
./smart initdb --dsn 'postgres://postgres:口令@127.0.0.1:5432/postgres'   # 库在别的机器上
```

## 2. 改配置

编辑 `smart.conf`，只有两处必填：

```ini
APP_DATABASE_URL=postgres://smart:你的密码@127.0.0.1:5432/smart?sslmode=disable
APP_LICENSE_DOMAIN=cloud.example.com
```

JWT 等密钥留空即可，**首次启动会自动生成并写回这个文件**。

## 3. 启动

```bash
chmod +x smart
./smart
```

首次启动会自动建表、建超管账号，并把登录信息打印在日志里：

```
  管理员账号: admin
  管理员密码: <随机生成，只显示这一次>
  后台入口码: <六位随机码>
  后台地址:   https://<你的域名>/console/e/<入口码>
```

同样的内容会写一份到 `install-info.txt`（权限 600）。**改完密码请删掉它。**

> 只有**数据库里一个管理员都没有**时才会做这一步。删掉面板里的项目不会删数据库，
> 重建项目连到同一个库时日志里就不会再出现账号密码（会有一行"已有管理员，跳过"）。
> 密码找不回来就 `./smart admin reset-password`。

不带入口码的后台地址一律返回 404 —— 扫描器看不到后台，这是有意的。

## 4. 反向代理

程序只监听 `127.0.0.1:8848`（`APP_SERVER_PORT`），对外要由 nginx 反代并终结 HTTPS。
宝塔面板在「Go 项目」里填了绑定域名会自动建站，但**生成的站点配置需要补几处**，
否则会出现「站点能打开、但某个功能坏了」。配置文件在「网站 › Go项目 › 项目那一行的
设置 › 配置文件」，分两步：

**① 在面板已有的 `location / { … }` 里加一行。** 面板在「HTTP反向代理相关配置」那段里
已经生成过 `location /`，**不要再粘一份新的**（会报 `duplicate location "/"`）。
找到它里面的 `proxy_set_header X-Forwarded-For …;`，在下面加：

```nginx
proxy_set_header X-Forwarded-Proto $scheme;   # 少了：支付回调地址拼成 http、登录 Cookie 不带 Secure
```

这一行**必须在花括号里面**。放到外面（`server` 那一层）不报错但不生效：`location`
里只要写了任何一条 `proxy_set_header`，外层的就一条都不继承。

**② 把下面几段粘进 `server { … }`**（面板那段 `location /` 后面、`server` 结尾的 `}` 之前）。
**粘之前把 `8848` 换成你的项目端口**（面板那段 `location /` 里 `proxy_pass` 后面的数字）——
端口不一致时这两段回 502，而且请求到不了程序，后台引导条也看不出来：

```nginx
client_max_body_size 64m;                      # 少了：模板包/迁移文件上传报 413

# 少了这段：控制台实时刷新退回轮询，noVNC 远程控制台直接连不上
location ~ ^/api/v1/(admin/ws|ws|console/ws/) {
    proxy_pass http://127.0.0.1:8848;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 3600s;
    proxy_send_timeout 3600s;
}

# 只有对接魔方（本站作为供应商）才需要：魔方财务 3.x 会拼出 /zjmf//cart/all
location /zjmf/ {
    rewrite ^ $uri break;
    proxy_pass http://127.0.0.1:8848;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

保存提示「文件已保存」就生效了，不用重启程序。改坏了：同一页下方「历史文件」，最上面那条是
这次保存前的原样，点「恢复」。

不用宝塔、自己写 nginx 站点时，`location /` 要自己写全：

```nginx
location / {
    proxy_pass http://127.0.0.1:8848;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## 5. 开机自启与守护

宝塔面板：「Go 项目」勾上「开机启动」，它自带守护进程（120 秒检查一次）。

systemd：

```ini
[Unit]
Description=紫薇 IDC 业务管理系统
After=network.target postgresql.service

[Service]
Type=simple
User=www
WorkingDirectory=/www/wwwroot/smart
ExecStart=/www/wwwroot/smart/smart
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

## 升级

后台「系统 → 在线更新」一键升级：程序自己下载、校验签名、试跑新版本、
替换自己然后退出，由宝塔的守护进程或 systemd 拉起新版本。

因此有两个前提：
- 配置里 `APP_UPDATE_AUTO_RESTART=true`（包里默认已开）；
- 运行用户对本目录**有写权限**（它要替换的是自己那个文件）。
  宝塔上传后记得把目录属主改成 `www`。

宝塔的守护是 120 秒一检，所以升级后最长有两分钟站点不可用，属正常。
旧版本备份成 `smart.bak-<时间戳>` 留在同目录，回滚就是改回名字重启；
更早的备份会自动清掉，**只留最近两份**（一份给这次回滚，一份是它的上一版）。

## 备份

```bash
./smart backup                 # 备份数据库到 storage/backups/，默认保留最近 30 份
./smart backup --keep 7        # 只保留 7 份
```

连接串从 `smart.conf` 里读，口令不会出现在命令行里。产物与后台
「平台运维 → 数据备份」是同一批文件。挂到宝塔计划任务或 crontab：

```bash
#!/usr/bin/env bash
set -euo pipefail
cd /www/wwwroot/smart && ./smart backup --keep 30
tar czf /www/backup/smart/data-$(date +%Y%m%d).tar.gz -C /www/wwwroot/smart storage smart.conf
```

**`smart.conf` 一定要一起备**：里面是首次启动生成的密钥，丢了之后已加密的
实名证件永久解不开。至少放一份到另一台机器上。

### 恢复

不要把备份直接灌进正在用的库：表都还在，会报几百个错，数据一行没变。

1. 停掉项目，再 `./smart backup` 把现在的库另存一份；
2. 在面板「数据库 → PgSQL」新建一个空库（比如 `smart_restore`），像安装时那样把建表权限给它的用户；
3. 检查压缩包完整且有结尾标记，再灌进新库（遇到一个错就停、整个撤销，`set -o pipefail` 避免路径写错或压缩包损坏时仍报「灌好了」）：

```bash
F=storage/backups/<备份文件>.sql.gz
gzip -t "$F" && gunzip -c "$F" | tail -n 5       # 要看到 PostgreSQL database dump complete，没有就是坏的，别往下做
(set -o pipefail; gunzip -c "$F" \
  | /www/server/pgsql/bin/psql -h 127.0.0.1 -U smart_restore -d smart_restore -X -q -v ON_ERROR_STOP=1 --single-transaction >/dev/null) \
  && echo 灌好了 || echo 没灌成，不要往下做
```

4. 看到「灌好了」，把 `smart.conf` 里的 `APP_DATABASE_URL` 改成新库，启动。不对就改回去，原来的库一直没动过。

## 其它命令

```bash
./smart --version              # 版本号
./smart migrate                # 只建表/改表（正常不用手动跑，启动时自动做）
./smart seed --i-know          # 补建超管账号（首次启动已自动建，误删了才用）
./smart envcheck smart.conf    # 检查配置文件里的变量名有没有写错
./smart initdb [--check]       # 检查/修复数据库（建库、建用户、补建表权限）
./smart backup                 # 备份数据库
./smart admin reset-password   # 忘了管理员密码：换一个新的随机密码并打印（入口码不变）
```

## 反代配错了会怎样

后台首页会自己报出来：程序从真实流量里认反代问题 —— https 页面发来的请求却
没有 `X-Forwarded-Proto`、WebSocket 连接被降级成普通请求，都会在首页的引导条上
列出现象、后果和要粘进站点配置的那一行，改好后 24 小时内自动消失。

认不出来的有两种，都是请求根本到不了程序：`client_max_body_size`（在 nginx 就被拒了，413），
以及 ws、`/zjmf/` 那两段的端口没换成项目端口（nginx 回 502）。后者这样查，返回 401 是通的、502 就是端口不对：

```bash
curl -s -o /dev/null -w '%{http_code}\n' --http1.1 -H 'Connection: Upgrade' -H 'Upgrade: websocket' https://你的域名/api/v1/ws
```

变量名写错**不会报错**，只会静默退回默认值。改完配置心里没底就跑一下 `envcheck`。

## 数据在哪

全部在程序所在目录下（可用 `APP_DATA_DIR` 改到数据盘）：

```
storage/uploads/     用户上传的文件
storage/templates/   站点模板包
storage/logs/        运行日志
storage/license.json 授权证书缓存
```

备份要备两样：**这个目录** + **PostgreSQL 数据库**。只备一样恢复不出来。

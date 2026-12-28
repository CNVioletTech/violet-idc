# 紫薇 IDC 业务管理系统安装包

## 安装

```bash
tar xzf smart-<版本>-linux-amd64.tar.gz
cd smart-<版本>-linux-amd64
sudo ./install.sh
```

要求：Linux x86_64、Docker（含 compose 插件）、root。首次安装最后会显示管理端的账号和密码，只显示这一次，脚本不会存下来。

提示「镜像没有准备好」多半是拉不到基础镜像：给 Docker 配一个能用的镜像加速地址，再重跑同一条命令。

安装完成后：

- 官网 `http://<服务器IP>/`，控制台 `http://<服务器IP>/console/`
- 数据与配置都在 `/opt/smart`：`.env`（端口、域名、HTTPS）、`backend.env`（授权服务器等）、`data/`（数据库、上传、证书、授权状态）

## HTTPS

把域名解析到本机，在 `/opt/smart/.env` 填 `DOMAIN=` 与 `EMAIL=`，再跑一次 `sudo ./install.sh`，证书自动签发并每 12 小时检查续期。拿首装时的老包来跑也行：包比正在跑的旧时只处理配置和证书，程序不会降级。

## 授权

控制台「系统 → 授权」里填供应商给的激活码。授权与本机机器码及 `APP_LICENSE_DOMAIN`（`backend.env`）绑定；服务器每 7 天回连一次授权服务器续签，断网 14 天后进入只读降级。

## 升级

两种方式，任选：

1. **在线更新**：控制台「系统 → 在线更新」检查并升级，程序自动替换并重启（约 30 秒）。升级包带发布签名，验签失败不会执行。
2. **离线包**：拿到新版本安装包后重复「安装」步骤，`install.sh` 会保留全部数据与配置，只换程序。镜像先构建好才换程序，构建失败就停下，旧版本照常跑。

## 回滚

刚在后台在线更新过的，用同一页面的「回滚到上一版本」。用安装包升级的，要明确写 `ROLLBACK=1`，不写不会降级：

```bash
# 旧版本的包是 2.6.3.4 及以后的：在旧包里跑
sudo ROLLBACK=1 ./install.sh

# 旧版本的包是 2.6.3.3 及以前的：在新包里跑，后面写旧包解开后的目录
#（那些包自带的脚本不认 ROLLBACK，会显示「完成」，程序其实没换）
sudo ROLLBACK=1 ./install.sh ../smart-2.6.3.2-linux-amd64
```

数据库迁移不会跟着退回去，升级前先备份。跨版本（前两段版本号不同，如 2.6 回 2.5）要先照升级说明做完回滚步骤，再用 `ROLLBACK=cross`。

## 常用命令

```bash
cd /opt/smart
docker compose -f release/deploy/docker-compose.yml --env-file .env ps        # 状态
docker logs -f smart-backend                                                   # 后端日志
docker compose -f release/deploy/docker-compose.yml --env-file .env restart    # 重启全部
docker compose -f release/deploy/docker-compose.yml --env-file .env down       # 停止（数据保留）
```

忘了管理员密码：`docker exec smart-backend /app/storage/bin/server admin reset-password`

## 备份与恢复

- 数据库：后台「平台运维 → 数据备份」，或用 `pg_dump` 定时备份（脚本见安装手册「备份与恢复」）。**不要直接拷贝 `data/postgres` 目录**，数据库在跑的时候拷出来的多半是坏的。
- 一起备走：`/opt/smart/data/uploads`（上传文件）、`/opt/smart/.env` 与 `backend.env`（密钥，丢了实名数据解不开）。
- 恢复数据库：

```bash
sudo /opt/smart/release/restore.sh /opt/smart/data/backups/<备份文件>.sql.gz
```

脚本会先让你确认；原来的库不删，改名留着；中途出错会用原来的库把网站恢复起来。不要把备份直接灌进正在用的库：表都还在，会报几百个错，数据一行没变。

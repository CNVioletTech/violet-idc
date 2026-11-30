# 紫薇 IDC 业务管理系统安装包

## 安装

```bash
tar xzf smart-<版本>-linux-amd64.tar.gz
cd smart-<版本>-linux-amd64
sudo ./install.sh
```

要求：Linux x86_64、Docker（含 compose 插件）、root。首次安装会打印管理端账号密码，只显示一次。

安装完成后：

- 官网 `http://<服务器IP>/`，控制台 `http://<服务器IP>/console/`
- 数据与配置都在 `/opt/smart`：`.env`（端口、域名、HTTPS）、`backend.env`（授权服务器等）、`data/`（数据库、上传、证书、授权状态）

## HTTPS

把域名解析到本机，在 `/opt/smart/.env` 填 `DOMAIN=` 与 `EMAIL=`，再跑一次 `sudo ./install.sh`，证书自动签发并每 12 小时检查续期。

## 授权

控制台「系统 → 授权」里填供应商给的激活码。授权与本机机器码及 `APP_LICENSE_DOMAIN`（`backend.env`）绑定；服务器每 7 天回连一次授权服务器续签，断网 14 天后进入只读降级。

## 升级

两种方式，任选：

1. **在线更新**：控制台「系统 → 在线更新」检查并升级，程序自动替换并重启（约 30 秒）。升级包带发布签名，验签失败不会执行。
2. **离线包**：拿到新版本安装包后重复「安装」步骤，`install.sh` 会保留全部数据与配置，只换程序。

回滚：在线更新页有「回滚到上一版本」；离线包则用旧版本包再跑一次 `install.sh`（注意：上一版本的数据库迁移不会自动回退）。

## 常用命令

```bash
cd /opt/smart
docker compose -f release/deploy/docker-compose.yml --env-file .env ps        # 状态
docker logs -f smart-backend                                                   # 后端日志
docker compose -f release/deploy/docker-compose.yml --env-file .env restart    # 重启全部
docker compose -f release/deploy/docker-compose.yml --env-file .env down       # 停止（数据保留）
```

备份：`/opt/smart/data/postgres`（数据库）、`/opt/smart/data/uploads`（上传文件）、`/opt/smart/.env` 与 `backend.env`（密钥）。

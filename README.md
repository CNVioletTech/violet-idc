# 紫薇 IDC 业务管理系统

[English](./README.en.md)

紫薇 IDC 业务管理系统（英文名 Violet IDC，原名 Smart Cloud）是面向 IDC 与云服务商的自研云业务与财务系统，用于销售和管理云服务器、物理机、SSL 证书等产品，覆盖商品、定价、订单、账单、续费、工单与资源开通流程。系统供客户自行部署，交付物为单个可执行文件（前端控制台、官网、内置商店模板与多语言文案均编译嵌入二进制）。

> **重要声明**
>
> 1. **名称与标识不随代码授权**：「紫薇」「紫薇科技」「VioletTech」「紫薇 IDC 业务管理系统」「Violet IDC」等名称及相关官方 logo 归临沂市紫薇网络科技有限公司所有（目前未注册商标，项目方保留其作为商号与品牌名称的权利），不在本仓库 AGPL-3.0 代码许可范围内。基于本代码修改或二次分发的项目不得使用上述名称及官方 logo 冒充官方版本，详见 [TRADEMARK.md](./TRADEMARK.md)。
> 2. **官方收费插件不在开源范围内**：核心功能全部开源；官方收费插件（微信支付、USDT、极验 / Turnstile、钉钉 / 企业微信 / 公众号、AI、西部数码）及官方商业主题是闭源的，采用独立商业授权与签名解锁机制，不在本仓库开源范围内，详见 [EDITIONS.md](./EDITIONS.md)。

## 在线演示

| 入口 | 地址 |
| --- | --- |
| 官网与客户控制台 | https://smart.niandongyun.com/ |
| 管理后台 | https://smart.niandongyun.com/console/e/basyza |
| 管理员账号 / 密码 | `admin` / `admin123456` |

- 演示数据每天北京时间 04:00 重置。
- 管理员账号不能修改密码和资料。
- 演示站运行的是官方安装包（开源核心 + 官方收费插件），收费插件相关的界面从源码自行编译的程序里没有，以 [EDITIONS.md](./EDITIONS.md) 为准。

## 系统截图

截图来自上面的在线演示站。

| 官网首页 | 产品选购（未登录也能配置、加购物车） |
| --- | --- |
| ![官网首页](./screenshots/storefront-home.png) | ![产品选购](./screenshots/storefront-shop.png) |
| **客户控制台总览** | **客户费用中心** |
| ![客户控制台总览](./screenshots/client-dashboard.png) | ![客户费用中心](./screenshots/client-billing.png) |
| **管理后台工作台** | **客户管理** |
| ![管理后台工作台](./screenshots/admin-dashboard.png) | ![客户管理](./screenshots/admin-tenants.png) |
| **插件管理** | **站点信息设置** |
| ![插件管理](./screenshots/admin-plugins.png) | ![站点信息设置](./screenshots/admin-site-settings.png) |

## 仓库与发布说明

- **主仓库（GitHub）**：https://github.com/CNVioletTech/violet-idc
- **镜像仓库（Gitee）**：https://gitee.com/CNVioletTech/violet-idc
- **官方网站**：https://www.violettech.cn/
- **发行版下载**：https://github.com/CNVioletTech/violet-idc/releases （官网产品页 https://www.violettech.cn/products/smart 也提供下载）
- **开发者文档**：
  - 使用手册：https://www.violettech.cn/docs/smart-manual/
  - 安装手册：https://www.violettech.cn/docs/smart-install/
  - 开放接口文档：https://www.violettech.cn/docs/smart/

本仓库不含内部开发提交历史，由导出脚本随每个版本从内部仓库同步快照发布。自 2.6.3.0 起核心功能全部开源，本仓库与官方安装包的核心代码是同一份、同一个版本号，不再有「落后几个版本」的说法。

## 功能范围

系统只有一个版本，下面这些全部在本仓库里、全部可以免费使用，不需要激活：

- **商品与财务**：商品管理、规格配置、定价方案、订单、账单、续费、优惠券、电子发票、电子合同、审批流程、对账
- **组织与服务**：租户（数量不限）、用户、权限管理（RBAC）、工单系统、公告管理、实名认证、风控
- **官网与控制台**：服务端渲染官网、基于 Vue Vben Admin 5 的控制台、访客选购与购物车流程、内置商店模板
- **支付与通知**：支付宝、易支付、线下支付；邮件、短信、Webhook 通知；平台内置验证码
- **资源开通与远程管理**：Proxmox VE（直连）、PVE 云、HTTP 开通驱动、手动开通，支持平台代理的 noVNC 远程控制台
- **上游对接与迁移**：魔方云、魔方财务、智简魔方 V10、通用上游、xinssl；数据迁移工具
- **业务线**：域名、企业邮箱、客户访问密钥、客户自助实例过户
- **分销与增长**：代理分销与开放供货 API、渠道码、会员等级、推广返佣、数据分析、OEM 回调
- **扩展体系**：插件市场，支持第三方 WASM 插件（基于 wazero 运行时）与进程外外部插件（HTTP 签名契约）

不在本仓库里的只有官方收费插件（闭源，单独购买）。项目方另外提供按年订阅的售后服务（标准版 / 企业版 / 定制版）。两者都不影响开源核心的使用，详见 [EDITIONS.md](./EDITIONS.md)。

## 授权与在线更新

- **不需要激活**：不填授权码也能使用全部功能，没有只读、没有租户数量上限。
- **授权码只管两件事**：在线更新、官方收费插件的解锁。如需在后台一键在线更新，在官网免费申请社区授权码即可（每个实名一份，绑定 1 个域名、不限机器，滚动 365 天内可自助换绑 2 次：https://www.violettech.cn/console/store/me/community ）。
- **官方收费插件**：官方发布的安装包预置了官方闭源插件模块，在插件市场按站点购买后通过签名授权解锁。从本仓库源码自行编译的程序只有开源核心，不含这些插件。

## 版本号与命名

版本号采用四段式结构：`代.功能.小版.修复`。

- 界面与 `./smart --version` 只显示版本号，不再带「社区版 / 商业版」字样
- 官方安装包命名：`smart-<版本号>`（例如 `smart-2.6.3.0`）

详见 [EDITIONS.md](./EDITIONS.md)。

## 技术栈与交付形态

| 层次 | 主要技术 |
| --- | --- |
| 后端服务 | Go 1.25+、CloudWeGo Hertz（HTTP）、自研 ORM（基于 `pgx/v5`） |
| 数据存储 | PostgreSQL 14+（推荐 16；仅支持 PostgreSQL，不支持 MySQL） |
| 缓存与队列 | 默认内置内存缓存、无需外部队列；可选配 Redis 7 与 NATS 2.10 |
| 插件运行时 | wazero（WASM 插件）、HTTP 签名契约（进程外外部插件） |
| 前端控制台 | Vue 3、TypeScript、Vue Vben Admin 5（5.7.0）、Element Plus、Vite、Pinia、Tailwind CSS、Apache ECharts、noVNC |
| 官网与模板 | 服务端渲染新官网、内置商店模板，与控制台产物一并通过 `go:embed` 嵌入单二进制 |

## 快速开始

> 说明：本系统的内部代号和可执行文件名为 `smart`，官方安装包名为 `smart-<版本号>`，命令行子命令为 `smart`（例如 `./smart migrate`）。

### 方式一：使用官方单文件包部署（推荐）

生产环境需准备 Linux x86_64 主机、PostgreSQL 14+ 及 Nginx（用于反向代理与 HTTPS 终结）。

1. 从 GitHub Releases（https://github.com/CNVioletTech/violet-idc/releases ，官网产品页 https://www.violettech.cn/products/smart 也提供下载）下载 `smart-<版本号>` 压缩包并解压，目录内包含主程序 `smart` 与配置模板 `smart.conf`。
2. 编辑 `smart.conf`，配置数据库连接（`APP_DATABASE_URL`）、监听端口（`APP_SERVER_PORT`，如 `8848`）及站点域名（如需启用在线更新，填写 `APP_LICENSE_DOMAIN`）。可使用内置命令校验配置：

```bash
./smart envcheck smart.conf
```

3. 启动程序：

```bash
./smart -c ./smart.conf
```

空库首次启动会自动执行数据库迁移并初始化权限点与超级管理员账号，初始账号、随机密码及管理端随机入口码会输出在启动日志中，同时写入 `install-info.txt`。

4. 配置 Nginx 反向代理（含 HTTPS 与 WebSocket 升级头，供站内通知及 noVNC 远程控制台使用）。以示例域名 `https://cloud.example.com` 为例，部署完成后包含三个入口：

| 入口 | 访问路径示例 | 说明 |
| --- | --- | --- |
| 官网 | `https://cloud.example.com/` | 面向访客的门户首页、商品目录与帮助中心 |
| 用户端 | `https://cloud.example.com/console/` | 客户登录、下单、账单、工单与实例管理 |
| 管理端 | `https://cloud.example.com/console/e/<入口码>` | 运营与管理员后台（不带入口码的访问返回 404） |

常用主程序子命令：

```bash
./smart --version             # 查看版本信息
./smart initdb                # 数据库准备（建库/建用户/补齐权限）
./smart migrate               # 执行数据库结构迁移
./smart backup --keep 30      # 备份数据库（保留最近 30 份）
./smart admin reset-password  # 重置管理员密码
```

### 方式二：从源码构建

编译环境需要：Go 1.25+、Node.js 22.18+（或 24）、pnpm 10+、PostgreSQL 14+。

仓库目录：

| 目录 | 内容 |
| --- | --- |
| `backend/` | Go 后端（单文件可执行程序的源码） |
| `console/` | 前端控制台（Vue Vben Admin 5 工作区，应用在 `console/apps/web-ele`） |
| 根目录 | 本说明、许可协议、`Makefile` |

```bash
# 一条命令：构建控制台 → 放进后端内嵌目录 → 编出 backend/smart
make

# 或者分步：
cd console && pnpm install && pnpm run build:ele && cd ..
cp -r console/apps/web-ele/dist/. backend/internal/webassets/console/
cd backend && go build -o smart . && ./smart --version

# 准备本地环境并运行（在 backend/ 下）
cp .env.example .env
# 如需本地快速拉起依赖容器（PostgreSQL / Redis / NATS）：
docker compose up -d
./smart
```

本仓库的源码不需要任何额外的编译参数（内部代号和可执行文件名为 `smart`），编出来就是带全部功能的开源核心；不含官方收费插件。

## 文档导航

- [一个版本、售后服务与收费插件](./EDITIONS.md)
- [参与贡献指南](./CONTRIBUTING.md)
- [个人贡献者许可协议（CLA）](./CLA.md)
- [安全漏洞报告政策](./SECURITY.md)
- [名称与 Logo 使用规则](./TRADEMARK.md)
- [版权声明与第三方开源组件致谢](./NOTICE)
- [开源许可协议（AGPL-3.0）](./LICENSE)

## 开源许可与商业授权

本仓库源代码采用 **GNU Affero General Public License v3.0（AGPL-3.0）** 许可协议发布，详见 [LICENSE](./LICENSE)。

依据 AGPL-3.0 协议，如果您修改了本软件并通过网络向用户提供服务，您必须依照 AGPL-3.0 条款向网络交互用户提供相应修改后的完整源代码。同时，您必须遵守 [NOTICE](./NOTICE) 中列出的第三方组件许可声明及 [TRADEMARK.md](./TRADEMARK.md) 中的品牌标识规则。

如需在非 AGPL-3.0 条款下进行闭源二次开发、订阅售后服务或购买官方收费插件，请查阅插件市场（https://www.violettech.cn/plugins）与产品说明（https://www.violettech.cn/products/smart），或联系 contact@violettech.cn。

## 社区与反馈

- 问题反馈与功能建议：https://github.com/CNVioletTech/violet-idc/issues
- 社区交流：QQ 群：801338965（GitHub 上的问题与建议走 Issues）
- 安全漏洞报告：请勿提交公开 Issue，详见 [SECURITY.md](./SECURITY.md)（联系邮箱：`contact@violettech.cn`）

---

Copyright © 2025–2026 临沂市紫薇网络科技有限公司.

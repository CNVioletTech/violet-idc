SHELL := /bin/bash

.PHONY: build-community vet-community test-community check-community check-doc-editions export-community bootstrap doctor dev dev-notification dev-identity dev-iam dev-data-transfer build test vet lint lint-fields lint-codes lint-enums codegen compose-up compose-down compose-logs seed swagger reconcile web-assets web-assets-clean dist dist-single publish publish-docs

# 财务三表对账扫描连接参数（可用环境变量覆盖，默认对本地开发库）
PGHOST ?= localhost
PGPORT ?= 55432
PGUSER ?= backend
PGDATABASE ?= backend_template

# 口令**不给默认值**，也不写在文件里。
#
# 原来这里是 `PGPASSWORD ?= backend`：一个能连生产库的口令一旦被谁改成真值
# 提交上来，就永久留在 git 历史里；即便一直是 "backend"，它也在教每个新同事
# "口令写在 Makefile 里是没问题的"。而 `?=` 的性质决定了它只在环境变量缺席时
# 才生效 —— 也就是说，它唯一的作用就是在你**忘了设**的时候，拿一个写死的口令
# 去连一个你以为是本地库的地方。
#
# 现在：从环境变量取（.env 里已有 APP_DATABASE_* 一套，见下面的 env 目标提示），
# 缺失时 reconcile 直接停下来告诉你怎么给，而不是拿着错口令去连然后报一个
# "password authentication failed"。
PGPASSWORD ?=

bootstrap:
	@# 从 .env.example 起步（APP_PROJECT_ENV=local，JWT 密钥留空自动生成，
	@# 依赖地址指向 make compose-up 起的 Postgres/Redis/NATS）。
	@# 此前拷的是 .env.compose.example，那份是部署模板：env 不是 local、
	@# 密钥是必须手填的占位值，拷完直接 make dev 会以"弱密钥"拒绝启动。
	@[ -f .env ] || cp .env.example .env
	@go run ./tools/doctor

doctor:
	@go run ./tools/doctor

dev:
	@go run .

dev-notification:
	@APP_KITEX_ENABLED=false APP_PROJECT_NAME=notification-service go run ./services/notification

dev-identity:
	@APP_KITEX_ENABLED=false APP_PROJECT_NAME=identity-service go run ./services/identity

dev-iam:
	@APP_KITEX_ENABLED=false APP_PROJECT_NAME=iam-service go run ./services/iam

dev-data-transfer:
	@APP_KITEX_ENABLED=false APP_PROJECT_NAME=data-transfer-service go run ./services/data_transfer

build:
	@go build ./...

# 前端仓库位置，默认与本仓库并排：
#   CONSOLE_DIR  新控制台（Vben 工作区根目录，产物在 apps/web-ele/dist，base=/console/）
#   CLASSIC_DIR  经典版控制台（冻结的 code_eleadmim，只进商业版，挂在 /classic/）
CONSOLE_DIR ?= ../code_console
CLASSIC_DIR ?= ../code_eleadmim
# 构建：pro（默认）/ community。community 不带经典版控制台
EDITION ?= pro
# 社区版官方构建的 build tag：带 paidplugins 预置收费插件；开源仓库自己编译时只有 community
COMMUNITY_TAGS ?= community,paidplugins

# 把前端产物放进 internal/webassets 供 go:embed。生产二进制必须先跑这一步，
# 否则 /console/ 回 404（启动日志会 Warn）。产物不进仓库。
#   make web-assets                    # 构建新控制台 + 经典版（商业版）
#   make web-assets EDITION=community  # 只构建新控制台
#   make web-assets SKIP_NPM=1         # 已经有产物时只复制（经典版要已按 base=/classic/ 构建在 dist/.web/classic）
# 复制前核对新控制台产物里的版本标记（VITE_SMART_EDITION）与 EDITION 一致，不一致直接失败，
# 见 scripts/check-console-edition.sh。
web-assets:
	@test -d "$(CONSOLE_DIR)" || { echo "找不到新控制台仓库 $(CONSOLE_DIR)，用 CONSOLE_DIR=... 指定"; exit 1; }
	@if [ -z "$(SKIP_NPM)" ]; then \
		echo ">> 清空旧产物 $(CONSOLE_DIR)/apps/web-ele/dist（vite 不清，换 EDITION 后旧版本的文件会混进来）"; \
		rm -rf "$(CONSOLE_DIR)/apps/web-ele/dist"; \
		echo ">> 构建新控制台 ($(CONSOLE_DIR), $(EDITION))"; \
		cd "$(CONSOLE_DIR)" && VITE_SMART_EDITION=$(EDITION) pnpm run build:ele; \
	fi
	@test -f "$(CONSOLE_DIR)/apps/web-ele/dist/index.html" || { echo "$(CONSOLE_DIR)/apps/web-ele/dist/index.html 不存在"; exit 1; }
	@scripts/check-console-edition.sh "$(CONSOLE_DIR)/apps/web-ele/dist" "$(EDITION)"
	@rm -rf internal/webassets/console/* internal/webassets/classic/*
	@cp -r "$(CONSOLE_DIR)/apps/web-ele/dist/." internal/webassets/console/
	@if [ "$(EDITION)" = pro ]; then \
		test -d "$(CLASSIC_DIR)" || { echo "找不到经典版控制台仓库 $(CLASSIC_DIR)，用 CLASSIC_DIR=... 指定"; exit 1; }; \
		if [ -z "$(SKIP_NPM)" ]; then \
			echo ">> 构建经典版控制台 ($(CLASSIC_DIR), base=/classic/)"; \
			mkdir -p dist/.web/classic; \
			(cd "$(CLASSIC_DIR)" && NODE_OPTIONS=--max-old-space-size=8192 npx vite build --base /classic/ --outDir "$(CURDIR)/dist/.web/classic" --emptyOutDir) || exit 1; \
		fi; \
		test -f dist/.web/classic/index.html || { echo "dist/.web/classic/index.html 不存在"; exit 1; }; \
		cp -r dist/.web/classic/. internal/webassets/classic/; \
	fi
	@echo ">> 已放入 internal/webassets：新控制台 $$(du -sh internal/webassets/console | cut -f1)，经典版 $$(du -sh internal/webassets/classic | cut -f1)"

# 客户离线安装包 + 在线更新包（商业版 smart-pro-* 与社区版 smart-community-* 各一套），见 scripts/dist.sh 头部注释
#   make dist VERSION=2.5.0.0 RELEASE_KEY=release-key.pem LICENSE_SERVER_URL=https://auth.example.com
#   make dist VERSION=2.5.0.0 EDITIONS=community ...   只出社区版
dist:
	@VERSION="$(VERSION)" RELEASE_KEY="$(RELEASE_KEY)" LICENSE_SERVER_URL="$(LICENSE_SERVER_URL)" \
	 LICENSE_PUBLIC_KEY="$(LICENSE_PUBLIC_KEY)" RELEASE_PUBLIC_KEY="$(RELEASE_PUBLIC_KEY)" \
	 EDITIONS="$(EDITIONS)" CONSOLE_DIR="$(CONSOLE_DIR)" CLASSIC_DIR="$(CLASSIC_DIR)" COMMUNITY_TAGS="$(COMMUNITY_TAGS)" \
	 SKIP_WEB="$(SKIP_WEB)" SAVE_IMAGES="$(SAVE_IMAGES)" scripts/dist.sh

# 单文件包（宝塔面板 / systemd 部署）：一个可执行文件 + 一份配置模板
#   make dist-single VERSION=1.0.0 RELEASE_KEY=release-key.pem LICENSE_SERVER_URL=https://auth.example.com
dist-single:
	@MODE=single VERSION="$(VERSION)" RELEASE_KEY="$(RELEASE_KEY)" LICENSE_SERVER_URL="$(LICENSE_SERVER_URL)" \
	 LICENSE_PUBLIC_KEY="$(LICENSE_PUBLIC_KEY)" RELEASE_PUBLIC_KEY="$(RELEASE_PUBLIC_KEY)" \
	 EDITIONS="$(EDITIONS)" CONSOLE_DIR="$(CONSOLE_DIR)" CLASSIC_DIR="$(CLASSIC_DIR)" COMMUNITY_TAGS="$(COMMUNITY_TAGS)" \
	 SKIP_WEB="$(SKIP_WEB)" scripts/dist.sh

# 上传更新包到授权服务器并登记版本：make publish VERSION=1.0.0 AUTH_URL=… AUTH_ADMIN_TOKEN=…
publish:
	@AUTH_URL="$(AUTH_URL)" AUTH_ADMIN_TOKEN="$(AUTH_ADMIN_TOKEN)" CHANNEL="$(CHANNEL)" NOTES="$(NOTES)" \
	 MIN_VERSION="$(MIN_VERSION)" DRAFT="$(DRAFT)" scripts/publish-release.sh "$(VERSION)"

# 上传文档包（docs/install、docs/manual、docs/developer）到门户文档中心：
#   make publish-docs VERSION=1.0.4 AUTH_URL=… AUTH_ADMIN_TOKEN=…
#   make publish-docs DOCS=manual …   只发其中一份
#   make publish-docs EDITION=community …          社区版那组（按版本标记裁剪，见 docs/editions.md §9）
#   make publish-docs EDITION=community DRY_RUN=1  只在本地打 zip，不上传
publish-docs:
	@AUTH_URL="$(AUTH_URL)" AUTH_ADMIN_TOKEN="$(AUTH_ADMIN_TOKEN)" PRODUCT="$(PRODUCT)" DOCS="$(DOCS)" \
	 EDITION="$(EDITION)" DRY_RUN="$(DRY_RUN)" DIST_DIR="$(DIST_DIR)" scripts/publish-docs.sh "$(VERSION)"

web-assets-clean:
	@find internal/webassets/console internal/webassets/classic -mindepth 1 ! -name .keep -delete

# ---- 社区版构建（见 docs/editions.md）----
# 社区版 = -tags community；官方编译的社区版二进制再加 paidplugins（预置收费插件）
build-community:
	@go build -tags community ./... && go build -tags community,paidplugins ./... && echo ">> 社区版两种构建都能编译"

vet-community:
	@go vet -tags community ./... && go vet -tags community,paidplugins ./...

test-community:
	@go test -tags community ./...

# 提交前跑：商业版、社区版、官方社区版三种构建都能编译、vet 通过；列出社区版排除的文件数
check-community: build-community vet-community
	@go build ./... && go vet ./...
	@echo ">> 社区版排除 $$(go run ./tools/edition excluded | wc -l | tr -d ' ') 个 Go 文件（其中收费插件 $$(go run ./tools/edition excluded -paid | wc -l | tr -d ' ') 个）"

# 文档版本标记（docs/editions.md §9）：校验写法 + 两个版本的文档包在临时目录里试打并自检，不上传
check-doc-editions:
	@go run ./tools/edition doc -edition community -l docs
	@DRY_RUN=1 EDITION=pro DIST_DIR="$${TMPDIR:-/tmp}/smart-doc-editions" scripts/publish-docs.sh
	@DRY_RUN=1 EDITION=community DIST_DIR="$${TMPDIR:-/tmp}/smart-doc-editions" scripts/publish-docs.sh

# 生成开源仓库的本地目录（不推送），见 scripts/export-community.sh 头部注释
#   make export-community CONSOLE_DIR=../code_console OUT=../smart-community-export
export-community:
	@CONSOLE_DIR="$(CONSOLE_DIR)" CLASSIC_DIR="$(CLASSIC_DIR)" OUT="$(OUT)" scripts/export-community.sh

test:
	@go test ./...

vet:
	@go vet ./...

# 检查字段有没有被泛型拷贝静默丢弃。三个方向都要跑：
#   请求方向 —— 筛选参数没被消费
#   响应方向 —— DTO 字段在源结构里没有来源，恒为零值
#   写入方向 —— proto 有字段但目标表没这列，落库时静默丢弃
# 详见 tools/listfiltercheck/README.md
lint-fields:
	@go run ./tools/listfiltercheck -v
	@go run ./tools/listfiltercheck -only resp
	@go run ./tools/listfiltercheck -only write

# 错误码：重复码值 / 缺文案 / 孤儿文案。这三类编译和测试都不会报。
lint-codes:
	@go run ./tools/codecheck

# 前后端枚举单一来源：proto 注释与权威值漂移时拦下
lint-enums:
	@go run ./tools/enumgen -check

# 提交前跑这个：把所有静默失效类的问题一次性过一遍
lint: lint-fields lint-codes lint-enums

codegen:
	@bash ./storage/scripts/generate.sh

compose-up:
	@docker compose up -d

compose-down:
	@docker compose down

compose-logs:
	@docker compose logs -f --tail=200

# 本地开发种子数据：权限点 + 超管 + **演示租户/商品/优惠券**（前端联调要用）。
#
# --demo 必须显式写出来：不带参数的 seed 是"空系统初始化"（只建权限点与超管，
# 随机密码），生产走的就是那条路。默认值站在生产一侧 —— 少打一个参数的后果，
# 在这里是"本地少了几条演示数据"，在生产是"演示商品和演示租户进了客户的库"。
seed:
	@go run ./tools/seed --demo

swagger:
	@swag init -g swagger_main.go -o ./docs --parseInternal --parseDependency --overridesFile .swaggo

# 财务三表对账扫描：把 transaction_records / asset_transactions / asset_accounts.balance
# 三者不自洽的存量数据打印出来。口径与各检查含义见 docs/finance-ledger.md。
reconcile:
	@if [ -z "$(PGPASSWORD)" ]; then \
		echo "缺少数据库口令：PGPASSWORD 未设置。"; \
		echo "  用法: PGPASSWORD=xxx make reconcile"; \
		echo "  或从 .env 取: export \$$(grep -E '^APP_DATABASE_(HOST|PORT|USER|NAME|PASSWORD)=' .env | xargs) && \\"; \
		echo "        PGHOST=\$$APP_DATABASE_HOST PGPORT=\$$APP_DATABASE_PORT PGUSER=\$$APP_DATABASE_USER \\"; \
		echo "        PGDATABASE=\$$APP_DATABASE_NAME PGPASSWORD=\$$APP_DATABASE_PASSWORD make reconcile"; \
		exit 1; \
	fi
	@PGPASSWORD=$(PGPASSWORD) psql -h $(PGHOST) -p $(PGPORT) -U $(PGUSER) -d $(PGDATABASE) -f docs/finance_reconcile.sql


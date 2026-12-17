SHELL := /bin/bash

.PHONY: build-paid vet-paid test-paid bootstrap doctor dev dev-notification dev-identity dev-iam dev-data-transfer build test vet lint lint-fields lint-codes lint-enums codegen compose-up compose-down compose-logs seed swagger reconcile web-assets web-assets-clean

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
#   CONSOLE_DIR  控制台（Vben 工作区根目录，产物在 apps/web-ele/dist，base=/console/）
CONSOLE_DIR ?= ../code_console
# 官方包的 build tag：带闭源收费插件。不带标签编出来的是开源核心（见 docs/editions.md）
PAID_TAGS ?= paidplugins

# 把前端产物放进 internal/webassets 供 go:embed。生产二进制必须先跑这一步，
# 否则 /console/ 回 404（启动日志会 Warn）。产物不进仓库。
#   make web-assets                    # 构建控制台并放进来
#   make web-assets SKIP_NPM=1         # 已经有产物时只复制
web-assets:
	@test -d "$(CONSOLE_DIR)" || { echo "找不到控制台仓库 $(CONSOLE_DIR)，用 CONSOLE_DIR=... 指定"; exit 1; }
	@if [ -z "$(SKIP_NPM)" ]; then \
		echo ">> 清空旧产物 $(CONSOLE_DIR)/apps/web-ele/dist（vite 不清，旧文件会混进来）"; \
		rm -rf "$(CONSOLE_DIR)/apps/web-ele/dist"; \
		echo ">> 构建控制台 ($(CONSOLE_DIR))"; \
		cd "$(CONSOLE_DIR)" && pnpm run build:ele; \
	fi
	@test -f "$(CONSOLE_DIR)/apps/web-ele/dist/index.html" || { echo "$(CONSOLE_DIR)/apps/web-ele/dist/index.html 不存在"; exit 1; }
	@rm -rf internal/webassets/console/* internal/webassets/classic
	@cp -r "$(CONSOLE_DIR)/apps/web-ele/dist/." internal/webassets/console/
	@echo ">> 已放入 internal/webassets：控制台 $$(du -sh internal/webassets/console | cut -f1)"

web-assets-clean:
	@find internal/webassets/console -mindepth 1 ! -name .keep -delete
	@rm -rf internal/webassets/classic

# ---- 开源核心 / 官方包两种构建（见 docs/editions.md）----
# 不带标签 = 开源核心（全部功能，不含收费插件）；-tags paidplugins = 官方包（多带闭源收费插件）
build-paid:
	@go build -tags $(PAID_TAGS) ./... && echo ">> 官方包构建（-tags $(PAID_TAGS)）能编译"

vet-paid:
	@go vet -tags $(PAID_TAGS) ./...

test-paid:
	@go test -tags $(PAID_TAGS) ./...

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

# 打包、发布、开源导出、「开源核心不含收费插件」检查这些内部目标在 Makefile.release 里。
# 那个文件和它调用的脚本不进开源仓库，所以用 -include：没有它时上面的目标照常可用。
-include Makefile.release

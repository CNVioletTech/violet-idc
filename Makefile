# 紫薇 IDC 业务管理系统：一条命令从源码编出单文件可执行程序（全部功能；不含官方的闭源收费插件）。
#
#   make            构建控制台（console/）→ 放进后端内嵌目录 → 编出 backend/smart
#   make web        只构建控制台
#   make backend    只编后端（控制台产物已经放好时）
#   make test       后端单元测试
#
# 需要：Go 1.25+、Node.js 22+、pnpm 10+。目录说明见 README.md「从源码构建」。
SHELL := /bin/bash
.PHONY: all web backend test clean

all: web backend

web:
	rm -rf console/apps/web-ele/dist  # vite 不清空产物目录，旧构建的文件会一起嵌进二进制
	cd console && pnpm install && pnpm run build:ele
	find backend/internal/webassets/console -mindepth 1 ! -name .keep -delete
	cp -r console/apps/web-ele/dist/. backend/internal/webassets/console/

backend:
	cd backend && go build -trimpath -o smart .
	@./backend/smart --version

test:
	cd backend && go test ./...

clean:
	find backend/internal/webassets/console -mindepth 1 ! -name .keep -delete
	rm -f backend/smart

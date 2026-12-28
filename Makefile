# 仓库级 Makefile
#
# 常用流程：
#   初始化 Git hooks：make init
#   全仓生成：make gen
#   全仓检查：make check
#   统一打包：make package
#   Docker 镜像：make docker-build

.PHONY: help init hooks check gen \
	build build-backend build-frontend package package-backend package-frontend \
	i18n i18n-check i18n-add _i18n-sync _i18n-openapi \
	menu-sort menu-sort-fix \
	docker-check docker-buildx-check docker-config docker-build docker-push docker-push-hw docker-push-harbor docker-run docker-stop \
	tag

# 统一递归 Make 输出，避免显示目录进入提示和终端控制符。
MAKEFLAGS += --no-print-directory
NO_COLOR := 1
FORCE_COLOR := 0
export NO_COLOR FORCE_COLOR

# ===== 公共路径与参数 =====

BACKEND_DIR ?= backend
FRONTEND_DIR ?= frontend
PYTHON ?= python3
VERSION ?=

# ===== 国际化参数 =====

I18N_LOCALE ?=
I18N_SOURCE_LOCALE ?= zh-CN
I18N_LOCALES ?= $(shell $(PYTHON) -c 'from pathlib import Path; print(",".join(p.stem for p in sorted(Path("$(BACKEND_DIR)/internal/i18n/assets").glob("*.json")) if p.stem != "$(I18N_SOURCE_LOCALE)"))')
I18N_OFFLINE ?= 0
I18N_AUTO_TRANSLATE ?= 1
I18N_AUTO_LOCALIZE ?= $(I18N_AUTO_TRANSLATE)
I18N_MIGRATION_VERSION ?=
OPENAPI_INPUT ?= backend/internal/openapi/assets/openapi.yaml
OPENAPI_OUTPUT_DIR ?= backend/internal/openapi/assets
OPENAPI_I18N_CONTENT ?= backend/internal/i18n/assets frontend/admin/packages/core/src/locales

# ===== 统一构建与打包参数 =====

CGO_ENABLED ?= 0
GOOS ?= linux
GOARCH ?= amd64
APP_ENV ?=
BUILD_FLAGS ?=
BINARY ?= bin/server
BACKEND_PACKAGE_NAME ?= backend-$(GOOS)-$(GOARCH)
BACKEND_ARCHIVE ?= dist/$(BACKEND_PACKAGE_NAME).tar.gz

# ===== Docker 参数 =====

DOCKER ?= docker
DOCKER_CONTEXT ?= backend
DOCKERFILE ?= backend/Dockerfile
DOCKER_PLATFORMS ?= linux/amd64,linux/arm64
# 双架构镜像写入本地容器镜像存储，并明确使用 Docker media types。
DOCKER_LOCAL_OUTPUT ?= --output type=image,oci-mediatypes=false,store=true
DOCKER_GOPROXY ?= https://proxy.golang.org,direct
IMAGE ?= kratos/kratos-admin
DOCKER_PUSH_IMAGE ?= swr.cn-north-4.myhuaweicloud.com/liujitcn/$(IMAGE)
HARBOR_PUSH_IMAGE ?= harbor.newcapec.cn/zhihuinengyuan/$(IMAGE)
PROJECT_VERSION_FILE ?= $(BACKEND_DIR)/internal/const/project.go
PROJECT_VERSION := $(shell sed -n 's/^[[:space:]]*Version[[:space:]]*=[[:space:]]*"\([^"]*\)".*/\1/p' "$(PROJECT_VERSION_FILE)")
TAG ?= $(PROJECT_VERSION)
DOCKER_BUILD_ARGS ?=
CONTAINER_NAME ?= kratos-admin
DOCKER_NETWORK ?= bridge
DOCKER_HTTP_PORT ?= 7001
DOCKER_GRPC_PORT ?= 6001
DOCKER_DATA_DIR ?= backend/data
DOCKER_LOG_DIR ?= backend/logs
DOCKER_BACKUP_DIR ?= backend/backups
DOCKER_CONFIG_DIR ?= backend/configs
DOCKER_RUN_ARGS ?=

# ===== 环境初始化 =====

# 初始化仓库 Git hooks；具体工具和依赖由 backend/frontend 各自安装。
init:
	@$(MAKE) hooks

# 启用 Git hooks（提交前执行管理端暂存文件检查）。
hooks:
	@chmod +x scripts/githooks/*
	@git config core.hooksPath scripts/githooks
	@echo "==> Git hooks 已启用: scripts/githooks"

# ===== 全仓生成与检查 =====

# 按后端、前端、语言包和 OpenAPI 的顺序生成全仓产物。
gen:
	@echo "==> 开始生成全仓代码与文档产物"
	@$(MAKE) -C "$(BACKEND_DIR)" gen
	@$(MAKE) -C "$(FRONTEND_DIR)" ts
	@$(MAKE) i18n
	@echo "==> 全仓代码与文档产物生成完成"

# 按 Backend、Frontend 和国际化一致性的顺序执行全仓检查。
check:
	@echo "==> 开始检查全仓代码与文档"
	@$(MAKE) -C "$(BACKEND_DIR)" check
	@$(MAKE) -C "$(FRONTEND_DIR)" check
	@$(MAKE) i18n-check
	@echo "==> 全仓检查完成"

# ===== 统一构建与打包 =====

# 只构建后端二进制。
build-backend:
	@echo "==> 开始构建 Backend"
	@$(MAKE) -C "$(BACKEND_DIR)" build \
		CGO_ENABLED="$(CGO_ENABLED)" GOOS="$(GOOS)" GOARCH="$(GOARCH)" \
		BUILD_FLAGS="$(BUILD_FLAGS)" BINARY="$(BINARY)"

# 只构建三个前端 H5 宿主；微信小程序产物由 frontend/build-mp-weixin 单独构建。
build-frontend:
	@echo "==> 开始构建 Frontend H5"
	@$(MAKE) -C "$(FRONTEND_DIR)" build-h5

# 构建后端二进制和三个前端 H5 宿主。
build: build-backend build-frontend
	@echo "==> 全仓构建完成"

# 打包后端二进制与运行配置。
package-backend:
	@echo "==> 开始打包 Backend"
	@$(MAKE) -C "$(BACKEND_DIR)" package-binary \
		CGO_ENABLED="$(CGO_ENABLED)" GOOS="$(GOOS)" GOARCH="$(GOARCH)" \
		BUILD_FLAGS="$(BUILD_FLAGS)" BINARY="$(BINARY)" \
		PACKAGE_NAME="$(BACKEND_PACKAGE_NAME)" ARCHIVE="$(BACKEND_ARCHIVE)"

# 打包全部前端 npm 包。
package-frontend:
	@echo "==> 开始打包 Frontend npm 包"
	@$(MAKE) -C "$(FRONTEND_DIR)" package

# 按后端压缩包、前端 npm 包的顺序完成统一打包。
package: package-backend package-frontend
	@echo "==> 全仓发布包已生成"

# ===== 国际化 =====

# 只读检查全部语言包、注册文件、SQL 翻译和 OpenAPI。
i18n-check:
	@echo "==> 检查国际化资源"
	@$(PYTHON) -m unittest discover -s scripts -p 'test_verify_i18n.py'
	@$(PYTHON) scripts/verify_i18n.py \
		--source-locale "$(I18N_SOURCE_LOCALE)" \
		--locales "$(I18N_LOCALES)"
	@echo "==> 国际化资源检查完成"

# 同步语言包集合、前端注册文件和代码生成语言目录。
_i18n-sync:
	@echo "==> 同步国际化资源"
	@$(PYTHON) scripts/sync_locales.py --write
	@echo "==> 国际化资源同步完成"

# 新增指定语言的翻译草稿和初始化译文（需人工复核）。
i18n-add:
	@test -n "$(I18N_LOCALE)" || (echo "请指定 I18N_LOCALE，例如 make i18n-add I18N_LOCALE=de-DE" && exit 1)
	@$(PYTHON) scripts/generate_locale_drafts.py \
		--write \
		--machine \
		--merge \
		--locale "$(I18N_LOCALE)" \
		$(if $(strip $(I18N_MIGRATION_VERSION)),--migration-version "$(I18N_MIGRATION_VERSION)",) \
		$(if $(filter 1 true,$(I18N_OFFLINE)),--offline,)

# 生成 OpenAPI 源文档和多语言 YAML。
_i18n-openapi:
	@echo "==> 生成多语言 OpenAPI 文档"
	@$(MAKE) -C "$(BACKEND_DIR)" openapi
	@$(PYTHON) scripts/generate_openapi_locales.py \
		--input "$(OPENAPI_INPUT)" \
		--output-dir "$(OPENAPI_OUTPUT_DIR)" \
		--source-locale "$(I18N_SOURCE_LOCALE)" \
		--locale "$(I18N_LOCALES)" \
		$(foreach content,$(OPENAPI_I18N_CONTENT),--i18n-content "$(content)") \
		$(if $(filter 1 true,$(I18N_AUTO_LOCALIZE)),--auto-i18n,) \
		$(if $(filter 1 true,$(I18N_OFFLINE)),--offline,)
	@find "$(OPENAPI_OUTPUT_DIR)" -type f -name '*.yaml' -exec perl -pi -e 's/BaseI18N/BaseI18n/g; s/baseI18N/baseI18n/g' {} +
	@echo "==> OpenAPI v3 多语言文档生成完成"

# 一键同步语言包、生成 OpenAPI 并执行完整校验；缺失译文会明确报错。
i18n:
	@$(MAKE) _i18n-sync
	@$(MAKE) _i18n-openapi
	@$(MAKE) i18n-check
	@echo "==> 国际化生成与校验完成"

# ===== 菜单种子 =====

# 只读检查菜单排序与编号位置规则的一致性，不一致时命令失败。
menu-sort:
	@$(PYTHON) scripts/check_menu_sort.py

# 把不一致的菜单排序回写到种子 SQL；加 MENU_SORT_SQL=1 只打印库同步 UPDATE 语句。
menu-sort-fix:
	@$(PYTHON) scripts/check_menu_sort.py $(if $(filter 1 true,$(MENU_SORT_SQL)),--sql,--fix)

# ===== Docker =====

# 检查 Docker 命令和服务端是否可用。
docker-check:
	@command -v "$(DOCKER)" >/dev/null 2>&1 || (echo "未找到 Docker 命令: $(DOCKER)" && exit 1)
	@"$(DOCKER)" info >/dev/null 2>&1 || (echo "Docker 服务不可用，请确认 Docker Desktop 或 Docker daemon 已启动" && exit 1)
	@echo "==> Docker 可用: $$($(DOCKER) version --format 'client={{.Client.Version}} server={{.Server.Version}}')"

# 检查 Docker Buildx 是否可用。
docker-buildx-check: docker-check
	@"$(DOCKER)" buildx version >/dev/null 2>&1 || (echo "Docker Buildx 不可用，请安装或启用 buildx 插件" && exit 1)

# 检查可由宿主机修改的容器运行配置。
docker-config:
	@test -d "$(DOCKER_CONFIG_DIR)" || (echo "未找到 Docker 配置目录: $(DOCKER_CONFIG_DIR)" && exit 1)

# 构建三端静态资源并将默认双架构 Docker 镜像写入本机。
docker-build: docker-buildx-check
	@test -f "$(DOCKERFILE)" || (echo "未找到 Dockerfile: $(DOCKERFILE)，请通过 DOCKERFILE 指定有效文件" && exit 1)
	@test -n "$(TAG)" || (echo "无法从 $(PROJECT_VERSION_FILE) 读取 Docker 镜像版本，请检查 Version 定义或显式指定 TAG" && exit 1)
	@$(MAKE) build-frontend
	@BUILDKIT_PROGRESS=plain "$(DOCKER)" buildx build $(DOCKER_BUILD_ARGS) \
		--build-arg BUILD_FLAGS="$(BUILD_FLAGS)" \
		--build-arg GOPROXY="$(DOCKER_GOPROXY)" \
		--platform "$(DOCKER_PLATFORMS)" \
		--provenance=false \
		$(DOCKER_LOCAL_OUTPUT) \
		-f "$(DOCKERFILE)" -t "$(IMAGE):$(TAG)" "$(DOCKER_CONTEXT)"
	@echo "==> Docker 双架构镜像已写入本机: $(IMAGE):$(TAG) ($(DOCKER_PLATFORMS))"

# 默认只推送到华为云 SWR，推送两个仓库时显式指定两个目标。
docker-push: docker-push-hw
	@if [ "$(IMAGE):$(TAG)" != "$(DOCKER_PUSH_IMAGE):$(TAG)" ] && "$(DOCKER)" image inspect "$(IMAGE):$(TAG)" >/dev/null 2>&1; then \
		"$(DOCKER)" image rm "$(IMAGE):$(TAG)" >/dev/null; \
		echo "==> 已删除本地构建镜像标签: $(IMAGE):$(TAG)"; \
	fi

# 将本地镜像推送到华为云 SWR。
docker-push-hw: PUSH_IMAGE = $(DOCKER_PUSH_IMAGE)

# 将本地镜像推送到 Harbor。
docker-push-harbor: PUSH_IMAGE = $(HARBOR_PUSH_IMAGE)

docker-push-hw docker-push-harbor: docker-check
	@test -n "$(TAG)" || (echo "无法从 $(PROJECT_VERSION_FILE) 读取 Docker 镜像版本，请检查 Version 定义或显式指定 TAG" && exit 1)
	@"$(DOCKER)" image inspect "$(IMAGE):$(TAG)" >/dev/null 2>&1 || (echo "未找到 Docker 镜像: $(IMAGE):$(TAG)，请先执行 make docker-build TAG=$(TAG)" && exit 1)
	@"$(DOCKER)" tag "$(IMAGE):$(TAG)" "$(PUSH_IMAGE):$(TAG)"
	@"$(DOCKER)" push "$(PUSH_IMAGE):$(TAG)"
	@echo "==> Docker 镜像已推送: $(PUSH_IMAGE):$(TAG)"
	@"$(DOCKER)" image rm "$(PUSH_IMAGE):$(TAG)" >/dev/null
	@echo "==> 已删除本地推送标签: $(PUSH_IMAGE):$(TAG)"
	@if [ "$(lastword $(filter docker-push-hw docker-push-harbor,$(MAKECMDGOALS)))" = "$@" ] && [ "$(IMAGE):$(TAG)" != "$(PUSH_IMAGE):$(TAG)" ]; then \
		"$(DOCKER)" image rm "$(IMAGE):$(TAG)" >/dev/null; \
		echo "==> 已删除本地构建镜像标签: $(IMAGE):$(TAG)"; \
	fi

# 使用宿主机数据和配置目录启动容器。
docker-run: docker-check docker-config
	@test -n "$(TAG)" || (echo "无法从 $(PROJECT_VERSION_FILE) 读取 Docker 镜像版本，请检查 Version 定义或显式指定 TAG" && exit 1)
	@"$(DOCKER)" image inspect "$(IMAGE):$(TAG)" >/dev/null 2>&1 || (echo "未找到 Docker 镜像: $(IMAGE):$(TAG)，请先执行 make docker-build" && exit 1)
	@test -d "$(DOCKER_CONFIG_DIR)" || (echo "未找到宿主机配置目录: $(DOCKER_CONFIG_DIR)" && exit 1)
	@mkdir -p "$(DOCKER_DATA_DIR)"
	@mkdir -p "$(DOCKER_LOG_DIR)" "$(DOCKER_BACKUP_DIR)"
	@if "$(DOCKER)" container inspect "$(CONTAINER_NAME)" >/dev/null 2>&1; then \
		container_status=$$("$(DOCKER)" container inspect -f '{{.State.Status}}' "$(CONTAINER_NAME)"); \
		if [ "$$container_status" = "running" ]; then \
			echo "容器正在运行: $(CONTAINER_NAME)，请先执行 make docker-stop"; \
			exit 1; \
		fi; \
		"$(DOCKER)" container rm "$(CONTAINER_NAME)" >/dev/null; \
		echo "==> 已移除已停止容器: $(CONTAINER_NAME)"; \
	fi
	@"$(DOCKER)" run -d \
		--name "$(CONTAINER_NAME)" \
		--init \
		--restart unless-stopped \
		--network "$(DOCKER_NETWORK)" \
		--add-host "host.docker.internal:host-gateway" \
		-e APP_ENV="$(APP_ENV)" \
		-e VAULT_TOKEN \
		-p "$(DOCKER_HTTP_PORT):7001" \
		-p "$(DOCKER_GRPC_PORT):6001" \
		-v "$(abspath $(DOCKER_DATA_DIR)):/app/data" \
		-v "$(abspath $(DOCKER_LOG_DIR)):/app/logs" \
		-v "$(abspath $(DOCKER_BACKUP_DIR)):/app/backups" \
		-v "$(abspath $(DOCKER_CONFIG_DIR)):/app/configs" \
		$(DOCKER_RUN_ARGS) \
		"$(IMAGE):$(TAG)" \
		./server -c ./configs -e "$(APP_ENV)"
	@echo "==> Docker 容器已启动: $(CONTAINER_NAME)"
	@echo "==> HTTP: http://127.0.0.1:$(DOCKER_HTTP_PORT)"
	@echo "==> gRPC: 127.0.0.1:$(DOCKER_GRPC_PORT)"

# 停止本地 Docker 容器并保留容器数据。
docker-stop: docker-check
	@if ! "$(DOCKER)" container inspect "$(CONTAINER_NAME)" >/dev/null 2>&1; then \
		echo "容器不存在: $(CONTAINER_NAME)"; \
	elif [ "$$($(DOCKER) container inspect -f '{{.State.Status}}' "$(CONTAINER_NAME)")" != "running" ]; then \
		echo "容器已停止: $(CONTAINER_NAME)"; \
	else \
		"$(DOCKER)" stop "$(CONTAINER_NAME)"; \
		echo "==> Docker 容器已停止: $(CONTAINER_NAME)"; \
	fi

# ===== 发布 =====

# 按 API、客户端、后端和前端 npm 的顺序统一升级、提交、打包并发布。
tag:
	@$(MAKE) i18n-check
	@$(PYTHON) scripts/tag_release.py $(if $(strip $(VERSION)),--version "$(VERSION)",)

# ===== 帮助 =====

# 查看仓库级目标及可覆盖参数。
help:
	@echo ""
	@echo "常用流程:"
	@echo "  make init                         初始化 Git hooks"
	@echo "  make gen                          生成后端、前端和文档产物"
	@echo "  make check                        执行 Backend、Frontend 和国际化检查"
	@echo "  make i18n                         同步国际化产物并校验"
	@echo "  make i18n-check                   只读检查国际化完整性"
	@echo "  make i18n-add I18N_LOCALE=de-DE    新增语言翻译草稿（需人工复核）"
	@echo "  make build                        构建后端和三个前端宿主"
	@echo "  make package                      生成后端压缩包和全部 npm 包"
	@echo "  make docker-build                 构建并写入默认 AMD64、ARM64 双架构镜像"
	@echo "  make docker-push                  默认推送到华为云 SWR（同 docker-push-hw）"
	@echo "  make docker-push-hw               按 TAG 推送 Docker 镜像到华为云 SWR"
	@echo "  make docker-push-harbor           按 TAG 推送 Docker 镜像到 Harbor"
	@echo "  make tag VERSION=0.0.1            统一发布 API、客户端、后端和前端（会提交并推送）"
	@echo ""
	@echo "可用目标:"
	@awk '/^[a-zA-Z\-_0-9]+:/ { \
	helpMessage = match(lastLine, /^# (.*)/); \
		if (helpMessage && $$1 !~ /^_/) { \
			helpCommand = substr($$1, 0, index($$1, ":")-1); \
			helpMessage = substr(lastLine, RSTART + 2, RLENGTH); \
			printf "  %-20s %s\n", helpCommand, helpMessage; \
		} \
	} \
	{ lastLine = $$0 }' $(MAKEFILE_LIST)
	@echo ""
	@echo "常用参数（命令行使用 参数=值 覆盖）:"
	@printf "  %-24s %s\n" "VERSION" "发布版本；为空时由发布脚本决定"
	@printf "  %-24s %s\n" "GOOS / GOARCH" "后端和镜像目标平台，当前: $(GOOS) / $(GOARCH)"
	@printf "  %-24s %s\n" "APP_ENV" "Docker 容器运行环境，当前: $(APP_ENV)"
	@printf "  %-24s %s\n" "BINARY" "后端二进制输出，当前: $(BINARY)"
	@printf "  %-24s %s\n" "BACKEND_ARCHIVE" "后端目录内压缩包输出，当前: $(BACKEND_ARCHIVE)"
	@printf "  %-24s %s\n" "I18N_LOCALES" "目标语言，当前: $(I18N_LOCALES)"
	@printf "  %-24s %s\n" "I18N_SOURCE_LOCALE" "源语言，当前: $(I18N_SOURCE_LOCALE)"
	@printf "  %-24s %s\n" "I18N_OFFLINE" "设为 1 时离线生成"
	@printf "  %-24s %s\n" "I18N_AUTO_LOCALIZE" "OpenAPI 是否自动翻译，当前: $(I18N_AUTO_LOCALIZE)"
	@printf "  %-24s %s\n" "IMAGE / TAG" "Docker 镜像；TAG 默认读取服务版本，当前: $(IMAGE):$(TAG)"
	@printf "  %-24s %s\n" "DOCKER_PUSH_IMAGE" "华为云 SWR 推送目标，当前: $(DOCKER_PUSH_IMAGE):$(TAG)"
	@printf "  %-24s %s\n" "HARBOR_PUSH_IMAGE" "Harbor 推送目标，当前: $(HARBOR_PUSH_IMAGE):$(TAG)"
	@printf "  %-24s %s\n" "DOCKER_CONTEXT" "Docker 构建上下文，当前: $(DOCKER_CONTEXT)"
	@printf "  %-24s %s\n" "DOCKERFILE" "Dockerfile 路径，当前: $(DOCKERFILE)"
	@printf "  %-24s %s\n" "DOCKER_PLATFORMS" "Docker 构建平台列表，当前: $(DOCKER_PLATFORMS)"
	@printf "  %-24s %s\n" "DOCKER_LOCAL_OUTPUT" "Docker 本地输出方式，当前: $(DOCKER_LOCAL_OUTPUT)"
	@printf "  %-24s %s\n" "DOCKER_GOPROXY" "Docker 内 Go 模块代理，当前: $(DOCKER_GOPROXY)"
	@printf "  %-24s %s\n" "CONTAINER_NAME" "Docker 容器名，当前: $(CONTAINER_NAME)"
	@printf "  %-24s %s\n" "DOCKER_NETWORK" "Docker 网络，当前: $(DOCKER_NETWORK)"
	@printf "  %-24s %s\n" "DOCKER_HTTP_PORT" "宿主机 HTTP 端口，当前: $(DOCKER_HTTP_PORT)"
	@printf "  %-24s %s\n" "DOCKER_GRPC_PORT" "宿主机 gRPC 端口，当前: $(DOCKER_GRPC_PORT)"
	@printf "  %-24s %s\n" "DOCKER_DATA_DIR" "宿主机数据目录，当前: $(DOCKER_DATA_DIR)"
	@printf "  %-24s %s\n" "DOCKER_LOG_DIR" "宿主机日志目录，当前: $(DOCKER_LOG_DIR)"
	@printf "  %-24s %s\n" "DOCKER_BACKUP_DIR" "宿主机备份目录，当前: $(DOCKER_BACKUP_DIR)"
	@printf "  %-24s %s\n" "DOCKER_CONFIG_DIR" "宿主机配置目录，当前: $(DOCKER_CONFIG_DIR)"
	@echo ""
	@echo "更多命令:"
	@echo "  make -C backend help              查看 Backend 命令"
	@echo "  make -C frontend help             查看 Frontend 命令"

.DEFAULT_GOAL := help

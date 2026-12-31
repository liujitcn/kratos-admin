# kratos-admin

安全部署需要配置环境凭据、脚本操作系统沙箱及授权资源。升级前按 [安全部署与存量修复](docs/安全部署与存量修复.md) 处理保留账号更名、主旁表加密回填、日志留存和协议正文；一次性修复变量在验收后移除。

[简体中文](README.md) | [繁體中文](README.zh-TW.md) | [English](README.en-US.md) | [日本語](README.ja-JP.md)

`kratos-admin` 是一个前后端分离的管理系统仓库，包含 Go + Kratos 后端、Vue 管理后台、uni-app x 应用底座、React/Taro 应用底座、版本化数据库迁移和模块脚手架。

仓库根目录的 `go.work` 连接后端、API 和客户端三个模块；本地生成协议后直接使用本地模块编译和测试；Docker 构建也使用源码内的本地 API 模块。对外发布仍需先发布 API 模块，再更新后端和客户端的 API 依赖版本。

AI 助手通过 Eino 按当前会话选用的插件与具体账号发现工具；空选择可普通聊天。读取操作自动执行，写入或未知效果先显示冻结参数，由本人确认或拒绝；确认有效期为 10 分钟，执行前再次校验插件、账号、工具契约和当前权限。内置 API、本地组件的移动端工具及对外 MCP 保持只读；外部插件按获准的终端策略使用并逐次确认。AI 工具目录不开放脚本执行、代码生成执行、定时任务管理及工作流写入；以后新增命令或代码执行工具必须先接入隔离沙箱。

MCP 服务端和生成的工具注册代码统一使用 `github.com/mark3labs/mcp-go`，保留终端隔离、工具权限校验和只读限制。升级时需同步更新 Core，并通过 `make -C backend api` 重新生成 MCP 工具。

人工确认状态与 checkpoint 保存在 `ai_tool_approval` 表，终止后清空快照。删除会话会在同一事务中作废未完成运行并清空该会话全部审批快照，迟到请求不能重新创建运行或写回快照；已经开始执行的业务调用无法撤销，已产生的业务副作用不会回滚。进程崩溃遗留的生成状态在 10 分钟后，访问消息列表、发送或操作消息时按需标为失败，清除过期运行快照并释放会话；仍有有效运行的消息不会被提前终止。该处理不自动重放业务调用，已产生业务副作用的调用不保证“恰好一次”；失败后重试前需核对业务结果。过期确认在处理或删除消息时失效；首版不提供定时清理过期快照的任务。审批表由已注册的 `AiToolApproval` Model 在启用 `enable_migrate` 时自动创建。存量数据库仍需给管理端 AI 对话菜单补充 `/base.v1.AiMessageService/DecideAiToolApproval` 权限，修改 `v0.0.1` 初始化脚本不会自动重放已有迁移。

模型可配置 `context_window` 控制总上下文容量，`max_input_tokens` 控制单次输入长度，`max_tokens` 控制输出长度；管理端按整数 K Token 展示并提交真实 Token 数，任一限制为0表示不设置应用侧限制，由供应商模型自行约束。Responses 模型的 `reasoning_effort`、`reasoning_summary` 与 `web_search_enabled` 由模型级配置控制，默认不返回思考摘要且不允许联网搜索；需要时可单独开启。较早历史使用来源可验证的滚动摘要，工具结果超限时优先压缩文本结果，保留近期原文，摘要和压缩消耗计入消息Token；超限不静默截断当前问题。关键执行进度保存到 `ai_message_event`，三端刷新或断流通过只读事件接口恢复，不重放工具；普通对话生成与浏览器连接解耦，连接断开后继续执行并落库，SSE 静默期每 15 秒写入注释心跳，用户可通过 `StopAiMessage` 停止生成，停止统一返回可读文案。存量库需启用模型迁移；启动资源同步会为仍授权发送消息的内置管理对话、BI工作台及移动入口幂等补充 `/base.v1.AiMessageService/ListAiMessageEvent` 只读权限，保留自定义 API 与角色菜单；存量库还需由管理员通过菜单管理补充 `/base.v1.AiMessageService/StopAiMessage` 权限，修改 `v0.0.1` 初始化脚本不会自动重放已有迁移，详见 [AI助手设计](docs/AI助手设计.md)。

同一会话只允许重试或编辑最新消息，存在生成中或待确认消息时先处理该消息。客户端断开后普通对话生成继续执行并保存最终结果；用户停止或请求取消后仍会保存已产生的结果状态，可刷新查看；此收尾操作独立于已取消请求，最多等待 30 秒。管理端每轮附件合计最多 20 MiB；含历史、正文和附件编码的上下文输入最多 28 MiB。快照压缩保存在 LONGBLOB 中，MySQL `max_allowed_packet` 至少配置为 64 MiB；超过限额会停止运行并禁止执行待确认写操作。

管理端、uni-app 与 Taro 共用登录认证、Token 权限及本人 AI 对话，可跨端查看和继续。登录统一使用 `/api/v1/base/session` 与 `/api/v1/base/oauth/authorization`；并发登录遵循原登录策略，允许时可同时使用，禁止时后登录撤销已有会话。管理端可维护获准范围内的插件、账号和本人计划，移动端提供查看与使用界面；服务端统一校验角色/API 权限、租户、资源归属及审批。

自动化由唯一内部任务 `base.AiAutomationDispatch` 每分钟唤醒，计划与独立执行记录持久化，浏览器关闭后仍可执行。每次执行保存冻结结果会话，结果只读；“继续讨论”创建普通会话。停止本次不改变后续计划，已发出的操作不能保证撤销，结果未知时先核对外部结果。默认通知分类 `ai_automation` 仅投递站内信，不绑定外部消息通道。新增默认任务、分类和菜单权限均归入 `v0.0.1`；存量数据库不会自动重放这些初始化记录。

## 已实现能力

- 账号密码、验证码、OAuth、TOTP/WebAuthn 多因素认证、JWT 刷新、租户和 Casbin 权限。
- TOTP 多因素认证、一次性恢复码和 `disabled`、`optional`、`all_required` 全局策略。
- 开放授权客户端管理：客户端按租户绑定，凭据换取 Bearer Token，并由 operation 拦截器和 HTTP 加解密 Filter 校验租户、状态、IP 白名单、JSON API 白名单及协议密文。
- 用户、角色、部门、岗位、菜单、字典、配置、任务、文件资产、日志、地区、API 和迁移记录管理。
- 上传文件默认需要登录访问；文件地址仍使用 `/data/...`，浏览器原生 `src` 请求通过 HttpOnly 访问令牌 Cookie 鉴权，显式公开的文件可匿名访问。
- 后台工作台提供用户/角色概览、登录趋势、登录结果和操作动作分布统计。
- 消息分类、租户内定向/全员站内信、收件箱已读/归档、Redis 投递恢复和 Admin/uni-app/Taro 消息中心。
- Proto 驱动的 HTTP、gRPC、OpenAPI、Agent Tool、MCP Tool 和 TypeScript RPC 生成。
- 管理端 `system.admin.v1.DatabaseService` 统一提供宿主数据源选项、表和字段元数据，以及宿主/独立连接测试；BI 的模型发现、代码生成的已配置标记和脱敏筛选仍由业务服务负责。
  - 存量环境升级时，将菜单中的 `BaseTableSourceService` 授权替换为 `DatabaseService` 的同名方法授权，`TestBiSource` 替换为 `DatabaseService/TestConnection`，`ListCodeGenDatabaseColumn` 替换为 `DatabaseService/ListTableColumns`。已执行的 `v0.0.1` 初始化脚本不会自动重放。
  - 为代码生成的字段配置（`97501000`）、Proto 配置（`97501500`）和页面预览（`97502000`）菜单授予 `/system.admin.v1.DatabaseService/OptionBaseTable`；新增（`97500501`）和编辑（`97500502`）表配置仍需保留 `/system.admin.v1.CodeGenTableService/ListCodeGenDatabaseTable`。完成授权调整后同步权限。
- AI 会话、流式消息、附件、工具调用、重试、再生成和分支会话。
- AI 长期记忆完整闭环：`ai_memory` 保存记忆版本，`ai_memory_job` 负责可靠提取任务，`ai_memory_audit` 保留变更审计，定时触发复用 `base_job`；支持候选确认、跨会话召回、冲突替换、过期和遗忘。详见 [AI 助手设计](docs/AI助手设计.md)。
- 管理端 AI 工作区提供插件和账号、定时自动化及文件管理。可配置 Gotenberg MCP 作为文档转换工具，符合转存条件的产物登记到文件工作区。
- 宿主结构化任务可在每次执行时调用 `backend.StructuredModels.DefaultRunner()`，使用与 AI 助手共享的首个可用聊天模型。无可用模型时，`Enabled()` 返回 `false`。
- AI 供应商与模型管理：供应商弹窗内维护模型子列表、`chat` 到 `audio` 分类枚举、模型连通性测试；AI 知识库可使用独立 PostgreSQL 数据源，支持文档上传、切片、embedding 入库与检索增强对话。
- BI 分析与智能问数：先保存数据库连接，再发现并勾选表结构，通过关系画布配置多表语义模型；查询使用受控维度、指标和服务端租户范围。一个模型支持按日历粒度和部门层级组合统计，BIGINT 毫秒时间戳可配置为日期维度。AI 对话与 BI 页面统一使用语义问数，可从结果调整分组和时间、保存卡片、发布仪表盘。问数、调整、预览、卡片和仪表盘执行统一记录到 `bi_query`。BI 前端依赖 System 的共享模型选择与历史记录组件，问数使用当前选择的模型；通过 System 的 AI 扩展注册建卡弹窗，System 无需依赖 BI。详见 [BI 与智能问数设计](docs/BI与智能问数设计.md)。
- 敏感字段全链路加密：前端以 SecretCrypto 临时公钥加密提交，服务端解密后对 API Key、OAuth/消息 Provider 凭据等列信封加密落库，管理端通过“眼睛”按需查看明文。
- 审批工作流支持可视化流程、申请表单、会签或签、转办加签、审批委托及脚本节点。默认初始化提供新增租户和新增租户项目的审批流程。详见 [工作流接入指南](docs/工作流接入指南.md)。
- 管理端代码生成配置、预览、生成进度和还原。
- 运行日志浏览：实时控制台 SSE、历史日志查询、级别和关键字筛选及历史原文件下载。
- 登录来源策略（全局及租户/用户定向规则）、密码复杂度策略、按策略启用多设备登录、独立会话超时与撤销、本人登录记录、平台在线会话管理、审计日志异步落库与保留清理、受控 MySQL 备份恢复任务。
- 可组合的后端模块；后端通过统一装配入口注册协议服务、静态资源、任务、SSE 和队列消费者。
- 管理端、uni-app、Taro 和后端错误目录的语言集合由语言包自动发现；动态菜单、字典和代码生成同步支持所有已注册语言。
- 管理端支持在“系统管理 / 基础管理 / 国际化自定义翻译”中按租户、位置、语言和语言键覆盖固定界面文案，登录后加载当前租户数据，默认语言包作为未配置时的回退。

仓库不包含商城、订单、支付或推荐等业务模块。

BI 统一为问数、数据卡片、仪表盘组合和工作台入口：卡片关联真实查询记录，支持13类图表、指标卡和指标网格；仪表盘发布时固定卡片配置，工作台按用户保存仪表盘快捷入口，共享内容按访问者权限重新取数。

BI 卡片保存一份参数化 SQL 执行定义。公共指标按数据源统一公式、单位和修订号；在卡片中修改公式需要卡片编辑权及数据源模型管理权，并先成功预览。保存时原子同步全部引用卡片；旧发布快照停止取数并提示重新发布，历史执行记录保留原结果。完整 SQL 只读，维度、筛选和关联仍通过既有配置维护。详见[详细设计](docs/BI卡片SQL与公共指标详细设计.md)。

## 目录

| 目录 | 说明 | 文档 |
| --- | --- | --- |
| `backend` | Kratos 服务、Proto、GORM、迁移、任务和静态资源托管。 | [backend/README.md](backend/README.md) |
| `frontend/admin` | 管理端 workspace，包含默认宿主、core、System、RAG、BI 和 CLI。 | [frontend/admin/README.md](frontend/admin/README.md) |
| `frontend/uni-app` | uni-app x workspace，包含默认宿主、core、system 和 CLI。 | [frontend/uni-app/README.md](frontend/uni-app/README.md) |
| `frontend/taro-app` | React/Taro workspace，包含默认宿主、core、UI、system 和 CLI。 | [frontend/taro-app/README.md](frontend/taro-app/README.md) |
| `docs` | 当前架构、操作流程和专题说明。 | [docs/README.md](docs/README.md) |

快速确认当前已经实现的后端、管理端和应用端能力，请先阅读[功能总览](docs/功能总览.md)。

开放授权协议的接口范围、拦截器边界和加密扩展点见 [docs/开放授权协议设计.md](docs/开放授权协议设计.md)。

## 环境

- Go `1.27.3` 或更高补丁版本。
- Node.js `24`；管理端及其 CLI 模板使用 `frontend/admin/.nvmrc`，进入该目录后执行 `nvm install && nvm use`。
- pnpm 版本以各 workspace 的 `packageManager` 为准：管理端、uni-app 与 Taro 应用端均为 `10.33.4`。
- 主库默认使用 MySQL，也可配置 TiDB 或 PostgreSQL。Vault 提供运行时密钥，Consul 按需用于服务注册。Redis 按需启用，未配置时单实例使用进程内实现。
- Docker 部署需要可用的 Docker CLI 与 Docker daemon。
- 启用 TOTP 绑定时，`mfa.encryption_key` 有显式值则使用该值，留空时由运行时密钥服务派生；启用 WebAuthn 时还要配置 `mfa.webauthn.rp_id` 与 `mfa.webauthn.rp_origins`。配置文件中的敏感值应使用 `ENC[...]` 保存。
- Buf、protoc 插件、Wire 和 gorm-gen 只在重新生成代码时需要，可通过 `make -C backend init` 安装。

`gorm-gen` 统一根据列元数据处理大文本容量和可空时间；更新生成器后先重新安装，再执行 `make -C backend gorm-gen`。

直接执行 `make` 或 `make help` 查看仓库级命令；Backend 和 Frontend 的完整目标分别使用 `make -C backend help`、`make -C frontend help` 查看。

### 依赖中间件

| 中间件 | 用途 | 配置入口 |
| --- | --- | --- |
| MySQL / TiDB / PostgreSQL | 持久化业务数据并执行迁移。TiDB 复用 MySQL 初始化资源。 | `backend/configs/data.yaml`、`backend/configs/data.tidb.yaml`、`backend/configs/data.pg.yaml` |
| Redis（可选） | 缓存、分布式锁、队列和消息投递；未配置时单实例使用进程内实现。 | `backend/configs/data.yaml`、`backend/configs/full/data.yaml` |
| Consul（按需） | 服务注册与发现。 | `backend/configs/full/registry.yaml` |
| Vault | 应用根密钥管理、配置解密及业务密钥派生。 | `backend/configs/key.yaml`、`backend/configs/full/key.yaml` |

默认启动只读取配置目录顶层的基础 YAML 文件；需要环境覆盖时显式传入 `APP_ENV`，再加载对应的 `<name>.<env>.yaml`。`backend/configs` 是最小启动配置，`backend/configs/full` 是包含全部可选字段的完整配置。启动前应保证已启用的中间件可访问，密钥服务已初始化、已解封，且 `VAULT_TOKEN` 具有读取所需根密钥的权限；部署、初始化和凭据维护由运行环境负责，不与项目启动联动。生产环境应使用安全连接和最小权限凭据。

## 本地启动

按选定的驱动创建业务库，例如默认的 MySQL 主库。

```sql
CREATE DATABASE kratos_admin CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
```

使用 TiDB 或 PostgreSQL 时，填写对应数据库连接，再用 `make -C backend run-minimal APP_ENV=tidb` 或 `make -C backend run-minimal APP_ENV=pg` 加载环境配置。配置和初始化资源见 [数据库与初始化数据设计](docs/数据库与初始化数据设计.md)。

安装前端依赖：

```bash
make -C frontend init
```

如果依赖目录需要完全重建：

```bash
make -C frontend reinstall
```

确认 Vault 已启动并解封，在终端或 IDE 中自行配置有效的 `VAULT_TOKEN` 后启动后端：

```bash
make -C backend run-minimal
```

`run-minimal` 使用 `backend/configs` 的最小配置。需要全部配置字段时使用 `make -C backend run-full`；确认生成产物未变化时可使用 `make -C backend run-only` 直接启动最小配置。完整目标、执行顺序和参数见 [Backend 常用流程](backend/README.md#常用流程)。

启动全部前端开发环境（管理后台、uni-app/Taro H5 和微信小程序）：

```bash
make -C frontend run
```

前端 `run` 启动前会自动清理旧的宿主构建产物；如需手动清理，可执行 `make -C frontend clean`。

也可以按端启动（每个常驻命令都应在独立终端运行）：

```bash
make -C frontend run-admin
cd frontend/uni-app && pnpm dev:h5
cd ../taro-app && pnpm dev:h5
```

| 服务 | 默认地址 |
| --- | --- |
| 后端 HTTP | `http://127.0.0.1:7001` |
| 后端 HTTPS（`APP_ENV=https`） | `https://127.0.0.1:7001` |
| 后端 gRPC | `localhost:6001` |
| 管理后台 | `http://localhost:8848` |
| uni-app x H5 | `http://localhost:5004` |
| Taro H5 | `http://localhost:5002` |

Taro 开发产物位于 `frontend/taro-app/apps/taro-app/dist/dev/<平台>`，微信小程序生产产物位于 `dist/build/mp-weixin`；H5 生产产物仍输出到 `backend/web/taro-app`。微信开发者工具默认使用开发目录，发布时导入生产目录。

uni-app x 微信小程序通过 `frontend/uni-app` 的 `pnpm build:mp-weixin` 构建，产物位于 `apps/uni-app/dist/build/mp-weixin`；构建完成后会检查自定义组件在小程序配置中的注册，避免页面引用了组件却未渲染。

uni-app x 和 Taro 的微信小程序构建会排除 AI 助手页面、个人中心 AI 卡片和站内信 AI 结果入口。H5 和 uni-app x App 仍可使用 AI 助手，入口继续受服务端开关控制。

uni-app x 和 Taro H5 默认分别使用 `5004` 与 `5002`，可以同时启动。局域网设备访问 uni-app 时，将 `localhost` 替换为开发机局域网 IP。

局域网 HTTPS 联调时，在仓库根目录生成共享证书，并让后端使用 HTTPS 环境：

```bash
bash scripts/generate-dev-cert.sh 192.168.1.100
make -C backend run-only APP_ENV=https
```

管理端开发代理需要在本地环境文件中将 `VITE_PROXY` 的后端地址改为 `https://127.0.0.1:7001`；Taro 和 uni-app x H5 需要在各自 `.env.development-h5.local` 中将 `VITE_APP_API_URL` 改为 `https://127.0.0.1:7001`。三端开发代理都会跳过自签名证书校验。

默认迁移提供开发账号 `super / 112233` 和 `admin / 112233`。部署前必须修改默认密码、JWT 密钥、数据库和 Redis 凭据。

## 生成与检查

```bash
make gen
make check
make build
make -C backend fmt
make menu-sort
```

`make gen` 按 Backend、Frontend、语言包和 OpenAPI 的顺序生成全仓产物；`make check` 按 Backend、三个前端 workspace 和国际化的顺序执行检查。根目录 `make build` 构建后端二进制及三个前端 H5 宿主；只构建全部前端（H5 + 微信小程序）可使用 `make -C frontend build`，仅构建 H5 使用 `make -C frontend build-h5`，生成全部 npm 发布包使用 `make -C frontend package`。前端各 `build` 目标开始前会自动清理旧的宿主构建产物，也可单独执行 `make -C frontend clean`。

菜单种子排序遵循「sort 等于本级编号位置的两位数字（一级 1-2 位、二级 3-4 位、三级 5-6 位、四级 7-8 位，数字对为 00 时向后回退）」的约定：`make menu-sort` 只读检查（不一致时失败），`make menu-sort-fix` 把不一致项回写种子 SQL（只改 sort 字段，其余字段写后逐条校验）；`make menu-sort-fix MENU_SORT_SQL=1` 改为打印同步已初始化数据库的 UPDATE 语句。脚本位于 `scripts/check_menu_sort.py`，可脱离 make 单独执行。

`make -C backend fmt` 使用仓库配置的 Go 格式化工具处理后端文件。代码生成任务通过 `FMT_FILE_LIST` 传入文件清单（每行一个 Backend 相对路径），仅格式化本次改写文件；`make -C backend api` 在生成结束时统一规范化协议产物的 Go import 别名，避免全量生成与按文件格式化之间产生无关差异。

后端默认通过 `make -C backend build` 构建 `linux/amd64` 二进制；仓库根目录的 `make package` 会生成包含 `bin/server` 和 `configs` 的后端发布压缩包，并同时生成全部前端 npm 包。目标平台可使用 `GOOS`、`GOARCH` 覆盖。

Docker 镜像通过仓库根目录命令构建：

```bash
make docker-build
make docker-push
make docker-run
make docker-stop
```

Docker 镜像 `TAG` 默认读取 `backend/internal/const/project.go` 中的服务版本，也可以通过命令行显式覆盖。`docker-build` 使用 Docker Buildx 同时构建 `linux/amd64` 和 `linux/arm64`，默认使用 Docker media types、关闭 provenance 附件，并将双架构镜像写入本地容器镜像存储；可用 `DOCKER_PLATFORMS` 和 `DOCKER_LOCAL_OUTPUT` 覆盖平台及输出方式。

`IMAGE` 默认为 `kratos/kratos-admin`。推送时沿用本地镜像的 `TAG`。

- `make docker-push` 等同于 `make docker-push-hw`，只推送到华为云 SWR。`DOCKER_PUSH_IMAGE` 默认为 `swr.cn-north-4.myhuaweicloud.com/liujitcn/$(IMAGE)`。
- `make docker-push-harbor` 只推送到 Harbor。`HARBOR_PUSH_IMAGE` 默认为 `harbor.newcapec.cn/zhihuinengyuan/$(IMAGE)`。
- 要推送到两个仓库，执行 `make docker-push-hw docker-push-harbor`。
- 推送成功后会删除本地推送标签，最后一个推送目标完成后会删除本地构建镜像标签。

Docker 内的 Go 模块下载默认使用官方代理并允许 direct 回源，以保持模块校验一致；需要使用其他代理时可通过 `DOCKER_GOPROXY` 显式覆盖。构建命令先检查 Docker，再重新构建管理后台、uni-app x H5、Taro H5，后端程序由 Docker 多阶段构建按目标架构编译。三个 H5 构建会并行执行；Dockerfile 会复用项目独立的 Go 模块和编译缓存。运行命令发布宿主机 `7001/6001` 端口，将 `backend/data`、`backend/logs`、`backend/backups` 和 `backend/configs` 分别映射到容器的 `/app/data`、`/app/logs`、`/app/backups` 和 `/app/configs`。镜像内包含默认 `configs` 和三端静态资源；容器启动时仅将镜像中的缺失配置补充到宿主机的 `backend/configs`，不会覆盖宿主机已修改的配置，再使用该目录启动服务。静态站点启动时补充到 `backend/data`，已有上传文件不会被清空；后端根据 `oss.root_directory` 将本地对象统一映射到 `/data/`。完整构建参数和运行示例见本节。

Xberg MCP 使用 `docker compose -f docker-compose/xberg/docker-compose.yaml up -d` 启动，MCP HTTP 地址为 `http://192.168.60.83:18001/mcp`；该 Compose 文件只启动 MCP 服务，不影响现有的 Xberg REST 服务。

MarkItDown MCP 使用 `bash docker-compose/markitdown/init.sh` 启动，脚本通过根聚合 Compose 的 `kratos-admin-local` 项目启动 `markitdown-mcp` 服务。MCP HTTP 地址为 `http://192.168.60.83:18003/mcp`。服务只挂载 `docker-compose/markitdown/data`，不带认证且仅绑定私网地址；需要读取的文件先放入该目录。MarkItDown CLI 已包含在同一容器中，可执行 `docker compose --env-file docker-compose/gotenberg/.env -f docker-compose/docker-compose.yaml run --rm --no-deps --entrypoint markitdown markitdown-mcp /workdir/example.docx` 将文件转换为 Markdown。镜像构建固定使用 Microsoft MarkItDown 提交 `ed178952a6672abdfd35b5f9e76a80b6cefc086e`。

Gotenberg 文档转换服务与 MCP 适配器使用 `docker compose --env-file docker-compose/gotenberg/.env -f docker-compose/gotenberg/docker-compose.yaml up -d --build` 启动，Gotenberg 地址为 `http://192.168.60.83:13000`，MCP 地址为 `http://192.168.60.83:18002/mcp`。适配器源码固定在 `avhulst/coolify-gotenberg-mcp` 的提交 `f0c1264`。令牌模板见 `docker-compose/gotenberg/.env.example`。

需要同时启动三套 MCP 时，可使用聚合文件：`docker compose --env-file docker-compose/gotenberg/.env -f docker-compose/docker-compose.yaml up -d --build`。

使用 Harbor 中已发布的四个镜像时，首次部署先登录私有镜像仓库，并从令牌模板创建 `docker-compose/gotenberg/.env`（已有配置直接复用）：

```bash
docker login harbor.newcapec.cn
cp -n docker-compose/gotenberg/.env.example docker-compose/gotenberg/.env
```

Harbor 部署服务器默认使用 `192.168.106.113`。在 `.env` 中填写实际的 `MCP_AUTH_TOKEN`，并将地址配置更新为：

```dotenv
LAN_IP=192.168.106.113
PUBLIC_BASE_URL=http://192.168.106.113:18002
ALLOWED_HOSTS=192.168.106.113:18002,192.168.106.113
```

随后在仓库根目录一键拉取并启动四个服务：

```bash
docker compose --env-file docker-compose/gotenberg/.env -f docker-compose/docker-compose.harbor.yaml up -d --pull always
```

Harbor Compose 与本地聚合 Compose 复用同一项目名称、容器名称、端口与数据目录，可以切换使用。

### 阿里云 ACK 部署 MCP 服务

使用 [ACK 部署清单](docker-compose/k8s-ack.yaml)，从华为云 SWR 拉取四个镜像，由 `mcp-services` Deployment 在同一个 Pod 内运行四个容器。其中 Xberg 使用 `1.3.9`。部署到 `zhny` 命名空间，直接复用该命名空间已有的 `liujitcn-hw` 镜像拉取 Secret。

如果之前已部署四个独立 Deployment，在 ACK 控制台选择 `zhny` 命名空间，进入「工作负载 > 无状态」和「服务与路由 > 服务」，删除旧的 `xberg-mcp`、`gotenberg`、`gotenberg-mcp`、`markitdown-mcp` 工作负载和 Service。彻底清空旧部署时，还可删除专用的 `xberg-data`、`gotenberg-mcp-data`、`markitdown-data` PVC、`gotenberg-mcp-auth` Secret 和旧的 `mcp-services` ServiceAccount。删除 PVC 可能永久丢失数据，需确认后操作。保留镜像拉取 Secret `liujitcn-hw`。

通过控制台部署步骤：

1. 进入 ACK 集群的「工作负载 > 无状态」，选择 `zhny` 命名空间，点击「使用 YAML 创建资源」，选择自定义模板。
2. 复制 `docker-compose/k8s-ack.yaml` 的完整内容。文件已配置认证令牌和签名密钥，请妥善保管。如果 `gotenberg-mcp-auth` 已存在，可省略第一个 Secret 文档，继续使用已有令牌。
3. 点击创建，等待 `mcp-services` 的 Pod 显示 `4/4` 就绪，并在「服务与路由 > 服务」查看 Service。若原 `mcp-services` 已创建，可编辑工作负载 YAML，删除 `spec.template.spec.volumes` 和各容器的 `volumeMounts`，保存后等待新 Pod 就绪。

工作目录直接使用容器可写文件系统，无需挂载卷、PVC 和 StorageClass。旧的未绑定 PVC 可在确认无需保留后删除。容器被替换或 Pod 被重建时，容器内运行时生成的数据可能丢失。四个服务均使用 ClusterIP，仅供集群内访问，跨命名空间时使用完整 Service DNS（假定集群域名为 `cluster.local`）。

| 服务 | 集群内访问地址 |
| --- | --- |
| Xberg MCP | `http://xberg-mcp.zhny.svc.cluster.local:8001/mcp` |
| Gotenberg | `http://gotenberg.zhny.svc.cluster.local:3000` |
| Gotenberg MCP | `http://gotenberg-mcp.zhny.svc.cluster.local:8000/mcp` |
| MarkItDown MCP | `http://markitdown-mcp.zhny.svc.cluster.local:8000/mcp` |

四个容器共享 Pod 网络，Gotenberg MCP 通过 `http://127.0.0.1:3000` 调用 Gotenberg。生产 ACK 通过 Traefik 仅暴露签名文件下载路径 `https://shfwpt2.jxmaster.cn/gotenberg-mcp/files/...`，MCP API 仍只走集群内 Service；AI 出站安全配置需允许 `shfwpt2.jxmaster.cn`，不能把集群私网 URL 作为生成文件回取地址。MarkItDown MCP 的容器端口调整为 `8002`，Service 端口仍为 `8000`，避免和 Gotenberg MCP 冲突。清单使用单副本部署，各容器使用镜像内的工作目录。四个服务共享 Pod 生命周期和就绪状态。

这批镜像可用 `make -C docker-compose docker-build` 构建 amd64/arm64 双架构版本（上游镜像经 FROM 换壳转为 Docker manifest list，自建镜像按上述提交 pin 源码构建），再经 `make -C docker-compose docker-push` 推送华为云 SWR 与 Harbor（tag 与 Compose 引用一致），推送成功后会删除对应的本地镜像标签。支持按仓库 `docker-push-harbor` / `docker-push-hw` 或按镜像单独推送，速览见 `make -C docker-compose help`。

`I18N_LOCALES` 使用逗号分隔的 BCP 47 语言代码列表（默认从后端语言包自动发现，排除主语言），控制 OpenAPI 的目标语言。`make i18n` 生成 OpenAPI 多语言 YAML。离线生成使用 `I18N_OFFLINE=1 make i18n`。

`backend/api/gen`、`backend/internal/data/gen`、各前端包的 `src/rpc`、OpenAPI 及 `wire_gen.go` 都是生成产物，不得手工修改。所有前端 RPC 的 Buf 配置统一位于 `backend/api`，管理端通过 `make -C frontend ts-admin` 生成，应用端分别通过 `make -C frontend ts-uni-app` 和 `make -C frontend ts-taro-app` 生成；需要一次生成三端时执行 `make -C frontend ts`，全仓生成使用根目录 `make gen`。

`make -C backend gen` 会生成 `backend/internal/module` 的业务模块装配和 `backend/internal/cmd/server` 的独立启动 Wire 产物；单独刷新前者使用 `make -C backend public-wire`，单独刷新自定义组合根可通过 `WIRE_DIR` 指定包含 `wire.go` 的目录。

后端通过统一装配入口注册模块、资源、定时任务、SSE 流和队列消费者；独立服务入口复用统一注册逻辑。

`make i18n` 会在生成 `openapi.yaml` 后同步生成 `openapi.en-US.yaml`、`openapi.zh-TW.yaml` 和 `openapi.ja-JP.yaml`。默认资源来自本仓库后端错误目录和三个前端语言包；未命中的文案默认自动翻译，设置 `I18N_AUTO_LOCALIZE=0` 可关闭自动翻译。无网络环境使用 `I18N_OFFLINE=1 make i18n`。

## 国际化

日常只需 `make i18n`（同步、生成并校验），提交或 CI 检查用 `make i18n-check`（只读）。检查涵盖三个前端的静态 key 引用、后端错误文案（含 `errorsx.WrapInternal`）和 Proto CEL 校验 ID，以及 MySQL/PostgreSQL 译文的默认源记录和一致性。新增语言时使用 `make i18n-add I18N_LOCALE=de-DE` 生成草稿，人工复核后再执行 `make i18n`；OpenAPI 默认自动发现已有语言包，也可通过 `I18N_LOCALES` 限定目标语言。

| 需要维护的内容 | 源文件 |
| --- | --- |
| 管理端、uni-app、Taro 的固定界面文案 | 各端 core 与业务模块的 `src/locales/*.json` |
| 后端错误提示、代码生成模板文案 | `backend/internal/i18n/assets/*.json` |
| 菜单、字典、配置、任务等动态资源译文 | `backend/migration/assets/v0.0.1/mysql/i18n.*.up.sql`，运行时存储于 `base_i18n` |
| 管理端固定界面文案的租户级覆盖 | `base_i18n_custom`，登录后由认证配置接口加载当前租户数据 |
| API 文档标题、说明和字段描述 | Proto 中文说明及 `scripts/local_openapi_i18n.py` 本地术语映射 |
| 已提供多语言版本的迁移说明和项目文档 | 相应的 `README.<locale>.md` 等文档 |

修改固定文案时须补齐该模块各语言的相同 key 和占位符。`make i18n` 不会自动补齐缺失的界面译文；同步发现缺失会直接失败。`src/locales/generated.ts` 等语言注册文件和 `openapi.<locale>.yaml` 是生成产物，不手工维护。初始化 SQL 的变化不会自动覆盖已执行迁移的数据库译文。

完整说明见 [国际化设计与语言扩展](docs/国际化设计与语言扩展.md)。

语言包定义系统能够渲染的语言集合，`base_language` 表只负责运行时启用状态、名称、排序和主语言配置。管理端语言偏好保存为 `kratos-admin:locale`，uni-app 和 Taro 保存为 `kratos-app:locale`；所有 HTTP、刷新令牌、fetch、SSE、uni.request 和 Taro.request 请求都会发送规范化的 `Accept-Language`。固定文案由各 workspace 的 core/System JSON 语言包维护，动态菜单和字典由后端翻译表按请求语言解析，缺少当前语言译文时回退主语言。

新增语言不需要修改 Go、TypeScript 或模块注册代码：在 `backend/internal/i18n/assets`、三个 workspace 的 core 和各业务模块语言包目录中增加同名 JSON，然后执行 `make i18n`。脚本会校验语言集合、语言键和占位符，并生成各前端注册文件、Element Plus 和 Day.js 映射。语言名称、排序、启用状态和主语言由 `base_language` 数据库记录提供；新增语言的完整文件清单和迁移流程见 [国际化设计与语言扩展](docs/国际化设计与语言扩展.md)。需要把语言加入新部署数据库时，直接更新唯一的 `v0.0.1` 初始化迁移；已有数据库的启用状态不会被迁移覆盖。

动态资源的主语言由 `base_language.is_primary` 配置。创建或更新菜单、字典、字典项和系统配置时，后端按请求 `Accept-Language` 将输入文本转换为主语言写入主表；请求语言不是主语言时，原文写入对应翻译表，其他已启用非主语言也只保存在翻译表。系统配置名称、菜单标题、字典名称和字典项标签支持在管理端点击名称打开翻译弹窗，文本/富文本配置值支持运行时翻译回退。

## 发布

[CI](.github/workflows/ci.yml) 检查推送到 `main` 的提交和面向 `main` 的拉取请求。[镜像发布](.github/workflows/release.yml) 只在推送与后端版本一致的根标签 `vX.Y.Z` 时，检查并发布 `linux/amd64` 和 `linux/arm64` 镜像到 `swr.cn-north-4.myhuaweicloud.com/liujitcn/kratos/kratos-admin:X.Y.Z`。

在仓库的 Actions Secrets 中配置 `SWR_USERNAME` 和 `SWR_PASSWORD`。从 Actions 选择「华为云 SWR 镜像发布」并在 `main` 手动运行，可验证登录和双架构构建，不会推送镜像。

统一发布会更新并发布 12 个 npm 包：

- `@liujitcn/kratos-admin-core`
- `@liujitcn/kratos-admin-system`
- `@liujitcn/kratos-admin-rag`
- `@liujitcn/kratos-admin-bi`
- `@liujitcn/kratos-admin-cli`
- `@liujitcn/kratos-uni-app-core`
- `@liujitcn/kratos-uni-app-system`
- `@liujitcn/kratos-uni-app-cli`
- `@liujitcn/kratos-taro-app-core`
- `@liujitcn/kratos-taro-app-ui`
- `@liujitcn/kratos-taro-app-system`
- `@liujitcn/kratos-taro-app-cli`

```bash
make tag VERSION=0.0.30
```

`make tag` 先执行只读的 `make i18n-check`，检查语言包、SQL 翻译脚本和 OpenAPI 多语言文档。请在远程默认分支上执行。发布版本以 `origin` 的 tag 为准，脚本会保留本地同名 tag。若 `backend/api` 有未提交改动，脚本先单独提交该目录并推送 `backend/api/vX.Y.Z`，再统一更新 Go 模块依赖、后端服务和各 npm 包的版本。后端测试和前端打包通过后，脚本将版本变更和工作区的其他改动一起提交并推送，再依次推送 `backend/client/vX.Y.Z`、`backend/vX.Y.Z`、`vX.Y.Z` 和 `npm/vX.Y.Z`。`npm/vX.Y.Z` 触发 `.github/workflows/publish-npm.yml`，通过 npm Trusted Publishing 发布以上 12 个包。三个默认宿主为私有包。Docker 构建默认使用后端服务版本作为镜像 tag。本机需要可用的 `git`、`gh` 和 GitHub 登录态。

发布中断后，可用原版本重新执行 `make tag VERSION=X.Y.Z`。已有 API tag 对应的目录内容必须一致。最终版本提交已生成时，脚本会继续推送该提交及缺失的标签。若中断后编辑了文件，先保存后续改动再续跑。需要确认当前会发布或续跑哪个版本时，可以执行 `python3 scripts/tag_release.py --dry-run`。

只做本地 npm 发布时：

```bash
pnpm login
make -C frontend publish
```

发布脚本会跳过 registry 中已存在的同版本包，支持失败后重试。私有 registry 可通过 `NPM_REGISTRY`、`NPM_ACCESS` 和 `NPM_TAG` 覆盖。

## 文档

| 主题 | 文档 |
| --- | --- |
| 功能总览 | [docs/功能总览.md](docs/功能总览.md) |
| 总体架构 | [docs/系统总体设计.md](docs/系统总体设计.md) |
| 新能力接入 | [docs/服务接入指南.md](docs/服务接入指南.md) |
| 数据库迁移 | [docs/数据库与初始化数据设计.md](docs/数据库与初始化数据设计.md) |
| 参数校验 | [docs/接口参数校验设计.md](docs/接口参数校验设计.md) |
| 登录和密码 | [docs/登录与密码加密流程.md](docs/登录与密码加密流程.md) |
| 敏感字段加密 | [docs/敏感字段加密设计.md](docs/敏感字段加密设计.md) |
| AI 助手 | [docs/AI助手设计.md](docs/AI助手设计.md) |
| AI 助手配置 | [助手名称、欢迎区、输入框提示语、图标和行为指令](docs/AI助手配置设计.md) |
| BI 与智能问数 | [docs/BI与智能问数设计.md](docs/BI与智能问数设计.md) |
| 审批工作流 | [docs/工作流接入指南.md](docs/工作流接入指南.md) |
| 站内信 | [docs/站内信设计.md](docs/站内信设计.md) |
| 管理端组件 | [docs/前端组件清单.md](docs/前端组件清单.md) |
| 国际化设计与语言扩展 | [docs/国际化设计与语言扩展.md](docs/国际化设计与语言扩展.md) |
| 安全策略与运维任务 | [docs/安全策略与运维任务.md](docs/安全策略与运维任务.md) |

管理端 Demo 演示提供组件文档页 `kratos-admin/demo/docs/index`，展示已启用模块的自定义组件。修改组件参数后，在 `frontend/admin` 执行 `pnpm generate:component-docs`，并用 `pnpm test:component-docs` 检查元数据与源码覆盖。


创建业务项目时，三端 `packages/cli` 独立生成完整前端，包含语言注册、宿主生命周期及检查构建工具。脚手架只负责生成当前仓库约定的前端 workspace、模块清单和构建脚本。
三端支持本地 `system`，无需临时模块名或生成后的文件补写。CLI 更新需先发布到 npm，Go 的精确版本调用才能使用新能力。

代码生成器从当前项目的 `backend/go.mod`、目标目录包声明和前端业务模块 `package.json` 读取真实导入路径。外部宿主生成单表 CRUD 时，会同步接入数据层 ProviderSet、模型和服务注册，再执行 GORM、协议、RPC 与 Wire 生成命令。

Backend 的 `NewModules` 与 `NewStreams` 共享宿主注入的 `*backend.CodeGenManager`；通过 `backend.ProviderSet` 自动装配，手动调用这两个入口时也需传入同一实例。修改内部依赖装配后执行 `make -C backend public-wire wire`。

系统管理的基础管理统一使用“系统配置”入口维护普通配置和表单配置；表单类型按配置 key 加载模块注册的表单，复用统一查询与更新接口。

数据库迁移文件内置于后端二进制；Docker 和后端压缩包仍包含该目录用于发布归档。数据库只保存迁移文件引用及校验值，历史文件需要保留；存量正文记录需在升级前备份转换。详见 [后端迁移文件与记录](backend/README.md#数据与迁移)。

前端统一构建使用分阶段、按任务分组的普通文本日志，关闭终端颜色。管理端自动导入声明通过 `make -C frontend types-admin` 显式生成，普通构建不再修改源码目录中的组件声明。

根目录、Backend、Frontend 及 CLI 生成的 Makefile 统一关闭递归目录提示和成功任务的缓存日志；失败任务仍输出完整错误。pnpm、Turbo、Docker 和发布脚本继承无颜色环境，开发服务保留实际运行日志。

## 租户项目授权

Go 调用方可通过 `backend/client.NewClient` 创建全部服务客户端，按 `Base`、`SystemAdmin`、`SystemApp` 分组访问，各服务共享同一连接。

公共租户项目和岗位、角色、直属部门、用户四维授权的模型与模块职责见 [租户项目授权](docs/租户项目授权.md)。

`backend/pkg/projectaccess` 提供项目停用、删除前的生命周期校验扩展；项目查询统一读取有效授权范围，不提供自定义 Context 项目范围覆盖入口。

工作流设计器与系统脚本管理已打通：提交校验、变量计算、动态审批人和终态业务动作共用已发布脚本快照，支持执行审计、自动恢复和人工重试。接入方式见[工作流接入指南](docs/工作流接入指南.md)。

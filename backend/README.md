# Backend

`backend` 是本仓库的 Go 服务，负责 HTTP/gRPC 接口、认证授权、系统管理、AI、消息、任务、审批工作流、迁移和静态资源托管。后端与管理端、uni-app、Taro 共用 `backend/api/proto` 中的接口契约。

## 目录

```text
backend
├── api/proto                         # Proto、HTTP 路由和校验
├── api/gen                           # 生成的 Go 协议代码
├── client                            # 独立 Go 客户端模块
├── configs                           # 最小启动配置
├── configs/full                      # 完整配置模板
├── internal/cmd/server               # 独立服务入口
├── internal/service                  # HTTP/gRPC 服务适配
├── internal/biz                      # 认证、系统、AI、消息和任务规则
├── internal/data                     # 数据库、缓存、对象存储和仓储
├── internal/module                   # 模块、SSE、队列和任务装配
├── internal/openapi                  # OpenAPI 生成资源
├── migration/assets/v0.0.1           # MySQL 和 PostgreSQL 的初始化资源
└── pkg/agent、pkg/notification       # AI 与消息的稳定业务入口
```

## 已实现能力

- 账号密码、验证码、OAuth、TOTP/WebAuthn MFA、恢复码、JWT 刷新和会话撤销。管理端与移动端统一使用 `/api/v1/base/session` 登录与 `/api/v1/base/oauth/authorization` 授权入口，共用认证和权限；并发登录遵循原策略，允许时可同时使用，禁止时后登录撤销已有会话。
- 多租户、用户、角色、部门、岗位、菜单、字典、配置、API、Casbin 权限和项目授权。
- 文件上传、公开文件、对象存储、敏感字段加密和按权限查看密钥。
- AI 会话、附件、SSE 流式响应、工具调用、智能问数、供应商/模型和知识库检索。
- 站内信分类、发布、投递、收件箱、Provider、失败恢复和三端通知。
- 定时任务、运行日志、六类审计日志、表归档、数据库备份恢复、迁移记录和 MQTT 宿主订阅装配。
- 开放授权客户端、Bearer Token、API 白名单、来源限制、请求加解密和限流。
- AI 插件及工具策略、定时自动化和文件工作区，以及 BI 数据源模型、查询记录、卡片与仪表盘。
- 审批工作流、委托和脚本节点。新增租户与新增租户项目的流程种子已合并到 [`default_data.up.sql`](migration/assets/v0.0.1/mysql/default_data.up.sql)，接入方式见 [工作流接入指南](../docs/工作流接入指南.md)。

## 配置

最小启动配置在 `configs`，完整字段模板在 `configs/full`。常用配置文件如下：

| 文件 | 作用 |
| --- | --- |
| `data.yaml` | MySQL/TiDB/PostgreSQL、Redis 和可选 AI 知识库数据源 |
| `oss.yaml` | 本地或 S3 兼容对象存储 |
| `auth.yaml` | JWT、会话、验证码和认证策略 |
| `mfa.yaml` | TOTP/WebAuthn 参数 |
| `key.yaml` | 运行时根密钥和密钥服务 |
| `server.yaml` | HTTP、gRPC、SSE、MCP、MQTT 和超时 |
| `registry.yaml` | 服务注册配置 |

配置敏感值使用 `ENC[...]` 保存。生产环境必须使用有效的密钥服务、TLS 和最小权限凭据；密钥服务不可用时服务启动失败，不回退明文文件。

Redis 未配置时，单实例缓存、任务锁和队列使用进程内实现；多实例必须连接同一个 Redis。AI 知识库默认使用 `data.databases.rag`，未配置时回落默认数据源。

API 工具目录按工具名复用 `base_api` 元数据快照，缓存有效期为1分钟；后台修改工具开关或提示词、启动同步内置工具后递增共享版本使快照失效。缓存读取失败时回源数据库；用户权限不缓存，工具实际执行前仍实时查库校验开关与授权。直接修改数据库时，目录最多等待1分钟更新。

### 共享配置查询

管理端和移动端共用默认库的 [RegisterDataScopeExcludes](internal/data/init.go) 清单。以下表的查询不再自动追加角色数据范围的 `created_by` 条件。显式查询条件、租户隔离和软删除过滤仍然生效。新增时的审计填充、更新和删除语句的数据权限保持不变。写入前的单独查询也按这份清单执行。

| 功能 | 共享查询表 |
| --- | --- |
| 字典 | `base_dict`、`base_dict_item` |
| 登录策略 | `base_login_policy`、`base_login_policy_rule` |
| 国际化 | `base_language`、`base_i18n_custom` |
| 接口限流 | `base_rate_limit_rule`、`base_api_rate_limit_policy` |
| AI | `ai_provider`、`ai_model`、`ai_shortcut` |

登录策略刷新会先读取全局及所有租户的策略和规则，再替换共享缓存。管理端仍按请求租户查询，无权查看的租户名或用户名留空。自定义翻译优先使用本租户文案，仅从默认租户同一站点的启用文案中按语言和键补缺。租户表和用户表继续按原有权限查询。

### TiDB 配置

TiDB 使用 MySQL 兼容协议，主数据源将 `driver` 设置为 `tidb`，连接端口通常为 `4000`：

```yaml
data:
  database:
    driver: tidb
    source: root:password@tcp(192.168.60.83:4000)/kratos_admin?charset=utf8mb4&parseTime=True&loc=Local
    enable_migrate: true
```

服务会自动注册 TiDB 驱动并补充多语句连接参数；初始化迁移和版本化迁移继续读取 `migration/assets/v0.0.1/mysql`。使用 TiDB 生成业务表模型时，将 `gorm-gen` 数据源的 `driver` 同样设为 `tidb`，生成的 Model 可直接用于 GORM 自动迁移和表结构往返验证。

### PostgreSQL 配置

`configs/data.pg.yaml` 提供 `postgres` 驱动的环境覆盖示例。填写可用连接后，通过 `make -C backend run-minimal APP_ENV=pg` 启动。初始化读取 `migration/assets/v0.0.1/postgres`，写入固定 ID 后校准相关自增序列。详见 [数据库与初始化数据设计](../docs/数据库与初始化数据设计.md)。

### MQTT 宿主订阅

业务宿主在自己的 Wire Provider 中接收 `*github.com/liujitcn/kratos-kit/transport/mqtt.Server`，用 `backend/pkg/mqtt` 注册订阅并发布业务消息。配置存在 `server.mqtt` 节点时创建并连接 MQTT 服务；删除整个节点即可不创建服务。`server.mqtt.record_all` 开启后会在现有连接上追加 `#` 审计订阅，并使用 No Local 避免把当前客户端发布的消息重复当作订阅消息处理；该订阅不会替换宿主已有主题订阅，但会增加 Broker 下发和消息入库流量。运维监控会展示连接、订阅、发布等待、接收处理中和错误计数；设备凭据、租户 ACL、主题中的租户/项目归属和消息入库逻辑由宿主业务实现。

```go
func NewCloudModule(mqttServer *mqtttransport.Server) (*Module, error) {
	if err := mqttpkg.Subscribe("$share/cloud-scp/device/+/status", handleStatus, bindStatus); err != nil {
		return nil, err
	}
	if err := mqttpkg.Publish(context.Background(), "cloud/platform/ready", map[string]any{"ready": true}); err != nil {
		return nil, err
	}
	return &Module{}, nil
}
```

## 常用流程

```bash
make -C backend help
make -C backend init
make -C backend run-minimal
make -C backend run-full
make -C backend build
make -C backend test
```

局域网 HTTPS 联调：

```bash
bash scripts/generate-dev-cert.sh 192.168.1.100
make -C backend run-only APP_ENV=https
```

独立服务默认监听 HTTP `7001`、gRPC `6001`。迁移、默认账号和三端静态资源均由服务启动流程读取；开发默认账号为 `super / 112233`、`admin / 112233`，部署前必须修改密码和密钥。

密码找回复用已启用的 SMTP 邮件渠道。在「密码找回」邮件模板中填写两端共用的站点源 `h5_public_origin`。网络地址使用 HTTPS，本机联调可填写 `http://localhost:7001`。服务端按申请端拼接 `/uni-app/` 或 `/taro-app/`。已启用的账号保存邮箱后即可用一次性链接首次设密或重置密码。详见[移动端账号与密码找回设计](../docs/移动端账号与密码找回设计.md)。

重置邮件使用「系统配置 → 移动端 → 主标题」的 `mainTitle`。默认在邮件标题前加上「【主标题】」，在正文末尾署名。标题和正文均可用 `{{.MainTitle}}` 指定显示位置，已包含主标题的部分不会重复添加。主标题未配置、为空或停用时不自动添加前缀和署名。正文须保留 `{{.ResetLink}}`，可用 `{{.ExpiresMinutes}}` 显示链接有效期。

## 生成链路

| 命令 | 产物 |
| --- | --- |
| `make -C backend api` | Go 协议代码和 OpenAPI 源文件 |
| `make -C backend gorm-gen` | GORM Model、Query 和 Data 代码 |
| `make -C backend public-wire` | 模块装配和公共 Wire 代码 |
| `make -C backend wire` | 独立服务入口 Wire 代码 |
| `make -C backend fmt` | 格式化后端 Go 文件 |
| `make -C backend openapi` | OpenAPI YAML |

生成文件位于 `api/gen`、`internal/data/gen`、`internal/openapi` 和 Wire 文件，不得手工修改。Proto 改动后按“生成 → Service/Biz → 前端 RPC → 初始化权限”的顺序完成。

GORM 生成器依据列元数据统一保留大文本容量，并将可空时间列生成为 `*time.Time`，业务项目无需维护按表修正的补丁脚本。更新生成器源码后需重新安装 `gorm-gen` 再执行生成。

## 数据与迁移

`migration/assets/v0.0.1` 维护 `mysql` 和 `postgres` 两套初始化资源。TiDB 复用 `mysql`。

- `default_data.up.sql`：语言、租户、账号、菜单、按钮、API 权限、默认配置、插件和审批流程；
- GORM Models 自动创建 AI 插件、自动化和 AI 文件表；
- `i18n.*.up.sql`：菜单、字典、配置和任务的非主语言译文；
- `README*.md`：迁移说明，由服务保存文件引用和校验摘要。

本仓库不新增 `v0.0.2` 等迁移目录。新表由 GORM 自动迁移创建，菜单、权限和多语言在唯一的 `v0.0.1` 初始化资源中维护。

## 运行检查

```bash
go test ./... # 单元测试与回归检查
make -C backend fmt
make -C backend menu-sort
```

内部归档写入 `base_table_history_<源表名>`，按归档执行记录隔离恢复范围，保留期从该批次完成时起算。旧 `base_table_archive_<源表名>` 没有批次信息，仍可按原方式恢复，不会自动清理。OSS 归档和数据库备份在上传后回读校验大小及 SHA-256；本地磁盘采用流式读取，远端存储需为整个对象预留回读内存。

归档、恢复和序列集成回归默认跳过。将 `KRATOS_ARCHIVE_TEST_DSN`（MySQL）和/或 `KRATOS_POSTGRES_TEST_DSN`（PostgreSQL）指向独立测试库后，运行 `go test ./internal/task/system/admin ./internal/biz/system/admin ./internal/biz/backup -run 'Test(ArchiveWithAuthenticatedContext|RestoreInternalArchiveWithAuthenticatedContext|PostgresSequenceRoundTrip)$' -count=1`。测试会创建并清理专用表或模式，覆盖条件导出、批量归档、校验后删除、跨批次隔离、幂等恢复和序列续号，并验证受控 SQL 的隔离豁免不会污染原客户端。

涉及 Proto、Wire、前端调用或初始化权限时，完成后在仓库根目录执行 `make gen`、`make check` 和 `make menu-sort`。

## AI 插件与自动化接入

插件能力通过 `pkg/aiplugin` 的 Manifest 显式装配到 `AdminModules.RegisterAIPlugin`，再启动服务；数据库中的定义、安装和工具策略不能动态加载 Go 组件。未装配能力显示不可用。

宿主未装配 AI 运行时、插件或 BI 模块时，对应的注册方法正常跳过，不阻止主服务启动。已装配模块返回的实际错误仍向上传递。

AI 会话列表按当前租户与用户共享，两端均可查看和继续。会话通过 `SetAiSessionPlugins` 保存插件与具体账号，保存选择不执行工具；空列表清除显式选择并可普通聊天。管理端普通会话自动补齐已连接且通过工具审核的 Xberg、Gotenberg、MarkItDown 系统文档插件，优先使用本人账号，显式账号选择优先。会话及自动化的 `terminal` 只表示工具能力配置与执行快照，跨端继续使用已保存配置；身份与权限始终由现有认证、角色/API 权限、租户和资源归属校验，写操作保留审批。

内置 API 工具同步时从 Proto 读取枚举名称与整数值、显式必填项、`int64` 的包含式上下限和分页默认值。Agent 执行前仅补齐缺失的顶层 `int64` 字段 `page_num` 和 `page_size`，优先采用接口声明的 OpenAPI 默认值。未声明默认值、无显式存在性且下限为 1 的分页字段，按第 1 页、每页 10 条补齐，每页条数不超过接口上限。显式必填项仍须传入，显式传值仍按原规则校验。

工具执行前保留 ProtoJSON 解码、租户范围和字段校验。参数校验失败时，模型可根据字段路径和工具契约修正参数后再调用。错误反馈不包含原始输入和底层错误。权限拒绝、超时和执行结果未知时仍按原策略处理。

智能问数对显式分组或按部门统计却没有选择任何维度的计划返回错误，避免把总数当作分组结果。该检查不替代通用自然语言语义校验。

工具执行和审批前合并同编号的重复块及同名空参数占位块；Responses 匿名参数碎片必须与同源完整调用逐字一致才移除。同编号非空参数冲突、来源冲突或后续轮次重用编号时仍拒绝执行，不按参数去重独立调用。

AI 生成文件转存沿用 AI 出站安全策略，私网文件服务须由管理员明确授权；对象存储必须预先建立配置的桶。拉取、转存或登记失败会在回复中提示“未保存到文件工作区”，保留原始临时链接供核实；错误日志不记录该链接的签名参数。`go test ./internal/biz/base -run TestGeneratedFilesRespectOutboundPolicy` 使用独立 SQLite 与本地文件服务覆盖安全拒绝、授权后转存、成果登记与文件内容校验，无需开发库。

审批检查点模式下，Responses 模型直接接收 PDF 内联内容，避免依赖审批恢复前已清理的供应商临时文件；当前 SDK 的 PDF 请求格式由 Responses 出站层补齐 data URL 前缀，仍使用原出站安全策略。Chat Completions 模型仍需文档提取工具提供正文。`go test ./pkg/agent -run TestBuildUserMessage` 覆盖检查点 PDF 内容保留与非检查点上传失败边界；`go test ./internal/biz/agent/model` 覆盖真实模型请求转换及其他输入、数值精度的保留。

唯一内部扫描任务是初始化 ID `1008`、调用目标 `base.AiAutomationDispatch`、秒级 cron `0 * * * * *`。每条计划保存在 `ai_automation`，每次执行保存冻结配置、幂等键、租约版本和独立结果到 `ai_automation_run`，不为每个用户计划创建 `base_job`。计划使用 IANA 时区，预览与调度共用服务端时间算法；仍有执行或待确认事项时拒绝恢复，结束后才可恢复；恢复只计算未来时隙，不补跑错过的周期。多实例领取、失效审批与结果未知均以数据库状态为准，扫描任务成功不代表某条业务执行成功。

通知分类 `ai_automation` 仅开启 inbox，`provider_id=[]`，不发邮件、钉钉或其他外部通知。结果提醒使用 `VIEW_KEY`，目标为既有 `AI`，参数仅含 `automation_id`、`run_id`、`session_id` 和安全摘要；目标页重新校验本人访问权限。提醒失败可重试，不能因此重跑工具。

初始化在 `migration/assets/v0.0.1/mysql` 和 `postgres` 同步维护默认数据、权限和任务译文：现有 AI 对话菜单承载插件与自动化权限，移动菜单仅承载查询、选用、运行、停止本次及本人审批。插件、自动化和 AI 文件表均已注册 Models，PostgreSQL 启用 `enable_migrate` 后先自动建表，再执行内置、Xberg、Gotenberg、MarkItDown 插件和缺失安装种子；已有安装策略不会被覆盖。内置插件固定 ID `1`，Xberg、Gotenberg、MarkItDown 分别使用固定 ID `2`、`3`、`4`，运行期同步要求内置种子已存在；关闭迁移时须提前完成初始化。统一登录、OAuth operation 及插件 OAuth 回调 `CompleteAiPluginOAuth` 已列入最小/完整认证白名单，插件回调仍校验一次性 state、发行方与 PKCE；HTTP 路由与其他 `base_api` 一样从 Proto/OpenAPI 启动同步，不创建第二份静态登录 API 种子。存量库需按开发环境流程重建或显式补齐初始化记录及角色授权；修改本版本不会自动重放。

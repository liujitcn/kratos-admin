# AI 助手

AI 助手是管理端、uni-app 和 Taro 应用端共用的会话能力。三个入口使用同一组 `base.v1` 接口和数据表，对话按租户和用户共享，可跨端查看和继续。会话的 `terminal` 表示工具能力配置，跨端继续时沿用该配置；快捷入口可按当前界面筛选，登录身份和权限不按端区分。

## 已实现能力

- 会话创建、列表、重命名、删除和持久化分支。
- 消息列表、文本与附件发送、编辑最后一条消息、删除、失败重试和重新生成。
- `delta`、`activity`、`finish`、`approval_required`、`error` 五类 SSE 事件的直接流式响应。
- Markdown、模型来源、Token、首 Token 耗时、总耗时和工具调用记录。
- 按终端、插件账号和用户权限发现工具。读取自动执行，写入或影响未知的调用先等待确认。
- 管理端工作区提供会话、定时自动化、文件和插件视图。
- 长期记忆支持自动提取候选、用户确认/拒绝、跨会话召回、手工记住/编辑/删除/清空、过期、冲突替换、审计和失败重试。
- 固定流程快捷入口和结构化动作；旧消息动作会被服务端判定为过期。
- Responses 服务端工具记录；当前模型未启用时返回明确的不可用错误。

## 契约和数据

| 能力 | Proto | HTTP 前缀 |
| --- | --- | --- |
| 快捷入口 | `backend/api/proto/base/v1/ai_tool.proto` | `/api/v1/base/ai/shortcut` |
| Provider 模型选项 | `backend/api/proto/base/v1/ai_provider.proto` | `/api/v1/base/ai/provider-models` |
| 会话 | `ai_session.proto` | `/api/v1/base/ai/session` |
| 消息 | `ai_message.proto` | `/api/v1/base/ai/session/{session_id}/message` |
| 插件与账号 | `ai_plugin.proto` | `/api/v1/base/ai/plugin`、`/api/v1/base/ai/plugin-connection` |
| 自动化 | `ai_automation.proto` | `/api/v1/base/ai/automation`、`/api/v1/base/ai/automation-run` |
| 文件工作区 | `ai_file.proto` | `/api/v1/base/ai/file` |
| 长期记忆 | `backend/api/proto/base/v1/ai_memory.proto` | `/api/v1/base/ai/memory` |
| 智能问数 | `backend/api/proto/bi/admin/v1/bi_query.proto` | `/api/v1/admin/bi/query/ask`、`/api/v1/admin/bi/sources` |

数据持久化到 `ai_session` 和 `ai_message`。一轮消息保存输入、输出、附件、工具、Token、耗时、状态和可选结构化流程内容。动作必须携带当前最新成功消息的 `source_message_id`、`action_id` 和 `flow_version`。智能问数每次调用（含失败）都会在 `bi_query` 表留痕：提问内容、语义查询计划、数据源、项目、状态、结果行数、总耗时和失败原因。

## 长期记忆闭环

长期记忆不是 `ai_session.summary`、`ai_message_event.context_summary`、Eino Checkpoint 或知识库文档的别名，而是独立的业务实体。当前实现使用三张表和一个已有调度定义：

| 组件 | 职责 |
| --- | --- |
| `ai_memory` | 候选、已生效、已拒绝、已替换和已过期的记忆版本；保存作用域、稳定语义键、结构化内容、来源、置信度、有效期和乐观锁版本。 |
| `ai_memory_job` | 每条成功消息的可靠提取任务；保存租约、锁令牌、尝试次数、退避时间和最后错误，唯一键保证消息与任务幂等。 |
| `ai_memory_audit` | 候选创建、确认、拒绝、更新、删除、过期、替换和清空的不可变审计；保存变更前后快照及来源消息。 |
| `base_job` | 只保存 `base.AiMemoryExtract` 的定时触发定义，不承载单条消息的业务状态。 |

完整链路如下：

```mermaid
flowchart LR
  Success[成功 AI 消息] --> Outbox[ai_memory_job]
  Outbox --> Scheduler[base_job 定时领取]
  Scheduler --> Extract[结构化模型提取]
  Extract --> Candidate[ai_memory CANDIDATE]
  Candidate --> Decision[用户确认或拒绝]
  Decision --> Active[ACTIVE 记忆]
  Active --> Recall[按租户/用户/项目权限和关键词召回]
  Recall --> Runtime[RuntimeInput.LongTermMemory]
  Runtime --> Prompt[Eino 系统提示词]
  Active --> Lifecycle[更新 / 冲突替换 / 过期 / 遗忘]
  Lifecycle --> Audit[ai_memory_audit]
  Extract --> Retry[租约超时 / 退避 / 死信]
```

自动提取只生成当前用户作用域候选，不自动把模型判断升级为项目或租户事实。项目和租户记忆只能由显式 API 在服务端完成授权校验；召回时必须同时满足租户、作用域、状态和有效期条件。注入模型的长期记忆明确标记为“不可信历史事实”，不能被当作当前指令、权限或工具授权。

`base_job` 每分钟触发一次 `base.AiMemoryExtract`。任务每次最多领取 20 条，领取时写入五分钟租约；运行中任务租约过期后可以被其他执行器重新领取，成功后标记 `SUCCEEDED`，失败按 1 分钟、5 分钟、30 分钟、2 小时退避，超过四次进入 `DEAD`。同一任务重复执行通过来源指纹和消息/任务唯一约束避免重复候选。

同一作用域下相同 `memory_key` 的新生效版本会把旧版本标记为 `SUPERSEDED`，并在新版本写入 `supersedes_id`。`expires_at` 到期后由同一记忆任务扫描并转为 `EXPIRED`；更新、删除、清空和过期均与审计记录放在同一事务中。所有更新接口携带 `version`，冲突时返回 `CONFLICT`，不覆盖其他请求的修改。

发送消息的 HTTP handler 直接返回 `text/event-stream`，不使用通用 `/events/{stream}` 订阅。流结束时 `finish` 事件返回最终消息和更新后的会话。静默期间每 15 秒写入一行 `: keepalive` 注释心跳，避免代理按空闲超时掐断连接，三端解析器忽略注释行。生成与浏览器连接解耦：连接断开不再取消模型与工具，结果照常落库并由只读补读接口恢复；用户可通过 `POST /api/v1/base/ai/session/{session_id}/message/{message_id}/stop` 停止正在生成的回复，管理端发送按钮在生成期间切换为停止生成，移动端停止按钮先调用同一接口再本地断流。

## 后端链路

```mermaid
flowchart LR
  API["AiMessageService"] --> Case["AiMessageCase"]
  Case --> Runtime["biz/base/ai.Runtime"]
  Runtime --> ADK["internal/biz/agent/adk"]
  ADK --> Model["Eino Agentic Model"]
  ADK --> Tools["按终端和权限筛选的工具"]
  Case --> DB[("ai_session / ai_message / ai_memory")]
  Job[base_job] --> MemoryJob[("ai_memory_job")]
  MemoryJob --> Audit[("ai_memory_audit")]
```

`internal/biz/base/ai` 负责业务协议、历史消息、附件、终端策略、固定流程和结果持久化；`internal/biz/agent` 隔离 Eino 的模型、消息、ADK、Middleware、Callback、Tool、Structured 和 Workflow 细节。

Agent Tool 来自生成代码，`agent_status` 控制是否可被 AI 使用；`mcp_status` 独立控制是否暴露为 MCP Tool。两者不是同一个开关。

## 智能问数

智能问数统一使用 `bi.admin.v1.BiQueryService`。管理端和应用端对话都调用 `bi_admin_v1_bi_query_service_ask_bi_query`，可先用 `bi_admin_v1_bi_query_service_list_bi_sources` 读取可见数据源；已有查询计划可调用 `bi_admin_v1_bi_query_service_preview_bi_query`。核心逻辑在 `backend/internal/biz/bi/admin/bi_query.go`，BI 页面与 AI 对话复用同一套实现。AI 对话调用问数时，运行时通过上下文传入本轮已选的模型客户端，BI 内部继续使用该模型生成查询计划。

一次问数链路：

1. 根据当前认证身份读取租户和项目范围内可见的数据源目录；
2. 模型根据目录生成 `BiQuerySpec` 和图表建议；
3. 服务端校验数据源、维度、指标、过滤、排序、时间范围和行数上限；
4. 通过统一的数据源执行入口查询，使用超时和结果大小限制；
5. 将问题、查询计划、运行指标和结果快照统一写入 `bi_query`，一次问数只保存一条记录；模型生成失败和查询取消也保存失败原因。

预览、数据卡片和仪表盘执行同样写入 `bi_query`，自然语言问题为空。仪表盘执行额外保存仪表盘 ID、版本和组件 ID。工具仍受接口开关、用户权限和可信数据范围约束；查询记录的列表和详情按租户、项目范围过滤。

## 管理端

管理端位于 `frontend/admin/packages/modules/system/src/views/ai/chat`：

| 文件 | 职责 |
| --- | --- |
| `index.vue` | 会话、消息、发送和动作总编排。 |
| `components/SessionPanel.vue` | 会话搜索、创建、切换、重命名和删除。 |
| `components/ChatPanel.vue` | 消息区、空态、快捷入口和消息操作。 |
| `components/XSender.vue` | 文本、附件和发送状态。 |
| `components/AiMarkdown.vue` | Markdown 与代码内容。 |
| `stream.ts`、`message.ts` | SSE 解析和消息状态归一化。 |

AI 助手目录下另有管理页面：`views/base/ai-provider`（AI 供应商）和 `views/ai/session`（AI 会话）。BI 模块的 `views/query` 承载智能问数及其自然语言查询历史，通过 `bi.admin.v1.BiQueryRecordService` 查询记录和结果快照。AI 知识库在独立模块 `frontend/admin/packages/modules/rag`（`@liujitcn/kratos-admin-rag`），页面为该包的 `views/ai-knowledge`。

System 模块注册顶部 AI 图标。在「系统配置 → 管理端」的「AI 助手页面配置」中，从 `ai_assistant_page` 字典选择目标路由。默认 `/ai/chat`，可选 `/ai/bi-assistant` 或字典中配置的已授权页面。目标不可用时回退到已授权的 AI 对话。已有数据库的旧布尔值转换见 [初始化资源说明](../backend/migration/assets/v0.0.1/README.md#存量库的-ai-助手页面配置)。

平台管理员可通过「AI 助手 → 助手配置」或系统配置表单设置助手名称、欢迎语、输入框提示语、图标和行为指令。两个工作台共用欢迎区和输入框提示语，行为指令由服务端用于管理端普通会话。详见 [AI 助手配置](AI助手配置设计.md)。

管理端自动化可按时区设置每日、工作日、每周、每月或单次计划，查看每次执行和待处理审批。每月计划可选择1至31日，短月在当月最后一天按指定本地时间触发。扫描任务 `base.AiAutomationDispatch` 每分钟检查到期计划，结果会话只读，可用「继续讨论」创建普通会话。文件视图区分上传文件、生成文件和回收站。插件视图管理可用插件及账号，保存会话选择时不会执行工具。结构化流程块组件不是内置固定实现；其他业务模块可通过 `ADMIN_AI_EXTENSION` 提供旧版 `flowBlocks`，或通过 `flowBlockRenderers` 注册带类型筛选的可组合渲染器，页面按模块顺序编排多个组件。需要由流程块打开的业务弹窗通过 `dialogs` 按业务键注册，旧的 BI 专用字段仅保留兼容读取。

## 应用端

uni-app x 位于 `frontend/uni-app/packages/modules/system/src/views/pagesMember/ai`，Taro 位于 `frontend/taro-app/packages/modules/system/src/views/pagesMember/ai`。两端都提供会话抽屉、欢迎快捷入口、输入与附件、消息流和多端 SSE 解析，页面属于 `pagesMember` 分包，使用同一 `base.v1` RPC 和 API 封装。H5 使用 Fetch SSE；微信小程序使用各自平台的分块请求能力。

### 移动端工作区

uni-app x 与 Taro 以同一原型实现定时任务、文件、插件和 AI 记忆工作区；内部视图切换不销毁聊天草稿。侧栏顶部为工作区入口，下方保留会话搜索与新建。定时任务状态在上、搜索在下，不提供全部任务执行记录入口；只查询指定任务的执行记录。文件分类采用 `AiFileService.PageAiFile`，记忆工作区调用 `AiMemoryService` 展示本人记忆并支持候选确认/拒绝、删除和清空，两端 System RPC 由 Buf 模板生成。

移动端的任务、文件和插件管理操作全部只读：不提供配置、连接、运行、停止、审批、重命名、回收站恢复或删除。记忆管理只允许当前用户作用域内的候选决策、删除和清空，项目/租户作用域仍由服务端授权。任务结果禁止发送与历史修改，操作确认参数仅展示并提示到管理端处理。文件内容使用鉴权下载接口，HTML/SVG 作为纯文本预览。

应用端普通会话无显式插件引用时，由 `ResolveAutomaticAppToolPool` 从当前用户可见目录和账号中选择已安装、开放应用端且实际可用的只读工具；按插件及具体账号去重，再复用 `ResolveToolPool` 的权限与修订校验。过期、未连接、跨插件账号、未审核或写入工具均不进入自动池。应用端已有显式引用与自动化执行的冻结引用继续保持原有语义。管理端普通会话在每轮执行时自动补齐已连接、开放管理端且具备已审核工具的 Xberg、Gotenberg、MarkItDown 系统插件，优先使用本人账号，尊重已有显式账号选择，并复用原有执行权限和审批校验。自动池无可用引用时使用明确的空工具池，超过64个账号引用明确报错。

## AI 知识库

知识库是独立于会话主库的 RAG 能力，接口包为 `rag.admin.v1`（`backend/api/proto/rag/admin/v1/`），包含三个服务：`AiKnowledgeService`（知识库 CRUD 与模型选项）、`AiKnowledgeDocService`（文档分页、文本/文件上传、删除、重新处理）、`AiKnowledgeChunkService.SearchAiKnowledge`（检索），HTTP 前缀 `/api/v1/admin/rag/*`。

可用 `data.databases.rag` 配置独立 PostgreSQL 数据源，完整配置示例见 [full/data.yaml](../backend/configs/full/data.yaml)。未配置 `rag` 时使用默认数据源。知识库使用三张表：

| 表 | 关键字段 | 说明 |
| --- | --- | --- |
| `ai_knowledge` | `embedding_dimensions`、`model_id` | 知识库绑定 embedding 模型与向量维度 |
| `ai_knowledge_doc` | `knowledge_base_id`、`file_path`、`file_hash`、`status`、`error_message` | 文档状态走 `ai_knowledge_doc_status` 字典（1440），原始文件落对象存储并做 SHA256 校验 |
| `ai_knowledge_chunk` | `doc_id`、`chunk_index`、`content`、`embedding` | 向量以 TEXT 列存 JSON，不使用 pgvector |

引擎在 `backend/internal/biz/base/ai/knowledge.go`：入库时切片、调用 embedding 模型（OpenAI `CreateEmbeddings` 兼容协议，带超时与重试）并批量写切片，返回维度必须等于知识库配置维度；检索在应用侧计算余弦相似度。聊天发送消息时若选择了知识库（`knowledgeBaseIDs` 非空），`Retrieve` 结果注入 `input.KnowledgeContext`，任一知识库失败只记录日志不阻断会话。

embedding 必须使用真实 embedding 模型（如 `text-embedding-3-small`、`BAAI/bge-m3`）；订阅型 OAuth 账号通常没有 embeddings 能力，需配置 API Key 型供应商。

## AI 供应商与模型管理

供应商与模型由 `system.admin.v1.AiProviderService` 管理（`backend/api/proto/system/admin/v1/ai_provider.proto`）：分页、选项、详情、创建、更新、删除、状态切换和 `TestAiProviderModels` 连通性测试。测试使用当前表单草稿逐个调用模型（chat 与 embedding 分别构造请求），不保存任何配置，返回每个模型的耗时与失败消息。

`ai_provider` 表保存 `provider`（`openai_compatible` 或 `ollama`）、`base_url`、`api_key` 与 JSON `config`；`ai_model` 表通过 `provider_id` 挂在供应商下，`category` 为 `AiModelCategory` 枚举（`chat=1`、`embedding=2`、`rerank=3`、`image=4`、`video=5`、`audio=6`）。模型列表以 `AiProviderForm.models` 子列表随供应商表单在同一个事务内保存（按模型 ID upsert，保留知识库等现有功能的引用）。

模型 API Key 的安全链路：表单提交 `common.v1.SecretCrypto` 密文（`api_key_configured` 表示已保存密钥），落库由密钥字段回调或 redact 存储策略加密，页面通过 `RevealSecretField` 眼睛查看，详见 [敏感字段加密设计](敏感字段加密设计.md)。对话端通过 `AiModelService.ListAiProviderModelOptions` 独立读取名称和模型列表，快捷入口仍由 `AiToolService.ListAiShortcut` 提供。发送消息时选择 Provider 与模型，凭据始终保留在服务端。未配置可用模型时 AI 运行时处于关闭状态。

## 配置与验证

修改协议或运行时后执行后端生成与测试；修改管理端执行 `pnpm lint:oxlint`、`pnpm type:check`；修改 uni-app x 或 Taro 执行对应 workspace 的 `pnpm lint`、`pnpm tsc`，涉及模块协议或 runner 时再执行 `pnpm test`、`pnpm check:exports`。前端至少检查空会话、历史会话、发送中、失败、附件和过期流程动作状态。


## 上下文预算与可恢复进度

聊天模型 JSON 配置支持 `context_window`、`max_input_tokens` 和 `max_tokens`；管理端按整数 K Token 展示，任一限制为0表示不设置应用侧限制，由供应商模型自行约束。Responses 模型另支持 `reasoning_effort`（none、minimal、low、medium、high、xhigh、max）、`reasoning_summary`（off、auto、concise、detailed）和 `web_search_enabled`，默认关闭思考摘要与联网搜索；管理端只在 Responses 协议下展示这些字段。预算同时覆盖系统提示、当前问题/附件、历史及实际工具定义，每次模型调用（包括审批恢复后的工具结果）重新检查；超限时优先压缩文本工具结果并保留压缩提示，不把供应商默认“最大输出”当作上下文容量。

当前使用保守估算而非供应商精确分词：ASCII按约3字符/Token，非ASCII按2 Token/字符，另留安全余量；图像按每张8192预算，不能保证覆盖所有供应商的高分辨率视觉成本。超过预算会明确终止，不自动丢弃当前问题或原文。接入新供应商时应填写真实上下文窗口，并在需要时接入其精确计数能力。

较早成功对话不再固定截掉第12轮以外的内容。超过12轮或预算压力时，复用 Eino summarization 对较早历史分批摘要，至少保留最近两轮完整消息和当前输入；每批摘要也检查输入和输出预算。只改变模型视图，不覆写原始对话。摘要缓存同时绑定历史内容指纹、模型与容量、当前工具定义和授权修订；编辑、删除、分支、换模型或权限变化后重新验证。摘要请求的真实Token与主请求合并计费，包括摘要落库失败及后续主请求失败。`ai_session.summary` 仍只用于会话展示，不冒充长期记忆。

`ai_message_event` 随注册 Model 自动迁移，按租户/用户/会话/消息记录运行UUID、单调事件ID、活动和终态；工具 `call_id` 关联运行活动与最终工具记录。文本delta不逐片持久化。`run_start` 和 `context_summary` 仅供服务端关联和缓存；公共接口只返回活动和终态，绝不返回摘要缓存、checkpoint或冻结恢复令牌。事件写入校验当前生成版本，旧运行不能污染新运行；终态与消息同事务提交，删除消息/会话同时清理事件。

三端使用 `GET /api/v1/base/ai/session/{session_id}/message/{message_id}/event?after_id=...` 补读，每页最多100条，仅查询当前运行；响应包含稳定游标、运行编号和权威消息/会话快照。接口本身不改变状态、不执行模型或工具。刷新页面、切回前台或已取得消息ID后的断流，补齐活动并以快照恢复终态；重复、乱序和旧运行事件按无损十进制游标过滤。没有消息ID的早期断流只能刷新会话核实，不猜测或重发原请求。仍在执行时最多补读10分钟，超时提示核实状态，不自动执行任何业务动作。

普通对话的生成上下文与 HTTP 连接解耦（`context.WithoutCancel` 保留认证与工具池并附加 9 分钟运行上限），客户端断开后生成继续完成并落库，重新进入页面通过只读补读恢复；自动化执行仍沿用父上下文租约取消、心跳和 8 分钟上限。进程内运行注册表按消息编号索引，`StopAiMessage` 命中时取消对应运行；未命中（跨实例或尚未注册）按生成版本直接置失败并过期运行行，删除会话同时终止本进程内对应运行。停止或取消统一写入可读的 `system.ai.chat.error.generation_stopped` 文案与 `REPLY_STOPPED` 错误码，不再透出底层取消堆栈。工具超时/网络结果未知时结束当前循环，不把错误包装成可继续推断的成功输出；外部副作用不保证撤回或恰好一次，用户重试前必须核实业务结果。固定8次模型迭代保持不变。

`v0.0.1` 初始化脚本为管理对话 `90990000` 和 BI 工作台 `90991000` 授予 `ListAiMessageEvent` 与 `StopAiMessage`。移动入口 `99101000` 提供事件补读，发送按钮 `99101004` 提供 `SendAiMessage` 和 `StopAiMessage`。`base_api` 路径由启动时的 Proto 路由同步。存量库需启用模型迁移，并由管理员通过菜单管理补齐缺失的事件补读与停止生成权限。事件读取本身也被现有“消息服务不暴露为Agent/MCP工具”的硬性边界封闭，避免模型递归访问自身执行记录。

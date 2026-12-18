# AI 记忆能力调研：Eino、DeepSeek Harness 与当前项目

## 结论

当前项目缺少的是跨会话、可管理的长期记忆，不是会话历史或上下文压缩能力。

Eino 适合提供 Agent 运行、Checkpoint、摘要、Embedding 和 Retriever 等基础能力；长期记忆的范围、权限、落库、生命周期和召回策略仍应由业务层负责。当前项目使用的 `github.com/cloudwego/eino` 版本为 `v0.9.23`。

DeepSeek Harness 的重点是事件溯源会话、可恢复执行、会话投影和上下文压缩。它没有一个可以直接移植为“用户长期记忆”的通用业务表；其 `recallable-compaction` 设计仍是 Agent Note 提案，不能按已交付能力理解。

## Eino 的职责边界

当前依赖源码中的 `adk.CheckPointStore` 只有 `Get` 和 `Set`，服务的是中断、人工确认和执行恢复：

- `backend/go.mod:10`：当前项目锁定 `github.com/cloudwego/eino v0.9.23`。
- `/Users/liujun/go/pkg/mod/github.com/cloudwego/eino@v0.9.23/internal/core/interrupt.go:31`：Checkpoint 存储接口定义。
- `/Users/liujun/go/pkg/mod/github.com/cloudwego/eino@v0.9.23/adk/runner.go:64`：ADK Runner 暴露 Checkpoint Store。

Eino 的摘要中间件负责把超长对话压缩成摘要，不负责定义摘要属于哪个用户、租户或项目，也不负责提供长期记忆管理：

- `/Users/liujun/go/pkg/mod/github.com/cloudwego/eino@v0.9.23/adk/middlewares/summarization/summarization.go:56`：摘要配置和模型调用能力。
- `/Users/liujun/go/pkg/mod/github.com/cloudwego/eino@v0.9.23/adk/middlewares/summarization/summarization.go:281`：执行一次摘要并通过 Finalize 交还压缩后的消息。

Eino 还提供 `Retriever` 和 `Embedder` 抽象，可用于记忆召回，但它们只是检索组件：

- `/Users/liujun/go/pkg/mod/github.com/cloudwego/eino@v0.9.23/components/retriever/interface.go:26`：按查询返回相关文档。
- `/Users/liujun/go/pkg/mod/github.com/cloudwego/eino@v0.9.23/components/embedding/interface.go:26`：将文本转成向量。

官方文档把 Memory、Session、Store 放在业务层组合，而不是把它们等同于 Eino 的 Checkpoint；因此当前项目不应把长期记忆继续塞进 `CheckPointStore` 或 Eino 快照。

## DeepSeek Harness 的实际做法

### 1. 会话使用追加式事件日志

`session-persistence` 将每个 Session 的 `SessionEvent` 作为事件溯源日志，SessionHeader 单独保存；写入通过 `create/open/append/flush/close` 管理，支持单写者、连续序号、刷新持久化和 fork 历史：

- `packages/session/session-persistence/src/index.ts:1`
- `packages/session/session-persistence/src/index.ts:70`
- `packages/session/session-persistence/src/handle.ts:45`

这套设计解决的是“对话原始事实、崩溃恢复、并发写入和可回放”，不是用户偏好或长期事实的语义记忆。

### 2. 会话状态通过 Projection 派生

`session-projection` 用 `init/apply/stateVersion/wire` 把已提交事件折叠成当前状态，并可通过 checkpoint 加速冷读：

- `packages/session/session-projection/README.zh.md:10`
- `packages/session/session-projection/README.zh.md:34`
- `packages/session/session-projection/README.zh.md:98`

这个模式适合当前项目的“记忆索引/状态视图”：原始消息保留在 `ai_message`，记忆是可重建、可版本化的派生数据。但长期记忆的事实内容仍需要单独的业务实体和权限规则。

### 3. 上下文压缩与长期记忆分离

`compaction-basic` 在 Token 压力或上下文溢出时压缩旧历史、保留近期消息，并支持手工 `/compact`；它本质上服务当前 Session 的模型上下文：

- `packages/compaction/compaction-basic/README.zh.md:10`
- `packages/compaction/compaction-basic/README.zh.md:25`

`recallable-compaction` 提案进一步把“冻结索引检查点”和“可变工作记忆”拆开，并让被遮蔽历史可回读，但文件状态是 `proposed`，不能作为已经交付的长期记忆实现：

- `.agents/notes/proposed/feature/2026-07-06-recallable-compaction.zh.md:1`
- `.agents/notes/proposed/feature/2026-07-06-recallable-compaction.zh.md:20`

### 4. 没有通用的用户长期记忆包

仓库的核心能力目录是 `session`、`session-persistence`、`session-projection`、`compaction`、`context` 和 `workspace`，没有一个面向用户偏好/事实的通用 `memory` 领域包。`workspace` 作为跨轮次状态的做法只适合代码 Agent 或共享工作区，不能直接当作多租户产品的用户记忆。

## 当前项目的对应关系

当前项目已经有四层能力，但边界很清楚：

| 当前能力 | 代码位置 | 实际用途 | 是否是长期记忆 |
| --- | --- | --- | --- |
| 会话历史 | `backend/internal/biz/base/ai_message.go:460` | 按当前 `session_id` 组装多轮上下文 | 否，只有会话内 |
| 上下文摘要 | `backend/internal/biz/base/ai_message.go:1813` | 超长历史压缩缓存，按同一会话读取 | 否 |
| Eino Checkpoint | `backend/internal/data/ai_checkpoint.go:19` | 工具审批/运行中断后的恢复 | 否 |
| 知识库 RAG | `backend/internal/biz/base/ai/knowledge.go:35` | 文档切片、Embedding 和资料检索 | 否，属于知识库资料 |

运行时输入目前也已经显式区分了 `ContextSummary`、`CheckPointID`、会话 `Summary` 和 `KnowledgeContext`，其中 `Summary` 的注释明确说明它不是长期模型记忆：

- `backend/pkg/agent/types.go:183`
- `backend/pkg/agent/types.go:206`

## 针对 kratos-admin 的建议

### 不建议直接做的事情

1. 不要把长期记忆写入 `ai_session.summary`：它是会话列表展示摘要。
2. 不要把长期记忆写入 `ai_message_event.context_summary`：它是当前会话上下文压缩缓存。
3. 不要复用 `ai_tool_approval.checkpoint_data`：它有执行租约和过期语义。
4. 不要把用户记忆伪装成 RAG 知识库文档：知识库是租户/项目资料，记忆是用户或项目状态。
5. 不建议第一步就把当前关系型消息模型改造成完整的事件溯源存储；先复用现有 `ai_session`、`ai_message` 和事件表即可。

### 推荐的第一版模型

新增独立的 `ai_memory` 领域，至少包含：

- `tenant_id`、`user_id`；
- `scope_type`、`scope_id`，区分用户、项目、租户；
- `memory_type`，例如偏好、事实、项目背景、工作规则；
- `memory_key` 和结构化 `content`；
- `source_session_id`、`source_message_id`；
- `status`，至少区分 candidate、active、rejected、expired；
- `confidence`、`importance`、`expires_at`；
- `version`、`created_at`、`updated_at`、软删除字段。

第一版不要只存一段不可编辑的摘要。用户需要能看到“记住了什么”、来源是什么、何时产生，并能删除或修改。

### 推荐的运行链路

```text
当前消息
  -> 按 tenant/user/scope 做权限过滤
  -> 召回少量相关长期记忆
  -> 与当前会话历史、上下文摘要、知识库上下文分层注入
  -> 生成回复
  -> 从成功消息提取候选记忆
  -> 用户确认后写入 active memory
```

运行时建议新增独立字段，例如 `LongTermMemory` 或结构化 `MemoryContext`，不要复用 `ContextSummary`。注入提示词时必须标记为“不可信历史事实”，不能把记忆内容当成当前指令、权限或工具授权。

### 推荐的落地顺序

1. 先做显式记忆：支持“记住：……”和“忘记……”；这条链路不依赖额外 LLM 调用，容易验证。
2. 再做候选记忆：成功对话后用结构化输出提取候选，由用户确认后入库。
3. 再做召回：先按权限、scope、status 和关键词过滤，再接入 Embedding/TopK；可以复用当前知识库的 Embedding 配置和应用侧余弦检索模式，但记忆表和知识库表必须分开。
4. 最后做管理端记忆中心：列表、编辑、删除、批量遗忘、来源跳转和隐私设置。

## 最终判断

当前项目应该借鉴 DeepSeek Harness 的“原始事实与派生状态分离、摘要只是模型视图、投影可重建”的思想，借鉴 Eino 的摘要、Embedding 和 Retriever 组件；但长期记忆本身必须作为 `kratos-admin` 的业务域实现，建立独立的 `ai_memory` 数据和接口，而不是寻找一个现成的 Eino 或 DeepSeek Harness 表直接接入。

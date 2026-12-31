# AI 助手配置

## 编辑入口

平台管理员可以在「AI 助手 → 助手配置」中编辑并即时预览欢迎区和输入框提示，也可以通过「系统配置 → AI 助手配置 → 编辑 → 表单」修改。两个入口编辑同一条记录，保存后在另一入口重新打开即可看到当前值。

| 字段 | 配置字段 | 用途 |
| --- | --- | --- |
| AI 助手名称 | `assistant_name` | 最多 32 字。显示在图标下方，也用于模型自我介绍。 |
| AI 首页欢迎语 | `welcome_message` | 最多 100 字。显示为新会话的欢迎标题。 |
| AI 输入框提示语 | `input_placeholder` | 最多 100 字。普通提问输入框为空时显示。选中快捷提问后显示对应的补充提示。 |
| AI 助手图标 | `assistant_icon_url` | 两个编辑入口均使用标准单图上传组件。欢迎区预览和工作台按原比例完整显示图片，保留透明背景，不加边框、底色或圆角。支持静态 PNG、JPG、WebP，每张最多 2 MB，宽高各不超过 2048 像素。上传完成后才能保存，移除时恢复内置图标。 |
| AI 助手行为指令 | `assistant_instructions` | 最多 4000 字，保留段落。默认提供可编辑的通用助手指令，清空并保存可恢复默认。 |

管理端 AI 对话和 BI 智能问数工作台共用欢迎区，重新进入工作台时读取最新的展示配置。名称、欢迎语和输入框提示语各自独立，留空即隐藏。所有界面语言使用同一份配置，欢迎语不会随时段切换。站点 Logo、浏览器页签图标和 `aiWorkbenchMode` 控制的入口跳转保持原样。

## 修改回答方式

打开「AI 助手 → 助手配置」，直接编辑「AI 助手行为指令」中的全文。默认要求助手按用户语言回答、先给结论、结合附件和上下文、信息不足时追问，并在分析数据时说明统计范围、时间和单位。

例如，希望助手在比较数据时采用统一格式，可以在原文末尾加一行“对比两个时期的数据时，用表格列出本期、上期和变化幅度”。如果替换整段文字，助手只采用新写的行为指令。清空并保存后，两个编辑入口都会显示恢复后的默认全文。欢迎语等展示字段仍可留空。

保存后从管理端普通会话的下一轮回复开始生效，已有对话也适用。正在生成及待审批的轮次沿用当前上下文。跨端继续同一管理端会话时沿用会话终端规则。移动端会话、自动化、固定流程和独立 BI 问数接口不读取这份管理端配置。

## 存储与权限

- `system_config.proto` 定义字段结构和校验规则。与 `BaseLogFallbackConfig`、`SecurityProxyConfig` 一样，`AiAssistantConfig` 通过运行配置注册表保存在 `base_config.value` 中。配置键为 `aiAssistantConfig`，位置为「系统内使用」，类型为「表单」。
- 两个页面共用现有的 `PageBaseConfig`、`GetBaseConfig` 和 `UpdateBaseConfig`。保存时统一提交表单 JSON，校验图标文件归属，写入后由系统配置刷新共享缓存。仅具有系统配置编辑权限的平台管理员可以读写，AI 和 MCP 工具无法维护助手自身的行为配置。
- 工作台和普通对话通过 `runtimeconfig.LoadJSON` 读取已保存值。`GET /api/v1/base/config` 仅向管理端下发名称、欢迎语、输入框提示语和图标，行为指令由服务端用于本轮模型提示词。操作日志记录配置变更并遮蔽表单值。

## 新库和存量库

新库由 MySQL 和 PostgreSQL 各自的 `default_data.up.sql` 初始化「助手配置」菜单及 `base_config` 中 ID 为 1060 的表单。默认展示文案只在这条初始化记录中设置。

已初始化的数据库不会重放初始化脚本。已有自定义指令优先，字段缺失或为空时，表单和对话自动使用默认指令。服务启动时若缺少整条配置，会补建含默认行为指令的表单。缓存暂时不可用时，管理端普通对话也使用默认指令。

存量库可在「AI 助手」下添加「助手配置」菜单，路径为 `ai/config`，组件为 `system/ai/config/index`，名称为 `AiAssistantConfig`。菜单只控制页面入口。平台管理员沿用「系统配置」菜单和 `base:config:update` 编辑权限，包括图标上传。专页菜单补齐前也可直接在系统配置中编辑。

## 维护出厂指令

日常调整只需在管理端保存。修改随版本发布的默认值时，同步更新[默认指令原文](../backend/pkg/runtimeconfig/assistant_instructions.txt)、[MySQL 初始化脚本](../backend/migration/assets/v0.0.1/mysql/default_data.up.sql)和 [PostgreSQL 初始化脚本](../backend/migration/assets/v0.0.1/postgres/default_data.up.sql) 中 `aiAssistantConfig` 的 `assistant_instructions`。MySQL 字符串中用 `\\n` 表示 JSON 的换行转义，PostgreSQL 普通字符串中用 `\n`。在 `backend` 执行 `go test ./pkg/runtimeconfig -run TestAssistantInstructionsMatchSeeds` 校验三处内容一致。

[`AiMessageCase.runAiRuntime`](../backend/internal/biz/base/ai_message.go) 读取当前配置。[`Runtime.resolvePrompt`](../backend/pkg/agent/runtime.go) 将选定的一份行为指令写入系统消息，未传入行为指令的调用沿用 `base.ai.prompt.instruction`。工具路由和数据使用要求由 `base.ai.prompt.tool_routing_rules` 单独提供，服务端独立执行权限检查和审批。

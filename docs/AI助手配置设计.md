# AI 助手配置

## 编辑入口

平台管理员可以在「AI 助手 → 助手配置」中编辑，并在右侧即时预览欢迎区。也可以通过「系统配置 → AI 助手配置 → 编辑 → 表单」修改四项配置。两个入口编辑同一条记录，保存后在另一入口重新打开即可看到当前值。

| 字段 | 配置字段 | 用途 |
| --- | --- | --- |
| AI 助手名称 | `assistant_name` | 最多 32 字。用于工作台欢迎区及模型自我介绍。留空使用内置名称。 |
| AI 首页欢迎语 | `welcome_message` | 最多 100 字。显示在新会话首页。留空沿用多语言默认问候。 |
| AI 助手图标 | `assistant_icon_url` | 显示在欢迎语旁。支持可正常解码的静态 PNG、JPG、WebP，每张最多 2 MB，宽高各不超过 2048 像素。上传完成后才能保存，移除时恢复内置图标。 |
| AI 助手行为指令 | `assistant_instructions` | 最多 4000 字，保留段落。用于补充职责、回答风格和服务要求。 |

管理端 AI 对话和 BI 智能问数工作台共用欢迎区，重新进入工作台时读取最新的展示配置。站点 Logo、浏览器页签图标和 `aiWorkbenchMode` 控制的入口跳转保持原样。

名称和行为指令用于管理端普通会话的下一轮模型回复，保留系统工具规则、权限检查和审批流程。正在生成及待审批的轮次沿用当前上下文。跨端继续同一管理端会话时沿用会话终端规则。移动端会话、自动化、固定流程和独立 BI 问数接口沿用现有规则。

## 存储与权限

- `system_config.proto` 定义字段结构和校验规则。与 `BaseLogFallbackConfig`、`SecurityProxyConfig` 一样，`AiAssistantConfig` 通过运行配置注册表保存在 `base_config.value` 中。配置键为 `aiAssistantConfig`，位置为「系统内使用」，类型为「表单」。
- 两个页面共用现有的 `PageBaseConfig`、`GetBaseConfig` 和 `UpdateBaseConfig`。保存时统一提交表单 JSON，校验图标文件归属，写入后由系统配置刷新共享缓存。仅具有系统配置编辑权限的平台管理员可以读写，AI 和 MCP 工具无法维护助手自身的行为配置。
- 工作台和普通对话通过 `runtimeconfig.LoadJSON` 读取已保存值。`GET /api/v1/base/config` 仅向管理端下发名称、欢迎语和图标，行为指令由服务端用于本轮模型提示词。操作日志记录配置变更并遮蔽表单值。

## 新库和存量库

新库通过 MySQL 或 PostgreSQL 的初始化脚本获得「助手配置」页面。已初始化的数据库启动后会补齐 `aiAssistantConfig` 表单记录，历史迁移不会重放菜单。

存量库可在「AI 助手」下添加「助手配置」菜单，路径为 `ai/config`，组件为 `system/ai/config/index`，名称为 `AiAssistantConfig`。菜单只控制页面入口。平台管理员沿用「系统配置」菜单和 `base:config:update` 编辑权限，包括图标上传。专页菜单补齐前也可直接在系统配置中编辑。

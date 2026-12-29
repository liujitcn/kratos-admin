# v0.0.1 数据库初始化资源

本文件是 `v0.0.1` 迁移资源的唯一说明文件，描述 MySQL 和 PostgreSQL 初始化 SQL 的内容。

## 当前脚本

| 数据库 | 文件 | 作用 |
| --- | --- | --- |
| MySQL | `mysql/base_ai.up.sql` | 初始化 AI 服务商与模型基础数据。 |
| MySQL、PostgreSQL | `*/base_area.up.sql` | 初始化行政区划基础数据。 |
| MySQL、PostgreSQL | `*/default_data.up.sql` | 初始化系统默认数据、菜单、角色、权限、配置、字典、任务、消息、脱敏策略、租户、开发账号和工作流定义。 |
| MySQL、PostgreSQL | `*/i18n.en-US.up.sql` | 初始化 `en-US` 的 `base_i18n` 翻译数据。 |
| MySQL、PostgreSQL | `*/i18n.ja-JP.up.sql` | 初始化 `ja-JP` 的 `base_i18n` 翻译数据。 |
| MySQL、PostgreSQL | `*/i18n.zh-TW.up.sql` | 初始化 `zh-TW` 的 `base_i18n` 翻译数据。 |
| MySQL、PostgreSQL | `*/i18n_custom.up.sql` | 初始化默认租户管理端固定界面文案的 `base_i18n_custom` 数据。 |
| PostgreSQL | `postgres/z_sync_sequences.up.sql` | 使用 `SELECT setval(...)` 校准显式固定 ID 对应的自增序列。 |

当前纳入迁移资源的 `.up.sql` 文件共有 14 个：MySQL 7 个、PostgreSQL 7 个。语言、流程和脱敏初始化数据统一由 `default_data.up.sql` 维护，不再拆分为独立脚本。

所有数据脚本统一采用「按块组织、块间空一行、块内无注释与空行、每条 SQL 独占一行」的排版，块首以 `-- <表名|target_key> 中文说明` 标注，块按名称字典序排列；`base_ai.up.sql`、`base_area.up.sql`、`default_data.up.sql` 与 `i18n_custom.up.sql` 按表名分块，`i18n.<locale>.up.sql` 按 `target_key` 分块且块内按 `target_id` 升序。MySQL 脚本中的 `SET NAMES` 与外键检查开关保留在文件首尾。

## SQL 内容概览

### `base_ai.up.sql`

包含 `ai_provider`、`ai_model` 两张表的 AI 服务商与模型基础数据（仅 MySQL）。

### `base_area.up.sql`

包含 `base_area` 表的行政区划基础数据，主要由大量 `INSERT` 语句组成。

### `default_data.up.sql`

包含后台运行所需的默认种子数据，主要由按表分组的 `INSERT` 语句组成，涉及：

- 插件及默认租户插件安装：`ai_plugin`、`ai_plugin_installation`。
- 系统配置和组织数据：`base_config`、`base_dept`、`base_post`、`base_tenant`、`base_user`。
- 字典、语言和调度数据：`base_dict`、`base_dict_item`、`base_language`、`base_job`。
- 登录、菜单、角色和权限数据：`base_login_policy`、`base_menu`、`base_role`。
- 消息、Provider 和 OAuth 配置：`base_message_category`、`base_message_provider`、`base_oauth_provider`。
- 脱敏策略示例：`base_redact_rule`、`base_redact_storage_policy`、`base_redact_output_policy`。
- 归档、备份、脚本和工作流数据：`base_table_archive`、`base_table_backup`、`base_script`、`workflow_definition`。

脚本中的固定 ID、菜单层级、角色菜单授权和默认配置共同组成新环境的基础初始化状态。

### `i18n.<locale>.up.sql`

包含 `base_i18n` 的多语言初始化数据，当前有 `en-US`、`ja-JP` 和 `zh-TW` 三个文件。翻译内容覆盖配置名称和值、字典名称、字典项标签、菜单标题、任务名称、OAuth Provider 名称和系统提示语等；每条记录通过 `target_key` 和 `target_id` 关联主数据。

### `i18n_custom.up.sql`

包含 `base_i18n_custom` 的固定界面文案，范围是默认租户（`tenant_id=1`）管理端（`site=2`）的项目管理相关文案，覆盖 `zh-CN`、`zh-TW`、`en-US` 和 `ja-JP`。

### `postgres/z_sync_sequences.up.sql`

不插入业务数据，使用 PostgreSQL `SELECT setval(...)` 根据表中最大 ID 和当前序列值校准自增序列。

## `default_data.up.sql` 初始化范围

MySQL 和 PostgreSQL 的 `default_data.up.sql` 覆盖相同的 25 张表，具体语句和方言差异以各自脚本为准：

`ai_plugin`、`ai_plugin_installation`、`base_config`、`base_dept`、`base_dict`、`base_dict_item`、`base_job`、`base_language`、`base_login_policy`、`base_menu`、`base_message_category`、`base_message_provider`、`base_message_template`、`base_oauth_provider`、`base_post`、`base_redact_output_policy`、`base_redact_rule`、`base_redact_storage_policy`、`base_role`、`base_script`、`base_table_archive`、`base_table_backup`、`base_tenant`、`base_user`、`workflow_definition`。

其中：

- `ai_plugin` 固定初始化内置工具和平台批准的 MCP 工具关联；`ai_plugin_installation` 补齐默认租户的系统插件安装。
- `base_config`、`base_dept`、`base_dict`、`base_dict_item`、`base_job`、`base_language`、`base_login_policy`、`base_menu`、`base_post` 和 `base_role` 提供系统基础配置、组织、权限和调度数据。
- `base_message_category`、`base_message_provider`、`base_message_template` 和 `base_oauth_provider` 提供消息分类、发送渠道、密码重置邮件模板和 OAuth 配置。敏感字段按脚本中的加密约定保存。
- `base_redact_rule`、`base_redact_storage_policy` 和 `base_redact_output_policy` 提供入库、出库脱敏规则及策略示例。
- `base_table_archive` 和 `base_table_backup` 提供归档、备份策略；`base_script` 和 `workflow_definition` 提供脚本审批及默认租户申请审批流程。
- `base_tenant`、`base_user`、`base_dept` 和 `base_post` 提供默认租户、开发账号、部门和岗位数据。

## 国际化数据

三个 `i18n.<locale>.up.sql` 文件均写入 `base_i18n`，覆盖配置名称和值、字典名称、字典项标签、菜单标题、任务名称、OAuth Provider 名称和系统提示语等翻译。`target_key` 按目标表和字段分块、字典序排列，块内按 `target_id` 升序且与主数据脚本中的固定 ID 对应。

`i18n_custom.up.sql` 写入默认租户（`tenant_id=1`）、管理端（`site=2`）项目管理相关的固定文案，包含 `zh-CN`、`zh-TW`、`en-US` 和 `ja-JP`。

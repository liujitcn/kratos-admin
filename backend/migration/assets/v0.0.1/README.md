# 默认初始化资源（各数据库类型公用）

本文件维护 `v0.0.1` 的公用初始化说明，供各数据库类型（`mysql/`、`postgres/`）共用；数据源独有的说明放在对应目录内。服务启动时由 GORM `AutoMigrate` 创建启用迁移的模型，再按文件名执行数据源目录中的 `.up.sql`；SQL 脚本只写默认数据，不重复维护模型对应的建表定义。

## 文件职责

| 文件 | 内容 |
| --- | --- |
| `default_data.up.sql` | 默认语言、配置、部门、岗位、字典、字典项、任务、租户、消息分类、菜单、角色、脱敏规则、表归档、表备份、登录策略和开发账号。 |
| `workflow_default.up.sql` | 默认租户的“新增租户”和“新增租户项目”启用审批单及可视化申请表单。 |
| `base_area.up.sql` | 行政区划基础数据，作为独立脚本参与默认数据源迁移。 |
| `base_redact_rule.up.sql` | 脱敏规则类型示例，以及 `base_redact_storage_policy`、`base_redact_output_policy` 的入库/出库脱敏策略。 |
| `language.up.sql` | 语言初始化数据，与 `default_data.up.sql` 的 `base_language` 对齐，幂等写入（MySQL `INSERT IGNORE` / PostgreSQL `ON CONFLICT DO NOTHING`）。 |
| `i18n.en-US.up.sql` | `en-US` 的 `base_i18n` 翻译数据。 |
| `i18n.ja-JP.up.sql` | `ja-JP` 的 `base_i18n` 翻译数据。 |
| `i18n.zh-TW.up.sql` | `zh-TW` 的 `base_i18n` 翻译数据。 |
| `i18n_custom.up.sql` | 默认租户管理端项目管理固定文案的 `base_i18n_custom` 四语言覆盖数据。 |
| `z_sync_sequences.up.sql` | PostgreSQL 专用，按文件名排在所有种子脚本之后，校准固定 ID 对应的自增序列。 |
| `README.<locale>.md` | 迁移说明的对应语言版本，由迁移框架将文件引用同步到统一翻译表，详情按需读取文件。 |

## 执行与幂等

启动时依次执行自动建表、SQL 迁移、迁移说明翻译同步，以及 OpenAPI、`base_api`、租户菜单和 Casbin 策略同步。`default_data.up.sql`、`base_area.up.sql` 和 `base_redact_rule.up.sql` 在 MySQL 上会临时关闭外键检查并在结束时恢复原值；PostgreSQL 无需会话级调整。

所有初始化记录均使用单行幂等写入（MySQL `INSERT IGNORE`，PostgreSQL `INSERT ... ON CONFLICT DO NOTHING`）：已有唯一键记录会跳过，不覆盖业务数据；脚本不使用批量 `INSERT`、`UPDATE`、`DELETE` 或 `TRUNCATE`。`default_data.up.sql` 中同一表内的记录按 `id` 升序维护，新增默认数据应放在对应的编号位置。

PostgreSQL 脚本显式写入固定 ID 后，会校准相关自增序列。首次新建记录时，分配的 ID 大于表中已有最大 ID。脚本重放只向前推进序列，允许产生编号空洞。

已记录过 `v0.0.1` 的数据库不会因为修改初始化文件而自动重放。验证修改时请使用全新数据库，或按开发环境流程重建数据库。新增功能仍应补齐 `v0.0.1` 的完整初始化状态，不新增更高版本或面向存量库的增量脚本。

### 存量库的 AI 助手页面配置

1. 按对应数据库的 `default_data.up.sql` 补齐字典 `ai_assistant_page`（ID `1520`）及字典项 `15201`、`15202`，同步三个语言脚本中的字典和字典项名称。若编号已占用，通过字典管理按相同编码和值创建并使用实际编号维护译文。
2. 将旧的管理端布尔配置原地转换。仅更新仍是布尔类型的有效记录，保留启用状态和原有选择。以下使用 PostgreSQL 的列名引用方式。

   ```sql
   UPDATE base_config
   SET name = 'AI 助手页面配置', type = 4,
       value = CASE WHEN LOWER(value) IN ('true', '1') THEN '/ai/bi-assistant' ELSE '/ai/chat' END
   WHERE site = 2 AND type = 5 AND deleted_at = 0 AND "key" = 'aiWorkbenchMode';
   ```

   MySQL 执行时，将 `"key"` 改为 `` `key` ``。

3. 将现有配置译文更新为对应语言脚本中的新名称。清理字典缓存，在系统配置页刷新配置缓存，再刷新管理端页面。


## 默认数据

`default_data.up.sql` 当前写入以下默认数据表：

`base_language`、`base_config`、`base_dept`、`base_post`、`base_dict`、`base_dict_item`、`base_job`、`base_tenant`、`base_message_category`、`base_message_provider`、`base_message_template`、`base_oauth_provider`、`base_menu`、`base_role`、`base_user`、`base_redact_rule`、`base_table_archive`、`base_table_backup`、`base_login_policy`。

- 语言：预置 `zh-CN`、`zh-TW`、`en-US`、`ja-JP`，其中 `zh-CN` 为主语言。
- 多租户模式：管理端（`site=2`）和应用端（`site=3`）均预置布尔配置 `enableMultiTenant=true`；关闭后按单租户项目运行并隐藏租户范围字段，配置名称包含英文、繁体中文和日文翻译。
- 登录协议：管理端在 `1160` 预留段中使用 `1161`（`privacyProtocol`，隐私政策）和 `1162`（`serviceProtocol`，服务条款）两项富文本配置，名称和正文包含英文、繁体中文和日文翻译；移动端继续使用 `1230`、`1240`，两端查询与缓存互不借用。存量数据库需补齐这两项管理端记录及译文，再重启服务或刷新配置缓存，修改初始化脚本不会自动补录。
- 基础身份：预置默认租户、系统管理部门、5 个角色模板，以及 `super`、`admin` 两个本地开发账号。账号初始密码为 `112233`，仅用于本地环境。 租户管理员模板包含角色管理页面及新增、删除、编辑、状态修改和权限分配按钮。
- 默认审批单：默认租户预置 `BASE_TENANT_CREATE` 和 `BASE_TENANT_PROJECT_CREATE` 两个启用流程，由 `super` 或 `admin` 角色或签；申请人属于这两个角色之一时自动通过，否则生成对应角色的待审批任务。表单字段按租户和租户项目创建接口的业务字段初始化，申请数据保存为流程实例表单 JSON。
- 配置与字典：包含管理端和应用端配置、验证码、OAuth 自动注册、租户编号显示、多因素认证策略和认证方式；系统站点安全配置按代理、脚本、出站、账号和迁移功能拆分为表单，使用动态列表和键值列表维护白名单与账号映射；日志入库回退使用表单类型配置 `baseLogFallback`，日志保留策略写入 `base_table_archive`，数据库备份策略写入 `base_table_backup`，会话生命周期和上传扫描由 `authn.session`、`oss.upload_security` 配置；持久化字典覆盖菜单、审计、登录策略、消息、权限、代码生成、脚本语言、脚本触发方式、AI知识库文档状态、智能问数状态和AI模型分类等枚举。
- 任务与消息：任务编号 `1000-1004` 分别用于资源翻译、消息投递恢复、数据表归档、数据表备份和日志入库回退；消息投递恢复与日志入库回退默认启用，归档和备份默认关闭。归档配置保存在 `base_table_archive`，备份配置保存在 `base_table_backup`。消息分类预置系统、安全、任务、业务四类；分类的 `inbox_enabled` 标记是否包含站内信，`provider_id` 保存额外消息 Provider ID JSON 数组，Provider 模板按分类与 Provider 保存在 `base_message_template`。
- 菜单与权限：预置首页、租户管理、用户管理、AI助手、BI分析、系统管理和Demo演示七个管理端根菜单，以及移动端根菜单 `99000000`。AI助手、BI分析、系统管理和Demo演示根菜单依次为 `90000000`、`91000000`、`97000000`、`98000000`。AI助手下 AI供应商页面 ID 为 `90010000`，BI智能问数工作台隐藏入口 ID 为 `90991000`，AI助手会话页 ID 为 `90050000`；顶部 AI 助手入口通过管理端的「AI 助手页面配置」选择站内路由，默认打开 `/ai/chat`。系统管理下按排序包含基础管理、接口限流、OA 审批、权限管理、登录管理、消息通知、数据脱敏、数据备份、数据归档、日志审计、定时任务、系统脚本、系统运维、开发工具 14 个二级目录，编号分别为 `97010000`、`97020000`、`97030000`、`97050000`、`97100000`、`97150000`、`97200000`、`97250000`、`97300000`、`97350000`、`97400000`、`97410000`、`97450000`、`97500000`。OA 审批目录包含审批中心 `97030100`、流程定义 `97030500` 和审批委托 `97031000` 三个页面，支撑工作流实例提交、任务审批/转办/加签/撤回、流程定义设计与启停、审批委托维护。消息通知下包含发送渠道 `97151000` 和消息模板 `97151500` 页面；接口限流目录使用 `97020000`，其限流规则和限流策略页面分别为 `97020100`、`97020500`。同一父级下的三级页面编号按 `01`、`05`、`10`、`15` 等间隔预留，例如基础管理页面从 `97010100` 到 `97013000`；按钮 ID 使用所属页面前缀及操作编号。AI Provider 配置 `ai_provider` 由 AI供应商页面维护，新增和编辑权限同时允许测试草稿中的全部模型；管理端与应用端通过独立模型选项接口查询已启用 Provider 和模型，快捷入口继续由快捷入口接口返回。
- 基础管理页面按 `97010100`、`97010500`、`97011000`、`97011500`、`97012000`、`97012500`、`97013000` 预留间隔，系统配置使用 `97012000`，统一维护 Key、类型和值；类型 6 为表单，编辑时加载已注册字段，不再提供独立系统参数页面。数据备份和数据归档分别直挂配置、记录、恢复记录三个页面。系统运维包含运行监控、运行日志、缓存查询和数据库迁移记录（原升级历史）；开发工具仅展示接口文档和代码生成。字典数据仍为基础管理下的隐藏页面 `97012500`；代码生成隐藏配置及预览页为开发工具下的 `97501000` 至 `97502500`，代码生成按钮位于页面 `97500500` 下。
- 限流策略：策略的接口操作名以 JSON 数组保存在 `base_api_rate_limit_policy.operations`。同一接口存在多条启用策略时，按策略 ID 升序匹配并只执行首条命中策略，不叠加后续策略。
- 消息投递：分类的 `inbox_enabled` 与 `provider_id` 定义投递目标。任务派发时在 `base_message_delivery` 为站内信和 Provider 收件目标分别创建记录；Provider 记录保留 Provider ID，重试时读取当前 Provider 凭据和分类模板。
- 安全能力：登录策略菜单及其服务、按钮权限只授予平台超级管理员；OAuth 登录方式位于登录管理下并排在在线会话之前，只授予系统管理员；在线会话菜单及下线权限授予平台管理员和租户管理员，租户管理员仅限本租户。初始化九种内置 OAuth Provider，预置的 Gitee、GitHub、Google、微信小程序保持启用，其余 Provider 默认停用。OAuth、AI 和消息 Provider 密钥分别通过 `base_redact_storage_policy` 的 `ENCRYPT` 策略加密，`algorithm` 使用 `AES_GCM`，主表存储密文 payload（不含 `ENC[]`）；AI 密钥存储在 `ai_provider.api_key`，消息 Provider 密钥存储在 `base_message_provider.client_secret`，管理接口只返回是否已配置状态。开放授权客户端凭据 `oauth_client.client_secret` 与 `oauth_client.crypto_key`、多因素认证 `base_user_mfa_totp.secret` 同样通过入库脱敏 `ENCRYPT` 策略加密，业务层直接保存和读取明文。`base_third_account.union_id` 保存 OAuth 提供的可选跨应用标识，供钉钉和飞书应用消息解析接收人；原 `identifier` 仍用于登录绑定。默认创建一条全局登录策略记录。数据脱敏菜单及默认手机号响应掩码授予系统管理员；OAuth 客户端管理菜单、多因素认证配置和认证方式字典直接写入初始化数据。相关业务表由数据层自动迁移创建。
- 脱敏规则：`base_redact_rule.up.sql` 初始化当前代码支持的规则类型示例，以及按数据源保存的用户手机号、邮箱、证件号入库策略和按服务名保存的用户列表、分页、详情接口出库策略；规则编码和参数由数据库维护，新增已有规则类型的模板只需增加数据库记录；管理端通过“数据脱敏”下的脱敏规则、存储脱敏策略和响应脱敏策略页面维护。

`base_area.up.sql` 独立写入行政区划数据，并与 `default_data.up.sql` 一起按文件名参与版本迁移。站内信与 Provider 投递共用 `base_message_delivery`；MFA、OAuth 登录方式、OAuth 客户端、语言、翻译、脱敏和限流相关表均由数据层自动迁移创建，SQL 文件不负责建表。

## 多语言数据

三个 `i18n.{locale}.up.sql` 文件各包含当前主数据对应的 `base_i18n` 记录，覆盖系统配置值与名称、字典名称、字典项标签、菜单标题、定时任务名称、OAuth 登录方式名称和提示语。`target_key` 使用 `表名.字段名` 标识目标，例如 `base_config.name`、`base_menu.meta.title` 和 `base_oauth_provider.description`。每条翻译独立插入，主数据文件名排在语言文件之前，确保引用的目标记录先存在。

`i18n_custom.up.sql` 写入默认租户（`tenant_id=1`）管理端（`site=2`）项目管理固定文案的 `zh-CN`、`zh-TW`、`en-US` 和 `ja-JP` 覆盖项，包含公共项目名称、租户项目字段、项目授权字段及项目授权说明。

新增或调整配置、字典、菜单、任务时，要同时检查对应的三个语言脚本和 `README.<locale>.md`，保持 `target_id`、语言代码和主数据一致。

个人信息菜单授予本人登录记录查询权限，服务端固定当前用户与租户；在线会话菜单及下线权限授予平台管理员和租户管理员，租户管理员仅限本租户。项目目录由默认租户维护，租户管理员可在项目授权菜单中为本租户主体配置项目范围。

租户管理根目录为 `20000000`（排序 20），租户页面为 `20010000`、按钮为 `20010100` 至 `20010400`；用户管理根目录仍为 `30000000`（排序 30）。

代码生成将菜单权限片段按表标记合并到本目录的 `default_data.up.sql`，不创建新版本。还原操作恢复脚本及生成前的菜单、译文和权限；业务表数据不受影响。

首页入口 `/dashboard` 的页面菜单（`10010000`）统一使用“首页”名称和 `HomeFilled` 图标；对应菜单译文同步维护。

管理端菜单图标统一使用图标选择器提供的 Element Plus 图标；配置、备份/归档、审计日志和运行监控按页面用途区分，移动端图标约定保持独立。

迁移记录使用 `up_files`、`down_files`、`description_files` 三个 JSON 字段保存文件路径和 SHA-256，正文按需读取。部署时须保留历史文件。

工作流脚本恢复任务 `1007` 调用 `system.admin.WorkflowScriptRetry`，按 `0 * * * * *` 每分钟扫描待执行、退避到期及租约过期的脚本。审批中心 `97030100` 同时授予 `RetryWorkflowScript` 操作（`PUT /api/v1/admin/workflow/instance/{instance_id}/script-run/{id}/retry`）；服务端按租户及申请人/参与者/管理数据范围再次鉴权，不新增独立按钮权限。`base_api` 由启动时的生成 HTTP/OpenAPI 注册同步，不预设 API ID。任务使用幂等插入，已有同 ID 任务不会被覆盖。

流程定义页授予 `PageWorkflowScript`，新增/编辑按钮授予 `TestWorkflowScript`。专用接口只列出可用于工作流的 JavaScript 启用脚本且不返回源码；试运行仅接受已保存脚本 ID 与上下文，不授予共享脚本任意源码执行权限。输入为 form/variables/workflow/node/idempotency_key；提交校验输出 allowed/message/variables，节点输出 variables，审批人输出 user_ids，终态输出 variables/actions。共享脚本管理仍维护原有九种语言。

启动恢复记录使用 `START` 阶段及 `script_id=0`，不执行脚本、不写共享脚本日志。无 `OnCreated` 或关联已确认可扫描恢复；有 `OnCreated` 必须注册 `RegisterBindingVerifier` 读取宿主持久化关联。扫描及人工重试遇到未确认关联先核验，true 才恢复，false/错误将 START 记为 FAILED 并退避，实例保持 PENDING，不触发业务动作。不得因确认未落库或超时关闭申请；只有 `OnCreated` 明确返回错误才中止且不触发业务动作。

AI 对话沿用管理菜单 `90990000` 与移动菜单 `99101000`，不增加独立插件或自动化菜单。管理端授予插件与自动化管理权限；移动端仅授予目录、账号和工具查询、本人计划与记录查询、运行一次、停止本次、结果继续讨论、插件选用和本人审批。报告由显式装配的插件工具生成，文件下载复用 `FileService/DownloadFile`；旧报告 HTTP 接口与对应权限已移除。

插件五表 `ai_plugin`、`ai_plugin_installation`、`ai_plugin_tool`、`ai_plugin_tool_policy`、`ai_plugin_connection`、自动化两表 `ai_automation`、`ai_automation_run` 和 AI 文件表 `ai_file` 均已注册到默认数据源 Models，由模型自动创建。`default_data.up.sql` 插入内置、Xberg、Gotenberg、MarkItDown 插件及已有租户的缺失安装。内置插件固定 ID `1`，Xberg、Gotenberg、MarkItDown 分别固定 ID `2`、`3`、`4`；种子同时向前推进 PostgreSQL 自增序列，防止后续插件创建冲突；重复执行允许产生序列空洞。安装按稳定编码 `builtin`、`xberg`、`gotenberg`、`markitdown` 关联；已有安装的停用状态和终端策略不会被覆盖。三个 MCP 端点使用 `192.168.60.83` 私网白名单和 `allow_private` 配置，Gotenberg Bearer Token 不写入初始化脚本，需在连接页面录入；关闭迁移时须事先补齐四项插件种子，运行期同步不再创建固定编号记录。

唯一 AI 自动化扫描任务为 `1008`、`base.AiAutomationDispatch`、秒级 cron `0 * * * * *`，三个任务名称译文在 MySQL/PostgreSQL 同步维护；不为每条用户计划登记系统任务。消息分类 `6`、code `ai_automation` 仅启用 inbox，`provider_id=[]`；结果提醒跳转既有 `AI` 页面并由服务端校验本人权限。新库初始化或开发库重建后生效，已执行过本版本的数据库不会自动重放。

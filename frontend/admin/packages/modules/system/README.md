# @liujitcn/kratos-admin-system

System 管理端业务模块。系统管理、个人中心（含 MFA 与三方账号绑定）、AI 助手、开放授权客户端的请求、RPC、页面与模块定义在同一个 npm 包内维护；宿主只有安装并注册本包后，才会提供这些能力。

`src/demo/` 向 Core 组件文档贡献本模块 21 个组件的说明、源码用法和 API。可独立展示的组件使用本地演示；账号、权限和真实服务容器只提供接入说明。参数变化后在 workspace 根执行 `pnpm generate:component-docs`。

## 目录结构

```text
packages/modules/system
├── src
│   ├── api
│   │   │   ├── base/v1
│   │   │   └── system/admin/v1
│   ├── config
│   ├── utils
│   ├── components
│   ├── rpc
│   ├── typings
│   ├── views
│   │   ├── ai
│   │   ├── base
│   │   ├── profile
│   │   └── tool
│   ├── ai.ts
│   ├── index.ts
│   └── module.ts
├── package.json
├── README.md
├── tsconfig.json
└── tsconfig.package.json
```

## 根文件

| 路径                    | 作用                                                    |
| ----------------------- | ------------------------------------------------------- |
| `src/index.ts`          | npm 主入口，导出 System 模块、AI 扩展契约和租户项目管理组件。 |
| `src/module.ts`         | 注册 System 页面、AI 顶部入口、个人中心菜单和路由行为。 |
| `src/ai.ts`             | 定义 AI 流程卡片扩展名称、类型和读取入口。              |
| `src/components/api/ApiTransfer.vue` | 菜单与限流策略共用的 API 穿梭选择器。 |
| `src/components/api/apiTransfer.ts` | 加载 API 目录并生成统一的穿梭框选项。 |
| `src/components/ai/Ai.vue` | System 提供的 AI 顶部工具入口。 |
| `src/components/ai/ChatPanel.vue` | 管理端 AI 聊天展示入口，支持正文、工具和结构化结果插槽。 |
| `src/components/ai/AiFlowBlocks.vue` | 按模块注册顺序筛选并组合 AI 结构化流程块渲染器。 |
| `src/components/ai/chat.ts` | AI 聊天消息类型、归一化辅助函数和 direct stream 解析器公开入口。 |
| `src/components/ai/useAiChatState.ts` | 不依赖页面布局的会话、消息、模型、知识库和草稿状态容器。 |
| `src/components/ai/useAiChatStream.ts` | 不依赖页面布局的 direct stream、活动时间线和取消状态容器。 |
| `src/components/account/ChangePasswordForm.vue` | 个人中心与强制改密弹窗共用的修改密码表单。 |
| `src/components/account/ForcedPasswordDialog.vue` | 登录成功后在当前业务页面展示的强制改密弹窗。 |
| `src/components/i18n/DynamicI18nCell.vue` | 翻译资源列表单元格，悬停预览当前语言之外的内容。 |
| `src/components/i18n/DynamicI18nEditor.vue` | 动态资源多语言编辑器。 |
| `src/components/i18n/dynamicI18n.ts` | 动态资源翻译状态和表单辅助类型。 |
| `src/components/log/LogTable.vue` | 日志列表的通用表格组件。 |
| `src/components/log/log.ts` | 日志列表列和查询辅助函数。 |
| `src/components/notification/Notification.vue` | System 提供的站内信顶部工具入口。 |
| `src/components/tenant-project/TenantProjectSelect.vue` | 租户项目树选择器，默认租户显示“租户 / 项目”，普通租户显示当前租户项目。 |
| `src/components/tenant-project/TenantProjectText.vue` | 租户项目列表展示组件，按当前租户身份自动组合名称；支持仅传项目 ID 并从公共目录解析名称。 |
| `src/components/tenant-project/tenant-project-catalog.ts` | 租户项目公共目录缓存，按账号加载树或项目选项并维护 ID 到租户/项目名称的映射。 |
| `src/components/tenant-project/tenant-project-scope.ts` | 租户项目范围组合状态，提供与搜索条件配套的 ProTable 列、范围归一化和展示文本解析。 |
| `src/components/tenant-project/TenantProjectManager.vue` | 可复用的租户项目管理组件，支持追加列、业务数据加载、操作和作用域插槽。 |
| `src/components/tenant-project/tenant-project-manager.ts` | 租户项目管理组件的扩展类型、双键上下文和数据合并辅助函数。 |
| `src/components/tenant-project-grant/ProjectGrantDialog.vue` | 岗位、角色、部门和用户的项目授权弹窗。 |
| `src/rpc/**/*.ts`       | System 页面与 API 自包含的 RPC 类型。                   |
| `src/typings/*.d.ts`    | 声明 System 页面使用的 Markdown 和 Swagger 模块。       |
| `package.json`          | 声明依赖以及公开的模块入口、API 和 RPC 子路径。         |
| `README.md`             | System 模块的目录、页面和 API 文件说明。                |
| `tsconfig.json`         | 开发态类型检查配置。                                    |
| `tsconfig.package.json` | npm 发布声明文件生成配置。                              |

## API 文件

| 路径                                         | 作用                                      |
| -------------------------------------------- | ----------------------------------------- |
| `src/api/base/v1/ai_message.ts`              | AI 消息服务请求。                         |
| `src/api/base/v1/ai_session.ts`              | AI 会话服务请求。                         |
| `src/api/base/v1/ai_tool.ts`                 | AI 工具服务请求。                         |
| `src/api/base/v1/ai_provider.ts`             | AI Provider 模型选项服务请求。            |
| `src/api/base/v1/notification.ts`             | 站内信服务请求。                          |
| `src/api/base/v1/oauth.ts`                   | 个人中心三方账号绑定服务请求。            |
| `src/api/base/v1/sse.ts`                     | SSE 服务请求。                            |
| `src/api/system/admin/v1/auth.ts`            | 个人中心认证服务请求。                    |
| `src/api/system/admin/v1/base_*.ts`          | System 基础服务请求。                     |
| `src/api/system/admin/v1/base_rate_limit_rule.ts` | 限流规则模板服务请求。                 |
| `src/api/system/admin/v1/ai_provider.ts`            | AI供应商与启用供应商选项请求。            |
| `src/api/system/admin/v1/base_api_rate_limit_policy.ts` | 接口限流策略服务请求，策略接口以数组维护。 |
| `src/api/system/admin/v1/base_i18n_custom.ts` | 管理端固定文案自定义翻译请求。             |
| `src/api/system/admin/v1/code_gen*.ts`       | 代码生成服务请求。                        |
| `src/api/system/admin/v1/oauth_client.ts`    | 开放授权客户端服务请求。                  |
| `src/api/system/admin/v1/ops_monitoring.ts`  | 运维监控服务请求。                        |
| `src/api/system/admin/v1/runtime_log.ts`     | 运行日志服务请求。                        |
| `src/api/system/admin/v1/cache.ts`           | 运行时缓存服务请求。                      |
| `src/api/system/admin/v1/workflow_definition.ts`  | 工作流流程定义服务请求。               |
| `src/api/system/admin/v1/workflow_instance.ts`    | 工作流流程实例服务请求。               |
| `src/api/system/admin/v1/workflow_task.ts`        | 工作流审批任务服务请求。               |
| `src/api/system/admin/v1/workflow_delegation.ts`  | 工作流审批委托服务请求。               |
| `@liujitcn/kratos-admin-core/api/base/v1/mfa` | 当前用户 MFA 服务请求。                   |

`src/config` 维护运行配置定义，`src/utils` 维护 SSE 订阅、响应归一化和代码生成序列化等内部辅助；这些文件不属于 Proto 服务 API。

备份恢复与归档恢复页统一使用 `ProTable` 展示记录，支持按恢复状态搜索。列表头部的手工恢复按钮按执行权限显示。打开 `FormDialog` 后，按数据源、库名或表名和执行时间搜索并选择成功记录，填写其余恢复参数后提交。弹窗关闭时重置表单和校验，提交成功后刷新列表。

限流算法参数辅助位于 `src/utils/rateLimit.ts`，负责按算法解析默认参数、校验参数快照和格式化算法名称。

限流规则支持令牌桶、固定窗口、滑动窗口计数、滑动窗口日志和漏桶。规则默认参数与策略参数快照均按算法专属 JSON 字段解析；策略编辑时选择规则会载入该规则的默认参数，提交后可独立调整快照。

## 页面文件组

在线会话页面使用 `table-box + ProTable` 标准列表布局，由 ProTable 统一提供搜索、表格卡片、工具栏和分页，支持租户与账号筛选及会话下线。租户列复用 ProTable 的枚举映射显示租户名称，筛选仍按 `tenant_code` 精确匹配。

| 路径                                                           | 作用                               |
| -------------------------------------------------------------- | ---------------------------------- |
| `src/views/ai/chat/`                                           | AI 会话、消息和附件页面。          |
| `src/views/ai/shortcut/shortcut-dialog.vue`                     | 快捷入口新增和编辑使用两步向导，查看使用「基本信息」「流程设计」两个只读标签页。 |
| `src/views/base/api/index.vue`                                 | API 资源管理页。                   |
| `src/views/base/rate-limit-rule/index.vue`                     | 限流规则模板管理页。               |
| `src/views/base/api-rate-limit-policy/index.vue`               | 接口限流策略页；同一接口多策略按 ID 升序首条生效。 |
| `src/views/base/ai-provider/index.vue`                         | AI 供应商维护页，在同一表单维护模型与分类配置。                          |
| `src/views/base/area/index.vue`                                | 行政区域管理页。                   |
| `src/views/base/config/index.vue`                              | 系统配置管理页，包含普通配置和日志入库回退等表单配置。                   |
| `src/views/base/i18n-custom/index.vue`                         | 国际化自定义翻译管理页。           |
| `src/views/base/backup-management/archive-config/index.vue`    | 数据归档配置页。                   |
| `src/views/base/backup-management/archive-record/index.vue`    | 数据归档执行记录页。               |
| `src/views/base/backup-management/archive-restore/index.vue`   | 数据归档人工恢复与恢复记录页。     |
| `src/views/base/backup-management/backup-config/index.vue`    | 数据备份配置页。                   |
| `src/views/base/backup-management/backup-record/index.vue`    | 数据备份执行记录页。               |
| `src/views/base/backup-management/backup-restore/index.vue`   | 数据备份人工恢复与恢复记录页。     |
| `src/views/base/dept/index.vue`                                | 部门管理页。                       |
| `src/views/base/dict/index.vue`                                | 字典类型管理页。                   |
| `src/views/base/dict/item.vue`                                 | 字典项管理页。                     |
| `src/views/base/job/index.vue`                                 | 定时任务管理页。                   |
| `src/views/base/job/log.vue`                                   | 定时任务执行日志页。               |
| `src/views/base/menu/index.vue`                                | 菜单管理页。                       |
| `src/views/base/migration/index.vue`                           | 数据迁移管理页。                   |
| `src/views/base/post/index.vue`                                | 岗位管理页。                       |
| `src/views/base/role/index.vue`                                | 角色管理页，菜单权限通过标准弹窗分配。 |
| `src/views/base/tenant/index.vue`                              | 租户管理页。                       |
| `src/views/base/tenant-project-grant/index.vue`                  | 项目授权管理页。                   |
| `src/views/base/user/index.vue`                                | 用户管理页。                       |
| `src/views/base/user/components/dept-tree.vue`                 | 用户页的部门树筛选组件。           |
| `src/views/profile/`                                           | 个人中心与安全设置页面。           |
| `src/views/tool/api-doc/index.vue`                             | OpenAPI/Swagger 文档页。           |
| `src/views/tool/code-gen/table/index.vue`                      | 代码生成数据表列表页。             |
| `src/views/tool/code-gen/columns/index.vue`                    | 代码生成字段配置页。               |
| `src/views/tool/code-gen/columns/option-copy.ts`               | 字段选项复制规则。                 |
| `src/views/tool/code-gen/proto/index.vue`                      | Proto 生成配置页。                 |
| `src/views/tool/code-gen/preview/index.vue`                    | 代码生成预览入口。                 |
| `src/views/tool/code-gen/preview/capabilities.ts`              | 预览文件能力和操作规则。           |
| `src/views/tool/code-gen/preview/data.ts`                      | 预览树和文件数据转换。             |
| `src/views/tool/code-gen/code-preview/index.vue`               | 单个文件代码预览页。               |
| `src/views/tool/code-gen/components/CodeGenProgressDialog.vue` | 代码生成进度弹窗。                 |
| `src/views/tool/code-gen/components/CodePreviewPane.vue`       | 代码内容预览面板。                 |
| `src/views/tool/code-gen/config.ts`                            | 代码生成页面的公共配置。           |

| `src/views/base/language/index.vue` | 语言配置管理页。 |
| `src/views/base/oauth-client/index.vue` | 开放授权客户端管理页。 |
| `src/views/tool/runtime-log/index.vue` | 运行日志控制台、历史文件和下载页。 |
| `src/views/tool/cache/index.vue` | 运行时缓存查询页，展示键、值、TTL 和时间元数据。 |
| `src/views/workflow/approval/index.vue`                       | 工作流审批中心页，支持按审批类型与流程名称或编码查询，使用标准弹窗办理审批、转办和加签。 |
| `src/views/workflow/approval/submit-dialog.vue`               | 发起申请弹窗，按流程定义动态渲染 ProForm 字段。 |
| `src/views/workflow/definition/index.vue`                     | 工作流流程定义列表页。             |
| `src/views/workflow/definition/definition-dialog.vue`         | 流程定义新增和编辑使用三步向导，校验失败时自动定位到对应步骤。 |
| `src/views/workflow/definition/definition-view.vue`            | 流程定义详情抽屉，按「基本信息」「申请表单」「流程设计」三个标签页只读展示，支持查看节点和连线属性。 |
| `src/views/workflow/definition/workflow-graph.vue`            | 设计器与流程定义查看器共用的 Vue Flow 流程画布，支持节点拖拽、端口连线、平滑连线、缩放、小地图与办理状态高亮；审批详情在节点悬浮展示活动信息。 |
| `src/views/workflow/definition/graph-draft.ts`                | 节点图草稿序列化、校验与拓扑自动布局纯逻辑，保存前统一整理节点坐标并校验画布与表单连线。 |
| `src/views/workflow/delegation/index.vue`                     | 工作流审批委托页。                 |

租户管理页创建租户时会自动初始化并启用 `admin` 管理员账号；有全局初始化密码时复用该密码，没有配置时通过创建响应一次性展示随机初始密码。

## 接入

宿主安装本包后，在模块清单中注册：

```ts
import { systemAdminModule } from "@liujitcn/kratos-admin-system";

export const adminModules = [systemAdminModule];
```

动态菜单组件路径必须包含模块前缀，例如：

| 页面     | `component`                     |
| -------- | ------------------------------- |
| 用户管理 | `system/base/user/index`        |
| 个人中心 | `system/profile/index`          |
| AI助手 → AI助手 | `system/ai/chat/index` |
| AI助手 → 助手配置 | `system/ai/config/index` |
| API 文档 | `system/tool/api-doc/index`     |

不再兼容 `base/user/index`、`profile/index` 等无模块前缀路径。不同业务模块可以拥有同名 `views`，core 会按 `<module>/<view>` 解析，不发生覆盖。

跨模块跳转使用 Vue Router；复用 System 代码时只引用 `package.json#exports` 公开的 npm 子路径。

业务列表需要“租户 / 二级资源”查询条件与所属列时，使用根入口导出的 `useTenantProjectScope`：它按当前账号加载公共项目目录（默认租户为租户树，普通租户为项目选项），维护项目 ID 到“租户名 / 项目名”的映射，并返回 `column`（同时包含表格渲染和 `search.render`，列与查询条件天然共用同一份范围状态）和 `normalizeParams`、`projectSelections` 等范围工具。二级资源名称通过 `resourceLabelKey`、`allResourceLabelKey` 指定国际化键，默认使用项目文案，换成门店等资源时只需替换加载目录与国际化键。列表行只需提供项目 ID（可选租户 ID），单元格由 `TenantProjectText` 自动解析为两级文本；导出可复用 `resolveTenantProjectLabel`。

租户项目管理组件通过 `TenantProjectManager` 公开。默认租户创建项目时在表单中选择目标租户，普通租户由服务端自动使用当前租户；默认租户查询全部项目，普通租户按项目授权范围查询。当前宿主的业务页面可以传入 `extraColumns`、`extraActions` 和 `loadExtraData`：扩展列可通过 `after` 指定插入到哪个基础字段后面，列的同名表格插槽会沿用该位置；数据加载器接收当前页的 `tenant_id + project_id` 集合，单条操作回调接收同一组双键以及项目基础数据。组件也会透传表格具名插槽，并向行插槽增加 `tenantProject` 上下文；保存业务配置后可通过组件实例的 `refresh()` 刷新列表。按业务字段搜索或排序时，应由对应接口参与分页查询，不能只在当前页加载后过滤。

当前仓库的业务页面可以在自己的页面中包装该组件，并通过菜单将项目管理页面的 `component` 指向包装页面：

```vue
<template>
  <TenantProjectManager
    ref="manager"
    :extra-columns="columns"
    :extra-actions="actions"
    :load-extra-data="loadExtraData"
  />
  <ProjectConfigDialog v-model="configVisible" :project="selectedProject" @saved="manager?.refresh()" />
</template>

<script setup lang="ts">
import { TenantProjectManager, type TenantProjectAction, type TenantProjectExtraDataLoader } from "@liujitcn/kratos-admin-system";
</script>
```

包装页面、业务 API 和弹窗属于当前宿主的业务模块；`apps/admin` 只在模块清单中加载对应模块。

System 页面只通过 `systemAdminModule.views` 注册，不作为 npm 子路径公开。模块内组件默认不对外开放；`TenantProjectManager` 是显式公开的跨业务复用组件，其他组件仍保持内部使用。

登录、菜单和用户信息等运行底座属于 core；个人中心、AI 助手及其顶部入口属于 System。System 可以引用 core 的公共导出，core 不得反向依赖 System；其他业务模块只能通过 `AdminModule.staticViews` 显式替换默认登录页或状态页。

System 的 API 与 RPC 都按 Proto 完整层级维护，API 文件名与对应 Proto 服务文件名保持一致。当前服务端契约尚未完成细粒度拆分，因此 System 与 core 可能分别包含同一服务生成文件；这些文件由项目命令生成，不在本包手工去重或改写。

## 新增页面

- `system/base/dashboard/index`：后台工作台概览和趋势统计。
- `system/base/file/index`：文件资产元数据查询和删除。
- `system/base/i18n-custom/index`：按位置、语言和语言键维护管理端固定文案覆盖。

## AI 扩展

AI 对话与 BI 智能问数共用欢迎区和输入框旁的「快捷提问」，可用「换一批」浏览其他入口。普通入口先将标题加入当前会话草稿，可移除、补充文字或直接发送；输入区和每条用户消息的提示词详情默认收起。已发送的快捷提问不可编辑，重新生成沿用发送时的提示词和补充内容。手动输入同名标题按普通文本处理，流程入口仍按原动作执行。

AI Provider 在“AI助手 → 模型管理”维护，AI 模型在“AI助手 → AI模型”维护；模型按分类（聊天、向量、重排、图片、视频、语音）挂在供应商下，表单按分类展示个性化配置字段，聊天与向量模型可在保存前测试连通性，结果仅保存在当前页面状态。AI 对话页位于“AI助手 → AI助手”，顶部入口可直接打开该页面；对话页通过独立的聊天模型选项接口选择已启用的聊天模型。模型 API Key 使用存储脱敏策略加密，管理接口只返回是否已配置状态。

System 导出 `ADMIN_AI_EXTENSION`、`AdminAiExtension`、`AdminAiFlowBlockRenderer`、`getAdminAiExtension()` 和 `getAdminAiFlowBlockRenderers()`。其他业务模块可以在 `AdminModule.extensions` 中使用该扩展名提供旧版 `flowBlocks` 组件，或提供带 `key`、`component`、可选 `types` 的 `flowBlockRenderers` 列表；AI 会话页会按模块注册顺序组合渲染器，并把匹配类型的流程块交给对应组件。弹窗通过 `dialogs` 按业务键注册，旧 `biCardDialog` 仅作为兼容字段保留。

AI 扩展按能力合并，不同模块提供的流程块渲染器与建卡弹窗可以共存；旧版单组件扩展继续可用，读取时不修改模块原始配置。

仓库当前没有内置流程卡片组件；未提供 `flowBlocks` 时 AI 会话仍按普通消息展示。未启用 BI 时隐藏问数建卡入口。扩展组件由实际业务模块自行实现，不属于 System 的内置能力。

## 命令

```bash
pnpm --filter @liujitcn/kratos-admin-system type:check
pnpm --filter @liujitcn/kratos-admin-system build:package
pnpm --filter @liujitcn/kratos-admin-system pack
```

### 扩展系统配置表单

系统配置类型选择“表单”后，按配置 Key 从 `runtimeConfigDefinitions` 查找定义，使用 `createModel()` 创建默认模型，再用后台 `value` 中的 JSON 对象覆盖默认字段，最终由 `ProForm` 渲染。切换 Key 会重新创建模型和表单控件；保存前执行字段校验，再将模型序列化为 JSON。未注册的 Key 显示不可用提示，不能提交表单值。

新增表单时，在业务模块中定义 `RuntimeConfigDefinition`，并在模块初始化时调用 `registerRuntimeConfig(definition)` 注册一次，无需修改系统配置页面。System 内置定义放在 `src/config` 并加入 `runtimeConfigDefinitions`。注册必须在打开配置页面之前完成，Key 必须唯一，并与后端消费配置时使用的 Key 一致。

```ts
import { registerRuntimeConfig } from "@liujitcn/kratos-admin-system/config";
import { notificationConfig } from "./config/notification";

registerRuntimeConfig(notificationConfig);
```

每个定义维护 `key`、`titleKey`、`descriptionKey`、`icon`、`createModel` 和 `fields`，可参考 `src/config/base-log-fallback.ts`。字段通过 `prop` 绑定模型，`component` 指定控件，`props` 传递参数，`options` 提供选项；单选用 `radio-group` 或 `select`，多选用 `checkbox-group` 或 `select` 配合 `props.multiple: true`，数组字段默认值应为 `[]`。服务器目录路径目前使用 `input`，保存的路径由后端解释。

标题、提示和校验分别通过 `labelKey`、`labelTooltipKey`、`rules.messageKey` 翻译，相关 Key 需加入模块语言包。选项文案通过 `options: () => [...]` 在函数中调用 `t()`，不要在模块初始化时固定翻译结果。新增定义需要构建发布前端；后端仍需实现对应配置的读取和业务处理。

字段国际化默认入口使用 Element Plus 标准按钮搭配 Languages 翻译图标（与顶部语言切换一致），保留悬停说明和无障碍名称；ProForm 单行输入框通过 el-input 的 append 插槽展示，多行及独立场景使用普通按钮，不使用自定义拼接样式。自定义 trigger 插槽（如列表文字入口）保持原有展示。

国际化编辑弹窗使用 Element Plus 横向表单，语言标签在左侧统一占 100px，输入框及翻译操作位于右侧；单行和多行编辑均保持左右布局。
代码生成进度弹窗统一补齐 HTTP 和 SSE 快照中被 ProtoJSON 省略的零值计数，任务及表级进度在生成初期显示 0，避免出现 NaN。

数据库迁移记录的模块、数据源、版本和时间仅在左侧列表展示，右侧直接展示文件 Tab。详情按文件展示：说明、升级和回退文件各占一个 Tab，标签显示原始文件名，面板显示路径；Markdown 独立渲染，SQL 独立查看和复制，内容区域填满 Tab 下方的剩余高度并在内部滚动。切换记录后选中第一个文件，仅渲染当前 Tab 的正文。

AI 会话列表组件位于 `src/components/AiSessionPanel/index.vue`，AI 助手与 BI 问数历史共用。组件通过泛型复用记录的 ID、标题和摘要；`editable=false` 时隐藏重命名和删除菜单，不改变原 AI 会话操作。

## AI 工具人工确认

AI 对话在写操作前显示确认卡片，列出全部待执行工具、冻结 JSON 参数和 10 分钟确认截止时间。用户可确认、拒绝或删除该消息，刷新页面后保留待确认状态。同一会话须先处理当前确认再继续发消息；待确认期间禁止编辑、重试和重复提交。已确认且结果明确的消息允许重新生成，重新生成会清除旧审批状态并重新走流程，后续新写调用会显示新的确认卡片；外部结果未知时仍禁止自动重放，需先核对结果后发送新请求。

仅最新消息显示重试或重新生成入口，历史消息仍可复制、删除、朗读或创建分支。每轮附件合计不超过 20 MiB；后端在调用模型前校验含历史及附件编码的输入总量不超过 28 MiB，超出时提示减少附件或新建会话。
重新生成会先清除当前助手气泡的失败状态并显示生成中；重新发送成功受理后清空当前会话草稿，使输入框恢复首次生成时的空状态。

## AI 助手工作区

`AiChat` 内统一提供对话、自动化、记忆和插件四个纵向功能入口，不增加后台菜单。展开侧栏使用 320px（窄桌面 264px），收起栏使用 44px 纯图标；历史弹层复用会话列表。切换功能与会话保留输入草稿、附件、运行中的消息流及待确认操作。聊天气泡支持“记住这条”，工作台中的“记忆”入口可进入记忆管理页。

插件目录、账号连接和工具策略分别调用 `base/v1/ai_plugin`，会话插件选择通过 `SetAiSessionPlugins` 持久化；明确清空表示禁用本会话全部插件。配置能力采用服务端返回值，令牌只在提交时加密，不回填已保存明文。自动化通过 `base/v1/ai_automation` 查询本人计划、服务端预览未来三次、运行、停止和查看结果。结果会话保持冻结，继续讨论由服务端创建普通会话。

聊天正文和输入框沿用同一阅读列。业务结果通过 `flow-blocks` 插槽注册，工具过程按回复折叠。断流时使用 `ListAiMessageEvent` 恢复原回复。没有可用模型时，仍可从顶部入口打开聊天、查看历史和编辑草稿，发送按钮会禁用。选中的模型在输出正文和执行工具前返回 HTTP 408、429 或 5xx 时，普通对话可按模型顺序改用一个已启用的备用模型，回复中会记录实际使用的模型。生成文件经鉴权接口预览和下载，失效文件可在原会话中准备针对该文件的重新导出草稿。

AI 记忆管理页使用 `base/v1/ai_memory`，提供候选确认/拒绝、已生效记忆编辑/删除、我的记忆清空和审计抽屉。审计展示动作、原因、来源会话/消息及变更前后 JSON；项目和租户记忆是否可见、可写由服务端作用域授权决定。

桌面端的租户安装和工具审查按 `can_manage_tools` 判断，定义编辑和删除按插件的 `can_manage` 判断；租户管理员可维护系统插件及本租户他人私有插件的安装。

768px 以下改为“功能 · 当前功能”菜单、历史和新建入口。手机端只保留查看、选用已有账号、运行已有任务及本人确认；管理员也不显示连接、策略或计划配置。窗口切到手机尺寸时关闭配置表单。页面隐藏不替代服务端终端、租户与归属校验。

插件 OAuth 的已批准回调固定为管理端同源根地址 `https://admin.example.com/?ai_plugin_oauth=1`，供应商须回传 `state`、`code`（或 `error`）和 `iss`。System 模块启动时先清除地址栏敏感参数，再以无登录令牌请求调用 `CompleteAiPluginOAuth`；服务端校验一次性状态、发行方与 PKCE。成功只关闭本功能创建的授权弹窗；独立打开显示结果并返回助手，登录过期由正常登录流程处理。父窗口轮询连接的真实状态与版本，不因弹窗关闭推断授权成功，不支持自由 `return_url`。

自动化站内提醒复用 `AI` viewKey，动作只转交字符串 `automation_id/run_id/session_id`。助手入口依据 `run_id` 调用 `GetAiAutomationRun` 校验本人归属，再打开响应中的冻结结果会话；不使用通知查询参数中的会话编号决定访问对象。

组件验收可在独立管理端端口接入模拟 API，覆盖 320/264/44px 栏宽、手机菜单与管理入口隐藏、亮暗主题、草稿切换、账号选择、计划预览及 OAuth 往返。这属于组件和请求编排验证；真实供应商 OAuth、后端租户与终端权限、调度执行需另行集成验证。

## AI 执行事件补读

`ListAiMessageEvent` 是当前用户会话的只读接口，返回本轮运行编号、无损事件游标和权威消息快照。刷新或断流只补读活动与终态，不重发提示词、不代替审批、不重放工具；原有停止与页面卸载语义不变。后端需同步新路由权限；尚未收到消息ID的早期断流，请刷新会话核实。

无新事件时，响应省略的 `events` 按空数组处理；消息仍在生成就继续轮询，只有权威消息快照能决定终态。

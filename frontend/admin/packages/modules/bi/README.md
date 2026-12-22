# @liujitcn/kratos-admin-bi

kratos-admin 管理端 BI 分析模块，提供数据源建模、智能问数、查询记录、数据卡片、仪表盘设计与个人工作台。

`src/demo/` 向 Core 组件文档贡献本模块 13 个组件的说明、源码用法和 API，可独立运行的图表与布局使用本地数据。参数变化后在 workspace 根执行 `pnpm generate:component-docs`。

## 安装与接入

在 Vue 3 + Vite 管理端项目中安装，与 core、System 保持相同版本：

```bash
pnpm add @liujitcn/kratos-admin-core @liujitcn/kratos-admin-system @liujitcn/kratos-admin-bi
```

将模块加入宿主的模块加载清单，在 System 模块之后加载：

```ts
{
  packageName: "@liujitcn/kratos-admin-bi",
  load: async () => (await import("@liujitcn/kratos-admin-bi")).biAdminModule,
  optimizeDependencies: ["sql-formatter"]
}
```

模块依赖 `@liujitcn/kratos-admin-core` 和 `@liujitcn/kratos-admin-system`。宿主需使用 core 的 Vite 配置扫描模块页面，并连接提供 BI API、菜单和权限的 kratos-admin 后端。已有宿主手动接入时，需将 `@liujitcn/kratos-admin-bi > sql-formatter` 加入传给 core Vite 配置的 `optimizeDependencies`，再重启开发服务。

BI 通过 System 的 `AdminAiExtension.flowBlockRenderers` 展示问数预览、指标澄清、空结果和权限提示。选定指标后可编辑草稿再发送，生成数据卡片时加载现有表单。CSV 导出读取当前用户有权查看的查询记录快照，遇到临时失败时可单独重试导出。卡片表单统一补齐 HTTP 省略的查询集合，问数复用仅接受成功的智能问数记录。

旧版问数会话根据同一轮保存的工具结果和查询编号恢复结果预览。工具结果缺失时继续展示正文和建卡入口。

数据源模型可设置报表时区和部门的父子关系。智能问数结果和 AI 助手建卡弹窗共用分组调整组件。切换日期粒度、部门层级或时间范围后，使用服务端返回的新记录保存卡片。详见 [BI 与智能问数设计](../../../../../docs/BI与智能问数设计.md)。

数据卡片标题过长时以省略号显示，鼠标悬停在工作台、卡片库、仪表盘或预览中的卡片标题上，浮层会显示完整名称。

卡片编辑弹窗的「指标公式」和「完整 SQL（只读）」编辑框随标签页可用高度伸缩，内容超高时在代码框内滚动。完整 SQL 按子句换行缩进，格式化仅用于展示，不改变参数占位符或实际执行的 SQL。

## 目录与公开入口

- `src/api/bi/admin/v1`：BI 请求封装，对应 `./api/*`。
- `src/rpc`：由 Proto 生成的协议类型，对应 `./rpc/*`。
- `src/views`：数据源、问数、卡片、仪表盘、工作台和 AI BI 智能问数工作台页面，对应 `./views/*`；AI BI 工作台由隐藏菜单 `BiAssistant` 注册。页内导航从当前会话开始，可切换、新建和搜索会话，也可打开工作台工具箱。 会话标题、消息列表与输入区随中间栏宽度自适应展开。
- `src/components`：模块内部的图表、建模和仪表盘组件。
- `src/locales`：zh-CN、zh-TW、en-US、ja-JP 语言包，对应 `./locales/*`。
- `src/module.ts`：`biAdminModule` 定义，通过主入口或 `./module` 导出。
- `tests`：查询、图表、布局与响应处理测试。

## 验证与打包

在 `frontend/admin` 目录执行：

```bash
pnpm --filter @liujitcn/kratos-admin-bi test
pnpm --filter @liujitcn/kratos-admin-bi type:check
pnpm --filter @liujitcn/kratos-admin-bi pack
```

打包自动执行现有 `build:package` 命令，生成 `dist/package` 中的源码和类型声明；发布时由 pnpm 将 workspace 依赖替换为对应版本。

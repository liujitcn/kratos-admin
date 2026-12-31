# 前端通用规则

## 按改动选择规则
- UI 开发与审查必读 [UI 设计规范](../docs/design-language.md)。管理端标准列表和表单复用 `ProTable`、`FormDialog` 与 `ProForm`。移动端顶部使用 `KratosNavBar`，保存与提交使用 `KratosSubmitButton`，通用空状态使用 `KratosEmpty`。已有页面容器或业务封装时按规范复用。
- [管理端](admin/AGENTS.md) 维护 Vue 后台和 System、RAG、BI 业务模块。标准列表与请求可对照 `admin/packages/modules/system/src/views/base/post/index.vue` 和 `src/api/system/admin/v1/base_post.ts`。
- [uni-app](uni-app/AGENTS.md) 和 [Taro](taro-app/AGENTS.md) 分别维护 Vue 与 React 应用。列表、详情和导航可对照各端 `packages/modules/system/src/views/pagesMember/message`。

## 模块与验证
- 三端各自使用独立的 pnpm workspace。`apps/*` 负责启动和模块装配，公共能力归属本端 `packages/core`，业务归属 `packages/modules`。跨包只用公开导出。修改 `packages/cli` 时同步核对生成项目的入口与包依赖。
- 先对照本端同类实现，沿用请求封装、权限处理、组件和主题。文案放在所属包的语言资源中，保持各语言的键和占位符一致。
- 按真实消费者分配 RPC，Buf 配置统一维护在 `backend/api`。从仓库根目录按需运行 `make -C frontend ts-admin`、`make -C frontend ts-uni-app` 或 `make -C frontend ts-taro-app`。按各端规范验收，跨端改动可用 `make -C frontend check` 统一检查。

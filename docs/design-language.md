# UI 设计规范

管理端、uni-app 和 Taro 共用这套规范。新增、修改或审查 UI 时，先读[前端规则](../frontend/AGENTS.md)和涉及端的规则，再对照文末的「本项目用法」选取同类页面。只在已有业务端落实相应交互。

公共规则以 `kratos-admin` 的 `docs/design-language.md` 为维护入口，各仓库保留同一份正文。「本项目用法」只记录业务入口、已有封装和验收场景。组件参数与导入路径以本端实际使用的公开接口为准。

## 组件选择

| 使用场景 | 统一做法 |
| --- | --- |
| 管理端标准列表 | `table-box` 中使用 `ProTable`。已有业务表格封装时，优先补充其配置。 |
| 管理端新增和编辑 | 使用 `FormDialog` 和 `ProForm` 字段配置。只读详情或复杂内容按同类页面选择 `ProDrawer` 或 `ProDialog`。 |
| 移动端页面顶部 | 使用 `KratosNavBar`。页面容器已经提供导航栏时，向容器传标题和操作，页面内不再渲染第二条。 |
| 移动端保存、提交、确认写入 | 必须使用 `KratosSubmitButton`，包括弹窗和底部操作栏中的提交。禁止用普通按钮或可点击容器直接触发同一提交。 |
| 移动端空状态 | 通用空状态使用 `KratosEmpty`。已有业务空状态组件负责插图、引导或筛选提示时复用它。 |

## 移动端导航与提交

- 顶部导航在页面配置中使用 `navigationStyle: 'custom'`。普通页默认 `variant="page"`，底部标签页用 `variant="tab"`。通过组件的 `action`、`onBack` 或已有容器的插槽处理操作与返回。不要自行拼接状态栏占位、返回箭头和标题。
- 页面跳转使用已登记的 `viewKey` 和本端导航工具。沿用宿主的底部导航，固定操作栏预留安全区和内容滚动空间。键盘弹起时，最后一项输入和提交按钮都要可达。
- `onSubmit` 必须返回完整任务。用 `await` 等待校验与写入，或直接返回 Promise。不要在 `onSubmit` 里用 `void save()` 提前结束任务。组件负责阻止自身连点，业务条件通过 `disabled` 传入。多个按钮写入同一份数据时，共享忙碌状态。
- 键盘确认通过同一个 `KratosSubmitButtonRef` 的 `submit()` 提交，避免绕过按钮的防重逻辑。取消、展开、切换筛选和纯跳转沿用各自的普通控件。失败时保留输入并恢复操作，成功后再关闭表单、刷新数据或跳转。

| 接口 | uni-app x | Taro |
| --- | --- | --- |
| 组件导入 | 从 `@liujitcn/kratos-uni-app-core/components/<组件名>.uvue` 默认导入 | 从 `@liujitcn/kratos-taro-app-core` 命名导入 |
| 提交回调 | `:on-submit="onSubmit"` | `onSubmit={onSubmit}` |
| 按钮样式 | `button-class` | `className` |
| 键盘确认 | `@confirm="submitButton?.submit()"` | `onConfirm={() => void submitButton.current?.submit()}` |

下面的片段展示页面标题和保存操作。`title` 为已翻译的标题，`onSubmit` 返回完整的保存任务。

**uni-app x**

```vue
<KratosNavBar :title="title" />
<KratosSubmitButton :on-submit="onSubmit">{{ t('common.action.save') }}</KratosSubmitButton>
```

**Taro**

```tsx
<>
  <KratosNavBar title={title} />
  <KratosSubmitButton onSubmit={onSubmit}>{t('common.action.save')}</KratosSubmitButton>
</>
```

## 管理端列表与表单

- 通过 `columns` 配置字段和查询项。状态、图片、时间等优先使用 `cellType`，仅在配置无法表达业务内容时使用插槽。分页和刷新复用既有表格请求工具。
- 工具栏用 `headerActions`，行操作用 `actions`。沿用同类页面的图标、文案和顺序。按 `useAuthButtons` 和当前数据范围控制操作权限，未选中记录时禁用批量操作。
- 编辑前加载选项并回填。提交时显示忙碌状态，失败保留表单及校验信息，成功后刷新列表。关闭时重置模型和校验状态，避免把上次编辑的值带入新增表单。
- 删除等不可逆操作先确认，明确对象名称、编号或批量影响范围。单删和批删复用处理逻辑。只读详情不显示保存入口。

## 主题与反馈

| 用途 | 管理端 | 移动端 |
| --- | --- | --- |
| 主操作与危险操作 | `--el-color-primary`、`--el-color-danger` | `--kratos-color-primary`、`--kratos-color-danger` |
| 容器与边框 | `--admin-page-card-bg`、`--admin-page-card-border` | `--kratos-color-surface`、`--kratos-color-border` |
| 正文与辅助信息 | `--admin-page-text-primary`、`--admin-page-text-secondary` | `--kratos-color-text`、`--kratos-color-text-muted` |
| 圆角 | `--admin-page-radius` | `--kratos-page-radius` |

- 字号、间距与控件尺寸沿用对应端的公共样式。项目已有业务主题时使用其语义变量，保持亮暗模式联动。不要在页面写死浅色背景或覆盖全局主题。
- 首次加载使用同类页面的骨架或加载提示。请求成功但无结果时显示空状态。失败时说明原因并提供可用的恢复操作，无权限时明确访问限制。不要把失败或无权限显示为零条记录。
- 标题、按钮、校验和反馈通过 `t()` 或其业务封装获取，保持各语言的键和占位符一致。图标按钮提供可读标签，状态同时用文字或图标表达，避免只靠颜色区分。

## 验收

- 管理端检查搜索、分页、权限、编辑后重新新增、删除确认和刷新。核对窄屏、长文案、亮色、暗黑、灰色和色弱模式。
- 移动端检查顶部仅一条导航、返回路径、键盘和底部遮挡。慢网下连续点击并按键盘确认，同一次提交只能发起一次写入。模拟失败后应能保留输入并重试。
- 从仓库根目录按改动端运行 `make -C frontend check-admin`、`make -C frontend check-uni-app` 或 `make -C frontend check-taro-app`。跨端可运行 `make -C frontend check`。按各端规则验证实际支持的平台，记录未验证项。

## 本项目用法

- **管理端**按[岗位管理](../frontend/admin/packages/modules/system/src/views/base/post/index.vue)配置表格和编辑弹窗。System、RAG、BI 使用公开组件，业务请求和权限分支留在各模块。公共接口与组件归属见[前端组件清单](前端组件清单.md)。
- **移动端**可对照 [uni-app 资料编辑](../frontend/uni-app/packages/modules/system/src/views/pagesMember/profile/profile.uvue)和 [Taro 资料编辑](../frontend/taro-app/packages/modules/system/src/views/pagesMember/profile/profile.tsx)。键盘和按钮共用提交入口见 [uni-app 密码页](../frontend/uni-app/packages/modules/system/src/views/pagesMember/password/components/ChangePasswordPage.uvue)和 [Taro 密码页](../frontend/taro-app/packages/modules/system/src/views/pagesMember/password/password.tsx)。
- **公共主题**由[管理端基础样式](../frontend/admin/packages/core/src/styles/common.scss)及其[暗色覆盖](../frontend/admin/packages/core/src/styles/element-dark.scss)、[uni-app core](../frontend/uni-app/packages/core/src/styles/theme.scss) 和 [Taro UI](../frontend/taro-app/packages/ui/src/styles/theme.scss)维护。调整公共组件时核对两端的公开导出及 System 调用方，特别检查登录、资料保存和密码确认。

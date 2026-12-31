# @liujitcn/kratos-admin-core

账号密码、OAuth 票据兑换和微信登录统一返回 `mfa_remember_days`，表示当前登录策略允许的 MFA 设备免验证天数；为 `0` 时不提供记住设备选项。

kratos-admin 前端底座包。它不包含具体业务模块，提供登录、MFA 校验、菜单、用户信息、应用启动、动态路由、布局、运行状态、公共组件和静态状态页；MFA 绑定面板与恢复码弹窗由登录页和 System 模块共用。宿主可以只安装 core；个人中心、AI 助手和系统管理能力必须由 System 模块提供。

浏览器认证使用 Cookie-only 刷新令牌与内存访问令牌。Core 不持久化任何访问令牌或刷新令牌，刷新请求统一携带 `X-Refresh-Token-Transport: cookie` 并启用凭据 Cookie。

管理端协议更新由底座统一处理。新版确认记录绑定当前服务端会话，核心请求层共用一个确认弹窗，接受后重试被拦截的请求。 有效会话通过公共协议确认接口提交 `site=2` 和当前协议版本。协议配置须保持启用且正文可读。登出在服务端撤销会话成功后完成。宿主只需更新前后端依赖并维护系统配置中的管理端协议正文。

内置组件文档视图 `kratos-admin/demo/docs/index` 聚合已注册模块的 `ADMIN_COMPONENT_DOCS` 扩展；`src/demo.ts` 导出文档契约，`src/views/demo/docs/examples/` 维护 Core 组件清单和本地演示。Core 不依赖业务模块，System 与 BI 自行贡献说明和惰性示例。参数元数据由 workspace 根命令 `pnpm generate:component-docs` 生成，禁止手改 JSON。

## 目录结构

```text
packages/core
├── build/                    # Vite 配置辅助函数和插件组合
├── src
│   ├── api/                  # 按 Proto 领域组织的底座请求
│   │   ├── base/v1/          # 登录、MFA、OAuth、配置和文件请求
│   │   └── system/admin/v1/  # 用户、字典和租户运行请求
│   ├── assets/               # 字体、图标和图片资源
│   ├── components/           # 公共 Vue 组件
│   ├── config/               # 前端运行配置
│   ├── directives/           # 全局指令
│   ├── enums/                # 公共枚举
│   ├── hooks/                # 组合式函数
│   ├── layouts/              # 布局和导航框架
│   ├── modules/              # 业务模块 interface 与视图注册表
│   ├── routers/              # 静态、动态路由
│   ├── rpc/                  # 底座运行和共享协议的 TypeScript 类型
│   ├── stores/               # Pinia 状态
│   ├── styles/               # 全局样式和主题
│   ├── typings/              # 手写全局声明
│   ├── utils/                # 公共工具与请求客户端
│   └── views/                # 登录与静态错误页面
├── types/generated/          # 自动导入和组件声明
├── package.json
├── README.md
├── tsconfig.json
├── tsconfig.package.json
└── vite.config.ts
```

## 根文件

| 路径                    | 作用                                                               |
| ----------------------- | ------------------------------------------------------------------ |
| `package.json`          | 声明 core 依赖、公开子路径、发布文件和构建命令。                   |
| `README.md`             | core 的目录、文件组、公共入口和边界说明。                          |
| `tsconfig.json`         | core 开发态类型检查配置。                                          |
| `tsconfig.package.json` | npm 发布声明文件的生成配置。                                       |
| `vite.config.ts`        | 导出 `defineAdminViteConfig`，供宿主组合模块扫描、插件和构建参数。 |

## 构建文件

| 路径               | 作用                                                       |
| ------------------ | ---------------------------------------------------------- |
| `build/getEnv.ts`  | 读取并规范化宿主的 Vite 环境变量。                         |
| `build/plugins.ts` | 组合 Vue、自动导入、组件解析、SVG、PWA、压缩等 Vite 插件。 |
| `build/proxy.ts`   | 根据环境变量生成开发服务器代理配置。                       |

## 源码文件组

| 路径                                   | 作用                                                                           |
| -------------------------------------- | ------------------------------------------------------------------------------ |
| `src/index.ts`                         | npm 主入口，导出启动函数、模块 interface 和通用语音识别能力。                   |
| `src/auth.ts`                          | 业务模块使用的按钮权限入口。                                                   |
| `src/format.ts`                        | 业务模块使用的格式化入口。                                                     |
| `src/navigation.ts`                    | 业务模块使用的路由与跳转入口。                                                 |
| `src/request.ts`                       | 业务模块使用的请求客户端入口。                                                 |
| `src/security.ts`                      | OAuth、密码加密、密码强度和 WebAuthn 入口。                                    |
| `src/utils/index.ts`                   | 浏览器存储、UUID、路由菜单和通用数据处理工具入口。                              |
| `src/table.ts`                         | ProTable 请求和选择值处理入口。                                                |
| `src/tenant.ts`                        | 租户上下文、租户选项、查询范围转换以及租户列/表单字段生成入口。                 |
| `src/components/ProTable.ts`           | ProTable 对外 Adapter，稳定组件入口为 `components/ProTable`。                  |
| `src/bootstrap.ts`                     | 创建 Vue 应用，注册 core 与宿主选择的业务模块后挂载。                          |
| `src/App.vue`                          | 根组件和路由出口。                                                             |
| `src/vite-env.d.ts`                    | Vite、构建变量和 `import.meta.glob` 类型引用。                                 |
| `src/api/base/v1/*.ts`                    | Proto `base/v1` 服务的登录、MFA、OAuth、配置和文件请求。                         |
| `src/api/system/admin/v1/*.ts`            | Proto `system/admin/v1` 服务的认证、字典和租户运行请求。                         |
| `src/assets/fonts/`                    | 应用字体及字体样式。                                                           |
| `src/assets/iconfont/`                 | 内置图标字体。                                                                 |
| `src/assets/images/`                   | Logo、登录、错误页、头像和 OAuth 图标。                                        |
| `src/components/Card/`                 | 数据概览卡片。                                                                 |
| `src/components/CronExpression/`       | Cron 表达式编辑器。                                                            |
| `src/components/Dialog/`               | 通用弹窗、表单弹窗和密码验证弹窗。                                             |
| `src/components/Dict/`                 | 字典选择与字典值展示。                                                         |
| `src/components/ECharts/`              | ECharts 容器和图表配置。                                                       |
| `src/components/ErrorMessage/`         | 403、404、500 页面复用的错误状态展示组件。                                     |
| `src/components/Grid/`                 | 响应式表单网格及类型。                                                         |
| `src/components/ImportExcel/`          | Excel 导入交互。                                                               |
| `src/components/Loading/`              | 局部和全屏加载状态。                                                           |
| `src/components/PasswordStrength/`     | 密码强度与当前用户生效策略摘要。                                               |
| `src/components/ProForm/`              | 配置驱动表单、动态列表、键值列表和类型。                                       |
| `src/components/ProTable/`             | 配置驱动表格、分页、列设置和类型。                                             |
| `src/components/RichTextPreview/`      | 经过清洗的富文本预览。                                                         |
| `src/components/SearchForm/`           | 搜索表单和搜索字段渲染。                                                       |
| `src/components/SelectFilter/`         | 筛选条件选择器。                                                               |
| `src/components/SelectIcon/`           | 图标选择器。                                                                   |
| `src/components/SvgIcon/`              | SVG 图标渲染。                                                                 |
| `src/components/SwitchDark/`           | 明暗主题切换。                                                                 |
| `src/components/TreeFilter/`           | 树形筛选器。                                                                   |
| `src/components/YamlEditor/`           | YAML 语法高亮编辑器，支持行号、缩进、折叠及自定义状态栏文案。加载、粘贴和失焦时自动去掉文档首尾空行，保留正文缩进和内部空行。默认最大高度为 `min(640px, 60dvh)`，超出部分在编辑器内滚动。                 |
| `src/components/TenantSelect/`         | 默认租户租户选择器，普通租户自动隐藏。                                         |
| `src/components/TenantText/`           | 租户名称展示组件，支持名称选项和租户 ID 兜底。                                  |
| `src/components/Upload/`               | 单/多文件和单/多图片上传组件。                                                 |
| `src/components/WangEditor/`           | 富文本编辑器封装，支持固定工具栏和内容区内部滚动。                             |
| `src/config/index.ts`                  | 默认应用配置。                                                                 |
| `src/config/nprogress.ts`              | 页面切换进度条配置。                                                           |
| `src/directives/index.ts`              | 全局指令安装入口。                                                             |
| `src/directives/modules/*.ts`          | 权限、复制、防抖、拖拽、长按、节流和水印指令。                                 |
| `src/documentTitle.ts`                 | 使用后端站点名称统一更新浏览器标题。                                           |
| `src/enums/httpEnum.ts`                | HTTP 状态和请求相关枚举。                                                      |
| `src/hooks/interface/index.ts`         | hooks 共用类型。                                                               |
| `src/hooks/useAuthButtons.ts`          | 页面按钮权限计算。                                                             |
| `src/hooks/useDownload.ts`             | 文件下载流程。                                                                 |
| `src/hooks/useHandleData.ts`           | 删除、状态变更等确认交互。                                                     |
| `src/hooks/useOnline.ts`               | 网络在线状态监听。                                                             |
| `src/hooks/useSelection.ts`            | 表格选择状态。                                                                 |
| `src/hooks/useSpeechRecognition.ts`    | AI 助手与 BI 问数共用的浏览器语音识别，通过 npm 主入口导出。                     |
| `src/hooks/useTable.ts`                | 表格请求、分页、搜索和加载状态。                                               |
| `src/hooks/useTheme.ts`                | 主题初始化和切换。                                                             |
| `src/hooks/useTime.ts`                 | 问候时间和时间展示。                                                           |
| `src/layouts/Layout*/`                 | 经典、分栏、横向和纵向布局实现。                                               |
| `src/layouts/components/`              | Header、Menu、Tabs、Main、Footer 和主题抽屉。                                  |
| `src/layouts/index.vue`                | 布局选择入口。                                                                 |
| `src/layouts/indexAsync.vue`           | 异步布局入口。                                                                 |
| `src/modules/index.ts`                 | `AdminModule` interface、静态视图键、模块注册、视图解析和通用扩展读取。        |
| `src/modules/kratosAdmin.ts`           | 注册 core 自带登录页和全部静态状态页的默认实现。                               |
| `src/routers/index.ts`                 | Vue Router 创建与路由守卫入口。                                                |
| `src/routers/modules/dynamicRouter.ts` | 把动态菜单解析为已注册模块页面，未注册组件统一显示 Pending。                   |
| `src/routers/modules/staticRouter.ts`  | 声明登录入口、布局和错误页；全部静态页面从模块视图注册表解析。                 |
| `src/rpc/**/*.ts`                      | core 独立运行和共享协议所需的生成类型，禁止手改。                              |
| `src/stores/index.ts`                  | Pinia 创建和持久化插件入口。                                                   |
| `src/stores/helper/persist.ts`         | 状态持久化辅助配置。                                                           |
| `src/stores/interface/index.ts`        | Store 共用类型。                                                               |
| `src/stores/modules/*.ts`              | 认证、配置、字典、全局设置、缓存页签、页签和用户状态。                         |
| `src/stores/runtime.ts`                | 业务模块可使用的运行期 Store 公开入口。                                        |
| `src/styles/*.scss`                    | Element Plus 覆盖、暗色主题、重置、公共样式和变量。                            |
| `src/styles/theme/*.ts`                | 侧栏、头部和菜单的运行时主题变量。                                             |
| `src/typings/*.d.ts`                   | 全局、Window、工具和第三方库的手写声明。                                       |
| `src/utils/*.ts`                       | 颜色、字典、校验、错误、事件、OAuth、密码、MFA/WebAuthn、表格、请求、路由、SVG、租户等工具。 |
| `src/utils/is/index.ts`                | 常用类型与值判断。                                                             |
| `src/views/login/`                     | 登录页和登录表单。                                                             |
| `src/views/error/`                     | 403、404、500 和动态菜单 Pending 的默认路由页面。                              |
| `types/generated/auto-imports.d.ts`    | 自动导入 API 的工具生成声明。                                                  |
| `types/generated/components.d.ts`      | 自动导入 Vue 组件的工具生成声明。                                              |

富文本、Markdown、代码和 YAML 编辑器统一限制普通编辑状态的最大高度为 `min(640px, 60dvh)`，长内容在内部滚动。代码编辑器支持更小的自定义高度，富文本与 Markdown 支持全屏编辑。

## 模块边界

core 内部源码使用 `@/*`，不得引用任何 System 包或 System 源码。业务模块只通过 `@liujitcn/kratos-admin-core` 及 `package.json#exports` 声明的子路径引用底座；不得相对引用 `packages/core/src`。RPC 按能力归属放入 core 或对应业务模块，生成文件和 `types/generated` 禁止手工修改。

core 的 API 目录只保留底座运行时实际调用的请求封装。RPC 生成文件以服务为生成粒度；服务端契约尚未拆分完成时，core 所需的登录、菜单或用户服务文件可能暂含个人中心相关方法，这属于当前生成结果，不代表个人中心页面归属 core，也不在前端手工裁剪。

租户模式读取公共配置 `enableMultiTenant`，配置值为 `false` 或 `0` 时按单租户项目运行，登录请求使用默认租户编码，`ProTable` 与 `ProForm` 统一隐藏租户范围字段，同时保留请求和数据库中的租户字段。语言切换入口由 `base/language` 返回的可用语言数量控制，仅返回一种语言时不显示；其他登录方式由 `base/oauth/provider` 返回的 `providers` 数组控制，空数组不显示登录入口。

core 通过 `ADMIN_STATIC_VIEWS` 注册全部默认静态页面，后注册业务模块通过 `AdminModule.staticViews` 显式替换默认实现。固定视图键为 `login/index`、`error/403`、`error/404`、`error/500` 和 `error/pending`。普通业务页面只按 `<module>/<view>` 路径解析，不提供无前缀别名。个人中心与 AI 助手不在 core 中注册，使用这些能力的宿主必须安装并注册 System 模块。

## 公共 Interface

| 能力             | 入口                                                        |
| ---------------- | ----------------------------------------------------------- |
| 应用与模块注册   | `@liujitcn/kratos-admin-core`                               |
| 浏览器标题       | `@liujitcn/kratos-admin-core`                               |
| 请求客户端       | `@liujitcn/kratos-admin-core/request`                       |
| 路由与跳转       | `@liujitcn/kratos-admin-core/navigation`                    |
| 权限             | `@liujitcn/kratos-admin-core/auth`                          |
| 格式化           | `@liujitcn/kratos-admin-core/format`                        |
| 密码与 OAuth     | `@liujitcn/kratos-admin-core/security`                      |
| 公共工具         | `@liujitcn/kratos-admin-core/utils`                         |
| 表格工具         | `@liujitcn/kratos-admin-core/table`                         |
| 租户选项         | `@liujitcn/kratos-admin-core/tenant`                        |
| 运行时 Store     | `@liujitcn/kratos-admin-core/stores/runtime`                |
| ProTable Adapter | `@liujitcn/kratos-admin-core/components/ProTable`           |
| ProTable 类型    | `@liujitcn/kratos-admin-core/components/ProTable/interface` |
| SearchForm       | `@liujitcn/kratos-admin-core/components/SearchForm/index.vue` |
| YamlEditor       | `@liujitcn/kratos-admin-core/components/YamlEditor/index.vue` |

其他 Vue 组件以 `package.json#exports` 中的明确白名单为准。禁止使用 `components/ProTable/index.vue`、`utils/*`、`hooks/*`、`stores/modules/*` 等未公开实现路径；公共工具统一从 `@liujitcn/kratos-admin-core/utils` 导入。发布构建会把内部 `@/` 别名转换成包内相对路径，内部实现不占用公共子路径。

`setAdminDocumentTitle` 使用公共配置接口返回的 `sysName` 作为应用名称，配置接口失败或未返回名称时回退宿主的 `VITE_GLOB_APP_TITLE`。

## 命令

```bash
pnpm --filter @liujitcn/kratos-admin-core test
pnpm --filter @liujitcn/kratos-admin-core type:check
pnpm --filter @liujitcn/kratos-admin-core build:package
pnpm --filter @liujitcn/kratos-admin-core pack
```

日期时间列使用 `cellType: "datetime"`，按浏览器本地时区显示 `YYYY-MM-DD HH:mm:ss`，空值显示 `-`。时间列的对齐方式由页面通过 `align` 显式配置，例如 `align: "center"`。

管理端切换语言后，ProTable 同步响应式列配置中的表头、搜索项、行操作和列设置文案，保留当前筛选、分页、勾选及用户调整的列显隐、排序设置；异步枚举在公共字典刷新后重新加载，过期请求不会覆盖最新结果。页面文案应在模板或 `computed` 中调用 `t()`，避免将翻译结果保存为固定字符串。

Dict 和 DictLabel 直接响应字典 Store 的文案变化。字典刷新成功后整体替换缓存，刷新期间保留已加载选项和表单值，无需重新挂载页面。

纯表格 demo 的“所在城市”通过 `search.enum` 提供浙江、广东、四川的省市级联选项，选择城市后可筛选对应项目，清空或重置后恢复全部项目。

ProTable 的 `cellType: "actions"` 操作列按当前行的 `hidden` 过滤按钮，优先展示使用 `common.action.edit`、`common.action.delete` 文案的编辑、删除操作。可见操作不超过三项时全部展示；四项及以上时，行内固定展示两个操作和“更多”，其余进入菜单。编辑、删除不足两个时按配置顺序补足，不补充未配置或无权限的操作。例如四项操作展示为行内两项、菜单两项。菜单保留图标、禁用状态和点击参数；自定义 render 或插槽不参与折叠。

操作列默认固定在右侧。配置式操作列（`cellType: "actions"`）根据当前页实际展示按钮和表头的最大宽度自适应，计入翻译文案、图标和间距，随语言、字体和行权限变化重新测量，最小宽度为 `80px`；折叠菜单内的按钮不参与测量。自定义 render 或插槽操作列仍默认 `160px`。页面可通过 `width` 或 `minWidth` 覆盖自动宽度，通过 `fixed: "left"` 调整固定位置，或通过 `fixed: false` 取消固定。

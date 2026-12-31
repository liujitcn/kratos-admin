# frontend/taro-app

登录保留主动协议确认与正文查看，确认摘要通过公共请求层随本次登录和 MFA 请求发送，成功后清除；确认框不自动恢复为勾选。

账号密码登录和 OAuth 票据兑换沿用 MFA 策略，`mfa_remember_days` 为 `0` 时不提供记住设备选项。微信小程序登录入口免 MFA，同一账号的管理端登录策略保持不变。

微信小程序引导页在后台恢复已绑定的会话，首页照常进入。已有会话优先复用或续期。仅在当前设备已主动确认同版本协议并成功完成微信登录后尝试静默恢复，主动退出会清除恢复记录。未绑定或恢复失败时可以继续浏览，使用受保护功能时可主动登录。

账号密码登录与管理端共用 `POST /api/v1/base/session`，三方跳转授权共用 `/api/v1/base/oauth/authorization`。账号和本人 AI 对话可跨端使用，接口权限由服务端按会话用途及授权校验。并发登录遵循现有登录策略，禁止并发时后登录会撤销已有会话。应用端新普通空配置对话自动匹配已授权只读工具，已有显式配置继续沿用。

共享对话中的写操作在移动端只读展示冻结参数和截止时间，确认或拒绝由管理端完成；待确认时暂停继续发送。

`frontend/taro-app` 是独立的 pnpm workspace，以 React 18 和 Taro 4 实现与 `frontend/uni-app` 相同的应用功能和视觉。当前支持 H5 与微信小程序，包含首页、登录（含 TOTP/WebAuthn MFA）、协议、WebView、个人中心、设置、个人资料、AI 助手和站内信收件箱，不包含商城、订单、支付或推荐业务。

## Workspace

```text
frontend/taro-app
├── apps/taro-app                 # 私有 Taro 宿主，不发布
├── packages/core                 # 运行时、基础页面和构建 runner
├── packages/ui                   # NutUI 主题与按需图标适配
├── packages/modules/system       # 个人中心、设置、资料和 AI
├── packages/cli                  # 独立 workspace 脚手架
├── scripts                       # package exports 边界检查
├── package.json                  # 公共命令和开发依赖
├── pnpm-workspace.yaml           # workspace 包范围
└── turbo.json                    # 跨包任务依赖
```

依赖方向固定为：

```text
apps/taro-app -> packages/modules/* -> packages/ui -> packages/core
```

core 不依赖 UI 或业务模块；system 只通过 core 和 UI 的公开 exports 复用能力；宿主只负责组合模块和平台配置。

详细说明：

- [私有宿主](apps/taro-app/README.md)
- [应用底座](packages/core/README.md)
- [UI 基础包](packages/ui/README.md)
- [system 模块](packages/modules/system/README.md)
- [项目脚手架](packages/cli/README.md)

普通矩形控件统一使用 `--kratos-page-radius`（默认设计稿 `12px`），与 uni-app 的 `12rpx` 对齐；使用规则见 [UI 基础包](packages/ui/README.md#统一圆角)。

## 页面装配

`apps/taro-app/src/module-manifest.ts` 是唯一模块清单，声明顺序决定页面、稳定 `viewKey` 和图标的覆盖优先级。模块通过 `defineKratosTaroModule()` 声明运行时能力，通过 `defineKratosTaroBuildModule()` 暴露构建期页面描述。

宿主只提交固定的 `pages/bootstrap` 页面。core runner 在开发或构建开始前完成以下操作：

- 扫描各模块 `src/views/**/*.tsx`，忽略任意层级的 `components`。
- 生成页面 wrapper 和页面 config，统一挂载自绘 `KratosTabBar`，并为 H5 默认导航页补齐与 uni-app 一致的顶部栏。
- 按 `pages*` 根目录拆分主包和分包。
- 合并各模块 `src/static` 到宿主，宿主已有文件优先，模块同名文件后注册优先。
- 构建退出后恢复原始 `app.config.ts` 并删除临时文件。

页面 wrapper 统一挂载自绘 `KratosTabBar`，宿主不声明原生 `tabBar`。H5 和微信端 tab 切换都优先使用 `redirectTo` 替换当前页面，微信端仅在替换失败时回退到页面栈复用。tab 切换不使用 `switchTab` 或 `reLaunch`，避免原生 tab 配置冲突和页面入栈/出栈动画造成闪烁。普通页面优先使用 `navigateTo`，下级页面会沿父级关系归属并高亮对应 tab。

上述策略由可发布的 core 包统一提供，业务模块可以覆盖 `HOME` 的物理页面或扩展至 2–5 个 tab。runner 在编译配置中移除宿主已有的原生 `tabBar`，结束后恢复宿主原文件；引用项目升级 core 后无需单独修改导航实现。

自定义顶部导航统一使用 core 的 `KratosNavBar`：普通页、tabBar 页和有无操作按钮共用相同标题栏高度，组件负责安全区、返回行为、按钮尺寸与微信胶囊避让。新页面只传标题和操作，外层不要重复添加顶部安全区或导航栏高度；具体用法见 [通用顶部导航](packages/core/README.md#通用顶部导航)。

登录页传入空标题复用公共导航栏，通过 React `children` 操作插槽保留原生语言选择，返回按钮与其他页面使用相同布局。

System 的 `KratosMyPage` 负责个人信息、AI 助手和顶部设置入口；默认“我的”页面保留空的 children 扩展区，当前宿主不预置其他业务卡片。页面覆盖规则见 [system 个人中心扩展](packages/modules/system/README.md#个人中心扩展)。

异常退出后，下次命令会根据 `.kratos-taro-app-pages-state.json` 自动恢复。H5 和微信小程序开发进程可以同时持有同一份页面装配事务；所有进程退出后，runner 才恢复宿主文件。开发产物分别写入 `dist/dev/h5` 和 `dist/dev/mp-weixin`，生产默认写入 `dist/build/h5` 和 `dist/build/mp-weixin`；显式设置 `KRATOS_TARO_OUTPUT_ROOT` 时优先使用该目录。

## 开发与构建

```bash
cd frontend/taro-app
pnpm install
pnpm dev:h5
pnpm dev:mp-weixin
pnpm build:h5
pnpm build:mp-weixin
```

上一级 Frontend Makefile 提供对应的聚合入口：

```bash
make -C .. run-taro-app      # 微信小程序开发
make -C .. check-taro-app
make -C .. build-taro-app    # H5 构建
make -C .. package-taro-app
```

- H5 开发地址默认是 `http://localhost:5002`，`/api` 和 `/events` 代理到 `http://127.0.0.1:7001`。
- H5 通过局域网 IP 访问时，先在仓库根目录运行 `bash scripts/generate-dev-cert.sh 192.168.1.100` 生成共享证书，再在 `.env.development-h5.local` 中设置 `VITE_APP_HTTPS=true`；若后端使用 `APP_ENV=https`，同时将 `VITE_APP_API_URL` 改为 `https://127.0.0.1:7001`。证书默认读取仓库根 `certs/dev-key.pem` 和 `certs/dev-cert.pem`。
- H5 生产产物写入 `backend/web/taro-app`，访问地址是 `/taro-app/`。
- 微信小程序开发产物写入 `apps/taro-app/dist/dev/mp-weixin`，生产产物写入 `apps/taro-app/dist/build/mp-weixin`。微信开发者工具导入宿主时默认使用开发目录；发布时导入生产目录。
- 环境文件位于 workspace 根目录，变量名与 uni-app 保持一致：`VITE_APP_PORT`、`VITE_APP_BASE_PATH`、`VITE_APP_BASE_API`、`VITE_APP_API_URL`、`VITE_APP_STATIC_API`、`VITE_APP_STATIC_URL`。H5 会在基础模式文件上叠加 `.env.development-h5` 或 `.env.production-h5`。
- `KRATOS_TARO_OUTPUT_ROOT` 仅用于覆盖构建输出目录，不属于 API 环境变量。

设计稿宽度为 750。迁移自 uni-app 的 `rpx` 直接写作 Taro 设计稿 `px`；必须保持物理像素的原 `px` 使用 Taro 不转换写法。

模块内需要固定路径的打包资源统一放在 `src/static`。页面直接展示的图片通过所属包的 `static/*` export 静态导入，例如 `@liujitcn/kratos-taro-app-core/static/images/avatar.png`，确保 Webpack 在 H5 与微信页面 chunk 中生成正确引用；`resolveBundledAsset('static/...')` 只用于动态菜单图标等无法静态导入的运行时路径。

### 微信主包与分包

宿主与新建 CLI 项目都使用 [core 微信构建插件](packages/core/README.md#微信小程序构建)。`pagesMember` 等分包的专属组件和依赖应从分包页面导入，不要从启动入口引入；Taro 根据引用拆包，登录和设置共用的 MFA 组件仍在主包。微信构建开启组件按需加载和开发者工具压缩，默认头像、标志各保留一份 160px 图，H5 仍用原图。上传前在微信开发者工具的「代码依赖分析」复核，磁盘字节数不等于上传大小。

微信构建排除 AI 助手页面、接口、入口、文案、样式和开关，`pnpm build:mp-weixin` 会检查最终产物。H5 保留助手功能并使用服务端 AI 开关。H5 和微信并行构建时由各自的 `TARO_ENV` 选择页面清单。

## 国际化

Taro 支持的语言由 core 和 System JSON 语言包自动发现，模块注册时校验 key 与占位符集合；登录、首页、状态页、WebView、个人中心、设置、资料和 AI 页面都通过 `t(key)` 使用固定文案。语言偏好保存为 `kratos-app:locale`，切换后不改变稳定路由和业务字段。

所有 `Taro.request`、文件上传和 SSE 请求统一发送 `Accept-Language`。动态菜单沿用后端解析后的标题，缺少当前语言译文时回退主语言；新增语言需要同步后端国际化目录、三个 workspace 的六个前端语言包目录，再执行仓库根目录的 `make i18n`。具体流程见 [国际化设计与语言扩展](../../docs/国际化设计与语言扩展.md)。

## 表单提交

从 `@liujitcn/kratos-taro-app-core` 导入 [KratosSubmitButton](packages/core/README.md#通用提交按钮)。按钮在任务完成前阻止重复提交，保留原文案，输入框的确认操作可共用同一入口。

## 密码找回

H5 使用用户名和密码登录。找回密码时可以通过用户名、手机号或邮箱定位账号。一次性链接直接发到账号已保存的邮箱，可用于首次设密或重置密码。邮件会打开本端的 `#/pages/login/recovery`，PC 和手机可直接访问。部署时在服务端配置本端的 HTTPS 入口，详见[账号登录与找回设计](../../docs/移动端账号与密码找回设计.md)。

找回密码与微信首次设密共用[密码输入框](packages/core/README.md#密码输入框)。每个输入框都能单独显示或隐藏密码。找回链接校验成功后，页面显示该账号的密码策略，依次优先采用用户、租户、全局策略。

## RPC 生成

Taro RPC 模板统一位于 `backend/api`：

- `buf.taro-app.typescript.gen.yaml` 生成 core RPC。
- `buf.taro-app.core.typescript.gen.yaml` 生成 system RPC。

```bash
pnpm generate:rpc
# 等价于
make -C .. ts-taro-app
```

RPC 是生成产物，不得手工修改。

## CLI

```bash
pnpm dlx @liujitcn/kratos-taro-app-cli create my-app
pnpm dlx @liujitcn/kratos-taro-app-cli create business-app --module business,report
pnpm dlx @liujitcn/kratos-taro-app-cli create my-app --with @acme/customer-module
```

生成项目沿用相同的 React/Taro 技术栈、模块清单、runner 事务协议和 H5/微信构建方式。本地模块独立维护 `pages`、运行时入口与构建期入口。

## 包与验证

4 个公开包版本必须一致：

- `@liujitcn/kratos-taro-app-core`
- `@liujitcn/kratos-taro-app-ui`
- `@liujitcn/kratos-taro-app-system`
- `@liujitcn/kratos-taro-app-cli`

```bash
pnpm lint
pnpm tsc
pnpm test
pnpm check:exports
pnpm build:packages
pnpm build:h5
pnpm build:mp-weixin
```

`check:exports` 验证公开目标、版本一致性和跨包导入边界；`test` 覆盖模块覆盖优先级、导航、runner 事务、CLI 脚手架和 AI SSE；`build:packages` 在 `dist/npm` 生成 4 个 tarball。


### CLI 生成边界

CLI 直接生成完整宿主、本地业务模块、四种语言源文件与注册入口、类型检查、lint 和打包配置。
支持本地 `system` 与其他模块一起创建；管理端本地 System 继承内置能力，运行时只注册一次，
构建仍扫描内置源码。应用端本地模块使用独立导入别名，保留内置 System。

通过 `--kratos-project` 生成当前仓库约定的前端：H5 输出到 `backend/data/<terminal>`，
管理端 CLI 同时在 workspace 父目录创建共享 `Makefile` 与 `scripts`。Go 调用方仅传参执行 CLI。
新增语言或修改语言文件后运行 `pnpm i18n:sync`；`pnpm i18n:check` 校验注册文件是否同步。

H5 宿主通过 `esnextModules` 将已装配 npm 源码包加入 Taro 样式处理，确保 px 按 750 设计稿转换为 rem；仅设置脚本的 `compile.include` 无法覆盖样式转换。第三方组件仍遵循 Taro 默认处理规则。


构建日志使用 Turbo 普通文本界面，按任务分组输出并关闭颜色，适用于终端和 IDE 控制台。仓库统一构建入口会显示各平台的开始与完成阶段。

应用配置加载成功后，core 会将 `i18n_customs` 按 `locale + key` 覆盖已注册的本地文案，并刷新页面翻译。仅覆盖已有 key 的非空文案；未配置或已删除的覆盖项恢复本地默认值，未知语言和未知 key 忽略。切换语言时沿用配置重载流程。

AI 快捷提问选中后可补充问题，确认发送前和历史消息中的提示词均默认收起。

AI 助手已统一定时任务、文件、插件只读工作区和明暗主题，详情见 [System AI 助手](packages/modules/system/README.md#ai-助手只读工作区)。

### AI 执行进度恢复

AI 对话刷新或断流后可按服务端消息ID只读补读当前运行的活动与终态；事件按运行编号、无损游标去重，不重新发送提示词或执行工具。后端需注册 `ai_message_event` 模型并授予当前入口 `ListAiMessageEvent` 权限。早期断流尚无消息ID时请刷新会话核实；取消/超时不保证撤回已发出的外部操作，业务结果未知时不要盲目重试。

## 微信小程序会话与协议

底座会在进入前台时复用或续期会话。自然过期且服务端允许恢复时，使用新微信凭据和原刷新凭据恢复。移动端协议更新后，受保护操作会展示新版服务条款和隐私协议，经用户确认后继续。 有效会话通过公共协议确认接口提交 `site=3` 和当前协议版本。后端拦截旧版会话的受保护操作，底座重新加载正文并在确认后重试一次。

宿主先升级后端，再升级本端底座和重新构建小程序。原有移动端协议仍在管理端维护，无须为这项功能添加开关或项目 SQL。升级前缺少服务端恢复记录的会话，过期后需主动登录一次。部署顺序和复用边界见[登录与密码加密流程](../../docs/登录与密码加密流程.md)。

## 移动端按钮权限

宿主和脚手架在未指定 `route` 时进入首个可见标签页。微信静默恢复期间，启动页按当前会话完成的菜单选择入口。本端未注册或未启用的页面及其后代会一起隐藏。游客打开受保护的 `app/` 链接时，如有登录入口，登录后按新菜单校验目标并保留参数。无权访问目标时回到首个可见标签页。

`GET /api/v1/app/base/menu` 按当前身份返回启用的页面，每个页面的 `buttons` 包含可用按钮的权限标识。游客可见 `PUBLIC` 和 `GUEST_ONLY`，登录后按角色过滤并排除 `GUEST_ONLY`。父页面不可见时，子菜单和按钮同时隐藏。按钮只决定操作入口，受保护的 API 仍需服务端授权。

在组件中通过 `useAppNavigation((state) => state.buttons.has(code))` 订阅当前操作权限。

内置消息、资料、密码、设置与 AI 助手按按钮标识控制操作。未下发权限时保留可读内容，关闭相应写入口。升级前请核对[移动端页面与按钮](../../backend/migration/assets/v0.0.1/README.md#移动端页面与按钮)中的角色授权与存量库步骤。

# @liujitcn/kratos-taro-app-core

账号密码登录和 OAuth 票据兑换沿用 MFA 策略，`mfa_remember_days` 为 `0` 时不提供记住设备选项。微信小程序登录和绑定入口免 MFA，签发的令牌仅用于应用端及指定公共接口。

`Login` 与 `CreateOauthAuthorization` 使用管理端共用入口，登录认证和权限跨端共享；并发登录由服务端现有登录策略控制。

`@liujitcn/kratos-taro-app-core` 是 Taro 应用底座，负责模块协议、启动流程、认证请求、共享状态、动态导航、基础页面、公共静态资源和构建期页面装配。core 不依赖 UI 或业务模块。

## 主要能力

- 账号密码、行为验证码、微信登录、OAuth、MFA（TOTP/WebAuthn/恢复码）、Token 刷新和退出。
- 统一 HTTP、上传、下载、文件预览、RSA/AES 密码加密和 WebAuthn 工具。
- Zustand 用户、配置和导航状态，H5 浏览器页签标题使用宿主 HTML 声明的应用名称。
- 登录阶段支持 TOTP、WebAuthn 和一次性恢复码校验。
- 公开 Base MFA 请求及通用密码弹窗、绑定面板和恢复码弹窗，供登录页与业务模块复用同一套绑定界面。
- 接口驱动的逻辑路由、访问模式、自绘 tabBar 和稳定 `viewKey`。
- tab 切换统一使用普通页面路由：H5 和微信端优先替换当前路由，微信端替换失败时再复用页面栈，避免页面入栈/出栈动画。
- runner 在编译配置中移除宿主的原生 `tabBar`，退出后恢复宿主原文件；导航按模块注册的 `viewKey` 解析物理页面，支持业务模块覆盖首页和扩展 tab。
- 页面静态资源 export、动态资源公共路径解析，以及 H5 默认导航栏兼容框架。
- 首页、登录、协议、WebView、启动/错误状态页面。
- H5 与微信小程序共用的模块页面装配 runner。

主题 store 公开 `useThemeStore().colors` 和 `registerThemeColors`。页面脚本使用语义颜色（例如 `colors.primary`、`colors.textMuted`），业务模块可以在初始化时传入 `light`、`dark` 的局部字段覆盖 Core 默认值；未传入的字段保持默认值，覆盖会立即作用于当前主题。

```ts
import { registerThemeColors } from '@liujitcn/kratos-taro-app-core/stores'

registerThemeColors({
  light: { primary: '#039e8c' },
  dark: { primary: '#28f0d4' },
})
```

## 公开入口

登录页返回会清理本次回跳。直接打开登录页会清理旧 `lastRoute`，登录成功默认进入首页，首页或回跳目标不可见时转到首个授权标签页。主动登录、路由守卫和会话过期重登通过 `redirect=1` 标记保留本次业务目标及查询参数，成功跳转后才清理目标。登录页每次显示都会检查有效登录态，已登录则替换回首页，避免浏览器回退重新停留在登录页。H5 与微信小程序统一使用 `reLaunch` 替换登录入口并重置应用页面栈。

微信小程序引导页并行尝试恢复已绑定的会话。游客首页照常打开，恢复成功后更新资料及菜单。静默请求携带 `existing_account_only=true`，即使后台允许自动注册也只会恢复已绑定的账号。部署时先更新全部后端实例，再发布包含静默恢复的小程序。

- `@liujitcn/kratos-taro-app-core`：启动、模块、导航、状态和常用工具，包含动态路径使用的 `resolveBundledAsset()`。
- `@liujitcn/kratos-taro-app-core/static/*`：页面图片等可由 Webpack 静态分析的打包资源。
- `@liujitcn/kratos-taro-app-core/build`：构建期模块描述和双语构建错误文案格式化器。
- `@liujitcn/kratos-taro-app-core/runner`：Taro 构建装配入口。
- `api/*`、`components/*`、`rpc/*`、`styles/*`、`utils/*`、`views/*`：白名单子路径。

业务模块只能通过这些 exports 使用底座，不得相对引用 core 源码。RPC 由 `make -C frontend ts-taro-app` 生成，不能手工编辑。

## 密码输入框

从 `@liujitcn/kratos-taro-app-core/components/KratosPasswordField` 默认导入组件。用 `kind` 指定当前密码（`current`）、新密码（`new`）或确认密码（`confirm`），用 `value` 和 `onChange` 绑定输入。每个输入框默认隐藏密码，显隐状态互相独立。

新密码框通过 `policy` 接收 `CurrentPasswordPolicy`，展示强度、最小长度、字符类别数、历史密码限制和有效期。找回页使用 `InspectPasswordRecovery` 返回的策略，微信设密和修改密码页通过 `GetCurrentPasswordPolicy` 获取策略。强度条仅供参考，提交时由服务端校验。

## 通用提交按钮

`KratosSubmitButton`、`KratosSubmitButtonProps` 和 `KratosSubmitButtonRef` 从包根公开导出。默认样式为 `k-save`，用 `className` 可替换。按钮在提交期间轻微变淡，保留文案，不显示加载动画。任务成功或失败后自动恢复，外部 `disabled` 仍然有效。

```tsx
import { Input } from '@tarojs/components'
import { useRef } from 'react'
import { KratosSubmitButton, type KratosSubmitButtonRef, useI18n } from '@liujitcn/kratos-taro-app-core'

function SaveForm({ save }: { save: () => Promise<void> }) {
  const { t } = useI18n()
  const saveButton = useRef<KratosSubmitButtonRef>(null)
  return (
    <>
      <Input onConfirm={() => void saveButton.current?.submit()} />
      <KratosSubmitButton ref={saveButton} onSubmit={save}>{t('common.action.save')}</KratosSubmitButton>
    </>
  )
}
```

`save` 应返回完整的提交 Promise，自行处理校验和错误提示。仅使用点击时可以省略 `ref`。支持通过 `@liujitcn/kratos-taro-app-core/components/KratosSubmitButton` 默认导入。

## 通用顶部导航

所有自定义顶部导航统一使用公开组件 `KratosNavBar`，页面只提供标题和业务操作，不再定义导航高度、安全区、标题居中、按钮尺寸或微信胶囊避让。普通页与 tabBar 页的标题栏使用相同高度，按钮显隐不会改变标题位置。页面外层只维护水平与底部留白，顶部留白由组件处理；tabBar 页的导航栏还统一预留内容间距。

导航内容区固定为 `44px`，上方仅保留设备安全区；微信小程序读取实际状态栏高度。标题和按钮在内容区垂直居中，按钮为 `28px`，导航内字号与图标均使用逻辑像素，避免随屏宽缩放后超出导航栏。此尺寸规范与 uni-app 共用。

登录页以空标题复用同一导航栏，`onBack` 保留登录回跳清理逻辑。React `children` 作为自定义操作区，传入时替代 `action` 默认按钮，供原生语言 picker 等控件使用；插槽内容负责自身的右侧对齐和微信胶囊避让。

```tsx
import { KratosNavBar } from '@liujitcn/kratos-taro-app-core'

// 普通页默认带返回，无法返回时回到首页。
<KratosNavBar title='个人信息' />
// tabBar 页默认不带返回，也可以不传操作按钮。
<KratosNavBar title='首页' variant='tab' />
<KratosNavBar
  title='我的'
  variant='tab'
  action={{ icon: 'settings', label: '设置', onClick: openSettings }}
/>
```

`back` 可显式控制返回按钮，`onBack` 可覆盖默认返回操作。`action` 包含 `label`、可选 `icon`、可选 `display` 和 `onClick`；`display` 支持 `icon`（纯图标）、`text`（纯文字）和 `both`（图标加文字），默认有图标时显示图标，否则显示文字。图标支持内置 `settings`、`read-all`、`history`，以及自定义图片地址。不传 `action` 时不渲染操作按钮。三种按钮形式共用相同高度；纯图标保持方形，文字与组合按钮按内容增宽，空间不足时省略文字。组件及 `KratosNavBarProps`、`KratosNavBarAction` 类型均从包根公开导出；业务模块应传入翻译后的标题和按钮名称。

```ts
import type { KratosNavBarAction } from '@liujitcn/kratos-taro-app-core'

// 纯图标
const iconAction: KratosNavBarAction = { icon: 'settings', label: '设置', display: 'icon', onClick: openSettings }
// 纯文字
const textAction: KratosNavBarAction = { label: '全部已读', display: 'text', onClick: markAllRead }
// 图标加文字
const combinedAction: KratosNavBarAction = { icon: 'history', label: '历史', display: 'both', onClick: openHistory }
```

## Runner 协议

模块必须同时提供运行时定义和 `./build` 导出。构建入口返回模块名称、包根目录与页面清单；runner 根据宿主的静态 `module-manifest.ts` 解析模块顺序，扫描页面并创建事务。

runner 支持命名导入和默认导入的模块，后注册模块可以覆盖相同物理路由。页面私有 `components` 不会成为路由，模块 static 会先合并到宿主再由 Taro 编译。H5 下，runner 根据页面 `navigationStyle` 和 `navigationBar*` 配置生成默认顶部导航栏；微信小程序继续使用原生导航栏。构建失败、正常退出和收到终止信号时都会执行恢复；传入 `--prepare-only` 时只装配页面供类型检查使用，配合 `--cleanup-only` 在检查结束后恢复，不启动 Taro 编译。

## 微信小程序构建

升级时同时更新 core 和 system，并确认锁文件与实际安装版本一致。微信端不提供 `aiEnabled` 和助手专用主题色。项目自定义入口及依赖需放在 `process.env.TARO_ENV !== 'weapp'` 的静态分支内。

模块可在构建期页面配置中声明 `excludeFromWeixin: true`。runner 会在生成配置中保留两端的页面清单，微信编译器只读取裁剪后的清单，H5 并行构建仍可加载完整清单。

新脚手架已接入。已有项目升级 core 后，确认 workspace 已提供 Webpack 5（`^5.91.0`），继续使用 `@liujitcn/kratos-taro-app-core/runner` 和原有 `src/static` 别名与复制规则。在宿主 `config/index.ts` 从 `@liujitcn/kratos-taro-app-core/build` 导入 `KratosWeixinPackagePlugin`，将以下配置合入原 `mini`，保留其他 Webpack 配置：

```ts
mini: {
  optimizeMainPackage: { enable: true },
  webpackChain(chain) {
    if (process.env.TARO_ENV === 'weapp') chain.plugin('kratos-weixin').use(KratosWeixinPackagePlugin)
  },
},
```

在 `project.config.json` 的 `setting` 中将 `minified`、`minifyWXML`、`minifyWXSS` 设为 `true`。Taro 负责按引用拆分分包；插件默认设置 `lazyCodeLoading: 'requiredComponents'`，不覆盖已有值。

runner 通过内部变量 `KRATOS_TARO_CORE_STATIC` 传递未被宿主或模块覆盖的默认图片路径，无需手动配置。微信编译时将 `static/images/avatar.png` 和 `logo_icon.png` 原位替换为包内 `src/static-weixin/images` 的轻量图，不需要图片处理依赖，也不改 H5 共用的临时文件。`center_bg.png`、`navigator_bg.png` 仅在由 core 提供、只被复制且编译后的 JS、JSON、WXML、WXSS、WXS 中均没有文件名字面引用时省略；需要它们的页面请从 `@liujitcn/kratos-taro-app-core/static/images/...` 静态导入，不要拼接运行时路径。动态底栏图标保留。

## 验证

```bash
pnpm --filter @liujitcn/kratos-taro-app-core tsc
pnpm test
pnpm check:exports
```

构建产物按模式与平台隔离：开发使用 `dist/dev/h5`、`dist/dev/mp-weixin`，生产默认使用 `dist/build/h5`、`dist/build/mp-weixin`。`KRATOS_TARO_OUTPUT_ROOT` 可覆盖默认目录；当前仓库宿主的 H5 生产构建输出到 `backend/web/taro-app`。微信开发者工具默认指向开发目录，发布时导入生产目录。

应用配置加载成功后，core 会将 `i18n_customs` 按 `locale + key` 覆盖已注册的本地文案，并刷新页面翻译。仅覆盖已有 key 的非空文案；未配置或已删除的覆盖项恢复本地默认值，未知语言和未知 key 忽略。切换语言时沿用配置重载流程。

## 微信小程序会话与协议

底座会在进入前台时复用或续期会话。自然过期且服务端允许恢复时，使用新微信凭据和原刷新凭据恢复。移动端协议更新后，受保护操作会展示新版服务条款和隐私协议，经用户确认后继续。 有效会话通过公共协议确认接口提交 `site=3` 和当前协议版本。后端拦截旧版会话的受保护操作，底座重新加载正文并在确认后重试一次。

宿主先升级后端，再升级本端底座和重新构建小程序。原有移动端协议仍在管理端维护，无须为这项功能添加开关或项目 SQL。升级前缺少服务端恢复记录的会话，过期后需主动登录一次。部署顺序和复用边界见[登录与密码加密流程](../../../../docs/登录与密码加密流程.md)。

## 移动端按钮权限

宿主和脚手架在未指定 `route` 时进入首个可见标签页。微信静默恢复期间，启动页按当前会话完成的菜单选择入口。本端未注册或未启用的页面及其后代会一起隐藏。游客打开受保护的 `app/` 链接时，如有登录入口，登录后按新菜单校验目标并保留参数。无权访问目标时回到首个可见标签页。

`GET /api/v1/app/base/menu` 按当前身份返回启用的页面，每个页面的 `buttons` 包含可用按钮的权限标识。游客可见 `PUBLIC` 和 `GUEST_ONLY`，登录后按角色过滤并排除 `GUEST_ONLY`。父页面不可见时，子菜单和按钮同时隐藏。按钮只决定操作入口，受保护的 API 仍需服务端授权。

在组件中通过 `useAppNavigation((state) => state.buttons.has(code))` 订阅当前操作权限。

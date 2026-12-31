# @liujitcn/kratos-uni-app-core

账号密码登录和 OAuth 票据兑换沿用 MFA 策略，`mfa_remember_days` 为 `0` 时不提供记住设备选项。微信小程序登录和绑定入口免 MFA，签发的令牌仅用于应用端及指定公共接口。

`Login` 与 `CreateOauthAuthorization` 使用管理端共用入口，登录认证和权限跨端共享；并发登录由服务端现有登录策略控制。

`@liujitcn/kratos-uni-app-core` 是 uni-app x 应用底座包，提供模块协议、启动流程、动态导航、认证与请求、MFA 校验、共享状态和基础页面能力。业务模块只能通过本包公开 exports 使用这些能力。

## 目录结构

```text
packages/core
├── src
│   ├── api                    # 与 Proto 完整路径一致的接口 service
│   ├── components             # 通用导航栏、自绘 tabBar、公共设置页和 MFA 组件
│   ├── rpc                    # Buf 生成的 TypeScript 接口类型
│   ├── static                 # 底座图片和 tab 图标
│   ├── stores                 # Pinia 设置与用户状态
│   ├── styles                 # 全局基础样式
│   ├── types                  # uni-app 与第三方类型补充
│   ├── utils                  # HTTP、认证、文件、MFA/WebAuthn 和导航工具
│   ├── views                  # 首页、登录、状态页和 WebView
│   ├── bootstrap.ts           # 应用初始化
│   ├── module.ts              # 模块定义与注册表
│   ├── navigation.ts          # base-menu 导航解析与缓存
│   ├── pages.ts               # core 页面声明
│   └── vite.ts                # uni-app x 官方 Vite 插件入口
├── test                       # 导航匹配和 Vite 装配测试
├── tsconfig.json
└── package.json
```

`src/rpc` 是生成产物，只能通过 workspace 根目录的 `pnpm generate:rpc` 更新；该命令委托 Frontend 的 `make ts-uni-app` 和 `backend/api/buf.uni-app.typescript.gen.yaml` 生成。

## 功能

- 定义 `KratosAppModule`、`viewKey`、静态页面覆盖和模块图标协议。
- 从 `/v1/app/base/menu` 加载 `99000000` 下的扁平菜单，按 `parent_id` 构建树，以二级页面生成 tabBar，并原子更新动态路由和层级导航。
- tabBar 统一自绘，宿主不声明原生 `tabBar`；H5 和微信端优先替换当前路由，微信端替换失败时再复用普通页面栈，避免页面入栈/出栈动画。
- 宿主的 `prepare:x` 生成 x 页面 wrapper 和静态资源；导航按模块注册的 `viewKey` 解析物理页面，支持业务模块覆盖首页和扩展 tab。
- 导航刷新时清空旧权限，防止切换账号时短暂显示旧菜单。
- 统一认证、token、MFA、HTTP、上传、配置、Pinia 和基础页面能力。
- 访问令牌过期时共用同一次续期请求，临时网络或服务异常会保留刷新令牌供下次重试。服务端确认刷新令牌过期、撤销或拒绝时，需重新登录。
- 启动状态页优先展示最近取得的移动端 `appLogo`，收到服务端新配置后更新。首次加载没有缓存或配置图片无法展示时，只显示状态文字。
- 微信启动状态页并行恢复已有账号的会话，首页按原启动流程进入，可用的令牌优先复用。当前设备曾主动确认相同版本的协议并完成微信登录时，才在缺少可续期会话时尝试静默恢复。未绑定、需要额外验证或请求失败时可继续以游客身份浏览，受保护功能沿用原登录入口。用户主动退出会清除本地恢复记录。
- 提供可复用的 `KratosSettingsPage`，统一账户安全、语言、主题外观、MFA、微信设置和退出登录，并允许产品在最上方或账户安全分组追加业务设置。
- 公开通用密码弹窗、MFA 绑定面板与恢复码弹窗，供登录页和业务模块复用同一套绑定界面。
- 登录阶段支持 TOTP、WebAuthn 和一次性恢复码校验；WebAuthn 编解码封装在 `src/utils/webauthn.ts`。
- 宿主的 `prepare:x` 扫描模块 `src/views/**/*.uvue`，输出 x 根目录页面 wrapper、`pages.json` 和静态资源。

主题 store 公开 `themeStore.colors` 和 `registerThemeColors`。页面脚本使用语义颜色（例如 `colors.primary`、`colors.textMuted`），业务模块可以在初始化时传入 `light`、`dark` 的局部字段覆盖 Core 默认值；未传入的字段保持默认值，覆盖会立即作用于当前主题。

```ts
import { registerThemeColors } from '@liujitcn/kratos-uni-app-core/stores'

registerThemeColors({
  light: { primary: '#039e8c' },
  dark: { primary: '#28f0d4' },
})
```

## 统一圆角

全局主题提供 `--kratos-page-radius: 12rpx`，在 375 逻辑宽度下约为 6px，与管理端默认圆角一致。普通卡片、按钮、输入框、消息气泡和弹窗统一使用 `var(--kratos-page-radius)`；底部面板使用 `var(--kratos-page-radius) var(--kratos-page-radius) 0 0`，保留贴边的直角。Uni UI 的小、中、大圆角变量也映射到此变量。

圆形元素使用 `50%`，直角使用 `0`；CSS 绘制的图标和 AI 头像保留造型所需圆角。宿主可以在全局主题引入后，通过 `page`、`.theme-light` 和 `.theme-dark` 覆盖统一圆角，业务页面继续消费变量。

## 公开入口

登录页返回会清理本次回跳。直接打开登录页会清理旧 `lastRoute`，登录成功默认进入首页，首页或回跳目标不可见时转到首个授权标签页。主动登录、路由守卫和会话过期重登通过 `redirect=1` 标记保留本次业务目标及查询参数，成功跳转后才清理目标。登录页每次显示都会检查有效登录态，已登录则替换回首页，避免浏览器回退重新停留在登录页。H5 与微信小程序统一使用 `reLaunch` 替换登录入口并重置应用页面栈。

- `@liujitcn/kratos-uni-app-core`：运行时、导航、store 和组件。
- `@liujitcn/kratos-uni-app-core/module`：模块协议和 core 模块。
- `@liujitcn/kratos-uni-app-core/vite`：Vite 配置、uni-app x 页面生成器和构建错误文案格式化器。
- `@liujitcn/kratos-uni-app-core/api/*`、`components/*.uvue`、`utils/*`、`views/*`：白名单子路径。

## 微信小程序构建

部署时先更新后端，再发布包含微信静默恢复的小程序。后端始终将静默请求限定为已绑定账号，即使主动登录配置允许自动注册。

宿主沿用 `plugins: [createKratosUniPlugin()]`。仅 `mp-weixin` 将 system 的 `pagesMember` 页面实现、设置页和 MFA 管理弹窗编译到 `pagesMember/components`；登录页也使用的 MFA 组件保留在主包。业务自有页面和 H5、App 不做此迁移。

升级时同时更新 core 和 system，并确认锁文件与实际安装版本一致。微信插件在编译器读取页面清单时移除 `pagesMember/ai/index`，即使旧宿主仍扫描全部视图，也不会编译助手页。微信端不提供 `aiEnabled` 和助手专用主题色。项目自定义入口需使用 `#ifndef MP-WEIXIN` 排除。

默认头像和 Logo 的模块导入与 `static/images` 共用微信轻量图，`static/tabs` 仍按运行时路径加载。底座只清理未被直接引用的默认 `center_bg.png` 和 `navigator_bg.png`，不处理业务同名替换图。业务图片请使用模块导入或独立静态路径，不要动态拼接这两个背景名。

旧项目升级后移除宿主重复的分包插件及仅为该插件安装的 `sharp`。在 `manifest.json` 的 `mp-weixin` 下设置 `lazyCodeLoading: "requiredComponents"`，在 `setting` 中开启 `minified`、`minifyWXML`、`minifyWXSS`。新脚手架已包含这些配置。

## 通用提交按钮

`KratosSubmitButton`、`KratosSubmitButtonProps` 和 `KratosSubmitButtonRef` 从包根公开导出。默认样式为 `k-save`，用 `button-class` 可替换。按钮在提交期间轻微变淡，保留文案，不显示加载动画。任务成功或失败后自动恢复，外部 `disabled` 仍然有效。

```vue
<script setup lang="ts">
import { ref } from 'vue'
import KratosSubmitButton from '@liujitcn/kratos-uni-app-core/components/KratosSubmitButton.uvue'
import { type KratosSubmitButtonRef, useI18n } from '@liujitcn/kratos-uni-app-core'

defineProps<{ save: () => Promise<void> }>()
const { t } = useI18n()
const saveButton = ref<KratosSubmitButtonRef>()
</script>

<template>
  <input @confirm="saveButton?.submit()" />
  <KratosSubmitButton ref="saveButton" :on-submit="save">{{ t('common.action.save') }}</KratosSubmitButton>
</template>
```

`save` 应返回完整的提交 Promise，自行处理校验和错误提示。用 `:on-submit` 传入函数，组件才能等待任务结束。仅使用点击时可以省略 `ref`。

## 通用顶部导航

所有自定义顶部导航统一使用公开组件 `KratosNavBar`，页面只提供标题和业务操作，不再定义导航高度、安全区、标题居中、按钮尺寸或微信胶囊避让。普通页与 tabBar 页的标题栏使用相同高度，按钮显隐不会改变标题位置。页面外层只维护水平与底部留白，顶部留白由组件处理；tabBar 页的导航栏还统一预留内容间距。

导航内容区固定为 `44px`，上方仅保留设备安全区；微信小程序读取实际状态栏高度。标题和按钮在内容区垂直居中，按钮为 `28px`，导航内字号与图标均使用逻辑像素，避免随屏宽缩放后超出导航栏。此尺寸规范与 Taro 共用。

登录页传入空标题并复用同一导航栏，返回按钮与资料、设置页的位置一致。`action` 命名插槽可以放置原生 picker 等操作控件，并替代 `action` 属性对应的默认按钮；插槽内容负责自身的右侧对齐和微信胶囊避让。

```vue
<script setup lang="ts">
import KratosNavBar from '@liujitcn/kratos-uni-app-core/components/KratosNavBar.uvue'
</script>

<template>
  <!-- 普通页：默认带返回，无法返回时回到首页 -->
  <KratosNavBar title="个人信息" />
  <!-- tabBar 页：默认不带返回，也可以不传操作按钮 -->
  <KratosNavBar title="首页" variant="tab" />
  <KratosNavBar
    title="我的"
    variant="tab"
    :action="{ icon: 'settings', label: '设置', onClick: openSettings }"
  />
</template>
```

`back` 可显式控制返回按钮，`onBack` 可覆盖默认返回操作。`action` 包含 `label`、可选 `icon`、可选 `display` 和 `onClick`；`display` 支持 `icon`（纯图标）、`text`（纯文字）和 `both`（图标加文字），默认有图标时显示图标，否则显示文字。图标支持内置 `settings`、`read-all`、`history`，以及自定义图片地址。不传 `action` 时不渲染操作按钮。三种按钮形式共用相同高度；纯图标保持方形，文字与组合按钮按内容增宽，空间不足时省略文字。组件通过公开的 `components/KratosNavBar.uvue` 子路径导入；`KratosNavBarProps`、`KratosNavBarAction` 类型从包根公开导出。小程序的 Vue 组件必须直接导入 `.uvue` 文件，避免经 TypeScript 入口重导出导致编译产物漏登记 `usingComponents`；业务模块应传入翻译后的标题和按钮名称。

```ts
import type { KratosNavBarAction } from '@liujitcn/kratos-uni-app-core'

// 纯图标
const iconAction: KratosNavBarAction = { icon: 'settings', label: '设置', display: 'icon', onClick: openSettings }
// 纯文字
const textAction: KratosNavBarAction = { label: '全部已读', display: 'text', onClick: markAllRead }
// 图标加文字
const combinedAction: KratosNavBarAction = { icon: 'history', label: '历史', display: 'both', onClick: openHistory }
```

## 公共设置页

产品设置页通过公开子路径引用 `KratosSettingsPage`。`extensions` 用于页面最上方扩展，`security` 用于账户安全分组内扩展；没有传入内容时不会生成容器或额外间距。

```vue
<script setup lang="ts">
import KratosSettingsPage from '@liujitcn/kratos-uni-app-core/components/KratosSettingsPage.uvue'
</script>

<template>
  <KratosSettingsPage>
    <template #extensions>
      <ShopSettingsSection />
    </template>
  </KratosSettingsPage>
</template>
```

扩展内容由产品模块自行组织完整卡片。页面顺序固定为业务扩展、账户安全、外观（主题与语言）、微信设置、退出登录；产品模块可以注册自己的物理页面，并通过后注册的 `SETTINGS` viewKey 覆盖 system 默认包装页。

构建与验证命令见 [workspace 文档](../../README.md)。

应用配置加载成功后，core 会将 `i18n_customs` 按 `locale + key` 覆盖已注册的本地文案，并刷新页面翻译。仅覆盖已有 key 的非空文案；未配置或已删除的覆盖项恢复本地默认值，未知语言和未知 key 忽略。切换语言时沿用配置重载流程。

## 微信小程序会话与协议

底座会在进入前台时复用或续期会话。自然过期且服务端允许恢复时，使用新微信凭据和原刷新凭据恢复。移动端协议更新后，受保护操作会展示新版服务条款和隐私协议，经用户确认后继续。 有效会话通过公共协议确认接口提交 `site=3` 和当前协议版本。后端拦截旧版会话的受保护操作，底座重新加载正文并在确认后重试一次。

宿主先升级后端，再升级本端底座和重新构建小程序。原有移动端协议仍在管理端维护，无须为这项功能添加开关或项目 SQL。升级前缺少服务端恢复记录的会话，过期后需主动登录一次。部署顺序和复用边界见[登录与密码加密流程](../../../../docs/登录与密码加密流程.md)。

## 移动端按钮权限

宿主和脚手架在未指定 `route` 时进入首个可见标签页。微信静默恢复期间，启动页按当前会话完成的菜单选择入口。本端未注册或未启用的页面及其后代会一起隐藏。游客打开受保护的 `app/` 链接时，如有登录入口，登录后按新菜单校验目标并保留参数。无权访问目标时回到首个可见标签页。

`GET /api/v1/app/base/menu` 按当前身份返回启用的页面，每个页面的 `buttons` 包含可用按钮的权限标识。游客可见 `PUBLIC` 和 `GUEST_ONLY`，登录后按角色过滤并排除 `GUEST_ONLY`。父页面不可见时，子菜单和按钮同时隐藏。按钮只决定操作入口，受保护的 API 仍需服务端授权。

在组件中使用 `const { buttons } = useAppNavigation()`。模板通过 `buttons.has(code)` 控制入口，脚本中使用 `buttons.value.has(code)`。

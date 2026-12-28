# @liujitcn/kratos-taro-app-cli

`@liujitcn/kratos-taro-app-cli` 用于创建模块化的 Taro React workspace。生成项目默认装配 Kratos core、UI 和 system 包，支持 H5 与微信小程序。

## 使用

```bash
pnpm dlx @liujitcn/kratos-taro-app-cli create customer-app
pnpm dlx @liujitcn/kratos-taro-app-cli create business-app --module business,report
pnpm dlx @liujitcn/kratos-taro-app-cli create customer-app --with @acme/customer-module
```

- `--module`：创建 workspace 内的本地业务模块，可重复使用或用逗号分隔。
- `--with`：装配一个已发布的 Taro 业务模块，可重复使用。

本地模块包含运行时入口、页面清单和构建期入口。模块页面由 core runner 在构建期间装配到私有宿主，不需要提交生成的页面包装器。

脚手架会在 workspace 根目录生成四套环境文件，使用与 uni-app 一致的 `VITE_APP_PORT`、`VITE_APP_BASE_PATH`、`VITE_APP_BASE_API`、`VITE_APP_API_URL`、`VITE_APP_STATIC_API`、`VITE_APP_STATIC_URL` 变量。

JavaScript 调用方也可以直接使用 `scaffoldKratosTaroApp(target, options)`。

生成宿主在 `mini.webpackChain` 中接入 core 的 `KratosWeixinPackagePlugin`，由 Taro 提取分包依赖，微信默认开启按需加载、压缩和轻量图替换。已有项目升级请参照 core README 的「微信小程序构建」，无需重新生成宿主。

## 发布验证

发布包必须包含 `assets/favicon.ico`，供生成项目的 H5 静态资源使用。
在 Taro workspace 根目录执行 `pnpm test` 会实际打包、解压并运行包内 CLI，核对生成的
图标内容和本地业务模块，避免只测试源码而遗漏 npm 发布资源。打包产物和生成项目均位于
临时目录，测试结束后自动清理。


### CLI 生成边界

CLI 直接生成完整宿主、本地业务模块、四种语言源文件与注册入口、类型检查、lint 和打包配置。
支持本地 `system` 与其他模块一起创建；管理端本地 System 继承内置能力，运行时只注册一次，
构建仍扫描内置源码。应用端本地模块使用独立导入别名，保留内置 System。

通过 `--kratos-project` 生成与 Go 后端配套的前端：H5 输出到 `backend/data/<terminal>`，
管理端 CLI 同时在 workspace 父目录创建共享 `Makefile` 与 `scripts`。Go 调用方仅传参执行 CLI。
新增语言或修改语言文件后运行 `pnpm i18n:sync`；`pnpm i18n:check` 校验注册文件是否同步。

H5 宿主通过 `esnextModules` 将已装配 npm 源码包加入 Taro 样式处理，确保 px 按 750 设计稿转换为 rem；仅设置脚本的 `compile.include` 无法覆盖样式转换。第三方组件仍遵循 Taro 默认处理规则。

构建产物按模式与平台隔离：开发使用 `dist/dev/h5`、`dist/dev/mp-weixin`，生产默认使用 `dist/build/h5`、`dist/build/mp-weixin`。`KRATOS_TARO_OUTPUT_ROOT` 可覆盖默认目录；当前仓库宿主的 H5 生产构建输出到 `backend/web/taro-app`。微信开发者工具默认指向开发目录，发布时导入生产目录。

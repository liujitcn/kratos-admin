# @liujitcn/kratos-taro-app

`apps/taro-app` 是私有 Taro React 宿主，组合 core、UI 和业务模块，提供 H5 与微信小程序入口，不承载可复用页面或业务请求。

## 目录

```text
apps/taro-app
├── config                       # Taro Webpack 5 配置
├── src
│   ├── pages/bootstrap          # 唯一固定页面
│   ├── app.config.base.json     # runner 使用的只读路由基线
│   ├── app.config.ts            # 构建期间临时改写并恢复
│   ├── app.scss                 # 全局主题和基础样式
│   ├── app.tsx                  # 模块注册与启动
│   ├── static/favicon.ico       # H5 宿主浏览器图标
│   ├── static/h5-root-font.js   # H5 根字号脚本
│   └── module-manifest.ts       # 唯一模块清单
├── babel.config.cjs
├── package.json
├── project.config.json
└── tsconfig.json
```

模块清单顺序决定页面、`viewKey` 和图标的覆盖优先级。新增业务模块时把依赖加入宿主并在 `module-manifest.ts` 静态导入；不要把模块页面复制到宿主，也不要提交 runner 生成的 wrapper、config 或 static 文件。

H5 生产构建默认输出到 `backend/web/taro-app` 并使用 `/taro-app/` 公共路径。开发产物分别写入 `dist/dev/h5` 和 `dist/dev/mp-weixin`；微信小程序生产产物写入 `dist/build/mp-weixin`。微信开发者工具导入宿主时默认使用开发目录，发布时导入 `dist/build/mp-weixin`。H5 和微信小程序可以同时开发，页面装配由 runner 共享。自定义 `KRATOS_TARO_OUTPUT_ROOT` 优先于默认目录。

微信端使用 [core 构建插件](../../packages/core/README.md#微信小程序构建) 和 Taro 原生分包。运行 `pnpm build:mp-weixin` 后，在微信开发者工具的「代码依赖分析」中核对主包与分包大小；磁盘占用不是上传大小。

环境文件位于 workspace 根目录，变量名与 uni-app 保持一致：`VITE_APP_PORT`、`VITE_APP_BASE_PATH`、`VITE_APP_BASE_API`、`VITE_APP_API_URL`、`VITE_APP_STATIC_API`、`VITE_APP_STATIC_URL`。H5 会在基础模式文件上叠加对应的 `*-h5` 文件。

通过局域网 IP 访问 H5 时，可复用仓库根 `certs` 下的共享证书，并在 `.env.development-h5.local` 中设置 `VITE_APP_HTTPS=true`；后端使用 HTTPS 时同步设置 `VITE_APP_API_URL=https://127.0.0.1:7001`。

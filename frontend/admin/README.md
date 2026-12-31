# frontend/admin

登录页在系统名称右侧以小号文字显示宿主产品版本，协议确认行与输入框左对齐并按实际文字高度参与布局，原有 40px 间距等分为上下各 20px，输入框和按钮尺寸保持不变。用户协议和隐私政策分别读取“系统配置 → 管理端”的 `serviceProtocol`、`privacyProtocol` 富文本配置，与移动端独立维护。协议提供安全富文本预览，点击「确定」关闭预览，协议同意由登录页复选框单独确认。复选框默认不勾选。本次确认随 OAuth 跳转及 MFA 阶段继续使用，最终登录后清除；协议更新后按新摘要重新确认。租户联系人表单支持原样保存脱敏号码，真实新号码仍校验。

登录后如果管理端协议正文变更，共享请求层会提示阅读最新条款与隐私政策。用户同意后继续原操作，取消时保留登录。 有效会话通过公共协议确认接口提交 `site=2` 和当前协议版本。协议配置须保持启用且正文可读。登出在服务端撤销会话成功后完成。协议版本由底座根据正文计算，宿主无需实现弹窗或单独配置版本。

个人中心登录记录以本地 `YYYY-MM-DD HH:mm:ss` 显示登录时间；设备标识优先记录 `X-Device-ID`，缺失时使用 User-Agent，历史空设备字段在页面展示已有 User-Agent。说明对应 `reason`，仅失败或异常时记录错误原因，成功时为空。

账号密码、OAuth 票据兑换和微信登录统一返回 `mfa_remember_days`，表示当前登录策略允许的 MFA 设备免验证天数；为 `0` 时不提供记住设备选项。

管理端与 uni-app、Taro 共用登录认证、Token 权限及本人 AI 对话，可跨端查看和继续。并发登录由现有策略决定：允许时可同时使用，禁止时后登录撤销已有会话；工具执行继续校验角色/API 权限、资源归属及审批。

角色表单联动勾选菜单时，保存会一并提交半选的上级节点，编辑回显保留原有选中范围。独立授权的父节点不会自动授予全部子项。移动端页面可添加按钮，已有子项的页面不能改为按钮。

在「系统配置 → 管理端」编辑「AI 助手页面配置」，从「AI 助手页面」字典选择顶部图标的跳转地址。预置 AI 对话和 BI 智能问数工作台，默认打开 AI 对话。已有权限菜单的站内页面可添加为字典项，值填写路由路径，如 `/ai/chat`。保存后刷新管理端页面，配置目标不可用时回退到有权限的 AI 对话。

在「AI 助手 → 助手配置」中可分别设置助手名称、欢迎语和输入框提示语，并实时预览。表单使用标准单图上传组件，欢迎区预览和工作台按原比例显示图标，不加边框或底色。AI 对话和 BI 智能问数重新打开时读取已保存的配置。默认文案由数据库初始化脚本提供，详见[AI 助手配置](../../docs/AI助手配置设计.md)。

「AI 助手行为指令」预填通用助手的默认指令，已有自定义内容优先。可直接修改职责、语气和回答格式，也可在末尾追加要求。保存后从管理端普通对话的下一轮起生效，清空并保存可恢复默认全文。数据权限和审批要求保持不变。

启用非主语言后，在「系统配置」列表中点击「AI 助手配置」等配置名称可查看译文。具有系统配置编辑权限的用户可以修改名称译文。

AI 对话和 BI 智能问数工作台共用文件列表。「日期」列按浏览器本地时区显示上传或生成时间（`YYYY-MM-DD HH:mm:ss`）。各分类按创建时间从新到旧排列，创建时间相同时按文件 ID 降序排列。

OAuth 三方登录为可选能力：未配置或未启用提供方时，登录页不展示三方登录入口，个人中心不展示三方账号绑定项；接口省略空列表字段时按空列表处理。

OAuth 登录配置和消息渠道表单直接显示客户端标识（Client ID）。密钥默认隐藏，有查看权限的用户可点击眼睛预览已保存的密钥。仅查看不会修改密钥，输入新值后可切换显隐，保存时加密提交。

管理后台采用 pnpm workspace，按“薄宿主 + core 底座 + 可选业务模块 + 工程工具”组织。宿主只负责组合和启动；页面、请求、RPC 类型和业务依赖归属对应模块包。
System 模块包含消息管理、消息分类和个人收件箱，并通过顶部工具显示未读数。个人中心展示本人的全部有效登录会话并标记当前设备，登录记录通过专用接口仅查询本人数据；登录管理下的在线会话页面仅供平台超级管理员查询和下线会话，租户名称显示在第一列，只有默认租户显示可搜索的租户下拉筛选，选项展示租户名称并按 `tenant_code` 精确匹配；账号搜索使用接口的 `keyword` 参数。
BI 数据源按连接配置、表结构发现、关系画布和语义字段建模分步完成；事实表关联唯一维度键，保存后进入智能问数和仪表盘目录。选择表结构时可直接打开当前发现表的数据预览，按页读取并遵循租户列隔离；关系画布进入关联步骤或新增关联时按树形层级自动排列，连线使用独立连接点；可拖动表节点微调，也可点击“自动布局”重新整理，布局坐标随模型一起保存。

服务端数据库客户端仅供默认租户使用；普通租户必须提供独立数据库连接凭据，已有宿主绑定也不能继续发现表结构或取数。问数未完成时切换页面会结束加载状态；图表编辑实时替换旧配置，双分组卡片默认展示全部查询指标，雷达图按类别对齐，散点图使用数值坐标轴；发布仪表盘查询无数据时正常展示空态。
建模时表名、字段选项及关联连线同时展示数据库注释，表列表支持按注释搜索；没有注释时显示英文标识，保存的表名和字段名仍使用原始英文标识。
用户管理的新增、编辑表单采用双列布局，小屏自动切换单列；新增时密码与强度提示并排，备注独占一行。
代码生成工具的父级菜单仅展示目录，按后端八位菜单编号规则允许选择一至三级目录；页面、按钮和外链不作为候选父级。
代码生成等 SSE 订阅收到 403 时展示权限错误并停止重试，不触发重新登录提示；401 仍按认证失效处理。
代码生成表配置弹窗最大宽度为 1440px，生成后端与生成前端、生成 SQL 与状态均按等宽双列展示，与业务模块和父级菜单对齐；窄屏下自动改为单列。
Core 布局在头像菜单中提供锁定屏幕能力，锁屏密码摘要仅在当前锁屏会话期间持久化。

管理端卡片、输入框、按钮、标签和面板统一使用 `--admin-page-radius`（`6px`），亮色与暗黑模式共用同一圆角；圆形头像、状态圆点及控件拼接处的直角按结构保留。

依赖方向固定为 `app -> business module -> core`。core 不依赖任何业务模块，业务模块之间默认也不互相引用；确需复用时，只能通过对方 `package.json#exports` 公开的 Interface。

BI 数据卡片库关联成功的查询记录，统一配置13类图表、指标卡和指标网格、字段映射和样式。指标网格最多展示四个不分组指标，并可把同一次查询返回的当前值与比较值配对显示趋势百分比。卡片可被多个仪表盘引用；仪表盘设计器只选择卡片并调整布局，发布固定当前配置快照。仪表盘管理通过位于“状态”列前的“收藏”开关控制个人工作台入口，复用状态列组件，显示已收藏或未收藏，保存成功后切换；只有已发布仪表盘可收藏，数据卡片收藏独立保存。

BI 卡片保存一份参数化 SQL 执行定义。公共指标按数据源统一公式、单位和修订号；在卡片中修改公式需要卡片编辑权及数据源模型管理权，并先成功预览。保存时原子同步全部引用卡片；旧发布快照停止取数并提示重新发布，历史执行记录保留原结果。完整 SQL 只读，维度、筛选和关联仍通过既有配置维护。详见[详细设计](../../docs/BI卡片SQL与公共指标详细设计.md)。

创建和编辑卡片时，查询设置、图表配置、公式与 SQL 分页签展示，卡片名称和底部操作始终可见。图表类型通过按钮直接选择，图表预览在宽屏位于右侧，在窄屏通过预览页签查看。
数据卡片库沿用管理端统一留白和主题面板，分类使用标准标签页，保留全部、我创建的、我的收藏、他人分享和系统内置；页面不再重复展示标题和“智能问数创建卡片”跳转入口。
图表日期标签按分组值缩写：日显示 `MM/DD`，月显示 `MM月`，同一天的时间数据显示 `HH时`；原始日期保留在提示和分类数据中，日期趋势默认按时间升序排列。数据卡片库的紧凑卡片保留分类坐标轴、饼图和环形图的可翻页图例及悬浮数值提示；指标卡显示指标名称和已有单位。卡片库绘图区高度为 160px，放大预览为 280px；设计器和展示页每个栅格行高为 80px，窄屏卡片至少高 360px。
工作台直接展示收藏的仪表盘，不提供顶部条件或操作栏；首次进入未收藏时显示空态并可前往仪表盘管理。入口默认支持拖动排序并自动保存，保存失败恢复原顺序，也可聚焦入口后用 Alt+左右方向键排序；数据通过页面刷新重新加载。入口卡片在桌面内容区域每行四张并均分宽度，按内容区域宽度逐级调整为三列、两列或单列。沿用管理端面板和主题样式，入口卡片展示发布状态、卡片数量与版本，进入可见区域后读取对应发布版本的真实数据，复用卡片组件展示前两张图表的只读缩略图。悬停在缩略图标题上可查看完整卡片名称。缩略图不显示交互图例或图表数据提示；仪表图保留数值，隐藏内部标题和刻度文字。
布局无法读取或需要重新发布的入口显示提示，可前往仪表盘管理处理；暂停加载这些入口的预览，其他仪表盘继续正常展示，收藏与排序保持可用。
仪表盘展示页直接呈现内容区域，标题由菜单与页签体现，数据通过页面刷新重新加载。
仪表盘名称与说明在管理列表的编辑表单修改；设计器采用左侧卡片库与画布两栏布局，卡片库展示图表类型和加入状态并独立滚动，尺寸设置放在画布卡片的“布局设置”中。保存草稿与发布操作位于画布右上角。设计器与展示页自动适配管理端明暗模式，不再单独指定仪表盘主题。
智能问数采用左侧历史记录、中间提问与结果说明、右侧卡片预览的布局；桌面端历史栏宽 260px，剩余空间按问答 70%、预览 30% 分配，窄屏时预览移到下方。历史面板与 AI 助手共用 System 的 `AiSessionPanel`。输入区沿用现有模型选择、语音和图标发送按钮，Enter 发送、Shift+Enter 换行，输入法选字期间不发送；离开页面停止语音识别。模型选项和语音能力继续复用现有组件。

## 目录职责

```text
frontend/admin
├── apps/admin                        # 装配当前全部 module 的默认宿主
├── packages/core                     # @liujitcn/kratos-admin-core 底座
│   ├── src/api/{base/v1,system/admin/v1} # 按 Proto 完整路径组织的底座请求
│   ├── src/components                # 公共组件
│   ├── src/layouts                   # 布局
│   ├── src/modules                   # 模块注册 interface
│   ├── src/rpc                       # 登录、菜单和底座能力 Proto 类型
│   └── src/views                     # 登录与静态错误页面
├── packages/modules/system           # @liujitcn/kratos-admin-system
│   └── src/{api,config,rpc,utils,views} # 系统管理、个人中心、AI 与消息页面
├── packages/modules/rag              # @liujitcn/kratos-admin-rag
│   └── src/{api,rpc,views,locales}   # AI 知识库管理页面
├── packages/cli                      # @liujitcn/kratos-admin-cli
│   └── templates/business-workspace  # 完整 pnpm workspace 模板
├── internal/vite-config              # 当前仓库宿主构建配置
├── internal/tsconfig                 # 共享 TypeScript 配置
├── internal/lint-config              # 共享 Oxlint 配置
├── scripts/build-package.mjs          # core 与业务模块的 npm 发布构建器
├── package.json                       # workspace 命令与公共开发依赖
├── pnpm-workspace.yaml
├── tsconfig.json                      # workspace TypeScript 路径映射
└── turbo.json
```

`apps/admin/src/module-manifest.ts` 是默认宿主 module 配置的唯一来源，同时声明运行时加载器、Vite 扫描包和预构建依赖；当前默认宿主按 `system`、`rag`、`bi` 顺序加载业务模块。`apps/admin/src/modules.ts` 加载并默认导出当前宿主的全部 module。core 的业务视图目录只保留登录页，403、404、500、Pending 由 core 提供默认静态实现；个人中心、AI、系统管理、知识库和 BI 页面由业务模块提供。动态路由由后端菜单注册，不在宿主中重复声明业务页面。

## 根目录文件

| 路径                                   | 作用                                                              |
| -------------------------------------- | ----------------------------------------------------------------- |
| `apps/`                                | 可运行的管理端宿主集合；当前默认宿主是 `admin`。                  |
| `packages/core/`                       | 可发布的管理端运行时、布局、组件和基础页面。                      |
| `packages/modules/`                    | 当前包含 System、RAG 与 BI 业务模块，API 与页面在模块内一起维护。 |
| `packages/cli/`                        | 可发布的独立业务 workspace 命令行工具和模板。                     |
| `internal/`                            | 仅供当前源码仓库使用的 Vite、TypeScript 和 lint 配置包。          |
| `scripts/build-package.mjs`            | 生成 npm 包源码副本和 TypeScript 声明，并转换 core 内部源码别名。 |
| `package.json`                         | 声明 workspace 级命令、工具依赖、Node 与 pnpm 版本。              |
| `pnpm-lock.yaml`                       | 固定整个 workspace 的依赖解析结果。                               |
| `pnpm-workspace.yaml`                  | 声明 `apps`、`packages` 和 `internal` 下的 workspace 包。         |
| `tsconfig.json`                        | 继承共享配置并声明本仓库源码路径映射。                            |
| `turbo.json`                           | 定义开发、构建、发布构建和类型检查任务关系。                      |
| `AGENTS.md`                            | 管理端目录的协作与代码约束。                                      |
| `.editorconfig`                        | 编辑器通用缩进、换行和字符集规则。                                |
| `.gitignore`                           | 管理端本地产物忽略规则。                                          |
| `.oxlintignore`                        | Oxlint 扫描排除规则。                                             |
| `.prettierignore`、`.prettierrc.cjs`   | Prettier 排除范围和格式配置。                                     |
| `.stylelintignore`、`.stylelintrc.cjs` | Stylelint 排除范围和样式规则。                                    |
| `lint-staged.config.cjs`               | 仓库级 Git hook 使用的管理端暂存文件检查配置。                    |
| `commitlint.config.cjs`                | Git 提交信息校验规则。                                            |
| `postcss.config.cjs`                   | PostCSS 与浏览器前缀处理配置。                                    |
| `README.md`                            | workspace 架构、公共命令和模块接入说明。                          |

每个包含 `package.json` 的子目录都有同级 `README.md`，用于说明该包内部文件和目录职责。

管理端发布 `@liujitcn/kratos-admin-core`、`@liujitcn/kratos-admin-system`、
`@liujitcn/kratos-admin-rag`、`@liujitcn/kratos-admin-bi` 和 `@liujitcn/kratos-admin-cli`。默认宿主
`@liujitcn/kratos-admin` 为私有包，不进入 npm 打包和发布清单。

## 开发与构建

开发环境统一使用 Node.js 24 和 pnpm 10.33.4。进入本目录后执行 `nvm install && nvm use`；CLI 生成的 workspace 使用相同版本约束。

依赖升级后使用 `pnpm install --no-frozen-lockfile` 重新生成锁文件，再用 `pnpm install --frozen-lockfile` 验证；不要手工合并 peer snapshot。CI 的依赖安装与安全审计使用已提交的锁文件。

安全覆盖版本固定在 `package.json#pnpm.overrides`，修复旧版 `brace-expansion`、`handlebars` 与 `source-map-js`。`braces@3.0.3` 尚无上游修复版本，`patches/braces@3.0.3.patch` 将括号解析与直接 AST 遍历深度限制为 128，超限返回受控 `SyntaxError`；常规 glob、转义和引号行为保持一致。`CVE-2026-93687` 的审计豁免仅对应此本地补丁，CI 必须先运行 `pnpm test:dependency-security`，验证 Stylelint 与 lint-staged 实际加载的依赖已受到保护，再执行审计。上游发布修复版本后应同时删除补丁、该豁免和对应回归测试；保留原有其他豁免。

`pnpm lint:stylelint` 显式使用根配置并排除未渲染的 CLI 模板和构建产物；现有源码样式错误需按独立清理任务处理。

Demo 演示下新增“组件文档”，菜单组件为 `kratos-admin/demo/docs/index`，统一说明已启用模块的自定义组件（Core 47、System 21、BI 16）。进入页面直接展示首个组件，不再提供总览卡片和模块筛选；左侧目录支持搜索并独立滚动，正文在固定高度区域内滚动，右侧目录跟随正文高亮，点击锚点仅滚动正文。示例底部提供“复制代码”和“查看源代码”图标按钮，悬停显示操作提示，源码支持展开与收起。API 每页 6 行。详情支持本地演示、展开源码、API 和关联组件逐级返回，返回保留原搜索与 API 页码。依赖真实业务上下文的组件提供接入代码与使用说明。目录、组件显示名称和文档操作随界面语言更新，正文、示例及从源码提取的 API 说明标为简体中文。

详情、预览、日志等侧滑窗口直接使用 `ProDrawer`，通过 `size` 设置尺寸，按需提供 `footer` 插槽。异步详情调用组件实例的 `open({ load, commit })`，只有最新请求能提交数据。调用 `close()`、关闭或卸载抽屉都会使未完成的请求失效。内容弹窗使用 `ProDialog`，配置式表单弹窗使用 `FormDialog`。

操作确认使用 Core 导出的 `confirmAction(message, options?)`，默认使用管理端的警告标题和确定／取消文案。页面可通过 `options` 覆盖标题、图标和关闭行为。需要自定义按钮文案时，直接传入 `confirmButtonText` 或 `cancelButtonText`。仅需忽略主动取消和关闭时，从 `@liujitcn/kratos-admin-core/utils` 导入 `handleConfirmDismissal`，使用 `return confirmAction(message).then(execute, handleConfirmDismissal)` 保留业务异常。

系统配置、Cron 编辑器、运行记录、数据预览等复杂弹窗在同一视口下保持固定尺寸。窗口缩小时，正文随可用空间收缩，标签页、表格和结果列表在各自区域滚动，底部操作保持可见。

各模块通过 `AdminModule.extensions[ADMIN_COMPONENT_DOCS]` 注册清单；Core 示例集中在 `src/views/demo/docs/examples/`，System / BI 示例保留在各自模块的 `src/demo/`，预览组件按需加载。调整组件公开参数后执行 `pnpm generate:component-docs`，通过源码生成各清单同目录的 `component-api.json`；纯组件转发入口沿用原组件的 API，普通 Options API 仍须显式实现解析，不能生成空契约；`pnpm test:component-docs` 检查提取行为、组件覆盖和生成结果，已纳入 `pnpm test`。

```bash
cd frontend/admin
pnpm install
pnpm dev
pnpm test
pnpm type:check
pnpm lint:oxlint
pnpm build
pnpm build:package
```

在 `frontend/admin` 目录也可以通过上一级 Makefile 执行常用流程：

```bash
make -C .. run-admin
make -C .. check-admin
make -C .. build-admin
make -C .. package-admin
```

默认宿主地址为 `http://localhost:8848`。环境变量位于 `apps/admin/.env*`，开发模式的 API 代理和生产构建输出目录由宿主 Vite 配置统一管理；当前生产构建写入 `backend/web/admin`。

管理端登录密码在安全上下文中通过 Web Crypto 加密；通过局域网 HTTP 地址访问且浏览器没有 Web Crypto 时，会回退到纯 JavaScript 实现并保持后端密码密文协议不变。该回退只解决运行兼容性，HTTP 仍可能暴露 Token 或遭受主动篡改，生产环境请使用 HTTPS。

本机通过局域网 IP 启用 HTTPS 开发服务：

```bash
cd ../..
bash scripts/generate-dev-cert.sh 192.168.1.100
```

将上面的 IP 替换为本机实际局域网 IP。脚本会在仓库根 `certs` 生成共享证书；然后在 `apps/admin/.env.development.local` 中加入 `VITE_HTTPS=true`。重启 `pnpm dev` 后访问 `https://192.168.1.100:8848`，首次访问需在浏览器中接受本地自签名证书；其他设备访问时也需要分别信任该证书。后端、Taro 和 uni-app 可复用同一目录下的证书。

管理端认证状态采用浏览器 Cookie-only 模式：刷新令牌由后端写入 Path 收窄的 HttpOnly Cookie，访问令牌只保存在页面内存，不写入 `localStorage` 或 `sessionStorage`。应用启动会主动清理旧版本遗留的持久化访问令牌，启动时由服务端校验 HttpOnly 刷新凭据。支持 Web Locks 的浏览器会串行处理同源标签页中的令牌轮换。

## 密码登录

登录使用用户名和密码，与移动端共用密码登录接口。后台重置密码仍使用原用户管理功能。

## 国际化

管理端支持的语言由 core 与 System JSON 语言包自动发现，模块注册时校验语言键和占位符集合；登录页和顶部工具栏共用 locale store，切换语言不刷新页面，并保留当前路由、查询参数和未提交表单。

登录流程中的行为验证码、MFA 验证、首次绑定与恢复码弹窗统一在当前登录表单卡片区域内水平、垂直居中，中心跟随卡片位置变化；验证码与 MFA 验证使用相同宽度，窄屏限制宽度，矮屏允许弹窗内部滚动。

租户模式由 `base_config.enableMultiTenant` 控制，值为 `false` 或 `0` 时按单租户项目运行，登录页、列表和表单统一隐藏租户范围字段，但请求和数据库仍保留租户字段；语言切换入口在后端只返回一种 `language_pack` 时自动隐藏；其他登录方式只有在 `base/oauth/provider` 返回非空 `providers` 时显示。

接口文档只在 History 模式下启用 Swagger 深链接，Hash 模式下由管理端路由独占地址片段。

语言偏好保存为 `kratos-admin:locale`。Axios、刷新令牌、原生 fetch、SSE 和 Swagger 请求统一发送 `Accept-Language`；动态菜单和字典由后端按 locale 返回，缺少当前语言译文时回退主语言。新增语言需要同步后端国际化目录、三个 workspace 的六个前端语言包目录，再执行仓库根目录的 `make i18n`；注册文件和 Day.js 映射由脚本生成。具体流程见 [国际化设计与语言扩展](../../docs/国际化设计与语言扩展.md)。

API 按 Proto 完整路径组织为 `api/base/v1`、`api/system/admin/v1`、`api/bi/admin/v1` 等目录，`src/api` 只保留与服务文件同名的请求封装；运行配置和内部辅助实现分别放在 `src/config`、`src/utils`。RPC 保留完整 Proto 层级。RPC 类型按真实消费者归属放置：core 保留登录、菜单、用户信息和启动期能力所需服务类型；System 自包含系统管理、个人中心和 AI 类型；BI 自包含语义查询和仪表盘类型。修改 Proto 后在仓库根目录执行 `make -C frontend ts-admin`，命令会按 core、RAG、BI 配置生成 RPC；需要一次生成三个前端的 RPC 时执行 `make -C frontend ts`。服务端契约尚未完成细粒度拆分时，同一生成文件可能暂时包含当前包未调用的方法，不手写生成文件。

core 内部源码使用 `@/*`；业务模块使用 `@liujitcn/kratos-admin-core/*` 和自身包名。模块间页面跳转使用 Vue Router，代码复用禁止跨目录相对引用。

根 TypeScript 路径和宿主 Vite 源码别名只为各 npm 包映射 `package.json#exports` 声明的入口；core 实现内部使用 `@/*`，业务模块使用包名引用公开入口。

## 模块 interface

core 导出 `bootstrapAdminApp`、`defineAdminModule`、`setAdminDocumentTitle`、视图注册表以及顶部工具、用户菜单和路由行为扩展。浏览器标题优先使用公共配置接口返回的 `sysName`，宿主环境变量作为加载失败时的兜底。业务模块入口声明名称和页面加载器即可接入动态页面：

```ts
import type { Component } from "vue";
import { defineAdminModule } from "@liujitcn/kratos-admin-core";

const views = import.meta.glob<{ default: Component }>("./views/**/*.vue");

export const businessAdminModule = defineAdminModule({
  name: "business",
  views
});
```

业务页面只登记 module 前缀路径，因此 `views/list/index.vue` 统一由 `business/list/index` 解析，不提供 `list/index` 无前缀别名。后端菜单的 `component` 必须写完整 module 路径；不同 module 即使包含同名 `views` 页面也不会互相覆盖。宿主在 `src/module-manifest.ts` 中声明 module，`src/modules.ts` 加载并默认导出全部 module，Vite 构建配置从 manifest 派生：

```ts
export const adminModuleManifest = [
  {
    packageName: "@business/admin-module",
    load: async () => (await import("@business/admin-module")).businessAdminModule
  }
];
```

### 替换静态页面

core 通过 `ADMIN_STATIC_VIEWS` 公开全部静态页面的固定视图键：

| 属性           | 视图键          |
| -------------- | --------------- |
| `LOGIN`        | `login/index`   |
| `FORBIDDEN`    | `error/403`     |
| `NOT_FOUND`    | `error/404`     |
| `SERVER_ERROR` | `error/500`     |
| `PENDING`      | `error/pending` |

业务模块通过 `staticViews` 把自己的任意页面显式映射到固定视图键，后注册模块替换先注册实现：

```ts
import { ADMIN_STATIC_VIEWS, defineAdminModule } from "@liujitcn/kratos-admin-core";

export const businessAdminModule = defineAdminModule({
  name: "business",
  staticViews: {
    [ADMIN_STATIC_VIEWS.NOT_FOUND]: () => import("./components/NotFound.vue"),
    [ADMIN_STATIC_VIEWS.PENDING]: () => import("./components/Pending.vue")
  }
});
```

普通 `views` 永远按模块名隔离，只有 `staticViews` 是可替换 Seam。core 的 npm Interface 只公开模块接入、组件白名单以及 `request`、`navigation`、`table`、`security`、`stores/runtime` 等稳定入口；业务模块不得依赖 core 的源码内部路径。

## 创建业务项目

CLI 生成的业务项目本身也是 pnpm workspace，包含独立宿主和可发布业务模块包：

```bash
pnpm dlx @liujitcn/kratos-admin-cli create business-admin --module business
pnpm dlx @liujitcn/kratos-admin-cli create business-admin --module business,report

# 当前仓库开发
pnpm module:create ../business-admin --module business
pnpm module:create ../business-admin --module business,report
pnpm module:create ../business-admin --module business --module report
```

生成结果：

```text
business-admin
├── apps/admin
│   └── README.md
├── packages/modules/business
│   └── README.md
├── packages/modules/report
│   └── README.md
├── scripts/build-package.mjs
├── package.json
├── pnpm-workspace.yaml
├── README.md
├── tsconfig.json
└── turbo.json
```

CLI 默认先引入 `@liujitcn/kratos-admin-system`，再按 `--module` 参数顺序引入并创建自有 module。`--module` 可重复使用，也接受逗号分隔名称；`--with` 只把额外的已发布 module 加入宿主组合，不会创建其源码，也不会制造业务 module 间的隐式依赖。CLI 拒绝覆盖已存在目录。


### CLI 生成边界

CLI 直接生成完整宿主、本地业务模块、四种语言源文件与注册入口、类型检查、lint 和打包配置。
支持本地 `system` 与其他模块一起创建；管理端本地 System 继承内置能力，运行时只注册一次，
构建仍扫描内置源码。应用端本地模块使用独立导入别名，保留内置 System。

通过 `--kratos-project` 生成与当前 Go 后端目录配合的前端：H5 输出到 `backend/data/<terminal>`，
管理端 CLI 同时在 workspace 父目录创建共享 `Makefile` 与 `scripts`。Go 调用方仅传参执行 CLI。
新增语言或修改语言文件后运行 `pnpm i18n:sync`；`pnpm i18n:check` 校验注册文件是否同步。

代码生成的国际化缺失警告持续显示在单项或批量生成确认弹窗中，确认或取消后关闭；缺失项按业务表折叠分组并显示数量，提示与明细分开呈现；明细区域限高滚动，确认按钮固定在内容区外。

开发模式下代码生成期间暂缓 Vite 热更新，任务结束并关闭进度弹窗后合并为一次刷新；开发服务器监听宿主和业务模块源码目录，自动发现生成的新页面；仅修改 Vite 配置或开发插件时需要重载配置或重启前端开发服务器。新增 Go 接口需要重新编译启动后端，重启后端不能替代前端热更新。

代码生成器的 API 文件与导入路径保留完整 Proto 目录，例如 `src/api/system/admin/v1/tenant_project.ts`。

菜单编辑弹窗最大宽度为 1440px，API 授权双栏等宽铺满可用空间，长名称自动换行；窄屏下表单及授权列表切换为单列。

## 系统管理菜单

管理端一级菜单中，AI 助手 `90000000` 之后依次为 BI 分析 `91000000`、系统管理 `97000000`、Demo 演示 `98000000`。BI 分析从 AI 助手目录中独立，页面与按钮均按新层级编号。

「AI 助手 → 快捷入口」新增和编辑时按「基本信息 → 流程设计」两步填写，查看时可在只读抽屉中直接切换这两个标签页。已启用且满足工具授权的入口可在对话中使用。详见[快捷入口管理与流程设计](../../docs/快捷入口管理与流程设计.md)。

菜单由后端初始化数据按当前语言动态下发，二级目录按下表排序，三级页面按表内顺序展示；菜单图标使用已全局注册的 Element Plus 图标。

| 二级菜单 ID | 二级菜单 | 三级菜单 |
| --- | --- | --- |
| `97010000` | 基础管理 | 字典管理、行政区划、语言管理、文件管理、系统配置、国际化自定义翻译 |
| `97020000` | 接口限流 | 限流规则、限流策略 |
| `97030000` | OA 审批 | 审批中心、流程定义、审批委托 |
| `97050000` | 权限管理 | 菜单管理、接口管理、应用授权 |
| `97100000` | 登录管理 | 登录策略、OAuth登录配置、在线会话 |
| `97150000` | 消息通知 | 消息分类、消息管理、发送渠道、消息模板 |
| `97200000` | 数据脱敏 | 脱敏规则、存储脱敏策略、响应脱敏策略 |
| `97250000` | 数据备份 | 备份配置、备份记录、备份恢复记录 |
| `97300000` | 数据归档 | 归档配置、归档记录、归档恢复记录 |
| `97350000` | 日志审计 | 登录日志、操作日志、接口访问日志、数据访问日志、权限日志、策略评估日志 |
| `97400000` | 定时任务 | 任务管理、任务执行日志 |
| `97410000` | 系统脚本 | 脚本管理、脚本日志 |
| `97450000` | 系统运维 | 运行监控、运行日志、缓存查询、MQTT消息、数据库迁移记录 |
| `97500000` | 开发工具 | 接口文档、代码生成 |

消息模板列表使用标准 ProTable 搜索栏，支持按消息分类、发送渠道组合筛选，并可查询已停用渠道的模板。
发送渠道和已有扩展配置的消息模板锁定参数名，只允许填写或修改对应的参数值。

登录策略列表使用标准 ProTable 布局；新增和编辑弹窗默认每行两项，窄屏自动单列，初始化密码、强度提示和限制规则独占整行。

系统配置统一维护 Key、类型和值；类型为“表单”时在编辑弹窗加载注册的表单字段、提示与校验译文，不再提供独立系统参数页面。字典数据和代码生成配置、预览页继续作为隐藏路由。菜单 ID、角色引用和翻译在后端 `v0.0.1/mysql` 与 `v0.0.1/postgres` 同步维护。已经执行过该版本的数据库需单独同步修改。

系统配置编辑弹窗最大宽度为 1040px，仅表单类型将基础信息与动态配置表单拆分为两个 Tab，其他类型隐藏页签栏并直接展示编辑表单；编辑已有表单配置时默认打开配置表单。字段标签置顶、正文独立滚动，保存时统一校验并切换到错误所在 Tab。动态字段继续由 `registerRuntimeConfig` 注册定义：`component` 指定密码、数字、树选择等现有 ProForm 控件，`props`、`options`、`rules`、`visible` 控制交互和校验；`colSpan: 24` 可让长路径等字段占满整行，`rowBreakBefore` 控制换行，默认双列、窄屏单列。服务器路径使用文本输入，真实目录选择需业务模块提供服务器接口，不能用本机文件选择器替代。

国际化入口使用 `base_language` 中启用的非主语言。仅启用主语言时，列表显示普通文本，菜单表单保留说明入口。语言选项失败时基本列表和表单仍可使用，翻译入口提示原因。空译文以源文作为输入提示，主表单只提交改动的译文，清空已有译文后显示实时源文。列表译文由对应资源的编辑权限控制保存。代码生成的表描述、左树标题及字段描述复用同一入口。

管理菜单树返回主语言标题及独立译文，管理端按当前语言选取标题。导航菜单由后端继续按请求语言返回。

构建日志使用 Turbo 普通文本界面，按任务分组输出并关闭颜色，适用于终端和 IDE 控制台。仓库统一构建入口会显示各平台的开始与完成阶段。

API 和组件自动导入声明统一通过 `pnpm generate:auto-import-types` 或 `make -C .. types-admin` 生成。生成器扫描宿主、core 和业务模块的 Vue 模板，使用组件解析器输出 `packages/core/types/generated/components.d.ts`；开发和生产构建不再改写此文件。新增自动导入组件后先运行该命令，再执行类型检查或构建。

### 工作流脚本

流程定义新增和编辑时按「基本信息 → 申请表单 → 流程设计」三步填写。前两步校验通过后可继续，流程设计页保存时会校验全部步骤并定位错误。查看时可在只读抽屉中自由切换这三个标签页，点击节点或连线即可查看属性。

申请表单通过可视化组件配置单行文本、多行文本、数字、日期和下拉选择字段，支持字段标识、显示标签、必填、选项和顺序调整，右侧实时预览申请人看到的内容；保存时将字段配置自动序列化为后端 `form_schema` JSON，生成的结构可展开查看。选中开始节点配置提交校验，结束节点配置通过/驳回/撤回脚本；脚本节点执行变量计算，审批节点可选择静态审批人或动态脚本（两者互斥）。脚本选择器通过工作流专用接口分页加载共享脚本库中已启用且可硬中断的 JavaScript 脚本，不返回源码；专用试运行接口只接受已保存脚本 ID 和统一 JSON 上下文，不授予任意源码执行权限。输入包含 form、variables、workflow、node、idempotency_key；提交校验返回 allowed/message/variables，节点返回 variables，审批人返回 user_ids，终态脚本返回 variables/actions。支持试运行；试运行不会推进审批实例。

发布后的脚本由服务端固定版本快照。审批详情分为申请内容、流程进度、流程变量和脚本执行记录四个标签页，流程图使用实例快照。审批详情切换标签页时保持弹窗尺寸，流程图、变量预览和执行记录随可用空间伸缩。脚本执行记录展示阶段、尝试次数和下次重试时间。展开记录可查看格式化后的输入和输出 JSON，窄屏时分上下两栏，错误提示仅在有错误信息时显示。获授权的申请人、参与者或管理员可重试失败记录，重试后在当前标签页刷新详情，并同步刷新列表。租户和参与权限由服务端校验。

启动恢复使用执行记录的 `START` 阶段（`script_id=0`），不执行脚本，也不写共享脚本日志。无 `OnCreated` 或已持久化确认关联的启动中断可由分钟扫描恢复。有 `OnCreated` 时宿主必须注册 `RegisterBindingVerifier`，扫描对未确认关联先读取宿主持久化绑定：返回 true 才恢复；返回 false 或错误时将 START 记录设为 FAILED 并退避，实例保留 PENDING，不推进流程、不执行副作用。人工重试同样必须核验；不能仅因确认未落库或超时关闭申请，因为宿主可能已经提交关联。只有 `OnCreated` 明确返回错误才中止未推进申请，且不触发业务动作。

问数历史收进智能问数左栏，支持搜索和恢复结果；预览、卡片和仪表盘执行继续留痕但不混入自然语言历史。`/bi/dashboard/:id` 与 `/reports/dashboard/{id}` 共用仪表盘展示页；菜单配置在仪表盘管理页只填写标题、图标和放置目录，其他路由字段自动设置，设计器与展示页不再独立占用侧栏菜单。

智能问数输入框复用 System 的 `AiModelSelector`，展示已启用供应商及模型，默认恢复 AI 助手共用的本地选择，缓存失效时使用首个可用模型。提交时携带供应商 ID 和模型名，后端按该选择生成查询计划；从 AI 对话调用问数工具时沿用本轮对话的模型。

AI 对话和 BI 智能问数的普通快捷提问会先将标题加入当前会话草稿，可补充文字后发送，也可只发送标题。输入区与用户消息的「提示词详情」默认收起，点击可展开或收起。

AI 对话支持写操作人工确认卡片，详情见 System 模块 README。

审批或回复终态到达后立即释放旧流的发送状态，审批按钮无需等待连接关闭；旧流的晚到事件不会结束后续请求。附件批量选择按文件 UID 判断最后一项，兼容 Vue 响应式文件列表，每批只发起一次上传。生成文件预览补齐浏览器地址，鉴权下载仍传原始系统文件路径，与文件工作区保持一致。

### AI 执行进度恢复

管理端会按账号和标签页记住上次打开的对话与工作区面板，对话恢复以服务端返回的当前账号会话列表为准。AI 对话刷新或断流后可按服务端消息ID只读补读当前运行的活动与终态；事件按运行编号、无损游标去重，不重新发送提示词或执行工具。 补读拿到服务端终态后立即结束恢复，保留已读取的活动。开发代理会将上游 SSE 提前断开传递给浏览器。后端需注册 `ai_message_event` 模型并授予当前入口 `ListAiMessageEvent` 权限。早期断流尚无消息ID时请刷新会话核实；取消/超时不保证撤回已发出的外部操作，业务结果未知时不要盲目重试。

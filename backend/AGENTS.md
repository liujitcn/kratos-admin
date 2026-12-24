# Codex 规则（backend）

## 交付顺序
- 完整流程见 [服务接入指南](../docs/服务接入指南.md)，新增业务前必须先读。
- 需要新表时，先按 `configs/data.yaml` 确认连接并把表结构建到开发库，再执行 `make gorm-gen`；随后按“Proto 契约 → `make gen` → service/biz → 前端 → 对应的已有迁移脚本”的顺序完成。
- 本次任务全部改动完成后统一执行生成与测试：至少运行 `go test ./...`；检查 `README.md` 后再按仓库流程提交。不要在中间反复执行全量生成和测试。
- 关键业务规则和安全边界允许编写小而稳定的 `_test.go` 回归测试；临时测试用完即删。

## 模块与契约对应
- Proto 是 HTTP、gRPC、校验和前端类型的唯一契约源。`api/proto/<module>/v1` 对应 `internal/service/<module>/v1`；Biz 去掉版本目录，对应 `internal/biz/<module>`，例如 `system/admin/v1` 对应 `service/system/admin/v1` 和 `biz/system/admin`。
- 每个 Proto `service XxxService` 必须有且只有一个手写 `XxxService` 实现，文件名为 `<name>_service.go`，构造函数为 `NewXxxService`，并嵌入生成的 `UnimplementedXxxServiceServer`。Service 目录中的 `*Service` 不得脱离对应 Proto 另行创建；`*_http.pb.go` 等生成文件和传输辅助函数不属于手写 Service。
- Service 只负责请求/响应适配、调用对应 Case、日志和错误兜底；事务、租户、权限、状态和业务规则放在 Biz，数据库访问限制在 data。

## Biz 根目录与 Case 拆分
- `internal/biz/<module>` 根目录的业务代码只允许两类 Case。主 Case 与 Proto `XxxService` 一一对应，基础数据 Case 与单张表及其生成的 Repository 一一对应，供多个业务复用。`init.go` 只负责依赖注册。
- 主 Case 将服务名的 `Service` 后缀替换为 `Case`，例如 `BaseUserService` 对应的 `BaseUserCase` 统一写在 `system/admin/base_user.go`。对外注册和 Wire 只暴露 Proto 对应的主 Service/Case。
- **一个 Case 只允许一个实现文件。** 修改前在当前 Go 包定位 `type XxxCase struct` 所在文件。构造函数、业务逻辑、专用辅助函数及所有以 `XxxCase` 或 `*XxxCase` 为接收者的公开、私有方法都写在该文件。
- 扩展已有 Case 时，禁止在同包另建文件或向历史拆分文件追加方法。修改散落在其他文件中的方法时，将该方法移回定义文件。交付前按接收者逐一核对本次新增或修改的方法。
- `AiPluginCase` 定义在 `ai_plugin.go`，`func (c *AiPluginCase) SyncBuiltinTools(...)` 只能写在此文件，禁止写到 `ai_plugin_pool.go`、`ai_plugin_tool.go` 等同包文件。
- 确需拆分时，按业务职责创建或复用子目录，将独立逻辑提取为 Go 子包中的函数或独立类型，由原 Case 调用。原 Case 的方法仍留在定义文件，禁止在根目录平铺辅助文件。
- 同一 Case 的回归测试只放在对应的 `<name>_test.go`。例如 `AiPluginCase` 的测试统一写在 `ai_plugin_test.go`，禁止按功能另建 `ai_plugin_tool_test.go`，也不能在测试文件中给原 Case 增加方法。

## 数据库迁移脚本
- 修改前核对 `backend/internal/const/project.go` 中的 `Version` 和 `backend/migration/assets` 下的实际目录。优先使用已有的初始化脚本（当前为 `v0.0.1`），不得根据应用版本自动创建迁移目录。
- 按业务用途和数据源选择原始脚本。新增 SQL 按执行依赖顺序追加到文件末尾，先写被依赖的数据，再写引用它的数据。不得重排已有语句，不得新增迁移文件。没有对应脚本时先向用户确认。
- 默认数据、菜单、按钮和 `base_api` 权限使用已有的 `default_data.up.sql`，专项数据沿用原脚本，保持可重复执行。国际化译文使用已有的 `i18n.<locale>.up.sql`，各语言的翻译目标和追加顺序必须一致。使用 `I18N_MIGRATION_VERSION` 时指定实际迁移目录的版本。
- `default_data.up.sql` 和 `i18n.<locale>.up.sql` 只用于新环境初始化：记录必须使用幂等的单条 `INSERT`，每条 SQL 占一行；除 MySQL 会话级 `SET` 外，不得写 `UPDATE`、`DELETE` 或 `TRUNCATE`。兼容已初始化数据库的修改只能追加到已有的 `default_data_update.up.sql`；该脚本只能更新 kratos-admin 提供的初始化数据，不得更新当前项目自身业务数据或脚本自身。更新语句按表名词典序分块，每个表组保留一行中文注释，且一条 SQL 占一行。
- `default_data.up.sql` 按表名词典序分组，同一表内固定 ID 升序排列，每个表组保留一行中文注释；`i18n.<locale>.up.sql` 按 `target_key` 表名前缀分块，相同 `target_key` 连续、`target_id` 升序，每个分块保留一行中文注释。MySQL/PostgreSQL 对应脚本保持相同的数据、分组和顺序。
- 通用迁移在 `mysql` 和 `postgres` 下均有对应脚本时，按各自方言同步追加，保持表结构、初始化数据、菜单权限、国际化内容和执行顺序一致。缺少对应脚本时不得自行补建。
- 每批追加的记录按表分组，并在各组内按 `id` 升序排列。`base_config` 的 ID 统一使用 `1000-1999`：site 1 使用 `1000-1099`、site 2 使用 `1100-1199`、site 3 使用 `1200-1299`，配置项之间按十位预留空间；`base_dict` 的 ID 统一使用 `1000-1999`，按配置 `code` 字典序排列，每个配置按十位预留空间；`base_dict_item` 使用 `dict_id * 10 + 序号`。`base_menu` 使用固定 8 位 `AA BB CC DD` 编码，每级两位，同一父级子节点使用 `01-99`；根节点固定为首页 `10000000`、租户管理 `20000000`、用户管理 `30000000`、AI助手 `90000000`、BI分析 `91000000`、系统管理 `97000000`、Demo演示 `98000000`、移动端 `99000000`，并按 ID 顺序维护菜单。调整菜单 ID 时必须同步 `parent_id`、角色 `menus` 以及多语言数据的 `target_id`。
- 迁移目录说明统一维护在版本根目录的 `README.md`，不再按数据库方言拆分 README；已执行过该迁移版本的存量数据库不会因修改初始化脚本自动重放，验证应使用全新数据库或按开发环境流程重建。

## 生成与注释
- `api/gen`、`internal/data/gen`、OpenAPI、前端 `src/rpc` 和 Wire 文件均为生成产物，禁止手改或手工添加；统一使用 `make gen`、`make gorm-gen`、`make wire` 及对应模块命令生成。
- 人工注释统一中文；每个新增或修改的方法必须补充中文方法注释。
- Go 源文件禁止新增 `// Package ...` 包级注释。
- Proto 每个 `message` 必须有中文注释；字段使用中文尾注释（如 `];  // 数量`），并同步 `(gnostic.openapi.v3.property).description`，语义一致，不在字段上方重复写同义注释。

## Biz 与代码约束
- 所有 Case 必须匿名嵌入 `*biz.BaseCase`，由构造函数通过 `baseCase *biz.BaseCase` 注入并初始化；除当前 Case 的主 Repo 外，其他 Repo 必须具名字段，例如 `baseUserRepo *data.BaseUserRepo`。
- DTO、VO、查询结果承载结构、聚合分组键等数据承载类型统一放对应模块 `dto` 目录，禁止定义在 Case 文件中。
- DTO 与 models 转换优先使用 `mapper` 包工具方法，不在业务代码写冗余类型转换。
- 优先复用 `kratos-kit`、`go-utils`、`gorm-kit` 及其子模块的已有能力；新增本地实现前必须先检查这三个库，确认无合适方案且现有能力明显不适用时才允许新增，并保持风格一致。

## 数据库查询
- 查询条件先 `Query(ctx)` 取查询对象，再用 `[]repo.QueryOption` 收敛，按需 `append` 后以 `opts...` 传入 `List/Page/Find`；方法内只有一个查询对象时变量名直接用 `query`、`opts`。
- 禁止手写运行时 SQL（`.Raw`、`db.Exec`、`gorm.Expr`、`NewUnsafeFieldRaw`、字符串式 `Where/Select/Joins/Order/Table` 等，由 `make lint` 的 forbidigo 强制）；聚合使用 gorm/gen 类型化能力。
- 复杂查询拆成“查主表编号或明细 → `IN` 查关联 → Go 侧去重、合并、分组、排序、计算”；JSON 字段筛选默认 Go 侧解析，确需数据库 JSON 函数时在代码附近说明原因。
- 确有数据库特性无法用 gorm/gen 表达时，先说明原因、影响范围和参数安全策略，封装到极小范围并加 `//nolint:forbidigo` 说明。

## 错误处理
- 顶层 `reason` 只用冻结集合：`INVALID_ARGUMENT / UNAUTHENTICATED / PERMISSION_DENIED / RESOURCE_NOT_FOUND / CONFLICT / RATE_LIMITED / INTERNAL_ERROR`；新增原因须经用户确认，并同步 Core Proto、errorsx、国际化资源和测试。
- 对外业务错误用 `github.com/liujitcn/kratos-core/errorsx` 构造；repo 层返回原始错误，biz 层负责分类与 `message/metadata/cause`，service 层记录方法错误并以 `errorsx.WrapInternal(err, "xxx失败")` 兜底。场景映射、errorsx 方法和 metadata 键见 [服务接入指南](../docs/服务接入指南.md)。

## 数据库与 Proto 命名
- 表名、字段名全小写下划线，使用有意义的英文名词，同一概念命名一致；唯一索引使用 `unique_表名`，普通索引使用 `idx_表名_字段1_字段2`，GORM tag 同样遵守。
- package 带版本号并与目录对齐（`system.admin.v1`、`shop.app.v1` 等）；Go import 使用真实包名别名，TS import 带 `/v1/` 层级。
- HTTP 路径遵循 RESTful，格式 `/api/v1/{terminal}/{module}/{resource}`；路径修改时同步更新 Proto、权限脚本和前端请求。
- service、message、field、enum 和 HTTP 路径按当前契约直接修改，不保留旧接口兼容路径；每次契约修改都同步所有调用方、数据库初始化数据、权限脚本和生成产物。`additional_bindings`、`allow_alias` 等兼容手段需有明确协议语义，未经确认不使用。
- 字段与命名细则见 [接口参数校验设计](../docs/接口参数校验设计.md)，新增或修改 Proto 字段前必须先读。
- Proto 的 `google.api.http`、对应迁移脚本中的 `base_api.path`、前端请求地址三处必须一致。
- 枚举归属按实际调用方决定：单文件使用的 enum 放在该文件；同 package 跨文件且不属于单一业务核心的共享类型放 `common.proto`；同时被 `system.admin.v1` 和 `system.app.v1` 使用的 enum 才放更上层 shared enum 文件。Proto 不支持在 service 体内声明 enum，不得改成非法嵌套结构。

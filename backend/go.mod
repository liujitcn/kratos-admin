module github.com/liujitcn/kratos-admin/backend

go 1.27.3

// Tcl v1.15.3 的 Linux 代码依赖旧版 Xioctl 和 Xpthread_join 签名，使用它声明的 libc 版本。
replace modernc.org/libc v1.83.0 => modernc.org/libc v1.22.6

require (
	buf.build/go/protovalidate v1.4.1
	github.com/cloudwego/eino v0.9.23
	github.com/cloudwego/eino-ext/components/model/agenticopenai v0.2.5
	github.com/dop251/goja v0.0.0-20261203221755-2444fb574d84
	github.com/eino-contrib/jsonschema v1.0.3
	github.com/expr-lang/expr v1.18.1
	github.com/go-kratos/kratos/v3 v3.0.0
	github.com/go-sql-driver/mysql v1.11.0
	github.com/go-webauthn/webauthn v0.18.2
	github.com/google/jsonschema-go v0.4.3
	github.com/google/uuid v1.6.0
	github.com/google/wire v0.7.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/klauspost/compress v1.20.5
	github.com/lib/pq v1.12.3
	github.com/liujitcn/go-scripts v0.0.5
	github.com/liujitcn/go-scripts/cel v0.0.3
	github.com/liujitcn/go-scripts/expr v0.0.3
	github.com/liujitcn/go-scripts/gpython v0.0.3
	github.com/liujitcn/go-scripts/javascript v0.0.3
	github.com/liujitcn/go-scripts/lua v0.0.4
	github.com/liujitcn/go-scripts/starlark v0.0.3
	github.com/liujitcn/go-scripts/tcl v0.0.5
	github.com/liujitcn/go-scripts/wazero v0.0.3
	github.com/liujitcn/go-scripts/yaegi v0.0.3
	github.com/liujitcn/go-utils v0.0.45
	github.com/liujitcn/go-utils/crypto v0.0.20
	github.com/liujitcn/go-utils/http v0.0.10
	github.com/liujitcn/go-utils/translator v0.0.8
	github.com/liujitcn/gorm-kit v0.0.42
	github.com/liujitcn/kratos-admin/backend/api v0.1.29
	github.com/liujitcn/kratos-core v0.0.58
	github.com/liujitcn/kratos-core/api v0.0.8
	github.com/liujitcn/kratos-kit v0.1.2
	github.com/liujitcn/kratos-kit/ai/eino v0.0.20
	github.com/liujitcn/kratos-kit/ai/model v0.0.14
	github.com/liujitcn/kratos-kit/api v0.0.44
	github.com/liujitcn/kratos-kit/auth v0.0.37
	github.com/liujitcn/kratos-kit/auth/authn v0.0.29
	github.com/liujitcn/kratos-kit/auth/authz v0.0.28
	github.com/liujitcn/kratos-kit/auth/authz/engine/casbin v0.0.27
	github.com/liujitcn/kratos-kit/bootstrap v0.0.42
	github.com/liujitcn/kratos-kit/broker v0.0.17
	github.com/liujitcn/kratos-kit/cache v0.0.31
	github.com/liujitcn/kratos-kit/captcha v0.0.28
	github.com/liujitcn/kratos-kit/config v0.0.45
	github.com/liujitcn/kratos-kit/database/gorm v0.0.61
	github.com/liujitcn/kratos-kit/database/gorm/driver v0.0.25
	github.com/liujitcn/kratos-kit/database/gorm/driver/mysql v0.0.31
	github.com/liujitcn/kratos-kit/database/gorm/driver/postgres v0.0.27
	github.com/liujitcn/kratos-kit/database/gorm/migration v0.0.23
	github.com/liujitcn/kratos-kit/locker v0.0.27
	github.com/liujitcn/kratos-kit/logger/zap v0.0.25
	github.com/liujitcn/kratos-kit/notify v0.0.9
	github.com/liujitcn/kratos-kit/oauth v0.0.19
	github.com/liujitcn/kratos-kit/oss v0.0.27
	github.com/liujitcn/kratos-kit/pprof v0.0.22
	github.com/liujitcn/kratos-kit/queue v0.0.40
	github.com/liujitcn/kratos-kit/redact v0.0.21
	github.com/liujitcn/kratos-kit/registry/consul v0.0.14
	github.com/liujitcn/kratos-kit/secretcrypto v0.0.8
	github.com/liujitcn/kratos-kit/translator v0.0.14
	github.com/liujitcn/kratos-kit/transport v0.0.33
	github.com/liujitcn/kratos-kit/transport/cron v0.0.23
	github.com/liujitcn/kratos-kit/transport/mcp v0.0.23
	github.com/liujitcn/kratos-kit/transport/mqtt v0.0.4
	github.com/liujitcn/kratos-kit/transport/queue v0.0.12
	github.com/liujitcn/kratos-kit/transport/sse v0.0.21
	github.com/liujitcn/kratos-kit/utils v0.0.30
	github.com/mark3labs/mcp-go v1.8.0
	github.com/meguminnnnnnnnn/go-openai v0.1.6
	github.com/microcosm-cc/bluemonday v1.0.27
	github.com/modelcontextprotocol/go-sdk v1.9.1
	github.com/openai/openai-go/v3 v3.50.0
	github.com/pquerna/otp v1.5.0
	github.com/redis/go-redis/v9 v9.24.1
	github.com/sashabaranov/go-openai v1.44.0
	github.com/shirou/gopsutil/v4 v4.26.11
	github.com/tjfoc/gmsm v1.4.1
	golang.org/x/mod v0.43.0
	golang.org/x/oauth2 v0.38.0
	golang.org/x/sys v0.50.0
	golang.org/x/text v0.44.0
	google.golang.org/genproto/googleapis/api v0.0.0-20261202194610-22e8acf14972
	google.golang.org/grpc v1.87.0-dev
	google.golang.org/protobuf v1.36.12
	gorm.io/datatypes v1.2.7
	gorm.io/driver/mysql v1.6.0
	gorm.io/driver/postgres v1.6.3
	gorm.io/driver/sqlite v1.6.0
	gorm.io/gen v0.3.29
	gorm.io/gorm v1.31.2
	gorm.io/plugin/dbresolver v1.6.2
	gorm.io/plugin/soft_delete v1.2.1
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20261204210525-474a40234d2e.2 // indirect
	cel.dev/cel-go v0.33.4 // indirect
	cel.dev/expr v0.26.0 // indirect
	cloud.google.com/go v0.123.0 // indirect
	cloud.google.com/go/auth v0.24.5 // indirect
	cloud.google.com/go/auth/oauth2adapt v0.3.1 // indirect
	cloud.google.com/go/compute/metadata v0.10.0 // indirect
	cloud.google.com/go/iam v1.15.1 // indirect
	cloud.google.com/go/longrunning v1.5.0 // indirect
	cloud.google.com/go/secretmanager v1.25.0 // indirect
	cloud.google.com/go/translate v1.20.2 // indirect
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/azcore v1.24.1 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/azidentity v1.15.0 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/internal v1.13.1 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azsecrets v1.5.1 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/internal v1.2.0 // indirect
	github.com/AzureAD/microsoft-authentication-library-for-go v1.10.1 // indirect
	github.com/ClickHouse/ch-go v0.76.0 // indirect
	github.com/ClickHouse/clickhouse-go/v2 v2.52.0 // indirect
	github.com/alibabacloud-go/alibabacloud-gateway-spi v0.0.5 // indirect
	github.com/alibabacloud-go/alimt-20190107 v1.0.0 // indirect
	github.com/alibabacloud-go/darabonba-openapi/v2 v2.2.6 // indirect
	github.com/alibabacloud-go/debug v1.0.1 // indirect
	github.com/alibabacloud-go/dysmsapi-20170525/v5 v5.6.0 // indirect
	github.com/alibabacloud-go/endpoint-util v1.1.1 // indirect
	github.com/alibabacloud-go/openapi-util v0.1.2 // indirect
	github.com/alibabacloud-go/tea v1.5.4 // indirect
	github.com/alibabacloud-go/tea-utils/v2 v2.0.10 // indirect
	github.com/aliyun/aliyun-oss-go-sdk v3.0.2+incompatible // indirect
	github.com/aliyun/credentials-go v1.4.14 // indirect
	github.com/andybalholm/brotli v1.3.0 // indirect
	github.com/antlr4-go/antlr/v4 v4.13.1 // indirect
	github.com/aws/aws-sdk-go v1.55.8 // indirect
	github.com/aws/aws-sdk-go-v2 v1.49.0 // indirect
	github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream v1.7.29 // indirect
	github.com/aws/aws-sdk-go-v2/config v1.33.27 // indirect
	github.com/aws/aws-sdk-go-v2/credentials v1.21.8 // indirect
	github.com/aws/aws-sdk-go-v2/feature/ec2/imds v1.20.12 // indirect
	github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager v0.6.3 // indirect
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.15 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.15 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.15 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.27 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/checksum v1.11.16 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.15 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/s3shared v1.20.15 // indirect
	github.com/aws/aws-sdk-go-v2/service/s3 v1.117.1 // indirect
	github.com/aws/aws-sdk-go-v2/service/secretsmanager v1.51.3 // indirect
	github.com/aws/aws-sdk-go-v2/service/signin v1.14.3 // indirect
	github.com/aws/aws-sdk-go-v2/service/sso v1.39.8 // indirect
	github.com/aws/aws-sdk-go-v2/service/ssooidc v1.44.8 // indirect
	github.com/aws/aws-sdk-go-v2/service/sts v1.55.0 // indirect
	github.com/aws/smithy-go v1.28.13 // indirect
	github.com/aymerick/douceur v0.2.0 // indirect
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.7 // indirect
	github.com/boombuler/barcode v1.1.1 // indirect
	github.com/bsm/redislock v0.10.0 // indirect
	github.com/buger/jsonparser v1.6.1 // indirect
	github.com/bytedance/gopkg v0.1.4 // indirect
	github.com/bytedance/sonic v1.16.0 // indirect
	github.com/bytedance/sonic/loader v0.5.3 // indirect
	github.com/casbin/casbin/v2 v2.135.0 // indirect
	github.com/casbin/govaluate v1.11.0 // indirect
	github.com/cbroglie/mustache v1.4.2 // indirect
	github.com/cenkalti/backoff/v4 v4.3.0 // indirect
	github.com/cenkalti/backoff/v7 v7.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/clbanning/mxj/v2 v2.7.0 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/cloudwego/base64x v0.1.7 // indirect
	github.com/cloudwego/eino-ext/libs/acl/openai v0.1.18-0.20260924031408-10df7cac3f6d // indirect
	github.com/davecgh/go-spew v1.1.2-0.20180830191138-d8f796af33cc // indirect
	github.com/dlclark/regexp2/v2 v2.14.0 // indirect
	github.com/dop251/goja_nodejs v0.0.0-20261204204235-85041cb04762 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/eclipse/paho.golang v0.24.0 // indirect
	github.com/emicklei/go-restful/v3 v3.14.0 // indirect
	github.com/evanphx/json-patch v5.9.11+incompatible // indirect
	github.com/fatih/color v1.19.0 // indirect
	github.com/felixge/httpsnoop v1.1.0 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/fxamacker/cbor/v2 v2.10.0 // indirect
	github.com/go-faster/city v1.0.1 // indirect
	github.com/go-faster/errors v0.8.0 // indirect
	github.com/go-jose/go-jose/v4 v4.1.9 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/go-openapi/jsonpointer v1.0.4 // indirect
	github.com/go-openapi/jsonreference v1.0.3 // indirect
	github.com/go-openapi/swag v0.29.3 // indirect
	github.com/go-openapi/swag/cmdutils v0.29.3 // indirect
	github.com/go-openapi/swag/conv v0.29.3 // indirect
	github.com/go-openapi/swag/fileutils v0.29.3 // indirect
	github.com/go-openapi/swag/jsonutils v0.29.3 // indirect
	github.com/go-openapi/swag/loading v0.29.3 // indirect
	github.com/go-openapi/swag/mangling v0.29.3 // indirect
	github.com/go-openapi/swag/netutils v0.29.3 // indirect
	github.com/go-openapi/swag/pools v0.29.3 // indirect
	github.com/go-openapi/swag/stringutils v0.29.3 // indirect
	github.com/go-openapi/swag/typeutils v0.29.3 // indirect
	github.com/go-openapi/swag/yamlutils v0.29.3 // indirect
	github.com/go-playground/form/v4 v4.5.1 // indirect
	github.com/go-python/gpython v0.2.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.4+incompatible // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/go-webauthn/x v0.4.1 // indirect
	github.com/goccy/go-json v0.12.0 // indirect
	github.com/golang-jwt/jwt/v5 v5.4.0 // indirect
	github.com/golang/freetype v0.0.0-20170609003504-e2365dfdc4a0 // indirect
	github.com/google/cel-go v0.31.0 // indirect
	github.com/google/gnostic v0.7.1 // indirect
	github.com/google/gnostic-models v0.7.2 // indirect
	github.com/google/go-tpm v0.9.8 // indirect
	github.com/google/pprof v0.0.0-20261207092506-5fc685c84086 // indirect
	github.com/google/s2a-go v0.1.11 // indirect
	github.com/google/subcommands v1.2.0 // indirect
	github.com/googleapis/enterprise-certificate-proxy v0.3.26 // indirect
	github.com/googleapis/gax-go/v2 v2.27.1 // indirect
	github.com/goph/emperror v0.17.2 // indirect
	github.com/gorhill/cronexpr v0.0.0-20180427100037-88b0669f7d75 // indirect
	github.com/gorilla/css v1.0.1 // indirect
	github.com/gorilla/handlers v1.5.2 // indirect
	github.com/gorilla/mux v1.8.1 // indirect
	github.com/gorilla/websocket v1.5.4-0.20250319132907-e064f32e3674 // indirect
	github.com/grafana/pyroscope-go v1.5.0 // indirect
	github.com/grafana/pyroscope-go/godeltaprof v0.1.12 // indirect
	github.com/grpc-ecosystem/go-grpc-middleware v1.4.0 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.34.0 // indirect
	github.com/hashicorp/consul/api v1.35.1 // indirect
	github.com/hashicorp/errwrap v1.1.0 // indirect
	github.com/hashicorp/go-cleanhttp v0.5.2 // indirect
	github.com/hashicorp/go-hclog v1.6.3 // indirect
	github.com/hashicorp/go-immutable-radix v1.3.1 // indirect
	github.com/hashicorp/go-metrics v0.7.0 // indirect
	github.com/hashicorp/go-multierror v1.1.1 // indirect
	github.com/hashicorp/go-retryablehttp v0.7.8 // indirect
	github.com/hashicorp/go-rootcerts v1.1.0 // indirect
	github.com/hashicorp/go-secure-stdlib/parseutil v0.2.0 // indirect
	github.com/hashicorp/go-secure-stdlib/strutil v0.1.2 // indirect
	github.com/hashicorp/go-sockaddr v1.0.7 // indirect
	github.com/hashicorp/go-version v1.9.0 // indirect
	github.com/hashicorp/golang-lru v1.0.2 // indirect
	github.com/hashicorp/hcl v1.0.1-vault-7 // indirect
	github.com/hashicorp/serf v0.11.0 // indirect
	github.com/hashicorp/vault/api v1.23.0 // indirect
	github.com/huaweicloud/huaweicloud-sdk-go-v3 v0.1.226 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/jinzhu/copier v0.4.0 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/jlaffaye/ftp v0.2.4 // indirect
	github.com/jmespath/go-jmespath v0.4.0 // indirect
	github.com/json-iterator/go v1.1.13-0.20220915233716-71ac16282d12 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/klauspost/crc32 v1.3.0 // indirect
	github.com/kylelemons/godebug v1.1.0 // indirect
	github.com/liujitcn/go-utils/geoip v0.0.8 // indirect
	github.com/liujitcn/go-utils/translator/alibaba v0.0.8 // indirect
	github.com/liujitcn/go-utils/translator/baidu v0.0.8 // indirect
	github.com/liujitcn/go-utils/translator/google v0.0.8 // indirect
	github.com/liujitcn/go-utils/translator/volc v0.0.7 // indirect
	github.com/liujitcn/kratos-kit/auth/authn/engine/jwt v0.0.25 // indirect
	github.com/liujitcn/kratos-kit/auth/authn/middleware v0.0.26 // indirect
	github.com/liujitcn/kratos-kit/auth/authz/middleware v0.0.25 // indirect
	github.com/liujitcn/kratos-kit/broker/mqtt v0.0.4 // indirect
	github.com/liujitcn/kratos-kit/key v0.0.13 // indirect
	github.com/liujitcn/kratos-kit/logger v0.0.39 // indirect
	github.com/liujitcn/kratos-kit/oss/s3 v0.0.7 // indirect
	github.com/liujitcn/kratos-kit/queue/redisqueue v0.0.21 // indirect
	github.com/liujitcn/kratos-kit/registry v0.0.28 // indirect
	github.com/liujitcn/kratos-kit/server/grpc v0.0.14 // indirect
	github.com/liujitcn/kratos-kit/server/http v0.0.15 // indirect
	github.com/liujitcn/kratos-kit/server/mcp v0.0.13 // indirect
	github.com/liujitcn/kratos-kit/server/sse v0.0.12 // indirect
	github.com/liujitcn/kratos-kit/swagger-ui v0.0.20 // indirect
	github.com/liujitcn/kratos-kit/tracer v0.0.25 // indirect
	github.com/liujitcn/kratos-kit/tracing v0.0.17 // indirect
	github.com/liujitcn/kratos-kit/transport/hptimer v0.0.13 // indirect
	github.com/liujitcn/kratos-kit/transport/keepalive v0.0.21 // indirect
	github.com/lufia/plan9stats v0.0.0-20261101121723-be84dd9509a0 // indirect
	github.com/mailru/easyjson v0.9.2 // indirect
	github.com/mattn/go-colorable v0.1.16 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/mattn/go-runewidth v0.0.31 // indirect
	github.com/mattn/go-sqlite3 v1.14.53 // indirect
	github.com/minio/crc64nvme v1.1.1 // indirect
	github.com/minio/md5-simd v1.1.2 // indirect
	github.com/minio/minio-go/v7 v7.4.1 // indirect
	github.com/mitchellh/go-homedir v1.1.0 // indirect
	github.com/mitchellh/mapstructure v1.5.0 // indirect
	github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd // indirect
	github.com/modern-go/reflect2 v1.0.3-0.20250322232337-35a7c28c31ee // indirect
	github.com/mojocn/base64Captcha v1.3.8 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/mvrilo/go-redoc v0.1.5 // indirect
	github.com/ncruces/go-strftime v1.2.0 // indirect
	github.com/nicksnyder/go-i18n/v2 v2.7.0 // indirect
	github.com/nikolalohinski/gonja v1.5.3 // indirect
	github.com/olekukonko/cat v0.0.0-20250911104152-50322a0618f6 // indirect
	github.com/olekukonko/errors v1.3.0 // indirect
	github.com/olekukonko/ll v0.1.9 // indirect
	github.com/olekukonko/tablewriter v1.1.5 // indirect
	github.com/openzipkin/zipkin-go v0.4.3 // indirect
	github.com/pandatix/go-abnf v0.5.5 // indirect
	github.com/paulmach/orb v0.14.0 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/philhofer/fwd v1.2.1 // indirect
	github.com/pierrec/lz4/v4 v4.1.35 // indirect
	github.com/pkg/browser v0.0.0-20240102092130-5ac0b6a4141c // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/power-devops/perfstat v0.0.0-20260916203055-22a1a467d9f0 // indirect
	github.com/prometheus/client_golang v1.25.0 // indirect
	github.com/prometheus/client_model v0.6.3 // indirect
	github.com/prometheus/common v0.74.0 // indirect
	github.com/prometheus/procfs v0.23.0 // indirect
	github.com/redis/go-redis/extra/rediscmd/v9 v9.24.1 // indirect
	github.com/redis/go-redis/extra/redisotel/v9 v9.24.1 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/rs/xid v1.6.0 // indirect
	github.com/ryanuber/go-glob v1.0.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/shopspring/decimal v1.6.0 // indirect
	github.com/sirupsen/logrus v1.10.2 // indirect
	github.com/slongfield/pyfmt v0.0.0-20220222012616-ea85ff4c361f // indirect
	github.com/spf13/cast v1.10.0 // indirect
	github.com/spf13/cobra v1.10.2 // indirect
	github.com/spf13/pflag v1.1.0 // indirect
	github.com/swaggest/swgui v1.8.9 // indirect
	github.com/technoweenie/multipartstreamer v1.0.1 // indirect
	github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common v1.3.229 // indirect
	github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/sms v1.3.222 // indirect
	github.com/tengattack/gluacrypto v0.0.0-20240324200146-54b58c95c255 // indirect
	github.com/tetratelabs/wazero v1.12.0 // indirect
	github.com/tidwall/gjson v1.21.3 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.3.1 // indirect
	github.com/tidwall/sjson v1.2.12 // indirect
	github.com/tinylib/msgp v1.6.5 // indirect
	github.com/tklauser/go-sysconf v0.4.0 // indirect
	github.com/tklauser/numcpus v0.12.0 // indirect
	github.com/traefik/yaegi v0.16.3 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	github.com/vadv/gopher-lua-libs v0.8.0 // indirect
	github.com/vearutop/statigz v1.5.0 // indirect
	github.com/volcengine/volc-sdk-golang v1.0.261 // indirect
	github.com/wenlng/go-captcha-assets v1.0.7 // indirect
	github.com/wenlng/go-captcha/v2 v2.0.5 // indirect
	github.com/wk8/go-ordered-map/v2 v2.1.8 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	github.com/yargevad/filepathx v1.0.0 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yuin/gluamapper v0.0.0-20150323120927-d836955830e7 // indirect
	github.com/yuin/gopher-lua v1.1.2 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	github.com/zeebo/xxh3 v1.2.0 // indirect
	go.mongodb.org/mongo-driver v1.17.10 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc v0.73.0 // indirect
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.73.0 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/zipkin v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	go.opentelemetry.io/proto/otlp v1.11.1 // indirect
	go.starlark.net v0.0.0-20261204002516-d911e04ae551 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	go.uber.org/zap v1.28.0 // indirect
	go.yaml.in/yaml/v2 v2.4.5 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/arch v0.33.0 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/exp v0.0.0-20261206190424-7640f1e0f9bf // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/tools v0.53.1-0.20261126161324-9b1bd87ef490 // indirect
	google.golang.org/api v0.317.0 // indirect
	google.golang.org/genproto v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261202194610-22e8acf14972 // indirect
	gopkg.in/cenkalti/backoff.v1 v1.1.0 // indirect
	gopkg.in/evanphx/json-patch.v4 v4.13.0 // indirect
	gopkg.in/inf.v0 v0.9.1 // indirect
	gopkg.in/ini.v1 v1.68.0 // indirect
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect
	gopkg.in/xmlpath.v2 v2.0.0-20150820204837-860cbeca3ebc // indirect
	gopkg.in/yaml.v2 v2.4.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	gorm.io/driver/clickhouse v0.7.0 // indirect
	gorm.io/hints v1.1.2 // indirect
	gorm.io/plugin/opentelemetry v0.1.16 // indirect
	gorm.io/plugin/prometheus v0.1.0 // indirect
	k8s.io/api v0.37.3 // indirect
	k8s.io/apimachinery v0.37.3 // indirect
	k8s.io/client-go v0.37.3 // indirect
	k8s.io/klog/v2 v2.140.0 // indirect
	k8s.io/kube-openapi v0.0.0-20260721132016-d427ff9ee9ad // indirect
	k8s.io/utils v0.0.0-20261203222508-229abab9d2c4 // indirect
	layeh.com/gopher-luar v1.0.11 // indirect
	modernc.org/httpfs v1.0.6 // indirect
	modernc.org/libc v1.83.0 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.13.1 // indirect
	modernc.org/tcl v1.15.3 // indirect
	modernc.org/z v1.7.4 // indirect
	sigs.k8s.io/json v0.0.0-20260909141634-11ed52e25bc5 // indirect
	sigs.k8s.io/randfill v1.0.0 // indirect
	sigs.k8s.io/structured-merge-diff/v6 v6.4.2 // indirect
	sigs.k8s.io/yaml v1.6.0 // indirect
)

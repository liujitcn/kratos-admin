import { spawnSync } from 'node:child_process'
import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import { scaffoldKratosApp } from '../src/index.mjs'
import { cliMessage } from '../src/messages.mjs'
import { workspaceMessage } from '../templates/workspace/scripts/locale-messages.mjs'

test('生成默认 system、本地模块和发布模块', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-uni-app-cli-'))
  const target = resolve(root, 'demo')
  scaffoldKratosApp(target, { modules: ['orders'], packages: ['@acme/pay'] })
  const bootstrap = readFileSync(resolve(target, 'apps/uni-app/pages/bootstrap/index.uvue'), 'utf8')
  assert.match(bootstrap, /decodeURIComponent\(options.route\) : ''/)
  const manifest = readFileSync(resolve(target, 'apps/uni-app/module-manifest.ts'), 'utf8')
  const main = readFileSync(resolve(target, 'apps/uni-app/main.ts'), 'utf8')
  const indexHtml = readFileSync(resolve(target, 'apps/uni-app/index.html'), 'utf8')
  const viteConfig = readFileSync(resolve(target, 'apps/uni-app/vite.config.ts'), 'utf8')
  const h5Env = readFileSync(resolve(target, '.env.development-h5'), 'utf8')
  const cliPackage = JSON.parse(
    readFileSync(resolve(import.meta.dirname, '../package.json'), 'utf8'),
  )
  const hostPackage = JSON.parse(readFileSync(resolve(target, 'apps/uni-app/package.json'), 'utf8'))
  const workspacePackage = JSON.parse(readFileSync(resolve(target, 'package.json'), 'utf8'))
  const modulePackage = JSON.parse(
    readFileSync(resolve(target, 'packages/modules/orders/package.json'), 'utf8'),
  )
  const productionEnv = readFileSync(resolve(target, '.env.production'), 'utf8')
  const appManifest = JSON.parse(readFileSync(resolve(target, 'apps/uni-app/manifest.json')))
  const theme = JSON.parse(readFileSync(resolve(target, 'apps/uni-app/theme.json')))
  const pages = JSON.parse(readFileSync(resolve(target, 'apps/uni-app/pages.json')))
  assert.equal(appManifest['mp-weixin'].darkmode, true)
  assert.ok(appManifest['uni-app-x'])
  assert.equal(appManifest['mp-weixin'].themeLocation, 'theme.json')
  assert.equal(appManifest['mp-weixin'].lazyCodeLoading, 'requiredComponents')
  for (const key of ['minified', 'minifyWXML', 'minifyWXSS']) {
    assert.equal(appManifest['mp-weixin'].setting[key], true)
  }
  assert.match(viteConfig, /plugins: \[createKratosUniPlugin\(\)\]/)
  assert.ok(theme.light && theme.dark)
  assert.equal(pages.darkmode, undefined)
  assert.match(manifest, /kratos-uni-app-system/)
  assert.match(manifest, /@local\/orders/)
  assert.match(manifest, /@acme\/pay/)
  assert.match(main, /import \{ createSSRApp \} from 'vue'/)
  assert.match(main, /registerKratosAppModules\(moduleManifest\)[\s\S]+export function createApp/)
  assert.match(main, /registerUserStoreExtension\(\{[\s\S]+onLogin: initializeAppNavigation/)
  assert.match(main, /bootstrapKratosApp\(\{\s*app: App,\s*createSSRApp,/)
  assert.match(viteConfig, /server: \{[\s\S]+port: Number\(env\.VITE_APP_PORT \|\| 5004\)/)
  assert.match(viteConfig, /resolveHttpsOptions/)
  assert.match(viteConfig, /viteMessage\('https_certificate_missing'/)
  assert.match(viteConfig, /https: httpsOptions/)
  assert.match(viteConfig, /apiProxyOptions/)
  assert.match(viteConfig, /\.\.\/\.\.\/certs\/dev-key\.pem/)
  assert.equal(hostPackage.dependencies['@liujitcn/kratos-uni-app-core'], `^${cliPackage.version}`)
  assert.equal(
    hostPackage.dependencies['@liujitcn/kratos-uni-app-system'],
    `^${cliPackage.version}`,
  )
  assert.equal(
    modulePackage.dependencies['@liujitcn/kratos-uni-app-core'],
    `^${cliPackage.version}`,
  )
  assert.equal(
    hostPackage.dependencies['@dcloudio/vite-plugin-uni'],
    '3.0.0-alpha-5030320261021002',
  )
  assert.equal(
    hostPackage.scripts['dev:h5'],
    'pnpm run prepare:x && UNI_INPUT_DIR=. uni --mode development-h5',
  )
  assert.equal(workspacePackage.packageManager, 'pnpm@10.33.4')
  assert.match(viteConfig, /VITE_APP_PORT/)
  assert.doesNotMatch(viteConfig, /kratosApp/)
  assert.equal(hostPackage.dependencies['@dcloudio/uni-uts-v1'], '3.0.0-alpha-5030320261021002')
  assert.ok(existsSync(resolve(target, 'packages/modules/orders/src/index.mjs')))
  assert.ok(existsSync(resolve(target, 'apps/uni-app/vite.config.ts')))
  assert.ok(existsSync(resolve(target, 'apps/uni-app/scripts/generate-pages.mjs')))
  assert.ok(existsSync(resolve(target, 'apps/uni-app/favicon.ico')))
  assert.match(indexHtml, /<link rel="icon" href="\.\/favicon\.ico">/)
  assert.ok(existsSync(resolve(target, 'apps/uni-app/main.ts')))
  assert.ok(existsSync(resolve(target, 'apps/uni-app/manifest.json')))
  assert.ok(existsSync(resolve(target, '.env.development-h5')))
  assert.match(h5Env, /VITE_APP_HTTPS=false/)
  assert.match(h5Env, /VITE_APP_HTTPS_KEY=\.\.\/\.\.\/certs\/dev-key\.pem/)
  assert.ok(existsSync(resolve(target, '.env.production-h5')))
  assert.doesNotMatch(productionEnv, /localhost/)
  const packageDirectories = ['', 'apps/uni-app', 'packages/modules/orders']
  for (const directory of packageDirectories) {
    const packagePath = resolve(target, directory, 'package.json')
    const readmePath = resolve(target, directory, 'README.md')
    assert.ok(existsSync(packagePath))
    assert.ok(existsSync(readmePath))
    const packageMetadata = JSON.parse(readFileSync(packagePath, 'utf8'))
    assert.equal(typeof packageMetadata.description, 'string')
    assert.ok(packageMetadata.description.length > 0)
  }
  const workspaceReadme = readFileSync(resolve(target, 'README.md'), 'utf8')
  const hostReadme = readFileSync(resolve(target, 'apps/uni-app/README.md'), 'utf8')
  const moduleReadme = readFileSync(resolve(target, 'packages/modules/orders/README.md'), 'utf8')
  assert.match(workspaceReadme, /# demo/)
  assert.match(hostReadme, /demo/)
  assert.match(moduleReadme, /@local\/orders/)
  assert.doesNotMatch(
    `${workspaceReadme}${hostReadme}${moduleReadme}`,
    /__PROJECT_NAME__|__MODULE_NAME__/,
  )
  assert.throws(() => scaffoldKratosApp(target), /already exists|目标目录已存在/)
  rmSync(root, { recursive: true, force: true })
})

test('CLI diagnostics follow KRATOS_ADMIN_LOCALE', () => {
  const previousLocale = process.env.KRATOS_ADMIN_LOCALE
  try {
    process.env.KRATOS_ADMIN_LOCALE = 'en-US'
    assert.equal(
      cliMessage('unknown_argument', { argument: '--invalid' }),
      'Unknown argument: --invalid',
    )
    assert.equal(
      workspaceMessage('export_target_missing', { name: 'sample', target: './missing.js' }),
      'sample export target does not exist: ./missing.js',
    )
    process.env.KRATOS_ADMIN_LOCALE = 'zh-CN'
    assert.equal(cliMessage('unknown_argument', { argument: '--invalid' }), '未知参数：--invalid')
    assert.equal(
      workspaceMessage('export_target_missing', { name: 'sample', target: './missing.js' }),
      'sample 导出目标不存在：./missing.js',
    )
  } finally {
    if (previousLocale === undefined) delete process.env.KRATOS_ADMIN_LOCALE
    else process.env.KRATOS_ADMIN_LOCALE = previousLocale
  }
})

test('generated README and environment hint follow the selected locale', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-uni-app-readme-locale-'))
  const previousLocale = process.env.KRATOS_ADMIN_LOCALE
  try {
    process.env.KRATOS_ADMIN_LOCALE = 'en-US'
    const english = resolve(root, 'english-app')
    scaffoldKratosApp(english, { modules: ['orders'] })
    const englishDocs = [
      readFileSync(resolve(english, 'README.md'), 'utf8'),
      readFileSync(resolve(english, 'apps/uni-app/README.md'), 'utf8'),
      readFileSync(resolve(english, 'packages/modules/orders/README.md'), 'utf8'),
      readFileSync(resolve(english, '.env.development-h5'), 'utf8'),
    ].join('\n')
    assert.match(englishDocs, /is an independent pnpm workspace/)
    assert.match(englishDocs, /When the backend uses HTTPS/)
    assert.doesNotMatch(englishDocs, /是由|私有 uni-app 宿主|开发约束/)

    process.env.KRATOS_ADMIN_LOCALE = 'zh-CN'
    const chinese = resolve(root, 'chinese-app')
    scaffoldKratosApp(chinese, { modules: ['orders'] })
    const chineseDocs = [
      readFileSync(resolve(chinese, 'README.md'), 'utf8'),
      readFileSync(resolve(chinese, 'apps/uni-app/README.md'), 'utf8'),
      readFileSync(resolve(chinese, 'packages/modules/orders/README.md'), 'utf8'),
      readFileSync(resolve(chinese, '.env.development-h5'), 'utf8'),
    ].join('\n')
    assert.match(chineseDocs, /是由 `@liujitcn\/kratos-uni-app-cli` 创建/)
    assert.match(chineseDocs, /后端使用 HTTPS 时/)
  } finally {
    if (previousLocale === undefined) delete process.env.KRATOS_ADMIN_LOCALE
    else process.env.KRATOS_ADMIN_LOCALE = previousLocale
    rmSync(root, { recursive: true, force: true })
  }
})

test('CLI 独立生成 system 多模块、完整语言入口与项目构建配置', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-frontend-locales-'))
  const target = resolve(root, 'app')
  try {
    scaffoldKratosApp(target, { modules: ['system', 'order'], kratosProject: true })
    for (const name of ['system', 'order']) {
      const moduleRoot = resolve(target, `packages/modules/${name}`)
      const entry = readFileSync(resolve(moduleRoot, 'src/index.mjs'), 'utf8')
      assert.match(entry, /messages: LOCALE_MESSAGES/)
      const locales = readFileSync(resolve(moduleRoot, 'src/locales/generated.mjs'), 'utf8')
      for (const locale of ['zh-CN', 'en-US', 'zh-TW', 'ja-JP']) {
        assert.match(locales, new RegExp(locale))
        assert.deepEqual(
          JSON.parse(readFileSync(resolve(moduleRoot, `src/locales/${locale}.json`))),
          {},
        )
      }
      assert.ok(existsSync(resolve(moduleRoot, 'src/api/.gitkeep')))
      assert.ok(existsSync(resolve(moduleRoot, 'src/rpc/.gitkeep')))
      assert.ok(JSON.parse(readFileSync(resolve(moduleRoot, 'package.json'))).scripts.build)
    }
    const host = JSON.parse(readFileSync(resolve(target, 'apps/uni-app/package.json')))
    assert.match(host.scripts['build:h5'], /backend\/web\/uni-app/)
    assert.ok(existsSync(resolve(target, 'apps/uni-app/tsconfig.json')))
    assert.ok(existsSync(resolve(target, 'scripts/check-package-exports.mjs')))
    const imported = spawnSync(
      process.execPath,
      [
        '--input-type=module',
        '-e',
        "import { LOCALE_MESSAGES } from './packages/modules/system/src/locales/generated.mjs'; if (!LOCALE_MESSAGES['zh-CN']) throw new Error('zh-CN');",
      ],
      { cwd: target, encoding: 'utf8' },
    )
    assert.equal(imported.status, 0, imported.stderr)
    const checked = spawnSync(process.execPath, ['scripts/sync-locales.mjs'], {
      cwd: target,
      encoding: 'utf8',
    })
    assert.equal(checked.status, 0, checked.stderr)
    assert.ok(existsSync(resolve(target, 'scripts/locale-messages.mjs')))
    assert.match(
      readFileSync(resolve(target, 'scripts/check-package-exports.mjs'), 'utf8'),
      /workspaceMessage\('exports_check_passed'/,
    )
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

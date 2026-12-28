import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  realpathSync,
  rmSync,
  writeFileSync,
} from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, resolve } from 'node:path'
import test from 'node:test'
import { pathToFileURL } from 'node:url'
import { runInNewContext } from 'node:vm'
import webpack from 'webpack'
import { buildModule, KratosWeixinPackagePlugin } from '../dist/build.mjs'

const workspaceRoot = resolve(import.meta.dirname, '../../..')
const runner = resolve(workspaceRoot, 'packages/core/dist/runner.mjs')

test('runner 扫描页面、应用后注册覆盖并在构建后恢复宿主', () => {
  const fixture = createRunnerFixture()
  try {
    const staleFile = resolve(fixture.inputDir, 'pages/stale/index.tsx')
    write(staleFile, 'stale')
    write(
      fixture.transactionFile,
      `${JSON.stringify({
        inputDir: fixture.inputDir,
        appConfigFile: fixture.appConfigFile,
        originalAppConfig: fixture.originalAppConfig,
        generatedFiles: [staleFile],
        generatedStaticFiles: [],
        ownerPid: 2147483647,
      })}\n`,
    )
    write(fixture.appConfigFile, 'mutated')

    const result = runFixture(fixture)
    assert.equal(result.status, 0, result.stderr)
    const snapshot = JSON.parse(readFileSync(fixture.snapshotFile, 'utf8'))
    const generatedConfig = snapshot.appConfig
    assert.match(generatedConfig, /pages\/index\/index/)
    assert.match(generatedConfig, /"root": "pagesMember"/)
    assert.match(generatedConfig, /"orders\/detail"/)
    assert.doesNotMatch(generatedConfig, /"tabBar"/)
    assert.match(readFileSync(resolve(fixture.inputDir, 'app.config.base.json'), 'utf8'), /"tabBar"/)
    assert.match(snapshot.homeWrapper, /@fixture\/two\/views\/pages\/override\/index\.tsx/)
    assert.match(snapshot.homeWrapper, /KratosPageFrame/)
    assert.match(snapshot.homeWrapper, /navigationBarTitleText='second'/)
    assert.doesNotMatch(snapshot.homeWrapper, /navigationBarTitleText="/)
    assert.match(snapshot.detailWrapper, /@fixture\/one\/views\/pagesMember\/orders\/detail\.tsx/)
    assert.match(snapshot.homeConfig, /"title": "second"/)
    assert.equal(snapshot.sharedStatic, 'second')
    assert.equal(snapshot.hostStatic, 'host')

    assert.equal(readFileSync(fixture.appConfigFile, 'utf8'), fixture.originalAppConfig)
    assert.ok(!existsSync(resolve(fixture.inputDir, 'pages/index/index.tsx')))
    assert.ok(!existsSync(resolve(fixture.inputDir, 'pagesMember/orders/detail.tsx')))
    assert.ok(!existsSync(resolve(fixture.inputDir, 'static/shared.txt')))
    assert.ok(existsSync(resolve(fixture.inputDir, 'static/host.txt')))
    assert.ok(!existsSync(staleFile))
    assert.ok(!existsSync(fixture.transactionFile))
  } finally {
    fixture.dispose()
  }
})

test('runner 复用活动进程持有的页面事务', () => {
  const fixture = createRunnerFixture()
  try {
    const generatedFiles = [
      resolve(fixture.inputDir, 'pages/index/index.tsx'),
      resolve(fixture.inputDir, 'pages/index/index.config.ts'),
      resolve(fixture.inputDir, 'pagesMember/orders/detail.tsx'),
      resolve(fixture.inputDir, 'pagesMember/orders/detail.config.ts'),
    ]
    generatedFiles.forEach((file) => write(file, 'generated'))
    const generatedStaticFile = resolve(fixture.inputDir, 'static/shared.txt')
    write(generatedStaticFile, 'shared')
    write(
      fixture.transactionFile,
      `${JSON.stringify({
        inputDir: fixture.inputDir,
        appConfigFile: fixture.appConfigFile,
        originalAppConfig: fixture.originalAppConfig,
        generatedFiles,
        generatedStaticFiles: [generatedStaticFile],
        ownerPid: process.pid,
      })}\n`,
    )
    write(fixture.appConfigFile, 'mutated')
    const result = runFixture(fixture)
    assert.equal(result.status, 0, result.stderr)
    assert.equal(readFileSync(fixture.appConfigFile, 'utf8'), 'mutated')
    assert.ok(existsSync(fixture.transactionFile))
    assert.ok(existsSync(generatedFiles[0]))
    assert.ok(existsSync(generatedStaticFile))
  } finally {
    fixture.dispose()
  }
})

test('runner 准备类型检查后由清理模式恢复页面事务', () => {
  const fixture = createRunnerFixture()
  try {
    const prepareResult = runFixture(fixture, { prepareOnly: true })
    assert.equal(prepareResult.status, 0, prepareResult.stderr)
    assert.ok(existsSync(fixture.transactionFile))
    assert.ok(existsSync(resolve(fixture.inputDir, 'pages/index/index.tsx')))

    const cleanupResult = runFixture(fixture, { cleanupOnly: true })
    assert.equal(cleanupResult.status, 0, cleanupResult.stderr)
    assert.equal(readFileSync(fixture.appConfigFile, 'utf8'), fixture.originalAppConfig)
    assert.ok(!existsSync(resolve(fixture.inputDir, 'pages/index/index.tsx')))
    assert.ok(!existsSync(fixture.transactionFile))
  } finally {
    fixture.dispose()
  }
})

test('H5 和微信共享装配，微信仅优化未被宿主或模块覆盖的默认图，最后退出时恢复', async () => {
  const fixture = createRunnerFixture({ includeCore: true })
  write(resolve(fixture.inputDir, 'static/images/avatar.png'), 'host')
  write(resolve(fixture.hostRoot, 'node_modules/@fixture/two/src/static/images/center_bg.png'), 'module')
  const firstSnapshot = resolve(fixture.root, 'first-snapshot.json')
  const secondSnapshot = resolve(fixture.root, 'second-snapshot.json')
  const first = runFixtureAsync(fixture, {
    delay: '30000',
    snapshotFile: firstSnapshot,
  })
  let second
  try {
    await waitForFile(firstSnapshot)
    second = runFixtureAsync(fixture, { type: 'weapp', snapshotFile: secondSnapshot })
    const secondResult = await waitForExit(second)
    assert.equal(secondResult.status, 0, secondResult.stderr)
    const h5 = JSON.parse(readFileSync(firstSnapshot))
    const weixin = JSON.parse(readFileSync(secondSnapshot))
    assert.deepEqual(h5.coreStatic, [])
    assert.deepEqual(weixin.coreStatic, [
      'static/images/logo_icon.png',
      'static/images/navigator_bg.png',
    ])
    assert.equal(h5.appConfig, weixin.appConfig)
    const memberRoutes = (platform) =>
      runInNewContext(h5.appConfig.replace(/^export default /, ''), {
        defineAppConfig: (config) => config,
        process: { env: { TARO_ENV: platform } },
      }).subpackages.find((group) => group.root === 'pagesMember').pages.join(',')
    assert.equal(memberRoutes('h5'), 'ai/index,orders/detail')
    assert.equal(memberRoutes('weapp'), 'orders/detail')
    assert.deepEqual(
      readFileSync(resolve(fixture.inputDir, 'static/images/logo_icon.png')),
      readFileSync(resolve(buildModule.root, 'src/static/images/logo_icon.png')),
    )
    assert.ok(existsSync(fixture.transactionFile))
    assert.notEqual(readFileSync(fixture.appConfigFile, 'utf8'), fixture.originalAppConfig)

    first.kill('SIGTERM')
    const firstResult = await waitForExit(first)
    assert.equal(firstResult.status, 143, firstResult.stderr)
    assert.equal(readFileSync(fixture.appConfigFile, 'utf8'), fixture.originalAppConfig)
    assert.ok(!existsSync(fixture.transactionFile))
    assert.ok(!existsSync(resolve(fixture.inputDir, 'pages/index/index.tsx')))
    assert.ok(!existsSync(resolve(fixture.inputDir, 'static/shared.txt')))
  } finally {
    second?.kill('SIGTERM')
    first.kill('SIGTERM')
    await Promise.all([waitForExit(first), second ? waitForExit(second) : undefined])
    fixture.dispose()
  }
})

test('runner 按模式和平台隔离产物目录，并保留自定义目录', () => {
  const fixture = createRunnerFixture()
  try {
    for (const mode of ['development', 'production']) {
      for (const type of ['h5', 'weapp']) {
        const result = runFixture(fixture, { mode, type })
        assert.equal(result.status, 0, result.stderr)
        const expected = `dist/${mode === 'development' ? 'dev' : 'build'}/${type === 'h5' ? 'h5' : 'mp-weixin'}`
        assert.equal(JSON.parse(readFileSync(fixture.snapshotFile, 'utf8')).outputRoot, expected)
      }
    }
    const outputRoot = '../../../../backend/web/taro-app'
    assert.equal(runFixture(fixture, { outputRoot }).status, 0)
    assert.equal(JSON.parse(readFileSync(fixture.snapshotFile, 'utf8')).outputRoot, outputRoot)
  } finally {
    fixture.dispose()
  }
})

test('微信编译保留字面路径引用的背景与同名业务资源，只替换默认图并启用按需加载', async () => {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-weixin-'))
  const previous = process.env.KRATOS_TARO_CORE_STATIC
  const read = (path) => readFileSync(resolve(buildModule.root, 'src', path))
  const images = ['avatar.png', 'logo_icon.png', 'center_bg.png', 'navigator_bg.png']
  try {
    process.env.KRATOS_TARO_CORE_STATIC = JSON.stringify(
      images.map((image) => `static/images/${image}`),
    )
    await new Promise((done, reject) => {
      webpack(
        {
          mode: 'production',
          entry: {},
          output: { path: root },
          plugins: [
            new KratosWeixinPackagePlugin(),
            (compiler) => {
              compiler.hooks.thisCompilation.tap('fixture', (compilation) => {
                const { RawSource } = webpack.sources
                compilation.emitAsset('app.json', new RawSource('{"pages":["pages/home"]}'))
                compilation.emitAsset('pages/home.wxml', new RawSource('<image src="/static/images/navigator_bg.png" />'))
                for (const image of images) {
                  const path = `static/images/${image}`
                  compilation.emitAsset(path, new RawSource(read(path)), {
                    copied: image.endsWith('_bg.png'),
                  })
                }
                compilation.emitAsset('business/avatar.png', new RawSource('custom'))
              })
            },
          ],
        },
        (error, stats) => {
          if (error) reject(error)
          else if (stats.hasErrors()) reject(new Error(stats.toString()))
          else done()
        },
      )
    })
    assert.deepEqual(JSON.parse(readFileSync(resolve(root, 'app.json'))), {
      pages: ['pages/home'],
      lazyCodeLoading: 'requiredComponents',
    })
    for (const name of ['avatar.png', 'logo_icon.png']) {
      const image = readFileSync(resolve(root, 'static/images', name))
      assert.deepEqual(image, read(`static-weixin/images/${name}`))
      assert.ok(image.length < read(`static/images/${name}`).length)
    }
    assert.equal(existsSync(resolve(root, 'static/images/center_bg.png')), false)
    assert.deepEqual(
      readFileSync(resolve(root, 'static/images/navigator_bg.png')),
      read('static/images/navigator_bg.png'),
    )
    assert.equal(readFileSync(resolve(root, 'business/avatar.png'), 'utf8'), 'custom')
  } finally {
    if (previous === undefined) delete process.env.KRATOS_TARO_CORE_STATIC
    else process.env.KRATOS_TARO_CORE_STATIC = previous
    rmSync(root, { recursive: true, force: true })
  }
})

function createRunnerFixture({ includeCore = false } = {}) {
  const root = realpathSync(mkdtempSync(resolve(tmpdir(), 'kratos-taro-runner-')))
  const hostRoot = resolve(root, 'app')
  const inputDir = resolve(hostRoot, 'src')
  const appConfigFile = resolve(inputDir, 'app.config.ts')
  const transactionFile = resolve(hostRoot, '.kratos-taro-app-pages-state.json')
  const snapshotFile = resolve(root, 'snapshot.json')
  const binRoot = resolve(root, 'bin')
  const originalAppConfig = "import config from './app.config.base.json'\nexport default defineAppConfig(config)\n"
  write(resolve(hostRoot, 'package.json'), '{"type":"module"}\n')
  write(appConfigFile, originalAppConfig)
  write(
    resolve(inputDir, 'app.config.base.json'),
    '{"pages":["pages/bootstrap/index"],"window":{},"tabBar":{"custom":true,"list":[{"pagePath":"pages/index/index","text":""},{"pagePath":"pages/my/my","text":""}]}}\n',
  )
  if (includeCore) {
    const core = createFixtureModule(hostRoot, '@fixture/core', 'core', {})
    const build = pathToFileURL(resolve(buildModule.root, 'dist/build.mjs'))
    write(resolve(core, 'dist/build.mjs'), `export { buildModule } from '${build}'`)
  }
  write(
    resolve(inputDir, 'module-manifest.ts'),
    `${includeCore ? "import core from '@fixture/core'" : ''}
import { firstModule } from '@fixture/one'
import secondModule from '@fixture/two'
export const moduleManifest = [${includeCore ? 'core, ' : ''}firstModule, secondModule]
`,
  )
  write(resolve(inputDir, 'static/host.txt'), 'host')

  const firstRoot = createFixtureModule(hostRoot, '@fixture/one', 'one', {
    'pages/home/index': { route: 'pages/index/index', style: { title: 'first' } },
    'pagesMember/orders/detail': { style: { title: 'detail' } },
    'pagesMember/ai/index': { excludeFromWeixin: true },
  })
  write(resolve(firstRoot, 'src/views/pages/home/index.tsx'), 'export default function Page() {}\n')
  write(
    resolve(firstRoot, 'src/views/pagesMember/orders/detail.tsx'),
    'export default function Page() {}\n',
  )
  write(resolve(firstRoot, 'src/views/pagesMember/ai/index.tsx'), 'export default function Page() {}\n')
  write(
    resolve(firstRoot, 'src/views/pagesMember/orders/components/Editor.tsx'),
    'export default function Editor() {}\n',
  )
  write(resolve(firstRoot, 'src/static/shared.txt'), 'first')
  write(resolve(firstRoot, 'src/static/host.txt'), 'module-host')

  const secondRoot = createFixtureModule(hostRoot, '@fixture/two', 'two', {
    'pages/override/index': {
      route: 'pages/index/index',
      style: { title: 'second', navigationBarTitleText: 'second' },
    },
  })
  write(
    resolve(secondRoot, 'src/views/pages/override/index.tsx'),
    'export default function Page() {}\n',
  )
  write(resolve(secondRoot, 'src/static/shared.txt'), 'second')

  write(
    resolve(binRoot, 'pnpm'),
    `#!/usr/bin/env node
import { readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
const root = process.cwd()
const read = (file) => readFileSync(resolve(root, file), 'utf8')
writeFileSync(process.env.KRATOS_RUNNER_SNAPSHOT, JSON.stringify({
  appConfig: read('src/app.config.ts'),
  homeWrapper: read('src/pages/index/index.tsx'),
  homeConfig: read('src/pages/index/index.config.ts'),
  detailWrapper: read('src/pagesMember/orders/detail.tsx'),
  sharedStatic: read('src/static/shared.txt'),
  hostStatic: read('src/static/host.txt'),
  coreStatic: JSON.parse(process.env.KRATOS_TARO_CORE_STATIC),
  outputRoot: process.env.KRATOS_TARO_OUTPUT_ROOT,
}))
const delay = Number(process.env.KRATOS_RUNNER_DELAY_MS || 0)
if (delay) await new Promise((resolve) => setTimeout(resolve, delay))
`,
  )
  chmodSync(resolve(binRoot, 'pnpm'), 0o755)

  return {
    appConfigFile,
    binRoot,
    dispose: () => rmSync(root, { recursive: true, force: true }),
    hostRoot,
    inputDir,
    originalAppConfig,
    root,
    snapshotFile,
    transactionFile,
  }
}

function createFixtureModule(hostRoot, packageName, directory, pages) {
  const moduleRoot = resolve(hostRoot, 'node_modules/@fixture', directory)
  write(
    resolve(moduleRoot, 'package.json'),
    `${JSON.stringify({
      name: packageName,
      type: 'module',
      exports: { './build': './dist/build.mjs' },
    })}\n`,
  )
  write(
    resolve(moduleRoot, 'dist/build.mjs'),
    `export const buildModule = ${JSON.stringify({ name: packageName, root: moduleRoot, pages })}\n`,
  )
  return moduleRoot
}

function runFixture(fixture, options = {}) {
  const args = [runner, '--type', options.type ?? 'h5', '--mode', options.mode ?? 'production']
  if (options.prepareOnly) args.push('--prepare-only')
  if (options.cleanupOnly) args.push('--cleanup-only')
  return spawnSync(process.execPath, args, {
    cwd: fixture.hostRoot,
    encoding: 'utf8',
    env: {
      ...process.env,
      KRATOS_TARO_OUTPUT_ROOT: options.outputRoot ?? '',
      KRATOS_RUNNER_SNAPSHOT: options.snapshotFile ?? fixture.snapshotFile,
      PATH: `${fixture.binRoot}:${process.env.PATH ?? ''}`,
    },
  })
}

function runFixtureAsync(fixture, options = {}) {
  const child = spawn(
    process.execPath,
    [runner, '--type', options.type ?? 'h5', '--mode', 'production'],
    {
      cwd: fixture.hostRoot,
      env: {
        ...process.env,
        KRATOS_RUNNER_DELAY_MS: options.delay ?? '0',
        KRATOS_RUNNER_SNAPSHOT: options.snapshotFile ?? fixture.snapshotFile,
        PATH: `${fixture.binRoot}:${process.env.PATH ?? ''}`,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    },
  )
  return child
}

function waitForExit(child) {
  if (!child || child.exitCode !== null) {
    return Promise.resolve({ status: child?.exitCode ?? 0, stderr: '' })
  }
  let stderr = ''
  child.stderr?.on('data', (chunk) => {
    stderr += chunk
  })
  return new Promise((complete) => {
    child.once('exit', (code, signal) => {
      complete({ status: signal ? (signal === 'SIGINT' ? 130 : 143) : (code ?? 1), stderr })
    })
  })
}

async function waitForFile(file) {
  const deadline = Date.now() + 30_000
  while (!existsSync(file)) {
    if (Date.now() >= deadline) throw new Error(`等待文件超时：${file}`)
    await new Promise((complete) => setTimeout(complete, 10))
  }
}

function write(file, content) {
  mkdirSync(dirname(file), { recursive: true })
  writeFileSync(file, content)
}

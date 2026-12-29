import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import test from 'node:test'
import { readPagesManifest } from './pages-manifest.mjs'

const hostRoot = resolve(import.meta.dirname, '../../../apps/uni-app')

test('宿主使用 uni-app x 根目录结构', () => {
  const manifest = JSON.parse(readFileSync(resolve(hostRoot, 'manifest.json'), 'utf8'))
  const pages = readPagesManifest()

  assert.ok(manifest['uni-app-x'])
  assert.equal(
    pages.pages.some((page) => page.path === 'pages/index/index'),
    true,
  )
  assert.equal(pages.subPackages[0].root, 'pagesMember')
  const app = readFileSync(resolve(hostRoot, 'App.uvue'), 'utf8')
  const main = readFileSync(resolve(hostRoot, 'main.ts'), 'utf8')
  assert.equal(app.includes('script setup'), true)
  assert.doesNotMatch(app, /<style[\s\S]*base\.scss/)
  assert.match(main, /@liujitcn\/kratos-uni-app-core\/styles\/base\.scss/)
})

test('微信小程序省略 AI 页面，其他会员页和 H5、原生 App 的 AI 页面仍保留', () => {
  const memberRoutes = (platform) =>
    readPagesManifest(platform)
      .subPackages.find((group) => group.root === 'pagesMember')
      .pages.map(({ path }) => path)
  const h5Routes = memberRoutes('h5')
  assert.ok(h5Routes.includes('ai/index'))
  assert.deepEqual(memberRoutes('app'), h5Routes)
  assert.deepEqual(
    memberRoutes('mp-weixin'),
    h5Routes.filter((path) => path !== 'ai/index'),
  )
  assert.ok(memberRoutes('mp-weixin').includes('message/detail'))
})

test('x 页面生成器使用 uvue 页面和静态页面配置', () => {
  const generator = readFileSync(resolve(hostRoot, 'scripts/generate-pages.mjs'), 'utf8')
  assert.match(generator, /\.uvue/)
  assert.match(generator, /pagesMember/)
  assert.doesNotMatch(generator, /app-plus/)
})

test('core Vite 入口只封装官方 uni-app x 插件', () => {
  const source = readFileSync(resolve(import.meta.dirname, '../src/vite.ts'), 'utf8')
  assert.match(source, /createKratosUniPlugin/)
  assert.doesNotMatch(source, /kratosApp|recoverStalePageTransaction/)
})

test('H5 开发模式从工作区加载模块语言包，避免页面使用旧文案', () => {
  const config = readFileSync(resolve(hostRoot, 'vite.config.ts'), 'utf8')
  assert.match(
    config,
    /mode === 'development-h5'\s*\? \[[\s\S]*?find: '@liujitcn\/kratos-uni-app-core\/module',\s*replacement: resolve\(workspaceRoot, 'packages\/core\/src\/module\.ts'\)/,
  )
})

test('微信插件在编译前裁剪旧宿主扫描出的助手路由，保留其他分包同名页面', async (context) => {
  const original = { ...process.env }
  context.after(() => {
    for (const key of Object.keys(process.env)) {
      if (!(key in original)) delete process.env[key]
    }
    Object.assign(process.env, original)
  })
  process.env.UNI_PLATFORM = 'mp-weixin'
  process.env.UNI_INPUT_DIR = hostRoot
  const { createKratosUniPlugin } = await import('../dist/vite.mjs')
  const plugin = createKratosUniPlugin().find((item) => item.name === 'kratos-uni-weixin-package')
  const id = resolve(hostRoot, 'pages-json-js')
  const source = {
    pages: [{ path: 'pages/bootstrap/index' }, { path: 'pagesMember/ai/index' }],
    subPackages: [
      { root: 'pagesMember', pages: [{ path: 'ai/index' }, { path: 'message/detail' }] },
      { root: 'pagesBusiness', pages: [{ path: 'ai/index' }] },
    ],
  }
  const manifest = JSON.parse(plugin.transform(JSON.stringify(source), id).code)
  assert.deepEqual(manifest.pages, [source.pages[0]])
  assert.deepEqual(manifest.subPackages, [
    { root: 'pagesMember', pages: [{ path: 'message/detail' }] },
    source.subPackages[1],
  ])
  assert.equal(plugin.transform(JSON.stringify(source), resolve(hostRoot, 'other.js')), undefined)
})

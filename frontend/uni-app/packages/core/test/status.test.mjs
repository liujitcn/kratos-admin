import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { transformSync } from 'esbuild'

const statusPage = readFileSync(
  resolve(import.meta.dirname, '../src/views/pages/status/index.uvue'),
  'utf8',
)

test('启动状态页不阻塞 uni-app 页面生命周期等待导航请求', () => {
  assert.doesNotMatch(statusPage, /onLoad\(async\s*\(/)
  assert.match(
    statusPage,
    /void useSettingStore\(\)[\s\S]*?\.loadData\(\)[\s\S]*?initializeAppNavigation\(\)/,
  )
})

test('启动状态页使用配置 Logo，加载失败时隐藏图片', () => {
  const component = readFileSync(
    resolve(import.meta.dirname, '../src/components/BootstrapStatus.uvue'),
    'utf8',
  )
  assert.match(component, /formatSrc\(settingStore\.appLogo\)/)
  assert.match(component, /v-if="logoSrc && logoSrc !== failedLogo"/)
  assert.match(component, /:src="logoSrc"/)
  assert.match(component, /@error="failedLogo = logoSrc"/)
  assert.doesNotMatch(component, /logo_icon\.png/)
})

test('微信登录仍在等待时已进入首页，恢复后不再次跳转', async () => {
  const script = statusPage.match(/<script setup lang="ts">([\s\S]*?)<\/script>/)[1]
  const { code } = transformSync(script, { loader: 'ts', format: 'cjs' })
  const restored = Promise.withResolvers()
  const opened = Promise.withResolvers()
  let load
  let navigationCount = 0
  let opens = 0
  let restoreCount = 0
  const deps = {
    '@dcloudio/uni-app': {
      onLoad(handler) {
        load = handler
      },
    },
    vue: { computed: (fn) => fn, ref: (value) => ({ value }) },
    '../../../components/BootstrapStatus.uvue': { default: {} },
    '../../../locales': { useI18n: () => ({ t: (key) => key }) },
    '../../../stores': {
      useSettingStore: () => ({ loadData: async () => {}, getData: () => 'current' }),
      useUserStore: () => ({
        restoreWechatSession(version) {
          assert.equal(version, 'current')
          restoreCount++
          return restored.promise
        },
      }),
    },
    '../../../navigation': {
      async initializeAppNavigation() {
        navigationCount++
      },
      navigateAppRoute(route, { replace }) {
        opens++
        opened.resolve({ route, replace })
      },
      launchAppStatus(state) {
        opened.reject(new Error(state))
      },
    },
  }
  runInNewContext(code, { require: (name) => deps[name] })
  load({ state: 'NOT_FOUND' })
  assert.equal(restoreCount, 0)
  load({ bootstrap: '1' })
  assert.deepEqual(await opened.promise, { route: 'app/home', replace: true })
  assert.equal(restoreCount, 1)
  assert.equal(navigationCount, 1)
  restored.resolve(true)
  await restored.promise
  assert.equal(opens, 1)
})

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import test from 'node:test'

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

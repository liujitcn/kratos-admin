import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'
import test from 'node:test'
import { build } from 'esbuild'

test('启动配置使用缓存 Logo，服务端更新或移除时同步缓存', async (t) => {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-uni-app-logo-'))
  const output = resolve(root, 'setting.mjs')
  const storage = new Map()

  const originalUni = globalThis.uni
  const originalGetConfig = globalThis.__kratosGetConfig
  t.after(() => {
    globalThis.uni = originalUni
    globalThis.__kratosGetConfig = originalGetConfig
    rmSync(root, { recursive: true, force: true })
  })
  globalThis.uni = {
    getStorageSync: (key) => storage.get(key),
    setStorageSync: (key, value) => storage.set(key, value),
    removeStorageSync: (key) => storage.delete(key),
  }
  await build({
    stdin: {
      contents: "export { useSettingStore } from './setting'; export { createPinia } from 'pinia'",
      resolveDir: resolve(import.meta.dirname, '../src/stores/modules'),
    },
    bundle: true,
    platform: 'node',
    format: 'esm',
    outfile: output,
    plugins: [
      {
        name: 'config-stub',
        setup(builder) {
          builder.onResolve({ filter: /\.\.\/\.\.\/api\/base\/v1\/config$/ }, () => ({
            path: 'config',
            namespace: 'stub',
          }))
          builder.onResolve({ filter: /\.\.\/\.\.\/locales$/ }, () => ({
            path: 'locales',
            namespace: 'stub',
          }))
          builder.onLoad({ filter: /.*/, namespace: 'stub' }, ({ path }) => ({
            contents:
              path === 'locales'
                ? 'export const t = (key) => key; export const applyCustomLocaleMessages = () => {}'
                : 'export const defConfigService = { GetConfig: (...args) => globalThis.__kratosGetConfig(...args) }',
          }))
        },
      },
    ],
  })

  const { useSettingStore, createPinia } = await import(pathToFileURL(output).href)
  const start = () => useSettingStore(createPinia())
  const required = ['serviceProtocol', 'privacyProtocol', 'captchaType'].map((key) => ({
    key,
    value: 'configured',
  }))
  const first = start()
  assert.equal(first.appLogo, '')
  let logo = '/data/branding/ledger.png'
  globalThis.__kratosGetConfig = async () => ({
    configs: logo ? [...required, { key: 'appLogo', value: logo }] : required,
  })
  await first.loadData()
  assert.equal(first.appLogo, '/data/branding/ledger.png')

  logo = '/data/branding/new.png'
  await first.loadData()
  assert.equal(first.appLogo, '/data/branding/new.png')

  const second = start()
  const getConfig = globalThis.__kratosGetConfig
  globalThis.__kratosGetConfig = async () => {
    throw new Error('offline')
  }
  await second.loadData()
  assert.equal(second.appLogo, first.appLogo)
  globalThis.__kratosGetConfig = getConfig
  logo = ''
  await second.loadData()
  assert.equal(second.appLogo, '')
  assert.equal(start().appLogo, '')
})

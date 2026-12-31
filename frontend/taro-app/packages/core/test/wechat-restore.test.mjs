import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'
import test from 'node:test'
import { build } from 'esbuild'

const agreementVersion = 'a'.repeat(64)
const session = {
  status: 1,
  token_type: 'Bearer',
  access_token: 'wechat-access',
  refresh_token: 'wechat-refresh',
  expires_in: 3600,
}
const routes = [
  { id: 1, name: 'AppHome', path: 'app/home', view: 'HOME' },
  { id: 2, name: 'AppMy', path: 'app/my', view: 'PROFILE_HOME' },
]
const makeMenus = (myTitle) => ({
  items: routes.map(({ id, name, path, view }) => ({
    id,
    name,
    path,
    parent_id: 99000000,
    meta: { title: myTitle, app: { view_key: view, access: 'PUBLIC', in_tab_bar: true } },
  })),
})
const success = (data) => ({ statusCode: 200, data })
const defer = () => Promise.withResolvers()
const flush = () => new Promise((done) => setImmediate(done))

/** 使用真实状态、请求和导航代码，仅替换平台调用与页面渲染。 */
async function loadRuntime(t, environment = 'weapp') {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-taro-wechat-'))
  const output = resolve(root, 'runtime.mjs')
  const requests = []
  const notices = []
  const launches = []
  const navigations = []
  const storage = new Map()
  const handlers = new Map()
  const pages = [{ route: 'pages/status/index' }]
  const backend = new Map([
    [
      '/v1/base/config',
      () =>
        success({
          configs: Object.entries({
            agreementVersion,
            serviceProtocol: 'service',
            privacyProtocol: 'privacy',
            captchaType: 'digit',
          }).map(([key, value]) => ({ key, value })),
        }),
    ],
    ['/v1/base/oauth/session', () => success(session)],
    ['/v1/base/config/i18n-custom', () => success({ items: [] })],
    ['/v1/app/auth/profile', () => success({ user_id: 1 })],
    [
      '/v1/app/base/menu',
      (options) => success(makeMenus(options.header.Authorization ? '已登录' : '游客')),
    ],
  ])
  const platform = {
    loginCalls: 0,
    getStorageSync: (key) => storage.get(key),
    setStorageSync: (key, value) => storage.set(key, value),
    removeStorageSync: (key) => storage.delete(key),
    onAppShow: (callback) => handlers.set('show', callback),
    useLoad: (callback) => callback({ bootstrap: '1' }),
    getCurrentPages: () => pages,
    login() {
      platform.loginCalls++
      return Promise.resolve({ code: 'wechat-code' })
    },
    async request(options) {
      requests.push(options)
      const reply = backend.get(options.url.slice('/api'.length))
      assert.ok(reply, `未配置的测试请求 ${options.url}`)
      return reply(options)
    },
    showToast: (options) => notices.push(options),
    showModal: async (options) => {
      notices.push(options)
      return { confirm: false }
    },
    navigateTo: async ({ url }) => navigations.push(url),
    reLaunch: async ({ url }) => {
      launches.push(url)
      pages[0] = { route: url.slice(1) }
    },
    eventCenter: {
      on: (name, handler) => handlers.set(name, handler),
      trigger: (name) => handlers.get(name)?.(),
    },
  }
  process.__KRATOS_TARO_WECHAT_TEST__ = platform
  t.after(() => {
    delete process.__KRATOS_TARO_WECHAT_TEST__
    rmSync(root, { recursive: true, force: true })
  })
  await build({
    stdin: {
      resolveDir: resolve(import.meta.dirname, '../src'),
      contents: `
        export { default as StatusPage } from './views/pages/status/index.tsx'
        export { useUserStore, registerUserStoreExtension, startUserStoreEventBridge } from './stores/user'
        export { initializeAppNavigation, useAppNavigation } from './navigation'
        export { LoginStatus } from './rpc/base/v1/login'
        export * from './utils/wechat-session'
        export { http, AuthPromptError } from './utils/http'
        export { rememberWechatRecovery, getWechatAgreement } from './utils/auth'
      `,
      loader: 'ts',
    },
    bundle: true,
    platform: 'node',
    format: 'esm',
    jsx: 'automatic',
    outfile: output,
    define: {
      'process.env.TARO_ENV': JSON.stringify(environment),
      'process.env.VITE_APP_BASE_API': JSON.stringify('/api'),
      'process.env.VITE_APP_API_URL': JSON.stringify(''),
    },
    plugins: [
      {
        name: 'wechat-restore-runtime',
        setup(builder) {
          const stubs = [
            [
              /^@tarojs\/taro$/,
              'taro',
              `
            const api = process.__KRATOS_TARO_WECHAT_TEST__
            export default api
            export const { getCurrentPages, useLoad } = api
          `,
            ],
            [/\/BootstrapStatus$/, 'status', 'export default () => null'],
            [
              /\/locales$/,
              'locales',
              `
            export const t = (key) => key
            export const useI18n = () => ({ t })
            export const getCurrentLocale = () => 'zh-CN'
            export const getLocaleRequestHeaders = () => ({})
            export const applyCustomLocaleMessages = () => {}
          `,
            ],
            [
              /^\.\/module$/,
              'module',
              `
            export const resolveStaticView = (viewKey) => ({
              HOME: 'pages/index/index', PROFILE_HOME: 'pagesMember/my/index'
            })[viewKey]
          `,
            ],
            [/^react$/, 'react', 'export const useState = (initial) => [initial, () => {}]'],
          ]
          for (const [filter, name, contents] of stubs) {
            builder.onResolve({ filter }, (args) =>
              name === 'react' && !args.importer.endsWith('/views/pages/status/index.tsx')
                ? undefined
                : { path: name, namespace: 'wechat-test' },
            )
            builder.onLoad({ filter: new RegExp(`^${name}$`), namespace: 'wechat-test' }, () => ({
              contents,
            }))
          }
        },
      },
    ],
  })
  const runtime = await import(pathToFileURL(output).href)
  runtime.startWechatSession()
  runtime.startUserStoreEventBridge()
  runtime.registerUserStoreExtension({ onLogin: runtime.initializeAppNavigation })
  return {
    ...runtime,
    user: runtime.useUserStore.getState(),
    backend,
    launches,
    navigations,
    rememberExpiredAgreement() {
      runtime.useUserStore.getState().rememberWechatLoginAgreement(agreementVersion)
      runtime.rememberWechatRecovery('expired-refresh')
    },
    notices,
    pages,
    platform,
    requests,
    storage,
  }
}

test('Taro 引导页先进入游客首页，微信恢复成功后再更新资料和菜单', async (t) => {
  const {
    StatusPage,
    backend,
    storage,
    useUserStore,
    useAppNavigation,
    launches,
    requests,
    notices,
    rememberExpiredAgreement,
  } = await loadRuntime(t)
  const oauth = defer()
  const requested = defer()
  rememberExpiredAgreement()
  backend.set('/v1/base/oauth/session', (options) => {
    requested.resolve(options)
    return oauth.promise
  })
  StatusPage()
  const request = await requested.promise
  await flush()
  assert.deepEqual(launches, ['/pages/index/index'])
  assert.equal(storage.has('access_token'), false)
  assert.equal(request.header.Authorization, 'no-auth')
  assert.equal(request.header['X-Agreement-Accepted'], undefined)
  assert.deepEqual(request.data, {
    provider: 'wechatmini',
    code: 'wechat-code',
    existing_account_only: true,
    agreement_version: agreementVersion,
    recovery_refresh_token: 'expired-refresh',
  })
  oauth.resolve(success(session))
  await flush()
  assert.equal(useUserStore.getState().userInfo.user_id, 1)
  assert.equal(useAppNavigation.getState().menus[1].title, '已登录')
  assert.equal(requests.filter(({ url }) => url.endsWith('/oauth/session')).length, 1)
  assert.deepEqual(notices, [])
})

test('微信会话先于游客菜单恢复时等待新菜单，避免误入不可用页', async (t) => {
  const { StatusPage, backend, launches, rememberExpiredAgreement, useAppNavigation } = await loadRuntime(t)
  const guest = defer()
  const loggedIn = defer()
  rememberExpiredAgreement()
  backend.set('/v1/app/base/menu', ({ header }) => header.Authorization ? loggedIn.promise : guest.promise)
  StatusPage()
  await flush()
  guest.resolve(success(makeMenus('游客')))
  await flush()
  assert.deepEqual(launches, [])
  assert.equal(useAppNavigation.getState().ready, false)
  loggedIn.resolve(success({ items: makeMenus('我的').items.slice(1) }))
  await flush()
  assert.deepEqual(launches, ['/pagesMember/my/index'])
})

test('未绑定账号、需要交互或请求失败时保持 Taro 游客态', async (t) => {
  for (const scenario of ['unbound', 'mfa', 'unauthorized', 'network']) {
    await t.test(scenario, async (subtest) => {
      const { user, backend, storage, notices, requests, LoginStatus, rememberExpiredAgreement } = await loadRuntime(subtest)
      rememberExpiredAgreement()
      backend.set('/v1/base/oauth/session', () => {
        if (scenario === 'unbound') return success({ binding_required: true })
        if (scenario === 'mfa')
          return success({ ...session, status: LoginStatus.LOGIN_STATUS_MFA_REQUIRED })
        if (scenario === 'unauthorized') return { statusCode: 401 }
        throw new Error('network unavailable')
      })
      if (scenario === 'unauthorized' || scenario === 'network') {
        await assert.rejects(user.restoreWechatSession(agreementVersion))
      } else {
        assert.equal(await user.restoreWechatSession(agreementVersion), false)
      }
      assert.equal(storage.has('access_token'), false)
      assert.equal(requests.length, 1)
      assert.deepEqual(notices, [])
    })
  }
})

test('已有 Taro 会话优先复用或续期，临时网络故障保留刷新令牌', async (t) => {
  const { user, backend, platform, storage, initializeAppNavigation, requests } =
    await loadRuntime(t)
  user.rememberWechatLoginAgreement(agreementVersion)
  storage.set('access_token', 'Bearer existing')
  storage.set('expiresIn', Date.now() + 3600_000)
  assert.equal(await user.restoreWechatSession(agreementVersion), false)
  storage.delete('access_token')
  storage.set('refresh_token', 'existing-refresh')
  assert.equal(await user.restoreWechatSession(agreementVersion), false)
  backend.set('/v1/base/token', () => Promise.reject(new Error('network unavailable')))
  await initializeAppNavigation()
  assert.equal(storage.get('refresh_token'), 'existing-refresh')
  backend.set('/v1/base/token', () => success({ ...session, access_token: 'renewed' }))
  await initializeAppNavigation()
  assert.equal(storage.get('access_token'), 'Bearer renewed')
  assert.equal(platform.loginCalls, 0)
  assert.equal(requests.at(-1).header.Authorization, 'Bearer renewed')
})

test('未确认当前协议或已进入主动登录页时跳过 Taro 静默恢复', async (t) => {
  const { user, pages, platform } = await loadRuntime(t)
  assert.equal(await user.restoreWechatSession(agreementVersion), false)
  user.rememberWechatLoginAgreement('b'.repeat(64))
  assert.equal(await user.restoreWechatSession(agreementVersion), false)
  user.rememberWechatLoginAgreement(agreementVersion)
  pages[0] = { route: 'pages/login/login' }
  assert.equal(await user.restoreWechatSession(agreementVersion), false)
  assert.equal(platform.loginCalls, 0)
})

test('主动退出或建立新会话后，丢弃迟到的微信 OAuth 响应', async (t) => {
  for (const replace of [false, true]) {
    await t.test(replace ? 'new session' : 'logout', async (subtest) => {
      const { user, backend, storage, platform, rememberExpiredAgreement } = await loadRuntime(subtest)
      rememberExpiredAgreement()
      const oauth = defer()
      const requested = defer()
      backend.set('/v1/base/oauth/session', () => {
        requested.resolve()
        return oauth.promise
      })
      const restoration = user.restoreWechatSession(agreementVersion)
      await requested.promise
      if (replace) await user.applyLoginToken({ ...session, access_token: 'new-session' })
      else await user.logout()
      oauth.resolve(success(session))
      assert.equal(await restoration, false)
      assert.equal(storage.get('access_token'), replace ? 'Bearer new-session' : undefined)
      if (!replace) {
        assert.equal(storage.has('kratos-taro-app:wechat-login-agreement'), false)
        assert.equal(await user.restoreWechatSession(agreementVersion), false)
        assert.equal(platform.loginCalls, 1)
      }
    })
  }
})

test('游客菜单和用户资料的迟到响应不会覆盖其他会话', async (t) => {
  const { user, backend, initializeAppNavigation, useAppNavigation, useUserStore, rememberExpiredAgreement } =
    await loadRuntime(t)
  const anonymous = defer()
  const profile = defer()
  backend.set('/v1/app/base/menu', (options) =>
    options.header.Authorization ? success(makeMenus('已登录')) : anonymous.promise,
  )
  backend.set('/v1/app/auth/profile', () => profile.promise)
  const guestMenus = initializeAppNavigation()
  rememberExpiredAgreement()
  const restoration = user.restoreWechatSession(agreementVersion)
  await flush()
  assert.equal(useAppNavigation.getState().menus[1].title, '已登录')
  anonymous.resolve(success(makeMenus('旧游客菜单')))
  await guestMenus
  assert.equal(useAppNavigation.getState().menus[1].title, '已登录')
  await user.clearUserData()
  profile.resolve(success({ user_id: 1 }))
  assert.equal(await restoration, false)
  assert.equal(useUserStore.getState().userInfo, undefined)
})

test('在途续期完成后，保留随后建立的新会话', async (t) => {
  const { user, backend, storage } = await loadRuntime(t)
  const refresh = defer()
  storage.set('refresh_token', 'old-refresh')
  backend.set('/v1/base/token', () => refresh.promise)
  const renewing = user.refreshToken()
  await user.applyLoginToken(session)
  refresh.resolve(success({ ...session, access_token: 'old-renewed', refresh_token: 'old-rotated' }))
  await renewing
  assert.equal(storage.get('access_token'), 'Bearer wechat-access')
  assert.equal(storage.get('refresh_token'), 'wechat-refresh')
})

test('Taro 已自然过期的会话确认新版协议后恢复，并发请求继续原操作', async (t) => {
  const {
    AuthPromptError, backend, finishWechatAgreementPrompt, getWechatAgreement,
    getWechatAgreementPrompt, http, navigations, requests, rememberExpiredAgreement,
  } = await loadRuntime(t)
  rememberExpiredAgreement()
  const current = 'b'.repeat(64)
  const config = { agreementVersion: current, serviceProtocol: '新的服务条款',
    privacyProtocol: '新的隐私协议', captchaType: 'digit' }
  backend.set('/v1/base/config', () => success({
    configs: Object.entries(config).map(([key, value]) => ({ key, value })),
  }))
  backend.set('/v1/base/oauth/session', ({ header }) => header['X-Agreement-Accepted'] === 'true'
    ? success(session)
    : { statusCode: 400, data: { metadata: { agreement_confirmation_required: 'true' } } })
  backend.set('/v1/app/business', () => success({ done: true }))

  const post = http({ url: '/v1/app/business', method: 'POST' })
  await flush()
  assert.deepEqual(getWechatAgreementPrompt(), {
    version: current, service: config.serviceProtocol, privacy: config.privacyProtocol,
  })
  finishWechatAgreementPrompt(false)
  await assert.rejects(post, AuthPromptError)
  assert.equal(getWechatAgreement(), agreementVersion)

  const business = ['POST', 'GET'].map((method) => http({ url: '/v1/app/business', method }))
  await flush()
  assert.equal(navigations.length, 2)
  assert.equal(requests.filter(({ url }) => url.endsWith('/business')).length, 0)
  finishWechatAgreementPrompt(true)
  assert.deepEqual(await Promise.all(business), [{ done: true }, { done: true }])
  assert.equal(getWechatAgreement(), current)
  const confirmed = requests.filter(({ url, header }) =>
    url.endsWith('/oauth/session') && header['X-Agreement-Accepted'] === 'true')
  assert.equal(confirmed.length, 1)
  assert.equal(confirmed[0].header['X-Agreement-Version'], current)
  assert.equal(requests.filter(({ url }) => url.endsWith('/business')).length, 2)
})

test('Taro H5 引导页保留原启动流程', async (t) => {
  const { StatusPage, user, platform, storage, launches } = await loadRuntime(t, 'h5')
  storage.set('kratos-taro-app:wechat-login-agreement', agreementVersion)
  assert.equal(await user.restoreWechatSession(agreementVersion), false)
  StatusPage()
  await flush()
  assert.deepEqual(launches, ['/pages/index/index'])
  assert.equal(platform.loginCalls, 0)
})

test('Taro 有效会话通过公共接口确认移动端协议后继续业务请求', async (t) => {
  const {
    user, backend, finishWechatAgreementPrompt, getWechatAgreement, getWechatAgreementPrompt, http, requests,
  } = await loadRuntime(t)
  await user.applyLoginToken(session)
  user.rememberWechatLoginAgreement('b'.repeat(64))
  const confirmationURL = '/v1/base/agreement/confirmation'
  backend.set(confirmationURL, () => success({}))
  backend.set('/v1/app/business', () => success({ done: true }))
  const business = http({ url: '/v1/app/business', method: 'POST' })
  await flush()
  assert.equal(getWechatAgreementPrompt()?.version, agreementVersion)
  assert.equal(requests.some(({ url }) => url.endsWith('/business')), false)
  finishWechatAgreementPrompt(true)
  assert.deepEqual(await business, { done: true })
  const confirmations = requests.filter(({ url }) => url.endsWith(confirmationURL))
  assert.equal(confirmations.length, 1)
  assert.equal(confirmations[0].header.Authorization, 'Bearer wechat-access')
  assert.deepEqual(confirmations[0].data, { site: 3, agreement_version: agreementVersion })
  assert.equal(getWechatAgreement(), agreementVersion)
})

test('Taro 在配置检查间隔内收到服务端拦截时重新获取正文，并发请求只确认一次', async (t) => {
  const { user, backend, finishWechatAgreementPrompt, getWechatAgreementPrompt, http, navigations, requests } =
    await loadRuntime(t)
  await user.applyLoginToken(session)
  user.rememberWechatLoginAgreement(agreementVersion)
  let published = agreementVersion
  let accepted = agreementVersion
  let executions = 0
  const businessPath = '/v1/app/business'
  const confirmationPath = '/v1/base/agreement/confirmation'
  backend.set(businessPath, () => {
    if (accepted !== published) {
      return { statusCode: 409, data: { metadata: { agreement_confirmation_required: 'true' } } }
    }
    executions++
    return success({ done: true })
  })
  backend.set(confirmationPath, ({ data }) => {
    assert.deepEqual(data, { site: 3, agreement_version: published })
    accepted = published
    return success({})
  })
  await http({ url: businessPath, method: 'POST' })
  published = 'b'.repeat(64)
  backend.set('/v1/base/config', () => success({
    configs: Object.entries({ agreementVersion: published, serviceProtocol: '新正文', privacyProtocol: '新隐私政策', captchaType: 'digit' })
      .map(([key, value]) => ({ key, value })),
  }))
  const waiting = ['POST', 'PUT'].map((method) => http({ url: businessPath, method }))
  await flush()
  assert.equal(executions, 1)
  assert.equal(navigations.length, 1)
  assert.deepEqual(getWechatAgreementPrompt(), { version: published, service: '新正文', privacy: '新隐私政策' })
  finishWechatAgreementPrompt(true)
  await Promise.all(waiting)
  assert.equal(executions, 3)
  assert.equal(requests.filter(({ url }) => url.endsWith(confirmationPath)).length, 1)
})

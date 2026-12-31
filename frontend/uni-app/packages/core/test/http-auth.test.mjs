import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { setImmediate } from 'node:timers/promises'
import { pathToFileURL } from 'node:url'
import test from 'node:test'
import { build } from 'esbuild'

const TOKEN_URL = '/v1/base/token'
const WECHAT_SESSION_URL = '/v1/base/oauth/session'
const CONFIG_URL = '/v1/base/config'
const AGREEMENT_URL = '/v1/base/agreement/confirmation'
const PROFILE_URL = '/v1/app/auth/profile'
const MENU_URL = '/v1/app/base/menu'
const BILLS_URL = '/v1/app/ledger/bills'
const renewal = {
  token_type: 'Bearer',
  access_token: 'renewed',
  refresh_token: 'renewed-refresh',
  expires_in: 3600,
}

/** 加载真实请求层，并用内存和可控回调代替平台 API。 */
async function loadRuntime(t) {
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-uni-http-'))
  const output = resolve(root, 'http.mjs')
  const storage = new Map()
  const requests = []
  const modals = []
  const toasts = []
  const launches = []
  const navigations = []
  let requestInterceptor
  let wechatLoginCalls = 0
  const platform = {
    page: 'pages/ledger/bills/index',
    respondTo: (request) => request.success({ statusCode: 200, data: {} }),
    confirmModal: () => Promise.resolve({ confirm: true }),
    wechatLogin: () => Promise.resolve({ code: 'wechat-code' }),
  }

  const originalUni = globalThis.uni
  const originalPages = globalThis.getCurrentPages
  const originalWx = globalThis.wx
  t.after(() => {
    globalThis.uni = originalUni
    globalThis.getCurrentPages = originalPages
    globalThis.wx = originalWx
    rmSync(root, { recursive: true, force: true })
  })
  globalThis.getCurrentPages = () => [{ route: platform.page }]
  globalThis.wx = {
    login: () => {
      wechatLoginCalls++
      return platform.wechatLogin()
    },
  }
  globalThis.uni = {
    getStorageSync: (key) => storage.get(key),
    setStorageSync: (key, value) => storage.set(key, value),
    removeStorageSync: (key) => storage.delete(key),
    $emit() {},
    $off() {},
    $on() {},
    addInterceptor(name, interceptor) {
      if (name === 'request') requestInterceptor = interceptor
    },
    request(options) {
      requestInterceptor.invoke(options)
      requests.push(options)
      platform.respondTo(options)
    },
    showModal(options) {
      modals.push(options)
      return platform.confirmModal()
    },
    async showToast(options) {
      toasts.push(options)
    },
    onAppShow(callback) {
      platform.show = callback
    },
    async navigateTo(options) {
      navigations.push(options.url)
    },
    reLaunch(options) {
      launches.push(options.url)
    },
  }

  await build({
    stdin: {
      contents: `
        export * from './http.ts'
        export * from './auth.ts'
        export * from './wechat-session.ts'
        export { useUserStore } from '../stores/modules/user.ts'
        export { registerUserStoreExtension } from '../stores/modules/user.ts'
        export { LoginStatus } from '../rpc/base/v1/login.ts'
        export { createPinia } from 'pinia'
      `,
      resolveDir: resolve(import.meta.dirname, '../src/utils'),
    },
    bundle: true,
    platform: 'node',
    format: 'esm',
    outfile: output,
    define: { 'import.meta.env': '{}' },
    plugins: [
      {
        name: 'runtime-stubs',
        setup(builder) {
          builder.onResolve({ filter: /^\.\.\/(\.\.\/)?locales$/ }, () => ({
            path: 'locales',
            namespace: 'stub',
          }))
          builder.onResolve({ filter: /^\.\/navigation$/ }, () => ({
            path: 'navigation',
            namespace: 'stub',
          }))
          builder.onLoad({ filter: /.*/, namespace: 'stub' }, ({ path }) => ({
            contents:
              path === 'locales'
                ? `export const t = (key) => key
                   export const getLocaleRequestHeaders = () => ({})
                   export const applyCustomLocaleMessages = () => {}`
                : 'export const saveCurrentRoute = () => {}',
          }))
        },
      },
    ],
  })
  const runtime = await import(pathToFileURL(output).href)
  return {
    runtime,
    platform,
    storage,
    requests,
    modals,
    toasts,
    launches,
    navigations,
    getWechatLoginCalls: () => wechatLoginCalls,
    createUserStore: () => runtime.useUserStore(runtime.createPinia()),
    signIn(expires = 3600) {
      runtime.setToken('Bearer stale')
      runtime.setRefreshToken('stored-refresh')
      runtime.setTokenExpiresIn(expires)
    },
  }
}

test('静默恢复只请求已绑定账号并加载资料，不记录额外协议确认', async (t) => {
  const { runtime, platform, requests, modals, toasts, createUserStore, getWechatLoginCalls } =
    await loadRuntime(t)
  const user = createUserStore()
  let loginEvents = 0
  runtime.registerUserStoreExtension({
    onLogin: () => {
      loginEvents++
    },
  })
  user.rememberWechatLoginAgreement('current')
  runtime.rememberWechatRecovery('old-refresh')
  platform.respondTo = (request) => {
    const data = request.url.endsWith(WECHAT_SESSION_URL)
      ? { ...renewal, status: runtime.LoginStatus.LOGIN_STATUS_AUTHENTICATED }
      : request.url.endsWith(PROFILE_URL)
        ? { user_name: 'wechat-user' }
        : { items: [] }
    request.success({ statusCode: 200, data })
  }

  assert.equal(await user.restoreWechatSession('current'), true)
  assert.equal(getWechatLoginCalls(), 1)
  assert.equal(user.userInfo.user_name, 'wechat-user')
  assert.equal(user.isAuthenticated(), true)
  assert.equal(loginEvents, 1)
  assert.deepEqual(requests[0].data, {
    provider: 'wechatmini',
    code: 'wechat-code',
    existing_account_only: true,
    recovery_refresh_token: 'old-refresh',
    agreement_version: 'current',
  })
  assert.equal(requests[0].header['X-Agreement-Accepted'], undefined)
  assert.equal(
    requests.find((request) => request.url.endsWith(PROFILE_URL)).header.Authorization,
    'Bearer renewed',
  )
  assert.deepEqual([modals, toasts], [[], []])
})

test('未曾确认协议、协议变更、可续期或主动退出时不调用微信登录', async (t) => {
  const { runtime, createUserStore, getWechatLoginCalls } = await loadRuntime(t)
  const user = createUserStore()
  assert.equal(await user.restoreWechatSession('current'), false)
  user.rememberWechatLoginAgreement('previous')
  assert.equal(await user.restoreWechatSession('current'), false)
  user.rememberWechatLoginAgreement('current')
  runtime.setRefreshToken('stored-refresh')
  assert.equal(await user.restoreWechatSession('current'), false)
  await user.clearUserData()
  assert.equal(await createUserStore().restoreWechatSession('current'), false)
  assert.equal(getWechatLoginCalls(), 0)
})

test('未绑定、二次验证、改密要求与请求失败均保留游客身份且无提示', async (t) => {
  const { runtime, platform, requests, modals, toasts, createUserStore } = await loadRuntime(t)
  for (const [index, respondTo] of [
    (request) => request.success({ statusCode: 200, data: { binding_required: true } }),
    (request) =>
      request.success({
        statusCode: 200,
        data: { status: runtime.LoginStatus.LOGIN_STATUS_MFA_REQUIRED },
      }),
    (request) =>
      request.success({
        statusCode: 200,
        data: { ...renewal, status: runtime.LoginStatus.LOGIN_STATUS_PASSWORD_CHANGE_REQUIRED },
      }),
    (request) => request.success({ statusCode: 403, data: { message: '账号已禁用' } }),
    (request) => request.fail({ errMsg: 'request:fail' }),
  ].entries()) {
    const user = createUserStore()
    user.rememberWechatLoginAgreement('current')
    runtime.rememberWechatRecovery('old-refresh')
    platform.respondTo = respondTo
    if (index >= 3) await assert.rejects(user.restoreWechatSession('current'))
    else assert.equal(await user.restoreWechatSession('current'), false)
    assert.equal(runtime.getRefreshToken(), '')
    assert.equal(user.isAuthenticated(), false)
  }
  assert.equal(requests.length, 5)
  assert.deepEqual([modals, toasts], [[], []])
})

test('静默请求发出后退出或进入主动登录页，忽略晚到的登录结果', async (t) => {
  const { runtime, platform, createUserStore } = await loadRuntime(t)
  for (const abort of [
    (user) => user.clearUserData(),
    () => {
      platform.page = 'pages/login/login'
    },
  ]) {
    platform.page = 'pages/index/index'
    const user = createUserStore()
    user.rememberWechatLoginAgreement('current')
    runtime.rememberWechatRecovery('old-refresh')
    const pending = Promise.withResolvers()
    platform.respondTo = pending.resolve
    const restoring = user.restoreWechatSession('current')
    const request = await pending.promise
    await abort(user)
    request.success({
      statusCode: 200,
      data: { ...renewal, status: runtime.LoginStatus.LOGIN_STATUS_AUTHENTICATED },
    })
    assert.equal(await restoring, false)
    assert.equal(runtime.getToken(), '')
  }
})

test('uni-app 协议更新时共用确认页，退出保留会话，确认后再提交业务请求', async (t) => {
  const { runtime, platform, requests, navigations, createUserStore, signIn, storage } =
    await loadRuntime(t)
  const user = createUserStore()
  runtime.startWechatSession()
  signIn()
  user.rememberWechatLoginAgreement('previous')
  const config = {
    agreementVersion: 'current',
    serviceProtocol: '新服务条款',
    privacyProtocol: '新隐私政策',
    captchaType: 'digit',
  }
  platform.respondTo = (request) => {
    const data = request.url.endsWith(CONFIG_URL)
      ? { configs: Object.entries(config).map(([key, value]) => ({ key, value })) }
      : {}
    request.success({ statusCode: 200, data })
  }
  const cancelled = runtime.http({ url: BILLS_URL, method: 'POST' })
  await setImmediate()
  assert.deepEqual(runtime.getWechatAgreementPrompt(), {
    version: 'current',
    service: '新服务条款',
    privacy: '新隐私政策',
  })
  runtime.finishWechatAgreementPrompt(false)
  await assert.rejects(cancelled, runtime.AuthPromptError)
  assert.equal(storage.get('access_token'), 'Bearer stale')
  assert.equal(runtime.getWechatAgreement(), 'previous')

  const requestsWaiting = ['GET', 'POST'].map((method) => runtime.http({ url: BILLS_URL, method }))
  await setImmediate()
  assert.equal(navigations.length, 2)
  assert.equal(requests.filter(({ url }) => url.endsWith(BILLS_URL)).length, 0)
  runtime.finishWechatAgreementPrompt(true)
  await Promise.all(requestsWaiting)
  const confirmations = requests.filter(({ url }) => url.endsWith(AGREEMENT_URL))
  assert.equal(confirmations.length, 1)
  assert.deepEqual(confirmations[0].data, { site: 3, agreement_version: 'current' })
  assert.equal(requests.filter(({ url }) => url.endsWith(BILLS_URL)).length, 2)
  assert.equal(runtime.getWechatAgreement(), 'current')
})

test('uni-app 遇到服务端协议拦截时拒绝缓存旧正文，配置恢复后确认并继续', async (t) => {
  const { runtime, platform, requests, navigations, createUserStore, signIn } = await loadRuntime(t)
  const user = createUserStore()
  runtime.startWechatSession()
  signIn()
  let version = 'a'.repeat(64)
  let accepted = version
  let configOffline = false
  let executions = 0
  user.rememberWechatLoginAgreement(version)
  platform.respondTo = (request) => {
    if (request.url.endsWith(CONFIG_URL)) {
      if (configOffline) {
        request.fail({ errMsg: 'offline' })
        return
      }
      request.success({
        statusCode: 200,
        data: {
          configs: Object.entries({
            agreementVersion: version,
            serviceProtocol: version[0],
            privacyProtocol: '隐私政策',
            captchaType: 'digit',
          }).map(([key, value]) => ({ key, value })),
        },
      })
    } else if (request.url.endsWith(AGREEMENT_URL)) {
      assert.deepEqual(request.data, { site: 3, agreement_version: version })
      accepted = version
      request.success({ statusCode: 200, data: {} })
    } else if (accepted !== version) {
      request.success({
        statusCode: 409,
        data: { metadata: { agreement_confirmation_required: 'true' } },
      })
    } else {
      executions++
      request.success({ statusCode: 200, data: {} })
    }
  }
  await runtime.http({ url: BILLS_URL, method: 'POST' })
  version = 'b'.repeat(64)
  configOffline = true
  await assert.rejects(runtime.http({ url: BILLS_URL, method: 'POST' }), runtime.AuthPromptError)
  assert.equal(executions, 1)
  assert.equal(navigations.length, 0)
  assert.equal(requests.filter(({ url }) => url.endsWith(CONFIG_URL)).length, 2)
  configOffline = false
  const waiting = runtime.http({ url: BILLS_URL, method: 'POST' })
  await setImmediate()
  assert.equal(runtime.getWechatAgreementPrompt()?.service, 'b')
  runtime.finishWechatAgreementPrompt(true)
  await waiting
  assert.equal(accepted, version)
  assert.equal(executions, 2)
})

test('uni-app 并发业务请求等待同一次自然过期恢复', async (t) => {
  const { runtime, platform, requests, getWechatLoginCalls, createUserStore, signIn } =
    await loadRuntime(t)
  const user = createUserStore()
  runtime.startWechatSession()
  signIn(0)
  user.rememberWechatLoginAgreement('current')
  const config = {
    agreementVersion: 'current',
    serviceProtocol: '服务',
    privacyProtocol: '隐私',
    captchaType: 'digit',
  }
  runtime.registerUserStoreExtension({
    onLogin: () => runtime.http({ url: BILLS_URL, method: 'GET' }),
  })
  platform.respondTo = (request) => {
    if (request.url.endsWith(TOKEN_URL)) {
      request.success({ statusCode: 401, data: {} })
      return
    }
    const data = request.url.endsWith(CONFIG_URL)
      ? { configs: Object.entries(config).map(([key, value]) => ({ key, value })) }
      : request.url.endsWith(WECHAT_SESSION_URL)
        ? { ...renewal, status: runtime.LoginStatus.LOGIN_STATUS_AUTHENTICATED }
        : {}
    request.success({ statusCode: 200, data })
  }
  await Promise.all(['GET', 'POST'].map((method) => runtime.http({ url: BILLS_URL, method })))
  assert.equal(getWechatLoginCalls(), 1)
  assert.equal(requests.filter(({ url }) => url.endsWith(TOKEN_URL)).length, 1)
  assert.equal(requests.filter(({ url }) => url.endsWith(WECHAT_SESSION_URL)).length, 1)
  assert.equal(requests.filter(({ url }) => url.endsWith(BILLS_URL)).length, 3)
  assert.equal(requests.at(-1).header.Authorization, 'Bearer renewed')
})

test('游客与公共请求不携带访问令牌，登录页缺少会话时不弹窗', async (t) => {
  const { runtime, requests, modals, launches, storage, platform, signIn } = await loadRuntime(t)
  await runtime.http({ url: MENU_URL, method: 'GET', authMode: 'optional' })
  assert.equal(requests.at(-1).header.Authorization, undefined)
  signIn()
  platform.respondTo = (request) => request.success({ statusCode: 401, data: {} })
  await assert.rejects(runtime.http({ url: '/v1/base/session', method: 'POST' }))
  assert.equal(requests.at(-1).header.Authorization, undefined)
  assert.equal(storage.get('refresh_token'), 'stored-refresh')
  platform.page = 'pages/login/login'
  runtime.clearToken()
  await assert.rejects(runtime.getRequestAccessToken(), runtime.AuthPromptError)
  assert.equal(modals.length, 0)
  assert.equal(launches.length, 0)
})

test('访问令牌缺失时，可选鉴权仍能凭刷新令牌续期', async (t) => {
  const { runtime, platform, storage } = await loadRuntime(t)
  runtime.setRefreshToken('stored-refresh')
  platform.respondTo = (request) => {
    if (request.url.endsWith(TOKEN_URL)) {
      assert.equal(request.header.Authorization, undefined)
      request.success({ statusCode: 200, data: renewal })
      return
    }
    assert.equal(request.header.Authorization, 'Bearer renewed')
    request.success({ statusCode: 200, data: { authenticated: true } })
  }
  assert.deepEqual(await runtime.http({ url: MENU_URL, authMode: 'optional' }), {
    authenticated: true,
  })
  assert.equal(storage.get('refresh_token'), 'renewed-refresh')
})

test('后台和账单接口的 401 共用一次续期，迟到的 401 直接用轮换后的令牌重放', async (t) => {
  const { runtime, platform, requests, modals, signIn } = await loadRuntime(t)
  signIn()
  const staleRequests = []
  platform.respondTo = (request) => {
    if (request.url.endsWith(TOKEN_URL)) return
    if (request.header.Authorization === 'Bearer stale') {
      staleRequests.push(request)
    } else {
      assert.equal(request.header.Authorization, 'Bearer renewed')
      request.success({ statusCode: 200, data: { ok: true } })
    }
  }
  const menu = runtime.http({ url: MENU_URL, authMode: 'optional' })
  const bills = runtime.http({ url: BILLS_URL })
  const lateBills = runtime.http({ url: BILLS_URL })
  await setImmediate()
  assert.equal(staleRequests.length, 3)
  staleRequests[0].success({ statusCode: 200, data: { reason: 'UNAUTHENTICATED' } })
  staleRequests[1].success({ statusCode: 401, data: {} })
  await setImmediate()
  const refresh = requests.filter((request) => request.url.endsWith(TOKEN_URL))
  assert.equal(refresh.length, 1)
  assert.equal(refresh[0].header.Authorization, undefined)
  refresh[0].success({ statusCode: 200, data: renewal })
  assert.deepEqual(await menu, { ok: true })
  assert.deepEqual(await bills, { ok: true })
  staleRequests[2].success({ statusCode: 401, data: {} })
  assert.deepEqual(await lateBills, { ok: true })
  assert.equal(requests.filter((request) => request.url.endsWith(TOKEN_URL)).length, 1)
  assert.equal(modals.length, 0)
})

test('访问令牌过期后遇到续期超时，保留凭据且重新加载可以成功', async (t) => {
  const { runtime, platform, modals, storage, signIn } = await loadRuntime(t)
  signIn(-1)
  platform.respondTo = (request) => {
    assert.ok(request.url.endsWith(TOKEN_URL))
    request.fail({ errMsg: 'request:fail timeout' })
  }
  await assert.rejects(runtime.http({ url: BILLS_URL }), (error) => {
    return !runtime.isAuthExpiredError(error)
  })
  assert.equal(modals.length, 0)
  assert.equal(storage.get('refresh_token'), 'stored-refresh')
  platform.respondTo = (request) => {
    if (request.url.endsWith(TOKEN_URL)) {
      request.success({ statusCode: 200, data: renewal })
      return
    }
    assert.equal(request.header.Authorization, 'Bearer renewed')
    request.success({ statusCode: 200, data: {} })
  }
  await runtime.http({ url: BILLS_URL })
  assert.equal(storage.get('refresh_token'), 'renewed-refresh')
})

test('临时续期故障允许后台匿名读取，业务请求保留会话并提示本次错误', async (t) => {
  const { runtime, platform, modals, storage, signIn } = await loadRuntime(t)
  signIn()
  platform.respondTo = (request) => {
    if (request.url.endsWith(TOKEN_URL)) {
      request.success({ statusCode: 503, data: null })
    } else if (request.header.Authorization) {
      request.success({ statusCode: 401, data: {} })
    } else {
      request.success({ statusCode: 200, data: { anonymous: true } })
    }
  }
  assert.deepEqual(await runtime.http({ url: MENU_URL, authMode: 'optional' }), { anonymous: true })
  await assert.rejects(runtime.http({ url: BILLS_URL }), (error) => {
    return !runtime.isAuthExpiredError(error)
  })
  assert.equal(modals.length, 0)
  assert.equal(storage.get('refresh_token'), 'stored-refresh')
})

test('续期被明确拒绝时清理凭据，必要鉴权请求引导重登', async (t) => {
  const { runtime, platform, modals, launches, storage, signIn } = await loadRuntime(t)
  signIn(-1)
  platform.respondTo = (request) => request.success({ statusCode: 401, data: {} })
  let closeModal
  platform.confirmModal = () => new Promise((resolve) => (closeModal = resolve))
  const attempt = runtime.getRequestAccessToken()
  await setImmediate()
  assert.equal(modals.length, 1)
  assert.equal(storage.has('access_token'), false)
  assert.equal(storage.has('refresh_token'), false)
  closeModal({ confirm: true })
  await assert.rejects(attempt, runtime.AuthPromptError)
  assert.deepEqual(launches, ['/pages/login/login?redirect=1'])
})

test('关闭重登提示时清理无效的访问令牌', async (t) => {
  const { runtime, platform, launches, storage } = await loadRuntime(t)
  runtime.setToken('Bearer expired')
  platform.confirmModal = async () => ({ confirm: false })
  await assert.rejects(runtime.getRequestAccessToken(), runtime.AuthPromptError)
  assert.equal(storage.has('access_token'), false)
  assert.deepEqual(launches, ['/pages/login/login?redirect=1'])
})

test('403 和续期后仍返回 401 的接口都不会清掉可续期会话', async (t) => {
  const { runtime, platform, modals, requests, storage, signIn } = await loadRuntime(t)
  signIn()
  platform.respondTo = (request) => request.success({ statusCode: 403, data: null })
  await assert.rejects(runtime.http({ url: BILLS_URL }), (error) => {
    return !runtime.isAuthExpiredError(error)
  })
  assert.equal(requests.length, 1)

  platform.respondTo = (request) =>
    request.url.endsWith(TOKEN_URL)
      ? request.success({ statusCode: 200, data: renewal })
      : request.success({ statusCode: 401, data: null })
  await assert.rejects(runtime.http({ url: BILLS_URL }))
  assert.equal(requests.filter((request) => request.url.endsWith(TOKEN_URL)).length, 1)
  assert.equal(storage.get('refresh_token'), 'renewed-refresh')
  assert.equal(modals.length, 0)
})

test('退出或切换账号后，旧会话的续期结果不会写回或重放业务请求', async (t) => {
  const { runtime, platform, requests, storage, signIn, modals } = await loadRuntime(t)
  signIn(-1)
  platform.respondTo = () => {}
  const attempt = runtime.http({ url: BILLS_URL })
  await setImmediate()
  assert.ok(requests[0].url.endsWith(TOKEN_URL))
  runtime.clearToken()
  runtime.setToken('Bearer another-account')
  runtime.setRefreshToken('another-refresh')
  runtime.setTokenExpiresIn(3600)
  requests[0].success({ statusCode: 200, data: renewal })
  await assert.rejects(attempt)
  assert.equal(requests.length, 1)
  assert.equal(modals.length, 0)
  assert.equal(storage.get('refresh_token'), 'another-refresh')
})

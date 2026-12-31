/**
 * 添加拦截器:
 *   拦截 request 请求
 *   拦截 uploadFile 文件上传
 *
 */

import {
  clearToken,
  getRefreshToken,
  getSessionVersion,
  getToken,
  getWechatAgreementRevision,
  hasValidToken,
  rememberWechatRecovery,
  prepareWechatRequest,
  retryAfterWechatAgreement,
  setRefreshToken,
  setToken,
  setTokenExpiresIn,
  shouldRefreshToken,
} from './auth'
import { saveCurrentRoute } from './navigation'
import { getLocaleRequestHeaders, t } from '../locales'

const apiBasePath = import.meta.env.VITE_APP_BASE_API || '/api'
const apiTargetUrl = import.meta.env.VITE_APP_API_URL || ''
const normalizedApiBasePath = apiBasePath.startsWith('/') ? apiBasePath : `/${apiBasePath}`

export let sourceClient = 'uni-h5'
// #ifdef MP-WEIXIN
sourceClient = 'uni-weapp'
// #endif

/**
 * H5 开发环境优先走同源代理，避免浏览器直接请求后端产生跨域。
 * 其它平台继续使用显式配置的后端地址。
 */
const requestOrigin =
  typeof window !== 'undefined' && window.location?.protocol?.startsWith('http')
    ? ''
    : apiTargetUrl.replace(/\/$/, '')
const baseURL = `${requestOrigin}${normalizedApiBasePath}`
export const requestBaseURL = baseURL
/** 站点根地址（不含 API 基础路径），供事件流等非 API 端点复用。 */
export const siteBaseURL =
  typeof window !== 'undefined' && window.location?.protocol?.startsWith('http')
    ? window.location.origin
    : apiTargetUrl.replace(/\/$/, '')
const SESSION_URL = '/v1/base/session'
const REFRESH_TOKEN_URL = '/v1/base/token'
const CAPTCHA_URL = '/v1/base/captcha'
const CONFIG_URL = '/v1/base/config'
const LANGUAGE_URL = '/v1/base/language'
const SECRET_PUBLIC_KEY_URL = '/v1/base/secret-public-key'
// 认证公共接口不携带访问令牌。
const NO_AUTH_URL_SET = new Set([
  SESSION_URL,
  REFRESH_TOKEN_URL,
  CAPTCHA_URL,
  CONFIG_URL,
  LANGUAGE_URL,
  SECRET_PUBLIC_KEY_URL,
])

const AUTH_SILENT_LOGOUT_EVENT = 'auth:silent-logout'

export type AuthMode = 'none' | 'optional' | 'required'

type HttpRequestOptions = UniApp.RequestOptions & {
  /** none: 游客接口；optional: 可选登录；required: 必须登录。 */
  authMode?: AuthMode
  /** 后台请求可交由调用方处理失败，关闭通用错误提示。 */
  showError?: boolean
  skipWechatPreparation?: boolean
}

/** 认证缺失或失效错误：抛出前请求层已弹窗引导重新登录，页面侧无需重复提示。 */
export class AuthPromptError extends Error {
  constructor() {
    super(t('core.auth.session_expired'))
    this.name = 'AuthPromptError'
  }
}

/** 判断错误是否为登录态失效，403 仅表示权限不足。 */
export function isAuthExpiredError(error: unknown): boolean {
  if (error && typeof error === 'object') {
    const response = error as { statusCode?: number; data?: unknown }
    if (response.statusCode === 401) return true
    if (response.statusCode !== 403 && isUnauthenticatedResponse(response.data)) return true
  }
  return error instanceof AuthPromptError
}

// 添加拦截器
const httpInterceptor = {
  // 拦截前触发
  invoke(options: HttpRequestOptions) {
    const authMode = resolveAuthMode(options, options.url)
    // 1. 相对接口地址只拼接一次基础路径，兼容 HMR 等场景下拦截器重复注册。
    if (
      !options.url.startsWith('http') &&
      options.url !== baseURL &&
      !options.url.startsWith(`${baseURL}/`)
    ) {
      options.url = baseURL + options.url
    }
    // 2. 请求超时，普通请求默认 10s；流式等长连接可自行传入更长超时。
    options.timeout = options.timeout || 10000
    // 3. 添加当前客户端平台标识
    options.header = {
      ...getLoginAgreementHeaders(),
      ...options.header,
      'source-client': sourceClient,
      ...getLocaleRequestHeaders(),
    }
    // 4. 添加 token 请求头标识
    const accessToken = getToken()
    if (authMode !== 'none' && options.header.Authorization !== 'no-auth' && accessToken) {
      options.header.Authorization = accessToken
    } else {
      delete options.header.Authorization
    }
  },
}
uni.addInterceptor('request', httpInterceptor)
uni.addInterceptor('uploadFile', httpInterceptor)

type Data = {
  code?: string | number
  message?: string
  reason?: string | number
}

// 新错误模型下，认证与鉴权只保留两类顶层原因。
const authErrorCodeSet = new Set(['401', '403'])
const authErrorReasonSet = new Set(['UNAUTHENTICATED', 'PERMISSION_DENIED'])

/** 识别响应体中的认证失效/无权限错误，兼容数字 code 与顶层 reason 两种形态。 */
function isAuthErrorResponse(data: unknown) {
  if (!data || typeof data !== 'object') {
    return false
  }

  const response = data as Data
  const code = response.code !== undefined ? String(response.code) : ''
  const reason = response.reason !== undefined ? String(response.reason) : ''

  return (
    authErrorCodeSet.has(code) || authErrorCodeSet.has(reason) || authErrorReasonSet.has(reason)
  )
}

/** 识别响应体中的登录态失效（401/UNAUTHENTICATED）；403 属权限问题，不应触发重新登录。 */
function isUnauthenticatedResponse(data: unknown) {
  if (!data || typeof data !== 'object') {
    return false
  }

  const response = data as Data
  const code = response.code !== undefined ? String(response.code) : ''
  const reason = response.reason !== undefined ? String(response.reason) : ''

  return code === '401' || reason === '401' || reason === 'UNAUTHENTICATED'
}

// 当前请求属于公共认证接口时，不应自动附带登录态。
function isNoAuthRequest(url: string) {
  return NO_AUTH_URL_SET.has(url)
}

/** 推导请求认证模式：显式指定优先，其次 no-auth 头或公共认证接口视为免登录，默认必须登录。 */
function resolveAuthMode(options: HttpRequestOptions, url: string): AuthMode {
  if (options.authMode) {
    return options.authMode
  }
  if (options.header?.Authorization === 'no-auth' || isNoAuthRequest(url)) {
    return 'none'
  }
  return 'required'
}

/** 发送请求，统一处理续期、单次重放和错误提示。 */
export function http<T>(options: HttpRequestOptions): Promise<T> {
  return sendRequest<T>(options, resolveAuthMode(options, options.url))
}

/** 仅在当前会话内重放认证失败的请求。 */
async function sendRequest<T>(
  options: HttpRequestOptions,
  authMode: AuthMode,
  authRetried = false,
  agreementRetried = false,
): Promise<T> {
  if (
    !authRetried &&
    !agreementRetried &&
    authMode === 'required' &&
    !options.skipWechatPreparation &&
    (await prepareWechatRequest(options.showError !== false)) === false
  ) {
    throw new AuthPromptError()
  }
  const sessionVersion = getSessionVersion()
  const accessToken = authRetried ? getToken() : await getAccessTokenByMode(authMode)
  if (accessToken && sessionVersion !== getSessionVersion()) {
    throw new Error(t('common.message.request_error'))
  }

  const agreementRevision = getWechatAgreementRevision()
  const response = await new Promise<UniApp.RequestSuccessCallbackResult>((resolve, reject) => {
    uni.request({
      ...options,
      authMode: accessToken ? authMode : 'none',
      success: resolve,
      fail: reject,
    } as HttpRequestOptions)
  }).catch((error) => {
    if (options.showError !== false) {
      void uni.showToast({ icon: 'none', title: t('common.message.network_error') })
    }
    throw error
  })
  const data = response.data as Data | null | undefined
  if (
    accessToken &&
    !agreementRetried &&
    !options.skipWechatPreparation &&
    options.showError !== false
  ) {
    const retry = await retryAfterWechatAgreement(
      response.statusCode,
      data,
      sessionVersion,
      agreementRevision,
    )
    if (retry) return sendRequest<T>(options, authMode, authRetried, true)
    if (retry === false) throw new AuthPromptError()
  }
  const ok = response.statusCode >= 200 && response.statusCode < 300
  const unauthorized = response.statusCode === 401 || (ok && isUnauthenticatedResponse(data))
  if (unauthorized && accessToken) {
    if (sessionVersion !== getSessionVersion()) throw response
    if (!authRetried && getRefreshToken()) {
      try {
        // 迟到的 401 可能属于已经轮换的访问令牌，直接用新令牌重放。
        if (accessToken === getToken() || !hasValidToken()) await handleTokenRefresh()
      } catch (error) {
        if (!isRefreshTokenUnauthorized(error)) {
          if (authMode === 'optional' && sessionVersion === getSessionVersion()) {
            return sendRequest<T>(options, 'none')
          }
          throw new Error(t('common.message.request_error'))
        }
      }
      if (sessionVersion === getSessionVersion() && hasValidToken()) {
        return sendRequest<T>(options, authMode, true, agreementRetried)
      }
    }
    if (
      !authRetried &&
      authMode === 'required' &&
      !getRefreshToken() &&
      !getToken() &&
      !options.skipWechatPreparation
    ) {
      const prepared = await prepareWechatRequest(options.showError !== false)
      if (prepared && hasValidToken())
        return sendRequest<T>(options, authMode, true, agreementRetried)
      if (prepared === false) throw new AuthPromptError()
    }
    if (getToken() && sessionVersion !== getSessionVersion()) throw response
    // 续期成功后的单个接口拒绝访问时保留会话，可选鉴权仍允许匿名读取。
    if (!getRefreshToken()) {
      if (getToken() === accessToken) silentClearAuthData()
      if (authMode === 'required') void promptRelogin()
    }
    if (authMode === 'optional') return sendRequest<T>(options, 'none')
    throw response
  }
  if (ok && !unauthorized && !isAuthErrorResponse(data)) return response.data as T

  if (options.showError !== false) {
    void uni.showToast({ icon: 'none', title: data?.message || t('common.message.request_error') })
  }
  throw response
}

let pendingRefresh: { token: string; promise: Promise<void> } | undefined
let isPromptingRelogin = false

/** 获取请求可用访问令牌，供 direct stream 等非 uni.request 场景复用。 */
export async function getRequestAccessToken(authMode: AuthMode = 'required') {
  if (authMode === 'required' && (await prepareWechatRequest(true)) === false) {
    throw new AuthPromptError()
  }
  return getAccessTokenByMode(authMode)
}

/** 触发登录失效处理，供 direct stream 等非 uni.request 场景复用。 */
export function handleAuthExpired(authMode: AuthMode = 'required') {
  if (authMode === 'required') {
    void promptRelogin()
    return
  }
  if (authMode === 'optional' && !getRefreshToken()) silentClearAuthData()
}

/** 同一时刻只发起一次令牌轮换。 */
function handleTokenRefresh(): Promise<void> {
  const refreshToken = getRefreshToken()
  if (pendingRefresh?.token === refreshToken) return pendingRefresh.promise

  const sessionVersion = getSessionVersion()
  const promise = refreshAccessTokenWithCrossTabLock(refreshToken)
    .catch((error) => {
      // 在途刷新失败不能清掉随后建立或已经轮换的会话。
      if (
        sessionVersion === getSessionVersion() &&
        refreshToken === getRefreshToken() &&
        isRefreshTokenUnauthorized(error)
      ) {
        // #ifdef MP-WEIXIN
        rememberWechatRecovery(refreshToken)
        // #endif
        silentClearAuthData()
      }
      throw error
    })
    .finally(() => {
      if (pendingRefresh?.promise === promise) pendingRefresh = undefined
    })
  pendingRefresh = { token: refreshToken, promise }
  return promise
}

/** 供流式请求在 401 后强制续签一次；成功后用 getRequestAccessToken 取新令牌重放。 */
export function refreshSessionToken() {
  return handleTokenRefresh()
}

type WebLocksManager = {
  request: (name: string, callback: () => Promise<void>) => Promise<void>
}

/** H5 端用 Web Locks 串行化跨标签页的刷新令牌轮换，避免并发刷新在后端轮换式刷新下互相踢下线。 */
async function refreshAccessTokenWithCrossTabLock(refreshToken: string) {
  const locks =
    typeof navigator !== 'undefined'
      ? (navigator as unknown as { locks?: WebLocksManager }).locks
      : undefined
  if (locks) {
    await locks.request('kratos-uni-app:refresh-token', () => refreshAccessToken(refreshToken))
    return
  }
  await refreshAccessToken(refreshToken)
}

/** 判断刷新失败是否源于刷新令牌被服务端明确拒绝；其余失败一律保留本地登录态。 */
function isRefreshTokenUnauthorized(error: unknown) {
  if (!error || typeof error !== 'object') {
    return false
  }
  const response = error as { statusCode?: number; data?: unknown }
  if (typeof response.statusCode !== 'number') {
    return false
  }
  return (
    response.statusCode === 401 ||
    (response.statusCode >= 200 &&
      response.statusCode < 300 &&
      isUnauthenticatedResponse(response.data))
  )
}

/** 取得可用令牌，临时续期失败时保留凭据，允许后续请求重试。 */
async function getAccessTokenByMode(authMode: AuthMode): Promise<string> {
  if (authMode === 'none') return ''

  if (shouldRefreshToken()) {
    const sessionVersion = getSessionVersion()
    try {
      await handleTokenRefresh()
    } catch (error) {
      if (sessionVersion !== getSessionVersion() && getRefreshToken()) {
        if (authMode === 'optional') return ''
        throw new Error(t('common.message.request_error'))
      }
      if (hasValidToken()) return getToken()
      if (authMode === 'optional') return ''
      if (!isRefreshTokenUnauthorized(error) || getRefreshToken()) {
        throw new Error(t('common.message.request_error'))
      }
      await promptRelogin()
      throw new AuthPromptError()
    }
    if (sessionVersion !== getSessionVersion()) {
      if (authMode === 'optional') return ''
      throw new Error(t('common.message.request_error'))
    }
  }

  if (hasValidToken()) return getToken()
  if (authMode === 'optional') return ''
  await promptRelogin()
  throw new AuthPromptError()
}

/** 调用续期接口，只更新发起请求时对应的会话。 */
async function refreshAccessToken(refreshToken: string) {
  if (!refreshToken) throw new Error('refresh token missing')
  if (getRefreshToken() !== refreshToken) return
  const sessionVersion = getSessionVersion()

  const response = await new Promise<UniApp.RequestSuccessCallbackResult>((resolve, reject) => {
    uni.request({
      url: REFRESH_TOKEN_URL,
      method: 'POST',
      data: { refresh_token: refreshToken },
      header: {
        Authorization: 'no-auth',
        'source-client': sourceClient,
        ...getLocaleRequestHeaders(),
      },
      success: resolve,
      fail: reject,
    })
  })
  if (sessionVersion !== getSessionVersion() || refreshToken !== getRefreshToken()) return

  const responseData = response.data as {
    token_type?: string
    access_token?: string
    refresh_token?: string
    expires_in?: number
  } | null

  if (
    response.statusCode < 200 ||
    response.statusCode >= 300 ||
    isAuthErrorResponse(responseData)
  ) {
    throw response
  }

  const {
    token_type,
    access_token,
    refresh_token: nextRefreshToken,
    expires_in,
  } = responseData ?? {}

  if (!token_type || !access_token || !nextRefreshToken || !expires_in) {
    throw new Error('refresh token response invalid')
  }

  setToken(`${token_type} ${access_token}`)
  setRefreshToken(nextRefreshToken, true)
  setTokenExpiresIn(expires_in)
}

/** 会话过期弹窗等待时长：H5 端路由切换会卸载弹窗且 Promise 永不结算，超时释放避免提示永久卡死。 */
const RELOGIN_PROMPT_TIMEOUT = 60_000

/** 业务页提示重新登录；登录页只清理残留登录态，避免后台请求触发循环弹窗。 */
async function promptRelogin() {
  // 只在无法继续续期时提示重登，避免瞬时断网或旧请求打断会话。
  if (hasValidToken() || getRefreshToken()) {
    return
  }
  const pages = getCurrentPages()
  if (pages[pages.length - 1]?.route === 'pages/login/login') {
    if (getToken() || getRefreshToken() || uni.getStorageSync('user')) {
      silentClearAuthData()
    }
    return
  }
  if (isPromptingRelogin) {
    return
  }
  isPromptingRelogin = true
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    const modalRes = await Promise.race([
      // 按钮文案复用通用确认键：平台对 confirmText 限制 4 个汉字/8 字符，长文案会被整体拒绝。
      uni
        .showModal({
          title: t('common.title.notice'),
          content: t('core.auth.session_expired'),
          showCancel: false,
          confirmText: t('common.action.confirm'),
        })
        .catch(() => ({ confirm: false })),
      new Promise<{ confirm: boolean }>((resolve) => {
        timer = setTimeout(() => resolve({ confirm: false }), RELOGIN_PROMPT_TIMEOUT)
      }),
    ])

    // 小程序端在弹窗关闭后留出时间，让页面跳转生效。
    if (modalRes?.confirm) await new Promise((resolve) => setTimeout(resolve, 80))
    if (!hasValidToken() && !getRefreshToken()) await clearUserData()
  } finally {
    if (timer !== undefined) clearTimeout(timer)
    isPromptingRelogin = false
  }
}

/** 静默清理本地登录态并广播登出事件，供界面同步退出而不发起跳转。 */
function silentClearAuthData() {
  clearToken()
  uni.removeStorageSync('user')
  uni.$emit(AUTH_SILENT_LOGOUT_EVENT)
}

/** 清理失效认证并进入携带本次业务回跳标记的登录页。 */
async function clearUserData() {
  clearToken()
  uni.removeStorageSync('user')
  saveCurrentRoute()
  // token 失效时直接重启页面栈，避免小程序历史页残留。
  uni.reLaunch({
    url: '/pages/login/login?redirect=1',
    fail: () => {
      uni.redirectTo({ url: '/pages/login/login?redirect=1' })
    },
  })
}

/** 当前登录流程主动确认的协议摘要，完成认证后清除。 */
let acceptedAgreementVersion = ''
let agreementAcceptedAt = 0

/** 由已通过现有协议确认的用户事件记录摘要，不改变页面勾选状态。 */
export function setLoginAgreement(version: string) {
  acceptedAgreementVersion = version
  agreementAcceptedAt = Date.now()
}

/** 仅为有效的本次确认提供审计请求头。 */
function getLoginAgreementHeaders(): Record<string, string> {
  if (
    !/^[a-f0-9]{64}$/.test(acceptedAgreementVersion) ||
    Date.now() - agreementAcceptedAt > 10 * 60 * 1000
  )
    return {}
  return {
    'X-Agreement-Accepted': 'true',
    'X-Agreement-Version': acceptedAgreementVersion,
    'X-Agreement-Site': '3',
  }
}

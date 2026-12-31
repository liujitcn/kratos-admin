// 访问 token 缓存的 key
const ACCESS_TOKEN_KEY = 'access_token'
// 访问 token 缓存的 key的有效期
const ACCESS_TOKEN_EXPIRES_IN = 'expiresIn'
// 刷新 token 缓存的 key
const REFRESH_TOKEN_KEY = 'refresh_token'
const WECHAT_AGREEMENT_KEY = 'kratos-uni-app:wechat-login-agreement'
const WECHAT_RECOVERY_KEY = 'kratos-uni-app:wechat-recovery'

const TOKEN_REFRESH_THRESHOLD = 5 * 60 * 1000
let sessionVersion = 0

/** 区分当前进程中的登录会话，令牌轮换不改变会话版本。 */
function getSessionVersion(): number {
  return sessionVersion
}

/** 读取本地缓存的访问令牌（含类型前缀）。 */
function getToken(): string {
  return uni.getStorageSync(ACCESS_TOKEN_KEY) || ''
}

/** 保存访问令牌到本地缓存。 */
function setToken(token: string) {
  uni.setStorageSync(ACCESS_TOKEN_KEY, token)
}

/** 读取访问令牌的绝对过期时间戳（毫秒）。 */
function getTokenExpiresIn(): number {
  const s = uni.getStorageSync(ACCESS_TOKEN_EXPIRES_IN) || ''
  return Number(s)
}

/** 把服务端返回的有效期秒数换算为绝对过期时间戳后保存。 */
function setTokenExpiresIn(expires_in: number) {
  // 获取当前时间（毫秒）
  const d = new Date().getTime() + expires_in * 1000
  uni.setStorageSync(ACCESS_TOKEN_EXPIRES_IN, String(d))
}

/** 读取本地缓存的刷新令牌。 */
function getRefreshToken(): string {
  return uni.getStorageSync(REFRESH_TOKEN_KEY) || ''
}

/** 保存刷新令牌，重新登录时更新会话版本。 */
function setRefreshToken(token: string, rotated = false) {
  uni.setStorageSync(REFRESH_TOKEN_KEY, token)
  if (!rotated) {
    sessionVersion++
    clearWechatLogin()
  }
}

/** 清空全部本地登录令牌（访问令牌、刷新令牌、过期时间）。 */
function clearToken() {
  sessionVersion++
  uni.removeStorageSync(ACCESS_TOKEN_KEY)
  uni.removeStorageSync(REFRESH_TOKEN_KEY)
  uni.removeStorageSync(ACCESS_TOKEN_EXPIRES_IN)
}

/** 判断本地访问令牌是否仍在有效期内。 */
function hasValidToken(): boolean {
  const token = getToken()
  const expiresIn = getTokenExpiresIn()
  return Boolean(token && expiresIn && expiresIn > new Date().getTime())
}

/** 判断是否有刷新令牌且访问令牌缺失、过期或即将过期。 */
function shouldRefreshToken(): boolean {
  return Boolean(
    getRefreshToken() &&
      (!hasValidToken() || getTokenExpiresIn() - Date.now() <= TOKEN_REFRESH_THRESHOLD),
  )
}

export {
  getToken,
  setToken,
  clearToken,
  getRefreshToken,
  getSessionVersion,
  setRefreshToken,
  setTokenExpiresIn,
  getTokenExpiresIn,
  hasValidToken,
  shouldRefreshToken,
}

/** 当前设备最近一次主动确认的微信小程序协议版本。 */
export function getWechatAgreement(): string {
  return uni.getStorageSync(WECHAT_AGREEMENT_KEY) || ''
}

/** 记住已由服务端确认的微信小程序协议。 */
export function setWechatAgreement(version: string) {
  if (version) {
    uni.setStorageSync(WECHAT_AGREEMENT_KEY, version)
    wechatAgreementRevision++
  }
}

/** 保留已失效的微信刷新凭据，服务端仅接受自然过期的原会话。 */
export function rememberWechatRecovery(token: string) {
  if (getWechatAgreement()) uni.setStorageSync(WECHAT_RECOVERY_KEY, token)
}

/** 读取待恢复凭据，不把它当作登录状态或刷新凭据。 */
export function getWechatRecovery(): string {
  return uni.getStorageSync(WECHAT_RECOVERY_KEY) || ''
}

/** 清除不可恢复的旧凭据。 */
export function clearWechatRecovery() {
  uni.removeStorageSync(WECHAT_RECOVERY_KEY)
}

/** 主动退出或切换账号时移除本机的微信恢复记录。 */
export function clearWechatLogin() {
  uni.removeStorageSync(WECHAT_AGREEMENT_KEY)
  clearWechatRecovery()
}

type PrepareWechat = (interactive: boolean, forceAgreement: boolean) => Promise<boolean>
let prepareWechat: PrepareWechat | undefined
let wechatAgreementRevision = 0

/** 由小程序底座接入会话恢复及协议确认。 */
export function registerWechatRequestHandler(handler: PrepareWechat) {
  prepareWechat = handler
}

/** 自动恢复需要历史确认记录，服务端要求确认时也支持缺少本地记录的有效会话。 */
export function prepareWechatRequest(interactive: boolean, forceAgreement = false) {
  if (!prepareWechat) return undefined
  if (
    forceAgreement
      ? hasValidToken() || getRefreshToken()
      : getWechatAgreement() && (getRefreshToken() || getWechatRecovery())
  ) {
    return prepareWechat(interactive, forceAgreement)
  }
  return undefined
}

/** 获取本次请求前的确认次数，用于合并迟到的协议拦截响应。 */
export function getWechatAgreementRevision() {
  return wechatAgreementRevision
}

/** 仅在原会话内处理后端业务拦截，收到明确标记后才允许重放请求。 */
export async function retryAfterWechatAgreement(
  status: number,
  data: unknown,
  session: number,
  revision: number,
) {
  if (status !== 409 || session !== getSessionVersion() || !prepareWechat) return undefined
  if (typeof data === 'string') {
    try {
      data = JSON.parse(data)
    } catch {
      return undefined
    }
  }
  const error = data as { metadata?: Record<string, string> } | null | undefined
  if (error?.metadata?.agreement_confirmation_required !== 'true') return undefined
  if (revision === wechatAgreementRevision && (await prepareWechatRequest(true, true)) !== true)
    return false
  return session === getSessionVersion()
}

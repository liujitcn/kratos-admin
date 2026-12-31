import Taro from '@tarojs/taro'

const ACCESS_TOKEN_KEY = 'access_token'
const ACCESS_TOKEN_EXPIRES_IN = 'expiresIn'
const REFRESH_TOKEN_KEY = 'refresh_token'
const WECHAT_AGREEMENT_KEY = 'kratos-taro-app:wechat-login-agreement'
const WECHAT_RECOVERY_KEY = 'kratos-taro-app:wechat-recovery'
const TOKEN_REFRESH_THRESHOLD = 5 * 60 * 1000
let sessionVersion = 0

/** 区分当前进程中的登录会话，续期不改变会话版本。 */
export function getSessionVersion(): number {
  return sessionVersion
}

/** 读取访问令牌。 */
export function getToken(): string {
  return Taro.getStorageSync<string>(ACCESS_TOKEN_KEY) || ''
}

/** 保存访问令牌。 */
export function setToken(token: string): void {
  Taro.setStorageSync(ACCESS_TOKEN_KEY, token)
}

/** 读取访问令牌过期时间戳。 */
export function getTokenExpiresIn(): number {
  return Number(Taro.getStorageSync<string>(ACCESS_TOKEN_EXPIRES_IN) || '')
}

/** 按后端返回的秒数保存访问令牌过期时间。 */
export function setTokenExpiresIn(expiresIn: number): void {
  Taro.setStorageSync(ACCESS_TOKEN_EXPIRES_IN, String(Date.now() + expiresIn * 1000))
}

/** 读取刷新令牌。 */
export function getRefreshToken(): string {
  return Taro.getStorageSync<string>(REFRESH_TOKEN_KEY) || ''
}

/** 保存刷新令牌，重新登录时更新会话版本。 */
export function setRefreshToken(token: string, rotated = false): void {
  Taro.setStorageSync(REFRESH_TOKEN_KEY, token)
  if (!rotated) {
    sessionVersion++
    clearWechatLogin()
  }
}

/** 清理本地认证令牌。 */
export function clearToken(): void {
  sessionVersion++
  Taro.removeStorageSync(ACCESS_TOKEN_KEY)
  Taro.removeStorageSync(REFRESH_TOKEN_KEY)
  Taro.removeStorageSync(ACCESS_TOKEN_EXPIRES_IN)
}

/** 判断本地访问令牌是否仍在有效期内。 */
export function hasValidToken(): boolean {
  const expiresIn = getTokenExpiresIn()
  return Boolean(getToken() && expiresIn && expiresIn > Date.now())
}

/** 判断有无可用于恢复缺失、过期或即将过期访问令牌的刷新令牌。 */
export function shouldRefreshToken(): boolean {
  return Boolean(
    getRefreshToken() &&
      (!hasValidToken() || getTokenExpiresIn() - Date.now() <= TOKEN_REFRESH_THRESHOLD),
  )
}

/** 当前设备最近一次主动确认的微信小程序协议版本。 */
export function getWechatAgreement(): string {
  return Taro.getStorageSync(WECHAT_AGREEMENT_KEY) || ''
}

/** 记住已由服务端确认的微信小程序协议。 */
export function setWechatAgreement(version: string) {
  if (version) {
    Taro.setStorageSync(WECHAT_AGREEMENT_KEY, version)
    wechatAgreementRevision++
  }
}

/** 保留已失效的微信刷新凭据，服务端仅接受自然过期的原会话。 */
export function rememberWechatRecovery(token: string) {
  if (getWechatAgreement()) Taro.setStorageSync(WECHAT_RECOVERY_KEY, token)
}

/** 读取待恢复凭据，不把它当作登录状态或刷新凭据。 */
export function getWechatRecovery(): string {
  return Taro.getStorageSync(WECHAT_RECOVERY_KEY) || ''
}

/** 清除不可恢复的旧凭据。 */
export function clearWechatRecovery() {
  Taro.removeStorageSync(WECHAT_RECOVERY_KEY)
}

/** 主动退出或切换账号时移除本机的微信恢复记录。 */
export function clearWechatLogin() {
  Taro.removeStorageSync(WECHAT_AGREEMENT_KEY)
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
  if (forceAgreement ? hasValidToken() || getRefreshToken() : getWechatAgreement() && (getRefreshToken() || getWechatRecovery())) {
    return prepareWechat(interactive, forceAgreement)
  }
  return undefined
}

/** 获取本次请求前的确认次数，用于合并迟到的协议拦截响应。 */
export function getWechatAgreementRevision() {
  return wechatAgreementRevision
}

/** 仅在原会话内处理后端业务拦截，收到明确标记后才允许重放请求。 */
export async function retryAfterWechatAgreement(status: number, data: unknown, session: number, revision: number) {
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
  if (revision === wechatAgreementRevision && (await prepareWechatRequest(true, true)) !== true) return false
  return session === getSessionVersion()
}

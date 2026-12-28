import Taro from '@tarojs/taro'

const ACCESS_TOKEN_KEY = 'access_token'
const ACCESS_TOKEN_EXPIRES_IN = 'expiresIn'
const REFRESH_TOKEN_KEY = 'refresh_token'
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
  if (!rotated) sessionVersion++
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

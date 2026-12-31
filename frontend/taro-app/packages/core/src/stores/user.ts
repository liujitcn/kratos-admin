import Taro, { getCurrentPages } from '@tarojs/taro'
import { create } from 'zustand'
import { defLoginService } from '../api/base/v1/login'
import { defOauthService } from '../api/base/v1/oauth'
import { defAuthService } from '../api/system/app/v1/auth'
import { LoginStatus, type LoginRequest, type LoginResponse } from '../rpc/base/v1/login'
import type { VerifyMfaRequest } from '../rpc/base/v1/mfa'
import { defMfaService } from '../api/base/v1/mfa'
import type {
  BindOauthSessionRequest,
  CreateOauthSessionRequest,
  CreateOauthSessionResponse,
} from '../rpc/base/v1/oauth'
import type { UserProfileForm } from '../rpc/system/app/v1/auth'
import {
  clearToken,
  getRefreshToken,
  getSessionVersion,
  clearWechatLogin,
  clearWechatRecovery,
  getWechatAgreement,
  getWechatRecovery,
  setWechatAgreement,
  hasValidToken,
  setRefreshToken,
  setToken,
  setTokenExpiresIn,
} from '../utils/auth'
import { AUTH_SILENT_LOGOUT_EVENT, refreshSessionToken } from '../utils/http'
import { useSettingStore } from './setting'

const USER_STORAGE_KEY = 'user'

/** 用户状态扩展生命周期处理器。 */
export interface UserStoreExtension {
  /** 登录令牌保存完成后执行。 */
  onLogin?: () => void | Promise<void>
  /** 用户主动登出并清理本地状态后执行。 */
  onLogout?: () => void | Promise<void>
  /** 令牌失效并静默清理本地状态后执行。 */
  onSilentLogout?: () => void | Promise<void>
}

/** 用户状态及操作。 */
export interface UserStoreState {
  userInfo?: UserProfileForm
  hydrated: boolean
  hydrate: () => void
  isAuthenticated: () => boolean
  applyLoginToken: (data: LoginResponse | CreateOauthSessionResponse, quiet?: boolean) => Promise<void>
  login: (request: LoginRequest) => Promise<LoginResponse>
  verifyMfa: (request: VerifyMfaRequest) => Promise<LoginResponse>
  createOauthSession: (
    request: CreateOauthSessionRequest,
  ) => Promise<CreateOauthSessionResponse>
  /** 记录当前设备已主动确认并完成微信登录的协议版本。 */
  rememberWechatLoginAgreement: (version: string) => void
  /** 静默恢复已绑定的微信会话。 */
  restoreWechatSession: (agreementVersion: string, confirmAgreement?: boolean) => Promise<boolean>
  bindOauthSession: (request: BindOauthSessionRequest) => Promise<CreateOauthSessionResponse>
  getUserProfile: (quiet?: boolean) => Promise<UserProfileForm>
  logout: () => Promise<void>
  refreshToken: () => Promise<void>
  clearUserData: () => Promise<void>
  silentLogout: () => void
  ensureAuthenticated: () => boolean
}

const userStoreExtensions = new Set<UserStoreExtension>()
let eventBridgeStarted = false

/** 注册用户 Store 的业务扩展，返回注销函数。 */
export function registerUserStoreExtension(extension: UserStoreExtension): () => void {
  userStoreExtensions.add(extension)
  return () => userStoreExtensions.delete(extension)
}

async function runUserStoreExtensions(event: keyof UserStoreExtension): Promise<void> {
  for (const extension of userStoreExtensions) {
    try {
      await extension[event]?.()
    } catch (error) {
      console.warn(`user store ${event} extension failed`, error)
    }
  }
}

function persistUserInfo(userInfo?: UserProfileForm): void {
  if (userInfo) Taro.setStorageSync(USER_STORAGE_KEY, { userInfo })
  else Taro.removeStorageSync(USER_STORAGE_KEY)
}

/** 仅当登录阶段已签发非空令牌时，才允许写入本地登录态。 */
function shouldApplyLoginToken(data: LoginResponse | CreateOauthSessionResponse): boolean {
  return (
    (data.status === LoginStatus.LOGIN_STATUS_AUTHENTICATED ||
      data.status === LoginStatus.LOGIN_STATUS_PASSWORD_CHANGE_REQUIRED) &&
    Boolean(data.access_token && data.refresh_token)
  )
}

/** 用户 Zustand Store。 */
export const useUserStore = create<UserStoreState>((set, get) => ({
  userInfo: undefined,
  hydrated: false,
  hydrate() {
    const cached = Taro.getStorageSync<{ userInfo?: UserProfileForm }>(USER_STORAGE_KEY)
    set({ userInfo: cached?.userInfo, hydrated: true })
  },
  isAuthenticated() {
    return Boolean(get().userInfo && hasValidToken())
  },
  async applyLoginToken(data, quiet = false) {
    setToken(`${data.token_type} ${data.access_token}`)
    setRefreshToken(data.refresh_token)
    setTokenExpiresIn(data.expires_in)
    const session = getSessionVersion()
    const settingStore = useSettingStore.getState()
    try {
      await settingStore.loadI18nCustom(quiet)
    } catch {
      if (session === getSessionVersion()) settingStore.resetI18nCustom()
    }
    if (session === getSessionVersion()) {
      const extensions = runUserStoreExtensions('onLogin')
      if (!quiet) await extensions
    }
  },
  async login(request) {
    const response = await defLoginService.Login(request)
    if (shouldApplyLoginToken(response)) await get().applyLoginToken(response)
    return response
  },
  async verifyMfa(request) {
    const response = await defMfaService.VerifyMfa(request)
    if (shouldApplyLoginToken(response)) await get().applyLoginToken(response)
    return response
  },
  async createOauthSession(request) {
    const response = await defOauthService.CreateOauthSession(request)
    if (!response.binding_required && shouldApplyLoginToken(response)) await get().applyLoginToken(response)
    return response
  },
  rememberWechatLoginAgreement(version) {
    if (process.env.TARO_ENV === 'weapp') setWechatAgreement(version)
  },
  async restoreWechatSession(agreementVersion, confirmAgreement = false) {
    if (process.env.TARO_ENV !== 'weapp') return false
    const recovery = getWechatRecovery()
    const session = getSessionVersion()
    const canRestore = () => {
      const pages = getCurrentPages()
      const route = pages[pages.length - 1]?.route
      return session === getSessionVersion() && recovery === getWechatRecovery() &&
        !hasValidToken() && !getRefreshToken() && route !== 'pages/login/login' && route !== 'pages/login/recovery'
    }
    if (!recovery || !getWechatAgreement() || !agreementVersion || !canRestore()) return false
    const { code } = await Taro.login({ timeout: 3000 })
    if (!code || !canRestore()) return false
    const response = await defOauthService.CreateOauthSession({
      provider: 'wechatmini',
      code,
      existing_account_only: true,
      recovery_refresh_token: recovery,
      agreement_version: agreementVersion,
    }, confirmAgreement)
    if (!canRestore()) return false
    if (response.binding_required ||
        response.status !== LoginStatus.LOGIN_STATUS_AUTHENTICATED || !shouldApplyLoginToken(response)) {
      clearWechatRecovery()
      return false
    }
    persistUserInfo()
    set({ userInfo: undefined })
    const login = get().applyLoginToken(response, true)
    get().rememberWechatLoginAgreement(agreementVersion)
    const appliedSession = getSessionVersion()
    await Promise.all([login, get().getUserProfile(true).catch(() => undefined)])
    return appliedSession === getSessionVersion() && hasValidToken()
  },
  async bindOauthSession(request) {
    const response = await defOauthService.BindOauthSession(request)
    if (shouldApplyLoginToken(response)) await get().applyLoginToken(response)
    return response
  },
  async getUserProfile(quiet = false) {
    const session = getSessionVersion()
    const profile = await defAuthService.GetUserProfile({}, quiet)
    if (!profile) throw new Error('Verification failed, please Login again.')
    if (session === getSessionVersion()) {
      set({ userInfo: profile })
      persistUserInfo(profile)
    }
    return profile
  },
  async logout() {
    clearWechatLogin()
    try {
      if (hasValidToken() || getRefreshToken()) await defLoginService.Logout({})
    } finally {
      // 登出接口失败时仍清理本地登录态，避免残留有效 token 造成“假登录”。
      await get().clearUserData()
    }
  },
  refreshToken: refreshSessionToken,
  async clearUserData() {
    clearToken()
    clearWechatLogin()
    persistUserInfo()
    set({ userInfo: undefined })
    useSettingStore.getState().resetI18nCustom()
    await runUserStoreExtensions('onLogout')
  },
  silentLogout() {
    clearToken()
    persistUserInfo()
    set({ userInfo: undefined })
    useSettingStore.getState().resetI18nCustom()
    void runUserStoreExtensions('onSilentLogout')
  },
  ensureAuthenticated() {
    if (hasValidToken() || getRefreshToken() || (getWechatAgreement() && getWechatRecovery())) return true
    get().silentLogout()
    return false
  },
}))

/** 启动请求层与用户 Store 之间的静默登出事件桥。 */
export function startUserStoreEventBridge(): void {
  if (eventBridgeStarted) return
  eventBridgeStarted = true
  Taro.eventCenter.on(AUTH_SILENT_LOGOUT_EVENT, () => {
    persistUserInfo()
    useUserStore.setState({ userInfo: undefined })
    useSettingStore.getState().resetI18nCustom()
    void runUserStoreExtensions('onSilentLogout')
  })
}

import type { UserProfileForm } from '../../rpc/system/app/v1/auth'
import type {
  BindOauthSessionRequest,
  CreateOauthSessionRequest,
  CreateOauthSessionResponse,
} from '../../rpc/base/v1/oauth'
import { LoginStatus, type LoginRequest, type LoginResponse } from '../../rpc/base/v1/login'
import type { VerifyMfaRequest } from '../../rpc/base/v1/mfa'
import { defMfaService } from '../../api/base/v1/mfa'
import { defAuthService } from '../../api/system/app/v1/auth'
import { defLoginService } from '../../api/base/v1/login'
import { defOauthService } from '../../api/base/v1/oauth'
import { refreshSessionToken } from '../../utils/http'
import { defineStore } from 'pinia'
import { ref } from 'vue'
import {
  setToken,
  setRefreshToken,
  getRefreshToken,
  getSessionVersion,
  clearWechatLogin,
  clearWechatRecovery,
  getWechatAgreement,
  getWechatRecovery,
  setWechatAgreement,
  clearToken,
  setTokenExpiresIn,
  hasValidToken,
} from '../../utils/auth'
import { useSettingStore } from './setting'

const AUTH_SILENT_LOGOUT_EVENT = 'auth:silent-logout'
let silentLogoutEventHandler: (() => void) | undefined

/** 用户状态扩展生命周期处理器。 */
export interface UserStoreExtension {
  /** 登录令牌保存完成后执行。 */
  onLogin?: () => void | Promise<void>
  /** 用户主动登出并清理本地状态后执行。 */
  onLogout?: () => void | Promise<void>
  /** 令牌失效并静默清理本地状态后执行。 */
  onSilentLogout?: () => void | Promise<void>
}

const userStoreExtensions = new Set<UserStoreExtension>()

/** 注册用户 Store 的业务扩展，返回值用于注销本次注册。 */
export function registerUserStoreExtension(extension: UserStoreExtension) {
  userStoreExtensions.add(extension)
  return () => userStoreExtensions.delete(extension)
}

/** 按注册顺序执行所有模块的用户 Store 扩展钩子，单个失败不影响其余。 */
async function runUserStoreExtensions(event: keyof UserStoreExtension) {
  for (const extension of userStoreExtensions) {
    const handler = extension[event]
    if (!handler) {
      continue
    }
    try {
      await handler()
    } catch (error) {
      console.warn(`user store ${event} extension failed`, error)
    }
  }
}

// 定义 Store
export const useUserStore = defineStore(
  'user',
  () => {
    // 会员信息
    const userInfo = ref<UserProfileForm>()

    /** 判断当前本地登录态是否仍然可用。 */
    function isAuthenticated() {
      return Boolean(userInfo.value && hasValidToken())
    }

    /** 仅当登录阶段已签发非空令牌时，才允许写入本地登录态。 */
    function shouldApplyLoginToken(data: LoginResponse | CreateOauthSessionResponse) {
      return (
        (data.status === LoginStatus.LOGIN_STATUS_AUTHENTICATED ||
          data.status === LoginStatus.LOGIN_STATUS_PASSWORD_CHANGE_REQUIRED) &&
        Boolean(data.access_token && data.refresh_token)
      )
    }

    /** 保存登录接口返回的认证令牌，并通知已注册的业务扩展。 */
    async function applyLoginToken(
      data: LoginResponse | CreateOauthSessionResponse,
      quiet = false,
    ) {
      const { token_type, access_token, refresh_token, expires_in } = data
      setToken(token_type + ' ' + access_token)
      setRefreshToken(refresh_token)
      setTokenExpiresIn(expires_in)
      const sessionVersion = getSessionVersion()
      const settingStore = useSettingStore()
      try {
        await settingStore.loadI18nCustom(quiet)
      } catch {
        if (sessionVersion === getSessionVersion()) settingStore.resetI18nCustom()
      }
      if (sessionVersion === getSessionVersion()) {
        const extensions = runUserStoreExtensions('onLogin')
        if (!quiet) await extensions
      }
    }

    /**
     * 登录
     *
     * @param request
     * @returns
     */
    function login(request: LoginRequest) {
      return new Promise<LoginResponse>((resolve, reject) => {
        defLoginService
          .Login(request)
          .then(async (data) => {
            if (shouldApplyLoginToken(data)) await applyLoginToken(data)
            resolve(data)
          })
          .catch((error) => {
            reject(error)
          })
      })
    }

    /** 校验登录阶段的多因素认证并保存正式令牌。 */
    function verifyMfa(request: VerifyMfaRequest) {
      return new Promise<LoginResponse>((resolve, reject) => {
        defMfaService
          .VerifyMfa(request)
          .then(async (data) => {
            if (shouldApplyLoginToken(data)) await applyLoginToken(data)
            resolve(data)
          })
          .catch((error) => reject(error))
      })
    }

    /**
     * 创建三方登录会话
     *
     * @param request
     * @returns
     */
    function createOauthSession(request: CreateOauthSessionRequest) {
      return new Promise<CreateOauthSessionResponse>((resolve, reject) => {
        defOauthService
          .CreateOauthSession(request)
          .then(async (data) => {
            if (data.binding_required) {
              resolve(data)
              return
            }
            if (shouldApplyLoginToken(data)) await applyLoginToken(data)
            resolve(data)
          })
          .catch((error) => {
            reject(error)
          })
      })
    }

    /** 记录服务端已确认的微信登录协议版本。 */
    function rememberWechatLoginAgreement(version: string) {
      setWechatAgreement(version)
    }

    /** 用新的微信凭证恢复自然过期的原会话，结果不会覆盖退出或随后建立的会话。 */
    async function restoreWechatSession(
      agreementVersion: string,
      confirmAgreement = false,
    ): Promise<boolean> {
      // #ifdef MP-WEIXIN
      const recovery = getWechatRecovery()
      const session = getSessionVersion()
      const canRestore = () => {
        const pages = getCurrentPages()
        const route = pages[pages.length - 1]?.route
        return (
          session === getSessionVersion() &&
          recovery === getWechatRecovery() &&
          !hasValidToken() &&
          !getRefreshToken() &&
          route !== 'pages/login/login' &&
          route !== 'pages/login/recovery'
        )
      }
      if (!recovery || !getWechatAgreement() || !agreementVersion || !canRestore()) return false
      const { code } = await wx.login({ timeout: 3000 })
      if (!code || !canRestore()) return false
      const data = await defOauthService.CreateOauthSession(
        {
          provider: 'wechatmini',
          code,
          existing_account_only: true,
          recovery_refresh_token: recovery,
          agreement_version: agreementVersion,
        },
        confirmAgreement,
      )
      if (!canRestore()) return false
      if (
        data.binding_required ||
        data.status !== LoginStatus.LOGIN_STATUS_AUTHENTICATED ||
        !shouldApplyLoginToken(data)
      ) {
        clearWechatRecovery()
        return false
      }
      userInfo.value = undefined
      const login = applyLoginToken(data, true)
      rememberWechatLoginAgreement(agreementVersion)
      const appliedSession = getSessionVersion()
      await Promise.all([login, getUserProfile(true).catch(() => undefined)])
      return appliedSession === getSessionVersion() && hasValidToken()
      // #endif
      return false
    }

    /** 绑定已有账号并创建三方登录会话。 */
    function bindOauthSession(request: BindOauthSessionRequest) {
      return new Promise<CreateOauthSessionResponse>((resolve, reject) => {
        defOauthService
          .BindOauthSession(request)
          .then(async (data) => {
            if (shouldApplyLoginToken(data)) await applyLoginToken(data)
            resolve(data)
          })
          .catch((error) => {
            reject(error)
          })
      })
    }

    /** 获取当前会话的用户资料，后台恢复失败时不提示。 */
    function getUserProfile(quiet = false) {
      const sessionVersion = getSessionVersion()
      return new Promise<UserProfileForm>((resolve, reject) => {
        defAuthService
          .GetUserProfile({}, quiet)
          .then((data) => {
            if (!data) {
              reject('Verification failed, please Login again.')
              return
            }
            if (sessionVersion === getSessionVersion()) userInfo.value = data
            resolve(data)
          })
          .catch((error) => {
            reject(error)
          })
      })
    }

    /**
     * 登出
     */
    async function logout() {
      clearWechatLogin()
      try {
        if (hasValidToken() || getRefreshToken()) await defLoginService.Logout({})
      } finally {
        // 登出接口失败时仍清理本地登录态，避免残留有效 token 造成“假登录”。
        await clearUserData()
      }
    }

    /**
     * 清理用户数据
     *
     * @returns
     */
    async function clearUserData() {
      clearToken()
      clearWechatLogin()
      userInfo.value = undefined
      useSettingStore().resetI18nCustom()
      await runUserStoreExtensions('onLogout')
    }

    /** 静默清理登录态，用于 token 失效后降级为游客，不主动跳登录页。 */
    function silentLogout() {
      clearToken()
      userInfo.value = undefined
      useSettingStore().resetI18nCustom()
      uni.removeStorageSync('user')
      void runUserStoreExtensions('onSilentLogout')
    }

    /** 确认必须登录的操作是否可继续，不可继续时交给调用方跳登录。 */
    function ensureAuthenticated() {
      if (isAuthenticated()) {
        return true
      }
      // 用户资料可能尚未加载，访问令牌也可以由下一次请求续期。
      if (hasValidToken() || getRefreshToken() || (getWechatAgreement() && getWechatRecovery())) {
        return true
      }
      silentLogout()
      return false
    }

    if (silentLogoutEventHandler) {
      uni.$off(AUTH_SILENT_LOGOUT_EVENT, silentLogoutEventHandler)
    }
    silentLogoutEventHandler = () => {
      userInfo.value = undefined
      useSettingStore().resetI18nCustom()
      void runUserStoreExtensions('onSilentLogout')
    }
    uni.$on(AUTH_SILENT_LOGOUT_EVENT, silentLogoutEventHandler)

    return {
      userInfo,
      isAuthenticated,
      getUserProfile,
      login,
      verifyMfa,
      createOauthSession,
      rememberWechatLoginAgreement,
      restoreWechatSession,
      bindOauthSession,
      logout,
      clearUserData,
      silentLogout,
      ensureAuthenticated,
      refreshToken: refreshSessionToken,
    }
  },
  {
    // 网页端配置
    // persist: true,
    // 小程序端配置
    persist: {
      storage: {
        getItem(key) {
          return uni.getStorageSync(key)
        },
        setItem(key, value) {
          uni.setStorageSync(key, value)
        },
      },
    },
  },
)

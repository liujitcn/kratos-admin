import { defConfigService } from '../api/base/v1/config'
import { t } from '../locales'
import { BaseConfigSite } from '../rpc/base/v1/config'
import { useSettingStore } from '../stores/modules/setting'
import { useUserStore } from '../stores/modules/user'
import {
  clearWechatRecovery,
  getRefreshToken,
  getSessionVersion,
  getWechatAgreement,
  getWechatRecovery,
  hasValidToken,
  registerWechatRequestHandler,
  setWechatAgreement,
  shouldRefreshToken,
} from './auth'
import { refreshSessionToken } from './http'

type Agreement = { version: string; service: string; privacy: string }

let agreementPrompt: { agreement: Agreement; resolve: (accepted: boolean) => void } | undefined
let preparing:
  | { interactive: boolean; forceAgreement: boolean; result: Promise<boolean> }
  | undefined
let lastConfigCheck = 0

/** 获取当前确认页应展示的版本及两份正文。 */
export function getWechatAgreementPrompt() {
  return agreementPrompt?.agreement
}

/** 结束当前协议确认，离开页面也会释放正在等待的业务请求。 */
export function finishWechatAgreementPrompt(accepted: boolean) {
  agreementPrompt?.resolve(accepted)
  agreementPrompt = undefined
}

/** 小程序启动和回到前台时静默检查更新。 */
export function resumeWechatSession() {
  lastConfigCheck = 0
  void prepareWechatSession(false).catch(() => undefined)
}

/** 安装请求和小程序前台生命周期的微信会话处理。 */
export function startWechatSession() {
  // #ifdef MP-WEIXIN
  registerWechatRequestHandler(prepareWechatSession)
  uni.onAppShow(resumeWechatSession)
  // #endif
}

/** 并发请求共用一次续期、恢复或主动确认。 */
async function prepareWechatSession(
  interactive: boolean,
  forceAgreement = false,
): Promise<boolean> {
  if (!forceAgreement && (!getWechatAgreement() || (!getRefreshToken() && !getWechatRecovery())))
    return true
  const route = getCurrentPages().slice(-1)[0]?.route
  if (!forceAgreement && (route === 'pages/login/login' || route === 'pages/login/recovery'))
    return true
  if (preparing) {
    const current = preparing
    const allowed = await current.result
    if (
      (!forceAgreement || current.forceAgreement) &&
      (allowed || !interactive || current.interactive)
    )
      return allowed
    if (preparing?.result === current.result) preparing = undefined
    if (preparing) return prepareWechatSession(interactive, forceAgreement)
  }
  const result = checkWechatSession(interactive, forceAgreement)
  preparing = { interactive, forceAgreement, result }
  try {
    return await result
  } finally {
    if (preparing?.result === result) preparing = undefined
  }
}

/** 先复用或续期，只在确有必要时恢复会话或打开协议确认页。 */
async function checkWechatSession(interactive: boolean, forceAgreement: boolean): Promise<boolean> {
  const settings = useSettingStore()
  const user = useUserStore()
  const previousSession = getSessionVersion()
  const refreshingToken = getRefreshToken()
  if (shouldRefreshToken()) {
    try {
      await refreshSessionToken()
    } catch {
      // 请求层保留可续期凭据，或将明确被拒绝的凭据移到恢复位置。
    }
  }
  const session = getSessionVersion()
  if (
    session !== previousSession &&
    (hasValidToken() ||
      getRefreshToken() ||
      !refreshingToken ||
      refreshingToken !== getWechatRecovery())
  )
    return false
  if (!forceAgreement && !getWechatAgreement()) return false
  if (forceAgreement || Date.now() - lastConfigCheck >= 60_000) {
    const loaded = await settings.loadData(true).catch(() => false)
    if (session !== getSessionVersion()) return false
    if (!loaded) {
      lastConfigCheck = 0
      if (forceAgreement && interactive)
        void uni.showToast({ title: t('core.protocol.confirm_failed'), icon: 'none' })
      // 已登录请求由服务端判定是否仍可使用当前版本，恢复则必须拿到最新正文。
      return !forceAgreement && hasValidToken()
    }
    lastConfigCheck = Date.now()
  }
  if (session !== getSessionVersion()) return false
  let version = settings.getData('agreementVersion')
  let service = settings.getData('serviceProtocol')
  let privacy = settings.getData('privacyProtocol')
  if (!version || !service || !privacy) return !forceAgreement && hasValidToken()

  let needsConsent = forceAgreement || version !== getWechatAgreement()
  if (getWechatRecovery() && !hasValidToken()) {
    try {
      return (await user.restoreWechatSession(version)) || !getWechatRecovery()
    } catch (error) {
      if (session !== getSessionVersion()) return false
      const response = error as {
        statusCode?: number
        data?: { metadata?: Record<string, string> }
      }
      needsConsent = response?.data?.metadata?.agreement_confirmation_required === 'true'
      if (!needsConsent) {
        if (response?.statusCode === 401 || response?.statusCode === 403) clearWechatRecovery()
        return !getWechatRecovery()
      }
      lastConfigCheck = 0
      if (!(await settings.loadData(true).catch(() => false))) return false
      version = settings.getData('agreementVersion')
      service = settings.getData('serviceProtocol')
      privacy = settings.getData('privacyProtocol')
      if (!version || !service || !privacy) return false
      lastConfigCheck = Date.now()
    }
  }
  if (!needsConsent) return true
  if (!interactive || session !== getSessionVersion()) return false

  const agreement = { version, service, privacy }
  const accepted = await new Promise<boolean>((resolve) => {
    agreementPrompt = { agreement, resolve }
    void uni.navigateTo({ url: '/pages/login/protocal?confirm=1' }).catch(() => {
      finishWechatAgreementPrompt(false)
    })
  })
  if (!accepted || session !== getSessionVersion() || (!forceAgreement && !getWechatAgreement()))
    return false

  let consentSession = session
  try {
    if (hasValidToken() || getRefreshToken()) {
      const refreshToken = getRefreshToken()
      try {
        await defConfigService.ConfirmAgreement({
          site: BaseConfigSite.BASE_CONFIG_SITE_APP,
          agreement_version: version,
        })
        if (session !== getSessionVersion()) return false
        setWechatAgreement(version)
        return true
      } catch (error) {
        if (
          !refreshToken ||
          getWechatRecovery() !== refreshToken ||
          hasValidToken() ||
          getSessionVersion() !== session + 1
        )
          throw error
        consentSession = getSessionVersion()
      }
    }
    return await user.restoreWechatSession(version, true)
  } catch (error) {
    if (consentSession !== getSessionVersion() || (!forceAgreement && !getWechatAgreement()))
      return false
    const response = error as { statusCode?: number }
    if (response?.statusCode === 401 || response?.statusCode === 403) clearWechatRecovery()
    lastConfigCheck = 0
    void uni.showToast({ title: t('core.protocol.confirm_failed'), icon: 'none' })
    return false
  }
}

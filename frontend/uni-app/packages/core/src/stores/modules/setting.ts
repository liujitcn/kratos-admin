import { defConfigService } from '../../api/base/v1/config'
import { defineStore } from 'pinia'
import { ref } from 'vue'
import { BaseConfigSite } from '../../rpc/base/v1/config'
import { applyCustomLocaleMessages, t } from '../../locales'
import { getSessionVersion } from '../../utils/auth'

const REQUIRED_APP_CONFIGS = [
  { key: 'serviceProtocol', nameKey: 'core.protocol.service' },
  { key: 'privacyProtocol', nameKey: 'core.protocol.privacy' },
  { key: 'captchaType', nameKey: 'core.login.captcha_type_name' },
] as const
const APP_LOGO_CACHE_KEY = 'kratos-uni-app:app-logo'

export const useSettingStore = defineStore('setting', () => {
  const data = ref<Map<string, string>>()
  const appLogo = ref<string>(uni.getStorageSync(APP_LOGO_CACHE_KEY) || '')
  // #ifndef MP-WEIXIN
  const aiEnabled = ref(false)
  // #endif
  let loading: Promise<boolean> | undefined

  /** 读取移动端配置项。 */
  const getData = (key: string): string | undefined => {
    return data.value?.get(key)
  }

  /** 加载并校验移动端必需配置。 */
  const loadData = async (quiet = false) => {
    if (loading) {
      return loading
    }

    const request = (async () => {
      let res
      try {
        res = await defConfigService.GetConfig(
          {
            site: BaseConfigSite.BASE_CONFIG_SITE_APP,
          },
          quiet,
        )
      } catch {
        // #ifndef MP-WEIXIN
        aiEnabled.value = false
        // #endif
        return false
      }
      const nextData = new Map<string, string>()
      res.configs.forEach((item) => {
        nextData.set(item.key, item.value)
      })
      appLogo.value = nextData.get('appLogo') || ''
      if (appLogo.value) {
        uni.setStorageSync(APP_LOGO_CACHE_KEY, appLogo.value)
      } else {
        uni.removeStorageSync(APP_LOGO_CACHE_KEY)
      }

      const missingConfigs = REQUIRED_APP_CONFIGS.filter(({ key }) => !nextData.get(key))
      if (missingConfigs.length) {
        throw new Error(
          t('core.config.missing', {
            names: missingConfigs.map(({ nameKey }) => t(nameKey)).join(', '),
          }),
        )
      }

      data.value = nextData
      // #ifndef MP-WEIXIN
      aiEnabled.value = res.ai_enabled === true
      // #endif
      return true
    })()
    loading = request

    try {
      return await request
    } finally {
      loading = undefined
    }
  }

  /** 登录成功后加载当前租户的自定义国际化覆盖项。 */
  const loadI18nCustom = async (quiet = false) => {
    const sessionVersion = getSessionVersion()
    const response = await defConfigService.GetI18nCustom(
      { site: BaseConfigSite.BASE_CONFIG_SITE_APP },
      quiet,
    )
    if (sessionVersion === getSessionVersion()) applyCustomLocaleMessages(response.items ?? [])
  }

  /** 清空租户自定义翻译并恢复静态语言包。 */
  const resetI18nCustom = () => {
    applyCustomLocaleMessages([])
  }

  return {
    getData,
    appLogo,
    // #ifndef MP-WEIXIN
    aiEnabled,
    // #endif
    loadData,
    loadI18nCustom,
    resetI18nCustom,
  }
})

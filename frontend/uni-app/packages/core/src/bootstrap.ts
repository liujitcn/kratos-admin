import { startWechatSession } from './utils/wechat-session'
import type { Pinia } from 'pinia'
import type { App, Component } from 'vue'
import { registerKratosAppModules, type KratosAppModule } from './module'
import {
  applyLanguageConfig,
  getCurrentLocale,
  initializeLocale,
  registerLocaleChangeHandler,
  registerLocaleMessages,
  t,
} from './locales'
import { initializeAppNavigation } from './navigation'
import { useSettingStore } from './stores'
import { defLanguageService } from './api/base/v1/language'

/** uni-app 启动参数。 */
export interface KratosAppBootstrapOptions {
  /** 宿主根组件。 */
  app: Component
  /** uni-app x 宿主入口导入的 Vue SSR app 工厂。 */
  createSSRApp: (rootComponent: Component) => App
  /** 宿主 Pinia。 */
  pinia: Pinia
  /** 按覆盖优先级排列的模块。 */
  modules: KratosAppModule[]
}

/** H5 端同步 html lang 与文档标题；语言配置加载后再次调用以应用接口配置。 */
function syncH5DocumentTitle(): void {
  // #ifdef H5
  if (typeof document === 'undefined') return
  document.documentElement.lang = getCurrentLocale()
  document.title = t('core.home.main_title')
  // #endif
}

/** 创建 uni-app 实例并注册模块。 */
export function bootstrapKratosApp(options: KratosAppBootstrapOptions) {
  registerKratosAppModules(options.modules)
  registerLocaleMessages(options.modules)
  initializeLocale()
  syncH5DocumentTitle()
  void defLanguageService
    .OptionLanguage({})
    .then((response) => {
      applyLanguageConfig(response)
      syncH5DocumentTitle()
    })
    .catch(() => {
      // 语言公共接口失败时继续使用静态语言包和系统语言。
    })
  registerLocaleChangeHandler(async () => {
    syncH5DocumentTitle()
    const settingStore = useSettingStore(options.pinia)
    await settingStore.loadData()
    await initializeAppNavigation()
  })
  void useSettingStore(options.pinia)
    .loadData()
    .then(() => initializeAppNavigation())
    .catch((error) => {
      console.warn('application configuration unavailable', error)
    })
  const app = options.createSSRApp(options.app)
  app.use(options.pinia)
  startWechatSession()
  return { app }
}

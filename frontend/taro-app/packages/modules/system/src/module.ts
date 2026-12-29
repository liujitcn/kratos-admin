import { defineKratosTaroModule, type KratosTaroModule } from '@liujitcn/kratos-taro-app-core/module'
import { systemPages } from './pages'

/** Taro system 业务模块，声明页面、视图和语言资源。 */
export const systemModule: KratosTaroModule = defineKratosTaroModule({
  name: '@liujitcn/kratos-taro-app-system',
  // 构建器始终需要完整路由描述，微信运行时不加载仅供 H5 使用的模块。
  pages: process.env.TARO_ENV === 'weapp'
    ? systemPages
    : { ...systemPages, ...require('./ai-pages').systemAiPages },
  views: {
    PROFILE_HOME: 'pages/my/my',
    PROFILE: 'pagesMember/profile/profile',
    SETTINGS: 'pagesMember/settings/settings',
    PASSWORD: 'pagesMember/password/password',
    ...(process.env.TARO_ENV !== 'weapp' ? { AI: 'pagesMember/ai/index' } : {}),
    MESSAGE_INBOX: 'pagesMember/message/index',
    MESSAGE_DETAIL: 'pagesMember/message/detail',
  },
  messages: process.env.TARO_ENV === 'weapp'
    ? require('../dist/weixin-locales.json')
    : require('./locales/generated').LOCALE_MESSAGES,
})

export default systemModule

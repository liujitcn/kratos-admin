import { defineKratosTaroModule } from '@liujitcn/kratos-taro-app-core/module'
import { systemAiPages, systemPages } from './pages'
import { LOCALE_MESSAGES } from './locales/generated'

/** Taro system 业务模块，声明页面、视图和语言资源。 */
export const systemModule = defineKratosTaroModule({
  name: '@liujitcn/kratos-taro-app-system',
  pages: process.env.TARO_ENV === 'weapp' ? systemPages : { ...systemPages, ...systemAiPages },
  views: {
    PROFILE_HOME: 'pages/my/my',
    PROFILE: 'pagesMember/profile/profile',
    SETTINGS: 'pagesMember/settings/settings',
    PASSWORD: 'pagesMember/password/password',
    ...(process.env.TARO_ENV !== 'weapp' ? { AI: 'pagesMember/ai/index' } : {}),
    MESSAGE_INBOX: 'pagesMember/message/index',
    MESSAGE_DETAIL: 'pagesMember/message/detail',
  },
  messages: LOCALE_MESSAGES,
})

export default systemModule

import type { KratosAppPageConfig } from '@liujitcn/kratos-uni-app-core/module'

// system 入口先经 esbuild 发布，由宿主 Vite 在编译微信包时替换该常量。
declare const __KRATOS_UNI_WEIXIN__: boolean

/** system 页面编译配置。 */
export const systemPages: Record<string, KratosAppPageConfig> = {
  'pages/my/my': {
    style: {
      navigationStyle: 'custom',
      navigationBarTitleText: '',
    },
  },
  'pagesMember/settings/settings': {
    style: { navigationStyle: 'custom', navigationBarTitleText: '' },
  },
  ...(typeof __KRATOS_UNI_WEIXIN__ === 'undefined' || !__KRATOS_UNI_WEIXIN__
    ? {
        'pagesMember/ai/index': {
          style: { navigationStyle: 'custom', navigationBarTitleText: '' },
        },
      }
    : {}),
  'pagesMember/profile/profile': {
    style: {
      navigationStyle: 'custom',
      navigationBarTitleText: '',
    },
  },
  'pagesMember/password/password': {
    style: {
      navigationStyle: 'custom',
      navigationBarTitleText: '',
    },
  },
  'pagesMember/message/index': {
    style: {
      navigationStyle: 'custom',
      navigationBarTitleText: '',
    },
  },
  'pagesMember/message/detail': {
    style: { navigationStyle: 'custom', navigationBarTitleText: '' },
  },
}

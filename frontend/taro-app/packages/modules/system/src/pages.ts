import type { KratosTaroPageConfig } from '@liujitcn/kratos-taro-app-core'

/** system 页面编译配置。 */
export const systemPages: Record<string, KratosTaroPageConfig> = {
  'pages/my/my': {
    style: {
      navigationStyle: 'custom',
      navigationBarTitleText: '',
    },
  },
  'pagesMember/settings/settings': { style: { navigationStyle: 'custom', navigationBarTitleText: '' } },
  'pagesMember/password/password': { style: { navigationStyle: 'custom', navigationBarTitleText: '' } },
  'pagesMember/profile/profile': {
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
  'pagesMember/message/detail': { style: { navigationStyle: 'custom', navigationBarTitleText: '' } },
}

/** system 仅在 H5 编译的 AI 页面。 */
export const systemAiPages: Record<string, KratosTaroPageConfig> = {
  'pagesMember/ai/index': {
    excludeFromWeixin: true,
    style: { navigationStyle: 'custom', navigationBarTitleText: '' },
  },
}

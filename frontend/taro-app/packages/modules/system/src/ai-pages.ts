import type { KratosTaroPageConfig } from '@liujitcn/kratos-taro-app-core'

/** system 仅在 H5 编译的 AI 页面。 */
export const systemAiPages: Record<string, KratosTaroPageConfig> = {
  'pagesMember/ai/index': {
    excludeFromWeixin: true,
    style: { navigationStyle: 'custom', navigationBarTitleText: '' },
  },
}

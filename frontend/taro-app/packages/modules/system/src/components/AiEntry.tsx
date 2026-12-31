import { View } from '@tarojs/components'
import { navigateAppRoute, useAppNavigation, useI18n, useSettingStore } from '@liujitcn/kratos-taro-app-core'
import './AiEntry.scss'

/** AiEntry 只在支持助手的平台订阅开关并加载入口样式。 */
export default function AiEntry() {
  const { t } = useI18n()
  const enabled = useSettingStore((state) => state.aiEnabled)
  const menu = useAppNavigation((state) => state.menus.find((item) => item.viewKey === 'AI'))
  const canAsk = useAppNavigation((state) =>
    state.buttons.has('app:ai:message:send') && state.buttons.has('app:ai:session:create'),
  )
  if (!enabled || !menu) return null
  return (
    <View className='k-aix' onClick={() => navigateAppRoute(menu.path)}>
      <View className='k-aix__ic'>AI</View>
      <View className='my-aix-copy'>
        <View className='k-aix__t'>{menu.title}</View>
        <View className='k-aix__d'>{t(canAsk ? 'system.settings.ai_description' : 'system.ai.browse_description')}</View>
      </View>
      <View className='k-aix__b'>{t(canAsk ? 'system.settings.go_ask' : 'common.action.view')}</View>
    </View>
  )
}

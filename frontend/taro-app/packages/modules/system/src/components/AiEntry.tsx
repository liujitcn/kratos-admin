import { View } from '@tarojs/components'
import { useI18n, useSettingStore } from '@liujitcn/kratos-taro-app-core'
import './AiEntry.scss'

/** AiEntry 只在支持助手的平台订阅开关并加载入口样式。 */
export default function AiEntry({ onOpen }: { onOpen: (route: string) => void }) {
  const { t } = useI18n()
  const enabled = useSettingStore((state) => state.aiEnabled)
  if (!enabled) return null
  return (
    <View className='k-aix' onClick={() => onOpen('app/ai')}>
      <View className='k-aix__ic'>AI</View>
      <View className='my-aix-copy'>
        <View className='k-aix__t'>{t('system.settings.ai_title')}</View>
        <View className='k-aix__d'>{t('system.settings.ai_description')}</View>
      </View>
      <View className='k-aix__b'>{t('system.settings.go_ask')}</View>
    </View>
  )
}

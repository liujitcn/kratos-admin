import { Button, Image, Text, View } from '@tarojs/components'
import { t, useThemeStore } from '@liujitcn/kratos-taro-app-core'
import { messageActionIcon } from '../messageActionIcon'
import type { MessageAction } from '../messageActions'

/** 单条气泡的可用操作与当前会话状态。 */
type MessageActionsProps = {
  actions: MessageAction[]
  user: boolean
  disabled: boolean
  speaking: boolean
  onAction: (action: MessageAction) => void
}

/** 图标直接触发操作，悬停提示与无障碍名称复用同一文案。 */
export default function MessageActions(props: MessageActionsProps) {
  const { colors } = useThemeStore()
  if (!props.actions.length) return null
  const color = props.user ? colors.onPrimary : colors.aiTextMuted ?? colors.textMuted
  return (
    <View className='ai-message-actions'>
      {props.actions.map((action) => {
        const icon = action === 'speak' && props.speaking ? 'stop_speaking' : action
        const label = t(`system.ai.action.${icon}`)
        return (
          <View key={action} className='ai-message-action-wrap'>
            <Button
              className='ai-message-action'
              aria-label={label}
              disabled={props.disabled && action !== 'copy' && icon !== 'stop_speaking'}
              onClick={() => props.onAction(action)}
              onLongPress={(event) => event.stopPropagation()}
            >
              <Image
                className='ai-message-action-icon'
                src={messageActionIcon(icon, color)}
                mode='aspectFit'
              />
            </Button>
            {process.env.TARO_ENV === 'h5' ? (
              <Text className='ai-message-action-tip' aria-hidden='true'>
                {label}
              </Text>
            ) : null}
          </View>
        )
      })}
    </View>
  )
}

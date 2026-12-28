import { Button, ScrollView, Text, View } from '@tarojs/components'
import { useState, type ReactNode } from 'react'
import { t } from '@liujitcn/kratos-taro-app-core'
import { UniIcon } from '@liujitcn/kratos-taro-app-ui'

/** 输入区显示快捷标题，历史消息保留原气泡正文。 */
type ShortcutPromptProps = {
  children?: ReactNode
  prompt: string
  title?: string
  onRemove?: () => void
}

/** 输入区和各条用户消息分别管理提示词的展开状态。 */
export default function ShortcutPrompt({ prompt, title, children, onRemove }: ShortcutPromptProps) {
  const [expanded, setExpanded] = useState(false)
  return (
    <View className={`ai-shortcut-prompt${title ? ' is-draft' : ''}`}>
      <View className='ai-shortcut-prompt__row'>
        <View className='ai-shortcut-prompt__label' onClick={() => setExpanded(!expanded)}>
          {title ? <Text className='ai-shortcut-prompt__title'>{title}</Text> : children}
        </View>
        <Button
          className='ai-shortcut-prompt__action'
          aria-label={t(expanded ? 'system.ai.shortcut.hide_prompt' : 'system.ai.shortcut.show_prompt')}
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
        >
          <UniIcon type={expanded ? 'down' : 'right'} size={15} color='currentColor' />
        </Button>
        {onRemove ? (
          <Button
            className='ai-shortcut-prompt__action ai-shortcut-prompt__remove'
            aria-label={t('system.ai.shortcut.remove')}
            onClick={onRemove}
          >
            ×
          </Button>
        ) : null}
      </View>
      {expanded && title ? (
        <ScrollView className='ai-shortcut-prompt__preview' scrollY>
          <Text className='ai-shortcut-prompt__text' selectable>{prompt}</Text>
        </ScrollView>
      ) : null}
      {expanded && !title ? (
        <Text className='ai-shortcut-prompt__text' selectable>{prompt}</Text>
      ) : null}
    </View>
  )
}

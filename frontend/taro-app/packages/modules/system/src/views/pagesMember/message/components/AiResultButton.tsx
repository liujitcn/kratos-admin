import { Button } from '@tarojs/components'
import { navigateAppView, t, useAppNavigation, useSettingStore } from '@liujitcn/kratos-taro-app-core'
import { resolveStaticView } from '@liujitcn/kratos-taro-app-core/module'
import { MessageActionType, type NotificationDetail } from '../../../../rpc/base/v1/notification'
import { parseAiResultParams } from '../../ai/resultLink'

/** AiResultButton 仅为能打开的助手通知提供结果跳转。 */
export default function AiResultButton({ detail }: { detail: NotificationDetail }) {
  const canOpenAi = useAppNavigation((state) => state.menus.some((menu) => menu.viewKey === 'AI'))
  const enabled = useSettingStore((state) => state.aiEnabled)
  if (
    !canOpenAi ||
    !enabled ||
    !resolveStaticView('AI') ||
    detail.action_type !== MessageActionType.MESSAGE_ACTION_TYPE_VIEW_KEY ||
    detail.action_target !== 'AI'
  ) return null
  let target
  try {
    target = parseAiResultParams(JSON.parse(detail.action_params))
  } catch {
    return null
  }
  return target ? (
    <Button onClick={() => navigateAppView('AI', target)}>{t('system.ai.workspace.view_result')}</Button>
  ) : null
}

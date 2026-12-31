import { useLoad } from '@tarojs/taro'
import { useState } from 'react'
import BootstrapStatus from '../../../components/BootstrapStatus'
import {
  initializeAppNavigation,
  launchAppStatus,
  navigateAppRoute,
  useAppNavigation,
} from '../../../navigation'
import type { BootstrapViewKey } from '../../../module'
import { useI18n } from '../../../locales'
import { useSettingStore } from '../../../stores'
import { resumeWechatSession } from '../../../utils/wechat-session'

/** 启动与错误状态页。 */
export default function StatusPage() {
  const { t } = useI18n()
  const [state, setState] = useState<BootstrapViewKey>('BOOTSTRAP_LOADING')
  const [detail, setDetail] = useState('')

  useLoad((options) => {
    const nextState = (options?.state as BootstrapViewKey | undefined) ?? 'BOOTSTRAP_LOADING'
    setState(nextState)
    setDetail(options?.detail ? decodeURIComponent(options.detail) : '')
    if (options?.bootstrap !== '1') return
    const settings = useSettingStore.getState()
    void settings.loadData()
      .catch(() => undefined)
      .then(() => {
        if (process.env.TARO_ENV === 'weapp') resumeWechatSession()
        return initializeAppNavigation()
      })
      .then(() => {
        const target = options?.route ? decodeURIComponent(options.route) : useAppNavigation.getState().tabBar[0]?.path
        if (!target) return launchAppStatus('PAGE_UNAVAILABLE')
        navigateAppRoute(target, { replace: true })
      })
      .catch((error: unknown) => {
        launchAppStatus('CONFIG_ERROR', resolveErrorMessage(error))
      })
  })

  const title = state === 'BOOTSTRAP_LOADING' ? t('core.status.loading') : t(`core.status.${state}`)
  const hint = state === 'PAGE_UNAVAILABLE' ? t('core.status.no_entry_hint') : ''
  return <BootstrapStatus title={title} detail={detail || hint} />
}

/** 将请求错误转换为可展示的文本，避免直接显示 Object。 */
function resolveErrorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  if (typeof error === 'string') return error
  if (error && typeof error === 'object' && 'message' in error) {
    return String((error as { message?: unknown }).message || '')
  }
  return ''
}

import { Button, RichText, View } from '@tarojs/components'
import Taro, { useLoad, useUnload } from '@tarojs/taro'
import { useRef, useState } from 'react'
import { finishWechatAgreementPrompt, getWechatAgreementPrompt } from '../../../utils/wechat-session'
import { useSettingStore, useThemeStore } from '../../../stores'
import { useI18n } from '../../../locales'
import KratosNavBar from '../../../components/KratosNavBar'
import './protocal.scss'

const protocolClassMap: Record<string, string> = {
  h2: 'protocol-title',
  h3: 'protocol-section-title',
  h4: 'protocol-section-title',
  p: 'protocol-paragraph',
  ul: 'protocol-list',
  ol: 'protocol-list',
  li: 'protocol-list-item',
  strong: 'protocol-emphasis',
  b: 'protocol-emphasis',
  a: 'protocol-link',
  img: 'protocol-image',
  blockquote: 'protocol-quote',
}

function decorateProtocolContent(html: string): string {
  return html.replace(
    /<(h2|h3|h4|p|ul|ol|li|strong|b|a|img|blockquote)(\s[^>]*)?>/gi,
    (match, tagName: string, attrs = '') => {
      const className = protocolClassMap[tagName.toLowerCase()]
      const classAttribute = attrs.match(/\bclass\s*=\s*(["'])(.*?)\1/i)
      if (classAttribute) {
        const nextAttrs = attrs.replace(
          classAttribute[0],
          `class="${classAttribute[2]} ${className}"`,
        )
        return `<${tagName}${nextAttrs}>`
      }
      return `<${tagName} class="${className}"${attrs}>`
    },
  )
}

/** ProtocolPage 展示服务条款与隐私协议。 */
export default function ProtocolPage() {
  const { t } = useI18n()
  const themeStore = useThemeStore()
  const [content, setContent] = useState('')
  const [confirming, setConfirming] = useState(false)
  const confirmPage = useRef(false)
  const accepted = useRef(false)
  const [pageTitle, setPageTitle] = useState(t('core.navigation.protocol'))

  useLoad((query) => {
    const agreement = query?.confirm === '1' ? getWechatAgreementPrompt() : undefined
    if (agreement) {
      setPageTitle(t('core.protocol.updated'))
      setContent(decorateProtocolContent(agreement.service + agreement.privacy))
      confirmPage.current = true
      setConfirming(true)
      return
    }
    const isPrivacy = query?.type === 'privacy'
    const title = isPrivacy ? t('core.protocol.privacy') : t('core.protocol.service')
    setPageTitle(title)
    const key = isPrivacy ? 'privacyProtocol' : 'serviceProtocol'
    const settingStore = useSettingStore.getState()
    void settingStore
      .loadData()
      .then(() => {
        const protocol = settingStore.getData(key)
        if (!protocol) throw new Error(t('core.protocol.not_configured', { title }))
        setContent(decorateProtocolContent(protocol))
      })
      .catch(async (error: unknown) => {
        await Taro.showToast({
          icon: 'none',
          title: error instanceof Error ? error.message : t('core.protocol.load_failed'),
        })
        setTimeout(() => void Taro.navigateBack(), 300)
      })
  })

  useUnload(() => {
    if (confirmPage.current) finishWechatAgreementPrompt(accepted.current)
  })

  return (
    <View className={`protocol-page ${themeStore.theme === 'light' ? 'theme-light' : 'theme-dark'}`}>
      <KratosNavBar title={pageTitle} />
      <View className='protocol-card'>
        <RichText className='protocol-content' nodes={content} />
        {confirming && (
          <Button className='protocol-confirm' type='primary' onClick={() => {
            if (accepted.current) return
            accepted.current = true
            void Taro.navigateBack().catch(() => { accepted.current = false })
          }}
          >
            {t('core.protocol.accept_update')}
          </Button>
        )}
      </View>
    </View>
  )
}

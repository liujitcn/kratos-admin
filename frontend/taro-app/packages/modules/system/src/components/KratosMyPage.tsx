import type { ReactNode } from 'react'
import { Image, ScrollView, View } from '@tarojs/components'
import defaultAvatar from '@liujitcn/kratos-taro-app-core/static/images/avatar.png'
import {
  formatSrc,
  KratosNavBar,
  navigateAppRoute,
  navigateToLogin,
  useAppNavigation,
  useI18n,
  useThemeStore,
  useUserStore,
} from '@liujitcn/kratos-taro-app-core'
import './KratosMyPage.scss'

const AssistantEntry: typeof import('./AiEntry').default | undefined =
  process.env.TARO_ENV === 'weapp' ? undefined : require('./AiEntry').default

/** KratosMyPageProps 个人中心的项目业务扩展属性。 */
export interface KratosMyPageProps {
  /** 个人中心公共入口下方的项目业务内容。 */
  children?: ReactNode
}

/** KratosMyPage 保留公共个人中心入口，并在下方渲染项目业务内容。 */
export default function KratosMyPage({ children }: KratosMyPageProps) {
  const { t } = useI18n()
  const themeStore = useThemeStore()
  const profile = useUserStore((state) => state.userInfo)
  const isLoggedIn = useUserStore((state) => state.isAuthenticated())
  const menus = useAppNavigation((state) => state.menus)
  const settings = menus.find((menu) => menu.viewKey === 'SETTINGS')
  const profileMenu = menus.find((menu) => menu.viewKey === 'PROFILE')
  const login = menus.find((menu) => menu.viewKey === 'LOGIN')
  const avatarText = (profile?.nick_name || 'U').slice(0, 1)
  /** 个人卡账号行：仅在有登录入口时展示登录提示。 */
  const accountText =
    isLoggedIn && profile ? profile.user_name || profile.nick_name || '' : login ? t('system.profile.login_prompt') : ''

  /** 仅在服务端提供对应入口时打开资料或登录。 */
  const openProfile = () => {
    if (!isLoggedIn && login) return navigateToLogin()
    if (profileMenu) navigateAppRoute(profileMenu.path)
  }

  return (
    <ScrollView
      enableBackToTop
      scrollY
      className={`my-viewport ${
        themeStore.theme === 'light' ? 'theme-light' : 'theme-dark'
      }`}
    >
      <View className='my-content'>
        <KratosNavBar
          title={t('core.navigation.my')}
          variant='tab'
          action={settings ? { icon: 'settings', label: settings.title, onClick: () => navigateAppRoute(settings.path) } : undefined}
        />

        <View className='my-stack'>
          <View
            className='k-glass k-glass--lit k-pfx my-profile'
            onClick={profileMenu || login ? openProfile : undefined}
          >
            <View className='my-pfx-main'>
              {isLoggedIn && profile ? (
                <Image
                  className='k-pfx__av'
                  src={profile.avatar ? formatSrc(profile.avatar) : defaultAvatar}
                  mode='aspectFill'
                />
              ) : (
                <View className='k-pfx__av'>{avatarText}</View>
              )}
              <View className='my-pfx-meta'>
                <View className='k-pfx__nm'>
                  {isLoggedIn && profile ? profile.nick_name : t('system.profile.not_logged_in')}
                </View>
                {accountText ? <View className='k-pfx__ac'>{accountText}</View> : null}
              </View>
            </View>
            {profileMenu || login ? <View className='k-pfx__ent'>{profileMenu?.title || login?.title} ›</View> : null}
          </View>

          {AssistantEntry ? <AssistantEntry /> : null}

          {children}
        </View>
      </View>
    </ScrollView>
  )
}

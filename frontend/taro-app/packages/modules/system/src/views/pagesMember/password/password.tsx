import { Text, View } from '@tarojs/components'
import Taro, { useLoad } from '@tarojs/taro'
import { useRef, useState } from 'react'
import {
  useAppNavigation,
  useI18n,
  useThemeStore,
  useUserStore,
  KratosEmpty,
  KratosNavBar,
  KratosSubmitButton,
  type KratosSubmitButtonRef,
  navigateToLogin,
} from '@liujitcn/kratos-taro-app-core'
import { defOauthService } from '@liujitcn/kratos-taro-app-core/api/base/v1/oauth'
import { defAccountService } from '@liujitcn/kratos-taro-app-core/api/base/v1/account'
import KratosPasswordField from '@liujitcn/kratos-taro-app-core/components/KratosPasswordField'
import {
  encryptWithPublicKey,
  fetchSecretPublicKey,
} from '@liujitcn/kratos-taro-app-core/utils/secretCrypto'
import type { CurrentPasswordPolicy } from '@liujitcn/kratos-taro-app-core/rpc/base/v1/account'
import { UniIcon } from '@liujitcn/kratos-taro-app-ui'
import './password.scss'

/** ChangePasswordPage 提供独立修改密码页面，与 uni 端 app/password 形态对齐。 */
export default function ChangePasswordPage() {
  const { t } = useI18n()
  const canSave = useAppNavigation((state) => state.buttons.has('app:password:save'))
  const themeStore = useThemeStore()
  const ensureAuthenticated = useUserStore((state) => state.ensureAuthenticated)
  const clearUserData = useUserStore((state) => state.clearUserData)
  const submitButton = useRef<KratosSubmitButtonRef>(null)
  const [policyLoading, setPolicyLoading] = useState(false)
  const [errorMessage, setErrorMessage] = useState('')
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [passwordPolicy, setPasswordPolicy] = useState<CurrentPasswordPolicy>()

  const miniReset = process.env.TARO_ENV === 'weapp'
  const profile = useUserStore((state) => state.userInfo)
  const resetAvailable = !miniReset || (
    profile?.wechat_mini_bound === true && profile.h5_password_set === false
  )

  useLoad(() => {
    if (!ensureAuthenticated()) {
      navigateToLogin()
      return
    }
    if (miniReset) void useUserStore.getState().getUserProfile(true).catch(() => undefined)
    void loadPasswordPolicy()
  })

  /** 读取当前用户生效的密码策略。 */
  const loadPasswordPolicy = async () => {
    setPolicyLoading(true)
    try {
      setPasswordPolicy(await defAccountService.GetCurrentPasswordPolicy({}))
    } catch {
      setPasswordPolicy(undefined)
    } finally {
      setPolicyLoading(false)
    }
  }

  /** 校验并提交修改密码请求；成功后清空登录态重新登录。 */
  const handleSubmit = async () => {
    if (!canSave || !resetAvailable) return
    if ((!miniReset && !oldPassword) || !newPassword || !confirmPassword) {
      setErrorMessage(t('system.settings.password_required'))
      return
    }
    if (newPassword !== confirmPassword) {
      setErrorMessage(t('system.settings.password_mismatch'))
      return
    }
    setErrorMessage('')
    try {
      const publicKey = await fetchSecretPublicKey()
      if (miniReset) {
        const password = await encryptWithPublicKey(publicKey, newPassword)
        const { code } = await Taro.login()
        await defOauthService.SetWechatMiniPassword({ code, password })
        const current = await useUserStore.getState().getUserProfile(true).catch(() => profile)
        await Taro.showModal({
          title: t('system.settings.password_updated'),
          content: current?.user_name
            ? t('system.settings.password_reset_done', { userName: current.user_name })
            : t('system.settings.password_already_set'),
          showCancel: false,
        })
        await Taro.navigateBack()
        return
      }
      await defAccountService.UpdateUserPassword({
        user_password: {
          old_pwd: await encryptWithPublicKey(publicKey, oldPassword),
          new_pwd: await encryptWithPublicKey(publicKey, newPassword),
        },
      })
      await Taro.showToast({ icon: 'none', title: t('system.settings.password_updated') })
      await clearUserData()
      await Taro.reLaunch({ url: '/pages/login/login' })
    } catch (error) {
      const response = error as { data?: { message?: string } } | null
      setErrorMessage((error instanceof Error ? error.message : response?.data?.message)
        || t('common.message.request_error'))
    }
  }

  return (
    <View
      className={`change-password-page ${
        themeStore.theme === 'light' ? 'theme-light' : 'theme-dark'
      }`}
    >
      <KratosNavBar title={t(miniReset ? 'system.settings.password_reset_title' : 'system.settings.password_title')} />
      <View className='change-password-page__content'>
        {!canSave ? (
          <KratosEmpty
            icon={<UniIcon type='locked-filled' size={26} color='var(--kratos-color-primary)' />}
            title={t('core.status.FORBIDDEN')}
            description={t('system.settings.password_denied')}
          />
        ) : !resetAvailable ? (
          <View className='k-glass change-password-card'>
            <Text className='change-password-card__description'>{t('system.settings.password_already_set')}</Text>
          </View>
        ) : <>
        <View className='k-glass change-password-card'>
          {!miniReset && (
            <Text className='change-password-card__description'>
              {t('system.settings.password_description')}
            </Text>
          )}
          <View className='change-password-card__fields'>
            {!miniReset && (
              <KratosPasswordField
                kind='current'
                value={oldPassword}
                onChange={(value) => {
                  setOldPassword(value)
                  setErrorMessage('')
                }}
              />
            )}
            <KratosPasswordField
              kind='new'
              value={newPassword}
              policy={passwordPolicy}
              onChange={(value) => {
                setNewPassword(value)
                setErrorMessage('')
              }}
            />
            <KratosPasswordField
              kind='confirm'
              value={confirmPassword}
              onConfirm={() => void submitButton.current?.submit()}
              onChange={(value) => {
                setConfirmPassword(value)
                setErrorMessage('')
              }}
            />
          </View>
          {policyLoading ? (
            <Text className='change-password-card__hint'>
              {t('system.settings.password_policy_loading')}
            </Text>
          ) : null}
          {errorMessage ? (
            <Text className='change-password-card__error'>{errorMessage}</Text>
          ) : null}
        </View>
        <KratosSubmitButton
          ref={submitButton}
          className='k-save change-password-page__submit'
          onSubmit={handleSubmit}
        >
          {t(miniReset ? 'system.settings.password_reset_action' : 'system.settings.password_submit')}
        </KratosSubmitButton>
        </>}
      </View>
    </View>
  )
}

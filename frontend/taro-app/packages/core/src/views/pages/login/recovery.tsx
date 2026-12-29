import { Button, Image, Input, Text, View } from '@tarojs/components'
import Taro, { useLoad } from '@tarojs/taro'
import { useEffect, useRef, useState } from 'react'
import { defLoginService } from '../../../api/base/v1/login'
import { defPasswordRecoveryService as service } from '../../../api/base/v1/password_recovery'
import KratosNavBar from '../../../components/KratosNavBar'
import KratosPasswordField from '../../../components/KratosPasswordField'
import KratosSubmitButton from '../../../components/KratosSubmitButton'
import { useI18n } from '../../../locales'
import { PasswordRecoveryIdentifier as Identifier } from '../../../rpc/base/v1/password_recovery'
import type { PasswordRecoveryChallenge } from '../../../rpc/base/v1/password_recovery'
import { useSettingStore, useThemeStore, useUserStore } from '../../../stores'
import { encryptPassword } from '../../../utils/secretCrypto'
import './recovery.scss'

/** 找回密码页面当前步骤。 */
type RecoveryStep = 'loading' | 'choose' | 'request' | 'sent' | 'reset' | 'success' | 'expired' | 'error'

const choices = [
  { type: Identifier.PASSWORD_RECOVERY_IDENTIFIER_USERNAME, label: 'core.recovery.username' },
  { type: Identifier.PASSWORD_RECOVERY_IDENTIFIER_PHONE, label: 'core.recovery.phone' },
  { type: Identifier.PASSWORD_RECOVERY_IDENTIFIER_EMAIL, label: 'core.recovery.email' },
] as const

const recoveryDescriptions = {
  request: 'core.recovery.request_hint',
  sent: 'core.recovery.sent_hint',
  reset: 'core.recovery.reset_hint',
  success: 'core.recovery.success_hint',
  expired: 'core.recovery.expired_hint',
} as const

/** RecoveryPage 按显式步骤展示找回申请和邮件重置。 */
export default function RecoveryPage() {
  const { t } = useI18n()
  const theme = useThemeStore()
  const settings = useSettingStore((state) => state.data)
  const multiTenant = !['false', '0'].includes((settings?.get('enableMultiTenant') ?? 'true').toLowerCase())
  const [step, setStep] = useState<RecoveryStep>('loading')
  const [selected, setSelected] = useState<typeof choices[number]>(choices[0])
  const [tenant, setTenant] = useState('')
  const [account, setAccount] = useState('')
  const [captcha, setCaptcha] = useState({ id: '', image: '', code: '' })
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [mfaCode, setMfaCode] = useState('')
  const [recoveryCode, setRecoveryCode] = useState('')
  const [result, setResult] = useState({ user_name: '', tenant_code: '' })
  const [challenge, setChallenge] = useState<PasswordRecoveryChallenge>()
  const [notice, setNotice] = useState('')
  const ticket = useRef('')

  const loadCaptcha = async () => {
    setCaptcha({ id: '', image: '', code: '' })
    const captchaResult = await defLoginService.Captcha({ type: 'digit' })
    setCaptcha({ id: captchaResult.captcha_id, image: captchaResult.captcha_base64, code: '' })
  }

  /** 仅展示当前链接对应的生效策略和二次验证方式。 */
  const loadPage = async () => {
    const currentTicket = ticket.current
    if (!currentTicket) {
      setStep('choose')
      return
    }
    setStep('loading')
    try {
      const inspected = await service.InspectPasswordRecovery(currentTicket)
      if (ticket.current !== currentTicket) return
      setChallenge(inspected)
      setStep('reset')
    } catch (error) {
      if (ticket.current !== currentTicket) return
      setStep((error as { statusCode?: number })?.statusCode === 404 ? 'expired' : 'error')
    }
  }

  useLoad((options) => {
    setTenant(options.tenant_code || '')
    ticket.current = options.recovery_ticket || ''
    if (process.env.TARO_ENV === 'h5' && !ticket.current) {
      const [, params] = globalThis.location.hash.split('?', 2)
      ticket.current = new URLSearchParams(params).get('recovery_ticket') || ''
    }
    if (!ticket.current) void useSettingStore.getState().loadData().catch(() => undefined)
    void loadPage()
  })

  useEffect(() => {
    if (process.env.TARO_ENV !== 'h5') return
    /** 同一标签页切换找回链接时，不沿用上一个账号的输入。 */
    const onRecoveryHashChange = () => {
      const [path, params] = globalThis.location.hash.slice(1).split('?', 2)
      if (path !== '/pages/login/recovery') return
      const next = new URLSearchParams(params).get('recovery_ticket') || ''
      if (!next || next === ticket.current) return
      ticket.current = next
      clearResetFields()
      setNotice('')
      void loadPage()
    }
    globalThis.addEventListener('hashchange', onRecoveryHashChange)
    return () => globalThis.removeEventListener('hashchange', onRecoveryHashChange)
  })

  /** 切换账号或完成重置时清空密码和二次验证信息。 */
  const clearResetFields = () => {
    setNewPassword('')
    setConfirmPassword('')
    setMfaCode('')
    setRecoveryCode('')
  }

  const choose = (choice: typeof choices[number]) => {
    setSelected(choice)
    setAccount('')
    setNotice('')
    setStep('request')
    void loadCaptcha().catch(() => undefined)
  }

  const submitRequest = async () => {
    const tenantCode = multiTenant ? tenant : '0000'
    if (!tenantCode || !account || !captcha.id || !captcha.code) {
      setNotice(t('core.recovery.required'))
      return
    }
    setNotice('')
    try {
      await service.RequestPasswordRecovery({
        tenant_code: tenantCode, identifier_type: selected.type,
        identifier: account, captcha_id: captcha.id, captcha_code: captcha.code,
      })
      setStep('sent')
    } catch {
      await loadCaptcha().catch(() => undefined)
    }
  }

  /** 加密和提交期间始终使用填写密码时的找回凭据。 */
  const submitReset = async () => {
    if (!newPassword || newPassword !== confirmPassword) {
      setNotice(t('core.recovery.password_mismatch'))
      return
    }
    const currentTicket = ticket.current
    setNotice('')
    try {
      const password = await encryptPassword(newPassword)
      if (ticket.current !== currentTicket) return
      const response = await service.ConfirmPasswordRecovery({
        password, mfa_code: mfaCode, recovery_code: recoveryCode,
      }, currentTicket)
      if (ticket.current !== currentTicket) return
      setResult(response)
      ticket.current = ''
      clearResetFields()
      setStep('success')
    } catch (error) {
      if (ticket.current === currentTicket && (error as { statusCode?: number })?.statusCode === 404) setStep('expired')
    }
  }

  const startAgain = () => {
    ticket.current = ''
    setNotice('')
    if (process.env.TARO_ENV === 'h5') {
      globalThis.history.replaceState(globalThis.history.state, '', '#/pages/login/recovery')
    }
    void useSettingStore.getState().loadData().catch(() => undefined)
    void loadPage()
  }
  /** 使用页面导航返回找回方式或上一页，直接打开时返回登录页。 */
  const goBack = () => {
    if (step === 'request') {
      setStep('choose')
      setNotice('')
      return
    }
    if (step === 'success' || Taro.getCurrentPages().length <= 1) {
      toLogin()
      return
    }
    void Taro.navigateBack().catch(toLogin)
  }

  /** 返回登录页并在重置成功时带上账号信息。 */
  const toLogin = () => {
    if (step === 'success') useUserStore.getState().silentLogout()
    const query = result.user_name
      ? '?user_name=' + encodeURIComponent(result.user_name) + '&tenant_code=' + encodeURIComponent(result.tenant_code)
      : ''
    void Taro.reLaunch({ url: '/pages/login/login' + query })
  }

  const description = recoveryDescriptions[step as keyof typeof recoveryDescriptions]
  const showBack = step === 'choose' || step === 'request' || step === 'sent'

  return (
    <View className={`recovery-page ${process.env.TARO_ENV === 'h5' ? 'recovery-page--h5 ' : ''}${theme.theme === 'light' ? 'theme-light' : 'theme-dark'}`}>
      <View className='recovery-layout'>
        <KratosNavBar title={t('core.recovery.title')} back={showBack} onBack={goBack} />
        <View className='k-glass recovery-card'>
          <View className='k-phd'>
            <View className='k-phd__title'>{t('core.recovery.' + step)}</View>
          </View>
          {description && <Text className='recovery-hint'>{t(description)}</Text>}

          {step === 'choose' && choices.map((choice) => (
            <Button key={choice.type} className='k-set-row k-set-row--arrow recovery-choice' onClick={() => choose(choice)}>
              <Text className='k-set-row__title'>{t(choice.label)}</Text>
            </Button>
          ))}
          {(step === 'request' || step === 'reset') && (
            <View className='recovery-fields'>
              {step === 'request' ? <>
                {multiTenant && <Input className='recovery-input' value={tenant} placeholder={t('core.login.tenant')} aria-label={t('core.login.tenant')} onInput={(e) => setTenant(e.detail.value)} />}
                <Input className='recovery-input' value={account} placeholder={t(selected.label)} aria-label={t(selected.label)} onInput={(e) => setAccount(e.detail.value)} />
                <View className='recovery-captcha'>
                  <Input className='recovery-input' value={captcha.code} placeholder={t('core.login.captcha')} aria-label={t('core.login.captcha')} onInput={(e) => setCaptcha((current) => ({ ...current, code: e.detail.value }))} />
                  <Button className='recovery-captcha-button' aria-label={t('core.recovery.captcha_load')} onClick={() => void loadCaptcha()}>
                    {captcha.image ? <Image className='recovery-captcha-image' src={captcha.image} mode='aspectFit' /> : <Text>{t('core.recovery.captcha_load')}</Text>}
                  </Button>
                </View>
              </> : <>
                <KratosPasswordField
                  kind='new'
                  value={newPassword}
                  policy={challenge?.policy}
                  onChange={(value) => {
                    setNewPassword(value)
                    setNotice('')
                  }}
                />
                <KratosPasswordField
                  kind='confirm'
                  value={confirmPassword}
                  onChange={(value) => {
                    setConfirmPassword(value)
                    setNotice('')
                  }}
                />
                {challenge?.mfa_method === 'totp' && <Input className='recovery-input' value={mfaCode} placeholder={t('core.login.mfa_code')} aria-label={t('core.login.mfa_code')} onInput={(e) => setMfaCode(e.detail.value)} />}
                {challenge?.mfa_method && <Input className='recovery-input' value={recoveryCode} placeholder={t('core.recovery.recovery_code')} aria-label={t('core.recovery.recovery_code')} onInput={(e) => setRecoveryCode(e.detail.value)} />}
              </>}
              {notice && <Text className='recovery-error' aria-live='polite'>{notice}</Text>}
            </View>
          )}
          {step === 'success' && (
            <View className='recovery-account'>
              <Text className='recovery-account__label'>{t('core.recovery.username')}</Text>
              <Text className='recovery-account__value' selectable>{result.user_name}</Text>
            </View>
          )}
        </View>
        {step === 'request' && (
          <KratosSubmitButton className='k-save recovery-primary' onSubmit={submitRequest}>
            {t('core.recovery.send')}
          </KratosSubmitButton>
        )}
        {step === 'reset' && (
          <KratosSubmitButton className='k-save recovery-primary' onSubmit={submitReset}>
            {t('core.recovery.confirm')}
          </KratosSubmitButton>
        )}
        {step === 'success' && <Button className='k-save recovery-primary' onClick={toLogin}>{t('core.recovery.to_login')}</Button>}
        {(step === 'expired' || step === 'sent') && <Button className='k-save recovery-primary' onClick={startAgain}>{t('core.recovery.retry')}</Button>}
        {step === 'error' && <Button className='k-save recovery-primary' onClick={() => void loadPage()}>{t('core.recovery.reload')}</Button>}
      </View>
    </View>
  )
}

import { Input, Text, View } from '@tarojs/components'
import { useState } from 'react'
import { useI18n } from '../locales'
import type { CurrentPasswordPolicy } from '../rpc/base/v1/account'
import KratosPasswordToggle from './KratosPasswordToggle'
import './KratosPasswordField.scss'

/** 设密表单的单个密码输入框，只有新密码展示强度和生效策略。 */
interface KratosPasswordFieldProps {
  kind: 'current' | 'new' | 'confirm'
  value: string
  policy?: CurrentPasswordPolicy
  onChange: (value: string) => void
  onConfirm?: () => void
}

/** KratosPasswordField 独立管理每个输入框的明文显示状态。 */
export default function KratosPasswordField({ kind, value, policy, onChange, onConfirm }: KratosPasswordFieldProps) {
  const { t } = useI18n()
  const [visible, setVisible] = useState(false)
  const label = t(`core.account.${kind}_password`)

  return (
    <View className={`kratos-password-field${process.env.TARO_ENV === 'h5' ? ' kratos-password-field--h5' : ''}`}>
      <Text className='kratos-password-field__label'>{label}</Text>
      <View className='kratos-password-field__control'>
        <Input
          className='kratos-password-field__input'
          password={!visible}
          value={value}
          aria-label={label}
          placeholder={t(`core.account.${kind}_password_placeholder`)}
          onInput={(event) => onChange(event.detail.value)}
          onConfirm={onConfirm}
        />
        <KratosPasswordToggle visible={visible} onToggle={() => setVisible((current) => !current)} />
      </View>
      {kind === 'new' && <PasswordStrength value={value} policy={policy} />}
    </View>
  )
}

/** 沿用微信设密页的强度分级，策略由页面按登录态或找回凭据获取。 */
function PasswordStrength({ value, policy }: Pick<KratosPasswordFieldProps, 'value' | 'policy'>) {
  const { t } = useI18n()
  const classes = [/[a-z]/, /[A-Z]/, /\d/, /[^A-Za-z0-9]/].filter((pattern) => pattern.test(value)).length
  const score = value ? Math.max(1, classes - 1) : 0
  const level = ['empty', 'low', 'medium', 'high'][score]
  const tip = policy
    ? [
        t('core.password.policy_min_length', { count: policy.min_length }),
        t('core.password.policy_complexity', { count: policy.min_complexity_classes }),
        ...(policy.history_count > 0 ? [t('core.password.policy_history', { count: policy.history_count })] : []),
        policy.max_age_days > 0
          ? t('core.password.policy_max_age', { count: policy.max_age_days })
          : t('core.password.policy_no_expiry'),
      ].join(t('core.password.policy_separator'))
    : t('core.password.policy_default')

  return (
    <View className={`kratos-password-strength kratos-password-strength--${level}`}>
      <View className='kratos-password-strength__header'>
        <Text>{t('core.password.strength')}</Text>
        <Text className='kratos-password-strength__level'>{t(`core.password.strength_${level}`)}</Text>
      </View>
      <View className='kratos-password-strength__bars'>
        {[1, 2, 3].map((segment) => (
          <View key={segment} className={`kratos-password-strength__bar${segment <= score ? ' kratos-password-strength__bar--active' : ''}`} />
        ))}
      </View>
      <Text className='kratos-password-strength__tip'>{tip}</Text>
    </View>
  )
}

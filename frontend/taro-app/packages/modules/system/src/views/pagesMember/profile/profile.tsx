import {
  Image,
  Input,
  Label,
  Picker,
  Radio,
  RadioGroup,
  Text,
  View,
} from '@tarojs/components'
import Taro, { useLoad } from '@tarojs/taro'
import { useEffect, useRef, useState } from 'react'
import defaultAvatar from '@liujitcn/kratos-taro-app-core/static/images/avatar.png'
import { defAuthService } from '@liujitcn/kratos-taro-app-core/api/system/app/v1/auth'
import { defBaseDictService } from '@liujitcn/kratos-taro-app-core/api/system/app/v1/base_dict'
import type { BaseDictForm_DictItem } from '@liujitcn/kratos-taro-app-core/rpc/system/app/v1/base_dict'
import type { UserProfileForm } from '@liujitcn/kratos-taro-app-core/rpc/system/app/v1/auth'
import { BaseUserIDType } from '@liujitcn/kratos-taro-app-core/rpc/system/common/v1/common'
import {
  KratosNavBar,
  KratosSubmitButton,
  formatSrc,
  navigateToLogin,
  uploadFile,
  useAppNavigation,
  useI18n,
  useThemeStore,
  useUserStore,
} from '@liujitcn/kratos-taro-app-core'
import './profile.scss'

const IMG_MAX_SIZE = 1024 * 1024
const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const ID_CODE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9-]{0,63}$/

/** ProfilePage 展示并编辑用户个人资料。 */
export default function ProfilePage() {
  const { t } = useI18n()
  const buttons = useAppNavigation((state) => state.buttons)
  const canEdit = buttons.has('app:profile:update')
  // 上传成功后还需调用资料保存接口。
  const canUpload = canEdit && buttons.has('app:profile:avatar')
  const themeStore = useThemeStore()
  const [userInfo, setUserInfo] = useState<UserProfileForm>({
    user_name: '',
    nick_name: '',
    gender: 0,
    phone: '',
    email: '',
    id_type: BaseUserIDType.BASE_USER_ID_TYPE_UNSPECIFIED,
    id_code: '',
    avatar: '',
  })
  const [genderList, setGenderList] = useState<BaseDictForm_DictItem[]>([])
  const [loadState, setLoadState] = useState<'loading' | 'ready' | 'error'>('loading')
  const busyRef = useRef(false)
  const [busy, setBusy] = useState(false)
  const navigateBackTimerRef = useRef<ReturnType<typeof setTimeout>>()
  const ensureAuthenticated = useUserStore((state) => state.ensureAuthenticated)
  const idTypeOptions = [
    { label: t('system.profile.id_type.unspecified'), value: BaseUserIDType.BASE_USER_ID_TYPE_UNSPECIFIED },
    { label: t('system.profile.id_type.id_card'), value: BaseUserIDType.BASE_USER_ID_TYPE_ID_CARD },
    { label: t('system.profile.id_type.passport'), value: BaseUserIDType.BASE_USER_ID_TYPE_PASSPORT },
    { label: t('system.profile.id_type.hk_macao_permit'), value: BaseUserIDType.BASE_USER_ID_TYPE_HK_MACAO_PERMIT },
    { label: t('system.profile.id_type.taiwan_permit'), value: BaseUserIDType.BASE_USER_ID_TYPE_TAIWAN_PERMIT },
    {
      label: t('system.profile.id_type.foreign_permanent_residence'),
      value: BaseUserIDType.BASE_USER_ID_TYPE_FOREIGN_PERMANENT_RESIDENCE,
    },
    { label: t('system.profile.id_type.other'), value: BaseUserIDType.BASE_USER_ID_TYPE_OTHER },
  ]
  const genderLabel = genderList.find((item) => Number(item.value) === userInfo.gender)?.label
  const idTypeIndex = Math.max(0, idTypeOptions.findIndex((item) => item.value === userInfo.id_type))

  useEffect(() => {
    return () => {
      if (navigateBackTimerRef.current) clearTimeout(navigateBackTimerRef.current)
    }
  }, [])

  const requireAuth = () => {
    if (ensureAuthenticated()) return true
    navigateToLogin()
    return false
  }

  /** loadData 同时读取资料和字典，全部就绪后再展示编辑区域。 */
  const loadData = async () => {
    try {
      const [profile, gender] = await Promise.all([
        useUserStore.getState().getUserProfile(),
        defBaseDictService.GetBaseDict({ code: 'base_user_gender' }),
      ])
      setUserInfo(profile)
      setGenderList(gender.items || [])
      setLoadState('ready')
    } catch {
      setLoadState('error')
    }
  }

  useLoad(() => {
    if (requireAuth()) void loadData()
  })

  /** 选图、上传和保存互斥，使用同步锁挡住重新渲染前的连续点击。 */
  const runExclusive = async (action: () => Promise<void>) => {
    if (busyRef.current || navigateBackTimerRef.current) return
    busyRef.current = true
    setBusy(true)
    try {
      await action()
    } finally {
      busyRef.current = false
      setBusy(false)
    }
  }

  /** 上传只更新头像预览，其他字段保留上传期间的编辑，由保存按钮统一提交。 */
  const onAvatarChange = () => runExclusive(async () => {
    if (!canUpload || !requireAuth()) return
    try {
      const selected =
        process.env.TARO_ENV === 'weapp'
          ? await Taro.chooseMedia({ count: 1, mediaType: ['image'] })
          : await Taro.chooseImage({ count: 1 })
      const file = selected.tempFiles[0]
      const filePath = 'tempFilePath' in file ? file.tempFilePath : file.path
      if (file.size > IMG_MAX_SIZE) {
        await Taro.showToast({ title: t('system.profile.photo_limit'), icon: 'none', duration: 1500 })
        return
      }
      const fileInfo = await uploadFile('avatar', filePath)
      setUserInfo((current) => ({ ...current, avatar: fileInfo.url }))
      await Taro.showToast({ icon: 'none', title: t('system.profile.avatar_pending') })
    } catch (error) {
      if ((error as { errMsg?: string })?.errMsg?.includes('cancel')) return
      await Taro.showToast({ icon: 'error', title: t('system.profile.avatar_upload_failed') })
    }
  })

  /** 校验并保存可编辑的个人资料。 */
  const onSubmit = () => runExclusive(async () => {
    if (!canEdit || !requireAuth()) return
    if (userInfo.email && !EMAIL_PATTERN.test(userInfo.email)) {
      await Taro.showToast({ icon: 'none', title: t('system.profile.email_invalid') })
      return
    }
    if (userInfo.id_code && !ID_CODE_PATTERN.test(userInfo.id_code)) {
      await Taro.showToast({ icon: 'none', title: t('system.profile.id_code_invalid') })
      return
    }
    await defAuthService.UpdateUserProfile({
      user_profile: {
        ...userInfo,
        user_name: userInfo.user_name?.trim() ? userInfo.user_name : '',
      },
    })
    await useUserStore.getState().getUserProfile()
    await Taro.showToast({ icon: 'success', title: t('system.profile.save_success') })
    navigateBackTimerRef.current = setTimeout(() => {
      navigateBackTimerRef.current = undefined
      void Taro.navigateBack()
    }, 400)
  })

  return (
    <View
      className={`profile-viewport ${themeStore.theme === 'light' ? 'theme-light' : 'theme-dark'}`}
    >
      <View className='profile-content'>
        <KratosNavBar title={t('system.profile.title')} />

        {loadState === 'ready' ? (
          <>
            <View className='k-glass k-glass--lit k-pfx profile-id' onClick={canUpload && !busy ? onAvatarChange : undefined}>
              <View className='profile-id__main'>
                <View className='k-pfx__av'>
                  <Image className='profile-av-img' src={userInfo.avatar ? formatSrc(userInfo.avatar) : defaultAvatar} mode='aspectFill' />
                </View>
                <View className='profile-id__meta'>
                  <View className='k-pfx__nm'>{userInfo.nick_name || t('system.profile.title')}</View>
                  <View className='k-pfx__ac'>{userInfo.user_name}</View>
                </View>
              </View>
              {canUpload && <View className='k-pfx__ent'>{t('system.profile.avatar_change')}</View>}
            </View>

            <View className={canEdit ? 'k-glass profile-form' : 'k-glass profile-form profile-form--readonly'}>
              <View className='k-phd'>
                <View className='k-phd__title'>{t('system.profile.title')}</View>
                {!canEdit && <Text className='profile-readonly'>{t('system.profile.read_only')}</Text>}
              </View>

              <View className='k-field'>
                <Text className='k-field__k'>{t('system.profile.user_name')}</Text>
                {canEdit && userInfo.user_name_editable ? (
                  <Input className='k-field__v profile-input' maxlength={50} value={userInfo.user_name} placeholder={t('system.profile.user_name')} onInput={(event) => setUserInfo((current) => ({ ...current, user_name: event.detail.value }))} />
                ) : <Text className='k-field__v'>{userInfo.user_name || '—'}</Text>}
              </View>
              <View className='k-field'>
                <Text className='k-field__k'>{t('system.profile.mobile')}</Text>
                {canEdit ? (
                  <Input className='k-field__v profile-input' maxlength={20} placeholder={t('system.profile.mobile')} value={userInfo.phone} onInput={(event) => setUserInfo((current) => ({ ...current, phone: event.detail.value }))} />
                ) : <Text className='k-field__v'>{userInfo.phone || '—'}</Text>}
              </View>
              <View className='k-field'>
                <Text className='k-field__k'>{t('system.profile.nick_name')}</Text>
                {canEdit ? (
                  <Input className='k-field__v profile-input' placeholder={t('system.profile.nick_name_placeholder')} value={userInfo.nick_name} onInput={(event) => setUserInfo((current) => ({ ...current, nick_name: event.detail.value }))} />
                ) : <Text className='k-field__v'>{userInfo.nick_name || '—'}</Text>}
              </View>
              <View className='k-field'>
                <Text className='k-field__k'>{t('system.profile.email')}</Text>
                {canEdit ? (
                  <Input className='k-field__v profile-input' type='text' placeholder={t('system.profile.email_placeholder')} value={userInfo.email} onInput={(event) => setUserInfo((current) => ({ ...current, email: event.detail.value }))} />
                ) : <Text className='k-field__v'>{userInfo.email || '—'}</Text>}
              </View>
              {canEdit ? (
                <Picker
                  mode='selector'
                  range={idTypeOptions.map((item) => item.label)}
                  value={idTypeIndex}
                  onChange={(event) => setUserInfo((current) => ({ ...current, id_type: idTypeOptions[Number(event.detail.value)]?.value ?? BaseUserIDType.BASE_USER_ID_TYPE_UNSPECIFIED }))}
                >
                  <View className='k-field profile-field--sub'>
                    <Text className='k-field__k'>{t('system.profile.id_type')}</Text>
                    <Text className='k-field__v'>{idTypeOptions[idTypeIndex]?.label}</Text>
                  </View>
                </Picker>
              ) : (
                <View className='k-field'>
                  <Text className='k-field__k'>{t('system.profile.id_type')}</Text>
                  <Text className='k-field__v'>{idTypeOptions[idTypeIndex]?.label}</Text>
                </View>
              )}
              <View className='k-field'>
                <Text className='k-field__k'>{t('system.profile.id_code')}</Text>
                {canEdit ? (
                  <Input className='k-field__v profile-input' type='text' placeholder={t('system.profile.id_code_placeholder')} value={userInfo.id_code} onInput={(event) => setUserInfo((current) => ({ ...current, id_code: event.detail.value }))} />
                ) : <Text className='k-field__v'>{userInfo.id_code || '—'}</Text>}
              </View>
              <View className='k-field'>
                <Text className='k-field__k'>{t('system.profile.gender')}</Text>
                {canEdit ? (
                  <RadioGroup className='profile-radios' onChange={(event) => setUserInfo((current) => ({ ...current, gender: Number(event.detail.value) }))}>
                    {genderList.map((item) => (
                      <Label className='profile-radio' key={item.value}>
                        <Radio
                          value={item.value}
                          color={themeStore.colors.primary}
                          checked={userInfo.gender === Number(item.value)}
                        />
                        {item.label}
                      </Label>
                    ))}
                  </RadioGroup>
                ) : <Text className='k-field__v'>{genderLabel || '—'}</Text>}
              </View>

              {canEdit && <KratosSubmitButton disabled={busy} onSubmit={onSubmit}>{t('common.action.save')}</KratosSubmitButton>}
            </View>
          </>
        ) : (
          <View className='profile-loading'>
            {t(loadState === 'loading' ? 'core.status.loading' : 'core.status.PAGE_UNAVAILABLE')}
          </View>
        )}
      </View>
    </View>
  )
}

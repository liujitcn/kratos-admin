import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { resolve } from 'node:path'
import test from 'node:test'

test('H5 修改密码和小程序首次重置共用设置入口及密码页', async () => {
  const settings = await readFile(
    resolve(import.meta.dirname, '../src/views/pagesMember/settings/settings.uvue'),
    'utf8',
  )
  const component = await readFile(
    resolve(
      import.meta.dirname,
      '../src/views/pagesMember/settings/components/ChangePasswordEntry.uvue',
    ),
    'utf8',
  )
  const page = await readFile(
    resolve(
      import.meta.dirname,
      '../src/views/pagesMember/password/components/ChangePasswordPage.uvue',
    ),
    'utf8',
  )
  const pages = await readFile(resolve(import.meta.dirname, '../src/pages.ts'), 'utf8')
  const api = await readFile(
    resolve(import.meta.dirname, '../../../core/src/api/base/v1/account.ts'),
    'utf8',
  )

  assert.match(settings, /#ifdef H5 \|\| MP-WEIXIN[\s\S]*ChangePasswordEntry[\s\S]*#endif/)
  assert.match(component, /menu.viewKey === 'PASSWORD'/)
  assert.match(component, /navigateAppView\('PASSWORD'\)/)
  assert.match(page, /menu.viewKey === 'PASSWORD'/)
  assert.doesNotMatch(component, /change-password-dialog/)
  assert.match(page, /KratosNavBar/)
  assert.match(page, /defAccountService\.GetCurrentPasswordPolicy/)
  assert.match(page, /defAccountService\.UpdateUserPassword/)
  assert.match(page, /defOauthService\.SetWechatMiniPassword/)
  assert.match(page, /!miniReset && !oldPassword/)
  assert.match(component, /h5_password_set === false/)
  assert.match(page, /password_policy_min_length/)
  assert.match(page, /reLaunch\(\{ url: '\/pages\/login\/login' \}\)/)
  assert.match(pages, /pagesMember\/password\/password/)
  assert.match(api, /const ACCOUNT_URL = '\/v1\/base\/account'/)
  assert.doesNotMatch(component, /\/v1\/admin\/auth/)
  assert.doesNotMatch(api, /\/v1\/admin\/auth/)
})

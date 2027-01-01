import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import ts from 'typescript'

const require = createRequire(import.meta.url)
const fromVue = createRequire(require.resolve('vue/package.json'))
const { renderToString } = fromVue('@vue/server-renderer')

/** loadProfile 编译真实模板，用可控请求检查加载前后渲染内容。 */
async function loadProfile(allowed = ['app:profile:update', 'app:profile:avatar']) {
  const source = await readFile(
    new URL('../src/views/pagesMember/profile/profile.uvue', import.meta.url),
    'utf8',
  )
  const { descriptor } = parse(source, { filename: 'profile.vue' })
  const script = compileScript(descriptor, { id: 'profile-test', inlineTemplate: true })
  const { outputText } = ts.transpileModule(script.content, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  })
  let onLoad
  let resolveProfile
  let rejectProfile
  let resolveGender
  const profile = new Promise((resolve, reject) => {
    resolveProfile = resolve
    rejectProfile = reject
  })
  const gender = new Promise((resolve) => {
    resolveGender = resolve
  })
  const store = { ensureAuthenticated: () => true, userInfo: {} }
  const requests = []
  let resolveUpload
  const uploadFile = () =>
    new Promise((resolve) => {
      resolveUpload = resolve
    })
  const toasts = []
  const exports = {}
  runInNewContext(outputText, {
    exports,
    uni: {
      showToast: ({ title }) => toasts.push(title),
      chooseImage: ({ success }) => success({ tempFiles: [{ path: 'avatar.jpg', size: 100 }] }),
      chooseMedia: () => {},
    },
    setTimeout: () => 0,
    require(name) {
      if (name === 'vue')
        return {
          ...vue,
          onBeforeUnmount: () => {},
          resolveComponent: (name) =>
            ['picker', 'radio', 'radio-group'].includes(name) ? name : vue.resolveComponent(name),
        }
      if (name === '@dcloudio/uni-app')
        return {
          onLoad: (callback) => {
            onLoad = callback
          },
        }
      if (name.endsWith('/stores'))
        return {
          useUserStore: () => store,
          useThemeStore: () => ({ themeClass: 'theme-light', colors: {} }),
        }
      if (name.endsWith('/utils/file')) return { uploadFile }
      if (name.endsWith('/utils/index')) return { formatSrc: (url) => url }
      if (name.endsWith('/auth'))
        return {
          defAuthService: {
            GetUserProfile: () => profile,
            UpdateUserProfile: ({ user_profile }) => requests.push(user_profile),
          },
        }
      if (name.endsWith('/base_dict')) return { defBaseDictService: { GetBaseDict: () => gender } }
      if (name.endsWith('/common'))
        return {
          BaseUserIDType: Object.fromEntries(
            [
              'UNSPECIFIED',
              'ID_CARD',
              'PASSPORT',
              'HK_MACAO_PERMIT',
              'TAIWAN_PERMIT',
              'FOREIGN_PERMANENT_RESIDENCE',
              'OTHER',
            ].map((name, value) => [`BASE_USER_ID_TYPE_${name}`, value]),
          ),
        }
      if (name === '@liujitcn/kratos-uni-app-core')
        return {
          useI18n: () => ({ t: (key) => key }),
          useAppNavigation: () => ({ buttons: vue.ref(new Set(allowed)) }),
        }
      if (name.endsWith('KratosNavBar.uvue')) return { default: 'nav' }
      if (name.endsWith('KratosSubmitButton.uvue')) return { default: 'submit-button' }
      return {}
    },
  })
  const render = exports.default.setup({}, { expose: () => {} })
  let tree
  return {
    render: () =>
      renderToString(vue.createSSRApp({ render: (...args) => (tree = render(...args)) })),
    find: (predicate) => findNode(tree, predicate),
    start: () => onLoad(),
    resolveProfile,
    rejectProfile,
    resolveGender,
    resolveUpload: (file) => resolveUpload(file),
    store,
    requests,
    toasts,
  }
}

/** 按模板渲染结果定位控件，使用真实的表单事件。 */
function findNode(node, predicate) {
  if (!vue.isVNode(node)) return undefined
  if (predicate(node)) return node
  for (const child of Array.isArray(node.children) ? node.children : []) {
    const found = findNode(child, predicate)
    if (found) return found
  }
}

test('资料和字典加载齐之前不显示空表单，加载后一次展示真实内容', async () => {
  const runtime = await loadProfile()
  assert.doesNotMatch(await runtime.render(), /class="[^"]*profile-form/)
  runtime.start()
  runtime.resolveProfile({
    user_name: 'tester',
    nick_name: 'Test',
    email: 'profile@example.test',
    id_type: 1,
  })
  await new Promise(setImmediate)
  assert.doesNotMatch(await runtime.render(), /class="[^"]*profile-form/)
  runtime.resolveGender({ items: [{ value: '1', label: 'Test gender' }] })
  await new Promise(setImmediate)
  const html = await runtime.render()
  assert.match(html, /class="[^"]*profile-form/)
  assert.match(html, /profile@example\.test/)
  assert.match(html, /system\.profile\.id_type\.id_card/)
})

test('没有修改权限时以文本展示资料，空值不显示输入提示，单独授权上传也不提供修改入口', async () => {
  for (const allowed of [[], ['app:profile:avatar']]) {
    const runtime = await loadProfile(allowed)
    runtime.start()
    runtime.resolveProfile({
      user_name: 'tester',
      user_name_editable: true,
      email: 'profile@example.test',
      gender: 2,
    })
    runtime.resolveGender({ items: [{ value: '2', label: '女' }] })
    await new Promise(setImmediate)
    const html = await runtime.render()
    assert.match(html, /profile@example\.test/)
    assert.match(html, /system\.profile\.read_only/)
    assert.match(html, />女<\/text>/)
    assert.match(html, />—<\/text>/)
    assert.doesNotMatch(html, /<input|<picker|<radio|submit-button|system\.profile\.avatar_change/)
    assert.doesNotMatch(html, /placeholder/)
    assert.deepEqual(runtime.requests, [])
  }
})

test('资料加载失败时保留错误提示，不开放默认值表单', async () => {
  const runtime = await loadProfile()
  runtime.start()
  runtime.rejectProfile(new Error('profile unavailable'))
  runtime.resolveGender({ items: [] })
  await new Promise(setImmediate)
  const html = await runtime.render()
  assert.doesNotMatch(html, /class="[^"]*profile-form/)
  assert.match(html, /core\.status\.PAGE_UNAVAILABLE/)
})

test('用户名留空时可以保存资料，保留已保存的用户名', async () => {
  for (const existingName of ['', 'tester']) {
    const runtime = await loadProfile()
    runtime.start()
    runtime.resolveProfile({
      user_name: existingName,
      user_name_editable: true,
      email: 'profile@example.test',
    })
    runtime.resolveGender({ items: [] })
    await new Promise(setImmediate)
    const html = await runtime.render()
    assert.match(html, />system\.profile\.user_name<\/text>/)
    const userName = runtime.find((node) => node.props?.placeholder === 'system.profile.user_name')
    userName.props['onUpdate:modelValue'](existingName ? '   ' : '')
    const save = runtime.find((node) => node.type === 'submit-button')
    await save.props['on-submit']()
    assert.deepEqual(runtime.toasts, ['system.profile.save_success'])
    assert.equal(runtime.requests.length, 1)
    assert.equal(runtime.requests[0].user_name, '')
    assert.equal(runtime.requests[0].email, 'profile@example.test')
    assert.equal(runtime.store.userInfo.user_name, existingName)
  }
})

test('慢速上传期间拒绝保存，头像与最新输入仅在点击保存后一起提交', async () => {
  const runtime = await loadProfile()
  runtime.start()
  runtime.resolveProfile({ user_name: 'tester', nick_name: 'old' })
  runtime.resolveGender({ items: [] })
  await new Promise(setImmediate)
  await runtime.render()
  runtime.find((node) => node.props?.class?.endsWith(' profile-id')).props.onTap()
  await runtime.render()
  const save = runtime.find((node) => node.type === 'submit-button')
  assert.equal(save.props.disabled, true)
  await save.props['on-submit']()
  const nick = runtime.find(
    (node) => node.props?.placeholder === 'system.profile.nick_name_placeholder',
  )
  nick.props['onUpdate:modelValue']('edited')
  runtime.resolveUpload({ url: 'avatar.jpg' })
  await new Promise(setImmediate)
  assert.equal(runtime.requests.length, 0)
  await runtime.render()
  await runtime.find((node) => node.type === 'submit-button').props['on-submit']()
  assert.equal(runtime.requests.length, 1)
  assert.equal(runtime.requests[0].nick_name, 'edited')
  assert.equal(runtime.requests[0].avatar, 'avatar.jpg')
})

import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { transform } from 'esbuild'

/** loadProfile 用实际页面和可控请求复现首屏加载，保留 Hook 状态以检查后续渲染。 */
async function loadProfile(allowed = ['app:profile:update', 'app:profile:avatar']) {
  const source = await readFile(new URL('../src/views/pagesMember/profile/profile.tsx', import.meta.url), 'utf8')
  const { code } = await transform(source, { loader: 'tsx', format: 'cjs', jsxFactory: 'jsx', jsxFragment: 'fragment', define: { 'process.env.TARO_ENV': '"h5"' } })
  const state = []
  let cursor = 0
  let onLoad
  let resolveProfile
  let rejectProfile
  let resolveGender
  const profile = new Promise((resolve, reject) => { resolveProfile = resolve; rejectProfile = reject })
  const gender = new Promise((resolve) => { resolveGender = resolve })
  const store = { ensureAuthenticated: () => true, getUserProfile: () => profile }
  const useUserStore = (selector) => selector(store)
  useUserStore.getState = () => store
  const requests = []
  let resolveUpload
  const uploadFile = () => new Promise((resolve) => { resolveUpload = resolve })
  const toasts = []
  const pageModule = { exports: {} }
  runInNewContext(code, {
    module: pageModule, exports: pageModule.exports,
    setTimeout: () => 0,
    jsx: (type, props, ...children) => ({ type, props: props || {}, children: children.flat(Infinity) }),
    fragment: 'fragment',
    require(name) {
      if (name === 'react') return {
        useState(initial) {
          const index = cursor++
          if (!(index in state)) state[index] = typeof initial === 'function' ? initial() : initial
          return [state[index], (next) => { state[index] = typeof next === 'function' ? next(state[index]) : next }]
        },
        useRef(initial) {
          const index = cursor++
          if (!(index in state)) state[index] = { current: initial }
          return state[index]
        },
        useEffect: () => {},
      }
      if (name === '@tarojs/components') return Object.fromEntries(['Button', 'Image', 'Input', 'Label', 'Picker', 'Radio', 'RadioGroup', 'Text', 'View'].map(tag => [tag, tag]))
      if (name === '@tarojs/taro') return {
        chooseImage: async () => ({ tempFiles: [{ path: 'avatar.jpg', size: 100 }] }),
        useLoad: (callback) => { onLoad ||= callback },
        showToast: ({ title }) => toasts.push(title),
      }
      if (name.endsWith('/auth')) return {
        defAuthService: { UpdateUserProfile: ({ user_profile }) => requests.push(user_profile) },
      }
      if (name.endsWith('/base_dict')) return { defBaseDictService: { GetBaseDict: () => gender } }
      if (name.endsWith('/common')) return { BaseUserIDType: Object.fromEntries(['UNSPECIFIED', 'ID_CARD', 'PASSPORT', 'HK_MACAO_PERMIT', 'TAIWAN_PERMIT', 'FOREIGN_PERMANENT_RESIDENCE', 'OTHER'].map((idType, value) => [`BASE_USER_ID_TYPE_${idType}`, value])) }
      if (name === '@liujitcn/kratos-taro-app-core') return {
        uploadFile,
        formatSrc: (url) => url,
        useUserStore,
        useI18n: () => ({ t: key => key }),
        useAppNavigation: (selector) => selector({ buttons: new Set(allowed) }),
        useThemeStore: () => ({ theme: 'light', colors: {} }),
        KratosNavBar: 'NavBar',
        KratosSubmitButton: 'SubmitButton',
      }
      return {}
    },
  })
  return {
    render: () => { cursor = 0; return pageModule.exports.default() },
    start: () => onLoad(), resolveProfile, rejectProfile, resolveGender,
    requests, toasts, resolveUpload: (file) => resolveUpload(file),
  }
}

/** findNode 按渲染结果定位表单区域或输入控件。 */
function findNode(node, predicate) {
  if (!node || typeof node !== 'object') return undefined
  if (predicate(node)) return node
  for (const child of node.children || []) {
    const found = findNode(child, predicate)
    if (found) return found
  }
}

test('资料和字典加载齐之前不显示空表单，加载后一次展示真实内容', async () => {
  const runtime = await loadProfile()
  const isForm = node => node.props.className?.includes('profile-form')
  assert.equal(findNode(runtime.render(), isForm), undefined)
  runtime.start()
  runtime.resolveProfile({ user_name: 'tester', nick_name: 'Test', email: 'profile@example.test', id_type: 1 })
  await new Promise(setImmediate)
  assert.equal(findNode(runtime.render(), isForm), undefined)
  runtime.resolveGender({ items: [{ value: '1', label: 'Test gender' }] })
  await new Promise(setImmediate)
  const tree = runtime.render()
  assert.ok(findNode(tree, isForm))
  assert.equal(findNode(tree, node => node.type === 'Input' && node.props.value === 'profile@example.test').props.value, 'profile@example.test')
  assert.ok(findNode(tree, node => node.type === 'Picker' && node.props.value === 1))
})

test('没有修改权限时以文本展示资料，空值不显示输入提示，单独授权上传也不提供修改入口', async () => {
  for (const allowed of [[], ['app:profile:avatar']]) {
    const runtime = await loadProfile(allowed)
    runtime.render()
    runtime.start()
    runtime.resolveProfile({
      user_name: 'tester',
      user_name_editable: true,
      email: 'profile@example.test',
      gender: 2,
    })
    runtime.resolveGender({ items: [{ value: '2', label: '女' }] })
    await new Promise(setImmediate)
    const tree = runtime.render()
    for (const value of ['system.profile.read_only', 'profile@example.test', '女', '—']) {
      assert.ok(findNode(tree, node => node.type === 'Text' && node.children.includes(value)))
    }
    assert.equal(findNode(tree, node => ['Input', 'Picker', 'RadioGroup', 'SubmitButton'].includes(node.type)), undefined)
    assert.equal(findNode(tree, node => node.children?.includes('system.profile.avatar_change')), undefined)
    assert.deepEqual(runtime.requests, [])
  }
})

test('资料加载失败时保留错误提示，不开放默认值表单', async () => {
  const runtime = await loadProfile()
  runtime.render()
  runtime.start()
  runtime.rejectProfile(new Error('profile unavailable'))
  runtime.resolveGender({ items: [] })
  await new Promise(setImmediate)
  const tree = runtime.render()
  assert.equal(findNode(tree, node => node.props.className?.includes('profile-form')), undefined)
  assert.ok(findNode(tree, node => node.children?.includes('core.status.PAGE_UNAVAILABLE')))
})

test('用户名留空时可以保存其他资料', async () => {
  const runtime = await loadProfile()
  runtime.render()
  runtime.start()
  runtime.resolveProfile({ user_name: '', user_name_editable: true, email: 'profile@example.test' })
  runtime.resolveGender({ items: [] })
  await new Promise(setImmediate)
  const tree = runtime.render()
  assert.ok(findNode(tree, node => node.type === 'Text' && node.children.includes('system.profile.user_name')))
  assert.ok(findNode(tree, node => node.type === 'Input' && node.props.placeholder === 'system.profile.user_name'))
  const save = findNode(tree, node => node.type === 'SubmitButton')
  await save.props.onSubmit()
  assert.deepEqual(runtime.toasts, ['system.profile.save_success'])
  assert.equal(runtime.requests.length, 1)
  assert.equal(runtime.requests[0].user_name, '')
  assert.equal(runtime.requests[0].email, 'profile@example.test')
})

test('慢速上传期间拒绝保存，头像与最新输入仅在点击保存后一起提交', async () => {
  const runtime = await loadProfile()
  runtime.render()
  runtime.start()
  runtime.resolveProfile({ user_name: 'tester', nick_name: 'old' })
  runtime.resolveGender({ items: [] })
  await new Promise(setImmediate)
  const tree = runtime.render()
  const upload = findNode(tree, node => node.props.className?.endsWith(' profile-id')).props.onClick()
  await new Promise(setImmediate)
  assert.equal(findNode(runtime.render(), node => node.type === 'SubmitButton').props.disabled, true)
  await findNode(tree, node => node.type === 'SubmitButton').props.onSubmit()
  findNode(tree, node => node.type === 'Input' && node.props.value === 'old').props.onInput({ detail: { value: 'edited' } })
  runtime.resolveUpload({ url: 'avatar.jpg' })
  await upload
  assert.equal(runtime.requests.length, 0)
  await findNode(runtime.render(), node => node.type === 'SubmitButton').props.onSubmit()
  assert.equal(runtime.requests.length, 1)
  assert.equal(runtime.requests[0].nick_name, 'edited')
  assert.equal(runtime.requests[0].avatar, 'avatar.jpg')
})

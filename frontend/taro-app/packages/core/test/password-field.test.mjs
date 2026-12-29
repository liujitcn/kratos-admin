import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { transform } from 'esbuild'

const source = await readFile(new URL('../src/components/KratosPasswordField.tsx', import.meta.url), 'utf8')
const { code } = await transform(source, {
  loader: 'tsx', format: 'cjs', jsxFactory: 'jsx', define: { 'process.env.TARO_ENV': '"h5"' },
})

/** 渲染真实密码框，记录控件属性与策略文案使用的插值。 */
function mountField(kind) {
  const component = { exports: {} }
  let visible
  const controls = {}
  const messages = new Map()
  runInNewContext(code, {
    module: component,
    exports: component.exports,
    jsx(type, props) {
      if (typeof type === 'function') return type(props)
      controls[type] = props
    },
    require(name) {
      if (name === 'react') return {
        useState(initial) {
          visible ??= initial
          return [visible, update => { visible = update(visible) }]
        },
      }
      if (name === '@tarojs/components') return { Input: 'input', View: 'view', Text: 'text' }
      if (name === './KratosPasswordToggle') return 'toggle'
      if (name === '../locales') return {
        useI18n: () => ({ t: (key, params) => {
          messages.set(key, params?.count)
          return key
        } }),
      }
      return {}
    },
  })
  return (value, policy) => {
    messages.clear()
    component.exports.default({ kind, value, policy })
    return { ...controls, messages }
  }
}

test('新密码和确认密码默认隐藏，单独切换时保留原值', () => {
  const password = mountField('new')
  const confirm = mountField('confirm')
  const initial = password('Example123')
  assert.equal(initial.input.password, true)
  assert.equal(initial.toggle.visible, false)
  initial.toggle.onToggle()
  const shown = password('Example123')
  assert.equal(shown.input.password, false)
  assert.equal(shown.toggle.visible, true)
  assert.equal(shown.input.value, 'Example123')
  const confirmation = confirm('Example123')
  assert.equal(confirmation.input.password, true)
  assert.equal(confirmation.messages.has('core.password.strength'), false)
  shown.toggle.onToggle()
  assert.equal(password('Example123').input.password, true)
})

test('新密码按传入策略展示限制，关闭历史限制和有效期后同步更新', () => {
  const password = mountField('new')
  const policy = { min_length: 12, min_complexity_classes: 4, history_count: 5, max_age_days: 90 }
  const { messages } = password('Example12345!', policy)
  assert.ok(messages.has('core.password.strength_high'))
  assert.equal(messages.get('core.password.policy_min_length'), 12)
  assert.equal(messages.get('core.password.policy_complexity'), 4)
  assert.equal(messages.get('core.password.policy_history'), 5)
  assert.equal(messages.get('core.password.policy_max_age'), 90)
  const next = password('', { ...policy, history_count: 0, max_age_days: 0 })
  assert.ok(next.messages.has('core.password.strength_empty'))
  assert.ok(next.messages.has('core.password.policy_no_expiry'))
  assert.equal(next.messages.has('core.password.policy_history'), false)
  assert.equal(next.messages.has('core.password.policy_max_age'), false)
})

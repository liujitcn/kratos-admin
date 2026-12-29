import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { transform } from 'esbuild'

/** 编译真实组件并保留两次渲染之间的状态，模拟同一帧的连续操作。 */
async function loadButton(props) {
  const source = await readFile(new URL('../src/components/KratosSubmitButton.tsx', import.meta.url), 'utf8')
  const { code } = await transform(source, { loader: 'tsx', format: 'cjs', jsxFactory: 'jsx' })
  const component = { exports: {} }
  const ref = {}
  const locked = { current: false }
  let pending = false
  runInNewContext(code, {
    module: component,
    exports: component.exports,
    jsx: (type, attributes, children) => ({ ...attributes, children }),
    require(name) {
      if (name === 'react') return {
        forwardRef: (render) => render,
        useImperativeHandle: (target, create) => { target.current = create() },
        useRef: () => locked,
        useState: () => [pending, (value) => { pending = value }],
      }
      if (name === '@tarojs/components') return { Button: 'button' }
      return {}
    },
  })
  const render = () => component.exports.default(props, ref)
  return { render, ref }
}

test('点击和回车只提交一次，保留原文案，失败后允许重试', async () => {
  const request = Promise.withResolvers()
  let calls = 0
  const { render, ref } = await loadButton({
    children: '保存',
    onSubmit: () => (++calls === 1 ? request.promise : Promise.resolve()),
  })
  const idle = render()
  assert.equal(idle.disabled, undefined)
  const task = idle.onClick()
  await ref.current.submit()
  assert.equal(calls, 1)
  const busy = render()
  assert.equal(busy.disabled, true)
  assert.equal(busy.children, '保存')
  assert.equal(busy.loading, undefined)
  request.reject(new Error('save failed'))
  await assert.rejects(task, /save failed/)
  assert.equal(render().disabled, undefined)
  await ref.current.submit()
  assert.equal(calls, 2)
  assert.equal(render().disabled, undefined)
})

test('业务禁用同时阻止点击和键盘提交', async () => {
  const { render, ref } = await loadButton({ disabled: true, onSubmit: () => assert.fail() })
  const button = render()
  assert.equal(button.disabled, true)
  await button.onClick()
  await ref.current.submit()
})

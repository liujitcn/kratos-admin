import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

/** 编译实际组件模板，分别通过按钮事件和公开方法触发同一个提交任务。 */
function loadButton(props) {
  const filename = fileURLToPath(
    new URL('../src/components/KratosSubmitButton.uvue', import.meta.url),
  )
  const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
  const script = compileScript(descriptor, {
    id: 'submit-button-test',
    inlineTemplate: true,
    fs: { fileExists: existsSync, readFile: (path) => readFileSync(path, 'utf8') },
  })
  const { outputText } = ts.transpileModule(script.content, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  })
  const exports = {}
  runInNewContext(outputText, {
    exports,
    require: () => ({ ...vue, renderSlot: () => '保存' }),
  })
  let exposed
  const render = exports.default.setup(props, { expose: (value) => (exposed = value) })
  return { button: () => render({ ...props, $slots: {} }, []).props, submit: exposed.submit }
}

test('点击和回车只提交一次，失败后允许重试', async () => {
  const request = Promise.withResolvers()
  let calls = 0
  const { button, submit } = loadButton({
    onSubmit: () => (++calls === 1 ? request.promise : Promise.resolve()),
  })
  assert.equal(button().disabled, false)
  const task = button().onTap()
  await submit()
  assert.equal(calls, 1)
  assert.equal(button().disabled, true)
  assert.equal(button().loading, undefined)
  request.reject(new Error('save failed'))
  await assert.rejects(task, /save failed/)
  assert.equal(button().disabled, false)
  await submit()
  assert.equal(calls, 2)
  assert.equal(button().disabled, false)
})

test('业务禁用同时阻止点击和键盘提交', async () => {
  const { button, submit } = loadButton({ disabled: true, onSubmit: () => assert.fail() })
  assert.equal(button().disabled, true)
  await button().onTap()
  await submit()
})

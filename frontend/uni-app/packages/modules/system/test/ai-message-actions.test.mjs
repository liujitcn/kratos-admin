import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import ts from 'typescript'

/** 加载页面的真实动作逻辑，仅替换翻译和三个服务的请求边界。 */
async function loadActions() {
  const source = await readFile(
    new URL('../src/views/pagesMember/ai/messageActions.ts', import.meta.url),
    'utf8',
  )
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ESNext },
  })
  const mocks = `
    const Status = { AI_MESSAGE_STATUS_GENERATING: 1, AI_MESSAGE_STATUS_SUCCESS: 2, AI_MESSAGE_STATUS_FAILED: 3, AI_MESSAGE_STATUS_WAITING_APPROVAL: 4 }
    const AiMemoryScopeType = { AI_MEMORY_SCOPE_TYPE_USER: 1 }, AiMemoryType = { AI_MEMORY_TYPE_FACT: 2 }
    const t = (key, args) => args?.title || key
    export const requests = []
    const service = new Proxy({}, { get: (_, name) => request => requests.push([name, request]) })
    const defAiMemoryService = service, defAiSessionService = service, defAiMessageService = service
  `
  return import(
    `data:text/javascript;base64,${Buffer.from(mocks + outputText.replace(/^import[^\n]+\n/gm, '')).toString('base64')}`
  )
}

const allButtons = new Set([
  'app:ai:message:send',
  'app:ai:message:edit',
  'app:ai:message:retry',
  'app:ai:message:regenerate',
  'app:ai:message:delete',
  'app:ai:memory:create',
  'app:ai:session:create',
  'app:ai:session:branch',
])

const user = { role: 'user', id: '9007199254740993', status: 2, content: '问题' }
const reply = { ...user, role: 'ai', content: '回复' }

test('未授权时保留本地操作，分支和重新生成还需新建和发送权限', async () => {
  const { resolveMessageActions } = await loadActions()
  const buttons = new Set(['app:ai:message:regenerate', 'app:ai:session:branch'])
  const actions = (item) => resolveMessageActions(item, [user, reply], false, true, buttons)
  assert.deepEqual(actions(user), ['copy'])
  assert.deepEqual(actions(reply), ['copy', 'speak', 'info'])
  assert.deepEqual(actions({ ...reply, status: 4 }), [])
  buttons.add('app:ai:session:create')
  buttons.add('app:ai:message:send')
  assert.deepEqual(actions(reply), ['copy', 'regenerate', 'branch', 'speak', 'info'])
})

test('消息操作区分角色、最新轮次、朗读能力和只读会话', async () => {
  const { resolveMessageActions } = await loadActions()
  const actions = (...args) => resolveMessageActions(...args, allButtons)
  const list = [user, reply]
  assert.deepEqual(actions(user, list, false, true), ['copy', 'edit', 'delete'])
  const shortcut = { ...user, input_content: { shortcut_prompt: '原提示词' } }
  assert.deepEqual(actions(shortcut, [shortcut, reply], false, true), ['copy', 'delete'])
  assert.ok(actions(reply, [shortcut, reply], false, true).includes('regenerate'))
  assert.deepEqual(actions(reply, list, false, true), [
    'copy',
    'regenerate',
    'branch',
    'speak',
    'remember',
    'delete',
    'info',
  ])
  assert.deepEqual(actions(reply, list, true, true), ['copy', 'info'])
  assert.deepEqual(actions({ ...user, status: 1 }, list, false, true), [])
  assert.deepEqual(actions({ ...reply, status: 4 }, list, false, true), ['delete'])
  assert.deepEqual(actions({ ...user, id: '1' }, list, false, true), ['copy', 'delete'])
  assert.deepEqual(actions({ ...reply, id: '1' }, list, false, false), [
    'copy',
    'branch',
    'remember',
    'delete',
    'info',
  ])
})

test('失败消息仅允许重试可安全重放的最新持久化轮次', async () => {
  const { resolveMessageActions } = await loadActions()
  const actions = (...args) => resolveMessageActions(...args, allButtons)
  const failed = { ...user, status: 3 }
  assert.ok(actions(failed, [failed], false, false).includes('retry'))
  assert.deepEqual(actions({ ...failed, localOnly: true }, [failed], false, false), [
    'copy',
    'delete',
  ])
  for (const blocks of [
    [{ type: 'reply_error', code: 'PERMISSION_DENIED' }],
    [{ type: 'reply_error', code: 'TOOL_OUTCOME_UNKNOWN' }],
    [
      { type: 'approval_outcome', execution: 'unknown' },
      { type: 'approval_outcome', state: 'approved' },
    ],
  ]) {
    const item = { ...failed, output_content: { blocks_json: JSON.stringify(blocks) } }
    assert.deepEqual(actions(item, [item], false, true), ['copy', 'delete'])
  }
  const toolFailed = { ...reply, tools: [{ status: 'failed' }] }
  assert.equal(actions(toolFailed, [toolFailed], false, false).includes('regenerate'), false)
})

test('请求使用原会话与无损消息编号，拒绝编辑快捷提问，分支保留终端，记忆保留来源', async () => {
  const { requestMessageAction: send, requests } = await loadActions()
  const session = { id: '12', terminal: 2 }
  const ids = { session_id: session.id, message_id: user.id }
  await assert.rejects(send('delete', { ...session, read_only: true }, user))
  await assert.rejects(send('delete', session, { ...user, localOnly: true }))
  await assert.rejects(send('edit', session, user, '  '))
  assert.equal(requests.length, 0)
  const shortcut = { ...user, input_content: { shortcut_prompt: '原提示词' } }
  await assert.rejects(send('edit', session, shortcut, '新问题'))
  await send('edit', session, user, '新问题')
  await send('retry', session, { ...user, status: 3 })
  await send('regenerate', session, reply)
  await send('delete', session, reply)
  await send('branch', session, reply)
  await send('remember', session, { ...reply, content: '你好"\n😃'.repeat(5000) })
  assert.deepEqual(requests.slice(0, 5), [
    ['UpdateAiMessage', { ...ids, content: '新问题' }],
    ['RetryAiUserMessage', ids],
    ['RegenerateAiMessage', ids],
    ['DeleteAiMessage', ids],
    [
      'CreateAiSessionBranch',
      { source_session_id: '12', anchor_message_id: user.id, title: reply.content, terminal: 2 },
    ],
  ])
  const [name, memory] = requests[5]
  assert.equal(name, 'CreateAiMemory')
  assert.equal(memory.source_session_id, session.id)
  assert.equal(memory.source_message_id, user.id)
  assert.equal(JSON.parse(memory.content_json).source_message_id, user.id)
  assert.ok(memory.content_json.length <= 16000)
  assert.equal(Array.from(memory.display_content).length, 2000)
})

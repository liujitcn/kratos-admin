import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import ts from 'typescript'

/** loadActions 加载页面实际操作方法，隔离弹窗和接口以验证确认前后的副作用。 */
async function loadActions(
  allowed = ['app:message:archive', 'app:message:restore', 'app:message:delete'],
  detailVisible = true,
) {
  const source = await readFile(
    new URL('../src/views/pagesMember/message/index.uvue', import.meta.url),
    'utf8',
  )
  const script = source.match(/<script\b[^>]*>([\s\S]*?)<\/script>/)[1]
  const file = ts.createSourceFile('message.ts', script, ts.ScriptTarget.Latest, true)
  const methods = []
  function visit(node) {
    if (
      ts.isFunctionDeclaration(node) &&
      ['toggleArchive', 'deleteItem', 'openDetail', 'markAllRead'].includes(node.name?.text)
    )
      methods.push(node.getText(file))
    ts.forEachChild(node, visit)
  }
  visit(file)
  assert.equal(methods.length, 4)
  const { outputText } = ts.transpileModule(methods.join('\n'), {
    compilerOptions: { target: ts.ScriptTarget.ES2022 },
  })
  const calls = []
  const dialogs = []
  let resolveModal
  const actions = runInNewContext(
    `${outputText}\n({ toggleArchive, deleteItem, openDetail, markAllRead })`,
    {
      uni: {
        showModal: (options) => {
          dialogs.push(options)
          return new Promise((resolve) => {
            resolveModal = resolve
          })
        },
      },
      t: (key) => key,
      themeStore: { colors: {} },
      canOpenDetail: { value: detailVisible },
      navigateAppView: (view, params) => calls.push(`${view}:${params.id}`),
      buttons: { value: new Set(allowed) },
      defNotificationService: {
        ArchiveNotification: async ({ id }) => calls.push(`ArchiveNotification:${id}`),
        RestoreNotification: async ({ id }) => calls.push(`RestoreNotification:${id}`),
        DeleteNotification: async ({ id }) => calls.push(`DeleteNotification:${id}`),
        GetNotificationSummary: async () => ({ latest_delivery_id: 42 }),
        MarkAllNotificationRead: async ({ before_delivery_id: id }) => calls.push(`readAll:${id}`),
      },
      refresh: async () => {
        calls.push('refresh')
      },
      refreshNotificationSummary: async () => {
        calls.push('summary')
        return 0
      },
    },
  )
  return { ...actions, calls, dialogs, respond: (confirm) => resolveModal({ confirm }) }
}

for (const [method, api] of [
  ['toggleArchive', 'ArchiveNotification'],
  ['deleteItem', 'DeleteNotification'],
]) {
  for (const confirm of [false, true]) {
    test(`${method} 确认前不请求接口，${confirm ? '确认后执行' : '取消后不执行'}`, async () => {
      const runtime = await loadActions()
      const pending = runtime[method]({ id: 7, allow_archive: true, allow_delete: true })
      assert.deepEqual(runtime.calls, [])
      assert.equal(runtime.dialogs.length, 1)
      runtime.respond(confirm)
      await pending
      assert.deepEqual(runtime.calls, confirm ? [`${api}:7`, 'refresh', 'summary'] : [])
    })
  }
  test(`${method} 无操作权限时不弹窗或请求接口`, async () => {
    const runtime = await loadActions()
    await runtime[method]({ id: 7, allow_archive: false, allow_delete: false })
    assert.deepEqual(runtime.calls, [])
    assert.equal(runtime.dialogs.length, 0)
  })
}

test('有消息操作能力但角色未获按钮授权时不弹窗、不发请求', async () => {
  const runtime = await loadActions([])
  await runtime.toggleArchive({ id: 7, allow_archive: true })
  await runtime.toggleArchive({ id: 8, archived_at: '2026-11-13 10:00:00' })
  await runtime.deleteItem({ id: 9, allow_delete: true })
  assert.deepEqual(runtime.calls, [])
  assert.equal(runtime.dialogs.length, 0)
})

test('恢复消息沿用现有流程', async () => {
  const runtime = await loadActions()
  await runtime.toggleArchive({ id: 7, archived_at: '2026-11-13 10:00:00' })
  assert.deepEqual(runtime.calls, ['RestoreNotification:7', 'refresh', 'summary'])
  assert.equal(runtime.dialogs.length, 0)
})

test('没有详情权限时不跳转，已读操作留给详情页加载成功后执行', async () => {
  for (const visible of [false, true]) {
    const runtime = await loadActions(['app:message:read'], visible)
    await runtime.openDetail({ id: 7 })
    assert.deepEqual(runtime.calls, visible ? ['MESSAGE_DETAIL:7'] : [])
  }
})

test('全部已读使用全局汇总水位，即使当前分类没有可见消息', async () => {
  const runtime = await loadActions(['app:message:readAll'])
  await runtime.markAllRead()
  assert.deepEqual(runtime.calls, ['readAll:42', 'refresh', 'summary'])
})

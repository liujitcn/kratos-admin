import { t } from '@liujitcn/kratos-uni-app-core'
import { defAiMemoryService } from '../../../api/base/v1/ai_memory'
import { defAiMessageService } from '../../../api/base/v1/ai_message'
import { defAiSessionService } from '../../../api/base/v1/ai_session'
import { AiMemoryScopeType, AiMemoryType } from '../../../rpc/base/v1/ai_memory'
import {
  AiMessageStatus as Status,
  type AiMessage,
  type AiSession,
} from '../../../rpc/base/v1/ai_session'

/** 消息操作栏和长按菜单共用的动作。 */
export type MessageAction =
  | 'copy'
  | 'edit'
  | 'retry'
  | 'regenerate'
  | 'branch'
  | 'speak'
  | 'remember'
  | 'delete'
  | 'info'

/** 一条持久化消息在界面中拆成提问、回复两个气泡。 */
type Bubble = AiMessage & { role: 'user' | 'ai'; content: string; localOnly?: boolean }

/** 按管理端的轮次、审批和失败状态过滤操作，不允许重放结果不明的工具调用。 */
export function resolveMessageActions(
  item: Bubble,
  messages: Bubble[],
  readOnly: boolean,
  canSpeak: boolean,
  buttons: ReadonlySet<string>,
): MessageAction[] {
  if (item.status === Status.AI_MESSAGE_STATUS_GENERATING) return []
  const actions: MessageAction[] = item.content ? ['copy'] : []
  const reply = item.role === 'ai'
  if (readOnly) {
    if (reply && !item.localOnly) actions.push('info')
    return actions
  }
  const canDelete = buttons.has('app:ai:message:delete')
  if (item.status === Status.AI_MESSAGE_STATUS_WAITING_APPROVAL) return canDelete ? ['delete'] : []
  if (item.localOnly) return [...actions, 'delete']

  const latest = messages[messages.length - 1]
  const current = latest?.id === item.id && !latest.localOnly
  const blocks = messageBlocks(item.output_content?.blocks_json)
  const outcomes = blocks?.filter((block) => block.type === 'approval_outcome')
  const outcome = outcomes?.[outcomes.length - 1]
  const unsafe =
    !blocks ||
    blocks.some(
      (block) =>
        (block.type === 'reply_error' &&
          (block.code === 'PERMISSION_DENIED' || block.code === 'TOOL_OUTCOME_UNKNOWN')) ||
        (block.type === 'approval_outcome' && block.execution === 'unknown'),
    )
  const failedTool = item.tools?.some((tool) =>
    ['error', 'failed', 'fail', 'timeout'].includes(tool.status?.toLowerCase()),
  )
  const retryable =
    current &&
    !unsafe &&
    !failedTool &&
    (!outcome ||
      outcome.state === 'approved' ||
      (outcome.state === 'expired' && outcome.retryable === true))

  // 编辑、重试和重新生成都会再次提交模型请求。
  const canSend = buttons.has('app:ai:message:send')
  const canRegenerate = canSend && buttons.has('app:ai:message:regenerate')
  if (
    !reply &&
    current &&
    !unsafe &&
    !item.input_content?.shortcut_prompt &&
    canSend &&
    buttons.has('app:ai:message:edit')
  )
    actions.push('edit')
  if (item.status === Status.AI_MESSAGE_STATUS_FAILED && retryable) {
    if (reply && canRegenerate) actions.push('regenerate')
    if (!reply && canSend && buttons.has('app:ai:message:retry')) actions.push('retry')
  }
  if (reply && item.status === Status.AI_MESSAGE_STATUS_SUCCESS) {
    if (retryable && canRegenerate) actions.push('regenerate')
    if (
      !unsafe &&
      !outcome &&
      buttons.has('app:ai:session:create') &&
      buttons.has('app:ai:session:branch')
    )
      actions.push('branch')
    if (item.content && canSpeak) actions.push('speak')
    if (item.content && buttons.has('app:ai:memory:create')) actions.push('remember')
  }
  if (canDelete) actions.push('delete')
  if (reply) actions.push('info')
  return actions
}

/** 读取服务端结构化状态；无法识别的旧数据不开放重放和分支。 */
function messageBlocks(raw?: string): Record<string, unknown>[] | undefined {
  if (!raw) return []
  try {
    const blocks = JSON.parse(raw)
    if (Array.isArray(blocks)) return blocks.filter((block) => block && typeof block === 'object')
  } catch {
    // 非结构化的历史数据没有可核对的执行结果。
  }
  return undefined
}

/** 仅提交已确认的持久化操作，交由页面按原会话合并结果。 */
export async function requestMessageAction(
  action: MessageAction,
  session: AiSession,
  item: Bubble,
  editedContent?: string,
): Promise<{ session?: AiSession; messages?: AiMessage[] }> {
  if (session.read_only || item.localOnly) throw new Error(t('system.ai.action.failed'))
  const request = { session_id: session.id, message_id: item.id }
  switch (action) {
    case 'edit':
      if (item.input_content?.shortcut_prompt) throw new Error(t('system.ai.action.failed'))
      if (!editedContent?.trim()) throw new Error(t('system.ai.action.empty'))
      return defAiMessageService.UpdateAiMessage({ ...request, content: editedContent })
    case 'retry':
      return defAiMessageService.RetryAiUserMessage(request)
    case 'regenerate':
      return defAiMessageService.RegenerateAiMessage(request)
    case 'delete':
      await defAiMessageService.DeleteAiMessage(request)
      return {}
    case 'branch': {
      const question = item.input_content?.content || item.content || t('system.ai.new_session')
      return defAiSessionService.CreateAiSessionBranch({
        source_session_id: session.id,
        anchor_message_id: item.id,
        terminal: session.terminal,
        title: t('system.ai.action.branch_title', {
          title: Array.from(question.replace(/\s+/g, ' ').trim()).slice(0, 18).join(''),
        }),
      })
    }
    case 'remember':
      await defAiMemoryService.CreateAiMemory({
        scope_type: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER,
        scope_id: '',
        memory_type: AiMemoryType.AI_MEMORY_TYPE_FACT,
        memory_key: `assistant_message_${item.id}`,
        content_json: serializeRememberedContent(item.content, item.id),
        display_content: Array.from(item.content).slice(0, 2000).join(''),
        importance: 50,
        expires_at: undefined,
        source_session_id: session.id,
        source_message_id: item.id,
      })
      return {}
    default:
      throw new Error(t('system.ai.action.failed'))
  }
}

/** 与管理端一致，按 JSON 转义后的实际长度截取记忆，保留完整来源编号。 */
function serializeRememberedContent(text: string, messageID: string) {
  const chars = Array.from(text)
  let low = 0
  let high = Math.min(chars.length, 15000)
  let result = ''
  while (low <= high) {
    const count = Math.floor((low + high) / 2)
    const candidate = JSON.stringify({
      text: chars.slice(0, count).join(''),
      source_message_id: messageID,
    })
    if (candidate.length <= 16000) {
      result = candidate
      low = count + 1
    } else {
      high = count - 1
    }
  }
  return result
}

/** 每个聊天页只持有一条朗读任务，旧任务的结束回调不能取消新任务。 */
export function createMessageSpeech() {
  const engine =
    typeof window !== 'undefined' && typeof SpeechSynthesisUtterance !== 'undefined'
      ? window.speechSynthesis
      : undefined
  let current:
    | { key: string; utterance: SpeechSynthesisUtterance; notify: (key: string) => void }
    | undefined
  const stop = () => {
    if (!current) return
    const previous = current
    current = undefined
    engine?.cancel()
    previous.notify('')
  }
  return {
    supported: Boolean(engine),
    stop,
    toggle(key: string, text: string, notify: (key: string) => void) {
      const playing = current?.key === key
      stop()
      if (!engine || playing) return
      const utterance = new SpeechSynthesisUtterance(text)
      const finish = () => {
        if (current?.utterance !== utterance) return
        current = undefined
        notify('')
      }
      utterance.onend = finish
      utterance.onerror = finish
      current = { key, utterance, notify }
      notify(key)
      engine.speak(utterance)
    },
  }
}

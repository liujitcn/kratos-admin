import { Button, ScrollView, Text, Textarea, View } from '@tarojs/components'
import Taro, { useLoad, useDidShow, useDidHide } from '@tarojs/taro'
import { useEffect, useMemo, useRef, useState } from 'react'
import {
  getCurrentLocale,
  KratosEmpty,
  KratosNavBar,
  t,
  uploadFile,
  useAppTabBarVisible,
  useAppNavigation,
  useI18n,
  useThemeStore,
} from '@liujitcn/kratos-taro-app-core'
import { UniIcon } from '@liujitcn/kratos-taro-app-ui'
import { isAuthExpiredError } from '@liujitcn/kratos-taro-app-core/utils/http'
import {
  defAiMessageService,
  StreamAiMessageByChunkedRequest,
} from '../../../api/base/v1/ai_message'
import { defAiSessionService } from '../../../api/base/v1/ai_session'
import { defAiToolService } from '../../../api/base/v1/ai_tool'
import { defAiModelService } from '../../../api/base/v1/ai_provider'
import { defAiKnowledgeService } from '../../../api/base/v1/ai_knowledge'
import { getAiAutomationRun, defAiAutomationService } from '../../../api/base/v1/ai_automation'
import { parseAiResultParams } from './resultLink'
import type { AiAttachment, AiMessage, AiSession } from '../../../rpc/base/v1/ai_session'
import type { AiProviderModelOption } from '../../../rpc/base/v1/ai_provider'
import type { AiKnowledgeOption } from '../../../rpc/base/v1/ai_knowledge'
import type { AiShortcut, AiToolCall } from '../../../rpc/base/v1/ai_tool'
import { AiMessageStatus } from '../../../rpc/base/v1/ai_session'
import { Terminal } from '../../../rpc/base/v1/ai_tool'
import Composer from './components/Composer'
import ShortcutPrompt from './components/ShortcutPrompt'
import SessionDrawer from './components/SessionDrawer'
import WorkspacePanel from './components/WorkspacePanel'
import DetailsSheet from './components/DetailsSheet'
import { type AiWorkspaceHandle, type AiWorkspaceView, workspaceTimestamp } from './workspace'
import type { AiAutomationRun } from '../../../rpc/base/v1/ai_automation'
import { openAiWorkspaceFile } from '../../../api/base/v1/ai_file'
import WelcomePanel from './components/WelcomePanel'
import ApprovalCard from './components/ApprovalCard'
import MessageActions from './components/MessageActions'
import {
  createMessageSpeech,
  requestMessageAction,
  resolveMessageActions,
  type MessageAction,
} from './messageActions'
import { resolveModelDisplayName } from './modelDisplay'
import { loadStoredModelSelection, saveModelSelection } from './modelSelection'
import {
  type AiStreamEvent,
  type AiStreamPayload,
  type AiStreamTool,
  createAiEventStreamTextParser,
  mergeAiToolActivity,
  parseAiEventStreamText,
  readAiEventStream,
  readAiMessageEvents,
} from './stream'
import './index.scss'

type ChatRole = 'user' | 'ai'

type ChatMessageItem = AiMessage & {
  key: string
  messageID: string
  role: ChatRole
  content: string
  status: AiMessageStatus
  tools: AiStreamTool[]
  model: string
  replySource: string
  fallback: boolean
  fallbackReason: string
  tokenTotal: number
  firstTokenMs: number
  durationMs: number
  localOnly?: boolean
  streamKey?: string
}

/** 快捷方式、补充文本和附件共同组成一份会话草稿。 */
type ChatDraft = { text: string; attachments: AiAttachment[]; shortcut?: AiShortcut }

type AttachmentUpload = { path: string; name: string; size: number }
/** 当前执行或只读补读任务，取消后拒绝晚到结果。 */
type StreamTask = { abort: () => void; aborted: boolean; finished: boolean; success?: boolean; messageID?: string }
type MessageMap = Record<string, ChatMessageItem[]>

const AI_TERMINAL = Terminal.TERMINAL_APP
const LOCAL_USER_MESSAGE_PREFIX = 'ai-user-local'
const PENDING_MESSAGE_ID = 'pending'
const MAX_ATTACHMENT_COUNT = 6
const STARTER_PROMPT_PAGE_SIZE = 4

/** AiPage 展示 AI 助手对话与会话历史。 */
export default function AiPage() {
  useI18n()
  const buttons = useAppNavigation((state) => state.buttons)
  const ready = useAppNavigation((state) => state.ready)
  const themeStore = useThemeStore()
  /** 底部导航是否真实渲染；未渲染时不预留导航高度，避免输入区下方出现空白带。 */
  const hasTabBar = useAppTabBarVisible('pagesMember/ai/index')
  const windowInfo = Taro.getWindowInfo() as ReturnType<typeof Taro.getWindowInfo> & {
    safeAreaInsets?: { top?: number; bottom?: number }
  }
  let safeAreaTop =
    windowInfo.safeArea?.top || windowInfo.statusBarHeight || windowInfo.safeAreaInsets?.top || 0
  if (process.env.TARO_ENV === 'weapp') safeAreaTop ||= 44
  const drawerTopPadding = `${safeAreaTop + 12}px`

  const [showSessionDrawer, setShowSessionDrawer] = useState(false)
  const [showShortcuts, setShowShortcuts] = useState(false)
  const [activeView, setActiveView] = useState<AiWorkspaceView>('chat')
  const [workspaceTitle, setWorkspaceTitle] = useState('system.ai.workspace.automations')
  const [pendingCount, setPendingCount] = useState(0)
  const [currentRun, setCurrentRun] = useState<AiAutomationRun>()
  const [replyMenuKey, setReplyMenuKey] = useState('')
  const [replyDetails, setReplyDetails] = useState(false)
  const [editor, setEditor] = useState<{ key: string; content: string }>()
  const [speech] = useState(createMessageSpeech)
  const [speakingKey, setSpeakingKey] = useState('')
  const chatRevision = useRef(0)
  // 每个会话独立锁定确认和提交；生成类操作额外记录被替换的轮次。
  const pendingActionsRef = useRef(new Map<string, string>())
  const [pendingActions, setPendingActions] = useState(() => new Map<string, string>())
  const [attachmentText, setAttachmentText] = useState<{ name: string; content: string }>()
  const [expandedTools, setExpandedTools] = useState('')
  const workspacePanel = useRef<AiWorkspaceHandle>(null)
  const [activeSessionID, setActiveSessionIDState] = useState('')
  const [drafts, setDrafts] = useState<Record<string, ChatDraft>>({})
  const draft = drafts[activeSessionID] ?? { text: '', attachments: [] }
  const [isRecording, setIsRecording] = useState(false)
  const [starterPromptGroupIndex, setStarterPromptGroupIndex] = useState(0)
  const [sessionKeyword, setSessionKeyword] = useState('')
  const [loadingSessions, setLoadingSessionsState] = useState(false)
  const [loadingShortcuts, setLoadingShortcutsState] = useState(false)
  const [loadingSessionID, setLoadingSessionIDState] = useState('')
  const [uploadingAttachment, setUploadingAttachment] = useState(false)
  const [sendingSessionMap, setSendingSessionMap] = useState<Record<string, boolean>>({})
  const [chatBottomAnchor, setChatBottomAnchor] = useState('')
  const [sessions, setSessionsState] = useState<AiSession[]>([])
  const [messages, setMessagesState] = useState<MessageMap>({})
  const [modelProviders, setModelProviders] = useState<AiProviderModelOption[]>([])
  const [selectedProviderId, setSelectedProviderId] = useState(0)
  const [selectedModelName, setSelectedModelName] = useState('')
  const [knowledgeOptions, setKnowledgeOptions] = useState<AiKnowledgeOption[]>([])
  const [selectedKnowledgeIds, setSelectedKnowledgeIds] = useState<number[]>([])
  const [starterShortcuts, setStarterShortcuts] = useState<AiShortcut[]>([])

  const pageVisibleRef = useRef(true)
  const activeSessionIDRef = useRef('')
  const sessionsRef = useRef<AiSession[]>([])
  const messagesRef = useRef<MessageMap>({})
  const sendingSessionMapRef = useRef<Record<string, boolean>>({})
  const loadingSessionsRef = useRef(false)
  const loadingShortcutsRef = useRef(false)
  const loadingSessionIDRef = useRef('')
  const runningStreamTaskMap = useRef(new Map<string, StreamTask>())
  const pendingDeltaMap = useRef(new Map<string, AiStreamPayload>())
  const pendingDeltaTimer = useRef<ReturnType<typeof setTimeout>>()
  const scrollTimer = useRef<ReturnType<typeof setTimeout>>()

  const filteredSessions = useMemo(() => {
    const keyword = sessionKeyword.trim()
    if (!keyword) return sessions
    return sessions.filter((item) => item.title.includes(keyword) || item.summary.includes(keyword))
  }, [sessionKeyword, sessions])
  const busySessionIds = useMemo(() => sessions
    .filter(({ id }) => sendingSessionMap[id] || pendingActions.has(id) || loadingSessionID === id)
    .map(({ id }) => id), [sessions, sendingSessionMap, pendingActions, loadingSessionID])
  const currentSessionReadOnly = Boolean(
    sessions.find((session) => session.id === activeSessionID)?.read_only,
  )
  const canSend = !currentSessionReadOnly && buttons.has('app:ai:message:send') &&
    (!!activeSessionID || buttons.has('app:ai:session:create'))
  const canUpload = canSend && buttons.has('app:ai:message:upload')
  const isSessionReadOnly = (id: string) =>
    Boolean(sessionsRef.current.find((session) => session.id === id)?.read_only)
  const currentMessages = messages[activeSessionID] ?? []
  const hasMessages = currentMessages.length > 0
  const currentSessionSending = Boolean(activeSessionID && sendingSessionMap[activeSessionID])
  const regeneratingID = pendingActions.get(activeSessionID)
  const generating = currentSessionSending || Boolean(regeneratingID) || currentMessages.some(
    (item) => item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING,
  )
  const actionsDisabled = loadingSessions || loadingSessionID === activeSessionID || regeneratingID === ''
  const replyMenu = currentMessages.find((item) => item.key === replyMenuKey)
  const editingItem = currentMessages.find((item) => item.key === editor?.key)

  /** 图标行与长按菜单共用权限；生成期间只允许复制其他轮次。 */
  const actionsFor = (item: ChatMessageItem, allowed = buttons): MessageAction[] => {
    if (regeneratingID === item.messageID) return []
    const actions = resolveMessageActions(item, currentMessages, currentSessionReadOnly, speech.supported, allowed)
    return generating ? actions.filter((action) => action === 'copy') : actions
  }
  const actionDisabled = (action: MessageAction, item: ChatMessageItem, locked = actionsDisabled) =>
    locked && action !== 'copy' && !(action === 'speak' && speakingKey === item.key)
  const menuActions = replyMenu ? actionsFor(replyMenu) : []
  const starterPromptPageCount = Math.max(
    1,
    Math.ceil(starterShortcuts.length / STARTER_PROMPT_PAGE_SIZE),
  )
  const canRefreshStarterPrompts = starterShortcuts.length > STARTER_PROMPT_PAGE_SIZE
  const starterPromptStart =
    (starterPromptGroupIndex % starterPromptPageCount) * STARTER_PROMPT_PAGE_SIZE
  const starterPrompts = starterShortcuts.slice(
    starterPromptStart,
    starterPromptStart + STARTER_PROMPT_PAGE_SIZE,
  )
  const hour = new Date().getHours()
  const greetingPeriod =
    hour < 11
      ? t('system.ai.period.morning')
      : hour < 14
        ? t('system.ai.period.noon')
        : hour < 18
          ? t('system.ai.period.afternoon')
          : t('system.ai.period.evening')
  const aiGreetingMessage = t('system.ai.greeting', { period: greetingPeriod })
  const composerPlaceholder = isRecording
    ? t('system.ai.recording')
    : uploadingAttachment
      ? t('system.ai.attachment_uploading')
      : draft.shortcut
        ? t('system.ai.placeholder.supplement')
        : hasMessages
          ? t('system.ai.placeholder.continue')
          : t('system.ai.placeholder.default')
  const sendBlocked =
    !canSend ||
    loadingSessions ||
    !!loadingSessionID ||
    uploadingAttachment ||
    generating ||
    pendingActions.has(activeSessionID) ||
    isRecording ||
    currentMessages.some(
      (item) => item.status === AiMessageStatus.AI_MESSAGE_STATUS_WAITING_APPROVAL,
    )
  const isSubmitDisabled =
    sendBlocked || (!draft.shortcut && !draft.text.trim() && !draft.attachments.length)
  const shortcutsDisabled = sendBlocked || loadingShortcuts

  /** 闭包锁定操作发起时的会话，上传完成后也只更新原会话草稿。 */
  const updateDraft = (update: (current: ChatDraft) => ChatDraft) => {
    setDrafts((current) => ({
      ...current,
      [activeSessionID]: update(current[activeSessionID] ?? { text: '', attachments: [] }),
    }))
  }

  /** 切换聊天上下文时关闭旧消息浮层，晚到的分支结果不再接管当前页面。 */
  const leaveChat = () => {
    chatRevision.current++
    speech.stop()
    setReplyMenuKey('')
    setEditor(undefined)
    setShowShortcuts(false)
  }

  const setActiveSessionID = (sessionID: string) => {
    if (activeSessionIDRef.current !== sessionID) leaveChat()
    activeSessionIDRef.current = sessionID
    setActiveSessionIDState(sessionID)
  }

  const setSessions = (next: AiSession[] | ((current: AiSession[]) => AiSession[])) => {
    const resolved = typeof next === 'function' ? next(sessionsRef.current) : next
    sessionsRef.current = resolved
    setSessionsState(resolved)
  }

  const setMessages = (next: MessageMap | ((current: MessageMap) => MessageMap)) => {
    const resolved = typeof next === 'function' ? next(messagesRef.current) : next
    messagesRef.current = resolved
    setMessagesState(resolved)
  }

  const updateSessionMessages = (
    sessionID: string,
    next: ChatMessageItem[] | ((current: ChatMessageItem[]) => ChatMessageItem[]),
  ) => {
    const current = messagesRef.current[sessionID] ?? []
    const resolved = typeof next === 'function' ? next(current) : next
    setMessages({ ...messagesRef.current, [sessionID]: resolved })
  }

  const setLoadingSessions = (loading: boolean) => {
    loadingSessionsRef.current = loading
    setLoadingSessionsState(loading)
  }

  const setLoadingShortcuts = (loading: boolean) => {
    loadingShortcutsRef.current = loading
    setLoadingShortcutsState(loading)
  }

  const setLoadingSessionID = (sessionID: string) => {
    loadingSessionIDRef.current = sessionID
    setLoadingSessionIDState(sessionID)
  }

  const setSessionSending = (sessionID: string, sending: boolean) => {
    if (!sessionID) return
    const next = { ...sendingSessionMapRef.current, [sessionID]: sending }
    sendingSessionMapRef.current = next
    setSendingSessionMap(next)
  }

  const isSessionSending = (sessionID: string) =>
    Boolean(sessionID && sendingSessionMapRef.current[sessionID])

  /** 等待指定会话的历史加载完成，避免发送消息与加载竞态。 */
  const waitForMessagesLoaded = async (sessionID: string) => {
    while (loadingSessionIDRef.current === sessionID) {
      await new Promise((resolve) => setTimeout(resolve, 16))
    }
  }

  const scrollChatToBottom = () => {
    setChatBottomAnchor('')
    if (scrollTimer.current) clearTimeout(scrollTimer.current)
    scrollTimer.current = setTimeout(() => setChatBottomAnchor('chat-bottom'), 0)
  }

  const upsertSession = (session: AiSession) => {
    setSessions([session, ...sessionsRef.current.filter((item) => item.id !== session.id)])
  }

  const flushAiDelta = () => {
    if (pendingDeltaTimer.current) clearTimeout(pendingDeltaTimer.current)
    pendingDeltaTimer.current = undefined
    if (!pendingDeltaMap.current.size) return
    const payloadList = Array.from(pendingDeltaMap.current.values())
    pendingDeltaMap.current.clear()
    for (const payload of payloadList) {
      const sessionID = payload.session_id
      if (!sessionID || !messagesRef.current[sessionID]) continue
      updateSessionMessages(sessionID, (current) =>
        appendStreamingDelta(ensureStreamingMessage(current, payload), payload),
      )
      scrollChatToBottom()
    }
  }

  const queueAiDelta = (payload: AiStreamPayload) => {
    const { session_id: sessionID, message_id: messageID } = payload
    if (!sessionID || !messageID || !messagesRef.current[sessionID]) return
    const key = buildStreamMessageKey(sessionID, messageID)
    const cachedPayload = pendingDeltaMap.current.get(key)
    pendingDeltaMap.current.set(key, {
      ...payload,
      delta: `${cachedPayload?.delta ?? ''}${payload.delta ?? ''}`,
    })
    if (pendingDeltaTimer.current) return
    pendingDeltaTimer.current = setTimeout(flushAiDelta, 32)
  }

  const handleAiFinish = (payload: AiStreamPayload, task?: StreamTask) => {
    const sessionID = payload.session_id
    if (!sessionID) return
    if (task) task.finished = true
    flushAiDelta()
    const nextMessages = normalizeMessageList(payload.messages)
    if (task) task.success = hasSuccessfulAiMessages(nextMessages)
    const current = messagesRef.current[sessionID] ?? []
    const streamKey = payload.message_id ? buildStreamMessageKey(sessionID, payload.message_id) : ''
    const hasLocalStreamingMessages = current.some(
      (item) => item.localOnly && item.streamKey === streamKey,
    )
    updateSessionMessages(
      sessionID,
      nextMessages.length || !hasLocalStreamingMessages
        ? replacePendingMessages(current, nextMessages, payload)
        : current,
    )
    scrollChatToBottom()
    if (payload.session) upsertSession(normalizeSession(payload.session))
  }

  const handleAiError = (payload: AiStreamPayload, task?: StreamTask) => {
    const sessionID = payload.session_id
    if (!sessionID) return
    if (task) {
      task.finished = true
      task.success = false
    }
    flushAiDelta()
    const nextMessages = normalizeMessageList(payload.messages)
    updateSessionMessages(sessionID, (current) =>
      nextMessages.length
        ? replacePendingMessages(current, nextMessages, payload)
        : markThinkingMessageFailed(ensureStreamingMessage(current, payload)),
    )
    scrollChatToBottom()
  }

  const appendAiActivity = (payload: AiStreamPayload) => {
    const sessionID = payload.session_id
    const activity = payload.activity
    if (!sessionID || !payload.message_id || !activity) return
    const streamKey = buildStreamMessageKey(sessionID, payload.message_id)
    updateSessionMessages(sessionID, (current) =>
      ensureStreamingMessage(current, payload).map((item) => {
        if (item.streamKey !== streamKey || item.role === 'user') return item
        return { ...item, tools: mergeAiToolActivity(item.tools, activity) }
      }),
    )
  }

  const handleAiStreamEvent = (event: AiStreamEvent, task?: StreamTask) => {
    if (task?.aborted || (task && runningStreamTaskMap.current.get(event.payload.session_id) !== task)) return
    if (task) task.messageID = event.payload.message_id
    if (event.event === 'delta') {
      if (event.payload.delta) queueAiDelta(event.payload)
      return
    }
    if (event.event === 'activity') {
      appendAiActivity(event.payload)
      return
    }
    if (event.event === 'finish' || event.event === 'approval_required') {
      handleAiFinish(event.payload, task)
      return
    }
    handleAiError(event.payload, task)
  }

  /** 显式新建与首次发送共用同一会话授权。 */
  const createRemoteSession = async () => {
    if (loadingSessionsRef.current || !useAppNavigation.getState().buttons.has('app:ai:session:create')) return ''
    setLoadingSessions(true)
    try {
      const response = await defAiSessionService.CreateAiSession({
        title: t('system.ai.new_session'),
        terminal: AI_TERMINAL,
        plugins: [],
      })
      if (!response.session) return ''
      const session = normalizeSession(response.session)
      upsertSession(session)
      return session.id
    } catch (error) {
      showError(error, t('system.ai.create_session_failed'))
      return ''
    } finally {
      setLoadingSessions(false)
    }
  }

  const ensureActiveSession = async () => {
    if (activeSessionIDRef.current) return activeSessionIDRef.current
    if (sessionsRef.current.length > 0) {
      const sessionID = sessionsRef.current[0].id
      setActiveSessionID(sessionID)
      if (!messagesRef.current[sessionID]?.length) {
        await loadMessages(sessionID)
      }
      return sessionID
    }
    const sessionID = await createRemoteSession()
    if (sessionID) {
      setActiveSessionID(sessionID)
      updateSessionMessages(sessionID, [])
    }
    return sessionID
  }

  /** 刷新后只补读已有执行，切换会话或卸载时丢弃晚到结果。 */
  const recoverSessionEvents = async (sessionID: string, messageID: string) => {
    if (runningStreamTaskMap.current.has(sessionID)) return
    const task: StreamTask = { aborted: false, finished: false, messageID, abort() { task.aborted = true } }
    runningStreamTaskMap.current.set(sessionID, task)
    setSessionSending(sessionID, true)
    try {
      await readAiMessageEvents(
        (cursor) => defAiMessageService.ListAiMessageEvent({ session_id: sessionID, message_id: messageID, after_id: cursor }),
        (event) => handleAiStreamEvent(event, task),
        () => task.aborted || !pageVisibleRef.current || activeSessionIDRef.current !== sessionID || runningStreamTaskMap.current.get(sessionID) !== task,
      )
    } catch (error) {
      if (!task.aborted) showError(error, t('system.ai.load_messages_failed'))
    } finally {
      if (runningStreamTaskMap.current.get(sessionID) === task) {
        runningStreamTaskMap.current.delete(sessionID)
        setSessionSending(sessionID, false)
      }
    }
  }

  const loadMessages = async (sessionID: string) => {
    if (!sessionID || pendingActionsRef.current.has(sessionID)) return
    setLoadingSessionID(sessionID)
    try {
      const response = await defAiSessionService.ListAiMessage({ session_id: sessionID })
      if (loadingSessionIDRef.current !== sessionID) return
      const loaded = normalizeMessageList(response.messages)
      const active = response.messages.find((message) => message.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING)
      if (active) void recoverSessionEvents(sessionID, active.id)
      updateSessionMessages(sessionID, (current) => mergeWithLocalOnlyStreaming(current, loaded))
      if (activeSessionIDRef.current === sessionID) scrollChatToBottom()
    } catch (error) {
      if (loadingSessionIDRef.current === sessionID) {
        updateSessionMessages(sessionID, (current) => mergeWithLocalOnlyStreaming(current, []))
      }
      showError(error, t('system.ai.load_messages_failed'))
    } finally {
      if (loadingSessionIDRef.current === sessionID) setLoadingSessionID('')
    }
  }

  /** 首次加载只读取已有会话，空列表等用户发送或主动新建。 */
  const ensureSessionsLoaded = async () => {
    if (loadingSessionsRef.current || sessionsRef.current.length > 0) return
    setLoadingSessions(true)
    try {
      const response = await defAiSessionService.ListAiSession({})
      setSessions(normalizeSessionList(response.sessions))
      if (sessionsRef.current.length) await ensureActiveSession()
    } catch (error) {
      showError(error, t('system.ai.load_sessions_failed'))
    } finally {
      setLoadingSessions(false)
    }
  }

  const loadAiShortcuts = async () => {
    if (loadingShortcutsRef.current) return
    setLoadingShortcuts(true)
    setShowShortcuts(false)
    setStarterShortcuts([])
    setStarterPromptGroupIndex(0)
    try {
      const [shortcutResult, providerResult, knowledgeResult] = await Promise.allSettled([
        defAiToolService.ListAiShortcut({ terminal: AI_TERMINAL }),
        defAiModelService.ListAiProviderModelOptions({}),
        defAiKnowledgeService.ListAiKnowledgeOptions({}),
      ])
      if (shortcutResult.status === 'fulfilled') {
        setStarterShortcuts(
          (shortcutResult.value.shortcuts ?? []).filter(
            (item) => item.key && item.title && item.prompt && !item.action,
          ),
        )
      } else {
        showError(shortcutResult.reason, t('system.ai.load_shortcuts_failed'))
      }
      if (providerResult.status === 'rejected') throw providerResult.reason
      if (knowledgeResult.status === 'rejected' && isAuthExpiredError(knowledgeResult.reason)) {
        throw knowledgeResult.reason
      }
      const providerResponse = providerResult.value
      const providers = providerResponse.providers ?? []
      setModelProviders(providers)
      const options =
        knowledgeResult.status === 'fulfilled' ? (knowledgeResult.value.options ?? []) : []
      setKnowledgeOptions(options)
      setSelectedKnowledgeIds((ids) =>
        ids.filter((id) => options.some((option) => option.id === id)),
      )
      applyModelSelection(providers)
    } catch (error) {
      setModelProviders([])
      setSelectedProviderId(0)
      setSelectedModelName('')
      setKnowledgeOptions([])
      setSelectedKnowledgeIds([])
      showError(error, t('system.ai.load_shortcuts_failed'))
    } finally {
      setLoadingShortcuts(false)
    }
  }

  const handleModelChange = (providerId: number, modelName: string) => {
    setSelectedProviderId(providerId)
    setSelectedModelName(modelName)
    saveModelSelection({ provider_id: providerId, model_name: modelName })
  }

  /** 更新当前聊天检索注入的知识库选择。 */
  const handleKnowledgeChange = (knowledgeIds: number[]) => {
    setSelectedKnowledgeIds(knowledgeIds)
  }

  /** 优先恢复本地缓存的模型选择，缓存失效时回退到首个可用模型。 */
  const applyModelSelection = (providers: AiProviderModelOption[]) => {
    const stored = loadStoredModelSelection()
    const provider = stored
      ? providers.find(
          (item) =>
            item.provider_id === stored.provider_id &&
            item.models.some((model) => model.model_name === stored.model_name),
        )
      : undefined
    if (provider && stored) {
      setSelectedProviderId(provider.provider_id)
      setSelectedModelName(stored.model_name)
      return
    }
    const firstProvider = providers[0]
    setSelectedProviderId(firstProvider?.provider_id ?? 0)
    setSelectedModelName(firstProvider?.models[0]?.model_name ?? '')
  }

  const runAiTask = async (sessionID: string, payload: ChatDraft) => {
    let task: StreamTask | undefined
    const request = {
      session_id: sessionID,
      content: payload.text,
      shortcut_key: payload.shortcut?.key,
      provider_id: selectedProviderId,
      model_name: selectedModelName,
      knowledge_base_ids: selectedKnowledgeIds,
      attachments: payload.attachments,
      action: undefined,
    }
    try {
      let handledByStream = false
      if (process.env.TARO_ENV === 'weapp') {
        const parser = createAiEventStreamTextParser((event) => handleAiStreamEvent(event, task))
        const chunkedTask = StreamAiMessageByChunkedRequest(request, {
          onChunk: (text) => parser.push(text),
        })
        task = {
          aborted: false,
          finished: false,
          abort() {
            if (task) task.aborted = true
            chunkedTask.abort()
          },
        }
        runningStreamTaskMap.current.set(sessionID, task)
        handledByStream = true
        await chunkedTask.promise
        parser.flush()
        if (!task.finished && !task.aborted) throw new Error(t('system.ai.response_incomplete'))
      }
      if (
        process.env.TARO_ENV === 'h5' &&
        !handledByStream &&
        typeof fetch === 'function' &&
        typeof ReadableStream !== 'undefined' &&
        typeof AbortController !== 'undefined'
      ) {
        const controller = new AbortController()
        task = {
          aborted: false,
          finished: false,
          abort() {
            if (task) task.aborted = true
            controller.abort()
          },
        }
        runningStreamTaskMap.current.set(sessionID, task)
        const response = await defAiMessageService.StreamAiMessage(request, {
          signal: controller.signal,
        })
        if (!response.body) throw new Error(t('system.ai.stream_empty'))
        await readAiEventStream(
          response.body,
          (event) => handleAiStreamEvent(event, task),
          controller.signal,
        )
        if (!task.finished && !task.aborted) throw new Error(t('system.ai.response_incomplete'))
        handledByStream = true
      }
      if (!handledByStream) {
        const response = await defAiMessageService.SendAiMessage(request)
        const nextMessages = normalizeNonStreamMessages(response)
        if (!nextMessages.length) throw new Error(t('system.ai.response_empty'))
        updateSessionMessages(sessionID, (current) => replacePendingMessages(current, nextMessages))
        scrollChatToBottom()
        if (response.session) upsertSession(normalizeSession(response.session))
        return hasSuccessfulAiMessages(nextMessages)
      }
      return Boolean(task?.success)
    } catch (error) {
      if (task?.aborted) return false
      if (task?.messageID) {
        try {
          const recovering = task
          await readAiMessageEvents(
            (cursor) => defAiMessageService.ListAiMessageEvent({ session_id: sessionID, message_id: recovering.messageID!, after_id: cursor }),
            (event) => handleAiStreamEvent(event, recovering),
            () => recovering.aborted || runningStreamTaskMap.current.get(sessionID) !== recovering,
          )
          return Boolean(recovering.success)
        } catch (recoveryError) {
          if (task.aborted) return false
          error = recoveryError
        }
      }
      updateSessionMessages(sessionID, markThinkingMessageFailed)
      scrollChatToBottom()
      showError(error, t('system.ai.request_failed'))
      return false
    } finally {
      if (task && runningStreamTaskMap.current.get(sessionID) === task) {
        runningStreamTaskMap.current.delete(sessionID)
      }
      setSessionSending(sessionID, false)
    }
  }

  /** 仅确认发送时拼接标题和补充文本，提示词由服务端按快捷键解析。 */
  const handleSend = async () => {
    if (isSubmitDisabled) return
    const sessionID = await ensureActiveSession()
    if (!sessionID || isSessionReadOnly(sessionID) || isSessionSending(sessionID)) return
    await waitForMessagesLoaded(sessionID)
    if (!useAppNavigation.getState().buttons.has('app:ai:message:send')) return
    if (sessionID !== activeSessionIDRef.current || isSessionSending(sessionID) || pendingActionsRef.current.has(sessionID)) return
    const supplement = draft.text.trim()
    const text = draft.shortcut
      ? draft.shortcut.title + (supplement ? `\n${supplement}` : '')
      : supplement || t('system.ai.attachment_answer')
    const payload = { ...draft, text }
    updateDraft(() => ({ text: '', attachments: [] }))
    // 本地提问与回复共享轮次标识，即使未收到服务端 ID 也可成对删除。
    const user = createLocalUserMessage(payload)
    const thinking = createThinkingMessage({ sessionID })
    updateSessionMessages(sessionID, (current) =>
      sortMessages([
        ...current,
        { ...user, streamKey: thinking.streamKey },
        { ...thinking, id: user.id, messageID: user.messageID, key: `${user.id}:ai` },
      ]),
    )
    scrollChatToBottom()
    setSessionSending(sessionID, true)
    return runAiTask(sessionID, payload)
  }

  useLoad((options) => {
    void loadAiShortcuts()
    void loadInitialTarget(options)
  })

  /** 通过本人查询接口解析站内提醒，链接不能提供会话归属或只读元数据。 */
  async function loadInitialTarget(options: unknown) {
    await ensureSessionsLoaded()
    const params = parseAiResultParams(options)
    if (!params) return
    try {
      if (params.run_id) {
        await openAutomationResult(params.run_id)
        return
      }
      const session = sessionsRef.current.find((item) => item.id === params.session_id)
      if (!session) throw new Error(t('system.ai.load_messages_failed'))
      setActiveSessionID(session.id)
      await loadMessages(session.id)
    } catch (error) {
      showError(error, t('system.ai.load_messages_failed'))
    }
  }

  useDidShow(() => {
    pageVisibleRef.current = true
    const id = activeSessionIDRef.current
    if (id && !runningStreamTaskMap.current.has(id)) void loadMessages(id)
  })
  useDidHide(() => {
    pageVisibleRef.current = false
    chatRevision.current++
    speech.stop()
  })

  useEffect(() => {
    const tasks = runningStreamTaskMap.current
    const deltaMap = pendingDeltaMap.current
    return () => {
      speech.stop()
      tasks.forEach((task) => {
        task.finished = true
        task.abort()
      })
      tasks.clear()
      deltaMap.clear()
      if (pendingDeltaTimer.current) clearTimeout(pendingDeltaTimer.current)
      if (scrollTimer.current) clearTimeout(scrollTimer.current)
      activeSessionIDRef.current = ''
      loadingSessionIDRef.current = ''
    }
  }, [speech])

  const selectSession = (sessionID: string) => {
    setActiveView('chat')
    setActiveSessionID(sessionID)
    setShowSessionDrawer(false)
    if (!messagesRef.current[sessionID]?.length || !isSessionSending(sessionID)) {
      void loadMessages(sessionID)
      return
    }
    scrollChatToBottom()
  }

  /** 确认后删除可写会话，只清理该会话的本地内容和草稿。 */
  const deleteSession = async (session: AiSession) => {
    const { id, title } = session
    if (session.read_only || !buttons.has('app:ai:session:delete')) return
    if (isSessionSending(id) || pendingActionsRef.current.has(id) || loadingSessionIDRef.current === id) return
    pendingActionsRef.current.set(id, '')
    setPendingActions(new Map(pendingActionsRef.current))
    try {
      const result = await Taro.showModal({
        title: t('system.ai.delete_session'),
        content: t('system.ai.delete_session_confirm', { title }),
        confirmText: t('common.action.delete'),
        cancelText: t('common.action.cancel'),
        confirmColor: themeStore.colors.danger,
      })
      if (!result.confirm || !useAppNavigation.getState().buttons.has('app:ai:session:delete')) return
      await defAiSessionService.DeleteAiSession({ id })
      setSessions(sessionsRef.current.filter((item) => item.id !== id))
      const nextMessages = { ...messagesRef.current }
      delete nextMessages[id]
      setMessages(nextMessages)
      setDrafts((current) => {
        const next = { ...current }
        delete next[id]
        return next
      })
      if (activeSessionIDRef.current === id) {
        setActiveSessionID('')
        if (sessionsRef.current.length) await ensureActiveSession()
      }
    } catch (error) {
      showError(error, t('system.ai.delete_session_failed'))
    } finally {
      pendingActionsRef.current.delete(id)
      setPendingActions(new Map(pendingActionsRef.current))
    }
  }

  /** 新建普通对话并关闭历史抽屉。 */
  const createSession = async () => {
    const sessionID = await createRemoteSession()
    if (!sessionID) return
    setActiveView('chat')
    setActiveSessionID(sessionID)
    updateSessionMessages(sessionID, [])
    setSessionKeyword('')
    setShowSessionDrawer(false)
  }

  /** 长按菜单不缓存动作列表，生成和只读状态变化时与气泡同步。 */
  const openMessageMenu = (item: ChatMessageItem) => {
    if (!actionsFor(item).some((action) => !actionDisabled(action, item))) return
    setReplyMenuKey(item.key)
    setReplyDetails(false)
  }

  /** 共享图标与长按入口，编辑内容独立于发送区的快捷提问和附件。 */
  const handleMessageAction = async (action: MessageAction, item: ChatMessageItem, editedContent?: string) => {
    const session = sessionsRef.current.find((entry) => entry.id === activeSessionID)
    const revision = chatRevision.current
    const isCurrent = () =>
      pageVisibleRef.current && activeSessionIDRef.current === activeSessionID && chatRevision.current === revision
    const locked = actionsDisabled || isSessionSending(activeSessionID) || pendingActionsRef.current.has(activeSessionID)
    if (!session || !isCurrent() || actionDisabled(action, item, locked)) return
    if (!messagesRef.current[activeSessionID]?.includes(item) || !actionsFor(item).includes(action)) return
    setReplyMenuKey('')
    if (action === 'info') {
      setReplyMenuKey(item.key)
      setReplyDetails(true)
      return
    }
    if (action === 'edit' && editedContent === undefined) {
      setEditor({ key: item.key, content: item.content })
      return
    }
    if (action === 'edit' && !editedContent?.trim()) {
      void Taro.showToast({ icon: 'none', title: t('system.ai.action.empty') })
      return
    }
    try {
      if (action === 'copy') {
        await Taro.setClipboardData({ data: item.content })
        if (isCurrent()) void Taro.showToast({ icon: 'none', title: t('system.ai.copy_success') })
        return
      }
      if (action === 'speak') {
        speech.toggle(item.key, item.content, setSpeakingKey)
        return
      }
      pendingActionsRef.current.set(session.id, '')
      setPendingActions(new Map(pendingActionsRef.current))
      if (action === 'delete' || action === 'remember' || action === 'retry' || action === 'regenerate') {
        const { confirm } = await Taro.showModal({
          title: t(`system.ai.action.${action}`),
          content: t(`system.ai.action.confirm_${action}`),
          confirmText: t('common.action.confirm'),
          cancelText: t('common.action.cancel'),
        })
        if (!confirm || !isCurrent() || !actionsFor(item, useAppNavigation.getState().buttons).includes(action)) return
      }
      if (action === 'edit' || action === 'retry' || action === 'regenerate') {
        pendingActionsRef.current.set(session.id, item.messageID)
        setPendingActions(new Map(pendingActionsRef.current))
      }
      if (action !== 'remember') speech.stop()
      if (action === 'edit') setEditor(undefined)
      if (action === 'delete') {
        if (!item.localOnly) await requestMessageAction(action, session, item)
        updateSessionMessages(session.id, (items) => items.filter((entry) => entry.messageID !== item.messageID))
        if (isCurrent()) void Taro.showToast({ icon: 'none', title: t('system.ai.action.deleted') })
        return
      }
      const result = await requestMessageAction(action, session, item, editedContent)
      if (action === 'branch') {
        if (!result.session?.id || !result.messages) throw new Error(t('system.ai.action.failed'))
        const branch = normalizeSession(result.session)
        upsertSession(branch)
        updateSessionMessages(branch.id, normalizeMessageList(result.messages))
        if (!isCurrent()) return
        setActiveSessionID(branch.id)
        setShowSessionDrawer(false)
        scrollChatToBottom()
        void Taro.showToast({ icon: 'none', title: t('system.ai.action.branched') })
      } else if (action === 'remember') {
        if (isCurrent()) void Taro.showToast({ icon: 'none', title: t('system.ai.action.remembered') })
      } else {
        const updated = normalizeMessageList(result.messages)
        if (!updated.length) throw new Error(t('system.ai.response_empty'))
        updateSessionMessages(session.id, (items) => items.flatMap((entry) => {
          if (entry.messageID !== item.messageID) return [entry]
          return entry.role === 'user' ? updated : []
        }))
        if (result.session) upsertSession(normalizeSession(result.session))
      }
    } catch (error) {
      if (!isCurrent()) return
      if (action === 'edit' && editedContent !== undefined) setEditor({ key: item.key, content: editedContent })
      showError(error, t('system.ai.action.failed'))
    } finally {
      if (action !== 'copy' && action !== 'speak') {
        pendingActionsRef.current.delete(session.id)
        setPendingActions(new Map(pendingActionsRef.current))
      }
    }
  }

  /** 欢迎区与菜单仅替换快捷方式，保留补充文本和附件。 */
  const handleStarterPrompt = (shortcut: AiShortcut) => {
    if (shortcutsDisabled) return
    setShowShortcuts(false)
    updateDraft((current) => ({ ...current, shortcut }))
  }

  /** 选择并上传当前会话可用的图片附件。 */
  const handleAttachment = async () => {
    if (!canUpload || uploadingAttachment || currentSessionSending) return
    if (draft.attachments.length >= MAX_ATTACHMENT_COUNT) {
      await Taro.showToast({
        icon: 'none',
        title: t('system.ai.attachment_limit', { count: MAX_ATTACHMENT_COUNT }),
      })
      return
    }
    try {
      const result = await Taro.chooseImage({
        count: MAX_ATTACHMENT_COUNT - draft.attachments.length,
        sourceType: ['album', 'camera'],
      })
      const files: AttachmentUpload[] = result.tempFilePaths.map((path, index) => ({
        path,
        name:
          result.tempFiles[index]?.originalFileObj?.name ||
          t('system.ai.image_name', { index: index + 1 }),
        size: Number(result.tempFiles[index]?.size || 0),
      }))
      setUploadingAttachment(true)
      if (!useAppNavigation.getState().buttons.has('app:ai:message:upload')) return
      const uploaded = await Promise.all(files.map((file) => uploadFile('ai', file.path)))
      const attachments = uploaded.map<AiAttachment>((file, index) => ({
        id: file.url || `${file.name}-${index}`,
        name: files[index]?.name || file.name,
        size: files[index]?.size || 0,
        url: file.url,
        mime_type: 'image/*',
      }))
      updateDraft((current) => ({
        ...current,
        attachments: [...current.attachments, ...attachments].slice(0, MAX_ATTACHMENT_COUNT),
      }))
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error)
      if (!/cancel/i.test(message)) showError(error, t('system.ai.upload_failed'))
    } finally {
      setUploadingAttachment(false)
    }
  }

  /** 附件经鉴权服务读取，文本使用只读弹层展示。 */
  const previewAttachment = async (attachment: AiAttachment) => {
    try {
      const content = await openAiWorkspaceFile(
        {
          file_name: attachment.name,
          link_url: attachment.url,
          mime_type: attachment.mime_type,
          extension: attachment.name.split('.').pop() || '',
        },
        true,
      )
      if (content) setAttachmentText({ name: attachment.name, content })
    } catch (error) {
      showError(error, t('system.ai.workspace.file_unavailable'))
    }
  }

  /** 从本人执行查询重新校验结果元数据，再打开冻结会话。 */
  async function openAutomationResult(id: string) {
    try {
      const run = await getAiAutomationRun({ id })
      if (!run.session_id || run.session_deleted)
        throw new Error(t('system.ai.workspace.result_deleted'))
      upsertSession(
        normalizeSession({
          id: run.session_id,
          title: run.configuration?.name,
          plugins: run.configuration?.plugins || [],
          automation_id: run.automation_id,
          automation_run_id: run.id,
          read_only: true,
        }),
      )
      setActiveView('chat')
      setCurrentRun(run)
      setShowSessionDrawer(false)
      setActiveSessionID(run.session_id)
      await loadMessages(run.session_id)
    } catch (error) {
      showError(error, t('system.ai.load_messages_failed'))
    }
  }

  /** 只切换助手内部视图，不销毁当前对话草稿。 */
  const changeWorkspace = (view: AiWorkspaceView) => {
    leaveChat()
    setActiveView(view)
    setWorkspaceTitle(`system.ai.workspace.${view}`)
    setShowSessionDrawer(false)
  }

  /** 停止本轮流式生成，其他会话继续运行。 */
  const stopGeneration = async () => {
    const id = activeSessionIDRef.current
    const task = runningStreamTaskMap.current.get(id)
    if (!task || task.finished) return
    if (task.messageID) {
      try {
        await defAiMessageService.StopAiMessage({ session_id: id, message_id: task.messageID })
      } catch (error) {
        showError(error, t('system.ai.request_failed'))
      }
      if (task.finished) return
    }
    flushAiDelta()
    task.abort()
    updateSessionMessages(id, (items) =>
      items.map((item) =>
        item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING
          ? {
              ...item,
              streamKey: undefined,
              status: AiMessageStatus.AI_MESSAGE_STATUS_FAILED,
              content:
                item.role === 'user' || (item.content && item.content !== t('system.ai.thinking'))
                  ? item.content
                  : t('system.ai.workspace.generation_stopped'),
            }
          : item,
      ),
    )
  }

  useEffect(() => {
    void defAiAutomationService
      .ListAiAutomation({ status: '', keyword: '' })
      .then((value) => setPendingCount(value.pending_count || 0))
      .catch((error) => showError(error, t('system.ai.workspace.load_failed')))
  }, [])

  return (
    <View
      className={`ai-page ${themeStore.theme === 'light' ? 'theme-light' : 'theme-dark'}${
        hasTabBar ? '' : ' has-no-tab-bar'
      }`}
    >
      <View className='ai-navbar'>
        <KratosNavBar
          title={t(activeView === 'chat' ? 'system.ai.chat_title' : workspaceTitle)}
          onBack={
            activeView === 'chat'
              ? undefined
              : () => {
                  if (!workspacePanel.current?.goBack()) setActiveView('chat')
                }
          }
          action={{
            icon: 'history',
            label: t('system.ai.history'),
            onClick: () => setShowSessionDrawer((open) => !open),
          }}
        />
      </View>
      {activeView !== 'chat' ? (
        <WorkspacePanel
          key={activeView}
          ref={workspacePanel}
          view={activeView}
          modelProviders={modelProviders}
          knowledgeOptions={knowledgeOptions}
          onTitle={setWorkspaceTitle}
          onPending={setPendingCount}
          onResult={(run) => void openAutomationResult(run.id)}
        />
      ) : null}
      {activeView === 'chat' && currentSessionReadOnly ? (
        <View className='loading-session'>
          {t('system.ai.workspace.frozen_result')}
          {currentRun ? ` · ${t(`system.ai.workspace.${currentRun.status}`)}` : ''}
        </View>
      ) : null}
      {activeView === 'chat' && ready && hasMessages && !currentSessionReadOnly && !canSend && (
        <View className='loading-session'>{t('system.ai.send_denied')}</View>
      )}
      <ScrollView
        className={canSend ? 'ai-body' : 'ai-body ai-body--no-composer'}
        style={{ display: activeView === 'chat' ? 'block' : 'none' }}
        scrollY
        scrollWithAnimation
        scrollIntoView={chatBottomAnchor}
        showScrollbar={false}
      >
        {!hasMessages && !canSend && ready && !loadingSessionID && !loadingSessions && (
          <KratosEmpty
            icon={<UniIcon type='chatboxes-filled' size={26} color='var(--kratos-color-primary)' />}
            title={t('system.ai.empty_chat')}
            description={currentSessionReadOnly ? '' : t(buttons.has('app:ai:message:send') ? 'system.ai.create_denied' : 'system.ai.send_denied')}
          >
            <Button className='k-empty__act' hoverClass='none' onClick={() => setShowSessionDrawer(true)}>
              {t('system.ai.history')}
            </Button>
          </KratosEmpty>
        )}
        {!hasMessages && canSend && (
          <WelcomePanel
            greetingMessage={aiGreetingMessage}
            loading={loadingSessions || loadingShortcuts}
            shortcuts={starterPrompts}
            canRefresh={canRefreshStarterPrompts}
            onRefresh={() =>
              setStarterPromptGroupIndex((index) => (index + 1) % starterPromptPageCount)
            }
            onShortcutTap={handleStarterPrompt}
          />
        )}
        {hasMessages && (
          <View key={activeSessionID} className='chat-list'>
            {currentMessages.map((item) => (
              <View
                id={item.key}
                key={item.key}
                className={`message-row ${item.role === 'user' ? 'is-user' : 'is-ai'}`}
              >
                <View
                  className={`bubble ${item.role === 'ai' ? 'ai-bubble' : 'user-bubble'}${item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING ? ' is-streaming' : ''}`}
                  onLongPress={() => openMessageMenu(item)}
                >
                  {item.role === 'ai' && item.model ? (
                    <View className='reply-meta'>
                      <Text className='reply-tag'>{t('system.ai.model_reply')}</Text>
                      <Text className='reply-model'>
                        {resolveModelDisplayName(modelProviders, item.model)}
                      </Text>
                    </View>
                  ) : null}
                  {item.tools.length ? (
                    <View
                      className='ai-message-activity'
                      onClick={() => setExpandedTools(expandedTools === item.key ? '' : item.key)}
                    >
                      {t('system.ai.workspace.called_tools', { count: item.tools.length })}
                      {expandedTools === item.key ? (
                        <View className='ai-workspace-meta'>{formatTools(item.tools)}</View>
                      ) : null}
                    </View>
                  ) : null}
                  {item.role === 'user' && item.input_content?.shortcut_prompt ? (
                    <ShortcutPrompt prompt={item.input_content.shortcut_prompt}>
                      <View className='bubble-content'>{item.content}</View>
                    </ShortcutPrompt>
                  ) : (
                    <View className='bubble-content'>
                      {item.role === 'ai' && regeneratingID === item.messageID
                        ? t('system.ai.thinking')
                        : item.content}
                    </View>
                  )}
                  {item.role === 'ai' && item.output_content?.approval ? (
                    <ApprovalCard approval={item.output_content.approval} status={item.status} />
                  ) : null}
                  {item.attachments.length ? (
                    <View className='attachment-list'>
                      {item.attachments.map((attachment) => (
                        <View
                          key={attachment.id || attachment.url || attachment.name}
                          className='attachment-card'
                          onClick={() => void previewAttachment(attachment)}
                        >
                          <View className='attachment-icon'>
                            {isImageAttachment(attachment)
                              ? t('system.ai.image_attachment')
                              : t('system.ai.attachment')}
                          </View>
                          <View className='attachment-info'>
                            <View className='attachment-name'>{attachment.name}</View>
                            <View className='attachment-meta'>
                              {formatAttachmentMeta(attachment)}
                            </View>
                          </View>
                        </View>
                      ))}
                    </View>
                  ) : null}
                  <MessageActions
                    actions={actionsFor(item)}
                    disabled={actionsDisabled}
                    speaking={speakingKey === item.key}
                    user={item.role === 'user'}
                    onAction={(action) => void handleMessageAction(action, item)}
                  />
                </View>
              </View>
            ))}
            <View id='chat-bottom' className='chat-bottom' />
          </View>
        )}
        {loadingSessionID ? (
          <View className='loading-session'>{t('system.ai.load_messages')}</View>
        ) : null}
      </ScrollView>
      {activeView === 'chat' && canSend ? (
        <Composer
          key={activeSessionID}
          value={draft.text}
          attachments={draft.attachments}
          shortcut={draft.shortcut}
          onRemoveShortcut={() => updateDraft((current) => ({ ...current, shortcut: undefined }))}
          modelProviders={modelProviders}
          providerId={selectedProviderId}
          modelName={selectedModelName}
          knowledgeOptions={knowledgeOptions}
          knowledgeIds={selectedKnowledgeIds}
          hasShortcuts={starterShortcuts.length > 0}
          shortcutsDisabled={shortcutsDisabled}
          onOpenShortcuts={() => setShowShortcuts(true)}
          modelPlaceholder={t('system.ai.model.model_placeholder')}
          placeholder={composerPlaceholder}
          recording={isRecording}
          sending={currentSessionSending}
          disabled={isSubmitDisabled}
          onChange={(text) => updateDraft((current) => ({ ...current, text }))}
          canUpload={canUpload}
          onAttach={() => void handleAttachment()}
          onRecord={() => {
            setIsRecording((recording) => {
              void Taro.showToast({
                icon: 'none',
                title: !recording ? t('system.ai.recognizing') : t('system.ai.speech_stopped'),
              })
              return !recording
            })
          }}
          onSend={() => void handleSend()}
          onStop={stopGeneration}
          onModelChange={handleModelChange}
          onKnowledgeChange={handleKnowledgeChange}
          onRemoveAttachment={(attachment) =>
            updateDraft((current) => ({
              ...current,
              attachments: current.attachments.filter((item) => item !== attachment),
            }))
          }
        />
      ) : null}
      {canSend && showShortcuts && starterShortcuts.length ? (
        <DetailsSheet title={t('system.ai.shortcuts')} onClose={() => setShowShortcuts(false)}>
          {starterShortcuts.map((shortcut) => (
            <View
              key={shortcut.key}
              className='ai-workspace-card'
              onClick={() => handleStarterPrompt(shortcut)}
            >
              <View className='ai-workspace-head'>
                <Text className='ai-workspace-title'>{shortcut.title}</Text>
                <Text className='ai-workspace-tag'>{t('system.ai.shortcut.select')}</Text>
              </View>
            </View>
          ))}
        </DetailsSheet>
      ) : null}
      <SessionDrawer
        open={showSessionDrawer}
        topPadding={drawerTopPadding}
        keyword={sessionKeyword}
        loading={loadingSessions}
        sessions={filteredSessions}
        activeSessionId={activeSessionID}
        busyIds={busySessionIds}
        view={activeView}
        pending={pendingCount}
        onWorkspace={changeWorkspace}
        onClose={() => setShowSessionDrawer(false)}
        onCreate={() => void createSession()}
        onDelete={(session) => void deleteSession(session)}
        onSelect={selectSession}
        onKeywordChange={setSessionKeyword}
      />
      {editor && editingItem ? (
        <DetailsSheet
          title={t('system.ai.action.edit')}
          onClose={() => setEditor(undefined)}
          footer={
            <>
              <Button className='ai-workspace-button' onClick={() => setEditor(undefined)}>
                {t('common.action.cancel')}
              </Button>
              <Button
                className='ai-workspace-button is-primary'
                disabled={actionsDisabled || !actionsFor(editingItem).includes('edit')}
                onClick={() => void handleMessageAction('edit', editingItem, editor.content)}
              >
                {t('system.ai.action.save_edit')}
              </Button>
            </>
          }
        >
          <Textarea
            className='ai-message-editor'
            value={editor.content}
            maxlength={16000}
            cursorSpacing={100}
            onInput={(event) => setEditor({ key: editingItem.key, content: event.detail.value })}
          />
        </DetailsSheet>
      ) : null}
      {replyMenu && menuActions.length > 0 ? (
        <DetailsSheet
          title={t(
            replyDetails ? 'system.ai.workspace.reply_info' : 'system.ai.workspace.message_actions',
          )}
          onClose={() => setReplyMenuKey('')}
        >
          {replyDetails ? (
            <>
              <View className='ai-workspace-meta'>
                {t('system.ai.workspace.model')}：
                {resolveModelDisplayName(modelProviders, replyMenu.model)}
              </View>
              <View className='ai-workspace-meta'>
                {t('system.ai.workspace.token_total')}：{replyMenu.tokenTotal || '—'}
              </View>
              <View className='ai-workspace-meta'>
                {t('system.ai.workspace.first_token')}：
                {replyMenu.firstTokenMs ? `${replyMenu.firstTokenMs} ms` : '—'}
              </View>
              <View className='ai-workspace-meta'>
                {t('system.ai.workspace.duration')}：
                {replyMenu.durationMs ? `${replyMenu.durationMs} ms` : '—'}
              </View>
            </>
          ) : (
            <View className='ai-detail-menu'>
              {menuActions.map((action) => (
                <Button
                  key={action}
                  className='ai-workspace-button'
                  disabled={actionDisabled(action, replyMenu)}
                  onClick={() => void handleMessageAction(action, replyMenu)}
                >
                  {t(`system.ai.action.${action === 'speak' && speakingKey === replyMenu.key ? 'stop_speaking' : action}`)}
                </Button>
              ))}
            </View>
          )}
        </DetailsSheet>
      ) : null}
      {attachmentText ? (
        <DetailsSheet title={attachmentText.name} onClose={() => setAttachmentText(undefined)}>
          <Text className='ai-workspace-pre' selectable>
            {attachmentText.content}
          </Text>
        </DetailsSheet>
      ) : null}
    </View>
  )
}

function normalizeSession(session?: Partial<AiSession> | null): AiSession {
  return {
    id: String(session?.id ?? ''),
    tenant_id: Number(session?.tenant_id ?? 0),
    title: String(session?.title ?? t('system.ai.new_session')),
    summary: String(session?.summary ?? ''),
    plugins: session?.plugins || [],
    automation_id: session?.automation_id || '',
    automation_run_id: session?.automation_run_id || '',
    read_only: Boolean(session?.read_only),
    updated_at: session?.updated_at,
    terminal: Number(session?.terminal ?? AI_TERMINAL),
  }
}

function normalizeSessionList(list?: AiSession[] | null) {
  return Array.isArray(list) ? list.map(normalizeSession).filter((item) => item.id) : []
}

function normalizeMessageList(list?: AiMessage[] | null) {
  if (!Array.isArray(list)) return []
  return sortMessages(
    list
      .filter(Boolean)
      .flatMap((item) => [mapMessageItem(item, 'user'), mapMessageItem(item, 'ai')]),
  )
}

/** 合并历史加载结果与仍在流式中的本地消息，避免加载覆盖进行中的对话。 */
function mergeWithLocalOnlyStreaming(current: ChatMessageItem[], loaded: ChatMessageItem[]) {
  const localStreaming = current.filter(
    (item) => item.localOnly && item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING,
  )
  if (!localStreaming.length) return loaded
  const messageMap = new Map<string, ChatMessageItem>()
  for (const item of loaded) messageMap.set(item.key, item)
  for (const item of localStreaming) messageMap.set(item.key, item)
  return sortMessages(Array.from(messageMap.values()))
}

function hasSuccessfulAiMessages(list: ChatMessageItem[]) {
  return list.some((item) => item.status === AiMessageStatus.AI_MESSAGE_STATUS_SUCCESS)
}

function mapMessageItem(message: AiMessage, role: ChatRole): ChatMessageItem {
  const inputContent = {
    kind: message.input_content?.kind || 'text',
    content: message.input_content?.content ?? '',
    shortcut_prompt: message.input_content?.shortcut_prompt,
  }
  const outputContent = {
    kind: message.output_content?.kind || 'text',
    content: message.output_content?.content ?? '',
    reply_source: message.output_content?.reply_source ?? '',
    model: message.output_content?.model ?? '',
    fallback: Boolean(message.output_content?.fallback),
    fallback_reason: message.output_content?.fallback_reason ?? '',
    flow: message.output_content?.flow ?? '',
    step: message.output_content?.step ?? '',
    blocks_json: message.output_content?.blocks_json ?? '',
    approval: message.output_content?.approval,
  }
  const status = Number(message.status ?? AiMessageStatus.AI_MESSAGE_STATUS_SUCCESS)
  return {
    ...message,
    key: `${message.id}:${role}`,
    messageID: message.id,
    role,
    content: role === 'user' ? inputContent.content : outputContent.content,
    input_content: inputContent,
    output_content: outputContent,
    attachments: Array.isArray(message.attachments) ? message.attachments : [],
    status,
    token: {
      input: Number(message.token?.input ?? 0),
      output: Number(message.token?.output ?? 0),
      cache: Number(message.token?.cache ?? 0),
      total: Number(message.token?.total ?? 0),
    },
    tools: Array.isArray(message.tools) ? message.tools : [],
    model: role === 'ai' ? outputContent.model : '',
    replySource: role === 'ai' ? outputContent.reply_source : '',
    fallback: role === 'ai' && outputContent.fallback,
    fallbackReason: role === 'ai' ? outputContent.fallback_reason : '',
    tokenTotal: Number(message.token?.total ?? 0),
    firstTokenMs: Number(message.first_token_ms ?? 0),
    durationMs: Number(message.duration_ms ?? 0),
  }
}

function createLocalUserMessage(payload: ChatDraft) {
  const now = Date.now()
  const message = mapMessageItem(
    {
      id: `${LOCAL_USER_MESSAGE_PREFIX}-${now}`,
      tenant_id: 0,
      input_content: {
        kind: 'text',
        content: payload.text,
        shortcut_prompt: payload.shortcut?.prompt,
      },
      output_content: undefined,
      attachments: payload.attachments,
      created_at: { seconds: Math.floor(now / 1000), nanos: (now % 1000) * 1_000_000 },
      status: AiMessageStatus.AI_MESSAGE_STATUS_GENERATING,
      token: { input: 0, output: 0, cache: 0, total: 0 },
      tools: [],
      first_token_ms: 0,
      duration_ms: 0,
    },
    'user',
  )
  message.localOnly = true
  message.status = AiMessageStatus.AI_MESSAGE_STATUS_GENERATING
  return message
}

function createThinkingMessage(options?: { sessionID?: string; messageID?: string }) {
  const now = Date.now()
  const streamKey = options?.sessionID
    ? buildStreamMessageKey(options.sessionID, options.messageID || PENDING_MESSAGE_ID)
    : undefined
  const message = mapMessageItem(
    {
      id: streamKey || `ai-thinking-${now}`,
      tenant_id: 0,
      input_content: undefined,
      output_content: {
        kind: 'text',
        content: t('system.ai.thinking'),
        reply_source: '',
        model: '',
        fallback: false,
        fallback_reason: '',
        flow: '',
        step: '',
        blocks_json: '',
        approval: undefined,
      },
      attachments: [],
      created_at: { seconds: Math.floor(now / 1000), nanos: (now % 1000) * 1_000_000 },
      status: AiMessageStatus.AI_MESSAGE_STATUS_GENERATING,
      token: { input: 0, output: 0, cache: 0, total: 0 },
      tools: [],
      first_token_ms: 0,
      duration_ms: 0,
    },
    'ai',
  )
  message.localOnly = true
  message.streamKey = streamKey
  return message
}

function ensureStreamingMessage(current: ChatMessageItem[], payload: AiStreamPayload) {
  const sessionID = payload.session_id
  const messageID = payload.message_id
  if (!sessionID || !messageID) return current
  const streamKey = buildStreamMessageKey(sessionID, messageID)
  if (current.some((item) => item.streamKey === streamKey)) return current
  const pendingStreamKey = buildPendingStreamMessageKey(sessionID)
  const next = current.map((item) =>
    item.streamKey === pendingStreamKey || item.messageID === messageID
      ? { ...item, id: messageID, messageID, key: `${messageID}:${item.role}`, streamKey }
      : item,
  )
  return next.some((item) => item.streamKey === streamKey)
    ? next
    : sortMessages([...next, createThinkingMessage({ sessionID, messageID })])
}

function appendStreamingDelta(current: ChatMessageItem[], payload: AiStreamPayload) {
  if (!payload.delta) return current
  const streamKey = buildStreamMessageKey(payload.session_id, payload.message_id)
  return current.map((item) => {
    if (item.streamKey !== streamKey || item.role === 'user') return item
    const baseContent = item.content === t('system.ai.thinking') ? '' : item.content
    return {
      ...item,
      content: `${baseContent}${payload.delta}`,
      status: AiMessageStatus.AI_MESSAGE_STATUS_GENERATING,
    }
  })
}

/** 同步结束本轮两个气泡，保留提问及先前失败轮次的内容。 */
function markThinkingMessageFailed(current: ChatMessageItem[]) {
  return current.map((item) =>
    item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING
      ? {
          ...item,
          streamKey: undefined,
          status: AiMessageStatus.AI_MESSAGE_STATUS_FAILED,
          content: item.role === 'ai' ? t('system.ai.failed_response') : item.content,
        }
      : item,
  )
}

function replacePendingMessages(
  current: ChatMessageItem[],
  nextMessages: ChatMessageItem[],
  payload?: AiStreamPayload,
) {
  const sessionID = payload?.session_id ?? ''
  const streamKey = payload?.message_id ? buildStreamMessageKey(sessionID, payload.message_id) : ''
  const pendingStreamKey = sessionID ? buildPendingStreamMessageKey(sessionID) : ''
  const stableMessages = current.filter((item) => {
    if (!item.localOnly || item.status !== AiMessageStatus.AI_MESSAGE_STATUS_GENERATING) return true
    return streamKey ? item.streamKey !== streamKey && item.streamKey !== pendingStreamKey : false
  })
  const messageMap = new Map<string, ChatMessageItem>()
  for (const item of stableMessages) messageMap.set(item.key, item)
  for (const item of nextMessages) messageMap.set(item.key, item)
  return sortMessages(Array.from(messageMap.values()))
}

function normalizeNonStreamMessages(response: unknown) {
  const jsonResponse = response as { messages?: AiMessage[] }
  if (Array.isArray(jsonResponse?.messages)) return normalizeMessageList(jsonResponse.messages)
  const events = parseAiEventStreamText(response)
  const finishEvent = [...events].reverse().find((item) => item.event === 'finish')
  if (finishEvent) return normalizeMessageList(finishEvent.payload.messages)
  if ([...events].reverse().some((item) => item.event === 'error')) {
    throw new Error(t('system.ai.request_failed'))
  }
  return []
}

function sortMessages(list: ChatMessageItem[]) {
  return [...list].sort((left, right) => {
    const difference = resolveTimestamp(left.created_at) - resolveTimestamp(right.created_at)
    if (difference) return difference
    if (left.role !== right.role) return left.role === 'user' ? -1 : 1
    return left.messageID.localeCompare(right.messageID, getCurrentLocale(), { numeric: true })
  })
}

function buildStreamMessageKey(sessionID: string, messageID: string) {
  return `${sessionID}:${messageID}`
}

function buildPendingStreamMessageKey(sessionID: string) {
  return buildStreamMessageKey(sessionID, PENDING_MESSAGE_ID)
}

/** 兼容实际 JSON 的 RFC3339 时间及 protobuf 时间对象。 */
function resolveTimestamp(timestamp: AiMessage['created_at'] | AiSession['updated_at']) {
  return workspaceTimestamp(timestamp)
}

function isImageAttachment(attachment: AiAttachment) {
  return attachment.mime_type.startsWith('image/')
}

function formatAttachmentMeta(attachment: AiAttachment) {
  return attachment.size
    ? `${Math.max(1, Math.round(attachment.size / 1024))} KB`
    : t('system.ai.attachment')
}

function formatTools(tools: AiToolCall[]) {
  return tools
    .map((item) =>
      item.name === 'web_search' ? t('system.ai.web_search') : item.title || item.name,
    )
    .filter(Boolean)
    .join(' · ')
}

function showError(error: unknown, fallback: string) {
  // 登录态失效时请求层已弹窗引导重新登录，不再叠加失败提示。
  if (isAuthExpiredError(error)) return
  const message = error instanceof Error ? error.message : fallback
  void Taro.showToast({ icon: 'none', title: message || fallback })
}

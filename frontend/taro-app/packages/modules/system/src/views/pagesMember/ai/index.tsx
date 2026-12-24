import { Button, ScrollView, Text, View } from '@tarojs/components'
import Taro, { useLoad, useDidShow, useDidHide } from '@tarojs/taro'
import { useEffect, useMemo, useRef, useState } from 'react'
import {
  getCurrentLocale,
  KratosNavBar,
  t,
  uploadFile,
  useAppTabBarVisible,
  useI18n,
  useThemeStore,
} from '@liujitcn/kratos-taro-app-core'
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
import SessionDrawer from './components/SessionDrawer'
import WorkspacePanel from './components/WorkspacePanel'
import DetailsSheet from './components/DetailsSheet'
import { type AiWorkspaceHandle, type AiWorkspaceView, workspaceTimestamp } from './workspace'
import type { AiAutomationRun } from '../../../rpc/base/v1/ai_automation'
import { openAiWorkspaceFile } from '../../../api/base/v1/ai_file'
import WelcomePanel from './components/WelcomePanel'
import ApprovalCard from './components/ApprovalCard'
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
  const { locale } = useI18n()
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
  const [activeView, setActiveView] = useState<AiWorkspaceView>('chat')
  const [workspaceTitle, setWorkspaceTitle] = useState('system.ai.workspace.automations')
  const [pendingCount, setPendingCount] = useState(0)
  const [currentRun, setCurrentRun] = useState<AiAutomationRun>()
  const [replyMenu, setReplyMenu] = useState<ChatMessageItem>()
  const [replyDetails, setReplyDetails] = useState(false)
  const [attachmentText, setAttachmentText] = useState<{ name: string; content: string }>()
  const [expandedTools, setExpandedTools] = useState('')
  const workspacePanel = useRef<AiWorkspaceHandle>(null)
  const [activeSessionID, setActiveSessionIDState] = useState('')
  const [inputText, setInputText] = useState('')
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
  const [selectedAttachments, setSelectedAttachments] = useState<AiAttachment[]>([])
  const [modelProviders, setModelProviders] = useState<AiProviderModelOption[]>([])
  const [selectedProviderId, setSelectedProviderId] = useState(0)
  const [selectedModelName, setSelectedModelName] = useState('')
  const [knowledgeOptions, setKnowledgeOptions] = useState<AiKnowledgeOption[]>([])
  const [selectedKnowledgeIds, setSelectedKnowledgeIds] = useState<number[]>([])
  const [starterShortcuts, setStarterShortcuts] = useState<AiShortcut[]>(createDefaultShortcuts)

  const inputTextRef = useRef(inputText)
  const attachmentsRef = useRef(selectedAttachments)
  inputTextRef.current = inputText
  attachmentsRef.current = selectedAttachments
  const draftsRef = useRef<Record<string, { text: string; attachments: AiAttachment[] }>>({})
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
  const currentSessionReadOnly = Boolean(
    sessions.find((session) => session.id === activeSessionID)?.read_only,
  )
  const isSessionReadOnly = (id: string) =>
    Boolean(sessionsRef.current.find((session) => session.id === id)?.read_only)
  const currentMessages = messages[activeSessionID] ?? []
  const hasMessages = currentMessages.length > 0
  const currentSessionSending = Boolean(activeSessionID && sendingSessionMap[activeSessionID])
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
      : hasMessages
        ? t('system.ai.placeholder.continue')
        : t('system.ai.placeholder.default')
  const isSubmitDisabled =
    currentSessionReadOnly ||
    uploadingAttachment ||
    currentSessionSending ||
    currentMessages.some(
      (item) => item.status === AiMessageStatus.AI_MESSAGE_STATUS_WAITING_APPROVAL,
    ) ||
    isRecording ||
    (!inputText.trim() && selectedAttachments.length === 0)

  const setActiveSessionID = (sessionID: string) => {
    const previous = activeSessionIDRef.current
    if (previous !== sessionID) {
      if (previous)
        draftsRef.current[previous] = {
          text: inputTextRef.current,
          attachments: [...attachmentsRef.current],
        }
      const draft = draftsRef.current[sessionID]
      setInputText(draft?.text || '')
      setSelectedAttachments(draft?.attachments || [])
    }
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
        : markStreamingError(ensureStreamingMessage(current, payload), payload),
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

  const createRemoteSession = async () => {
    const response = await defAiSessionService.CreateAiSession({
      title: t('system.ai.new_session'),
      terminal: AI_TERMINAL,
      plugins: [],
    })
    const session = response.session ? normalizeSession(response.session) : undefined
    if (!session) return ''
    upsertSession(session)
    return session.id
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
    if (!sessionID) return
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

  const ensureSessionsLoaded = async () => {
    if (loadingSessionsRef.current || sessionsRef.current.length > 0) return
    setLoadingSessions(true)
    try {
      const response = await defAiSessionService.ListAiSession({})
      setSessions(normalizeSessionList(response.sessions))
      await ensureActiveSession()
    } catch (error) {
      showError(error, t('system.ai.load_sessions_failed'))
    } finally {
      setLoadingSessions(false)
    }
  }

  const loadAiShortcuts = async () => {
    if (loadingShortcutsRef.current) return
    setLoadingShortcuts(true)
    try {
      const [shortcutResult, providerResult, knowledgeResult] = await Promise.allSettled([
        defAiToolService.ListAiShortcut({ terminal: AI_TERMINAL }),
        defAiModelService.ListAiProviderModelOptions({}),
        defAiKnowledgeService.ListAiKnowledgeOptions({}),
      ])
      if (shortcutResult.status === 'rejected') throw shortcutResult.reason
      if (providerResult.status === 'rejected') throw providerResult.reason
      if (knowledgeResult.status === 'rejected' && isAuthExpiredError(knowledgeResult.reason)) {
        throw knowledgeResult.reason
      }
      const response = shortcutResult.value
      const providerResponse = providerResult.value
      const shortcuts = normalizeStarterShortcuts(response.shortcuts).filter((item) => !item.action)
      const providers = providerResponse.providers ?? []
      setModelProviders(providers)
      const options =
        knowledgeResult.status === 'fulfilled' ? (knowledgeResult.value.options ?? []) : []
      setKnowledgeOptions(options)
      setSelectedKnowledgeIds((ids) =>
        ids.filter((id) => options.some((option) => option.id === id)),
      )
      applyModelSelection(providers)
      if (shortcuts.length) {
        setStarterShortcuts(shortcuts)
        setStarterPromptGroupIndex(0)
      }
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

  const runAiTask = async (
    sessionID: string,
    payload: { text: string; attachments: AiAttachment[] },
  ) => {
    let task: StreamTask | undefined
    const request = {
      session_id: sessionID,
      content: payload.text,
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

  const sendAiPayload = async (payload: { text: string; attachments: AiAttachment[] }) => {
    const sessionID = await ensureActiveSession()
    if (!sessionID || isSessionReadOnly(sessionID) || isSessionSending(sessionID)) return false
    // 发送前等待进行中的历史加载结束，避免本地消息与历史加载竞态。
    await waitForMessagesLoaded(sessionID)
    updateSessionMessages(sessionID, (current) =>
      sortMessages([
        ...current,
        createLocalUserMessage(payload),
        createThinkingMessage({ sessionID }),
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
  useDidHide(() => { pageVisibleRef.current = false })

  useEffect(() => {
    setStarterShortcuts(createDefaultShortcuts())
    setStarterPromptGroupIndex(0)
  }, [locale])

  useEffect(() => {
    const tasks = runningStreamTaskMap.current
    const deltaMap = pendingDeltaMap.current
    return () => {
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
  }, [])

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

  const createSession = async () => {
    try {
      setActiveView('chat')
      const sessionID = await createRemoteSession()
      if (!sessionID) return
      setActiveSessionID(sessionID)
      updateSessionMessages(sessionID, [])
      setSessionKeyword('')
      setShowSessionDrawer(false)
    } catch (error) {
      showError(error, t('system.ai.create_session_failed'))
    }
  }

  const copyMessage = async (item: ChatMessageItem) => {
    await Taro.setClipboardData({ data: item.content })
    await Taro.showToast({ icon: 'none', title: t('system.ai.copy_success') })
  }

  /** 消息菜单只提供复制和信息查看，不修改历史消息。 */
  const handleMessageAction = (item: ChatMessageItem) => {
    setReplyMenu(item)
    setReplyDetails(false)
  }

  const handleSend = async () => {
    if (isSubmitDisabled) return
    const text = inputText.trim() || t('system.ai.attachment_answer')
    const attachments = [...selectedAttachments]
    setInputText('')
    setSelectedAttachments([])
    await sendAiPayload({ text, attachments })
  }

  const handleAttachment = async () => {
    if (currentSessionReadOnly || uploadingAttachment || currentSessionSending) return
    if (selectedAttachments.length >= MAX_ATTACHMENT_COUNT) {
      await Taro.showToast({
        icon: 'none',
        title: t('system.ai.attachment_limit', { count: MAX_ATTACHMENT_COUNT }),
      })
      return
    }
    try {
      const result = await Taro.chooseImage({
        count: MAX_ATTACHMENT_COUNT - selectedAttachments.length,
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
      const uploaded = await Promise.all(files.map((file) => uploadFile('ai', file.path)))
      const attachments = uploaded.map<AiAttachment>((file, index) => ({
        id: file.url || `${file.name}-${index}`,
        name: files[index]?.name || file.name,
        size: files[index]?.size || 0,
        url: file.url,
        mime_type: 'image/*',
      }))
      setSelectedAttachments((current) =>
        [...current, ...attachments].slice(0, MAX_ATTACHMENT_COUNT),
      )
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
        item.role === 'ai' && item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING
          ? {
              ...item,
              status: AiMessageStatus.AI_MESSAGE_STATUS_FAILED,
              content:
                item.content && item.content !== t('system.ai.thinking')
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
      <ScrollView
        className='ai-body'
        style={{ display: activeView === 'chat' ? 'block' : 'none' }}
        scrollY
        scrollWithAnimation
        scrollIntoView={chatBottomAnchor}
        showScrollbar={false}
      >
        {!hasMessages ? (
          <WelcomePanel
            greetingMessage={aiGreetingMessage}
            loading={loadingSessions || loadingShortcuts}
            shortcuts={starterPrompts}
            canRefresh={canRefreshStarterPrompts}
            onRefresh={() =>
              setStarterPromptGroupIndex((index) => (index + 1) % starterPromptPageCount)
            }
            onShortcutTap={(shortcut) => {
              if (!currentSessionSending && !loadingSessions) {
                void sendAiPayload({ text: shortcut.prompt || shortcut.title, attachments: [] })
              }
            }}
          />
        ) : (
          <View className='chat-list'>
            {currentMessages.map((item) => (
              <View
                id={item.key}
                key={item.key}
                className={`message-row ${item.role === 'user' ? 'is-user' : 'is-ai'}`}
              >
                <View
                  className={`bubble ${item.role === 'ai' ? 'ai-bubble' : 'user-bubble'}${item.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING ? ' is-streaming' : ''}`}
                  onLongPress={() => void handleMessageAction(item)}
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
                  <View className='bubble-content'>{item.content}</View>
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
                  <View className='ai-message-actions'>
                    <Button className='ai-message-action' onClick={() => void copyMessage(item)}>
                      {t('system.ai.action.copy')}
                    </Button>
                    <Button className='ai-message-action' onClick={() => handleMessageAction(item)}>
                      {t('system.ai.workspace.more')}
                    </Button>
                  </View>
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
      {activeView === 'chat' && !currentSessionReadOnly ? (
        <Composer
          value={inputText}
          attachments={selectedAttachments}
          modelProviders={modelProviders}
          providerId={selectedProviderId}
          modelName={selectedModelName}
          knowledgeOptions={knowledgeOptions}
          knowledgeIds={selectedKnowledgeIds}
          modelPlaceholder={t('system.ai.model.model_placeholder')}
          placeholder={composerPlaceholder}
          recording={isRecording}
          sending={currentSessionSending}
          disabled={isSubmitDisabled}
          onChange={setInputText}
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
            setSelectedAttachments((current) => current.filter((item) => item !== attachment))
          }
        />
      ) : null}
      <SessionDrawer
        open={showSessionDrawer}
        topPadding={drawerTopPadding}
        keyword={sessionKeyword}
        loading={loadingSessions}
        sessions={filteredSessions}
        activeSessionId={activeSessionID}
        view={activeView}
        pending={pendingCount}
        onWorkspace={changeWorkspace}
        onClose={() => setShowSessionDrawer(false)}
        onCreate={() => void createSession()}
        onSelect={selectSession}
        onKeywordChange={setSessionKeyword}
      />
      {replyMenu ? (
        <DetailsSheet
          title={t(
            replyDetails ? 'system.ai.workspace.reply_info' : 'system.ai.workspace.message_actions',
          )}
          onClose={() => setReplyMenu(undefined)}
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
              <Button
                className='ai-workspace-button'
                onClick={() => {
                  void copyMessage(replyMenu)
                  setReplyMenu(undefined)
                }}
              >
                {t('system.ai.action.copy')}
              </Button>
              {replyMenu.role === 'ai' ? (
                <Button className='ai-workspace-button' onClick={() => setReplyDetails(true)}>
                  {t('system.ai.workspace.reply_info')}
                </Button>
              ) : null}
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

function normalizeStarterShortcuts(list?: AiShortcut[] | null) {
  return [...(list || [])]
    .filter((item) => Boolean(item?.key && (item.title || item.prompt)))
    .map((item) => ({
      ...item,
      title: item.title || item.prompt,
      prompt: item.prompt || item.title,
      required_tools: Array.isArray(item.required_tools) ? item.required_tools : [],
      sort: Number(item.sort || 0),
    }))
    .sort((left, right) => left.sort - right.sort)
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

function createLocalUserMessage(payload: { text: string; attachments: AiAttachment[] }) {
  const now = Date.now()
  const message = mapMessageItem(
    {
      id: `${LOCAL_USER_MESSAGE_PREFIX}-${now}`,
      tenant_id: 0,
      input_content: { kind: 'text', content: payload.text },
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
    item.streamKey === pendingStreamKey
      ? { ...item, id: messageID, messageID, key: `${messageID}:ai`, streamKey }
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

function markThinkingMessageFailed(current: ChatMessageItem[]) {
  return current.map((item) =>
    item.localOnly
      ? {
          ...item,
          status: AiMessageStatus.AI_MESSAGE_STATUS_FAILED,
          content: item.role === 'ai' ? t('system.ai.failed_response') : item.content,
        }
      : item,
  )
}

function markStreamingError(current: ChatMessageItem[], payload: AiStreamPayload) {
  const streamKey = buildStreamMessageKey(payload.session_id, payload.message_id)
  return current.map((item) =>
    item.localOnly && item.streamKey === streamKey
      ? {
          ...item,
          status: AiMessageStatus.AI_MESSAGE_STATUS_FAILED,
          content: t('system.ai.failed_response'),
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
    if (!item.localOnly) return true
    if (payload?.message_id && item.role === 'user') {
      return !nextMessages.some(
        (message) => message.role === 'user' && message.messageID === payload.message_id,
      )
    }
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

function createDefaultShortcuts(): AiShortcut[] {
  return [
    {
      key: 'summarize',
      title: t('system.ai.prompt.summary'),
      prompt: t('system.ai.prompt.summary_content'),
      action: undefined,
      required_tools: [],
      sort: 1,
      group: t('system.ai.text_assistant'),
    },
    {
      key: 'rewrite',
      title: t('system.ai.prompt.optimize'),
      prompt: t('system.ai.prompt.optimize_content'),
      action: undefined,
      required_tools: [],
      sort: 2,
      group: t('system.ai.text_assistant'),
    },
    {
      key: 'plan',
      title: t('system.ai.prompt.plan'),
      prompt: t('system.ai.prompt.plan_content'),
      action: undefined,
      required_tools: [],
      sort: 3,
      group: t('system.ai.efficiency_assistant'),
    },
    {
      key: 'ideas',
      title: t('system.ai.prompt.idea'),
      prompt: t('system.ai.prompt.idea_content'),
      action: undefined,
      required_tools: [],
      sort: 4,
      group: t('system.ai.efficiency_assistant'),
    },
  ]
}

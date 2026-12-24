import {
  AuthPromptError,
  getRequestAccessToken,
  handleAuthExpired,
  http,
  refreshSessionToken,
  requestBaseURL,
  sourceClient,
} from '@liujitcn/kratos-uni-app-core/utils/http'
import type { ListAiMessageRequest, ListAiMessageResponse } from '../../../rpc/base/v1/ai_session'
import type {
  AiMessageService,
  ListAiMessageEventRequest,
  ListAiMessageEventResponse,
  DecideAiToolApprovalRequest,
  DeleteAiMessageRequest,
  DeleteAiMessageResponse,
  RegenerateAiMessageRequest,
  RetryAiUserMessageRequest,
  SendAiMessageRequest,
  SendAiMessageResponse,
  StopAiMessageRequest,
  UpdateAiMessageRequest,
} from '../../../rpc/base/v1/ai_message'
import { getLocaleRequestHeaders, t } from '@liujitcn/kratos-uni-app-core'

const AI_SESSION_URL = '/v1/base/ai/session'

/** 微信小程序 chunked stream 分片处理选项。 */
export type AiMessageChunkedStreamOptions = {
  onChunk: (chunkText: string) => void
}

/** 微信小程序 chunked stream 请求任务。 */
export type AiMessageChunkedStreamTask = {
  promise: Promise<void>
  abort: () => void
}

/** direct stream 请求控制选项。 */
export type AiMessageStreamOptions = {
  /** 外部取消信号，用于页面卸载或会话删除时终止流式请求。 */
  signal?: AbortSignal
}

type ChunkReceivedResult = {
  data?: ArrayBuffer
}

type ChunkedRequestTask = UniNamespace.RequestTask & {
  onChunkReceived?: (listener: (result: ChunkReceivedResult) => void) => number
}

/** 从 direct stream 错误响应中提取后端业务提示。 */
async function resolveStreamErrorMessage(response: Response): Promise<string> {
  const fallbackMessage = t('system.ai.request_failed_with_status', { status: response.status })
  const contentType = response.headers.get('Content-Type') ?? ''
  if (contentType.includes('application/json')) {
    try {
      const payload = await response.json()
      return String(payload?.message || payload?.error || fallbackMessage)
    } catch {
      return fallbackMessage
    }
  }

  try {
    const text = (await response.text()).trim()
    return text || fallbackMessage
  } catch {
    return fallbackMessage
  }
}

/** 使用 direct stream 发送 AI 助手消息，并返回原始 Fetch Response 供调用方消费。 */
export async function SendAiMessageStream(
  request: SendAiMessageRequest,
  options?: AiMessageStreamOptions,
  authRetried = false,
): Promise<Response> {
  const accessToken = await getRequestAccessToken()
  const headers: Record<string, string> = {
    Accept: 'text/event-stream',
    'Content-Type': 'application/json;charset=utf-8',
    'source-client': sourceClient,
    ...getLocaleRequestHeaders(),
  }
  if (accessToken) {
    headers.Authorization = accessToken
  }

  const response = await fetch(`${requestBaseURL}${AI_SESSION_URL}/${request.session_id}/message`, {
    method: 'POST',
    headers,
    body: JSON.stringify(request),
    signal: options?.signal,
  })

  // direct stream 不经过 uni.request 拦截器，需要在这里补齐登录失效处理：
  // 401 由网关在业务处理前拦截，先刷新令牌重放一次（流未消费，重放安全），仍失效才引导重登。
  if (response.status === 401) {
    if (!authRetried) {
      try {
        await refreshSessionToken()
      } catch {
        handleAuthExpired('required')
        throw new AuthPromptError()
      }
      return SendAiMessageStream(request, options, true)
    }
    handleAuthExpired('required')
    throw new AuthPromptError()
  }
  if (!response.ok) {
    throw new Error(await resolveStreamErrorMessage(response))
  }

  return response
}

/** 使用微信小程序 chunked request 发送 AI 助手消息并增量返回 SSE 文本。 */
export function StreamAiMessageByChunkedRequest(
  request: SendAiMessageRequest,
  options: AiMessageChunkedStreamOptions,
): AiMessageChunkedStreamTask {
  let requestTask: ChunkedRequestTask | undefined
  let aborted = false

  /** 发起一次 chunked 流式请求；401 时刷新令牌重放一次（401 由网关在业务处理前拦截，重放安全）。 */
  const sendChunkedRequest = async (authRetried: boolean) => {
    const accessToken = await getRequestAccessToken()
    if (aborted) {
      return
    }
    // 每次重放使用全新的解码器与分片状态，避免上一次 401 响应残留字节影响正文解码。
    const decoder = createChunkTextDecoder()
    let receivedChunk = false

    await new Promise<void>((resolve, reject) => {
      requestTask = uni.request({
        url: `${requestBaseURL}${AI_SESSION_URL}/${request.session_id}/message`,
        method: 'POST',
        data: request,
        dataType: 'text',
        responseType: 'arraybuffer',
        enableChunked: true,
        timeout: 120000,
        header: {
          Accept: 'text/event-stream',
          'Content-Type': 'application/json;charset=utf-8',
          'source-client': sourceClient,
          ...getLocaleRequestHeaders(),
          ...(accessToken ? { Authorization: accessToken } : {}),
        },
        success(res) {
          if (aborted) {
            resolve()
            return
          }
          if (res.statusCode === 401) {
            if (!authRetried) {
              refreshSessionToken()
                .then(() => sendChunkedRequest(true).then(resolve, reject))
                .catch(() => {
                  handleAuthExpired('required')
                  reject(new AuthPromptError())
                })
            } else {
              handleAuthExpired('required')
              reject(new AuthPromptError())
            }
            return
          }
          if (res.statusCode < 200 || res.statusCode >= 300) {
            reject(new Error(resolveChunkedStreamErrorMessage(res)))
            return
          }

          const tailText = decoder.flush()
          if (tailText) {
            options.onChunk(tailText)
          }
          if (!receivedChunk) {
            const fallbackText = decodeChunkedResponseData(res.data)
            if (fallbackText) {
              options.onChunk(fallbackText)
            }
          }
          resolve()
        },
        fail(error) {
          if (aborted) {
            resolve()
            return
          }
          reject(error)
        },
      }) as ChunkedRequestTask

      if (typeof requestTask.onChunkReceived !== 'function') {
        requestTask.abort()
        reject(new Error(t('system.ai.stream_unsupported')))
        return
      }

      requestTask.onChunkReceived((result) => {
        if (aborted || !result.data) {
          return
        }
        receivedChunk = true
        const chunkText = decoder.decode(result.data)
        if (chunkText) {
          options.onChunk(chunkText)
        }
      })
    })
  }

  const promise = (async () => {
    await sendChunkedRequest(false)
  })()

  return {
    promise,
    abort() {
      aborted = true
      requestTask?.abort()
    },
  }
}

/** AI 助手消息服务。 */
export class AiMessageServiceImpl implements AiMessageService {
  /** 只读补读消息执行事件与权威快照。 */
  ListAiMessageEvent(request: ListAiMessageEventRequest): Promise<ListAiMessageEventResponse> {
    return http<ListAiMessageEventResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}/event`,
      method: 'GET',
      authMode: 'required',
      data: request,
    })
  }

  /** 确认或拒绝本人待执行操作，执行权限由服务端逐次校验。 */
  DecideAiToolApproval(request: DecideAiToolApprovalRequest): Promise<SendAiMessageResponse> {
    return http<SendAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}/approval`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 查询 AI 助手消息列表。 */
  ListAiMessage(request: ListAiMessageRequest): Promise<ListAiMessageResponse> {
    return http<ListAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message`,
      method: 'GET',
      authMode: 'required',
      data: request,
    })
  }

  /** 发送 AI 助手消息并等待完整响应。 */
  SendAiMessage(request: SendAiMessageRequest): Promise<SendAiMessageResponse> {
    return http<SendAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 删除 AI 助手消息。 */
  DeleteAiMessage(request: DeleteAiMessageRequest): Promise<DeleteAiMessageResponse> {
    return http<DeleteAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}`,
      method: 'DELETE',
      authMode: 'required',
      data: request,
    })
  }

  /** 更新 AI 助手消息文本并重新生成输出。 */
  UpdateAiMessage(request: UpdateAiMessageRequest): Promise<SendAiMessageResponse> {
    return http<SendAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}`,
      method: 'PUT',
      authMode: 'required',
      data: request,
    })
  }

  /** 重试失败的 AI 助手消息。 */
  RetryAiUserMessage(request: RetryAiUserMessageRequest): Promise<SendAiMessageResponse> {
    return http<SendAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}/retry`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 重新生成 AI 助手输出。 */
  RegenerateAiMessage(request: RegenerateAiMessageRequest): Promise<SendAiMessageResponse> {
    return http<SendAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}/regeneration`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 停止正在生成的 AI 助手消息。 */
  StopAiMessage(request: StopAiMessageRequest): Promise<SendAiMessageResponse> {
    return http<SendAiMessageResponse>({
      url: `${AI_SESSION_URL}/${request.session_id}/message/${request.message_id}/stop`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 使用 direct stream 发送 AI 助手消息，并返回原始 Fetch Response 供调用方消费。 */
  StreamAiMessage(
    request: SendAiMessageRequest,
    options?: AiMessageStreamOptions,
  ): Promise<Response> {
    return SendAiMessageStream(request, options)
  }
}

export const defAiMessageService = new AiMessageServiceImpl()

/** 从 chunked 流式错误响应中提取后端业务提示，取不到时回退到状态码文案。 */
function resolveChunkedStreamErrorMessage(response: UniApp.RequestSuccessCallbackResult) {
  const fallbackMessage = t('system.ai.request_failed_with_status', { status: response.statusCode })
  const text = decodeChunkedResponseData(response.data).trim()
  if (!text) {
    return fallbackMessage
  }

  try {
    const payload = JSON.parse(text) as { message?: string; error?: string }
    return payload.message || payload.error || fallbackMessage
  } catch {
    return text || fallbackMessage
  }
}

/** 把 chunked 响应数据统一解码为文本，兼容字符串、ArrayBuffer 与对象三种形态。 */
function decodeChunkedResponseData(data: unknown) {
  if (typeof data === 'string') {
    return data
  }
  if (data instanceof ArrayBuffer) {
    return createChunkTextDecoder().decode(data)
  }
  if (data && typeof data === 'object') {
    return JSON.stringify(data)
  }
  return ''
}

/** 创建流式文本解码器：优先用 TextDecoder 跨分片流式解码，缺失时回退到手写 UTF-8 解码。 */
function createChunkTextDecoder() {
  if (typeof TextDecoder !== 'undefined') {
    const decoder = new TextDecoder('utf-8')
    return {
      decode(data: ArrayBuffer) {
        return decoder.decode(data, { stream: true })
      },
      flush() {
        return decoder.decode()
      },
    }
  }

  // 手写解码需暂存分片尾部不完整的多字节序列，等下一个分片拼接后再解码。
  let pendingBytes: number[] = []
  return {
    decode(data: ArrayBuffer) {
      const bytes = [...pendingBytes, ...Array.from(new Uint8Array(data))]
      const boundary = resolveUtf8Boundary(bytes)
      pendingBytes = bytes.slice(boundary)
      return decodeUtf8Bytes(bytes.slice(0, boundary))
    },
    flush() {
      const text = decodeUtf8Bytes(pendingBytes)
      pendingBytes = []
      return text
    },
  }
}

/** 计算可安全解码的字节边界，尾部不完整的多字节序列留到下一分片。 */
function resolveUtf8Boundary(bytes: number[]) {
  let index = bytes.length - 1
  while (index >= 0 && (bytes[index] & 0xc0) === 0x80) {
    index--
  }
  if (index < 0) {
    return 0
  }

  const length = resolveUtf8SequenceLength(bytes[index])
  if (length > 1 && bytes.length - index < length) {
    return index
  }
  return bytes.length
}

/** 根据 UTF-8 首字节推断该字符占用的字节长度。 */
function resolveUtf8SequenceLength(lead: number) {
  if ((lead & 0x80) === 0) {
    return 1
  }
  if ((lead & 0xe0) === 0xc0) {
    return 2
  }
  if ((lead & 0xf0) === 0xe0) {
    return 3
  }
  if ((lead & 0xf8) === 0xf0) {
    return 4
  }
  return 1
}

/** 把字节数组按 UTF-8 解码为文本，解码失败时按单字节字符兜底。 */
function decodeUtf8Bytes(bytes: number[]) {
  if (!bytes.length) {
    return ''
  }

  let encoded = ''
  for (const byte of bytes) {
    encoded += `%${byte.toString(16).padStart(2, '0')}`
  }

  try {
    return decodeURIComponent(encoded)
  } catch {
    return String.fromCharCode(...bytes)
  }
}

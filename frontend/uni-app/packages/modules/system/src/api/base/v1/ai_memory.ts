import { http } from '@liujitcn/kratos-uni-app-core/utils/http'
import type {
  AiMemoryService,
  ClearAiMemoryRequest,
  ClearAiMemoryResponse,
  CreateAiMemoryRequest,
  CreateAiMemoryResponse,
  DecideAiMemoryRequest,
  DecideAiMemoryResponse,
  DeleteAiMemoryRequest,
  DeleteAiMemoryResponse,
  GetAiMemoryRequest,
  GetAiMemoryResponse,
  PageAiMemoryAuditRequest,
  PageAiMemoryAuditResponse,
  PageAiMemoryJobRequest,
  PageAiMemoryJobResponse,
  PageAiMemoryRequest,
  PageAiMemoryResponse,
  RetryAiMemoryJobRequest,
  RetryAiMemoryJobResponse,
  UpdateAiMemoryRequest,
  UpdateAiMemoryResponse,
} from '../../../rpc/base/v1/ai_memory'

const AI_MEMORY_URL = '/v1/base/ai/memory'

/** AI 助手长期记忆服务。 */
export class AiMemoryServiceImpl implements AiMemoryService {
  /** 分页查询当前用户可见的 AI 记忆。 */
  PageAiMemory(request: PageAiMemoryRequest): Promise<PageAiMemoryResponse> {
    return http({ url: AI_MEMORY_URL, method: 'GET', authMode: 'required', data: request })
  }

  /** 查询单条 AI 记忆。 */
  GetAiMemory(request: GetAiMemoryRequest): Promise<GetAiMemoryResponse> {
    return http({
      url: `${AI_MEMORY_URL}/${request.id}`,
      method: 'GET',
      authMode: 'required',
      data: request,
    })
  }

  /** 创建用户明确要求记住的 AI 记忆。 */
  CreateAiMemory(request: CreateAiMemoryRequest): Promise<CreateAiMemoryResponse> {
    return http({ url: AI_MEMORY_URL, method: 'POST', authMode: 'required', data: request })
  }

  /** 更新 AI 记忆。 */
  UpdateAiMemory(request: UpdateAiMemoryRequest): Promise<UpdateAiMemoryResponse> {
    return http({
      url: `${AI_MEMORY_URL}/${request.id}`,
      method: 'PUT',
      authMode: 'required',
      data: request,
    })
  }

  /** 确认或拒绝 AI 记忆候选。 */
  DecideAiMemory(request: DecideAiMemoryRequest): Promise<DecideAiMemoryResponse> {
    return http({
      url: `${AI_MEMORY_URL}/${request.id}/decision`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 删除 AI 记忆。 */
  DeleteAiMemory(request: DeleteAiMemoryRequest): Promise<DeleteAiMemoryResponse> {
    return http({
      url: `${AI_MEMORY_URL}/${request.id}`,
      method: 'DELETE',
      authMode: 'required',
      data: request,
    })
  }

  /** 清空当前用户指定作用域下的 AI 记忆。 */
  ClearAiMemory(request: ClearAiMemoryRequest): Promise<ClearAiMemoryResponse> {
    return http({
      url: `${AI_MEMORY_URL}/clear`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }

  /** 分页查询 AI 记忆审计。 */
  PageAiMemoryAudit(request: PageAiMemoryAuditRequest): Promise<PageAiMemoryAuditResponse> {
    return http({
      url: `${AI_MEMORY_URL}/${request.memory_id}/audit`,
      method: 'GET',
      authMode: 'required',
      data: request,
    })
  }

  /** 分页查询 AI 记忆提取任务。 */
  PageAiMemoryJob(request: PageAiMemoryJobRequest): Promise<PageAiMemoryJobResponse> {
    return http({ url: `${AI_MEMORY_URL}/job`, method: 'GET', authMode: 'required', data: request })
  }

  /** 重试 AI 记忆提取任务。 */
  RetryAiMemoryJob(request: RetryAiMemoryJobRequest): Promise<RetryAiMemoryJobResponse> {
    return http({
      url: `${AI_MEMORY_URL}/job/${request.id}/retry`,
      method: 'POST',
      authMode: 'required',
      data: request,
    })
  }
}

/** 默认 AI 助手长期记忆服务。 */
export const defAiMemoryService = new AiMemoryServiceImpl()

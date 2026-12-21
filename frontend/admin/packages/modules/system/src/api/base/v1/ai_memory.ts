import service from "@liujitcn/kratos-admin-core/request";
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
  UpdateAiMemoryResponse
} from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_memory";

const AI_MEMORY_URL = "/v1/base/ai/memory";

/** AI 助手长期记忆服务。 */
export class AiMemoryServiceImpl implements AiMemoryService {
  /** 分页查询当前用户可见的 AI 记忆。 */
  PageAiMemory(request: PageAiMemoryRequest): Promise<PageAiMemoryResponse> {
    return service<PageAiMemoryRequest, PageAiMemoryResponse>({ url: AI_MEMORY_URL, method: "get", params: request });
  }

  /** 查询单条 AI 记忆。 */
  GetAiMemory(request: GetAiMemoryRequest): Promise<GetAiMemoryResponse> {
    return service<GetAiMemoryRequest, GetAiMemoryResponse>({ url: `${AI_MEMORY_URL}/${request.id}`, method: "get", params: request });
  }

  /** 创建用户明确要求记住的 AI 记忆。 */
  CreateAiMemory(request: CreateAiMemoryRequest): Promise<CreateAiMemoryResponse> {
    return service<CreateAiMemoryRequest, CreateAiMemoryResponse>({ url: AI_MEMORY_URL, method: "post", data: request });
  }

  /** 更新 AI 记忆。 */
  UpdateAiMemory(request: UpdateAiMemoryRequest): Promise<UpdateAiMemoryResponse> {
    return service<UpdateAiMemoryRequest, UpdateAiMemoryResponse>({ url: `${AI_MEMORY_URL}/${request.id}`, method: "put", data: request });
  }

  /** 确认或拒绝 AI 记忆候选。 */
  DecideAiMemory(request: DecideAiMemoryRequest): Promise<DecideAiMemoryResponse> {
    return service<DecideAiMemoryRequest, DecideAiMemoryResponse>({ url: `${AI_MEMORY_URL}/${request.id}/decision`, method: "post", data: request });
  }

  /** 删除 AI 记忆。 */
  DeleteAiMemory(request: DeleteAiMemoryRequest): Promise<DeleteAiMemoryResponse> {
    return service<DeleteAiMemoryRequest, DeleteAiMemoryResponse>({ url: `${AI_MEMORY_URL}/${request.id}`, method: "delete", params: request });
  }

  /** 清空当前用户指定作用域下的 AI 记忆。 */
  ClearAiMemory(request: ClearAiMemoryRequest): Promise<ClearAiMemoryResponse> {
    return service<ClearAiMemoryRequest, ClearAiMemoryResponse>({ url: `${AI_MEMORY_URL}/clear`, method: "post", data: request });
  }

  /** 分页查询 AI 记忆审计。 */
  PageAiMemoryAudit(request: PageAiMemoryAuditRequest): Promise<PageAiMemoryAuditResponse> {
    return service<PageAiMemoryAuditRequest, PageAiMemoryAuditResponse>({ url: `${AI_MEMORY_URL}/${request.memory_id}/audit`, method: "get", params: request });
  }

  /** 分页查询 AI 记忆提取任务。 */
  PageAiMemoryJob(request: PageAiMemoryJobRequest): Promise<PageAiMemoryJobResponse> {
    return service<PageAiMemoryJobRequest, PageAiMemoryJobResponse>({ url: `${AI_MEMORY_URL}/job`, method: "get", params: request });
  }

  /** 重试 AI 记忆提取任务。 */
  RetryAiMemoryJob(request: RetryAiMemoryJobRequest): Promise<RetryAiMemoryJobResponse> {
    return service<RetryAiMemoryJobRequest, RetryAiMemoryJobResponse>({ url: `${AI_MEMORY_URL}/job/${request.id}/retry`, method: "post", data: request });
  }
}

export const defAiMemoryService = new AiMemoryServiceImpl();

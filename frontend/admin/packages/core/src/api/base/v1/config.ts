import service, { AGREEMENT_CONFIRMATION_URL } from "@/utils/request";
import type { Empty } from "@/rpc/google/protobuf/empty";
import type {
  ConfigService,
  ConfirmAgreementRequest,
  GetConfigRequest,
  GetConfigResponse,
  GetI18nCustomRequest,
  GetI18nCustomResponse
} from "@/rpc/base/v1/config";

const CONFIG_URL = "/v1/base/config";

/** 系统配置公共服务 */
export class ConfigServiceImpl implements ConfigService {
  /** 获取系统配置 */
  GetConfig(request: GetConfigRequest): Promise<GetConfigResponse> {
    return service<GetConfigRequest, GetConfigResponse>({
      url: `${CONFIG_URL}`,
      method: "get",
      params: request,
      headers: { Authorization: "no-auth" }
    });
  }

  /** 确认指定终端的当前协议。 */
  ConfirmAgreement(request: ConfirmAgreementRequest): Promise<Empty> {
    return service<ConfirmAgreementRequest, Empty>({ url: AGREEMENT_CONFIRMATION_URL, method: "post", data: request });
  }

  /** 获取当前租户的自定义国际化覆盖项。 */
  GetI18nCustom(request: GetI18nCustomRequest): Promise<GetI18nCustomResponse> {
    return service<GetI18nCustomRequest, GetI18nCustomResponse>({
      url: `${CONFIG_URL}/i18n-custom`,
      method: "get",
      params: request
    });
  }
}

export const defConfigService = new ConfigServiceImpl();

import { http } from '../../../utils/http'
import type {
  ConfigService,
  ConfirmAgreementRequest,
  GetConfigRequest,
  GetConfigResponse,
  GetI18nCustomRequest,
  GetI18nCustomResponse,
} from '../../../rpc/base/v1/config'

import type { Empty } from '../../../rpc/google/protobuf/empty'

const CONFIG_URL = '/v1/base/config'

/** 系统配置公共服务 */
export class ConfigServiceImpl implements ConfigService {
  /** 获取系统配置 */
  GetConfig(request: GetConfigRequest, quiet = false): Promise<GetConfigResponse> {
    return http<GetConfigResponse>({
      url: `${CONFIG_URL}`,
      method: 'GET',
      authMode: 'none',
      showError: !quiet,
      data: request,
      header: { Authorization: 'no-auth' },
    })
  }

  /** 确认指定终端的当前协议，避免重复触发协议提示。 */
  ConfirmAgreement(request: ConfirmAgreementRequest): Promise<Empty> {
    return http<Empty>({
      url: '/v1/base/agreement/confirmation',
      method: 'POST',
      showError: false,
      skipWechatPreparation: true,
      data: request,
    })
  }

  /** 获取当前租户的自定义国际化覆盖项。 */
  GetI18nCustom(request: GetI18nCustomRequest, quiet = false): Promise<GetI18nCustomResponse> {
    return http<GetI18nCustomResponse>({
      url: `${CONFIG_URL}/i18n-custom`,
      authMode: quiet ? 'optional' : 'required',
      method: 'GET',
      showError: !quiet,
      data: request,
    })
  }
}

export const defConfigService = new ConfigServiceImpl()

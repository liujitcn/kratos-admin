import { http } from '../../../utils/http'
import type { Empty } from '../../../rpc/google/protobuf/empty'
import type {
  ConfirmPasswordRecoveryRequest,
  ConfirmPasswordRecoveryResponse,
  PasswordRecoveryChallenge,
  RequestPasswordRecoveryRequest,
} from '../../../rpc/base/v1/password_recovery'

const PATH = '/v1/app/auth/password-recovery'
const CLIENT = 'uni-app'

/** 应用端密码找回请求，固定携带当前客户端标识。 */
export const defPasswordRecoveryService = {
  RequestPasswordRecovery(request: Omit<RequestPasswordRecoveryRequest, 'client'>) {
    return http<Empty>({
      url: PATH,
      method: 'POST',
      authMode: 'none',
      data: { ...request, client: CLIENT },
    })
  },
  InspectPasswordRecovery(recovery_ticket: string) {
    return http<PasswordRecoveryChallenge>({
      url: PATH + '/inspect',
      method: 'POST',
      authMode: 'none',
      data: { client: CLIENT, recovery_ticket },
    })
  },
  ConfirmPasswordRecovery(
    request: Omit<ConfirmPasswordRecoveryRequest, 'recovery'>,
    recovery_ticket: string,
  ) {
    return http<ConfirmPasswordRecoveryResponse>({
      url: PATH + '/confirm',
      method: 'POST',
      authMode: 'none',
      data: { ...request, recovery: { client: CLIENT, recovery_ticket } },
    })
  },
}

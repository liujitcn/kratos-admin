import { shallowRef } from "vue";

/** 管理端同一会话内并发业务请求共享的确认。 */
interface AgreementPrompt {
  result: Promise<boolean>;
  finish: (accepted: boolean) => void;
}

/** 创建可由全局弹窗完成的协议确认流程。 */
export function createAdminAgreementConfirmation() {
  const pending = shallowRef<AgreementPrompt>();
  let revision = 0;
  let lastAccepted = false;

  return {
    pending,
    get revision() {
      return revision;
    },
    wait(requestRevision: number) {
      // 晚到的旧响应沿用同批请求的结果，取消后不重新弹窗。
      if (requestRevision < revision) return Promise.resolve(requestRevision === revision - 1 && lastAccepted);
      if (pending.value) return pending.value.result;
      const { promise, resolve } = Promise.withResolvers<boolean>();
      pending.value = {
        result: promise,
        finish(accepted) {
          if (pending.value?.result !== promise) return;
          revision++;
          lastAccepted = accepted;
          pending.value = undefined;
          resolve(accepted);
        }
      };
      return promise;
    }
  };
}

export const adminAgreement = createAdminAgreementConfirmation();

/** 从错误响应中识别服务端要求确认新版协议的信号。 */
export async function requiresAdminAgreement(data: unknown): Promise<boolean> {
  try {
    if (typeof Blob !== "undefined" && data instanceof Blob) data = JSON.parse(await data.text());
  } catch {
    return false;
  }
  return (data as { metadata?: Record<string, string> } | undefined)?.metadata?.agreement_confirmation_required === "true";
}

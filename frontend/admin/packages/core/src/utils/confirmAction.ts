import type { ElMessageBoxOptions } from "element-plus";
import { t } from "@/locales";

/** 操作确认选项，页面可以覆盖默认标题、按钮文案和关闭行为。 */
type ConfirmActionOptions = Omit<ElMessageBoxOptions, "message" | "title"> & { title?: string };

/** 打开操作确认框并保留 Element Plus 的确认、取消和关闭结果。 */
export function confirmAction(message: ElMessageBoxOptions["message"], { title, ...options }: ConfirmActionOptions = {}) {
  return ElMessageBox.confirm(message, title ?? t("common.title.warning"), {
    type: "warning",
    confirmButtonText: t("common.action.confirm"),
    cancelButtonText: t("common.action.cancel"),
    ...options
  });
}

/** 仅处理确认框的取消和关闭，作为 then 的第二个回调使用，保留操作本身的异常。 */
export function handleConfirmDismissal(reason: unknown): void {
  if (reason !== "cancel" && reason !== "close") throw reason;
}

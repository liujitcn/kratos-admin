import { BaseMenuType } from "../../rpc/system/admin/v1/common.js";

/** 用于匹配 AI 助手入口的已授权菜单。 */
type AssistantMenu = { name?: string; path?: string; type?: BaseMenuType };

/** 解析顶部 AI 助手入口，配置页不可用时回退到已授权的会话页。 */
export function resolveAiAssistantPath(menus: AssistantMenu[], configuredPath: string, aiEnabled: boolean) {
  const pages = menus.filter(menu =>
    menu.type === BaseMenuType.BASE_MENU_TYPE_MENU &&
    menu.path?.startsWith("/") && !menu.path.startsWith("//") && !menu.path.includes("\\")
  );
  return (
    pages.find(page => page.path === configuredPath && (page.name !== "BiAssistant" || aiEnabled))?.path ??
    pages.find(page => page.name === "AiChat")?.path
  );
}

import { t } from "@liujitcn/kratos-admin-core";

/** 解析首页欢迎语，沿用现有多语言问候，并支持单独配置助手名称。 */
export function resolveAssistantWelcome(name: string, welcome: string, hour = new Date().getHours()) {
  if (welcome.trim()) return welcome;
  if (name) return t("system.ai.config.welcome_named", { name });
  if (hour < 12) return t("system.ai.chat.welcome.morning");
  if (hour < 18) return t("system.ai.chat.welcome.afternoon");
  return t("system.ai.chat.welcome.evening");
}

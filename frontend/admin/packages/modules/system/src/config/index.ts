import { shallowReactive } from "vue";
import type { FormItemRule } from "element-plus";
import { t } from "@liujitcn/kratos-admin-core";
import type { ProFormField } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import type { RuntimeConfigDefinition, RuntimeConfigField } from "./types";

import { aiAssistantConfig } from "./ai-assistant";
import { baseLogFallbackConfig } from "./base-log-fallback";
import { securityIdentityConfig } from "./security-identity";
import { securityMigrationConfig } from "./security-migration";
import { securityOutboundConfig } from "./security-outbound";
import { securityProxyConfig } from "./security-proxy";
import { securityScriptConfig } from "./security-script";

export { baseLogFallbackConfig } from "./base-log-fallback";
export { aiAssistantConfig, aiAssistantFields } from "./ai-assistant";
export { securityIdentityConfig } from "./security-identity";
export { securityMigrationConfig } from "./security-migration";
export { securityOutboundConfig } from "./security-outbound";
export { securityProxyConfig } from "./security-proxy";
export { securityScriptConfig } from "./security-script";
export type {
  RuntimeConfigDefinition,
  RuntimeConfigField,
  RuntimeConfigMessageArg,
  RuntimeConfigModel,
  RuntimeConfigRule
} from "./types";

/** Admin 内置运行配置定义集合。 */
export const runtimeConfigDefinitions = shallowReactive<RuntimeConfigDefinition[]>([
  aiAssistantConfig,
  baseLogFallbackConfig,
  securityProxyConfig,
  securityScriptConfig,
  securityOutboundConfig,
  securityIdentityConfig,
  securityMigrationConfig
]);

/** 将运行配置声明转换为当前语言的 ProForm 字段。 */
export function localizeRuntimeConfigFields(fields: RuntimeConfigField[]): ProFormField[] {
  return fields.map(field => ({
    prop: field.prop,
    label: t(field.labelKey),
    component: field.component,
    props: field.props,
    itemProps: field.itemProps,
    options: field.options,
    colSpan: field.colSpan,
    rowBreakBefore: field.rowBreakBefore,
    visible: field.visible,
    labelTooltip: field.labelTooltipKey ? t(field.labelTooltipKey) : undefined,
    rules: field.rules?.map(({ messageKey, messageArgs, ...rule }) => ({
      ...rule,
      type: (field.component === "input-number" && !rule.type ? "number" : rule.type) as FormItemRule["type"],
      message: t(messageKey, Object.fromEntries(
        Object.entries(messageArgs ?? {}).map(([key, value]) => [
          key,
          typeof value === "object" ? t(value.key) : typeof value === "boolean" ? String(value) : value
        ])
      ))
    }))
  }));
}

/** 注册外部业务模块提供的运行配置定义。 */
export function registerRuntimeConfig(definition: RuntimeConfigDefinition) {
  if (runtimeConfigDefinitions.some(item => item.key === definition.key)) {
    throw new Error(`Runtime config key already registered: ${definition.key}`);
  }
  runtimeConfigDefinitions.push(definition);
}

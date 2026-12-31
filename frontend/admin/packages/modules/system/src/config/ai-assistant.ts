import { ChatDotRound } from "@element-plus/icons-vue";
import { BaseFileAccessMode } from "@liujitcn/kratos-admin-core/rpc/base/v1/file";
import type { AiAssistantConfig } from "../rpc/system/config/v1/system_config";
import type { RuntimeConfigDefinition, RuntimeConfigField } from "./types";

/** 助手文本字段的共同长度校验，按 Unicode 码点计数。 */
function textField(
  prop: keyof AiAssistantConfig,
  limit: number,
  component: RuntimeConfigField["component"] = "input"
): RuntimeConfigField {
  const labelKey = `system.ai.config.field.${prop}`;
  return {
    prop,
    labelKey,
    component,
    colSpan: 24,
    props: { showWordLimit: true, maxlength: limit, ...(component === "textarea" ? { rows: 7 } : {}) },
    rules: [
      {
        trigger: "blur",
        messageKey: "system.ai.config.validation.length",
        messageArgs: { field: { key: labelKey }, limit },
        validator: (_rule: unknown, value: string) => Array.from(value ?? "").length <= limit
      },
      ...(prop === "assistant_name" ? [{
        trigger: "blur",
        messageKey: "system.ai.config.validation.name",
        validator: (_rule: unknown, value: string) => !value || Boolean(value.trim())
      }] : [])
    ]
  };
}

/** AI 助手专页和通用系统配置使用的同一份表单定义。 */
export const aiAssistantConfig: RuntimeConfigDefinition<AiAssistantConfig> = {
  key: "aiAssistantConfig",
  titleKey: "system.ai.config.title",
  descriptionKey: "system.ai.config.description",
  icon: ChatDotRound,
  createModel: () => ({ assistant_name: "", welcome_message: "", assistant_instructions: "", assistant_icon_url: "" }),
  fields: [
    textField("assistant_name", 32),
    textField("welcome_message", 100),
    {
      prop: "assistant_icon_url",
      labelKey: "system.ai.config.field.assistant_icon_url",
      labelTooltipKey: "system.ai.config.icon_help",
      component: "image-upload",
      colSpan: 24,
      props: {
        uploadType: "ai-assistant-icon",
        accessMode: BaseFileAccessMode.BASE_FILE_ACCESS_MODE_PUBLIC,
        fileSize: 2,
        fileType: ["image/png", "image/jpeg", "image/webp"],
        width: "94px",
        height: "94px"
      }
    },
    textField("assistant_instructions", 4000, "textarea")
  ]
};

/** 让两个编辑入口都能在图标上传结束前暂停保存。 */
export function aiAssistantFields(onUploadingChange: (uploading: boolean) => void): RuntimeConfigField[] {
  return aiAssistantConfig.fields.map(field =>
    field.prop === "assistant_icon_url" ? { ...field, props: { ...field.props, onUploadingChange } } : field
  );
}

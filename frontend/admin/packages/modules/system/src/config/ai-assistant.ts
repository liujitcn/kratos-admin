import { ChatDotRound } from "@element-plus/icons-vue";
import { t } from "@liujitcn/kratos-admin-core";
import { BaseFileAccessMode } from "@liujitcn/kratos-admin-core/rpc/base/v1/file";
import type { AiAssistantConfig } from "../rpc/system/config/v1/system_config";
import type { RuntimeConfigDefinition, RuntimeConfigField } from "./types";

/** 配置助手文本字段，行为指令使用带填写示例的多行输入框。 */
function textField(prop: keyof AiAssistantConfig, limit: number): RuntimeConfigField {
  const labelKey = `system.ai.config.field.${prop}`;
  const isInstructions = prop === "assistant_instructions";
  const inputProps = { showWordLimit: true, maxlength: limit };
  return {
    prop,
    labelKey,
    labelTooltipKey: isInstructions ? "system.ai.config.instructions_help" : undefined,
    component: isInstructions ? "textarea" : "input",
    colSpan: 24,
    props: isInstructions
      ? () => ({ ...inputProps, rows: 7, placeholder: t("system.ai.config.instructions_placeholder") })
      : inputProps,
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
  createModel: () => ({
    assistant_name: "",
    welcome_message: "",
    input_placeholder: "",
    assistant_icon_url: "",
    assistant_instructions: ""
  }),
  fields: [
    textField("assistant_name", 32),
    textField("welcome_message", 100),
    textField("input_placeholder", 100),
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
        fileType: ["image/png", "image/jpeg", "image/webp"]
      }
    },
    textField("assistant_instructions", 4000)
  ]
};

/** 让两个编辑入口都能在图标上传结束前暂停保存。 */
export function aiAssistantFields(onUploadingChange: (uploading: boolean) => void): RuntimeConfigField[] {
  return aiAssistantConfig.fields.map(field =>
    field.prop === "assistant_icon_url" ? { ...field, props: { ...field.props, onUploadingChange } } : field
  );
}

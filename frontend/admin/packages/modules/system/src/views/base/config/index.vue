<!-- 系统配置 -->
<template>
  <div class="table-box">
    <ProTable
      ref="proTable"
      row-key="id"
      :columns="columns"
      :header-actions="headerActions"
      :request-api="requestBaseConfigTable"
    />

    <ProDialog
      ref="dialogRef"
      v-model="dialog.visible"
      class="system-config-dialog"
      :title="t(dialog.titleKey, { resource: t('system.base.config.resource') })"
      width="min(1280px, calc(100vw - 32px))"
      top="4vh"
      :confirm-loading="saving"
      @confirm="handleSubmit"
      @close="handleCloseDialog"
    >
      <el-tabs
        v-model="activeTab"
        class="config-editor-tabs"
        :class="{ 'config-editor-tabs--plain': formData.type !== BaseConfigType.BASE_CONFIG_TYPE_FORM }"
      >
        <el-tab-pane :label="t('system.base.config.tab.basic')" name="basic">
          <ProForm
            ref="basicFormRef"
            :model="formData"
            :fields="formFields"
            :rules="rules"
            :col-span="12"
            :gutter="24"
            label-width="10em"
            label-position="right"
            scroll-to-error
          >
            <template #textValue>
              <el-input
                v-model="formData.value"
                :placeholder="t('common.validation.required_input', { field: t('system.base.config.field.value') })"
              />
            </template>
            <template #imageValue>
              <UploadImg
                v-model:image-url="formData.value"
                upload-type="config"
                :access-mode="configImageAccessMode"
              />
            </template>
            <template #richTextValue>
              <WangEditor v-model:value="formData.value" upload-type="config" />
            </template>
            <template #dictValue>
              <Dict
                v-if="dictValueCode"
                v-model="formData.value"
                :code="dictValueCode"
                code-type="string"
                :placeholder="t('common.validation.required_select', { field: t('system.base.config.field.value') })"
              />
              <el-input
                v-else
                v-model="formData.value"
                :placeholder="t('common.validation.required_input', { field: t('system.base.config.field.value') })"
              />
            </template>
            <template #booleanValue>
              <el-switch
                v-model="formData.value"
                active-value="true"
                inactive-value="false"
                active-text="true"
                inactive-text="false"
                inline-prompt
              />
            </template>
            <template #jsonValue>
              <el-input
                v-model="formData.value"
                type="textarea"
                :rows="10"
                :placeholder="t('system.base.config.placeholder.json')"
              />
            </template>
            <template #dynamicListValue>
              <DynamicList v-model="dynamicListValue" :input-props="{ placeholder: t('common.placeholder.input_content') }" />
            </template>
            <template #multiTextValue>
              <KvList v-model="multiTextValue" />
            </template>
            <template #fileValue>
              <UploadFile
                v-model:file-info="fileInfo"
                upload-type="config"
                :access-mode="BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED"
              />
            </template>
            <template #nameI18ns>
              <DynamicI18nEditor v-model="nameI18nValues" :source="formData.name" :maxlength="100" />
            </template>
            <template #valueI18ns>
              <DynamicI18nEditor v-model="valueI18nValues" :source="formData.value" :maxlength="10000" multiline />
            </template>
          </ProForm>
        </el-tab-pane>
        <el-tab-pane
          v-if="formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM"
          :label="t('system.base.config.tab.form')"
          name="form"
        >
          <div class="config-form-value">
            <template v-if="formDefinition">
              <el-text tag="p">
                <el-icon><component :is="formDefinition.icon" /></el-icon> {{ t(formDefinition.descriptionKey) }}
              </el-text>
              <ProForm
                :key="formDefinition.key"
                ref="valueFormRef"
                :model="formValue"
                :fields="localizedFormFields"
                :col-span="12"
                :gutter="24"
                label-width="10em"
                label-position="right"
                scroll-to-error
              />
            </template>
            <el-alert v-else :title="t('system.base.config.message.form_unavailable')" type="warning" :closable="false" />
          </div>
        </el-tab-pane>
      </el-tabs>
    </ProDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, h, nextTick, reactive, ref, watch } from "vue";
import { useDebounceFn } from "@vueuse/core";
import type { FormItemRule, UploadUserFile } from "element-plus";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import ProForm from "@liujitcn/kratos-admin-core/components/ProForm/index.vue";
import { runtimeConfigDefinitions, type RuntimeConfigModel } from "@liujitcn/kratos-admin-system/config";
import ProDialog from "@liujitcn/kratos-admin-core/components/Dialog/ProDialog.vue";
import type { ProFormField, ProFormOption, ProFormInstance } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import DictLabel from "@liujitcn/kratos-admin-core/components/Dict/DictLabel.vue";
import RichTextPreview from "@liujitcn/kratos-admin-core/components/RichTextPreview/index.vue";
import UploadImg from "@liujitcn/kratos-admin-core/components/Upload/Img.vue";
import UploadFile from "@liujitcn/kratos-admin-core/components/Upload/File.vue";
import DynamicList from "@liujitcn/kratos-admin-core/components/ProForm/components/DynamicList.vue";
import KvList from "@liujitcn/kratos-admin-core/components/ProForm/components/KvList.vue";
import WangEditor from "@liujitcn/kratos-admin-core/components/WangEditor/index.vue";
import { useAuthButtons } from "@liujitcn/kratos-admin-core/auth";
import { defBaseConfigService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_config";
import { loadEnabledBaseLanguages } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_language";
import type {
  BaseConfig,
  BaseConfigForm,
  PageBaseConfigRequest
} from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_config";
import type { BaseI18n } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_i18n";
import { BaseConfigSite } from "@liujitcn/kratos-admin-system/rpc/base/v1/config";
import { BaseFileAccessMode } from "@liujitcn/kratos-admin-core/rpc/base/v1/file";
import { Status } from "@liujitcn/kratos-admin-system/rpc/common/v1/enum";
import { BaseConfigType } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_config";
import { buildPageRequest, normalizeSelectedIds } from "@liujitcn/kratos-admin-core/table";
import { t } from "@liujitcn/kratos-admin-core";
import { encryptSecret } from "@liujitcn/kratos-admin-core/security";
import DynamicI18nEditor from "@liujitcn/kratos-admin-system/components/i18n/DynamicI18nEditor.vue";
import DynamicI18nCell from "@liujitcn/kratos-admin-system/components/i18n/DynamicI18nCell.vue";
import {
  getEditableLanguageOptions,
  serializeDynamicI18ns,
  type DynamicI18nValue
} from "@liujitcn/kratos-admin-system/components/i18n/dynamicI18n";

/** 系统配置编辑表单状态，新增时枚举字段保持为空，避免把未知值 0 显示为下拉文本。 */
type BaseConfigFormState = Omit<BaseConfigForm, "site" | "type" | "value"> & {
  /** 配置位置。 */
  site?: BaseConfigSite;
  /** 配置类型。 */
  type?: BaseConfigType;
  /** 配置值编辑缓冲，提交时统一加密为 SecretCrypto。 */
  value: string;
};

/** 多文本配置编辑行。 */
interface MultiTextItem {
  key: string;
  value: string;
}

defineOptions({
  name: "BaseConfig",
  inheritAttrs: false
});

const { BUTTONS } = useAuthButtons();
const proTable = ref<ProTableInstance>();
const dialogRef = ref<InstanceType<typeof ProDialog>>();
const basicFormRef = ref<ProFormInstance>();
const activeTab = ref("basic");

const saving = ref(false);
const valueFormRef = ref<ProFormInstance>();
const formValue = ref<RuntimeConfigModel>({});
/** 动态字符串列表类型的编辑值。 */
const dynamicListValue = ref<string[]>([]);
/** 多文本键值类型的编辑值。 */
const multiTextValue = ref<MultiTextItem[]>([]);
/** 文件类型的上传编辑值。 */
const fileInfo = ref<UploadUserFile>();
const formDefinition = computed(() => runtimeConfigDefinitions.find(item => item.key === formData.key));
const localizedFormFields = computed<ProFormField[]>(() =>
  (formDefinition.value?.fields ?? []).map(field => ({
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
    valueType: field.valueType,
    rules: field.rules?.map(rule => {
      const formRule: FormItemRule = {
        required: Boolean(rule.required),
        type: (field.component === "input-number" && !rule.type ? "number" : rule.type) as FormItemRule["type"],
        trigger: rule.trigger,
        message: t(
          rule.messageKey,
          rule.messageArgs
            ? Object.fromEntries(
                Object.entries(rule.messageArgs).map(([key, value]) => [
                  key,
                  typeof value === "object" ? t(value.key) : typeof value === "boolean" ? String(value) : value
                ])
              )
            : undefined
        )
      };
      return Object.assign(formRule, rule);
    })
  }))
);

const dialog = reactive({
  titleKey: "common.action.create_resource",
  visible: false
});

const formData = reactive<BaseConfigFormState>({
  /** 配置ID */
  id: 0,
  /** 位置：枚举【BaseConfigSite】 */
  site: undefined,
  /** 配置名称 */
  name: "",
  /** 配置类型：枚举【BaseConfigType】 */
  type: undefined,
  /** 配置key */
  key: "",
  /** 配置value */
  value: "",
  /** 状态 */
  status: Status.STATUS_ENABLE,
  /** 配置名称非主语言翻译。 */
  name_i18ns: [],
  /** 配置文本或富文本值的非主语言翻译。 */
  value_i18ns: []
});

/** 配置类型切换后回到基础信息，避免停留在已移除的表单页签。 */
watch(
  () => formData.type,
  () => {
    activeTab.value = "basic";
    loadTypedValue(formData.value);
  },
  { flush: "sync" }
);

/** 切换表单类型或编码时加载对应默认内容。 */
watch(
  () => [formData.type, formData.key],
  () => {
    loadFormValue();
    if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM) formData.site = BaseConfigSite.BASE_CONFIG_SITE_SYSTEM;
  },
  { flush: "sync" }
);

/** 将配置值翻译记录转换为编辑器值，缺少记录时保留可编辑的空行。 */
function normalizeConfigI18ns(targetKey: string): DynamicI18nValue[] {
  const records = targetKey === "base_config.name" ? formData.name_i18ns : formData.value_i18ns;
  return getEditableLanguageOptions()
    .map(item => item.value)
    .map(locale => {
      const record = records?.find(item => item.locale === locale);
      return {
        id: record?.id ?? 0,
        locale,
        text: record?.name ?? ""
      };
    });
}

/** 保存指定目标类型的编辑器值，并保留其他字段的翻译。 */
function updateConfigI18ns(targetKey: string, values: DynamicI18nValue[]) {
  const next = values.map(
    item =>
      ({
        ...item,
        target_key: targetKey,
        target_id: formData.id,
        name: item.text
      }) as BaseI18n
  );
  if (targetKey === "base_config.name") {
    formData.name_i18ns = next;
  } else {
    formData.value_i18ns = next;
  }
}

const nameI18nValues = computed<DynamicI18nValue[]>({
  get: () => normalizeConfigI18ns("base_config.name"),
  set: values => updateConfigI18ns("base_config.name", values)
});

const valueI18nValues = computed<DynamicI18nValue[]>({
  get: () => normalizeConfigI18ns("base_config.value"),
  set: values => updateConfigI18ns("base_config.value", values)
});

const rules = computed(() => ({
  site: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("system.base.config.field.site") }),
      trigger: "change"
    }
  ],
  name: [
    {
      required: true,
      message: t("common.validation.required_input", { field: t("system.base.config.field.name") }),
      trigger: "blur"
    },
    {
      max: 50,
      message: t("common.validation.max_length", { field: t("system.base.config.field.name"), max: 50 }),
      trigger: "blur"
    }
  ],
  type: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("system.base.config.field.type") }),
      trigger: "change"
    }
  ],
  key: [
    {
      required: true,
      message: t("common.validation.required_input", { field: t("system.base.config.field.key") }),
      trigger: "blur"
    },
    {
      max: 50,
      message: t("common.validation.max_length", { field: t("system.base.config.field.key"), max: 50 }),
      trigger: "blur"
    }
  ],
  status: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("common.field.status") }),
      trigger: "change"
    }
  ]
}));

const statusOptions = computed<ProFormOption[]>(() => [
  { label: t("common.status.enabled"), value: Status.STATUS_ENABLE },
  { label: t("common.status.disabled"), value: Status.STATUS_DISABLE }
]);

/** 字典类系统配置与字典编码的映射关系。 */
const BASE_CONFIG_DICT_CODE_MAP: Record<string, string> = {
  aiWorkbenchMode: "ai_assistant_page",
  captchaType: "captcha_type",
  securityMfaPolicy: "security_mfa_policy",
  securityMfaMethod: "mfa_method"
};

/** 当前字典类配置对应的字典编码，未配置映射时允许退回手动输入。 */
const dictValueCode = computed(() => BASE_CONFIG_DICT_CODE_MAP[formData.key] ?? "");

/** 需要匿名访问的系统图片配置键，其他图片配置继续按默认授权模式上传。 */
const PUBLIC_IMAGE_CONFIG_KEYS = new Set(["adminLogo", "appLogo", "background"]);
const configImageAccessMode = computed(() =>
  PUBLIC_IMAGE_CONFIG_KEYS.has(formData.key)
    ? BaseFileAccessMode.BASE_FILE_ACCESS_MODE_PUBLIC
    : BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED
);

/** 系统配置表单字段配置。 */
const formFields = computed<ProFormField[]>(() => [
  {
    prop: "name",
    suffixSlotName: "nameI18ns",
    label: t("system.base.config.field.name"),
    component: "input",
    props: {
      placeholder: t("common.validation.required_input", { field: t("system.base.config.field.name") }),
      disabled: formData.id > 0
    }
  },
  {
    prop: "site",
    label: t("system.base.config.field.site"),
    component: "dict",
    props: { code: "base_config_site", disabled: formData.id > 0 || formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM }
  },
  {
    prop: "key",
    label: t("system.base.config.field.key"),
    component: formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM ? "select" : "input",
    options: runtimeConfigDefinitions.map(item => ({ label: `${t(item.titleKey)}（${item.key}）`, value: item.key })),
    props: {
      placeholder: t("common.validation.required_input", { field: t("system.base.config.field.key") }),
      disabled: formData.id > 0
    }
  },
  {
    prop: "type",
    label: t("system.base.config.field.type"),
    component: "dict",
    props: { code: "base_config_type", disabled: formData.id > 0 }
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "textValue",
    suffixSlotName: "valueI18ns",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_TEXT
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "imageValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_IMAGE
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "richTextValue",
    suffixSlotName: "valueI18ns",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_RICH_TEXT,
    colSpan: 24
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "dictValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_DICT
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "booleanValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_BOOLEAN
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "jsonValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_JSON,
    colSpan: 24
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "dynamicListValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_DYNAMIC_LIST,
    colSpan: 24
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "multiTextValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_MULTI_TEXT,
    colSpan: 24
  },
  {
    prop: "value",
    label: t("system.base.config.field.value"),
    component: "slot",
    slotName: "fileValue",
    visible: model => model.type == BaseConfigType.BASE_CONFIG_TYPE_FILE
  },
  {
    prop: "status",
    label: t("common.field.status"),
    component: "radio-group",
    options: statusOptions.value,
    props: { disabled: formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM }
  }
]);

/** 系统配置表格列配置。 */
const columns = computed<ColumnProps[]>(() => [
  { type: "selection", width: 55 },
  {
    prop: "site",
    label: t("system.base.config.field.site"),
    minWidth: 120,
    dictCode: "base_config_site",
    search: { el: "select" }
  },
  {
    prop: "name",
    label: t("system.base.config.field.name"),
    minWidth: 140,
    search: { el: "input" },
    showOverflowTooltip: false,
    render: scope => renderConfigNameCell(scope.row as BaseConfig)
  },
  {
    prop: "type",
    label: t("system.base.config.field.type"),
    minWidth: 120,
    dictCode: "base_config_type",
    search: { el: "select" }
  },
  {
    prop: "key",
    label: t("system.base.config.field.key"),
    minWidth: 160,
    search: { el: "input" },
    render: scope => renderConfigKeyCell(scope.row as BaseConfig)
  },
  {
    prop: "status",
    label: t("common.field.status"),
    minWidth: 100,
    search: { el: "select" },
    cellType: "status",
    statusProps: {
      activeValue: Status.STATUS_ENABLE,
      inactiveValue: Status.STATUS_DISABLE,
      activeText: t("common.status.enabled"),
      inactiveText: t("common.status.disabled"),
      disabled: scope =>
        !BUTTONS.value["base:config:status"] || (scope.row as BaseConfig).type === BaseConfigType.BASE_CONFIG_TYPE_FORM,
      beforeChange: scope => handleBeforeSetStatus(scope.row as BaseConfig)
    }
  },
  { prop: "created_at", align: "center", label: t("common.field.created_at"), minWidth: 180 },
  { prop: "updated_at", label: t("common.field.updated_at"), minWidth: 180, align: "center" },
  {
    prop: "operation",
    label: t("common.field.operation"),
    cellType: "actions",
    actions: [
      {
        label: t("common.action.edit"),
        type: "primary",
        link: true,
        icon: EditPen,
        hidden: () => !BUTTONS.value["base:config:update"],
        params: scope => ({ configId: scope.row.id }),
        onClick: (scope, params) => handleOpenDialog((params?.configId as number | undefined) ?? (scope.row as BaseConfig).id)
      },
      {
        label: t("common.action.delete"),
        type: "danger",
        link: true,
        icon: Delete,
        hidden: scope =>
          !BUTTONS.value["base:config:delete"] || (scope.row as BaseConfig).type === BaseConfigType.BASE_CONFIG_TYPE_FORM,
        onClick: scope => handleDelete(scope.row as BaseConfig)
      }
    ]
  }
]);

/** 渲染系统配置名称翻译预览。 */
function renderConfigNameCell(row: BaseConfig) {
  return h(DynamicI18nCell, {
    source: row.name,
    targetKey: "base_config.name",
    targetId: row.id,
    i18ns: row.i18ns,
    editable: !!BUTTONS.value["base:config:update"]
  });
}

/**
 * 将配置键渲染为可悬停查看配置值的单元格。
 */
function renderConfigKeyCell(row: BaseConfig) {
  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_FORM) return h("span", row.key);
  return h(
    ElTooltip,
    {
      placement: "top-start",
      effect: "light",
      showAfter: 200,
      enterable: true,
      maxWidth: 420
    },
    {
      default: () => h("span", { class: "config-key-cell" }, row.key),
      content: () => renderConfigValuePreview(row)
    }
  );
}

/**
 * 根据配置类型渲染悬停预览内容。
 */
function renderConfigValuePreview(row: BaseConfig) {
  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_IMAGE) {
    return row.value
      ? h(ElImage, {
          src: row.value,
          previewSrcList: [row.value],
          previewTeleported: true,
          fit: "contain",
          style: { width: "180px", height: "120px", borderRadius: "var(--admin-page-radius)" }
        })
      : h("span", { class: "config-value-preview" }, t("system.base.config.message.image_missing"));
  }

  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_BOOLEAN) {
    const value = row.value === "true" ? "true" : "false";
    return h(ElTag, { type: value === "true" ? "success" : "info" }, () => value);
  }

  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_DICT && BASE_CONFIG_DICT_CODE_MAP[row.key]) {
    return h(DictLabel, {
      code: BASE_CONFIG_DICT_CODE_MAP[row.key],
      modelValue: row.value,
      class: "config-value-preview"
    });
  }

  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_RICH_TEXT) {
    return row.value
      ? h(RichTextPreview, { class: "config-rich-text-preview", modelValue: row.value })
      : h("span", { class: "config-value-preview" }, t("system.base.config.message.rich_text_missing"));
  }

  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_JSON) {
    return h("pre", { class: "config-value-preview config-json-preview" }, formatJSONPreview(row.value));
  }

  if (row.type === BaseConfigType.BASE_CONFIG_TYPE_FILE) {
    return row.value
      ? h("a", { href: row.value, target: "_blank", rel: "noreferrer", class: "config-value-preview" }, row.value)
      : h("span", { class: "config-value-preview" }, t("system.base.config.message.value_missing"));
  }

  const value = row.value;
  return h("span", { class: "config-value-preview" }, value || t("system.base.config.message.value_missing"));
}

/** 格式化 JSON 配置预览，脏数据保留原文。 */
function formatJSONPreview(value: string) {
  try {
    return JSON.stringify(JSON.parse(value), null, 2);
  } catch {
    return value;
  }
}

/** 系统配置顶部按钮配置。 */
const headerActions = computed<HeaderActionProps[]>(() => [
  {
    label: t("common.action.create"),
    type: "success",
    icon: CirclePlus,
    hidden: () => !BUTTONS.value["base:config:create"],
    onClick: () => handleOpenDialog()
  },
  {
    label: t("common.action.delete"),
    type: "danger",
    icon: Delete,
    hidden: () => !BUTTONS.value["base:config:delete"],
    disabled: scope => !scope.selectedList.length,
    onClick: scope => handleDelete(scope.selectedList as BaseConfig[])
  },
  {
    label: t("common.action.refresh_cache"),
    type: "primary",
    icon: RefreshLeft,
    hidden: () => !BUTTONS.value["base:config:refresh"],
    onClick: () => handleRefreshCache()
  }
]);

/**
 * 请求系统配置列表，并由 ProTable 统一维护分页与搜索参数。
 */
async function requestBaseConfigTable(params: PageBaseConfigRequest) {
  await loadEnabledBaseLanguages();
  const data = await defBaseConfigService.PageBaseConfig(buildPageRequest(params));
  return { data: { list: data.base_configs ?? [], total: data.total } };
}

/**
 * 刷新系统配置表格。
 */
function refreshTable() {
  proTable.value?.getTableList();
}

/**
 * 打开系统配置弹窗。
 */
async function handleOpenDialog(configId?: number) {
  resetForm();
  dialog.titleKey = configId ? "common.action.edit_resource" : "common.action.create_resource";
  await dialogRef.value?.open({
    load: async () => ({
      data: configId ? await defBaseConfigService.GetBaseConfig({ id: configId }) : undefined,
      languages: await loadEnabledBaseLanguages()
    }),
    commit: ({ data }) => {
      if (data) {
        Object.assign(formData, data);
        // 契约中 value 为 SecretCrypto，编辑缓冲取解密后的明文或脱敏文本。
        formData.value = data.value?.text ?? "";
        loadTypedValue(formData.value);
        if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM) loadFormValue(formData.value);
      }
      activeTab.value = configId && formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM ? "form" : "basic";
    }
  });
}

/** 按注册定义创建独立模型，并用已保存的配置值覆盖默认值。 */
function loadFormValue(value?: string) {
  const definition = formDefinition.value;
  const parsed = value ? parseJSONValue(value) : {};
  formValue.value =
    formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM && definition && isJSONObject(parsed)
      ? Object.assign(definition.createModel(), parsed)
      : definition?.createModel() ?? {};
  valueFormRef.value?.clearValidate();
}

/** 安全解析运行配置 JSON，脏数据回退到表单默认模型。 */
function parseJSONValue(value: string): unknown {
  try {
    return JSON.parse(value);
  } catch {
    return undefined;
  }
}

/** 将新类型的持久化值转换为对应编辑控件模型。 */
function loadTypedValue(value: string) {
  dynamicListValue.value = [];
  multiTextValue.value = [];
  fileInfo.value = undefined;
  const parsed = parseJSONValue(value);
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_DYNAMIC_LIST) {
    if (Array.isArray(parsed)) dynamicListValue.value = parsed.filter(item => typeof item === "string");
    return;
  }
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_MULTI_TEXT) {
    if (Array.isArray(parsed)) {
      multiTextValue.value = parsed.filter(isMultiTextItem).map(item => ({ key: item.key, value: item.value }));
    }
    return;
  }
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_FILE && value) {
    fileInfo.value = { name: value.split("/").pop() ?? "file", url: value };
  }
}

/** 判断持久化的多文本项结构。 */
function isMultiTextItem(value: unknown): value is MultiTextItem {
  return Boolean(
    value &&
      typeof value === "object" &&
      typeof (value as MultiTextItem).key === "string" &&
      typeof (value as MultiTextItem).value === "string"
  );
}

/** 判断运行配置 JSON 是否为可合并对象。 */
function isJSONObject(value: unknown): value is Record<string, unknown> {
  return Boolean(value && typeof value === "object" && !Array.isArray(value));
}

/** 按字段声明恢复运行配置提交值的 JSON 类型。 */
function normalizeRuntimeConfigValue() {
  if (!formDefinition.value) return;
  for (const field of formDefinition.value.fields) {
    const value = field.prop.split(".").reduce<any>((current, key) => current?.[key], formValue.value);
    if (field.valueType === "number" && value !== "" && value !== null && value !== undefined) {
      const normalizedValue = typeof value === "number" ? value : Number(value);
      if (!Number.isNaN(normalizedValue)) setRuntimeConfigFieldValue(field.prop, normalizedValue);
    } else if (field.valueType === "boolean" && typeof value === "string") {
      setRuntimeConfigFieldValue(field.prop, value === "true");
    } else if (field.valueType === "json" && typeof value === "string" && value !== "") {
      const parsed = parseJSONValue(value);
      if (parsed !== undefined) setRuntimeConfigFieldValue(field.prop, parsed);
    }
  }
}

/** 按点路径写入运行配置字段值。 */
function setRuntimeConfigFieldValue(prop: string, value: unknown) {
  const path = prop.split(".");
  const lastKey = path.pop();
  if (!lastKey) return;
  const target = path.reduce<Record<string, any>>((current, key) => {
    if (!current[key] || typeof current[key] !== "object") current[key] = {};
    return current[key];
  }, formValue.value);
  target[lastKey] = value;
}

/**
 * 关闭系统配置弹窗并恢复默认表单值。
 */
function handleCloseDialog() {
  dialogRef.value?.close();
  resetForm();
}

/**
 * 重置系统配置表单，避免新增时保留旧值。
 */
function resetForm() {
  basicFormRef.value?.resetFields();
  basicFormRef.value?.clearValidate();
  activeTab.value = "basic";
  formData.id = 0;
  formData.site = undefined;
  formData.name = "";
  formData.type = undefined;
  formData.key = "";
  formData.value = "";
  formData.name_i18ns = [];
  formData.value_i18ns = [];
  formValue.value = {};
  dynamicListValue.value = [];
  multiTextValue.value = [];
  fileInfo.value = undefined;
  valueFormRef.value?.clearValidate();
  formData.status = Status.STATUS_ENABLE;
}

/**
 * 提交系统配置表单。
 */
async function handleSubmit() {
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_BOOLEAN) {
    formData.value = formData.value === "true" ? "true" : "false";
  }
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_JSON) {
    if (!formData.value.trim() || parseJSONValue(formData.value) === undefined) {
      ElMessage.error(t("system.base.config.message.json_invalid"));
      return;
    }
  }
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_DYNAMIC_LIST) {
    formData.value = JSON.stringify(dynamicListValue.value);
  }
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_MULTI_TEXT) {
    formData.value = JSON.stringify(multiTextValue.value);
  }
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_FILE) {
    formData.value = fileInfo.value?.url ?? "";
  }
  activeTab.value = "basic";
  await nextTick();
  if ((await basicFormRef.value?.validate()) !== true) return;
  if (formData.type === BaseConfigType.BASE_CONFIG_TYPE_FORM) {
    activeTab.value = "form";
    await nextTick();
    if (!formDefinition.value) {
      ElMessage.warning(t("system.base.config.message.form_unavailable"));
      return;
    }
    if ((await valueFormRef.value?.validate()) !== true) return;
    normalizeRuntimeConfigValue();
    formData.value = JSON.stringify(formValue.value);
  }
  saving.value = true;
  try {
    const submitData = JSON.parse(JSON.stringify(formData)) as BaseConfigForm;
    // 配置值统一密文提交，留空表示保留现有值。
    submitData.value = formData.value.trim() !== "" || submitData.type === BaseConfigType.BASE_CONFIG_TYPE_FILE
      ? await encryptSecret(formData.value)
      : undefined;
    submitData.name_i18ns = serializeDynamicI18ns(
      nameI18nValues.value,
      "base_config.name",
      submitData.id,
      submitData.name
    );
    submitData.value_i18ns =
      submitData.type === BaseConfigType.BASE_CONFIG_TYPE_TEXT || submitData.type === BaseConfigType.BASE_CONFIG_TYPE_RICH_TEXT
        ? serializeDynamicI18ns(
            valueI18nValues.value,
            "base_config.value",
            submitData.id,
            formData.value
          )
        : [];

    if (submitData.id) {
      await defBaseConfigService.UpdateBaseConfig({ base_config: submitData });
    } else {
      await defBaseConfigService.CreateBaseConfig({ base_config: submitData });
    }
    ElMessage.success(
      t(submitData.id ? "common.message.update_success" : "common.message.create_success", {
        resource: t("system.base.config.resource")
      })
    );
    handleCloseDialog();
    refreshTable();
  } finally {
    saving.value = false;
  }
}

/**
 * 刷新服务端配置缓存，使用防抖避免重复点击。
 */
const handleRefreshCache = useDebounceFn(() => {
  defBaseConfigService.RefreshBaseConfigCache({}).then(() => {
    ElMessage.success(t("common.message.refresh_success"));
  });
}, 1000);

/**
 * 在系统配置状态切换前先完成确认与接口调用，避免首屏渲染触发误操作。
 */
async function handleBeforeSetStatus(row: BaseConfig) {
  const nextStatus = row.status === Status.STATUS_ENABLE ? Status.STATUS_DISABLE : Status.STATUS_ENABLE;
  const text = t(nextStatus === Status.STATUS_ENABLE ? "common.status.enabled" : "common.status.disabled");
  const configName = row.name || row.key || `ID:${row.id}`;
  try {
    await ElMessageBox.confirm(
      t("common.dialog.status_change", {
        action: text,
        resource: t("system.base.config.resource"),
        field: t("system.base.config.field.name"),
        value: configName
      }),
      t("common.title.notice"),
      {
        confirmButtonText: t("common.action.confirm"),
        cancelButtonText: t("common.action.cancel"),
        type: "warning"
      }
    );
    await defBaseConfigService.SetBaseConfigStatus({ id: row.id, status: nextStatus });
    ElMessage.success(t("common.message.status_success", { action: text }));
    refreshTable();
    return true;
  } catch {
    return false;
  }
}

/**
 * 删除系统配置，兼容单项删除与多选删除。
 */
function handleDelete(selected?: number | string | Array<number | string> | BaseConfig | BaseConfig[]) {
  const configList = Array.isArray(selected)
    ? (selected.filter(item => typeof item === "object") as BaseConfig[])
    : selected && typeof selected === "object"
      ? [selected as BaseConfig]
      : [];
  const configIds = (
    configList.length
      ? configList.map(item => item.id)
      : normalizeSelectedIds(selected as number | string | Array<number | string>)
  ).join(",");
  if (!configIds) {
    ElMessage.warning(t("common.message.select_delete_item"));
    return;
  }

  const confirmMessage = configList.length
    ? configList.length === 1
      ? `${t("common.dialog.delete_single", { resource: t("system.base.config.resource") })}\n${t("common.dialog.resource_field", { field: t("system.base.config.field.name"), value: configList[0].name || configList[0].key || `ID:${configList[0].id}` })}`
      : t("common.dialog.delete_batch", { count: configList.length, unit: "", resource: t("system.base.config.resource") })
    : t("common.dialog.delete_selected", { resource: t("system.base.config.resource") });

  ElMessageBox.confirm(confirmMessage, t("common.title.warning"), {
    confirmButtonText: t("common.action.confirm"),
    cancelButtonText: t("common.action.cancel"),
    type: "warning"
  }).then(
    () => {
      defBaseConfigService.DeleteBaseConfig({ id: configIds }).then(() => {
        ElMessage.success(t("common.message.delete_success", { resource: t("system.base.config.resource") }));
        refreshTable();
      });
    },
    () => {
      ElMessage.info(t("common.dialog.cancel_delete", { resource: t("system.base.config.resource") }));
    }
  );
}
</script>

<style scoped lang="scss">
.config-form-value {
  width: 100%;
  min-width: 0;
  > p {
    margin: 0 0 16px;
    color: var(--el-text-color-secondary);
  }
}

.config-key-cell {
  cursor: pointer;
  border-bottom: 1px dashed var(--el-color-info);
}

.config-value-preview {
  display: inline-block;
  max-width: 380px;
  white-space: pre-wrap;
  word-break: break-word;
}

.config-json-preview {
  max-height: 360px;
  overflow: auto;
  margin: 0;
  font-family: var(--el-font-family-monospace);
}

.config-rich-text-preview {
  max-width: 520px;
  max-height: 360px;
  overflow: auto;
  line-height: 1.6;
  word-break: break-word;
}

.config-rich-text-preview :deep(p) {
  margin: 0 0 8px;
}

.config-rich-text-preview :deep(h1),
.config-rich-text-preview :deep(h2),
.config-rich-text-preview :deep(h3),
.config-rich-text-preview :deep(h4),
.config-rich-text-preview :deep(h5),
.config-rich-text-preview :deep(h6) {
  margin: 0 0 8px;
  line-height: 1.35;
}

.config-rich-text-preview :deep(ul),
.config-rich-text-preview :deep(ol) {
  margin: 0 0 8px;
  padding-left: 24px;
}

.config-rich-text-preview :deep(img) {
  max-width: 100%;
  height: auto;
}
@media (max-width: 767px) {
  :global(.system-config-dialog .el-col) {
    flex: 0 0 100%;
    max-width: 100%;
  }
  :global(.system-config-dialog .el-form-item) {
    flex-direction: column;
  }
  :global(.system-config-dialog .el-form-item__label) {
    justify-content: flex-start;
    width: auto !important;
  }
}
.config-editor-tabs :deep(.el-tabs__content) {
  max-height: calc(92dvh - 180px);
  overflow: auto;
  padding: 8px 12px 0 0;
}
.config-editor-tabs--plain :deep(.el-tabs__header) {
  display: none;
}
.config-editor-tabs--plain :deep(.el-tabs__content) {
  max-height: calc(92dvh - 132px);
}
.config-editor-tabs :deep(.el-form-item) {
  margin-bottom: 24px;
}
.config-editor-tabs :deep(.el-form-item__label) {
  height: auto;
  line-height: 1.6;
  white-space: normal;
}
.config-form-value :deep(.el-input-number) {
  width: 100%;
}
</style>

<template>
  <div class="table-box">
    <ProTable ref="proTable" row-key="id" :columns="columns" :header-actions="headerActions" :request-api="requestTable" />
    <FormDialog
      v-model="dialog.visible"
      ref="formDialogRef"
      :title="t(dialog.editing ? 'common.action.edit' : 'common.action.create')"
      width="min(1000px, calc(100vw - 32px))"
      :model="formData"
      :fields="formFields"
      :rules="rules"
      @confirm="handleSubmit"
      @close="handleClose"
    />
  </div>
</template>

<script setup lang="ts">
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { computed, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { Bell, Calendar, ChatDotRound, CircleCheckFilled, CirclePlus, CollectionTag, DataAnalysis, Delete, EditPen, InfoFilled, List, Lock, Message, Promotion, Setting, User, WarningFilled } from "@element-plus/icons-vue";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import FormDialog from "@liujitcn/kratos-admin-core/components/Dialog/FormDialog.vue";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import type { ProFormField, ProFormOption } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import { useAuthButtons } from "@liujitcn/kratos-admin-core/auth";
import { buildPageRequest, normalizeSelectedIds } from "@liujitcn/kratos-admin-core/table";
import { useTenantScope } from "@liujitcn/kratos-admin-core/tenant";
import { t } from "@liujitcn/kratos-admin-core";
import { encodeSecretFields } from "@liujitcn/kratos-admin-core/security";
import { defBaseMessageProviderService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_message_provider";
import type {
  BaseMessageProvider,
  BaseMessageProviderForm,
  PageBaseMessageProviderRequest
} from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_message_provider";
import { Status } from "@liujitcn/kratos-admin-system/rpc/common/v1/enum";

defineOptions({ name: "BaseMessageProvider", inheritAttrs: false });

interface ConfigItem {
  key: string;
  value: string;
}

interface FormState extends BaseMessageProviderForm {
  config_items: ConfigItem[];
}

const { BUTTONS } = useAuthButtons();
const { isDefaultTenant } = useTenantScope();
const proTable = ref<ProTableInstance>();
const formDialogRef = ref<InstanceType<typeof FormDialog>>();
const dialog = reactive({ visible: false, editing: false });
const formData = reactive<FormState>(defaultForm());

const iconOptions = [
  { label: "通知", value: "Bell", icon: Bell },
  { label: "日历", value: "Calendar", icon: Calendar },
  { label: "聊天", value: "ChatDotRound", icon: ChatDotRound },
  { label: "成功", value: "CircleCheckFilled", icon: CircleCheckFilled },
  { label: "信息", value: "InfoFilled", icon: InfoFilled },
  { label: "列表", value: "List", icon: List },
  { label: "锁定", value: "Lock", icon: Lock },
  { label: "消息", value: "Message", icon: Message },
  { label: "推广", value: "Promotion", icon: Promotion },
  { label: "设置", value: "Setting", icon: Setting },
  { label: "用户", value: "User", icon: User },
  { label: "警告", value: "WarningFilled", icon: WarningFilled },
  { label: "标签", value: "CollectionTag", icon: CollectionTag },
  { label: "分析", value: "DataAnalysis", icon: DataAnalysis }
];

const providerConfigSchema: Record<string, string[]> = {
  email: ["host", "port", "from", "tls_mode", "timeout_seconds"],
  sms: ["implementation", "region", "endpoint", "sdk_app_id", "sign_name", "timeout_seconds"],
  dingtalk: ["implementation", "agent_id", "base_url", "allow_http", "allow_private_network", "timeout_seconds"],
  feishu: ["implementation", "receive_id_type", "base_url", "allow_http", "timeout_seconds"],
  wechat: ["base_url", "timeout_seconds"],
  wechatwork: ["implementation", "agent_id", "base_url", "allow_http", "allow_private_network", "timeout_seconds"],
  webhook: ["url", "signature_header", "headers", "allow_http", "allow_private_network", "timeout_seconds"]
};

const providerOptions: ProFormOption[] = [
  { label: "邮件", value: "email" },
  { label: "短信", value: "sms" },
  { label: "钉钉", value: "dingtalk" },
  { label: "飞书", value: "feishu" },
  { label: "微信公众号", value: "wechat" },
  { label: "企业微信", value: "wechatwork" },
  { label: "Webhook", value: "webhook" }
];

const statusOptions = computed<ProFormOption[]>(() => [
  { label: t("common.status.enabled"), value: Status.STATUS_ENABLE },
  { label: t("common.status.disabled"), value: Status.STATUS_DISABLE }
]);

const rules = computed(() => ({
  provider: [{ required: true, message: t("system.base.message_provider.validation.provider"), trigger: "blur" }],
  name: [{ required: true, message: t("system.base.message_provider.validation.name"), trigger: "blur" }]
}));

const formFields = computed<ProFormField[]>(() => [
  { prop: "provider", label: t("system.base.message_provider.field.provider"), component: "select", options: providerOptions, props: { disabled: dialog.editing, filterable: true, onChange: handleProviderChange } },
  { prop: "name", label: t("system.base.message_provider.field.name"), component: "input", props: { maxlength: 50 } },
  { prop: "description", label: t("system.base.message_provider.field.description"), component: "input", colSpan: 24, props: { maxlength: 255 } },
  { prop: "icon", label: t("system.base.message_provider.field.icon"), component: "radio-group", options: iconOptions },
  { prop: "client_id", label: t("system.base.message_provider.field.client_id"), component: "input", props: { maxlength: 255, autocomplete: "off" } },
  { prop: "client_secret", label: t("system.base.message_provider.field.client_secret"), component: "input", secret: { resource: "base_message_provider", field: "client_secret", configuredProp: "secret_configured" }, props: { type: "password", showPassword: true, maxlength: 1024, autocomplete: "new-password", placeholder: dialog.editing ? t("system.base.message_provider.placeholder.keep_secret") : "" } },
  { prop: "config_items", label: t("system.base.message_provider.field.config"), component: "kv-list", props: { keyInputProps: { maxlength: 128, disabled: true } } },
  { prop: "sort", label: t("common.field.sort"), component: "input-number", props: { min: 0, precision: 0 } },
  { prop: "status", label: t("common.field.status"), component: "radio-group", options: statusOptions.value }
]);

const columns = computed<ColumnProps[]>(() => [
  { type: "selection", width: 55 },
  { prop: "name", label: t("system.base.message_provider.field.name"), minWidth: 150, search: { el: "input" } },
  { prop: "provider", label: t("system.base.message_provider.field.provider"), minWidth: 130, search: { el: "input" } },
  { prop: "secret_configured", label: t("system.base.message_provider.field.secret_configured"), width: 120, render: scope => (scope.row as BaseMessageProvider).secret_configured ? t("common.status.configured") : t("common.status.not_configured") },
  { prop: "sort", label: t("common.field.sort"), width: 80, align: "right" },
  { prop: "status", label: t("common.field.status"), width: 110, search: { el: "select", enum: statusOptions.value }, cellType: "status", statusProps: {
    activeValue: Status.STATUS_ENABLE, inactiveValue: Status.STATUS_DISABLE, activeText: t("common.status.enabled"), inactiveText: t("common.status.disabled"),
    disabled: () => !isDefaultTenant.value || !BUTTONS.value["base:message-provider:status"], beforeChange: scope => handleSetStatus(scope.row as BaseMessageProvider)
  } },
  { prop: "updated_at", cellType: "datetime", label: t("common.field.updated_at"), minWidth: 180, align: "center" },
  { prop: "operation", label: t("common.field.operation"), cellType: "actions", actions: [
    { label: t("common.action.edit"), link: true, icon: EditPen, hidden: () => !isDefaultTenant.value || !BUTTONS.value["base:message-provider:update"], onClick: scope => openDialog((scope.row as BaseMessageProvider).id) },
    { label: t("common.action.delete"), type: "danger", link: true, icon: Delete, hidden: () => !isDefaultTenant.value || !BUTTONS.value["base:message-provider:delete"], onClick: scope => handleDelete(scope.row as BaseMessageProvider) }
  ] }
]);

const headerActions = computed<HeaderActionProps[]>(() => [
  { label: t("common.action.create"), type: "primary", icon: CirclePlus, hidden: !isDefaultTenant.value || !BUTTONS.value["base:message-provider:create"], onClick: () => openDialog() },
  { label: t("common.action.delete"), type: "danger", icon: Delete, hidden: !isDefaultTenant.value || !BUTTONS.value["base:message-provider:delete"], disabled: scope => !scope.isSelected, onClick: scope => handleDelete(scope.selectedListIds as number[]) }
]);

/** 消息渠道表单默认值：默认停用，密钥置空表示编辑时不修改已有密钥。 */
function defaultForm(): FormState {
  return { id: 0, provider: "", name: "", description: "", icon: "", client_id: "", client_secret: undefined, secret_configured: false, config: {}, config_items: [], sort: 0, status: Status.STATUS_DISABLE };
}

/** 分页查询消息渠道列表，并映射为 ProTable 数据结构。 */
async function requestTable(params: Record<string, unknown>) {
  const data = await defBaseMessageProviderService.PageBaseMessageProvider(buildPageRequest<PageBaseMessageProviderRequest>(params as unknown as PageBaseMessageProviderRequest));
  return { data: { list: data.base_message_providers ?? [], total: data.total } };
}

/** 打开新增/编辑弹窗，编辑时加载详情并把 config 转为可编辑键值对。 */
async function openDialog(id?: number) {
  await formDialogRef.value?.open({
    load: () => (id ? defBaseMessageProviderService.GetBaseMessageProvider({ id }) : undefined),
    commit: data => { Object.assign(formData, defaultForm(), data ?? {}); dialog.editing = Boolean(id); formData.config_items = configToItems(formData.config, formData.provider); }
  });
}

/** 切换 Provider 时加载该渠道固定的扩展参数。 */
function handleProviderChange(provider: string) {
  if (!dialog.editing) formData.config_items = configToItems(formData.config, provider);
}

/** 校验并提交表单：键值对合并回 config、密钥字段公钥加密后，按 id 区分新增或更新。 */
async function handleSubmit() {
  if (!(await formDialogRef.value?.validate())) return;
  const config = configItemsToMap(formData.config_items);
  if (!config) return;
  const payload = JSON.parse(JSON.stringify(formData)) as BaseMessageProviderForm & { config_items?: ConfigItem[] };
  delete payload.config_items;
  payload.config = config;
  const form = await encodeSecretFields(formFields.value, payload) as BaseMessageProviderForm;
  if (form.id) await defBaseMessageProviderService.UpdateBaseMessageProvider({ base_message_provider: form });
  else await defBaseMessageProviderService.CreateBaseMessageProvider({ base_message_provider: form });
  ElMessage.success(t("common.message.operation_success"));
  dialog.visible = false;
  await proTable.value?.getTableList();
}

/** 兼容行删除与批量删除两种入参，确认后删除并刷新列表。 */
async function handleDelete(value: BaseMessageProvider | number | number[]) {
  const ids = (Array.isArray(value) ? value : typeof value === "object" ? [value.id] : normalizeSelectedIds(value)).join(",");
  if (!ids) return;
  try {
    await confirmAction(t("common.confirm.delete"));
  } catch {
    return;
  }
  await defBaseMessageProviderService.DeleteBaseMessageProvider({ id: ids });
  await proTable.value?.getTableList();
  ElMessage.success(t("common.message.operation_success"));
}

/** 状态开关切换前的确认流程，取消确认或切换失败时返回 false 阻止变更。 */
async function handleSetStatus(row: BaseMessageProvider) {
  const status = row.status === Status.STATUS_ENABLE ? Status.STATUS_DISABLE : Status.STATUS_ENABLE;
  try {
    await confirmAction(t("common.dialog.status_change", { action: t(status === Status.STATUS_ENABLE ? "common.status.enabled" : "common.status.disabled"), resource: t("system.base.message_provider.resource"), field: t("system.base.message_provider.field.name"), value: row.name }), {
      title: t("common.title.notice")
    });
    await defBaseMessageProviderService.SetBaseMessageProviderStatus({ id: row.id, status });
    return true;
  } catch { return false; }
}

/** 关闭弹窗并还原表单为默认值。 */
function handleClose() { Object.assign(formData, defaultForm()); formDialogRef.value?.resetFields(); }

/** 将 config 对象转为编辑用键值对列表，非字符串值先 JSON 序列化便于展示。 */
function configToItems(config: Record<string, any> | undefined, provider: string): ConfigItem[] {
  const values = config ?? {};
  const keys = providerConfigSchema[provider] ?? Object.keys(values);
  return [...new Set([...keys, ...Object.keys(values)])].map(key => ({ key, value: typeof values[key] === "string" ? values[key] : values[key] === undefined ? "" : JSON.stringify(values[key]) }));
}

/** 将编辑用键值对转回 config：键非空且不重复，值为空保留空串，能 JSON 解析则还原类型否则按原字符串。 */
function configItemsToMap(items: ConfigItem[]): Record<string, unknown> | undefined {
  const result: Record<string, unknown> = {};
  for (const item of items) {
    const key = item.key.trim();
    if (!key || Object.prototype.hasOwnProperty.call(result, key)) { ElMessage.error(t("system.base.message_provider.message.config_invalid")); return undefined; }
    const value = item.value.trim();
    if (!value) { result[key] = ""; continue; }
    try { result[key] = JSON.parse(value); } catch { result[key] = value; }
  }
  return result;
}
</script>

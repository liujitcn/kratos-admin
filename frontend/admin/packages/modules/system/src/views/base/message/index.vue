<template>
  <div class="table-box">
    <ProTable ref="proTable" row-key="id" :columns="columns" :header-actions="headerActions" :request-api="requestTable" />
    <FormDialog
      v-model="dialog.visible"
      ref="formDialogRef"
      :title="t(dialog.titleKey)"
      width="900px"
      destroy-on-close
      :model="formState"
      :fields="formFields"
      :rules="rules"
      @confirm="handleSubmit"
      @closed="handleClose"
    >
      <template #audiences>
        <div class="audiences-editor">
          <div v-for="(audience, index) in formState.audiences" :key="index" class="audience-row">
            <el-select v-model="audience.type" class="audience-type" @change="onAudienceTypeChange(audience)">
              <el-option
                v-for="option in audienceOptions"
                :key="String(option.value)"
                :label="option.label"
                :value="option.value"
              />
            </el-select>
            <el-select
              v-if="audience.type !== MessageAudienceType.MESSAGE_AUDIENCE_TYPE_TENANT"
              :model-value="targets[audience.type]?.some(item => item.value === audience.id) ? audience.id : undefined"
              filterable class="audience-id" @update:model-value="audience.id = $event"
            >
              <el-option v-for="item in targets[audience.type]" :key="String(item.value)" v-bind="item" />
            </el-select>
            <el-switch
              v-if="audience.type === MessageAudienceType.MESSAGE_AUDIENCE_TYPE_DEPT"
              v-model="audience.include_children"
            />
            <el-button v-if="formState.audiences.length > 1" link type="danger" @click="removeAudience(index)">
              <el-icon><Delete /></el-icon>
            </el-button>
          </div>
          <el-button link type="primary" @click="addAudience">
            <el-icon><CirclePlus /></el-icon>
            {{ t("common.action.create") }}
          </el-button>
        </div>
      </template>
    </FormDialog>
    <ProDrawer
      ref="contentDialogRef"
      v-model="content.visible"
      :title="resolvePersistedMessage(content.data?.base_message?.title) || t('system.base.message.content.title')"
      size="760px"
      append-to-body
      destroy-on-close
    >
      <el-skeleton v-if="content.loading" :rows="8" animated />
      <template v-else-if="content.data">
        <div class="message-content-meta">
          <span>{{ content.data.base_message?.category_name || "-" }}</span>
          <span>{{ formatDateTime(content.data.base_message?.created_at) }}</span>
        </div>
        <RichTextPreview
          v-if="content.data.form?.content_format === MessageContentFormat.MESSAGE_CONTENT_FORMAT_RICH_TEXT"
          class="message-content-body"
          :model-value="resolvePersistedMessage(content.data.form?.content ?? '')"
        />
        <pre v-else class="message-content-body">{{ resolvePersistedMessage(content.data.form?.content) }}</pre>
      </template>
    </ProDrawer>
    <ProDrawer
      ref="detailDialogRef"
      v-model="detail.visible"
      body-class="adaptive-dialog-column"
      :title="t('system.base.message.send_detail.title')"
      size="1200px"
      append-to-body
    >
      <template v-if="detail.data">
        <el-descriptions :column="2" border class="message-delivery-summary">
          <el-descriptions-item :label="t('system.base.message.field.title')">{{
            resolvePersistedMessage(detail.data.base_message?.title)
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.category')">{{
            detail.data.base_message?.category_name
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('common.field.status')">{{
            optionLabel(statusOptions, detail.data.base_message?.status)
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.sender')">{{
            detail.data.base_message?.sender_name === "系统"
              ? t("system.notification.sender.system")
              : resolvePersistedMessage(detail.data.base_message?.sender_name)
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.delivered_total')">{{
            detail.data.base_message?.delivered_total
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.recipient_total')">{{
            detail.data.base_message?.recipient_total
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.failed_total')">{{
            detail.data.base_message?.failed_total
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.published_at')">{{
            formatDateTime(detail.data.base_message?.published_at)
          }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.message.field.scheduled_at')">{{
            formatDateTime(detail.data.base_message?.scheduled_at)
          }}</el-descriptions-item>
        </el-descriptions>
        <el-table :data="detail.data.dispatches" class="message-delivery-table" height="100%" size="small">
          <el-table-column prop="audience_type" :label="t('system.base.message.field.audience_type')" width="120">
            <template #default="scope">{{ optionLabel(audienceOptions, scope.row.audience_type) }}</template>
          </el-table-column>
          <el-table-column prop="include_children" :label="t('system.base.message.field.include_children')" width="120">
            <template #default="scope">{{ scope.row.include_children ? t("common.value.yes") : t("common.value.no") }}</template>
          </el-table-column>
          <el-table-column prop="status" :label="t('common.field.status')" width="120">
            <template #default="scope">{{ optionLabel(dispatchStatusOptions, scope.row.status) }}</template>
          </el-table-column>
          <el-table-column prop="matched_total" :label="t('system.base.message.field.matched_total')" width="110" align="right" />
          <el-table-column prop="inserted_total" :label="t('system.base.message.field.inserted_total')" width="110" align="right" />
          <el-table-column prop="attempt_count" :label="t('system.base.message.field.attempt_count')" width="90" align="right" />
          <el-table-column
            prop="last_error"
            :label="t('system.base.message.field.last_error')"
            min-width="220"
            show-overflow-tooltip
          >
            <template #default="scope">{{ resolvePersistedMessage(scope.row.last_error) }}</template>
          </el-table-column>
          <el-table-column :label="t('common.field.operation')">
            <template #default="scope">
              <el-button
                v-if="scope.row.status === MessageDispatchStatus.MESSAGE_DISPATCH_STATUS_FAILED && BUTTONS['base:message:retry']"
                link
                type="primary"
                @click="retryDispatch(scope.row.id)"
              >
                {{ t("system.base.message.action.retry") }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </template>
    </ProDrawer>
  </div>
</template>

<script setup lang="ts">
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { formatDateTime } from "@liujitcn/kratos-admin-core/format";
import { computed, h, onMounted, reactive, ref, watch } from "vue";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import ProDrawer from "@liujitcn/kratos-admin-core/components/Dialog/ProDrawer.vue";
import FormDialog from "@liujitcn/kratos-admin-core/components/Dialog/FormDialog.vue";
import RichTextPreview from "@liujitcn/kratos-admin-core/components/RichTextPreview/index.vue";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import type { ProFormField, ProFormOption } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import { useAuthButtons } from "@liujitcn/kratos-admin-core/auth";
import { buildPageRequest, normalizeSelectedIds } from "@liujitcn/kratos-admin-core/table";
import { useTenantScope } from "@liujitcn/kratos-admin-core/tenant";
import { t } from "@liujitcn/kratos-admin-core";
import { resolvePersistedMessage } from "../../../utils/persisted-message";
import { defBaseUserService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_user";
import { defBaseRoleService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_role";
import { defBasePostService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_post";
import { defBaseDeptService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_dept";
import { defBaseMessageService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_message";
import { defBaseMessageCategoryService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_message_category";
import { BaseMessageCategoryInboxEnabled } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_message_category";
import type {
  BaseMessage,
  BaseMessageDetail,
  BaseMessageForm,
  BaseMessageAudienceForm,
  PageBaseMessageRequest
} from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_message";
import {
  MessageActionType,
  MessageAudienceType,
  MessageContentFormat,
  MessageDispatchStatus,
  MessagePriority,
  MessageStatus
} from "@liujitcn/kratos-admin-system/rpc/base/v1/notification";

defineOptions({ name: "BaseMessage", inheritAttrs: false });

/** 消息管理页面表单状态。 */
type MessageFormState = Omit<BaseMessageForm, "tenant_id" | "category_id"> & {
  /** 租户ID。 */
  tenant_id?: number;
  /** 消息分类ID。 */
  category_id?: number;
  /** 单项受众类型。 */
  audience_type: MessageAudienceType;
  /** 单项受众ID。 */
  audience_id: number;
  /** 是否包含子部门。 */
  include_children: boolean;
};

const { BUTTONS } = useAuthButtons();
const { isDefaultTenant, tenantColumns, tenantFormField, loadTenantOptions, toRequestTenantId } = useTenantScope();
const proTable = ref<ProTableInstance>();
const formDialogRef = ref<InstanceType<typeof FormDialog>>();
const contentDialogRef = ref<InstanceType<typeof ProDrawer>>();
const detailDialogRef = ref<InstanceType<typeof ProDrawer>>();
const categoryOptions = ref<ProFormOption[]>([]);
const dialog = reactive({ visible: false, titleKey: "common.action.create" });
const content = reactive<{ visible: boolean; loading: boolean; data?: BaseMessageDetail }>({ visible: false, loading: false });
const detail = reactive<{ visible: boolean; data?: BaseMessageDetail }>({ visible: false });
const formState = reactive<MessageFormState>(defaultForm());

const priorityOptions = computed<ProFormOption[]>(() => [
  { label: t("system.base.message.priority.normal"), value: MessagePriority.MESSAGE_PRIORITY_NORMAL },
  { label: t("system.base.message.priority.important"), value: MessagePriority.MESSAGE_PRIORITY_IMPORTANT },
  { label: t("system.base.message.priority.urgent"), value: MessagePriority.MESSAGE_PRIORITY_URGENT }
]);
const actionTypeOptions = computed<ProFormOption[]>(() => [
  { label: t("system.base.message.action_type.none"), value: MessageActionType.MESSAGE_ACTION_TYPE_UNSPECIFIED },
  { label: t("system.base.message.action_type.view_key"), value: MessageActionType.MESSAGE_ACTION_TYPE_VIEW_KEY }
]);
const audienceOptions = computed<ProFormOption[]>(() => [
  { label: t("system.base.message.audience.tenant"), value: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_TENANT },
  { label: t("system.base.message.audience.user"), value: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_USER },
  { label: t("system.base.message.audience.role"), value: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_ROLE },
  { label: t("system.base.message.audience.dept"), value: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_DEPT },
  { label: t("system.base.message.audience.post"), value: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_POST }
]);
const statusOptions = computed<ProFormOption[]>(() => [
  { label: t("system.base.message.status.draft"), value: MessageStatus.MESSAGE_STATUS_DRAFT },
  { label: t("system.base.message.status.scheduled"), value: MessageStatus.MESSAGE_STATUS_SCHEDULED },
  { label: t("system.base.message.status.publishing"), value: MessageStatus.MESSAGE_STATUS_PUBLISHING },
  { label: t("system.base.message.status.published"), value: MessageStatus.MESSAGE_STATUS_PUBLISHED },
  { label: t("system.base.message.status.revoked"), value: MessageStatus.MESSAGE_STATUS_REVOKED }
]);
const dispatchStatusOptions = computed<ProFormOption[]>(() => [
  { label: t("system.base.message.dispatch_status.pending"), value: MessageDispatchStatus.MESSAGE_DISPATCH_STATUS_PENDING },
  { label: t("system.base.message.dispatch_status.running"), value: MessageDispatchStatus.MESSAGE_DISPATCH_STATUS_RUNNING },
  { label: t("system.base.message.dispatch_status.succeeded"), value: MessageDispatchStatus.MESSAGE_DISPATCH_STATUS_SUCCEEDED },
  { label: t("system.base.message.dispatch_status.failed"), value: MessageDispatchStatus.MESSAGE_DISPATCH_STATUS_FAILED },
  { label: t("system.base.message.dispatch_status.cancelled"), value: MessageDispatchStatus.MESSAGE_DISPATCH_STATUS_CANCELLED }
]);
onMounted(() => {
  void loadCategoryOptions();
  void loadTenantOptions();
});
watch(
  () => formState.action_type,
  value => {
    if (value === MessageActionType.MESSAGE_ACTION_TYPE_UNSPECIFIED) formState.action_target = "";
  }
);

const targets = ref<Record<number, ProFormOption[]>>({});
/** 按租户和所选受众类型查询，部门选项保留完整路径以区分同名部门。 */
function flattenTargets(options: ProFormOption[], prefix = ""): ProFormOption[] {
  return options.flatMap(item => {
    const label = prefix + item.label;
    return [{ value: item.value, label, disabled: item.disabled }, ...flattenTargets(item.children ?? [], `${label} / `)];
  });
}
watch(() => [dialog.visible, formState.tenant_id, ...formState.audiences.map(row => row.type)], async (_, previous, onCleanup) => {
  if (!dialog.visible || previous?.[1] !== formState.tenant_id) targets.value = {};
  if (!dialog.visible || (isDefaultTenant.value && !formState.tenant_id)) return;
  const tenant_id = toRequestTenantId(formState.tenant_id);
  const kinds = new Set(formState.audiences.map(row => row.type));
  let cancelled = false;
  onCleanup(() => { cancelled = true; });
  await Promise.allSettled([...kinds].map(async type => {
    if (type === MessageAudienceType.MESSAGE_AUDIENCE_TYPE_TENANT || targets.value[type]) return;
    const result = type === MessageAudienceType.MESSAGE_AUDIENCE_TYPE_USER ? await defBaseUserService.OptionBaseUser({ keyword: "", tenant_id })
      : type === MessageAudienceType.MESSAGE_AUDIENCE_TYPE_ROLE ? await defBaseRoleService.OptionBaseRole({ tenant_id })
      : type === MessageAudienceType.MESSAGE_AUDIENCE_TYPE_POST ? await defBasePostService.OptionBasePost({ tenant_id })
      : await defBaseDeptService.OptionBaseDept({ tenant_id });
    if (!cancelled) targets.value[type] = flattenTargets((result.list ?? []) as ProFormOption[]).filter(item => item.label);
  }));
});

/** 每条指定受众都需要有效的选择。 */
function validateAudiences(_rule: unknown, value: unknown, callback: (error?: Error) => void) {
  const audiences = Array.isArray(value) ? (value as BaseMessageAudienceForm[]) : [];
  const hasValidAudience = audiences.length && audiences.every(
    audience => audience.type === MessageAudienceType.MESSAGE_AUDIENCE_TYPE_TENANT || Number(audience.id) > 0
  );
  if (hasValidAudience) {
    callback();
    return;
  }
  callback(new Error(t("common.validation.required_select", { field: t("system.base.message.field.audience_type") })));
}

const rules = computed(() => ({
  tenant_id: isDefaultTenant.value
    ? [
        {
          required: true,
          message: t("common.validation.required_select", { field: t("common.field.tenant") }),
          trigger: "change"
        }
      ]
    : [],
  category_id: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("system.base.message.field.category") }),
      trigger: "change"
    }
  ],
  title: [
    {
      required: true,
      message: t("common.validation.required_input", { field: t("system.base.message.field.title") }),
      trigger: "blur"
    }
  ],
  content: [
    {
      required: true,
      message: t("common.validation.required_input", { field: t("system.base.message.field.content") }),
      trigger: "blur"
    }
  ],
  audiences: [{ validator: validateAudiences, trigger: "change" }]
}));

const formFields = computed<ProFormField[]>(() => [
  {
    ...tenantFormField({
      label: t("common.field.tenant"),
      disabledOnEdit: true,
      props: { placeholder: t("system.base.message.placeholder.tenant"), onChange: () => { formState.audiences = [defaultAudience()]; } }
    }),
    labelTooltip: t("system.base.message.tooltip.tenant")
  },
  {
    prop: "category_id",
    label: t("system.base.message.field.category"),
    labelTooltip: t("system.base.message.tooltip.category"),
    component: "select",
    options: categoryOptions.value,
    props: { filterable: true, placeholder: t("system.base.message.placeholder.category") }
  },
  {
    prop: "title",
    label: t("system.base.message.field.title"),
    labelTooltip: t("system.base.message.tooltip.title"),
    component: "input",
    props: { maxlength: 200, showWordLimit: true, placeholder: t("system.base.message.placeholder.title") },
    colSpan: 24
  },
  {
    prop: "content",
    label: t("system.base.message.field.content"),
    labelTooltip: t("system.base.message.tooltip.content"),
    component: "rich-text",
    props: {
      height: "320px",
      uploadType: "message",
      editorConfig: { placeholder: t("system.base.message.placeholder.content") }
    },
    colSpan: 24
  },
  {
    prop: "priority",
    label: t("system.base.message.field.priority"),
    labelTooltip: t("system.base.message.tooltip.priority"),
    component: "select",
    options: priorityOptions.value
  },
  {
    prop: "audiences",
    label: t("system.base.message.field.audience_type"),
    labelTooltip: t("system.base.message.tooltip.audience_type"),
    component: "slot",
    slotName: "audiences",
    colSpan: 24,
    rules: [{ validator: validateAudiences, trigger: "change" }]
  },
  {
    prop: "action_type",
    label: t("system.base.message.field.action_type"),
    labelTooltip: t("system.base.message.tooltip.action_type"),
    component: "select",
    options: actionTypeOptions.value
  },
  {
    prop: "action_target",
    label: t("system.base.message.field.action_target"),
    labelTooltip: t("system.base.message.tooltip.action_target"),
    component: "input",
    visible: () => formState.action_type === MessageActionType.MESSAGE_ACTION_TYPE_VIEW_KEY,
    props: { placeholder: t("system.base.message.placeholder.action_target") },
    colSpan: 24
  },
  {
    prop: "scheduled_at",
    label: t("system.base.message.field.scheduled_at"),
    component: "date-picker",
    props: {
      type: "datetime",
      valueFormat: "YYYY-MM-DD HH:mm:ss",
      placeholder: t("system.base.message.placeholder.scheduled_at")
    }
  },
  {
    prop: "expires_at",
    label: t("system.base.message.field.expires_at"),
    component: "date-picker",
    props: { type: "datetime", valueFormat: "YYYY-MM-DD HH:mm:ss", placeholder: t("system.base.message.placeholder.expires_at") }
  }
]);

const columns = computed<ColumnProps[]>(() => [
  { type: "selection", width: 55 },
  ...tenantColumns({ label: t("common.field.tenant"), minWidth: 120 }),
  {
    prop: "title",
    label: t("system.base.message.field.title"),
    minWidth: 220,
    search: { el: "input" },
    render: scope => {
      const row = scope.row as BaseMessage;
      return h(
        "a",
        {
          href: "#",
          title: resolvePersistedMessage(row.title),
          style: {
            display: "block",
            maxWidth: "100%",
            overflow: "hidden",
            color: "var(--el-color-primary)",
            textDecoration: "none",
            textOverflow: "ellipsis",
            whiteSpace: "nowrap"
          },
          onClick: (event: MouseEvent) => {
            event.preventDefault();
            void openContent(row.id);
          }
        },
        resolvePersistedMessage(row.title)
      );
    }
  },
  {
    prop: "category_name",
    label: t("system.base.message.field.category"),
    minWidth: 130,
    search: { el: "select", key: "category_id", enum: categoryOptions.value }
  },
  {
    prop: "priority",
    label: t("system.base.message.field.priority"),
    width: 100,
    render: scope => optionLabel(priorityOptions.value, (scope.row as BaseMessage).priority)
  },
  {
    prop: "status",
    label: t("common.field.status"),
    width: 110,
    search: { el: "select", enum: statusOptions.value },
    render: scope => optionLabel(statusOptions.value, (scope.row as BaseMessage).status)
  },
  { prop: "delivered_total", label: t("system.base.message.field.delivered_total"), width: 100, align: "right" },
  { prop: "created_at", cellType: "datetime", align: "center", label: t("common.field.created_at"), minWidth: 180 },
  {
    prop: "operation",
    label: t("common.field.operation"),
    className: "message-operation-column",
    cellType: "actions",
    actions: [
      {
        label: t("common.action.edit"),
        link: true,
        icon: EditPen,
        hidden: scope =>
          !BUTTONS.value["base:message:update"] || (scope.row as BaseMessage).status !== MessageStatus.MESSAGE_STATUS_DRAFT,
        onClick: scope => openDialog((scope.row as BaseMessage).id)
      },
      {
        label: t("system.base.message.send_detail.action"),
        link: true,
        icon: View,
        onClick: scope => openDetail((scope.row as BaseMessage).id)
      },
      {
        label: t("system.base.message.action.publish"),
        type: "primary",
        link: true,
        icon: Promotion,
        hidden: scope =>
          !BUTTONS.value["base:message:publish"] || (scope.row as BaseMessage).status !== MessageStatus.MESSAGE_STATUS_DRAFT,
        onClick: scope => publishMessage(scope.row as BaseMessage)
      },
      {
        label: t("system.base.message.action.cancel_schedule"),
        link: true,
        icon: RefreshRight,
        hidden: scope =>
          !BUTTONS.value["base:message:schedule"] || (scope.row as BaseMessage).status !== MessageStatus.MESSAGE_STATUS_SCHEDULED,
        onClick: scope => cancelSchedule(scope.row as BaseMessage)
      },
      {
        label: t("system.base.message.action.revoke"),
        type: "danger",
        link: true,
        icon: SwitchButton,
        hidden: scope =>
          !BUTTONS.value["base:message:revoke"] ||
          ![MessageStatus.MESSAGE_STATUS_PUBLISHING, MessageStatus.MESSAGE_STATUS_PUBLISHED].includes(
            (scope.row as BaseMessage).status
          ),
        onClick: scope => revokeMessage(scope.row as BaseMessage)
      },
      {
        label: t("common.action.delete"),
        type: "danger",
        link: true,
        icon: Delete,
        hidden: scope =>
          !BUTTONS.value["base:message:delete"] || (scope.row as BaseMessage).status !== MessageStatus.MESSAGE_STATUS_DRAFT,
        onClick: scope => handleDelete(scope.row as BaseMessage)
      }
    ]
  }
]);

const headerActions = computed<HeaderActionProps[]>(() => [
  {
    label: t("common.action.create"),
    type: "primary",
    icon: CirclePlus,
    hidden: !BUTTONS.value["base:message:create"],
    onClick: () => openDialog()
  },
  {
    label: t("common.action.delete"),
    type: "danger",
    icon: Delete,
    hidden: !BUTTONS.value["base:message:delete"],
    disabled: scope => !scope.isSelected,
    onClick: scope => handleDelete(scope.selectedListIds as number[])
  }
]);

/** 创建默认消息表单。 */
function defaultForm(): MessageFormState {
  return {
    id: 0,
    tenant_id: undefined,
    category_id: undefined,
    title: "",
    content: "",
    content_format: MessageContentFormat.MESSAGE_CONTENT_FORMAT_RICH_TEXT,
    priority: MessagePriority.MESSAGE_PRIORITY_NORMAL,
    action_type: MessageActionType.MESSAGE_ACTION_TYPE_UNSPECIFIED,
    action_target: "",
    action_params: "",
    scheduled_at: "",
    expires_at: "",
    audiences: [defaultAudience()],
    version: 1,
    audience_type: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_TENANT,
    audience_id: 0,
    include_children: false
  };
}

/** 创建默认受众行。 */
function defaultAudience(): BaseMessageAudienceForm {
  return { type: MessageAudienceType.MESSAGE_AUDIENCE_TYPE_TENANT, id: 0, include_children: false };
}

/** 添加一条消息受众。 */
function addAudience() {
  formState.audiences.push(defaultAudience());
}

/** 删除一条消息受众。 */
function removeAudience(index: number) {
  if (formState.audiences.length > 1) formState.audiences.splice(index, 1);
}

/** 切换受众类型时清理不适用的字段。 */
function onAudienceTypeChange(audience: BaseMessageAudienceForm) {
  audience.id = 0;
  if (audience.type !== MessageAudienceType.MESSAGE_AUDIENCE_TYPE_DEPT) audience.include_children = false;
}

/** 请求消息表格数据。 */
async function requestTable(params: Record<string, unknown>) {
  const data = await defBaseMessageService.PageBaseMessage(
    buildPageRequest<PageBaseMessageRequest>({
      ...params,
      tenant_id: toRequestTenantId(params.tenant_id)
    } as unknown as PageBaseMessageRequest)
  );
  return { data: { list: data.base_messages ?? [], total: data.total } };
}

/** 加载消息分类选项。 */
async function loadCategoryOptions() {
  categoryOptions.value = await requestCategoryOptions();
}

/** 请求消息分类选项。 */
async function requestCategoryOptions() {
  const result = await defBaseMessageCategoryService.OptionBaseMessageCategory({ inbox_enabled: BaseMessageCategoryInboxEnabled.BASE_MESSAGE_CATEGORY_INBOX_ENABLED_ENABLE });
  return result.list.map(item => ({ label: item.label, value: item.value, disabled: item.disabled }));
}

/** 打开消息草稿表单。 */
async function openDialog(id?: number) {
  await formDialogRef.value?.open({
    load: async () => {
      await loadTenantOptions();
      const [detail, categories] = await Promise.all([
        id ? defBaseMessageService.GetBaseMessage({ id }) : Promise.resolve(undefined),
        requestCategoryOptions()
      ]);
      return { detail, categories };
    },
    commit: ({ detail, categories }) => {
      Object.assign(formState, defaultForm());
      dialog.titleKey = id ? "common.action.edit" : "common.action.create";
      categoryOptions.value = categories;
      if (detail) {
        Object.assign(formState, detail.form);
        formState.audiences = detail.form?.audiences?.map(item => ({ ...item })) ?? [defaultAudience()];
      }
    }
  });
}

/** 提交消息草稿。 */
async function handleSubmit() {
  const valid = await formDialogRef.value?.validate();
  if (!valid) return;
  const audiences = formState.audiences.length > 0 ? formState.audiences.map(item => ({ ...item })) : [defaultAudience()];
  const payload: BaseMessageForm = {
    ...formState,
    tenant_id: formState.tenant_id ?? 0,
    category_id: formState.category_id ?? 0,
    content_format: MessageContentFormat.MESSAGE_CONTENT_FORMAT_RICH_TEXT,
    audiences
  };
  if (payload.id) await defBaseMessageService.UpdateBaseMessage({ base_message: payload });
  else await defBaseMessageService.CreateBaseMessage({ base_message: payload });
  ElMessage.success(t("common.message.operation_success"));
  dialog.visible = false;
  proTable.value?.getTableList();
}

/** 打开发送详情并加载投递进度。 */
async function openDetail(id: number) {
  await detailDialogRef.value?.open({
    load: () => defBaseMessageService.GetBaseMessage({ id }),
    commit: data => {
      detail.data = data;
    }
  });
}

/** 打开消息正文并单独展示内容。 */
async function openContent(id: number) {
  try {
    await contentDialogRef.value?.open({
      load: () => defBaseMessageService.GetBaseMessage({ id }),
      commit: data => {
        content.data = data;
        content.loading = false;
      }
    });
  } catch {
    content.loading = false;
    contentDialogRef.value?.close();
  }
}

/** 重试失败的消息投递任务并刷新详情。 */
async function retryDispatch(id: number) {
  await defBaseMessageService.RetryBaseMessageDispatch({ id });
  if (detail.data?.base_message?.id)
    detail.data = await defBaseMessageService.GetBaseMessage({ id: detail.data.base_message.id });
  ElMessage.success(t("common.message.operation_success"));
}

/** 删除草稿消息。 */
async function handleDelete(value: BaseMessage | BaseMessage[] | number | number[]) {
  const idList = Array.isArray(value)
    ? value.map(item => (typeof item === "object" ? item.id : item))
    : typeof value === "object"
      ? [value.id]
      : normalizeSelectedIds(value);
  const ids = idList.filter(item => item !== undefined && item !== null && item !== "");
  if (!ids.length) {
    ElMessage.warning(t("common.message.select_delete_item"));
    return;
  }
  await confirmAction(t("common.confirm.delete"));
  await defBaseMessageService.DeleteBaseMessage({ id: ids.join(",") });
  ElMessage.success(t("common.message.operation_success"));
  proTable.value?.getTableList();
}

/** 发布消息。 */
async function publishMessage(row: BaseMessage) {
  await confirmAction(t("system.base.message.confirm.publish"));
  await defBaseMessageService.PublishBaseMessage({ id: row.id });
  proTable.value?.getTableList();
}

/** 取消定时发布。 */
async function cancelSchedule(row: BaseMessage) {
  await defBaseMessageService.CancelBaseMessageSchedule({ id: row.id });
  proTable.value?.getTableList();
}

/** 撤回消息。 */
async function revokeMessage(row: BaseMessage) {
  await confirmAction(t("system.base.message.confirm.revoke"));
  await defBaseMessageService.RevokeBaseMessage({ id: row.id });
  proTable.value?.getTableList();
}

/** 关闭消息表单。 */
function handleClose() {
  Object.assign(formState, defaultForm());
  formDialogRef.value?.resetFields();
}

/** 查询选项显示名称。 */
function optionLabel(options: ProFormOption[], value: unknown) {
  return options.find(item => item.value === value)?.label ?? "";
}
</script>

<style scoped>
.message-delivery-summary {
  flex-shrink: 0;
  overflow-wrap: anywhere;
}
.message-delivery-table {
  flex: 1;
  min-height: 160px;
  margin-top: 16px;
}
.audiences-editor {
  width: 100%;
}

.audience-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}

.audience-type {
  width: 180px;
}

.audience-id {
  width: 160px;
}

.message-content-meta {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.message-content-body {
  max-height: 60vh;
  margin: 0;
  overflow: auto;
  padding: 12px;
  border: 1px solid var(--el-border-color-lighter);
  color: var(--el-text-color-primary);
  overflow-wrap: anywhere;
}

pre.message-content-body {
  white-space: pre-wrap;
}
</style>

<template>
  <div class="table-box">
    <ProTable ref="proTable" row-key="id" :columns="columns" :header-actions="headerActions" :request-api="requestTable" />

    <FormDialog
      v-model="dialog.visible"
      ref="formDialogRef"
      :title="t(dialog.editing ? 'common.action.edit' : 'common.action.create')"
      width="min(1400px, calc(100vw - 32px))"
      top="3vh"
      :model="formData"
      :fields="formFields"
      :rules="rules"
      @confirm="handleSubmit"
      @close="handleClose"
    >
      <template #displayContent>
        <MarkdownEditor
          v-model="formData.display_content"
          :is-dark="globalStore.isDark"
          :max-length="2000"
          height="440px"
          :placeholder="t('system.ai.memory.placeholder.display_content')"
        />
      </template>
      <template #jsonContent>
        <CodeEditor v-model="formData.content_json" language="json" height="400px" />
      </template>
    </FormDialog>

    <el-drawer v-model="audit.visible" :title="t('system.ai.memory.audit.title')" size="min(720px, 100vw)">
      <el-skeleton v-if="audit.loading" :rows="6" animated />
      <el-empty v-else-if="audit.rows.length === 0" :description="t('system.ai.memory.audit.empty')" />
      <el-timeline v-else>
        <el-timeline-item v-for="item in audit.rows" :key="item.id" :timestamp="formatDate(item.created_at)">
          <div class="audit-title">{{ auditActionLabel(item.action) }}</div>
          <div v-if="item.reason" class="audit-reason">{{ item.reason }}</div>
          <section v-if="item.before_json" class="audit-content-block">
            <div class="audit-content-label">{{ t("system.ai.memory.audit.before") }}</div>
            <AiMarkdown :content="auditContent(item.before_json)" />
          </section>
          <section v-if="item.after_json" class="audit-content-block">
            <div class="audit-content-label">{{ t("system.ai.memory.audit.after") }}</div>
            <AiMarkdown :content="auditContent(item.after_json)" />
          </section>
          <div v-if="item.source_session_id" class="audit-source-actions">
            <el-button link type="primary" @click="openSourceSession(item.source_session_id)">
              {{ t("system.ai.memory.audit.source_session") }}
            </el-button>
            <el-button
              v-if="item.source_message_id"
              link
              type="primary"
              @click="openSourceSession(item.source_session_id, item.source_message_id)"
            >
              {{ t("system.ai.memory.audit.source_message") }}
            </el-button>
          </div>
        </el-timeline-item>
      </el-timeline>
    </el-drawer>

    <el-drawer v-model="jobs.visible" :title="t('system.ai.memory.job.title')" size="min(960px, 100vw)">
      <el-table v-loading="jobs.loading" :data="jobs.rows" border>
        <el-table-column prop="created_at" :label="t('common.field.created_at')" min-width="180">
          <template #default="{ row }">{{ formatDate(row.created_at) || "-" }}</template>
        </el-table-column>
        <el-table-column prop="updated_at" :label="t('common.field.updated_at')" min-width="180">
          <template #default="{ row }">{{ formatDate(row.updated_at) || "-" }}</template>
        </el-table-column>
        <el-table-column prop="attempts" :label="t('system.ai.memory.job.attempts')" width="100" />
        <el-table-column prop="last_error" :label="t('system.ai.memory.job.error')" min-width="260" show-overflow-tooltip />
        <el-table-column :label="t('common.field.operation')" width="120" fixed="right">
          <template #default="scope">
            <el-button link type="primary" @click="retryJob(scope.row as AiMemoryJob)">
              {{ t('system.ai.memory.job.retry') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-if="!jobs.loading && jobs.rows.length === 0" :description="t('system.ai.memory.job.empty')" />
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { CirclePlus, Delete, EditPen, Check, Close, Clock, DeleteFilled, Refresh } from "@element-plus/icons-vue";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import FormDialog from "@liujitcn/kratos-admin-core/components/Dialog/FormDialog.vue";
import MarkdownEditor from "@liujitcn/kratos-admin-core/components/MarkdownEditor/index.vue";
import CodeEditor from "@liujitcn/kratos-admin-core/components/CodeEditor/index.vue";
import AiMarkdown from "../chat/components/AiMarkdown.vue";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import type { ProFormField, ProFormOption } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { buildPageRequest } from "@liujitcn/kratos-admin-core/table";
import { useAuthStore, useConfigStore, useGlobalStore, useUserStore } from "@liujitcn/kratos-admin-core/stores/runtime";
import { navigateTo } from "@liujitcn/kratos-admin-core/navigation";
import { t } from "@liujitcn/kratos-admin-core";
import { defAiMemoryService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_memory";
import { defBaseTenantProjectService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_tenant_project";
import {
  AiMemoryScopeType,
  AiMemoryStatus,
  AiMemoryType,
  AiMemoryDecision,
  AiMemoryAuditAction,
  AiMemoryJobStatus,
  type AiMemory,
  type AiMemoryAudit,
  type AiMemoryJob,
  type CreateAiMemoryRequest,
  type PageAiMemoryRequest,
  type UpdateAiMemoryRequest
} from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_memory";
import { resolveAiAssistantPath } from "@liujitcn/kratos-admin-system/components/ai/assistant-entry";

defineOptions({ name: "AiMemory", inheritAttrs: false });

const emit = defineEmits<{
  /** 记忆列表加载完成后同步当前可见记忆数量。 */
  total: [value: number];
}>();
const router = useRouter();
const authStore = useAuthStore();
const configStore = useConfigStore();
const aiAssistantPath = computed(() =>
  resolveAiAssistantPath(authStore.flatMenuListGet, configStore.aiAssistantPath, configStore.aiEnabled)
);

interface MemoryForm extends Omit<CreateAiMemoryRequest, "expires_at"> {
  id: string;
  version: number;
  expires_at?: string;
}

const proTable = ref<ProTableInstance>();
const formDialogRef = ref<InstanceType<typeof FormDialog>>();
const globalStore = useGlobalStore();
const userStore = useUserStore();
const dialog = reactive({ visible: false, editing: false });
const formData = reactive<MemoryForm>(defaultForm());
const projectOptions = ref<ProFormOption[]>([]);
const audit = reactive<{ visible: boolean; loading: boolean; rows: AiMemoryAudit[] }>({
  visible: false,
  loading: false,
  rows: []
});
const jobs = reactive<{ visible: boolean; loading: boolean; rows: AiMemoryJob[] }>({ visible: false, loading: false, rows: [] });

const typeOptions = computed<ProFormOption[]>(() => [
  { label: t("system.ai.memory.type.preference"), value: AiMemoryType.AI_MEMORY_TYPE_PREFERENCE },
  { label: t("system.ai.memory.type.fact"), value: AiMemoryType.AI_MEMORY_TYPE_FACT },
  { label: t("system.ai.memory.type.project_context"), value: AiMemoryType.AI_MEMORY_TYPE_PROJECT_CONTEXT },
  { label: t("system.ai.memory.type.rule"), value: AiMemoryType.AI_MEMORY_TYPE_RULE }
]);

const scopeOptions = computed<ProFormOption[]>(() => [
  { label: t("system.ai.memory.scope.user"), value: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER },
  { label: t("system.ai.memory.scope.project"), value: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT },
  { label: t("system.ai.memory.scope.tenant"), value: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_TENANT }
]);

const statusOptions = computed<ProFormOption[]>(() => [
  { label: t("system.ai.memory.status.candidate"), value: AiMemoryStatus.AI_MEMORY_STATUS_CANDIDATE },
  { label: t("system.ai.memory.status.active"), value: AiMemoryStatus.AI_MEMORY_STATUS_ACTIVE },
  { label: t("system.ai.memory.status.rejected"), value: AiMemoryStatus.AI_MEMORY_STATUS_REJECTED },
  { label: t("system.ai.memory.status.superseded"), value: AiMemoryStatus.AI_MEMORY_STATUS_SUPERSEDED },
  { label: t("system.ai.memory.status.expired"), value: AiMemoryStatus.AI_MEMORY_STATUS_EXPIRED }
]);

const rules = computed(() => ({
  memory_key: [{ required: true, message: t("system.ai.memory.validation.memory_key"), trigger: "blur" }],
  display_content: [{ required: true, message: t("system.ai.memory.validation.display_content"), trigger: "blur" }],
  content_json: [
    { required: true, message: t("system.ai.memory.validation.content_json"), trigger: "blur" },
    {
      validator: (_rule: unknown, value: string, callback: (error?: Error) => void) => {
        try {
          const parsed = JSON.parse(value);
          if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
            callback(new Error(t("system.ai.memory.validation.content_json_object")));
            return;
          }
          callback();
        } catch {
          callback(new Error(t("system.ai.memory.validation.content_json_invalid")));
        }
      },
      trigger: "blur"
    }
  ]
}));

const formFields = computed<ProFormField[]>(() => [
  {
    prop: "scope_type",
    label: t("system.ai.memory.field.scope_type"),
    component: "select",
    options: scopeOptions.value,
    colSpan: formData.scope_type === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT ? 12 : 24,
    props: { disabled: dialog.editing }
  },
  {
    prop: "scope_id",
    label: t("system.ai.memory.field.scope_id"),
    component: formData.scope_type === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT ? "select" : "input",
    options: projectOptions.value,
    colSpan: 12,
    visible: () => formData.scope_type === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT,
    props: {
      disabled: dialog.editing || formData.scope_type !== AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT,
      placeholder:
        formData.scope_type === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT
          ? t("system.ai.memory.placeholder.scope_project")
          : t("system.ai.memory.placeholder.scope_auto")
    }
  },
  {
    prop: "memory_type",
    label: t("system.ai.memory.field.memory_type"),
    component: "select",
    options: typeOptions.value,
    colSpan: 12,
    props: { disabled: dialog.editing }
  },
  {
    prop: "memory_key",
    label: t("system.ai.memory.field.memory_key"),
    component: "input",
    colSpan: 12,
    props: { disabled: dialog.editing, maxlength: 128 }
  },
  {
    prop: "display_content",
    label: t("system.ai.memory.field.display_content"),
    component: "slot",
    slotName: "displayContent",
    colSpan: 24
  },
  {
    prop: "content_json",
    label: t("system.ai.memory.field.content_json"),
    component: "slot",
    slotName: "jsonContent",
    colSpan: 24
  },
  {
    prop: "importance",
    label: t("system.ai.memory.field.importance"),
    component: "input-number",
    colSpan: 12,
    props: { min: 0, max: 100, precision: 0 }
  },
  {
    prop: "expires_at",
    label: t("system.ai.memory.field.expires_at"),
    component: "date-picker",
    colSpan: 12,
    props: { type: "datetime", valueFormat: "x", clearable: true }
  }
]);

const columns = computed<ColumnProps[]>(() => [
  { prop: "display_content", label: t("system.ai.memory.field.display_content"), minWidth: 260, search: { el: "input" } },
  { prop: "memory_key", label: t("system.ai.memory.field.memory_key"), minWidth: 160 },
  {
    prop: "memory_type",
    label: t("system.ai.memory.field.memory_type"),
    width: 130,
    render: scope => typeLabel((scope.row as AiMemory).memory_type)
  },
  {
    prop: "scope_type",
    label: t("system.ai.memory.field.scope_type"),
    width: 110,
    render: scope => scopeLabel((scope.row as AiMemory).scope_type)
  },
  {
    prop: "status",
    label: t("common.field.status"),
    width: 110,
    search: { el: "select", enum: statusOptions.value },
    render: scope => statusLabel((scope.row as AiMemory).status)
  },
  {
    prop: "confidence",
    label: t("system.ai.memory.field.confidence"),
    width: 110,
    render: scope => `${Math.round((scope.row as AiMemory).confidence * 100)}%`
  },
  { prop: "importance", label: t("system.ai.memory.field.importance"), width: 100 },
  {
    prop: "updated_at",
    label: t("common.field.updated_at"),
    minWidth: 180,
    render: scope => formatDate((scope.row as AiMemory).updated_at) || "-"
  },
  {
    prop: "operation",
    label: t("common.field.operation"),
    cellType: "actions",
    actions: [
      {
        label: t("system.ai.memory.action.confirm"),
        link: true,
        icon: Check,
        hidden: scope => (scope.row as AiMemory).status !== AiMemoryStatus.AI_MEMORY_STATUS_CANDIDATE,
        onClick: scope => decide(scope.row as AiMemory, AiMemoryDecision.AI_MEMORY_DECISION_CONFIRM)
      },
      {
        label: t("system.ai.memory.action.reject"),
        link: true,
        icon: Close,
        hidden: scope => (scope.row as AiMemory).status !== AiMemoryStatus.AI_MEMORY_STATUS_CANDIDATE,
        onClick: scope => decide(scope.row as AiMemory, AiMemoryDecision.AI_MEMORY_DECISION_REJECT)
      },
      {
        label: t("common.action.edit"),
        link: true,
        icon: EditPen,
        hidden: scope => (scope.row as AiMemory).status !== AiMemoryStatus.AI_MEMORY_STATUS_ACTIVE,
        onClick: scope => openDialog(scope.row as AiMemory)
      },
      { label: t("system.ai.memory.action.audit"), link: true, icon: Clock, onClick: scope => openAudit(scope.row as AiMemory) },
      {
        label: t("common.action.delete"),
        type: "danger",
        link: true,
        icon: Delete,
        onClick: scope => handleDelete(scope.row as AiMemory)
      }
    ]
  }
]);

const headerActions = computed<HeaderActionProps[]>(() => [
  { label: t("common.action.create"), type: "primary", icon: CirclePlus, onClick: () => openDialog() },
  { label: t("system.ai.memory.action.clear"), type: "danger", icon: DeleteFilled, onClick: clearMyMemories },
  { label: t("system.ai.memory.job.title"), icon: Refresh, onClick: openJobs }
]);

const currentTenantId = computed(() => Number(userStore.userInfo.tenant_id || 0));

/** 根据记忆作用域自动回填作用域编号。 */
function syncScopeId(scopeType: AiMemoryScopeType) {
  if (scopeType === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER) {
    formData.scope_id = String(userStore.userInfo.user_id || "");
    return;
  }
  if (scopeType === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_TENANT) {
    formData.scope_id = String(userStore.userInfo.tenant_id || "");
    return;
  }
  formData.scope_id = "";
}

/** 加载当前租户可用的项目选项。 */
async function loadProjectOptions() {
  if (!currentTenantId.value) {
    projectOptions.value = [];
    return;
  }
  const data = await defBaseTenantProjectService.OptionBaseTenantProject({ tenant_id: currentTenantId.value });
  projectOptions.value = (data.list ?? []).map(item => ({ label: item.label, value: item.value }));
}

watch(
  () => formData.scope_type,
  scopeType => {
    if (!dialog.editing) syncScopeId(scopeType);
    if (scopeType === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT) void loadProjectOptions();
  }
);

function defaultForm(): MemoryForm {
  return {
    id: "",
    version: 0,
    scope_type: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER,
    scope_id: String(userStore.userInfo.user_id || ""),
    memory_type: AiMemoryType.AI_MEMORY_TYPE_PREFERENCE,
    memory_key: "",
    content_json: "{}",
    display_content: "",
    importance: 50,
    expires_at: undefined,
    source_session_id: "",
    source_message_id: ""
  };
}

async function requestTable(params: Record<string, unknown>) {
  const data = await defAiMemoryService.PageAiMemory(
    buildPageRequest<PageAiMemoryRequest>(params as unknown as PageAiMemoryRequest)
  );
  emit("total", data.total ?? 0);
  return { data: { list: data.memories ?? [], total: data.total } };
}

async function openDialog(row?: AiMemory) {
  Object.assign(
    formData,
    defaultForm(),
    row ? { ...row, scope_id: row.scope_id, expires_at: toDatePickerValue(row.expires_at) } : {}
  );
  dialog.editing = Boolean(row);
  if (!dialog.editing) syncScopeId(formData.scope_type);
  if (formData.scope_type === AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT) await loadProjectOptions();
  dialog.visible = true;
}

async function handleSubmit() {
  if (!(await formDialogRef.value?.validate())) return;
  if (formData.id) {
    const payload: UpdateAiMemoryRequest = {
      id: formData.id,
      version: formData.version,
      content_json: formData.content_json,
      display_content: formData.display_content,
      importance: formData.importance,
      expires_at: toTimestamp(formData.expires_at)
    };
    await defAiMemoryService.UpdateAiMemory(payload);
  } else {
    const payload: CreateAiMemoryRequest = {
      scope_type: formData.scope_type,
      scope_id: formData.scope_id,
      memory_type: formData.memory_type,
      memory_key: formData.memory_key,
      content_json: formData.content_json,
      display_content: formData.display_content,
      importance: formData.importance,
      expires_at: toTimestamp(formData.expires_at),
      source_session_id: formData.source_session_id,
      source_message_id: formData.source_message_id
    };
    await defAiMemoryService.CreateAiMemory(payload);
  }
  dialog.visible = false;
  await proTable.value?.getTableList();
  ElMessage.success(t("common.message.operation_success"));
}

async function decide(row: AiMemory, decision: AiMemoryDecision) {
  await defAiMemoryService.DecideAiMemory({ id: row.id, version: row.version, decision, reason: "" });
  await proTable.value?.getTableList();
  ElMessage.success(t("common.message.operation_success"));
}

async function handleDelete(row: AiMemory) {
  try {
    await confirmAction(t("common.confirm.delete"));
  } catch {
    return;
  }
  await defAiMemoryService.DeleteAiMemory({ id: row.id, version: row.version, reason: "用户从记忆管理中删除" });
  await proTable.value?.getTableList();
  ElMessage.success(t("common.message.operation_success"));
}

async function clearMyMemories() {
  try {
    await confirmAction(t("system.ai.memory.confirm.clear"));
  } catch {
    return;
  }
  await defAiMemoryService.ClearAiMemory({
    scope_type: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER,
    scope_id: "",
    reason: t("system.ai.memory.confirm.clear")
  });
  await proTable.value?.getTableList();
  ElMessage.success(t("common.message.operation_success"));
}

async function openAudit(row: AiMemory) {
  audit.visible = true;
  audit.loading = true;
  audit.rows = [];
  try {
    const data = await defAiMemoryService.PageAiMemoryAudit({ memory_id: row.id, page_num: 1, page_size: 100 });
    audit.rows = data.audits ?? [];
  } finally {
    audit.loading = false;
  }
}

/** 打开来源会话，可选定位到来源消息。 */
function openSourceSession(sessionID: string, messageID?: string) {
  if (!/^[1-9]\d*$/.test(sessionID)) return;
  if (!aiAssistantPath.value) return;
  audit.visible = false;
  const query: Record<string, string> = { session_id: sessionID };
  if (messageID && /^[1-9]\d*$/.test(messageID)) query.message_id = messageID;
  void navigateTo(router, aiAssistantPath.value, query);
}

/** 打开死信任务列表。 */
async function openJobs() {
  jobs.visible = true;
  jobs.loading = true;
  try {
    const data = await defAiMemoryService.PageAiMemoryJob({ status: AiMemoryJobStatus.AI_MEMORY_JOB_STATUS_DEAD, page_num: 1, page_size: 100 });
    jobs.rows = data.jobs ?? [];
  } finally {
    jobs.loading = false;
  }
}

/** 重新投递一条死信任务。 */
async function retryJob(row: AiMemoryJob) {
  await defAiMemoryService.RetryAiMemoryJob({ id: row.id, reason: t("system.ai.memory.job.retry_reason") });
  await openJobs();
  ElMessage.success(t("common.message.operation_success"));
}

function handleClose() {
  Object.assign(formData, defaultForm());
  formDialogRef.value?.resetFields();
}

function statusLabel(status: AiMemoryStatus): string {
  const key: Record<number, string> = {
    [AiMemoryStatus.AI_MEMORY_STATUS_CANDIDATE]: "system.ai.memory.status.candidate",
    [AiMemoryStatus.AI_MEMORY_STATUS_ACTIVE]: "system.ai.memory.status.active",
    [AiMemoryStatus.AI_MEMORY_STATUS_REJECTED]: "system.ai.memory.status.rejected",
    [AiMemoryStatus.AI_MEMORY_STATUS_SUPERSEDED]: "system.ai.memory.status.superseded",
    [AiMemoryStatus.AI_MEMORY_STATUS_EXPIRED]: "system.ai.memory.status.expired"
  };
  return t(key[status] ?? "system.ai.memory.status.active");
}

function typeLabel(type: AiMemoryType): string {
  const key: Record<number, string> = {
    [AiMemoryType.AI_MEMORY_TYPE_PREFERENCE]: "system.ai.memory.type.preference",
    [AiMemoryType.AI_MEMORY_TYPE_FACT]: "system.ai.memory.type.fact",
    [AiMemoryType.AI_MEMORY_TYPE_PROJECT_CONTEXT]: "system.ai.memory.type.project_context",
    [AiMemoryType.AI_MEMORY_TYPE_RULE]: "system.ai.memory.type.rule"
  };
  return t(key[type] ?? "system.ai.memory.type.fact");
}

function scopeLabel(scope: AiMemoryScopeType): string {
  const key: Record<number, string> = {
    [AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER]: "system.ai.memory.scope.user",
    [AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_PROJECT]: "system.ai.memory.scope.project",
    [AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_TENANT]: "system.ai.memory.scope.tenant"
  };
  return t(key[scope] ?? "system.ai.memory.scope.user");
}

function auditActionLabel(action: AiMemoryAuditAction): string {
  const key: Record<number, string> = {
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_CANDIDATE]: "system.ai.memory.audit.action.candidate",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_CONFIRM]: "system.ai.memory.audit.action.confirm",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_REJECT]: "system.ai.memory.audit.action.reject",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_UPDATE]: "system.ai.memory.audit.action.update",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_DELETE]: "system.ai.memory.audit.action.delete",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_EXPIRE]: "system.ai.memory.audit.action.expire",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_SUPERSEDE]: "system.ai.memory.audit.action.supersede",
    [AiMemoryAuditAction.AI_MEMORY_AUDIT_ACTION_CLEAR]: "system.ai.memory.audit.action.clear"
  };
  return t(key[action] ?? "system.ai.memory.audit.action.update");
}

function formatDate(value: { seconds?: number | string } | undefined): string {
  if (!value?.seconds) return "";
  return new Date(Number(value.seconds) * 1000).toLocaleString();
}

/** 从审计快照中提取记忆正文，兼容旧的纯文本记录。 */
function auditContent(raw: string): string {
  try {
    const value: unknown = JSON.parse(raw);
    if (value && typeof value === "object" && !Array.isArray(value)) {
      const record = value as Record<string, unknown>;
      if (typeof record.text === "string") return record.text;
    }
  } catch {
    // 兼容历史上直接保存的纯文本快照。
  }
  return raw;
}

function toDatePickerValue(value: { seconds?: number | string; nanos?: number } | undefined): string | undefined {
  if (!value?.seconds) return undefined;
  return String(Number(value.seconds) * 1000 + Math.floor(Number(value.nanos ?? 0) / 1_000_000));
}

function toTimestamp(value?: string) {
  if (!value) return undefined;
  const milliseconds = Number(value);
  if (!Number.isFinite(milliseconds)) return undefined;
  return { seconds: Math.floor(milliseconds / 1000), nanos: (milliseconds % 1000) * 1_000_000 };
}
</script>

<style scoped>
.audit-title {
  font-weight: 600;
}

.audit-content-block {
  padding: 10px 12px;
  margin-top: 8px;
  background: var(--el-fill-color-lighter);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--admin-page-radius);
}

.audit-content-label {
  margin-bottom: 6px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-secondary);
}

.audit-reason {
  color: var(--el-text-color-secondary);
  margin: 4px 0 8px;
}

.audit-source-actions {
  display: flex;
  gap: 12px;
  margin-top: 8px;
}

pre {
  white-space: pre-wrap;
  word-break: break-word;
  margin: 0;
}
</style>

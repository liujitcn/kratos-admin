<template>
  <div class="table-box">
    <ProTable
      ref="proTable"
      row-key="row_key"
      :columns="columns"
      :header-actions="headerActions"
      :request-api="requestTaskTable"
    />

    <ProDialog
      v-model="detailVisible"
      class="workflow-detail-dialog"
      body-class="workflow-detail-dialog__body"
      :title="t('system.workflow.approval.title.detail')"
      width="min(960px, calc(100vw - 32px))"
      align-center
      destroy-on-close
      :show-footer="false"
    >
      <el-tabs v-model="detailTab" class="workflow-detail-tabs">
        <el-tab-pane :label="t('system.workflow.approval.section.form_data')" name="form">
          <el-descriptions v-if="detail" :column="detailColumns" size="small" border>
            <el-descriptions-item :label="t('system.workflow.definition.field.code')">{{
              detail.instance?.definition_code || "-"
            }}</el-descriptions-item>
            <el-descriptions-item :label="t('system.workflow.definition.field.name')">{{
              detail.instance?.definition_name || "-"
            }}</el-descriptions-item>
            <el-descriptions-item :label="t('system.workflow.approval.field.applicant')">
              {{ detail.instance?.applicant_name || detail.instance?.applicant_user_id }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('system.workflow.approval.field.instance_status')">
              <el-tag :type="instanceStatusTag(detail.instance?.status)">{{
                instanceStatusLabel(detail.instance?.status)
              }}</el-tag>
            </el-descriptions-item>
            <el-descriptions-item :label="t('system.workflow.approval.field.submit_at')" :span="detailColumns">
              {{ formatDateTime(detail.instance?.submit_at || detail.instance?.created_at) }}
            </el-descriptions-item>
          </el-descriptions>

          <el-descriptions v-if="formDataItems.length" class="workflow-detail-form" :column="detailColumns" size="small" border>
            <el-descriptions-item v-for="item in formDataItems" :key="item.key" :label="item.label">{{
              item.value
            }}</el-descriptions-item>
          </el-descriptions>
          <el-input
            v-else
            class="workflow-detail-form"
            :model-value="detail?.instance?.form_data ?? '-'"
            type="textarea"
            :autosize="{ minRows: 4 }"
            readonly
          />

          <template v-if="isPendingDetail">
            <el-divider content-position="left">{{ t("system.workflow.approval.section.audit") }}</el-divider>
            <ProForm :model="auditForm" :fields="auditFields" :disabled="auditing" :gutter="0" />
            <div class="audit-actions">
              <el-button
                type="success"
                :loading="auditing"
                @click="handleAudit(WorkflowAuditAction.WORKFLOW_AUDIT_ACTION_APPROVE)"
              >
                {{ t("system.workflow.approval.action.approve") }}
              </el-button>
              <el-button type="danger" :loading="auditing" @click="handleAudit(WorkflowAuditAction.WORKFLOW_AUDIT_ACTION_REJECT)">
                {{ t("system.workflow.approval.action.reject") }}
              </el-button>
              <el-button :loading="auditing" @click="openForwardDialog">{{
                t("system.workflow.approval.action.forward")
              }}</el-button>
              <el-button :loading="auditing" @click="openAddApproverDialog">{{
                t("system.workflow.approval.action.add_approver")
              }}</el-button>
            </div>
          </template>
        </el-tab-pane>
        <el-tab-pane
          v-if="progressNodes.length"
          class="workflow-progress-pane"
          :label="t('system.workflow.approval.section.progress')"
          name="progress"
          lazy
        >
          <WorkflowGraph
            :draft="{ version: 2, nodes: progressNodes, edges: progressEdges }"
            selected-node-id=""
            readonly
            :node-states="progressNodeStates"
            :edge-states="progressEdgeStates"
            :node-details="progressNodeDetails"
          />
          <div class="progress-legend">
            <el-tag size="small" type="success">{{ t("system.workflow.approval.progress.done") }}</el-tag>
            <el-tag size="small" type="warning">{{ t("system.workflow.approval.progress.active") }}</el-tag>
            <el-tag size="small" type="primary">{{ t("system.workflow.approval.progress.selected") }}</el-tag>
            <el-tag size="small" type="info">{{ t("system.workflow.approval.progress.skipped") }}</el-tag>
            <el-tag size="small" type="danger">{{ t("system.workflow.approval.progress.rejected") }}</el-tag>
          </div>
        </el-tab-pane>
        <el-tab-pane :label="t('system.workflow.script.variables')" name="variables" lazy>
          <el-input
            class="workflow-variables-input"
            :model-value="detail?.instance?.variables || '{}'"
            type="textarea"
            readonly
          />
        </el-tab-pane>
        <el-tab-pane :label="t('system.workflow.script.runs')" name="scripts" lazy>
          <el-table class="script-runs-table" :data="detail?.script_runs ?? []" row-key="id" size="small" height="100%" border>
            <el-table-column type="expand" width="42">
              <template #default="{ row }">
                <div class="script-run-detail">
                  <el-alert
                    v-if="row.last_error"
                    :title="t('system.workflow.script.error')"
                    type="error"
                    :closable="false"
                    show-icon
                  >
                    <p class="script-run-error">{{ row.last_error }}</p>
                  </el-alert>
                  <div class="script-run-payloads">
                    <div v-for="field in scriptPayloadFields" :key="field.prop" class="script-run-payload">
                      <p class="script-run-payload__title">{{ t(field.label) }}</p>
                      <pre
                        v-if="row[field.prop]"
                        class="script-run-payload__code"
                        role="region"
                        :aria-label="t(field.label)"
                        tabindex="0"
                      ><code>{{ formatJson(row[field.prop]) }}</code></pre>
                      <p v-else class="script-run-payload__empty">{{ t("common.message.no_data") }}</p>
                    </div>
                  </div>
                </div>
              </template>
            </el-table-column>
            <el-table-column :label="t('system.workflow.script.script')" min-width="128">
              <template #default="{ row }">{{
                row.stage === "START" ? t("system.workflow.script.stage.START") : row.script_name
              }}</template>
            </el-table-column>
            <el-table-column prop="version" :label="t('system.workflow.definition.field.version')" width="76" />
            <el-table-column :label="t('system.workflow.script.stage')" width="92"
              ><template #default="{ row }">{{ t(`system.workflow.script.stage.${row.stage}`) }}</template></el-table-column
            >
            <el-table-column prop="node_id" :label="t('system.workflow.definition.field.node_id')" min-width="90" />
            <el-table-column :label="t('common.field.status')" width="84"
              ><template #default="{ row }">{{ t(`system.workflow.script.status.${row.status}`) }}</template></el-table-column
            >
            <el-table-column prop="attempts" :label="t('system.workflow.script.attempts')" width="84" />
            <el-table-column prop="duration_ms" :label="t('system.workflow.script.duration')" width="84" />
            <el-table-column
              prop="next_retry_at"
              :label="t('system.workflow.script.next_retry')"
              :formatter="row => formatDateTime(row.next_retry_at)"
              width="154"
            />
            <el-table-column :label="t('common.field.operation')" width="84" fixed="right"
              ><template #default="{ row }">
                <el-button
                  v-if="row.status === 'FAILED'"
                  link
                  type="primary"
                  :loading="retrying === row.id"
                  @click="retryScript(row.id)"
                  >{{ t("system.workflow.script.retry") }}</el-button
                >
              </template></el-table-column
            >
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </ProDialog>

    <FormDialog
      v-model="forwardVisible"
      :title="forwardTitle"
      width="480px"
      :model="forwardForm"
      :fields="forwardFields"
      :confirm-loading="auditing"
      destroy-on-close
      @confirm="handleForwardSubmit"
    />

    <WorkflowSubmitDialog ref="submitDialogRef" @submitted="refreshTable" />
  </div>
</template>

<script setup lang="ts">
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { computed, h, onMounted, reactive, ref, watch } from "vue";
import { ElMessage, ElTag } from "element-plus";
import { useRoute } from "vue-router";
import { CirclePlus } from "@element-plus/icons-vue";
import { useMediaQuery } from "@vueuse/core";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import FormDialog from "@liujitcn/kratos-admin-core/components/Dialog/FormDialog.vue";
import ProDialog from "@liujitcn/kratos-admin-core/components/Dialog/ProDialog.vue";
import ProForm from "@liujitcn/kratos-admin-core/components/ProForm/index.vue";
import { useAuthButtons } from "@liujitcn/kratos-admin-core/auth";
import { formatDateTime, formatJson } from "@liujitcn/kratos-admin-core/format";
import { useTenantScope } from "@liujitcn/kratos-admin-core/tenant";
import { buildPageRequest } from "@liujitcn/kratos-admin-core/table";
import { t } from "@liujitcn/kratos-admin-core";
import type { ProFormField, ProFormOption } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import { defWorkflowDefinitionService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/workflow_definition";
import { defWorkflowTaskService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/workflow_task";
import { defWorkflowInstanceService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/workflow_instance";
import { defBaseUserService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_user";
import {
  deriveProgressEdgeStates,
  type GraphEdgeDraft,
  type GraphNodeDraft,
  parseGraph,
  type WorkflowProgressNodeState
} from "../definition/graph-draft";
import { parseFormSchema, type FormSchemaField } from "../definition/form-schema";
import type { WorkflowNodeDetail } from "../definition/workflow-graph.vue";
import type { PageMyWorkflowTaskRequest } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/workflow_task";
import type { GetWorkflowTaskResponse } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/workflow_task";
import type { GetWorkflowInstanceResponse } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/workflow_instance";
import {
  WorkflowAuditAction,
  WorkflowInstanceStatus,
  WorkflowListType,
  WorkflowLogAction,
  WorkflowTaskStatus
} from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/workflow_common";
import WorkflowSubmitDialog from "./submit-dialog.vue";
import WorkflowGraph from "../definition/workflow-graph.vue";

defineOptions({
  name: "WorkflowApproval",
  inheritAttrs: false
});

const scriptPayloadFields = [
  { prop: "input_json", label: "system.workflow.script.input" },
  { prop: "output_json", label: "system.workflow.script.output" }
] as const;

const { BUTTONS } = useAuthButtons();
const { currentTenantId } = useTenantScope();
const route = useRoute();
const proTable = ref<ProTableInstance>();
const submitDialogRef = ref<InstanceType<typeof WorkflowSubmitDialog>>();

const detailVisible = ref(false);
const detailTab = ref("form");
const compactDetail = useMediaQuery("(max-width: 640px)");
const detailColumns = computed(() => (compactDetail.value ? 1 : 2));
const detail = ref<GetWorkflowTaskResponse | GetWorkflowInstanceResponse>();
const detailTaskId = ref(0);
const auditForm = reactive({ comment: "" });
const auditing = ref(false);
const retrying = ref(0);
const forwardVisible = ref(false);
const forwardMode = ref<"forward" | "add_approver">("forward");
const forwardForm = reactive({ target: undefined as number | undefined });
const userOptions = ref<ProFormOption[]>([]);
const formFields = ref<FormSchemaField[]>([]);

const forwardTitle = computed(() =>
  t(forwardMode.value === "forward" ? "system.workflow.approval.action.forward" : "system.workflow.approval.action.add_approver")
);
const auditFields = computed<ProFormField[]>(() => [
  {
    prop: "comment",
    label: t("system.workflow.approval.field.comment"),
    component: "textarea",
    props: { rows: 2, modelModifiers: { trim: false }, placeholder: t("system.workflow.approval.placeholder.comment") }
  }
]);
const forwardFields = computed<ProFormField[]>(() => [
  {
    prop: "target",
    label: t("system.workflow.approval.field.assignee"),
    component: "select",
    options: userOptions.value,
    props: { filterable: true, placeholder: t("system.workflow.approval.placeholder.select_user") },
    rules: [{ required: true, message: t("system.workflow.approval.placeholder.select_user"), trigger: "change" }]
  }
]);

/** 实例详情返回的审批任务列表，并补入当前待办详情中的任务。 */
const detailTasks = computed(() => {
  const tasks = (detail.value as GetWorkflowInstanceResponse | undefined)?.tasks ?? [];
  const currentTask = (detail.value as GetWorkflowTaskResponse | undefined)?.task;
  return currentTask ? [...tasks, currentTask] : tasks;
});

/** 进度图的节点与边，来自实例所属流程定义。 */
const progressNodes = ref<GraphNodeDraft[]>([]);
const progressEdges = ref<GraphEdgeDraft[]>([]);

/** 详情是否为待办任务（可审批）。 */
const isPendingDetail = computed(
  () =>
    detailTaskId.value > 0 &&
    (detail.value as GetWorkflowTaskResponse | undefined)?.task?.status === WorkflowTaskStatus.WORKFLOW_TASK_STATUS_PENDING
);

/** 申请表单数据解析为键值对。 */
const formDataItems = computed(() => {
  const raw = detail.value?.instance?.form_data;
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    return Object.entries(parsed).map(([key, value]) => ({
      key,
      label: formFields.value.find(field => field.key === key)?.label || key,
      value: typeof value === "object" ? JSON.stringify(value) : String(value)
    }));
  } catch {
    return [];
  }
});

/** 将节点日志和当前待办任务整理为流程图悬浮信息。 */
const progressNodeDetails = computed<Record<string, WorkflowNodeDetail>>(() =>
  Object.fromEntries(
    progressNodes.value.map(node => {
      const activities = (detail.value?.logs ?? [])
        .filter(item => (item.node_id || "start") === node.id)
        .map(item => ({
          label: logActionLabel(item.action),
          operator: item.operator_name,
          timestamp: item.created_at,
          comment: item.comment,
          tagType: logActionTag(item.action)
        }));
      const pendingTasks = detailTasks.value
        .filter(item => item.node_id === node.id && item.status === WorkflowTaskStatus.WORKFLOW_TASK_STATUS_PENDING)
        .map(item => ({
          label: taskStatusLabel(item.status),
          operator: item.assignee_name,
          timestamp: item.created_at,
          comment: item.comment,
          tagType: taskStatusTag(item.status)
        }));
      return [node.id, { activities: [...activities, ...pendingTasks] }];
    })
  )
);

/** 表格列配置，随列表类型切换动作列。 */
const columns = computed<ColumnProps[]>(() => [
  {
    prop: "list_type",
    label: t("system.workflow.approval.field.list_type"),
    minWidth: 110,
    align: "center",
    isSetting: false,
    render: scope => workflowListTypeLabel((scope.row as { list_type?: WorkflowListType }).list_type),
    search: {
      el: "select",
      defaultValue: WorkflowListType.WORKFLOW_LIST_TYPE_UNSPECIFIED,
      enum: [
        { label: t("common.value.all"), value: WorkflowListType.WORKFLOW_LIST_TYPE_UNSPECIFIED },
        { label: t("system.workflow.approval.tab.pending"), value: WorkflowListType.WORKFLOW_LIST_TYPE_PENDING },
        { label: t("system.workflow.approval.tab.done"), value: WorkflowListType.WORKFLOW_LIST_TYPE_DONE },
        { label: t("system.workflow.approval.tab.submitted"), value: WorkflowListType.WORKFLOW_LIST_TYPE_SUBMITTED }
      ]
    }
  },
  { prop: "definition_code", label: t("system.workflow.definition.field.code"), minWidth: 130 },
  {
    prop: "definition_name",
    label: t("system.workflow.definition.field.name"),
    minWidth: 150,
    search: { el: "input", key: "keyword", label: t("system.workflow.approval.field.keyword") }
  },
  { prop: "applicant_name", label: t("system.workflow.approval.field.applicant"), minWidth: 110 },
  {
    prop: "instance_status",
    label: t("system.workflow.approval.field.instance_status"),
    minWidth: 100,
    align: "center",
    render: scope =>
      h(
        ElTag,
        { type: instanceStatusTag((scope.row as { instance_status?: WorkflowInstanceStatus }).instance_status), size: "small" },
        {
          default: () => instanceStatusLabel((scope.row as { instance_status?: WorkflowInstanceStatus }).instance_status)
        }
      )
  },
  { prop: "submit_at", cellType: "datetime", label: t("system.workflow.approval.field.submit_at"), minWidth: 170, align: "center" },
  { prop: "task_created_at", cellType: "datetime", label: t("system.workflow.approval.field.task_created_at"), minWidth: 170, align: "center" },
  {
    prop: "operation",
    label: t("common.field.operation"),
    cellType: "actions",
    actions: [
      {
        label: t("system.workflow.approval.action.audit"),
        type: "primary",
        link: true,
        hidden: scope =>
          (scope.row as { list_type?: WorkflowListType }).list_type !== WorkflowListType.WORKFLOW_LIST_TYPE_PENDING ||
          !BUTTONS.value["workflow:task:audit"],
        onClick: scope => handleOpenDetail(scope.row as { task_id: number; instance_id: number; list_type?: WorkflowListType })
      },
      {
        label: t("common.action.detail"),
        type: "primary",
        link: true,
        hidden: scope =>
          (scope.row as { list_type?: WorkflowListType }).list_type === WorkflowListType.WORKFLOW_LIST_TYPE_PENDING,
        onClick: scope => handleOpenDetail(scope.row as { task_id: number; instance_id: number; list_type?: WorkflowListType })
      },
      {
        label: t("system.workflow.approval.action.withdraw"),
        type: "danger",
        link: true,
        hidden: scope =>
          (scope.row as { list_type?: WorkflowListType }).list_type !== WorkflowListType.WORKFLOW_LIST_TYPE_SUBMITTED ||
          !BUTTONS.value["workflow:instance:withdraw"] ||
          false,
        disabled: scope =>
          (scope.row as { instance_status?: WorkflowInstanceStatus }).instance_status !==
          WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_PENDING,
        onClick: scope => handleWithdraw(scope.row as { instance_id: number; definition_name?: string })
      }
    ]
  }
]);

/** 审批类型展示文案。 */
function workflowListTypeLabel(listType?: WorkflowListType): string {
  switch (listType) {
    case WorkflowListType.WORKFLOW_LIST_TYPE_UNSPECIFIED:
      return t("common.value.all");
    case WorkflowListType.WORKFLOW_LIST_TYPE_PENDING:
      return t("system.workflow.approval.tab.pending");
    case WorkflowListType.WORKFLOW_LIST_TYPE_DONE:
      return t("system.workflow.approval.tab.done");
    case WorkflowListType.WORKFLOW_LIST_TYPE_SUBMITTED:
      return t("system.workflow.approval.tab.submitted");
    default:
      return "-";
  }
}

/** 顶部按钮配置。 */
const headerActions = computed<HeaderActionProps[]>(() => [
  {
    label: t("system.workflow.approval.action.submit"),
    type: "success",
    icon: CirclePlus,
    hidden: () => !BUTTONS.value["workflow:instance:submit"],
    onClick: () => submitDialogRef.value?.open()
  }
]);

onMounted(() => {
  void loadUserOptions();
});

watch(
  () => [route.query.task_id, route.query.instance_id],
  () => void openNotificationTarget(),
  { immediate: true }
);

/** 从通知查询参数打开审批任务或流程实例详情。 */
async function openNotificationTarget() {
  const taskId = readRouteID(route.query.task_id);
  const instanceId = readRouteID(route.query.instance_id);
  if (!taskId && !instanceId) return;
  try {
    await handleOpenDetail({
      task_id: taskId,
      instance_id: instanceId,
      list_type: taskId ? WorkflowListType.WORKFLOW_LIST_TYPE_PENDING : WorkflowListType.WORKFLOW_LIST_TYPE_SUBMITTED
    });
  } catch {
    ElMessage.error(t("common.message.request_error"));
  }
}

/** 读取路由中的安全整数编号，拒绝空值和超出 JavaScript 精度的编号。 */
function readRouteID(value: unknown): number {
  if (typeof value !== "string" || !/^\d+$/.test(value)) return 0;
  const id = Number(value);
  return Number.isSafeInteger(id) && id > 0 ? id : 0;
}

/** 预加载用户下拉，转办与加签共用。 */
async function loadUserOptions() {
  const data = await defBaseUserService.OptionBaseUser({ keyword: "", tenant_id: currentTenantId.value });
  userOptions.value = data.list ?? [];
}

/** 按已提交的审批类型和关键词查询分页，并同步列表操作。 */
async function requestTaskTable(params: PageMyWorkflowTaskRequest) {
  const data = await defWorkflowTaskService.PageMyWorkflowTask(buildPageRequest(params));
  const items = (data.items ?? []).map(item => ({
    ...item,
    row_key:
      item.list_type === WorkflowListType.WORKFLOW_LIST_TYPE_SUBMITTED ? `instance-${item.instance_id}` : `task-${item.task_id}`
  }));
  return { data: { list: items, total: data.total } };
}

/** 刷新表格。 */
function refreshTable() {
  proTable.value?.getTableList();
}

/** 实例状态展示文案。 */
function instanceStatusLabel(status?: WorkflowInstanceStatus): string {
  switch (status) {
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_PENDING:
      return t("system.workflow.approval.status.pending");
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_APPROVED:
      return t("system.workflow.approval.status.approved");
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_REJECTED:
      return t("system.workflow.approval.status.rejected");
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_WITHDRAWN:
      return t("system.workflow.approval.status.withdrawn");
    default:
      return "-";
  }
}

/** 实例状态标签类型。 */
function instanceStatusTag(status?: WorkflowInstanceStatus): "success" | "warning" | "danger" | "info" {
  switch (status) {
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_APPROVED:
      return "success";
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_PENDING:
      return "warning";
    case WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_REJECTED:
      return "danger";
    default:
      return "info";
  }
}

/** 任务状态展示文案。 */
function taskStatusLabel(status?: WorkflowTaskStatus): string {
  switch (status) {
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_PENDING:
      return t("system.workflow.approval.task_status.pending");
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_APPROVED:
      return t("system.workflow.approval.task_status.approved");
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_REJECTED:
      return t("system.workflow.approval.task_status.rejected");
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_CANCELED:
      return t("system.workflow.approval.task_status.canceled");
    default:
      return "-";
  }
}

/** 任务状态标签类型。 */
function taskStatusTag(status?: WorkflowTaskStatus): "success" | "danger" | "warning" | "info" {
  switch (status) {
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_APPROVED:
      return "success";
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_PENDING:
      return "warning";
    case WorkflowTaskStatus.WORKFLOW_TASK_STATUS_REJECTED:
      return "danger";
    default:
      return "info";
  }
}

/** 日志动作展示文案。 */
function logActionLabel(action?: WorkflowLogAction): string {
  switch (action) {
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_SUBMIT:
      return t("system.workflow.approval.log.submit");
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_APPROVE:
      return t("system.workflow.approval.log.approve");
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_REJECT:
      return t("system.workflow.approval.log.reject");
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_FORWARD:
      return t("system.workflow.approval.log.forward");
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_WITHDRAW:
      return t("system.workflow.approval.log.withdraw");
    default:
      return "-";
  }
}

/** 日志动作标签类型。 */
function logActionTag(action?: WorkflowLogAction): "success" | "danger" | "warning" | "info" {
  switch (action) {
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_APPROVE:
      return "success";
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_REJECT:
      return "danger";
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_SUBMIT:
    case WorkflowLogAction.WORKFLOW_LOG_ACTION_WITHDRAW:
      return "warning";
    default:
      return "info";
  }
}

/** 打开详情：待办/已办走任务详情，我发起的走实例详情。 */
async function handleOpenDetail(row: { task_id: number; instance_id: number; list_type?: WorkflowListType }) {
  if (!row.task_id || row.list_type === WorkflowListType.WORKFLOW_LIST_TYPE_SUBMITTED) {
    detail.value = await defWorkflowInstanceService.GetWorkflowInstance({ id: row.instance_id });
    detailTaskId.value = 0;
  } else {
    detail.value = await defWorkflowTaskService.GetWorkflowTask({ id: row.task_id });
    detailTaskId.value = row.task_id;
  }
  formFields.value = [];
  await loadFormSchema();
  auditForm.comment = "";
  if (!detailVisible.value) detailTab.value = "form";
  loadProgressGraph();
  detailVisible.value = true;
}

/** 读取流程定义字段标签，详情接口失败时保留字段键名回退。 */
async function loadFormSchema() {
  const definitionId = detail.value?.instance?.definition_id;
  if (!definitionId) return;
  try {
    const definition = await defWorkflowDefinitionService.GetWorkflowDefinition({ id: definitionId });
    formFields.value = parseFormSchema(definition.form_schema);
  } catch {
    // 流程定义可能已被删除，申请内容仍可按原始字段键展示。
  }
}

/** 从实例固定快照加载进度图，不读取后续修改的流程定义。 */
function loadProgressGraph() {
  const parsed = parseGraph(detail.value?.instance?.node_config ?? "");
  progressNodes.value = parsed?.nodes ?? [];
  progressEdges.value = parsed?.edges ?? [];
}

/** 人工重试后重新查询当前详情与列表，展示最新变量和执行记录。 */
async function retryScript(id: number) {
  const instanceId = detail.value?.instance?.id;
  if (!instanceId) return;
  retrying.value = id;
  try {
    await defWorkflowInstanceService.RetryWorkflowScript({ instance_id: instanceId, id });
    await handleOpenDetail({ task_id: detailTaskId.value, instance_id: instanceId });
    refreshTable();
  } finally {
    retrying.value = 0;
  }
}

/** 将办理状态映射给只读 Vue Flow 画布，保持进度高亮。 */
const progressNodeStates = computed(() =>
  Object.fromEntries(progressNodes.value.map(node => [node.id, nodeProgressClass(node)]))
);

/** 将已办理节点映射为连线状态，排他网关只保留实际命中的分支。 */
const progressEdgeStates = computed(() =>
  deriveProgressEdgeStates(progressNodes.value, progressEdges.value, progressNodeStates.value)
);

/** 判定进度图节点状态：已驳回 > 审批中 > 已完成 > 未到达。 */
function nodeProgressClass(node: GraphNodeDraft): WorkflowProgressNodeState {
  if (node.type === "START") return "done";
  if (node.type === "END") {
    return detail.value?.instance?.status === WorkflowInstanceStatus.WORKFLOW_INSTANCE_STATUS_APPROVED ? "done" : "todo";
  }
  if (node.type === "SCRIPT") {
    const runs = detail.value?.script_runs?.filter(item => item.node_id === node.id && item.stage === "NODE") ?? [];
    const run = runs[runs.length - 1];
    if (run?.status === "SUCCEEDED") return "done";
    if (run?.status === "FAILED") return "rejected";
    if (run && run.status !== "CANCELED") return "active";
  }
  const task = (detail.value as GetWorkflowTaskResponse | undefined)?.task;
  if (task?.node_id === node.id) {
    if (task.status === WorkflowTaskStatus.WORKFLOW_TASK_STATUS_PENDING) return "active";
    if (task.status === WorkflowTaskStatus.WORKFLOW_TASK_STATUS_REJECTED) return "rejected";
    if (task.status === WorkflowTaskStatus.WORKFLOW_TASK_STATUS_APPROVED) return "done";
  }
  const logs = detail.value?.logs ?? [];
  if (logs.some(item => item.node_id === node.id && item.action === WorkflowLogAction.WORKFLOW_LOG_ACTION_REJECT)) {
    return "rejected";
  }
  if (
    detailTasks.value.some(item => item.node_id === node.id && item.status === WorkflowTaskStatus.WORKFLOW_TASK_STATUS_PENDING)
  ) {
    return "active";
  }
  if (logs.some(item => item.node_id === node.id && item.action === WorkflowLogAction.WORKFLOW_LOG_ACTION_APPROVE)) return "done";
  return "todo";
}

/** 审批（通过/驳回）。 */
async function handleAudit(action: WorkflowAuditAction) {
  if (action === WorkflowAuditAction.WORKFLOW_AUDIT_ACTION_REJECT) {
    try {
      await confirmAction(t("system.workflow.approval.dialog.reject_confirm"));
    } catch {
      return;
    }
  }
  auditing.value = true;
  try {
    await defWorkflowTaskService.AuditWorkflowTask({
      task_id: detailTaskId.value,
      action,
      comment: auditForm.comment,
      forward_to: 0,
      additional_approver: 0
    });
    ElMessage.success(
      t(
        action === WorkflowAuditAction.WORKFLOW_AUDIT_ACTION_APPROVE
          ? "system.workflow.approval.message.approved"
          : "system.workflow.approval.message.rejected"
      )
    );
    detailVisible.value = false;
    refreshTable();
  } finally {
    auditing.value = false;
  }
}

/** 打开转办对话框。 */
function openForwardDialog() {
  forwardMode.value = "forward";
  forwardForm.target = undefined;
  forwardVisible.value = true;
}

/** 打开加签对话框。 */
function openAddApproverDialog() {
  forwardMode.value = "add_approver";
  forwardForm.target = undefined;
  forwardVisible.value = true;
}

/** 提交转办或加签。 */
async function handleForwardSubmit() {
  const target = forwardForm.target;
  if (auditing.value || !target) return;
  const forwarding = forwardMode.value === "forward";
  auditing.value = true;
  try {
    await defWorkflowTaskService.AuditWorkflowTask({
      task_id: detailTaskId.value,
      action: forwarding
        ? WorkflowAuditAction.WORKFLOW_AUDIT_ACTION_FORWARD
        : WorkflowAuditAction.WORKFLOW_AUDIT_ACTION_ADD_APPROVER,
      comment: "",
      forward_to: forwarding ? target : 0,
      additional_approver: forwarding ? 0 : target
    });
    ElMessage.success(t("common.message.update_success", { resource: t("system.workflow.approval.resource") }));
    forwardVisible.value = false;
    detailVisible.value = false;
    refreshTable();
  } finally {
    auditing.value = false;
  }
}

/** 撤回申请。 */
async function handleWithdraw(row: { instance_id: number; definition_name?: string }) {
  try {
    await confirmAction(
      `${t("system.workflow.approval.dialog.withdraw_confirm")}\n${t("common.dialog.resource_field", {
        field: t("system.workflow.definition.field.name"),
        value: row.definition_name || `ID:${row.instance_id}`
      })}`
    );
    await defWorkflowInstanceService.WithdrawWorkflowInstance({ id: row.instance_id });
    ElMessage.success(t("system.workflow.approval.message.withdrawn"));
    refreshTable();
  } catch {
    /* 用户取消 */
  }
}
</script>

<style scoped lang="scss">
:global(.workflow-detail-dialog.el-dialog) {
  display: flex;
  flex-direction: column;
  height: min(688px, calc(100dvh - 32px));
}
:global(.workflow-detail-dialog__body) {
  display: flex;
  flex: 1;
  min-height: 0;
}
.workflow-detail-tabs {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}
.workflow-detail-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
}
.workflow-detail-tabs :deep(.el-tab-pane) {
  height: 100%;
  overflow: hidden auto;
}
.workflow-detail-tabs :deep(.el-descriptions__cell) {
  overflow-wrap: anywhere;
}
.workflow-detail-form {
  margin-top: 12px;
}
.audit-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}
.workflow-progress-pane {
  display: grid;
  grid-template-rows: minmax(160px, 1fr) auto;
  gap: 8px;
}
.workflow-progress-pane :deep(.workflow-graph) {
  box-sizing: border-box;
  height: 100%;
}
.progress-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.workflow-variables-input,
.workflow-variables-input :deep(.el-textarea__inner) {
  height: 100%;
}
.workflow-variables-input :deep(.el-textarea__inner) {
  resize: none;
}
.script-runs-table {
  container-type: size;
}
.script-runs-table :deep(.el-table__expanded-cell) {
  padding: 0;
  background: var(--el-fill-color-light);
}
.script-run-detail {
  position: sticky;
  left: 0;
  box-sizing: border-box;
  display: grid;
  gap: 12px;
  width: min(100%, 100cqi);
  padding: 10px;
}
.script-run-error {
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.script-run-payloads {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr));
  gap: 12px;
}
.script-run-payload {
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--el-border-radius-base);
}
.script-run-payload__title {
  padding: 8px 12px;
  margin: 0;
  font-weight: 600;
  color: var(--el-text-color-primary);
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.script-run-payload__code,
.script-run-payload__empty {
  box-sizing: border-box;
  flex: 1;
  min-height: 84px;
  padding: 10px 12px;
  margin: 0;
  background: var(--el-fill-color-extra-light);
}
.script-run-payload__code {
  max-height: max(84px, 60cqh);
  overflow: hidden auto;
  font-family: var(--el-font-family-monospace, monospace);
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-primary);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.script-run-payload__code:focus-visible {
  outline: 2px solid var(--el-color-primary);
  outline-offset: -2px;
}
.script-run-payload__empty {
  display: grid;
  place-items: center;
  color: var(--el-text-color-secondary);
}
</style>

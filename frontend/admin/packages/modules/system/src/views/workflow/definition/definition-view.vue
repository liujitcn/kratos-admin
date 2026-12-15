<template>
  <ProDrawer
    v-model="visible"
    :title="t('system.workflow.definition.title.view')"
    body-class="adaptive-dialog-column"
    size="1400px"
    append-to-body
    destroy-on-close
    :close-on-click-modal="false"
    @closed="resetState"
  >
    <el-skeleton v-if="loading" :rows="8" animated />
    <el-tabs v-else v-model="detailTab" class="adaptive-dialog-tabs">
      <el-tab-pane :label="t('system.workflow.definition.wizard.basic')" name="basic">
        <el-descriptions :column="detailColumns" border>
          <el-descriptions-item :label="t('system.workflow.definition.field.name')">{{ formData.name }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.workflow.definition.field.code')">{{ formData.code }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.workflow.definition.field.version')">{{ formData.version }}</el-descriptions-item>
          <el-descriptions-item :label="t('common.field.remark')" :span="detailColumns">{{ formData.remark || "-" }}</el-descriptions-item>
        </el-descriptions>
      </el-tab-pane>

      <el-tab-pane :label="`${t('system.workflow.definition.wizard.form')} (${formFields.length})`" name="form">
        <el-empty v-if="!formFields.length" :description="t('common.message.no_data')" :image-size="64" />
        <el-descriptions v-else :column="detailColumns" border>
          <el-descriptions-item v-for="field in formFields" :key="field.key" :label="field.label || field.key">
            <span>{{ t(`system.workflow.definition.form_type.${field.type}`) }}</span>
            <el-tag v-if="field.required" class="definition-view-required" size="small" type="warning" effect="plain">
              {{ t("system.workflow.definition.form_builder.required") }}
            </el-tag>
            <span v-if="field.options">{{ `：${field.options}` }}</span>
          </el-descriptions-item>
        </el-descriptions>
      </el-tab-pane>

      <el-tab-pane :label="t('system.workflow.definition.wizard.graph')" name="graph" class="definition-view-graph-pane" lazy>
        <div class="definition-view-graph">
          <WorkflowGraph
            class="definition-view-canvas"
            :draft="draft"
            :selected-node-id="selectedNodeId"
            :selected-edge-index="selectedEdgeIndex"
            readonly
            @select="selectNode"
            @select-edge="selectEdge"
          />
          <aside class="definition-view-properties">
            <el-text tag="h4">{{ t("system.workflow.definition.section.properties") }}</el-text>
            <el-empty
              v-if="!selectedNode && !selectedEdge"
              :description="t('system.workflow.definition.placeholder.select_object')"
              :image-size="56"
            />
            <template v-if="selectedNode">
              <el-descriptions :column="1" border size="small">
                <el-descriptions-item :label="t('system.workflow.definition.field.node_type')">
                  {{ t(nodeTypeI18nKey(selectedNode.type)) }}
                </el-descriptions-item>
                <el-descriptions-item v-if="selectedNode.type === 'TASK'" :label="t('system.workflow.definition.field.strategy')">
                  {{ t(`system.workflow.definition.strategy.${(selectedNode.strategy ?? 'ALL').toLowerCase()}`) }}
                </el-descriptions-item>
                <el-descriptions-item v-if="approvers" :label="t('system.workflow.definition.field.approver_target')">
                  {{ approvers }}
                </el-descriptions-item>
                <el-descriptions-item v-if="scriptName" :label="t('system.workflow.script.script')">
                  {{ scriptName }}
                </el-descriptions-item>
              </el-descriptions>
            </template>
            <template v-else-if="selectedEdge">
              <el-descriptions :column="1" border size="small">
                <el-descriptions-item :label="t('system.workflow.definition.field.edge_condition')">
                  {{ selectedEdge.condition || t("system.workflow.definition.field.default_condition") }}
                </el-descriptions-item>
              </el-descriptions>
            </template>
          </aside>
        </div>
      </el-tab-pane>
    </el-tabs>
    <template #footer>
      <el-button @click="visible = false">{{ t("common.action.close") }}</el-button>
    </template>
  </ProDrawer>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import { ElMessage } from "element-plus";
import { t } from "@liujitcn/kratos-admin-core";
import ProDrawer from "@liujitcn/kratos-admin-core/components/Dialog/ProDrawer.vue";
import { defWorkflowDefinitionService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/workflow_definition";
import { defBaseUserService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_user";
import { defBaseRoleService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_role";
import { defBasePostService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_post";
import WorkflowGraph from "./workflow-graph.vue";
import { nodeTypeI18nKey, parseGraph, type GraphDraft, type GraphNodeDraft } from "./graph-draft";
import { parseFormSchema, type FormSchemaField } from "./form-schema";

defineOptions({ name: "WorkflowDefinitionView" });

const visible = ref(false);
const loading = ref(false);
const detailTab = ref("basic");
const compactDetail = useMediaQuery("(max-width: 640px)");
const detailColumns = computed(() => (compactDetail.value ? 1 : 2));
const selectedNodeId = ref("");
const selectedEdgeIndex = ref(-1);
const formData = reactive({ id: 0, name: "", code: "", version: 1, remark: "" });
const draft = reactive<GraphDraft>({ version: 2, nodes: [], edges: [] });
const formFields = ref<FormSchemaField[]>([]);

const selectedNode = computed<GraphNodeDraft | undefined>(() => draft.nodes.find(node => node.id === selectedNodeId.value));
const selectedEdge = computed(() => draft.edges[selectedEdgeIndex.value]);
const scriptName = computed(() => {
  const scriptId = selectedNode.value?.script_id || selectedNode.value?.approver_script_id;
  return Object.values(draft.script_snapshots ?? {}).find(item => item.id === scriptId)?.name;
});
const approverNames = ref(new Map<string, string>());
const approvers = computed(() => selectedNode.value?.approvers?.map(item => approverNames.value.get(`${item.type}:${item.id}`)).filter(Boolean).join(", "));

/** 仅加载流程实际使用的审批对象类型。 */
async function loadApprovers(tenant_id?: number) {
  const types = new Set(draft.nodes.flatMap(node => node.approvers?.map(item => item.type) ?? []));
  const names = new Map<string, string>();
  await Promise.allSettled([...types].map(async type => {
    const data = type === "USER" ? await defBaseUserService.OptionBaseUser({ keyword: "", tenant_id })
      : type === "ROLE" ? await defBaseRoleService.OptionBaseRole({ tenant_id })
      : await defBasePostService.OptionBasePost({ tenant_id });
    for (const item of data.list ?? []) names.set(`${type}:${item.value}`, item.label);
  }));
  approverNames.value = names;
}

/** 打开流程定义查看器并加载完整配置。 */
async function open(id: number) {
  resetState();
  loading.value = true;
  try {
    const form = await defWorkflowDefinitionService.GetWorkflowDefinition({ id });
    formData.id = form.id;
    formData.name = form.name;
    formData.code = form.code;
    formData.version = form.version;
    formData.remark = form.remark;
    formFields.value = parseFormSchema(form.form_schema);
    const parsed = parseGraph(form.node_config);
    if (!parsed) throw new Error(t("system.workflow.definition.error.form_schema_json"));
    draft.hooks = parsed.hooks ?? {};
    draft.script_snapshots = parsed.script_snapshots;
    draft.nodes = parsed.nodes;
    draft.edges = parsed.edges;
    await loadApprovers(form.tenant_id);
    visible.value = true;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : t("common.message.request_error"));
  } finally {
    loading.value = false;
  }
}

defineExpose({ open });

/** 选中节点并显示属性。 */
function selectNode(id: string) {
  selectedNodeId.value = id;
  selectedEdgeIndex.value = -1;
}

/** 选中连线并显示属性。 */
function selectEdge(index: number) {
  selectedNodeId.value = "";
  selectedEdgeIndex.value = index;
}

/** 清理查看器状态，避免下次打开残留配置。 */
function resetState() {
  detailTab.value = "basic";
  formData.id = 0;
  formData.name = "";
  formData.code = "";
  formData.version = 1;
  formData.remark = "";
  formFields.value = [];
  draft.hooks = {};
  draft.script_snapshots = undefined;
  draft.nodes = [];
  draft.edges = [];
  selectedNodeId.value = "";
  selectedEdgeIndex.value = -1;
}
</script>

<style scoped lang="scss">
.definition-view-properties h4 {
  margin: 0 0 12px;
  color: var(--el-text-color-primary);
  font-size: 16px;
  font-weight: 600;
}

.definition-view-required {
  margin-left: 8px;
}

.definition-view-graph-pane,
.definition-view-graph {
  height: 100%;
}
.definition-view-graph {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(260px, 320px);
  grid-template-rows: minmax(280px, 1fr);
  gap: 16px;
}
.definition-view-graph .definition-view-canvas {
  box-sizing: border-box;
  height: 100%;
}
.definition-view-properties {
  min-width: 0;
  padding: 16px;
  overflow: auto;
  overflow-wrap: anywhere;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--admin-page-radius, 6px);
}

@media (max-width: 900px) {
  .definition-view-graph {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: 360px auto;
    height: auto;
  }
}
</style>

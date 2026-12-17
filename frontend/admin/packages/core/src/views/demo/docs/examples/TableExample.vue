<template>
  <div class="component-table-example">
    <el-text tag="p" class="example-tip">{{ t('core.demo.example.1199ad7b35') }}</el-text>
    <ProTable
      :key="treeMode ? 'tree' : 'list'"
      ref="tableRef"
      row-key="id"
      :columns="columns"
      :header-actions="headerActions"
      :request-api="requestProjectTable"
      :pagination="!treeMode"
      :search-col="2"
      :tool-button="active"
    />
    <div class="example-options">
      <el-switch v-model="treeMode" :active-text="t('core.demo.example.e595f568c5')" :inactive-text="t('core.demo.example.5803f0f465')" />
      <span>{{ t('core.demo.example.count_records', { count: rows.length }) }}</span>
    </div>
    <FormDialog
      v-if="active"
      ref="dialogRef"
      v-model="visible"
      :title="editingId ? t('core.demo.example.b18abd2257') : t('core.demo.example.3f6da571c7')"
      :model="model"
      :fields="fields"
      @confirm="saveProject"
      @closed="resetForm"
    />
  </div>
</template>

<script setup lang="ts">
import { t, useLocaleStore } from "@/locales";
import { computed, onDeactivated, reactive, ref, watch } from "vue";
import ProTable from "@/components/ProTable";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@/components/ProTable/interface";
import FormDialog from "@/components/Dialog/FormDialog.vue";
import type { ProFormField, ProFormInstance } from "@/components/ProForm/interface";
import avatar from "@/assets/images/avatar.png";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();

/** 本地项目示例行。 */
interface ProjectRow {
  id: number;
  name: string;
  owner: string;
  status: boolean;
  budget: number;
  image: string;
  children?: ProjectRow[];
}

const active = useDemoActive();
const tableRef = ref<ProTableInstance<ProjectRow>>();
const dialogRef = ref<ProFormInstance>();
const treeMode = ref(false);
const visible = ref(false);
const editingId = ref(0);
const { locale } = useLocaleStore();
const ownerKeys = ["core.demo.data.person.zhangming", "core.demo.data.person.lihua", "core.demo.data.person.wangfang"];
const projectKeys = ["core.demo.example.sample.smart_campus", "core.demo.example.sample.campus_payment", "core.demo.example.sample.academic_service", "core.demo.example.sample.visitor_management"];
const model = reactive({ name: "", owner: t(ownerKeys[0]), status: true, budget: 10000 });
let sampleOwner = model.owner;
function createRows(): ProjectRow[] {
  return Array.from({ length: 23 }, (_, index) => ({
    id: index + 1,
    name: t(projectKeys[index % 4]) + (index < 4 ? t("core.demo.example.sample.platform") : t("core.demo.example.sample.project_number", { index: index + 1 })),
    owner: t(ownerKeys[index % 3]),
    status: index % 4 !== 3,
    budget: (index + 1) * 3600,
    image: avatar
  }));
}
const rows = ref<ProjectRow[]>(createRows());
watch(locale, () => {
  const nextOwner = t(ownerKeys[0]);
  if (model.owner === sampleOwner) model.owner = nextOwner;
  sampleOwner = nextOwner;
  const previous = new Map(rows.value.map(row => [row.id, { name: row.name, owner: row.owner }]));
  const localized = new Map(createRows().map(row => [row.id, row]));
  rows.value = rows.value.map(row => {
    const before = previous.get(row.id);
    const source = localized.get(row.id);
    return source && before
      ? { ...row, name: row.name === before.name ? source.name : row.name, owner: row.owner === before.owner ? source.owner : row.owner }
      : row;
  });
});
const fields = computed<ProFormField[]>(() => [
  {
    prop: "name",
    label: t("core.demo.example.3e7255522b"),
    component: "input",
    rules: [{ required: true, message: t("core.demo.example.9695a594d5"), trigger: "blur" }]
  },
  {
    prop: "owner",
    label: t("core.demo.example.974d383f36"),
    component: "select",
    options: ownerKeys.map(value => ({ label: t(value), value: t(value) }))
  },
  { prop: "budget", label: t("core.demo.example.0dcf0e012a"), component: "input-number", props: { min: 0, controlsPosition: "right" } },
  { prop: "status", label: t("core.demo.example.5691b3791b"), component: "switch" }
]);
const columns = computed<ColumnProps[]>(() => [
  { type: "selection", width: 48 },
  {
    prop: "image",
    label: t("core.demo.example.be8da62ea1"),
    width: 72,
    cellType: "image",
    imageProps: { src: scope => (active.value ? scope.row.image : ""), width: 32, height: 32 }
  },
  { prop: "name", label: t("core.demo.example.3e7255522b"), minWidth: 170, search: { el: "input", props: { placeholder: t("core.demo.example.a674cb55d5") } } },
  {
    prop: "owner",
    label: t("core.demo.example.974d383f36"),
    minWidth: 100,
    search: { el: "select" },
    enum: ownerKeys.map(value => ({ label: t(value), value: t(value) }))
  },
  { prop: "budget", label: t("core.demo.example.0dcf0e012a"), minWidth: 110, cellType: "money", moneyProps: { prefix: "¥" } },
  {
    prop: "status",
    label: t("core.demo.example.62e951a692"),
    minWidth: 110,
    cellType: "status",
    statusProps: {
      activeValue: true,
      inactiveValue: false,
      activeText: t("core.demo.example.d4e9ca3dd4"),
      inactiveText: t("core.demo.example.d989e55188"),
      onChange: (value, scope) => {
        scope.row.status = Boolean(value);
      }
    }
  },
  {
    prop: "operation",
    label: t("core.demo.example.f3ea6d345e"),
    width: 120,
    cellType: "actions",
    actions: [
      { label: t("core.demo.example.a7f814c0a4"), onClick: scope => openProject(scope.row as ProjectRow) },
      { label: t("core.demo.example.3755f56f2f"), type: "danger", onClick: scope => removeProjects([scope.row.id]) }
    ]
  }
]);
const headerActions = computed<HeaderActionProps[]>(() => [
  { label: t("core.demo.example.3f6da571c7"), onClick: () => openProject() },
  {
    label: t("core.demo.example.42b7a0e011"),
    type: "danger",
    disabled: scope => !scope.isSelected,
    onClick: scope => removeProjects(scope.selectedList.map(row => row.id))
  }
]);
onDeactivated(() => {
  visible.value = false;
});

/** 在本地完成条件过滤和分页。 */
async function requestProjectTable(params: Record<string, any>) {
  const filtered = rows.value.filter(
    row => (!params.name || row.name.includes(params.name)) && (!params.owner || row.owner === params.owner)
  );
  if (treeMode.value) {
    return {
      data: [
        {
          id: 1000,
          name: t("core.demo.example.sample.campus_app"),
          owner: t(ownerKeys[0]),
          status: true,
          budget: filtered.reduce((sum, row) => sum + row.budget, 0),
          image: avatar,
          children: filtered.slice(0, 5)
        }
      ]
    };
  }
  const start = (params.page_num - 1) * params.page_size;
  return { data: { list: filtered.slice(start, start + params.page_size), total: filtered.length } };
}

/** 打开项目编辑表单。 */
function openProject(row?: ProjectRow) {
  editingId.value = row?.id ?? 0;
  if (!row) sampleOwner = t(ownerKeys[0]);
  Object.assign(
    model,
    row
      ? { name: row.name, owner: row.owner, status: row.status, budget: row.budget }
      : { name: "", owner: t(ownerKeys[0]), status: true, budget: 10000 }
  );
  visible.value = true;
}

/** 保存本地项目并刷新当前列表。 */
function saveProject() {
  const row = rows.value.find(item => item.id === editingId.value);
  if (row) Object.assign(row, model);
  else rows.value.unshift({ id: Math.max(0, ...rows.value.map(item => item.id)) + 1, ...model, image: avatar });
  visible.value = false;
  void tableRef.value?.getTableList();
}

/** 删除本地选中记录并清理选择态。 */
function removeProjects(ids: number[]) {
  rows.value = rows.value.filter(row => !ids.includes(row.id));
  tableRef.value?.clearSelection();
  void tableRef.value?.getTableList();
}

/** 关闭后重置表单及校验状态。 */
function resetForm() {
  sampleOwner = t(ownerKeys[0]);
  Object.assign(model, { name: "", owner: sampleOwner, status: true, budget: 10000 });
  dialogRef.value?.clearValidate();
}
</script>

<style scoped lang="scss">
.component-table-example {
  min-width: 0;
}
.example-tip {
  margin: 0 0 18px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
.example-options {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  align-items: center;
  margin-top: 16px;
  font-size: 13px;
  color: var(--admin-page-text-secondary);
}
.component-table-example :deep(.table-search),
.component-table-example :deep(.table-main) {
  padding: 16px;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--admin-page-card-border-soft);
  box-shadow: none;
}
.component-table-example :deep(.table-main) {
  height: auto;
}
</style>

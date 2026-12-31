<template>
  <div class="table-box">
    <ProTable
      ref="proTable"
      :key="isDefaultTenant ? 'default-tenant' : 'normal-tenant'"
      row-key="id"
      :columns="columns"
      :header-actions="headerActions"
      :request-api="requestBaseRoleTable"
    />

    <FormDialog
      v-model="dialog.visible"
      ref="formDialogRef"
      :title="t(dialog.editing ? 'system.base.role.action.edit' : 'system.base.role.action.create')"
      width="500px"
      :model="formData"
      :fields="formFields"
      :rules="rules"
      @confirm="handleSubmit"
      @close="handleCloseDialog"
    />

    <ProDialog
      ref="permDialogRef"
      v-model="assignPermDialogVisible"
      :title="t('system.base.role.title.assign_permission', { name: checkedBaseRole.name || '' })"
      width="600px"
      :confirm-loading="assigningPerms"
      destroy-on-close
      :close-on-click-modal="false"
      @confirm="handleAssignPermSubmit"
    >
      <div class="perm-toolbar">
        <el-input v-model="permKeywords" clearable class="perm-search" :placeholder="t('system.base.role.placeholder.menu_permission')">
          <template #prefix>
            <Search />
          </template>
        </el-input>

        <div class="perm-toolbar__actions">
          <div class="perm-toolbar__group">
            <span class="perm-toolbar__label">{{ t("system.base.role.field.tree_operation") }}</span>
            <el-button type="primary" size="small" plain class="perm-toolbar__button" @click="togglePermTree">
              <template #icon>
                <Switch />
              </template>
              {{ t(isExpanded ? "system.base.role.action.collapse_nodes" : "system.base.role.action.expand_nodes") }}
            </el-button>
          </div>
          <div class="perm-toolbar__group perm-toolbar__group--linkage">
            <span class="perm-toolbar__label">{{ t("system.base.role.field.selection_mode") }}</span>
            <el-checkbox v-model="parentChildLinked" @change="handelParentChildLinkedChange">{{
              t("system.base.role.field.parent_child_linked")
            }}</el-checkbox>
            <el-tooltip placement="bottom">
              <template #content>{{ t("system.base.role.message.parent_child_linked_tip") }}</template>
              <el-icon class="perm-linkage__icon">
                <QuestionFilled />
              </el-icon>
            </el-tooltip>
          </div>
        </div>
      </div>

      <el-scrollbar max-height="55dvh" class="mt-5">
        <el-tree
          ref="permTreeRef"
          node-key="value"
          show-checkbox
          :data="menuPermOptions"
          :filter-node-method="handlePermFilter"
          :default-expand-all="true"
          :check-strictly="!parentChildLinked"
        >
          <template #default="{ data }">
            {{ data.label }}
          </template>
        </el-tree>
      </el-scrollbar>
    </ProDialog>
  </div>
</template>

<script setup lang="ts">
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { computed, nextTick, onMounted, reactive, ref, watch } from "vue";
import { ElMessage, ElTree } from "element-plus";
import type { CheckboxValueType } from "element-plus";
import { CirclePlus, Delete, EditPen, Position, QuestionFilled, Search, Switch } from "@element-plus/icons-vue";
import type { ColumnProps, HeaderActionProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import FormDialog from "@liujitcn/kratos-admin-core/components/Dialog/FormDialog.vue";
import ProDialog from "@liujitcn/kratos-admin-core/components/Dialog/ProDialog.vue";
import type { ProFormField, ProFormOption } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import { useAuthButtons } from "@liujitcn/kratos-admin-core/auth";
import { defBaseRoleService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_role";
import type { BaseRole, BaseRoleForm, PageBaseRoleRequest } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_role";
import { defBaseMenuService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_menu";
import type { TreeOptionResponse_Option } from "@liujitcn/kratos-admin-system/rpc/common/v1/common";
import { Status } from "@liujitcn/kratos-admin-system/rpc/common/v1/enum";
import { buildPageRequest, normalizeSelectedIds } from "@liujitcn/kratos-admin-core/table";
import { useTenantScope } from "@liujitcn/kratos-admin-core/tenant";
import { t } from "@liujitcn/kratos-admin-core";
import { roleMenuSelection } from "./menu-selection";

defineOptions({
  name: "BaseRole",
  inheritAttrs: false
});

/** 当前正在分配权限的角色摘要。 */
interface CheckedBaseRole {
  id?: number;
  name?: string;
}

/** 角色表单状态，新增时租户必须由默认租户管理员显式选择。 */
type BaseRoleFormState = Omit<BaseRoleForm, "tenant_id"> & {
  /** 租户ID。 */
  tenant_id?: number;
};

const { BUTTONS } = useAuthButtons();
const proTable = ref<ProTableInstance>();
const formDialogRef = ref<InstanceType<typeof FormDialog>>();
const permDialogRef = ref<InstanceType<typeof ProDialog>>();
const permTreeRef = ref<InstanceType<typeof ElTree>>();

const dialog = reactive({
  editing: false,
  visible: false
});

const menuPermOptions = ref<TreeOptionResponse_Option[]>([]);
const independentMenus = ref(false);
const statusOptions = computed<ProFormOption[]>(() => [
  { label: t("common.status.enabled"), value: Status.STATUS_ENABLE },
  { label: t("common.status.disabled"), value: Status.STATUS_DISABLE }
]);
const protectedRoleCodes = new Set(["admin", "authuser", "user"]);
const undeletableRoleCodes = new Set(["super", "tenant", "admin", "authuser", "user"]);

const formData = reactive<BaseRoleFormState>({
  /** 角色ID */
  id: 0,
  /** 租户ID */
  tenant_id: undefined,
  /** 角色名称 */
  name: "",
  /** 角色值 */
  code: "",
  /** 数据权限：0全部数据1部门及子部门数据2本部门数据3本人数据 */
  data_scope: 1,
  /** 分配的菜单列表 */
  menus: [],
  /** 状态 */
  status: Status.STATUS_ENABLE,
  /** 备注 */
  remark: ""
});

const rules = computed(() => ({
  tenant_id: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("common.field.tenant") }),
      trigger: "change"
    }
  ],
  name: [
    {
      required: true,
      message: t("common.validation.required_input", { field: t("system.base.role.field.name") }),
      trigger: "blur"
    },
    {
      max: 30,
      message: t("common.validation.max_length", { field: t("system.base.role.field.name"), max: 30 }),
      trigger: "blur"
    }
  ],
  code: [
    {
      required: true,
      message: t("common.validation.required_input", { field: t("system.base.role.field.code") }),
      trigger: "blur"
    },
    {
      max: 20,
      message: t("common.validation.max_length", { field: t("system.base.role.field.code"), max: 20 }),
      trigger: "blur"
    }
  ],
  data_scope: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("system.base.role.field.data_scope") }),
      trigger: "change"
    }
  ],
  menus: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("system.base.role.field.menu_permission") }),
      trigger: "change"
    },
    {
      validator: (_rule: unknown, value: unknown, callback: (error?: Error) => void) => {
        const menuIds = Array.isArray(value) ? value : [];
        if (new Set(menuIds).size !== menuIds.length) {
          callback(new Error(t("system.base.role.validation.menu_duplicate")));
          return;
        }
        callback();
      },
      trigger: "change"
    }
  ],
  status: [
    {
      required: true,
      message: t("common.validation.required_select", { field: t("common.field.status") }),
      trigger: "change"
    }
  ],
  remark: [
    {
      max: 500,
      message: t("common.validation.max_length", { field: t("common.field.remark"), max: 500 }),
      trigger: "blur"
    }
  ]
}));

const checkedBaseRole = ref<CheckedBaseRole>({});
const assignPermDialogVisible = ref(false);
const assigningPerms = ref(false);
const permKeywords = ref("");
const isExpanded = ref(true);
const parentChildLinked = ref(false);

const { isDefaultTenant, tenantColumns, tenantFormField, toRequestTenantId, loadTenantOptions } = useTenantScope();
onMounted(() => {
  if (isDefaultTenant.value) void loadTenantOptions();
});

/** 角色表单字段配置。 */
const formFields = computed<ProFormField[]>(() => [
  tenantFormField({ label: t("common.field.tenant"), disabledOnEdit: true, props: { onChange: handleFormTenantChange } }),
  {
    prop: "name",
    label: t("system.base.role.field.name"),
    component: "input",
    props: { placeholder: t("system.base.role.placeholder.name") }
  },
  {
    prop: "code",
    label: t("system.base.role.field.code"),
    component: "input",
    props: { placeholder: t("system.base.role.placeholder.code"), disabled: Boolean(formData.id && formData.code === "tenant") }
  },
  { prop: "data_scope", label: t("system.base.role.field.data_scope"), component: "dict", props: { code: "base_role_data_scope" } },
  {
    prop: "menus",
    label: t("system.base.role.field.menu_permission"),
    component: "tree-select",
    options: menuPermOptions.value as unknown as ProFormOption[],
    props: {
      nodeKey: "value",
      props: { label: "label", children: "children" },
      multiple: true,
      showCheckbox: true,
      checkStrictly: independentMenus.value,
      defaultExpandAll: true,
      style: { width: "100%" }
    }
  },
  {
    prop: "remark",
    label: t("common.field.remark"),
    component: "textarea",
    props: { placeholder: t("common.placeholder.remark") }
  },
  {
    prop: "status",
    label: t("common.field.status"),
    component: "radio-group",
    options: statusOptions.value,
    props: { disabled: isRoleProtected(formData.code) }
  }
]);

/** 角色表格列配置。 */
const columns = computed<ColumnProps[]>(() => [
  { type: "selection", width: 55, selectable: row => canDeleteRole(row as BaseRole) },
  ...tenantColumns({ label: t("common.field.tenant"), order: 1 }),
  { prop: "name", label: t("system.base.role.field.name"), minWidth: 140, search: { el: "input" } },
  { prop: "code", label: t("system.base.role.field.code"), minWidth: 160, search: { el: "input" } },
  {
    prop: "data_scope",
    label: t("system.base.role.field.data_scope"),
    minWidth: 120,
    dictCode: "base_role_data_scope",
    search: { el: "select" }
  },
  { prop: "remark", label: t("common.field.remark"), minWidth: 160 },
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
      disabled: scope => !canChangeRoleStatus(scope.row as BaseRole) || !BUTTONS.value["base:role:status"],
      beforeChange: scope => handleBeforeSetStatus(scope.row as BaseRole)
    }
  },
  { prop: "created_at", cellType: "datetime", align: "center", label: t("common.field.created_at"), minWidth: 180 },
  { prop: "updated_at", cellType: "datetime", label: t("common.field.updated_at"), minWidth: 180, align: "center" },
  {
    prop: "operation",
    label: t("common.field.action"),
    cellType: "actions",
    actions: [
      {
        label: t("system.base.role.action.assign_permission"),
        type: "primary",
        link: true,
        icon: Position,
        hidden: scope => !canManageRole(scope.row as BaseRole) || !BUTTONS.value["base:role:menus"],
        onClick: scope => handleOpenAssignPermDialog(scope.row as BaseRole)
      },
      {
        label: t("common.action.edit"),
        type: "primary",
        link: true,
        icon: EditPen,
        hidden: scope => !canManageRole(scope.row as BaseRole) || !BUTTONS.value["base:role:update"],
        params: scope => ({ roleId: scope.row.id }),
        onClick: (scope, params) => handleOpenDialog((params?.roleId as number | undefined) ?? (scope.row as BaseRole).id)
      },
      {
        label: t("common.action.delete"),
        type: "danger",
        link: true,
        icon: Delete,
        hidden: scope => !canDeleteRole(scope.row as BaseRole) || !BUTTONS.value["base:role:delete"],
        onClick: scope => handleDelete(scope.row as BaseRole)
      }
    ]
  }
]);

/** 角色顶部按钮配置。 */
const headerActions = computed<HeaderActionProps[]>(() => [
  {
    label: t("common.action.create"),
    type: "success",
    icon: CirclePlus,
    hidden: () => !BUTTONS.value["base:role:create"],
    onClick: () => handleOpenDialog()
  },
  {
    label: t("common.action.delete"),
    type: "danger",
    icon: Delete,
    hidden: () => !BUTTONS.value["base:role:delete"],
    disabled: scope => !scope.selectedList.length,
    onClick: scope => handleDelete(scope.selectedList as BaseRole[])
  }
]);

/**
 * 请求角色列表，并由 ProTable 统一维护分页与搜索参数。
 */
async function requestBaseRoleTable(params: PageBaseRoleRequest) {
  const data = await defBaseRoleService.PageBaseRole({
    ...buildPageRequest(params),
    tenant_id: toRequestTenantId(params.tenant_id)
  });
  return { data: { list: data.base_roles ?? [], total: data.total } };
}

/**
 * 刷新角色表格。
 */
function refreshTable() {
  proTable.value?.getTableList();
}

/**
 * 按目标角色加载可分配的菜单权限树数据。
 */
async function loadMenuPermOptions(roleId?: number, tenantId?: number) {
  menuPermOptions.value = await requestMenuPermOptions(roleId, tenantId);
}

/** 请求指定角色可分配的菜单权限树。 */
async function requestMenuPermOptions(roleId?: number, tenantId?: number) {
  const optionBaseMenuRes = await defBaseMenuService.OptionBaseMenu({
    role_id: roleId,
    tenant_id: toRequestTenantId(tenantId)
  });
  return optionBaseMenuRes.list ?? [];
}

/**
 * 切换角色所属租户时，清空已选菜单并重新加载当前可分配权限。
 */
async function handleFormTenantChange() {
  independentMenus.value = false;
  formData.menus = [];
  await loadMenuPermOptions(undefined, formData.tenant_id);
}

/**
 * 打开角色弹窗。
 */
async function handleOpenDialog(roleId?: number) {
  await formDialogRef.value?.open({
    load: async () => {
      await loadTenantOptions();
      const [data, menuOptions] = await Promise.all([
        roleId ? defBaseRoleService.GetBaseRole({ id: roleId }) : Promise.resolve(undefined),
        requestMenuPermOptions(roleId)
      ]);
      return { data, menuOptions };
    },
    commit: ({ data, menuOptions }) => {
      resetForm();
      dialog.editing = Boolean(roleId);
      menuPermOptions.value = menuOptions;
      if (data) {
        const selection = roleMenuSelection(menuOptions, data.menus ?? []);
        independentMenus.value = selection.independent;
        Object.assign(formData, data, { menus: selection.checked });
      }
    }
  });
}

/**
 * 关闭角色弹窗并恢复默认表单值。
 */
function handleCloseDialog() {
  formDialogRef.value?.close();
  resetForm();
}

/**
 * 重置角色表单，避免新增与编辑之间互相污染。
 */
function resetForm() {
  formDialogRef.value?.resetFields();
  formDialogRef.value?.clearValidate();
  formData.id = 0;
  formData.tenant_id = undefined;
  formData.name = "";
  formData.code = "";
  formData.data_scope = 1;
  independentMenus.value = false;
  formData.menus = [];
  formData.status = Status.STATUS_ENABLE;
  formData.remark = "";
  menuPermOptions.value = [];
}

/**
 * 提交角色表单。
 */
function handleSubmit() {
  formDialogRef.value?.validate()?.then(valid => {
    if (!valid) return;

    const submitData = JSON.parse(JSON.stringify(formData)) as BaseRoleForm;
    if (!independentMenus.value) submitData.menus = roleMenuSelection(menuPermOptions.value, formData.menus).menus;
    const request = submitData.id
      ? defBaseRoleService.UpdateBaseRole({ base_role: submitData })
      : defBaseRoleService.CreateBaseRole({ base_role: submitData });
    request.then(() => {
      ElMessage.success(t(submitData.id ? "system.base.role.message.update_success" : "system.base.role.message.create_success"));
      handleCloseDialog();
      refreshTable();
    });
  });
}

/**
 * 根据后端保护标记判断当前账号是否允许操作目标角色。
 */
function canManageRole(row?: BaseRole) {
  return Boolean(row?.code && !row.is_protected);
}

/** 判断角色是否禁止切换状态。 */
function isRoleProtected(code?: string) {
  return Boolean(code && protectedRoleCodes.has(code));
}

/** 判断当前账号是否允许切换目标角色状态。 */
function canChangeRoleStatus(row?: BaseRole) {
  return canManageRole(row) && !isRoleProtected(row?.code);
}

/** 判断当前账号是否允许删除目标角色。 */
function canDeleteRole(row?: BaseRole) {
  return canManageRole(row) && !undeletableRoleCodes.has(row?.code ?? "");
}

/**
 * 在角色状态切换前先完成确认与接口调用，避免首屏渲染触发误操作。
 */
async function handleBeforeSetStatus(row: BaseRole) {
  if (!canChangeRoleStatus(row)) {
    ElMessage.warning(t("system.base.role.message.protected_status"));
    return false;
  }

  const nextStatus = row.status === Status.STATUS_ENABLE ? Status.STATUS_DISABLE : Status.STATUS_ENABLE;
  const action = t(nextStatus === Status.STATUS_ENABLE ? "common.status.enabled" : "common.status.disabled");
  const roleName = row.name || row.code || "—";
  try {
    await confirmAction(
      t("system.base.role.message.confirm_status", { action, name: roleName }),
      { title: t("common.title.notice") }
    );
    await defBaseRoleService.SetBaseRoleStatus({ id: row.id, status: nextStatus });
    ElMessage.success(t("common.message.status_success", { action }));
    refreshTable();
    return true;
  } catch {
    return false;
  }
}

/**
 * 删除角色，兼容单条删除与批量删除。
 */
function handleDelete(selected?: number | string | Array<number | string> | BaseRole | BaseRole[]) {
  const roleList = Array.isArray(selected)
    ? (selected.filter(item => typeof item === "object") as BaseRole[])
    : selected && typeof selected === "object"
      ? [selected as BaseRole]
      : [];
  if (roleList.some(role => !canDeleteRole(role))) {
    ElMessage.warning(t("system.base.role.message.protected_delete"));
    return;
  }

  const roleIds = (
    roleList.length ? roleList.map(item => item.id) : normalizeSelectedIds(selected as number | string | Array<number | string>)
  ).join(",");
  if (!roleIds) {
    ElMessage.warning(t("common.message.select_delete_item"));
    return;
  }

  const confirmMessage = roleList.length
    ? roleList.length === 1
      ? t("system.base.role.message.confirm_delete_single", { name: roleList[0].name || roleList[0].code || "—" })
      : t("system.base.role.message.confirm_delete_batch", { count: roleList.length })
    : t("system.base.role.message.confirm_delete_selected");

  confirmAction(confirmMessage).then(
    () => {
      defBaseRoleService.DeleteBaseRole({ id: roleIds }).then(() => {
        ElMessage.success(t("system.base.role.message.delete_success"));
        refreshTable();
      });
    },
    () => {
      ElMessage.info(t("system.base.role.message.delete_canceled"));
    }
  );
}

/**
 * 打开菜单权限弹窗，并回显当前角色已拥有的菜单。
 */
async function handleOpenAssignPermDialog(row: BaseRole) {
  if (!row.id || assigningPerms.value) return;
  if (!canManageRole(row)) {
    ElMessage.warning(t("system.base.role.message.protected_permission"));
    return;
  }
  const opened = await permDialogRef.value?.open({
    load: () => requestMenuPermOptions(row.id),
    commit: options => {
      checkedBaseRole.value = { id: row.id, name: row.name };
      parentChildLinked.value = false;
      menuPermOptions.value = options;
      permKeywords.value = "";
      isExpanded.value = true;
    }
  });
  if (!opened) return;
  await nextTick();
  permTreeRef.value?.setCheckedKeys(row.menus, false);
}

/**
 * 提交角色菜单权限分配。
 */
async function handleAssignPermSubmit() {
  const roleId = checkedBaseRole.value.id;
  if (!roleId || assigningPerms.value) return;

  const checkedNodes = (permTreeRef.value?.getCheckedNodes(false, true) as Array<{ value: number }> | undefined) ?? [];
  const checkedMenuIds = checkedNodes.map(node => Number(node.value));
  if (!checkedMenuIds.length) {
    ElMessage.warning(t("common.validation.required_select", { field: t("system.base.role.field.menu_permission") }));
    return;
  }
  if (new Set(checkedMenuIds).size !== checkedMenuIds.length) {
    ElMessage.warning(t("system.base.role.validation.menu_duplicate"));
    return;
  }
  assigningPerms.value = true;
  try {
    await defBaseRoleService.SetBaseRoleMenu({ id: roleId, menus: checkedMenuIds });
    ElMessage.success(t("system.base.role.message.assign_success"));
    assignPermDialogVisible.value = false;
    refreshTable();
  } finally {
    assigningPerms.value = false;
  }
}

/**
 * 展开或收缩权限树。
 */
function togglePermTree() {
  isExpanded.value = !isExpanded.value;
  if (!permTreeRef.value) return;

  Object.values(permTreeRef.value.store.nodesMap).forEach((node: any) => {
    if (isExpanded.value) node.expand();
    else node.collapse();
  });
}

watch(permKeywords, val => {
  permTreeRef.value?.filter(val);
});

/**
 * 按关键字过滤菜单权限树节点。
 */
function handlePermFilter(value: string, data: Record<string, any>) {
  if (!value) return true;
  return data.label.includes(value);
}

/** 切换父子联动配置。 */
function handelParentChildLinkedChange(val: CheckboxValueType) {
  parentChildLinked.value = Boolean(val);
}

</script>

<style scoped>
.perm-toolbar {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px;
  background: var(--el-fill-color-light);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--admin-page-radius);
}
.perm-search {
  width: 100%;
}
.perm-toolbar__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}
.perm-toolbar__group {
  display: inline-flex;
  gap: 10px;
  align-items: center;
  min-height: 38px;
  padding: 6px 10px;
  background: rgb(255 255 255 / 94%);
  border: 1px solid #e4eaf3;
  border-radius: var(--admin-page-radius);
}
.perm-toolbar__group--linkage {
  margin-left: auto;
}
.perm-toolbar__label {
  font-size: 12px;
  font-weight: 600;
  color: #6b7280;
  letter-spacing: 0.02em;
  white-space: nowrap;
}
.perm-toolbar__button {
  min-width: 98px;
  background: #ffffff;
  border-color: var(--el-color-primary-light-5);
}
.perm-toolbar__button:hover,
.perm-toolbar__button:focus-visible {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary-light-5);
}
.perm-linkage__icon {
  font-size: 14px;
  color: var(--el-color-primary);
  cursor: pointer;
}
@media (width <= 768px) {
  .perm-toolbar__actions {
    flex-direction: column;
    align-items: stretch;
  }
  .perm-toolbar__group,
  .perm-toolbar__group--linkage {
    justify-content: space-between;
    width: 100%;
    margin-left: 0;
  }
}
</style>

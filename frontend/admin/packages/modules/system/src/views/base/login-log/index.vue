<template>
  <LogTable ref="page" :config="config" />
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import type { ColumnProps } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import { useTenantScope } from "@liujitcn/kratos-admin-core/tenant";
import { t } from "@liujitcn/kratos-admin-core";
import { formatLogDateTime } from "@liujitcn/kratos-admin-system/components/log/log";
import { buildPageRequest } from "@liujitcn/kratos-admin-core/table";
import LogTable, { type LogTableConfig } from "@liujitcn/kratos-admin-system/components/log/LogTable.vue";
import { logDateSearch, logDetailColumn, logEnumLabel, createLogEnumOptions, requestLogTrace } from "@liujitcn/kratos-admin-system/components/log/log";
import { defBaseLoginLogService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_login_log";
import { BaseLogResult } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_log";
import { BaseLoginLogType } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_login_log";
import type { BaseLoginLog, PageBaseLoginLogRequest } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_login_log";

defineOptions({ name: "BaseLoginLog", inheritAttrs: false });

const page = ref<InstanceType<typeof LogTable>>();
const { tenantColumns, loadTenantOptions, resolveTenantLabel, toRequestTenantId } = useTenantScope();

onMounted(() => void loadTenantOptions(true));
const resultOptions = computed(() =>
  createLogEnumOptions([
    [BaseLogResult.BASE_LOG_RESULT_UNSPECIFIED, t("system.base.log.result.unspecified")],
    [BaseLogResult.BASE_LOG_RESULT_SUCCESS, t("system.base.log.result.success")],
    [BaseLogResult.BASE_LOG_RESULT_FAILURE, t("system.base.log.result.failure")],
    [BaseLogResult.BASE_LOG_RESULT_ERROR, t("system.base.log.result.error")]
  ])
);
const loginTypeOptions = computed(() =>
  createLogEnumOptions([
    [BaseLoginLogType.BASE_LOGIN_LOG_TYPE_UNSPECIFIED, t("system.base.log.login_type.unspecified")],
    [BaseLoginLogType.BASE_LOGIN_LOG_TYPE_PASSWORD, t("system.base.log.login_type.password")],
    [BaseLoginLogType.BASE_LOGIN_LOG_TYPE_OAUTH, t("system.base.log.login_type.oauth")],
    [BaseLoginLogType.BASE_LOGIN_LOG_TYPE_MFA, t("system.base.log.login_type.mfa")],
    [BaseLoginLogType.BASE_LOGIN_LOG_TYPE_TOKEN_REFRESH, t("system.base.log.login_type.token_refresh")],
    [BaseLoginLogType.BASE_LOGIN_LOG_TYPE_LOGOUT, t("system.base.log.login_type.logout")]
  ])
);

const columns = computed<ColumnProps[]>(() => [
  ...tenantColumns({ label: t("common.field.tenant"), minWidth: 140 }),
  { prop: "user_name", label: t("system.base.log.field.user_name"), minWidth: 130 },
  {
    prop: "login_type",
    label: t("system.base.log.field.login_type"),
    minWidth: 130,
    search: { el: "select", enum: loginTypeOptions.value },
    render: scope => logEnumLabel(loginTypeOptions.value, (scope.row as BaseLoginLog).login_type)
  },
  {
    prop: "result",
    label: t("system.base.log.field.result"),
    minWidth: 110,
    search: { el: "select", enum: resultOptions.value },
    render: scope => logEnumLabel(resultOptions.value, (scope.row as BaseLoginLog).result)
  },
  { prop: "client_ip", label: t("system.base.log.field.client_ip"), minWidth: 140 },
  { prop: "occurred_at", cellType: "datetime", label: t("system.base.log.field.occurred_at"), minWidth: 190, align: "center", search: logDateSearch(t) },
  logDetailColumn(t("common.action.view"), id => page.value?.handleOpenDialog(id))
]);

const config = computed<LogTableConfig>(() => ({
  columns: columns.value,
  detailTitle: t("system.base.log.login.title.detail"),
  closeText: t("common.action.close"),
  trace: requestLogTrace,
  detailFields: [
    { key: "id", label: t("system.base.log.field.id") },
    { key: "tenant_id", label: t("common.field.tenant"), format: value => resolveTenantLabel({ tenant_id: value }) },
    { key: "tenant_code", label: t("system.base.log.field.tenant_code") },
    { key: "user_id", label: t("system.base.log.field.user_id") },
    { key: "user_name", label: t("system.base.log.field.user_name") },
    { key: "login_type", label: t("system.base.log.field.login_type"), enum: loginTypeOptions.value },
    { key: "result", label: t("system.base.log.field.result"), enum: resultOptions.value },
    { key: "reason_code", label: t("system.base.log.field.reason_code") },
    { key: "reason", label: t("system.base.log.field.reason"), span: 2 },
    { key: "client_ip", label: t("system.base.log.field.client_ip") },
    { key: "device_id", label: t("system.base.log.field.device_id") },
    { key: "user_agent", label: t("system.base.log.field.user_agent"), span: 2 },
    { key: "request_id", label: t("system.base.log.field.request_id") },
    { key: "trace_id", label: t("system.base.log.field.trace_id") },
    { key: "occurred_at", format: formatLogDateTime, label: t("system.base.log.field.occurred_at") },
    { key: "created_at", format: formatLogDateTime, label: t("system.base.log.field.created_at") }
  ],
  request: requestTable,
  get: getDetail
}));

/** 分页查询登录日志，并适配 ProTable 的列表结构。 */
async function requestTable(params: Record<string, unknown>) {
  const response = await defBaseLoginLogService.PageBaseLoginLog(
    buildPageRequest({ ...params, tenant_id: toRequestTenantId(params.tenant_id) } as unknown as PageBaseLoginLogRequest)
  );
  return { list: response.base_login_logs as unknown as Record<string, unknown>[], total: response.total };
}

/** 查询单条登录日志详情。 */
async function getDetail(id: string) {
  return (await defBaseLoginLogService.GetBaseLoginLog({ id })) as unknown as Record<string, unknown>;
}
</script>

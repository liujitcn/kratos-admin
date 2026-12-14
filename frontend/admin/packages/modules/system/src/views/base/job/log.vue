<template>
  <div class="table-box">
    <ProTable ref="proTable" row-key="id" :columns="columns" :request-api="requestBaseJobLogTable" />

    <ProDrawer ref="dialogRef" v-model="dialog.visible" :title="t('system.base.job.log.title.detail')" size="1200px" append-to-body @close="handleCloseDialog">
      <div class="detail-container">
        <el-descriptions :title="t('system.base.job.log.section.basic')" border :column="2">
          <el-descriptions-item :label="t('common.field.status')">
            <DictLabel v-model="detail.status" code="base_job_log_status" />
          </el-descriptions-item>
          <el-descriptions-item :label="t('system.base.job.log.field.process_time')">{{ detail.process_time }}</el-descriptions-item>
          <el-descriptions-item :label="t('system.base.job.log.field.execute_time')">{{ formatDateTime(detail.execute_time) }}</el-descriptions-item>
        </el-descriptions>

        <el-descriptions :title="t('system.base.job.log.section.execution')" border :column="1" class="mt-4">
          <el-descriptions-item :label="t('system.base.job.log.field.input')">
            <pre class="code-block">{{ formatJson(detail.input) }}</pre>
          </el-descriptions-item>
          <el-descriptions-item :label="t('system.base.job.log.field.output')">
            <pre class="code-block">{{ formatJson(resolvePersistedTaskOutput(detail.output)) }}</pre>
          </el-descriptions-item>
        </el-descriptions>

        <el-alert
          v-if="detail.status === BaseJobLogStatus.BASE_JOB_LOG_STATUS_FAIL"
          :title="t('system.base.job.log.field.error')"
          type="error"
          :description="resolvePersistedMessage(detail.error)"
          class="mt-4"
          show-icon
        />
      </div>

      <template #footer>
        <el-button @click="handleCloseDialog">{{ t("common.action.close") }}</el-button>
      </template>
    </ProDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { InfoFilled } from "@element-plus/icons-vue";
import type { ColumnProps, ProTableInstance } from "@liujitcn/kratos-admin-core/components/ProTable/interface";
import ProTable from "@liujitcn/kratos-admin-core/components/ProTable";
import ProDrawer from "@liujitcn/kratos-admin-core/components/Dialog/ProDrawer.vue";
import { defBaseJobService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_job";
import { defBaseJobLogService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_job_log";
import { buildPageRequest } from "@liujitcn/kratos-admin-core/table";
import { formatDateTime, formatJson } from "@liujitcn/kratos-admin-core/format";
import type { BaseJobLog, PageBaseJobLogRequest } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_job_log";
import { BaseJobLogStatus } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_job_log";
import { t } from "@liujitcn/kratos-admin-core";
import { resolvePersistedMessage, resolvePersistedTaskOutput } from "../../../utils/persisted-message";

defineOptions({
  name: "BaseJobLog",
  inheritAttrs: false
});

const route = useRoute();
const proTable = ref<ProTableInstance>();
const dialogRef = ref<InstanceType<typeof ProDrawer>>();
const initialJobID = Number(route.query.jobId ?? 0);

const dialog = reactive({
  visible: false
});

/** 创建默认任务日志详情，避免弹窗切换时残留上一条记录。 */
function createDefaultDetail(): BaseJobLog {
  return {
    /** 任务日志ID */
    id: 0,
    /** 任务ID */
    job_id: 0,
    /** 执行参数 */
    input: "",
    /** 输出结果 */
    output: "",
    /** 错误信息 */
    error: "",
    /** 状态 */
    status: BaseJobLogStatus.BASE_JOB_LOG_STATUS_UNSPECIFIED,
    /** 消耗时间 */
    process_time: "",
    /** 执行时间 */
    execute_time: ""
  };
}

const detail = reactive<BaseJobLog>(createDefaultDetail());

/** 定时任务日志表格列配置。 */
const columns = computed<ColumnProps[]>(() => [
  {
    prop: "job_id",
    label: t("system.base.job.field.name"),
    minWidth: 180,
    search: {
      el: "select",
      defaultValue: initialJobID > 0 ? initialJobID : undefined,
      props: { clearable: true, filterable: true },
      order: 1
    },
    enum: requestBaseJobOptions
  },
  {
    prop: "status",
    label: t("common.field.status"),
    minWidth: 120,
    dictCode: "base_job_log_status",
    search: { el: "select" }
  },
  {
    prop: "execute_time",
    label: t("system.base.job.log.field.execute_time"),
    minWidth: 180,
    align: "center",
    search: {
      el: "date-picker",
      props: {
        type: "daterange",
        editable: false,
        class: "!w-[240px]",
        rangeSeparator: "~",
        startPlaceholder: t("common.placeholder.start_date"),
        endPlaceholder: t("common.placeholder.end_date"),
        valueFormat: "YYYY-MM-DD"
      }
    }
  },
  { prop: "process_time", label: t("system.base.job.log.field.process_time_ms"), minWidth: 130, align: "right" },
  {
    prop: "detailAction",
    label: t("common.field.action"),
    cellType: "actions",
    actions: [
      {
        label: t("common.action.view"),
        type: "primary",
        link: true,
        icon: InfoFilled,
        onClick: scope => handleOpenDialog((scope.row as BaseJobLog).id)
      }
    ]
  }
]);

watch(
  () => route.query.jobId,
  value => {
    const nextJobID = Number(value ?? 0);
    if (!proTable.value) return;
    if (nextJobID > 0) {
      proTable.value.searchParam.job_id = nextJobID;
      proTable.value.searchInitParam.job_id = nextJobID;
    } else {
      delete proTable.value.searchParam.job_id;
      delete proTable.value.searchInitParam.job_id;
    }
    proTable.value.search();
  }
);

/** 请求定时任务筛选选项。 */
async function requestBaseJobOptions() {
  const data = await defBaseJobService.OptionBaseJob({});
  return { data: data.list ?? [] };
}

/**
 * 请求定时任务日志列表。
 */
async function requestBaseJobLogTable(params: PageBaseJobLogRequest) {
  const data = await defBaseJobLogService.PageBaseJobLog(buildPageRequest(params));
  return { data: { list: data.base_job_logs ?? [], total: data.total } };
}

/**
 * 打开定时任务日志详情抽屉。
 */
async function handleOpenDialog(logId?: number) {
  resetDetail();
  try {
    await dialogRef.value?.open({
      load: () => (logId ? defBaseJobLogService.GetBaseJobLog({ id: logId }) : undefined),
      commit: data => {
        if (data) Object.assign(detail, data);
      }
    });
  } catch {
    dialogRef.value?.close();
  }
}

/**
 * 关闭定时任务日志详情抽屉。
 */
function handleCloseDialog() {
  dialogRef.value?.close();
  resetDetail();
}

/**
 * 重置任务日志详情，避免关闭后残留旧数据。
 */
function resetDetail() {
  Object.assign(detail, createDefaultDetail());
}
</script>

<style scoped>
.detail-container {
  max-height: 70vh;
  padding: 20px;
  overflow-y: auto;
  background: #ffffff;
  border-radius: var(--admin-page-radius);
}
.mt-4 {
  margin-top: 16px;
}
.code-block {
  max-height: 200px;
  padding: 12px;
  margin: 0;
  overflow: auto;
  background: #f5f7fa;
  border-radius: var(--admin-page-radius);
}
</style>

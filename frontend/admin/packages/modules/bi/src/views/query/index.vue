<template>
  <el-main class="bi-query-page" style="--el-main-padding: 0; flex: 0 1 auto; overflow: visible">
    <el-header class="bi-query-page__header" style="--el-header-height: auto; --el-header-padding: 0">
      <div class="bi-query-page__intro">
        <el-text tag="h2">{{ t("bi.query.subtitle") }}</el-text>
        <el-text tag="p">{{ t("bi.query.guide") }}</el-text>
      </div>
      <div>
        <el-button v-if="historyCollapsed" @click="historyCollapsed = false">{{ t("bi.query.history") }}</el-button
        ><el-button @click="router.push('/bi/card')">{{ t("bi.card.library") }}</el-button>
      </div>
    </el-header>
    <div class="bi-query-layout" :class="{ 'is-history-collapsed': historyCollapsed }">
      <SessionPanel
        v-if="!historyCollapsed"
        v-model:keyword="keyword"
        :active="activeRecord"
        :sessions="sessions"
        :editable="false" :deletable="true" :title="t('bi.query.history')" :search-placeholder="t('bi.query.search_history')"
        @change="item => selectRecord(Number(item.id))"
        @create="newQuestion"
        @action="handleRecordAction"
        @toggle-collapse="historyCollapsed = true"
      />
      <section class="bi-query-chat" :aria-label="t('bi.query.title')">
        <div class="bi-query-messages" aria-live="polite">
          <div v-if="submittedQuestion" class="bi-query-question">
            <div class="bi-query-bubble">{{ submittedQuestion }}</div>
            <el-button
              v-if="error"
              class="bi-query-question__retry"
              link
              type="primary"
              :disabled="loading"
              :aria-label="t('bi.query.retry')"
              @click="retryAsk"
            >
              {{ t("bi.query.retry") }}
            </el-button>
          </div>
          <el-skeleton v-if="loading" :rows="5" animated /><el-alert
            v-else-if="error"
            :title="error"
            type="error"
            show-icon
            :closable="false"
          /><template v-else-if="response"
            ><div class="bi-query-assistant">{{ t("bi.query.assistant") }}</div>
            <el-text tag="h3">{{ previewCard.name }}</el-text>
            <el-text tag="p">{{ t("bi.query.result_ready") }}</el-text>
            <div class="bi-query-facts">
              <el-text tag="p">
                {{ t("bi.card.source") }}：{{
                  sources.find(item => item.code === response?.query?.source_code)?.name || response.query?.source_code
                }}
              </el-text>
              <template v-if="querySummary">
                <el-text tag="p">{{ t("bi.card.dimensions") }}：{{ querySummary.dimensions }}</el-text>
                <el-text tag="p">{{ t("bi.card.measure") }}：{{ querySummary.measures }}</el-text>
                <el-text tag="p">{{ t("bi.refine.period") }}：{{ querySummary.period }}</el-text>
              </template>
            </div>
            <el-button link type="primary" @click="showTable = !showTable">{{
              t(showTable ? "bi.query.hide_details" : "bi.card.table_tab")
            }}</el-button
            ><el-table v-if="showTable" :data="tableRows" border stripe
              ><el-table-column
                v-for="(column, index) in response.result?.columns || []"
                :key="column.code"
                :prop="String(index)"
                :label="biColumnLabel(column)"
                min-width="120" /></el-table></template
          ><el-empty v-else :description="t('bi.query.empty')" />
        </div>
        <div class="bi-query-compose">
          <div class="bi-query-compose__input">
            <el-input
              v-model="question"
              type="textarea"
              :autosize="{ minRows: 2, maxRows: 5 }"
              :placeholder="t('bi.query.placeholder')"
              :aria-label="t('bi.query.placeholder')"
              :disabled="loading"
              :readonly="recording"
              @keydown.enter="handleInputEnter($event as KeyboardEvent)"
            />
            <div class="bi-query-compose__footer">
              <span role="status">{{
                recording
                  ? t("bi.query.recognizing_voice")
                  : sources.find(source => source.code === response?.query?.source_code)?.name
              }}</span>
              <div class="bi-query-compose__actions">
                <AiModelSelector
                  :model-providers="modelProviders"
                  :provider-id="selectedModel.provider_id"
                  :model-name="selectedModel.model_name"
                  :disabled="loading || loadingModels"
                  @change="handleModelChange"
                />
                <el-tooltip :content="t(recording ? 'bi.query.stop_voice_input' : 'bi.query.voice_input')" placement="top">
                  <el-button
                    class="admin-custom-button bi-query-compose__button"
                    :class="{ 'is-active': recording }"
                    native-type="button"
                    :disabled="loading"
                    :aria-pressed="recording"
                    :aria-label="t(recording ? 'bi.query.stop_voice_input' : 'bi.query.voice_input')"
                    @click="recording ? stopRecord() : startRecord()"
                  >
                    <el-icon :class="{ 'is-loading': recording }"
                      ><component :is="recording ? icons.Loading : icons.Microphone"
                    /></el-icon>
                  </el-button>
                </el-tooltip>
                <el-tooltip :content="t('bi.query.ask')" placement="top">
                  <el-button
                    class="admin-custom-button bi-query-compose__button bi-query-compose__button--send"
                    native-type="button"
                    :disabled="loading || loadingModels || recording || !question.trim()"
                    :aria-label="t('bi.query.ask')"
                    @click="ask"
                  >
                    <el-icon :class="{ 'is-loading': loading }"
                      ><component :is="loading ? icons.Loading : icons.Promotion"
                    /></el-icon>
                  </el-button>
                </el-tooltip>
              </div>
            </div>
          </div>
        </div>
      </section>
      <el-aside class="bi-query-preview" style="--el-aside-width: auto">
        <el-header style="--el-header-height: auto; --el-header-padding: 0">
          <el-text tag="h3">{{ t("bi.card.preview") }}</el-text>
        </el-header>
        <BiQueryRefinement
          v-if="response?.query && response.result?.query_record_id && activeSource"
          :source="activeSource"
          :query="response.query"
          :record-id="response.result.query_record_id"
          :disabled="loading || cardDialog"
          @busy="refining = $event"
          @applied="applyRefinement"
        />
        <BiDataCard
          v-if="response?.result && response.query"
          :card="previewCard"
          :preview-result="response.result"
          :source-name="sources.find(item => item.code === previewCard.source_code)?.name || previewCard.source_code"
          ><template #footer
            ><el-button link type="primary" :disabled="refining" @click="cardDialog = true">{{ t("bi.card.edit") }}</el-button
            ><el-button type="primary" :disabled="refining" @click="cardDialog = true">{{ t("bi.card.save_result") }}</el-button></template
          ></BiDataCard
        ><el-empty v-else :description="t('bi.card.preview_empty')" />
      </el-aside>
    </div>
    <BiCardFormDialog
      v-model="cardDialog"
      :sources="sources"
      :initial-query="response?.query"
      :initial-result="response?.result"
      :initial-title="previewCard.name"
      :initial-chart-type="previewCard.chart_type"
      @saved="loadHistory"
    />
  </el-main>
</template>
<script setup lang="ts">
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { formatDateTime } from "@liujitcn/kratos-admin-core/format";
import { computed, onBeforeUnmount, onDeactivated, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { t, useSpeechRecognition } from "@liujitcn/kratos-admin-core";
import AiModelSelector from "@liujitcn/kratos-admin-system/components/AiModelSelector/index.vue";
import {
  resolveModelSelection,
  saveModelSelection
} from "@liujitcn/kratos-admin-system/components/AiModelSelector/modelSelection";
import type { AiModelSelection } from "@liujitcn/kratos-admin-system/components/AiModelSelector/modelSelection";
import { defAiModelService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_provider";
import type { AiProviderModelOption } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_provider";
import SessionPanel from "@liujitcn/kratos-admin-system/components/AiSessionPanel/index.vue";
import BiDataCard from "../../components/BiDataCard.vue";
import BiCardFormDialog from "../../components/BiCardFormDialog.vue";
import BiQueryRefinement from "../../components/BiQueryRefinement.vue";
import { normalizeBiQueryResult, normalizeBiQuerySpec } from "../../bi-response";
import { biColumnLabel } from "../../bi-csv";
import { describeBiQuery } from "../../query-summary";
import { defBiQueryService } from "../../api/bi/admin/v1/bi_query";
import { defBiQueryRecordService } from "../../api/bi/admin/v1/bi_query_record";
import type { BiQueryRecord } from "../../rpc/bi/admin/v1/bi_query_record";
import type { AskBiQueryResponse, BiQuerySpec, BiSourceDescriptor } from "../../rpc/bi/admin/v1/bi_query";
import type { BiCard } from "../../rpc/bi/admin/v1/bi_card";
defineOptions({ name: "BiQuery", inheritAttrs: false });
const route = useRoute(),
  router = useRouter();
const icons = { Promotion, Microphone, Loading };
const question = ref(""),
  submittedQuestion = ref(""),
  loading = ref(false),
  error = ref(""),
  sources = ref<BiSourceDescriptor[]>([]),
  response = ref<AskBiQueryResponse>(),
  records = ref<BiQueryRecord[]>([]),
  keyword = ref(""),
  activeRecord = ref(""),
  historyCollapsed = ref(false),
  cardDialog = ref(false),
  showTable = ref(false);
const modelProviders = ref<AiProviderModelOption[]>([]),
  selectedModel = ref<AiModelSelection>({ provider_id: 0, model_name: "" }),
  loadingModels = ref(true);
let request = 0,
  historyRequest = 0,
  voiceBaseText = "";
let searchTimer: ReturnType<typeof setTimeout> | undefined;
const sessions = computed(() => records.value.map(item => {
  const source = sources.value.find(source => source.code === item.source_code);
  let summary = source?.name || item.source_code;
  if (!item.error_msg && item.query_json) {
    try {
      const spec = normalizeBiQuerySpec(JSON.parse(item.query_json) as BiQuerySpec);
      const { dimensions, period } = describeBiQuery(spec, t, source);
      summary = [dimensions, period, summary].filter(Boolean).join(" · ");
    } catch {
      // 旧记录无法解析时仍保留原问题和来源。
    }
  }
  return { id: String(item.id), title: item.question, summary: [summary, item.created_at && formatDateTime(item.created_at)].filter(Boolean).join(" · ") };
}));
const {
  loading: recording,
  start: startRecord,
  stop: stopRecord
} = useSpeechRecognition({
  onStart: () => {
    voiceBaseText = question.value;
  },
  onResult: text => {
    question.value = [voiceBaseText, text].filter(Boolean).join(" ");
  },
  onError: cause => {
    const key =
      cause.code === -1
        ? "bi.query.voice_unsupported"
        : ["not-allowed", "service-not-allowed", "permission-denied"].includes(cause.error ?? "")
          ? "bi.query.microphone_denied"
          : "bi.query.voice_failed";
    ElMessage.warning(t(key));
  }
});

const activeSource = computed(() => sources.value.find(source => source.code === response.value?.query?.source_code));
const querySummary = computed(() => {
  const value = response.value;
  return value?.query && describeBiQuery(value.query, t, activeSource.value, value.result?.columns);
});
const refining = ref(false);

/** 使用调整后的记录更新明细、图表和建卡来源。 */
function applyRefinement(next: AskBiQueryResponse) {
  if (!next.query || !next.result?.query_record_id) return;
  response.value = { ...next, title: describeBiQuery(next.query, t, activeSource.value, next.result.columns).title };
  activeRecord.value = String(next.result.query_record_id);
  void loadHistory();
}

const previewCard = computed<BiCard>(() => ({
  id: 0,
  tenant_id: 0,
  project_id: 0,
  owner_id: 0,
  name: (response.value?.query?.grouping_options?.length ? querySummary.value?.title : response.value?.title) || t("bi.query.result"),
  source_code: response.value?.query?.source_code || "",
  query: response.value?.query,
  chart_type: response.value?.query?.dimensions.length ? response.value.chart_type || "bar" : response.value?.chart_type || "metric",
  chart_json: "",
  query_record_id: response.value?.result?.query_record_id || 0,
  refresh_seconds: 0,
  is_shared: false,
  updated_at: "",
  category: "mine",
  can_edit: true,
  version: 0,
  validation_query_record_id: 0,
  execution_kind: "",
  source_version: 0,
  can_edit_metrics: false,
  metric_definitions: [],
  sql: "",
  sync_summary: undefined,
  columns: response.value?.result?.columns ?? []
}));
const tableRows = computed(() =>
  (response.value?.result?.rows || []).map(row => Object.fromEntries(row.values.map((value, index) => [String(index), value])))
);
/** Enter发送、Shift+Enter换行，输入法选字不提交。 */
function handleInputEnter(event: KeyboardEvent) {
  if (event.shiftKey || event.isComposing || event.keyCode === 229) return;
  event.preventDefault();
  void ask();
}
/** 发起真实语义问数并关联服务端生成的结果记录。 */
async function ask() {
  if (refining.value) return;
  if (!question.value.trim() || loading.value || loadingModels.value || recording.value) return;
  const current = ++request;
  submittedQuestion.value = question.value;
  question.value = "";
  response.value = undefined;
  activeRecord.value = "";
  error.value = "";
  loading.value = true;
  showTable.value = false;
  try {
    const result = await defBiQueryService.AskBiQuery({ question: submittedQuestion.value, ...selectedModel.value });
    if (current !== request) return;
    response.value = result;
    activeRecord.value = String(result.result?.query_record_id || "");
    await loadHistory();
  } catch (cause) {
    if (current === request) {
      error.value = resolveAskError(cause);
      await loadHistory();
      if (current === request) {
        const failedRecord = records.value.find(
          item => item.question === submittedQuestion.value && Boolean(item.error_msg)
        );
        activeRecord.value = failedRecord ? String(failedRecord.id) : "";
      }
    }
  } finally {
    if (current === request) loading.value = false;
  }
}
/** 重试当前失败的问数并更新原记录。 */
async function retryAsk() {
  if (!submittedQuestion.value || !activeRecord.value || loading.value || loadingModels.value) return;
  const current = ++request;
  stopRecord();
  loading.value = true;
  error.value = "";
  response.value = undefined;
  showTable.value = false;
  try {
    const result = await defBiQueryService.RetryBiQuery({ id: Number(activeRecord.value), ...selectedModel.value });
    if (current !== request) return;
    response.value = result;
    await loadHistory();
  } catch (cause) {
    if (current === request) error.value = resolveAskError(cause);
  } finally {
    if (current === request) loading.value = false;
  }
}
/** 左侧历史仅展示当前用户的自然语言问数，搜索仍由服务端过滤。 */
async function loadHistory() {
  const current = ++historyRequest;
  try {
    const result = await defBiQueryRecordService.PageBiQuery({
      question: keyword.value,
      status: undefined,
      source_code: "",
      page_num: 1,
      page_size: 100
    });
    if (current === historyRequest) records.value = result.queries || [];
  } catch (cause) {
    ElMessage.error(resolveAskError(cause));
  }
}
/** 恢复历史问题和完整类型化结果，切换记录时丢弃旧请求。 */
async function selectRecord(id: number) {
  if (!Number.isSafeInteger(id) || id <= 0) return;
  const current = ++request;
  stopRecord();
  loading.value = true;
  error.value = "";
  response.value = undefined;
  activeRecord.value = String(id);
  showTable.value = false;
  try {
    const item = await defBiQueryRecordService.GetBiQuery({ id });
    if (current !== request) return;
    submittedQuestion.value = item.question;
    if (!item.result) {
      error.value = item.error_msg || t("bi.query.error");
      return;
    }
    const spec = normalizeBiQuerySpec(JSON.parse(item.query_json) as BiQuerySpec);
    const source = sources.value.find(item => item.code === spec.source_code);
    response.value = {
      query: spec,
      result: normalizeBiQueryResult(item.result),
      title: describeBiQuery(spec, t, source, item.result.columns).title,
      chart_type: item.chart_type || (spec.dimensions.length ? "bar" : "metric")
    };
  } catch (cause) {
    if (current === request) error.value = resolveAskError(cause);
  } finally {
    if (current === request) loading.value = false;
  }
}
/** 新问题只清空当前输入与预览，不删除已有记录。 */
function newQuestion() {
  refining.value = false;
  request++;
  stopRecord();
  loading.value = false;
  submittedQuestion.value = "";
  question.value = "";
  response.value = undefined;
  activeRecord.value = "";
  error.value = "";
}

/** 处理问数记录菜单操作，目前仅支持删除。 */
function handleRecordAction(payload: { action: string; item: { id: string; title: string } }) {
  if (payload.action !== "delete") return;
  void deleteRecord(payload.item);
}

/** 删除问数记录并刷新历史；已保存为卡片的记录由后端拒绝，删除当前记录时清空预览。 */
async function deleteRecord(item: { id: string; title: string }) {
  try {
    await confirmAction(t("bi.query.delete_confirm", { question: item.title }), { title: t("common.action.delete") });
  } catch {
    return;
  }
  try {
    await defBiQueryRecordService.DeleteBiQuery({ id: Number(item.id) });
    if (activeRecord.value === item.id) newQuestion();
  } catch (cause) {
    ElMessage.error(resolveAskError(cause));
  }
  await loadHistory();
}
/** 加载与 AI 助手一致的模型选项，并恢复仍可用的本地选择。 */
async function loadModels() {
  loadingModels.value = true;
  try {
    const result = await defAiModelService.ListAiProviderModelOptions({});
    modelProviders.value = result.providers ?? [];
    selectedModel.value = resolveModelSelection(modelProviders.value);
  } catch (cause) {
    error.value = resolveAskError(cause);
  } finally {
    loadingModels.value = false;
  }
}

/** 更新本次问数的模型，同时保存为 AI 助手和 BI 共用的本地选择。 */
function handleModelChange(providerId: number, modelName: string) {
  selectedModel.value = { provider_id: providerId, model_name: modelName };
  saveModelSelection(selectedModel.value);
}

/** 优先展示服务端返回的业务错误信息，请求失败时回退到通用错误文案。 */
function resolveAskError(cause: unknown) {
  const responseData = (cause as { response?: { data?: { message?: string } } })?.response?.data;
  if (typeof responseData?.message === "string" && responseData.message) return responseData.message;
  return cause instanceof Error ? cause.message : t("bi.query.error");
}

watch(keyword, () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => void loadHistory(), 250);
});
watch(
  () => route.query.record_id,
  value => {
    if (value) void selectRecord(Number(value));
  },
  { immediate: true }
);
onMounted(async () => {
  await Promise.all([loadHistory(), loadModels()]);
  try {
    sources.value = (await defBiQueryService.ListBiSources({})).sources;
  } catch (cause) {
    error.value = resolveAskError(cause);
  }
});
onDeactivated(() => {
  request++;
  loading.value = false;
  stopRecord();
});
onBeforeUnmount(() => {
  request++;
  historyRequest++;
  clearTimeout(searchTimer);
  stopRecord();
});
</script>
<style scoped>
.bi-query-page {
  padding: 12px 22px 20px;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--admin-page-radius);
  min-width: 0;
}
.bi-query-page__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px 16px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.bi-query-page__intro {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 12px;
}
.bi-query-page__header h2 {
  margin: 0;
  font-size: 22px;
  font-weight: 500;
}
.bi-query-page__header p {
  margin: 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.bi-query-page__header > div:last-child {
  display: flex;
  gap: 8px;
}
.bi-query-layout {
  display: grid;
  grid-template-columns: 260px minmax(0, 7fr) minmax(0, 3fr);
  height: calc(100vh - 250px);
  min-height: 580px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: var(--admin-page-radius);
}
.bi-query-layout.is-history-collapsed {
  grid-template-columns: minmax(0, 7fr) minmax(0, 3fr);
}
.bi-query-chat {
  display: flex;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  padding: 18px;
}
.bi-query-messages {
  flex: 1;
  min-height: 0;
  overflow: auto;
  font-size: 14px;
}
.bi-query-bubble {
  flex: 1 1 auto;
  min-width: 0;
  padding: 12px 15px;
  border-radius: var(--admin-page-radius);
  background: var(--el-fill-color-light);
}
.bi-query-question {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
  margin-bottom: 22px;
}
.bi-query-question__retry {
  flex: 0 0 auto;
  margin-top: 8px;
}
@media (hover: hover) and (pointer: fine) {
  .bi-query-question__retry {
    opacity: 0;
    pointer-events: none;
    transition: opacity 0.2s ease;
  }
  .bi-query-question:hover .bi-query-question__retry,
  .bi-query-question:focus-within .bi-query-question__retry {
    opacity: 1;
    pointer-events: auto;
  }
}
.bi-query-assistant {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.bi-query-messages h3 {
  font-size: 16px;
  font-weight: 500;
}
.bi-query-facts {
  border-left: 2px solid var(--el-border-color);
  padding-left: 12px;
  color: var(--el-text-color-secondary);
  font-size: 13px;
  margin: 16px 0;
}
.bi-query-facts p {
  margin: 7px 0;
}
.bi-query-preview {
  padding: 18px 14px;
  border-left: 1px solid var(--el-border-color-lighter);
  background: var(--el-fill-color-lighter);
  overflow: auto;
  min-width: 0;
}
.bi-query-preview h3 {
  font-size: 14px;
  font-weight: 500;
  margin: 0 0 18px;
}
.bi-query-compose {
  flex-shrink: 0;
  margin-top: auto;
  padding-top: 24px;
}
.bi-query-compose__input {
  padding: 8px 10px 10px;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--el-border-color);
  border-radius: var(--admin-page-radius);
  transition: border-color 0.2s ease;
}
.bi-query-compose__input:focus-within {
  border-color: var(--el-color-primary);
}
.bi-query-compose__input :deep(.el-textarea__inner) {
  min-height: 64px;
  padding: 8px 10px;
  font-size: 14px;
  line-height: 22px;
  resize: none;
  background: transparent;
  box-shadow: none;
}
.bi-query-compose__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 10px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.bi-query-compose__actions {
  display: inline-flex;
  flex: 0 1 auto;
  min-width: 0;
  align-items: center;
  gap: 8px;
}
.bi-query-compose__footer > span {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bi-query-compose__button {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  color: var(--admin-page-text-secondary);
  cursor: pointer;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--el-border-color);
  border-radius: var(--admin-page-radius);
  transition:
    color 0.2s ease,
    border-color 0.2s ease,
    background-color 0.2s ease,
    opacity 0.2s ease;
}
.bi-query-compose__button:hover,
.bi-query-compose__button.is-active,
.bi-query-compose__button--send {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary-light-5);
}
.bi-query-compose__button:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

@media (max-width: 1180px) {
  .bi-query-layout {
    grid-template-columns: 240px minmax(0, 1fr);
    height: auto;
  }
  .bi-query-layout.is-history-collapsed {
    grid-template-columns: 1fr;
  }
  .bi-query-layout :deep(.agent-session-panel) {
    display: flex;
    max-height: 560px;
  }
  .bi-query-chat {
    min-height: 500px;
  }
  .bi-query-preview {
    grid-column: 1/-1;
    border-left: 0;
    border-top: 1px solid var(--el-border-color-light);
  }
}
@media (max-width: 650px) {
  .bi-query-page {
    padding: 12px 14px 14px;
  }
  .bi-query-layout {
    grid-template-columns: 1fr;
  }
  .bi-query-layout :deep(.agent-session-panel) {
    max-height: 220px;
    border-right: 0;
    border-bottom: 1px solid var(--el-border-color-light);
  }
  .bi-query-chat {
    padding: 14px;
    min-height: 450px;
  }
  .bi-query-compose__actions {
    min-width: 0;
    flex-shrink: 1;
  }
  .bi-query-compose__button {
    flex-shrink: 0;
  }
}
</style>

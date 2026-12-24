<template>
  <div class="ai-page" :class="{ 'is-session-collapsed': sessionPanelCollapsed }">
    <AssistantNavigation
      v-model:keyword="sessionKeyword"
      :active="activeSessionID"
      :sessions="filteredSessions"
      :collapsed="sessionPanelCollapsed"
      :mobile="mobile"
      :view="assistantView"
      :pending="pendingAutomationCount"
      @view="handleAssistantView"
      @change="handleSessionChange"
      @action="handleSessionAction"
      @create="handleCreateSession"
      @toggle="toggleSessionPanel"
    />
    <ChatPanel
      v-show="assistantView === 'chat'"
      ref="chatPanel"
      :draft="drafts[activeSessionID]"
      @draft-change="handleDraftChange"
      @continue-result="continueResult"
      @retry-history="retryHistory"
      @recover-reply="recoverReply"
      :active-session="activeSession"
      :messages="currentMessages"
      :history-loading="currentHistoryLoading"
      :history-error="historyErrors[activeSessionID]"
      :continuing-result="continuingResult"
      :sending="currentSessionSending"
      :shortcuts="starterShortcuts"
      :loading-shortcuts="loadingShortcuts"
      :model-providers="modelProviders"
      :provider-id="selectedProviderId"
      :model-name="selectedModelName"
      :knowledge-options="knowledgeOptions"
      :knowledge-ids="selectedKnowledgeIds"
      @submit="handleSubmit"
      @stop="handleStopGeneration"
      @model-change="handleModelChange"
      @knowledge-change="handleKnowledgeChange"
      @message-action="handleMessageAction"
      @message-edit="handleEditMessage"
      @approval-decision="handleApprovalDecision"
    >
      <template #flow-blocks="{ message, activeFlowMessageId }">
        <AiFlowBlocks
          v-if="message.blocks?.length"
          :message="message"
          :active-flow-message-id="activeFlowMessageId"
          :renderers="aiFlowBlockRenderers"
          @flow-action="handleFlowAction"
          @fill-draft="text => chatPanel?.fillDraft(text)"
        />
      </template>
    </ChatPanel>
    <AutomationPanel
      ref="automationPanel"
      v-show="assistantView === 'automations'"
      :active="assistantView === 'automations'"
      :mobile="mobile"
      :model-providers="modelProviders"
      :knowledge-options="knowledgeOptions"
      :plugins="plugins"
      :connections="connections"
      :provider-id="selectedProviderId"
      :model-name="selectedModelName"
      :knowledge-ids="selectedKnowledgeIds"
      :selected-plugins="activeSession?.plugins || []"
      @pending="pendingAutomationCount = $event"
      @result="openResultSession"
      @session="openDiscussion"
    />
    <FilePanel ref="filePanelRef" v-show="assistantView === 'files'" />
    <PluginPanel
      v-show="assistantView === 'plugins'"
      :workspace-key="workspaceKey"
      :plugins="plugins"
      :connections="connections"
      :mobile="mobile"
      :loading="pluginsLoading"
      :error="pluginsError"
      :can-manage-tools="pluginCapabilities.can_manage_tools"
      :can-manage-catalog="pluginCapabilities.can_manage_catalog"
      :can-create-private="pluginCapabilities.can_create_private"
      @refresh="loadPlugins"
      @select="addSessionPlugin"
    />
    <AiMemoryPanel v-show="assistantView === 'memory'" />
  </div>
</template>

<script setup lang="ts">
import { confirmAction } from "@liujitcn/kratos-admin-core/utils";
import { copyText } from "@liujitcn/kratos-admin-core/utils";
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { ElMessage, ElMessageBox } from "element-plus";
import { getCurrentLocale, resolveRequestErrorMessage, t } from "@liujitcn/kratos-admin-core";
import { useUserStore } from "@liujitcn/kratos-admin-core/stores/runtime";
import { getAdminAiFlowBlockRenderers } from "@liujitcn/kratos-admin-system";
import { defAiMessageService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_message";
import { defAiSessionService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_session";
import { defAiToolService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_tool";
import { defAiModelService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_provider";
import { defAiKnowledgeService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_knowledge";
import { defAiMemoryService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_memory";
import { serializeRememberedContent } from "@liujitcn/kratos-admin-system/components/ai/memory";
import type { AiAction } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_message";
import type { AiSession } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_session";
import type { AiShortcut } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_tool";
import { AiMessageStatus } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_session";
import { Terminal } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_tool";
import AiFlowBlocks from "@liujitcn/kratos-admin-system/components/ai/AiFlowBlocks.vue";
import { useAiChatState } from "@liujitcn/kratos-admin-system/components/ai/useAiChatState";
import ChatPanel from "@liujitcn/kratos-admin-system/components/ai/ChatPanel.vue";
import { useMediaQuery } from "@vueuse/core";
import { defAiPluginService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_plugin";
import { defAiAutomationService } from "@liujitcn/kratos-admin-system/api/base/v1/ai_automation";
import type { AiPlugin, AiPluginConnection, AiPluginSelection } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_plugin";
import { useAiChatStream } from "@liujitcn/kratos-admin-system/components/ai/useAiChatStream";
import AssistantNavigation from "./workspace/AssistantNavigation.vue";
import AiMemoryPanel from "../memory/index.vue";
import AutomationPanel from "@liujitcn/kratos-admin-system/components/ai/workspace/AutomationPanel.vue";
import FilePanel from "@liujitcn/kratos-admin-system/components/ai/workspace/FilePanel.vue";
import PluginPanel from "@liujitcn/kratos-admin-system/components/ai/workspace/PluginPanel.vue";
import {
  isAssistantView,
  pluginSelectionKey,
  type AssistantView
} from "@liujitcn/kratos-admin-system/components/ai/workspace/state";
import {
  createLocalUserMessage,
  createThinkingMessage,
  markAIMessageRegenerating,
  markSpeakingMessage,
  normalizeMessageList,
  normalizeSession,
  normalizeSessionList,
  replacePendingMessages,
  sortMessages
} from "./message";
import {
  resolveModelSelection,
  saveModelSelection
} from "@liujitcn/kratos-admin-system/components/AiModelSelector/modelSelection";
import type { ChatMessageAction, ChatMessageEditPayload, ChatMessageItem, SessionAction, SubmitPayload } from "./types";
import { AiMemoryScopeType, AiMemoryType } from "@liujitcn/kratos-admin-system/rpc/base/v1/ai_memory";

defineOptions({
  name: "AiChat"
});

const mobile = useMediaQuery("(max-width: 768px)");
const route = useRoute();
const { tenant_id, user_name } = useUserStore().userInfo;
const workspaceKey = `kratos-admin:ai:workspace:${JSON.stringify([tenant_id, user_name, route.fullPath])}`;
const restoredWorkspace = readWorkspacePosition();
const assistantView = ref<AssistantView>(resolveAssistantView(restoredWorkspace?.view ?? route.query.view));
const filePanelRef = ref<InstanceType<typeof FilePanel>>();
const pendingAutomationCount = ref(0);
const automationPanel = ref<InstanceType<typeof AutomationPanel>>();
const chatPanel = ref<InstanceType<typeof ChatPanel>>();
const continuingResult = ref(false);
const plugins = ref<AiPlugin[]>([]),
  connections = ref<AiPluginConnection[]>([]);
const pluginCapabilities = ref({ can_manage_tools: false, can_manage_catalog: false, can_create_private: false });
const pluginsLoading = ref(false),
  pluginsError = ref("");
const savingPlugins = ref(false),
  pluginSelection = ref<AiPluginSelection[]>([]);

const {
  drafts,
  activeSessionID,
  loadingSessions,
  loadingShortcuts,
  sessions,
  starterShortcuts,
  modelProviders,
  selectedProviderId,
  selectedModelName,
  knowledgeOptions,
  selectedKnowledgeIds,
  messages,
  activeSession,
  currentMessages,
  currentSessionSending,
  isSessionSending,
  setSessionSending,
  upsertSession
} = useAiChatState();

const aiStream = useAiChatStream({
  messages,
  setSessionSending,
  onSession: session => upsertSession(normalizeSession(session)),
  onError: error => ElMessage.error(error.message)
});

const sessionKeyword = ref("");
const sessionPanelCollapsed = ref(false);
/** 每个会话最近一次消息列表请求的序号，用于丢弃晚到的旧列表响应。 */
const loadMessagesSeq = new Map<string, number>();
const historyLoading = ref<Record<string, boolean>>({});
const historyErrors = ref<Record<string, string>>({});
const currentHistoryLoading = computed(() => loadingSessions.value || Boolean(historyLoading.value[activeSessionID.value]));
let speakingMessageID = "";
let createSessionPromise: Promise<string | undefined> | undefined;
let loadSessionsPromise: Promise<void> | undefined;

const filteredSessions = computed(() => {
  const keyword = sessionKeyword.value.trim();
  if (!keyword) return sessions.value;
  return sessions.value.filter(item => item.title.includes(keyword) || item.summary.includes(keyword));
});

const pluginTerminal = computed(() =>
  assistantView.value === "automations" ? Terminal.TERMINAL_ADMIN : (activeSession.value?.terminal ?? Terminal.TERMINAL_ADMIN)
);

const aiFlowBlockRenderers = getAdminAiFlowBlockRenderers();

/** 将外部入口的查询参数转换为助手工作区视图。 */
function resolveAssistantView(value: unknown): AssistantView {
  return typeof value === "string" && isAssistantView(value) ? value : "chat";
}

/** 切换助手工作台功能。 */
function handleAssistantView(view: AssistantView) {
  assistantView.value = view;
}

/** 读取当前账号、入口和标签页上次打开的位置。 */
function readWorkspacePosition(): { view?: unknown; sessionID?: unknown } | undefined {
  try {
    return JSON.parse(window.sessionStorage.getItem(workspaceKey) ?? "null") ?? undefined;
  } catch {
    return undefined;
  }
}

/** 切换会话时同步当前活动会话。 */
function handleSessionChange(item: AiSession) {
  assistantView.value = "chat";
  activeSessionID.value = item.id;
  if (isSessionSending(item.id) && messages.value[item.id]?.length) return;
  void loadMessages(item.id);
}

/** 切换会话侧栏折叠状态。 */
function toggleSessionPanel() {
  sessionPanelCollapsed.value = !sessionPanelCollapsed.value;
}

/** 处理会话项菜单动作，接入真实重命名与删除接口。 */
async function handleSessionAction(payload: { action: SessionAction; item: AiSession }) {
  try {
    if (payload.action === "rename") {
      await handleRenameSession(payload.item);
      return;
    }
    await handleDeleteSession(payload.item);
  } catch (error) {
    if (error === "cancel" || error === "close") {
      ElMessage.info(t("system.ai.chat.message.action_canceled"));
    }
  }
}

/** 主动创建新的会话，并切换到刚创建的会话。 */
async function handleCreateSession() {
  const sessionID = activeSessionID.value ? await createSession() : await ensureActiveSession();
  if (!sessionID) return;
  assistantView.value = "chat";
  activeSessionID.value = sessionID;
  messages.value[sessionID] = [];
  ElMessage.success(t("system.ai.chat.message.conversation_created"));
}

/** 提交用户输入并同步消息流。 */
async function handleSubmit(payload: SubmitPayload) {
  const sourceSessionID = activeSessionID.value;
  const draft = drafts.value[sourceSessionID];
  try {
    const acceptedSessionID = await sendAiPayload(payload);
    if (!acceptedSessionID || payload.action || !draft) return;
    if (drafts.value[acceptedSessionID] === draft) delete drafts.value[acceptedSessionID];
  } catch (error) {
    ElMessage.error(resolveRequestErrorMessage(error, t("system.ai.chat.message.request_failed")));
  }
}

/** 处理业务模块提供的结构化流程动作。 */
async function handleFlowAction(action: AiAction, label?: string) {
  const sessionID = activeSessionID.value;
  if (!sessionID || isSessionSending(sessionID)) return;
  await sendAiPayload({
    text: label || t("system.ai.chat.action.continue"),
    attachments: [],
    action
  });
}

/** 执行真实发送流程，复用于输入框提交和本地失败重发。 */
async function sendAiPayload(payload: SubmitPayload) {
  const sessionID = activeSessionID.value || await ensureActiveSession();
  if (!sessionID || historyLoading.value[sessionID] || historyErrors.value[sessionID] ||
      !selectedProviderId.value || !selectedModelName.value) return "";
  // 同一个会话内仍然串行发送，避免历史上下文和消息顺序被并发请求打乱。
  if (isSessionSending(sessionID) || sessions.value.find(item => item.id === sessionID)?.read_only) return "";
  if ((messages.value[sessionID] ?? []).some(item => item.recovery === "disconnected")) return "";
  if ((messages.value[sessionID] ?? []).some(item => item.status === AiMessageStatus.AI_MESSAGE_STATUS_WAITING_APPROVAL)) {
    ElMessage.warning(t("system.ai.chat.approval.pending"));
    return "";
  }

  // 使该会话仍在途的消息列表请求失效，避免其晚到后整体覆盖刚发送的本地气泡。
  invalidateLoadMessages(sessionID);
  const localUserMessage = createLocalUserMessage(payload);
  const thinkingMessage = createThinkingMessage({ sessionID });
  messages.value[sessionID] = sortMessages([...(messages.value[sessionID] ?? []), localUserMessage, thinkingMessage]);
  setSessionSending(sessionID, true);
  void aiStream.run(sessionID, payload, {
    providerID: selectedProviderId.value,
    modelName: selectedModelName.value,
    knowledgeBaseIDs: selectedKnowledgeIds.value
  });
  return sessionID;
}

/** 请求服务端停止当前会话正在进行的生成，终态由流式事件或只读补读带回。 */
async function handleStopGeneration() {
  const sessionID = activeSessionID.value;
  if (!sessionID || !isSessionSending(sessionID)) return;
  await aiStream.stop(sessionID);
}

/** 处理聊天气泡上的重试、分支、朗读、复制和删除操作。 */
async function handleMessageAction(payload: { action: ChatMessageAction; item: ChatMessageItem }) {
  if (payload.action === "copy") {
    await handleCopyMessage(payload.item);
    return;
  }
  if (payload.action === "delete") {
    await handleDeleteMessage(payload.item);
    return;
  }
  if (payload.action === "branch") {
    await handleBranchMessage(payload.item);
    return;
  }
  if (payload.action === "speak") {
    handleSpeakMessage(payload.item);
    return;
  }
  if (payload.action === "remember") {
    await handleRememberMessage(payload.item);
    return;
  }
  await handleRetryMessage(payload.item);
}

/** 将用户明确选择的助手回复保存为个人长期记忆。 */
async function handleRememberMessage(item: ChatMessageItem) {
  if (item.role !== "ai" || !item.content || item.localOnly || !/^[1-9]\d*$/.test(String(item.id))) return;
  try {
    await confirmAction(t("system.ai.memory.confirm.remember"));
  } catch {
    return;
  }
  await defAiMemoryService.CreateAiMemory({
    scope_type: AiMemoryScopeType.AI_MEMORY_SCOPE_TYPE_USER,
    scope_id: "",
    memory_type: AiMemoryType.AI_MEMORY_TYPE_FACT,
    memory_key: `assistant_message_${item.id}`.slice(0, 128),
    content_json: serializeRememberedContent(item.content, String(item.id)),
    display_content: item.content.slice(0, 2000),
    importance: 50,
    expires_at: undefined,
    source_session_id: activeSessionID.value,
    source_message_id: String(item.id)
  });
  ElMessage.success(t("system.ai.memory.message.remembered"));
}

/** 编辑当前用户消息文本，并重新生成同一轮助手输出。 */
async function handleEditMessage(payload: ChatMessageEditPayload) {
  const sessionID = activeSessionID.value;
  const messageID = String(payload.item.id ?? "");
  if (!sessionID || isSessionSending(sessionID) || !messageID || payload.item.role !== "user" || payload.item.localOnly) return;

  setSessionSending(sessionID, true);
  stopSpeaking();
  const previous = messages.value[sessionID] ?? [];
  try {
    invalidateLoadMessages(sessionID);
    const updatedUserMessages = previous.map<ChatMessageItem>(message => {
      if (String(message.id) !== messageID || message.role !== "user") return message;
      return {
        ...message,
        content: payload.content,
        input_content: {
          kind: message.input_content?.kind || "text",
          content: payload.content
        }
      };
    });
    messages.value[sessionID] = markAIMessageRegenerating(updatedUserMessages, sessionID, messageID);

    const response = await defAiMessageService.UpdateAiMessage({
      session_id: sessionID,
      message_id: messageID,
      content: payload.content
    });
    const currentMessages = messages.value[sessionID] ?? [];
    messages.value[sessionID] = replacePendingMessages(currentMessages, normalizeMessageList(response.messages));
    if (response.session) upsertSession(normalizeSession(response.session));
    ElMessage.success(t("system.ai.chat.message.updated_and_regenerated"));
  } catch (error) {
    messages.value[sessionID] = previous;
    await loadMessages(sessionID, { force: true });
    const message = error instanceof Error ? error.message : t("system.ai.chat.message.update_failed");
    ElMessage.error(message);
  } finally {
    setSessionSending(sessionID, false);
  }
}

/** 提交当前用户的审批决定，并用恢复结果替换原消息。 */
async function handleApprovalDecision(item: ChatMessageItem, approved: boolean) {
  const sessionID = activeSessionID.value;
  const approvalID = item.output_content?.approval?.id;
  if (!sessionID || !approvalID || isSessionSending(sessionID)) return;
  setSessionSending(sessionID, true);
  invalidateLoadMessages(sessionID);
  try {
    const response = await defAiMessageService.DecideAiToolApproval({
      session_id: sessionID,
      message_id: item.id,
      approval_id: approvalID,
      approved
    });
    messages.value[sessionID] = replacePendingMessages(messages.value[sessionID] ?? [], normalizeMessageList(response.messages));
    if (response.session) upsertSession(normalizeSession(response.session));
  } catch (error) {
    await loadMessages(sessionID, { force: true });
    ElMessage.error(error instanceof Error ? error.message : t("system.ai.chat.approval.failed"));
  } finally {
    setSessionSending(sessionID, false);
    void automationPanel.value?.refresh();
  }
}

/** 复制当前消息正文，保留用户原始输入或助手 Markdown 文本。 */
async function handleCopyMessage(item: ChatMessageItem) {
  try {
    await copyText(String(item.content ?? ""));
    ElMessage.success(t("system.ai.chat.message.message_copied"));
  } catch {
    ElMessage.error(t("system.ai.chat.message.copy_unsupported"));
  }
}

/** 删除当前会话中的消息，并同步后端持久化状态。 */
async function handleDeleteMessage(item: ChatMessageItem) {
  const sessionID = activeSessionID.value;
  if (!sessionID) return;
  if (speakingMessageID === resolveMessageBubbleKey(item)) {
    stopSpeaking();
  }
  if (item.localOnly) {
    const messageKey = resolveMessageBubbleKey(item);
    messages.value[sessionID] = (messages.value[sessionID] ?? []).filter(message => {
      if (item.role === "user") return !message.localOnly;
      return resolveMessageBubbleKey(message) !== messageKey;
    });
    ElMessage.success(t("system.ai.chat.message.message_deleted"));
    return;
  }
  await defAiMessageService.DeleteAiMessage({
    session_id: sessionID,
    message_id: String(item.id)
  });
  messages.value[sessionID] = (messages.value[sessionID] ?? []).filter(message => String(message.id) !== String(item.id));
  ElMessage.success(t("system.ai.chat.message.message_deleted"));
}

/** 重试失败的一轮消息，或重新生成助手输出。 */
async function handleRetryMessage(item: ChatMessageItem) {
  const sessionID = activeSessionID.value;
  if (!sessionID || isSessionSending(sessionID)) return;

  try {
    let response;
    if (item.localOnly) {
      const payload = resolveLocalRetryPayload(item);
      if (!payload) {
        ElMessage.warning(t("system.ai.chat.message.local_retry_missing"));
        return;
      }
      if (await sendAiPayload(payload)) {
        messages.value[sessionID] = (messages.value[sessionID] ?? []).filter(message => message.key !== item.key);
        delete drafts.value[sessionID];
      }
      return;
    }
    setSessionSending(sessionID, true);
    if (item.role === "user") {
      if (item.status !== AiMessageStatus.AI_MESSAGE_STATUS_FAILED) {
        ElMessage.warning(t("system.ai.chat.message.retry_failed_only"));
        return;
      }
      response = await defAiMessageService.RetryAiUserMessage({
        session_id: sessionID,
        message_id: String(item.id)
      });
    } else {
      messages.value[sessionID] = markAIMessageRegenerating(messages.value[sessionID] ?? [], sessionID, String(item.id));
      response = await defAiMessageService.RegenerateAiMessage({
        session_id: sessionID,
        message_id: String(item.id)
      });
    }
    const current = messages.value[sessionID] ?? [];
    messages.value[sessionID] = replacePendingMessages(current, normalizeMessageList(response.messages));
    if (response.session) upsertSession(normalizeSession(response.session));
    if (item.role === "user") delete drafts.value[sessionID];
    ElMessage.success(item.role === "user" ? t("system.ai.chat.message.resent") : t("system.ai.chat.message.regenerated"));
  } catch (error) {
    if (item.role !== "user") await loadMessages(sessionID, { force: true });
    const message = error instanceof Error ? error.message : t("system.ai.chat.message.regenerate_failed");
    ElMessage.error(message);
  } finally {
    if (!item.localOnly) {
      setSessionSending(sessionID, false);
    }
  }
}

/** 从本地失败气泡还原可重新提交的输入内容。 */
function resolveLocalRetryPayload(item: ChatMessageItem): SubmitPayload | undefined {
  if (item.role === "user") {
    return {
      text: String(item.content ?? ""),
      attachments: item.attachments ?? [],
      action: item.localAction
    };
  }

  const sortedList = sortMessages(messages.value[activeSessionID.value] ?? []);
  const targetIndex = sortedList.findIndex(message => resolveMessageBubbleKey(message) === resolveMessageBubbleKey(item));
  const endIndex = targetIndex >= 0 ? targetIndex - 1 : sortedList.length - 1;
  for (let index = endIndex; index >= 0; index--) {
    const message = sortedList[index];
    if (message.localOnly && message.role === "user") {
      return {
        text: String(message.content ?? ""),
        attachments: message.attachments ?? [],
        action: message.localAction
      };
    }
  }
  return undefined;
}

/** 从当前消息处创建一个新的持久化分支会话。 */
async function handleBranchMessage(item: ChatMessageItem) {
  const sourceSessionID = activeSessionID.value;
  if (!sourceSessionID) return;
  stopSpeaking();
  const response = await defAiSessionService.CreateAiSessionBranch({
    source_session_id: sourceSessionID,
    anchor_message_id: String(item.id),
    title: buildBranchSessionTitle(item),
    // 分支沿用源会话的终端配置，保持跨端继续时工具池一致
    terminal: sessions.value.find(session => session.id === sourceSessionID)?.terminal ?? Terminal.TERMINAL_ADMIN
  });
  const branchSession = normalizeSession(response.session);
  upsertSession(branchSession);
  messages.value[branchSession.id] = normalizeMessageList(response.messages);
  if (activeSessionID.value === sourceSessionID) activeSessionID.value = branchSession.id;
  ElMessage.success(t("system.ai.chat.message.branch_created"));
}

/** 朗读或停止朗读当前助手输出。 */
function handleSpeakMessage(item: ChatMessageItem) {
  if (item.role === "user") return;
  if (!window.speechSynthesis) {
    ElMessage.warning(t("system.ai.chat.message.speech_unsupported"));
    return;
  }
  const messageKey = resolveMessageBubbleKey(item);
  if (speakingMessageID === messageKey) {
    stopSpeaking();
    return;
  }
  stopSpeaking();
  const utterance = new SpeechSynthesisUtterance(String(item.content ?? ""));
  utterance.lang = getCurrentLocale();
  utterance.onend = () => clearSpeakingState(messageKey);
  utterance.onerror = () => clearSpeakingState(messageKey);
  speakingMessageID = messageKey;
  markAllMessagesSpeaking(speakingMessageID);
  window.speechSynthesis.speak(utterance);
}

/** 生成当前气泡的前端稳定键，用于朗读态和渲染态关联。 */
function resolveMessageBubbleKey(item: ChatMessageItem) {
  return String(item.key ?? `${item.id}:${item.role}`);
}

/** 停止浏览器朗读，并清理气泡朗读态。 */
function stopSpeaking() {
  if (window.speechSynthesis) {
    window.speechSynthesis.cancel();
  }
  speakingMessageID = "";
  markAllMessagesSpeaking();
}

/** 朗读事件结束后，只清理当前朗读消息对应的状态。 */
function clearSpeakingState(messageID: string) {
  if (speakingMessageID && speakingMessageID !== messageID) return;
  speakingMessageID = "";
  markAllMessagesSpeaking();
}

/** 同步所有已加载会话中的朗读态，避免切换会话后状态残留。 */
function markAllMessagesSpeaking(messageID?: string) {
  Object.keys(messages.value).forEach(sessionID => {
    messages.value[sessionID] = markSpeakingMessage(messages.value[sessionID] ?? [], messageID);
  });
}

/** 首次打开时加载会话列表，并拉取当前会话消息。 */
async function ensureSessionsLoaded(force = false) {
  if (loadSessionsPromise) return loadSessionsPromise;
  if (!force && sessions.value.length > 0) return;
  loadSessionsPromise = (async () => {
    loadingSessions.value = true;
    try {
      void loadAiShortcuts();
      const response = await defAiSessionService.ListAiSession({});
      sessions.value = normalizeSessionList(response?.sessions);
      if (!activeSessionID.value) {
        activeSessionID.value = sessions.value.find(item => item.id === restoredWorkspace?.sessionID)?.id ?? "";
      }
      const sessionID = await ensureActiveSession();
      if (sessionID) await loadMessages(sessionID);
    } catch (error) {
      ElMessage.error(error instanceof Error ? error.message : t("system.ai.workspace.failed"));
    } finally {
      loadingSessions.value = false;
    }
  })();
  try {
    await loadSessionsPromise;
  } finally {
    loadSessionsPromise = undefined;
  }
}

/** 将路由中的来源编号转换为安全的正整数编号。 */
function routeID(value: unknown) {
  return typeof value === "string" && /^[1-9]\d*$/.test(value) ? value : "";
}

/** 滚动并短暂高亮路由指定的来源消息。 */
async function focusSourceMessage(value: unknown) {
  const messageID = routeID(value);
  if (!messageID) return;
  await nextTick();
  const element = document.querySelector<HTMLElement>(`[data-message-id="${messageID}"]`);
  if (!element) return;
  element.scrollIntoView({ behavior: "smooth", block: "center" });
  element.classList.add("is-source-highlight");
  window.setTimeout(() => element.classList.remove("is-source-highlight"), 2400);
}

/** 按来源链接切换到指定会话，并在消息已加载后定位来源消息。 */
async function openSourceSessionFromRoute() {
  const sessionID = routeID(route.query.session_id);
  if (!sessionID) return;
  if (!sessions.value.some(item => item.id === sessionID)) await ensureSessionsLoaded(true);
  const session = sessions.value.find(item => item.id === sessionID);
  if (!session) return;
  assistantView.value = "chat";
  activeSessionID.value = session.id;
  await loadMessages(session.id, { force: true });
  await focusSourceMessage(route.query.message_id);
}

/** 加载当前管理端可用快捷入口。 */
async function loadAiShortcuts() {
  if (loadingShortcuts.value) return;
  loadingShortcuts.value = true;
  try {
    const [response, providerResponse, knowledgeResponse] = await Promise.all([
      defAiToolService.ListAiShortcut({ terminal: Terminal.TERMINAL_ADMIN }),
      defAiModelService.ListAiProviderModelOptions({}),
      defAiKnowledgeService.ListAiKnowledgeOptions({})
    ]);
    starterShortcuts.value = normalizeStarterShortcuts(response.shortcuts);
    modelProviders.value = providerResponse.providers ?? [];
    knowledgeOptions.value = knowledgeResponse.options ?? [];
    // 知识库可能已被删除，剔除无效选择。
    selectedKnowledgeIds.value = selectedKnowledgeIds.value.filter(id => knowledgeOptions.value.some(option => option.id === id));
    applyModelSelection();
  } catch {
    starterShortcuts.value = [];
    modelProviders.value = [];
    knowledgeOptions.value = [];
    selectedProviderId.value = 0;
    selectedModelName.value = "";
  } finally {
    loadingShortcuts.value = false;
  }
}

/** 优先恢复本地缓存的模型选择，缓存失效时回退到首个可用模型。 */
function applyModelSelection() {
  const selection = resolveModelSelection(modelProviders.value);
  selectedProviderId.value = selection.provider_id;
  selectedModelName.value = selection.model_name;
}

/** 更新当前聊天使用的供应商与模型并持久化到本地缓存。 */
function handleModelChange(providerId: number, modelName: string) {
  selectedProviderId.value = providerId;
  selectedModelName.value = modelName;
  saveModelSelection({ provider_id: providerId, model_name: modelName });
}

/** 更新当前聊天检索注入的知识库选择。 */
function handleKnowledgeChange(knowledgeIds: number[]) {
  selectedKnowledgeIds.value = knowledgeIds;
}

/** 使指定会话仍在途的消息列表请求失效。 */
function invalidateLoadMessages(sessionID: string) {
  loadMessagesSeq.set(sessionID, (loadMessagesSeq.get(sessionID) ?? 0) + 1);
  delete historyLoading.value[sessionID];
}

/** 加载指定会话的消息记录。 */
async function loadMessages(sessionID: string, options?: { force?: boolean }) {
  if (!sessionID) return;
  if (!options?.force && isSessionSending(sessionID) && messages.value[sessionID]?.length) return;

  const requestId = (loadMessagesSeq.get(sessionID) ?? 0) + 1;
  loadMessagesSeq.set(sessionID, requestId);
  historyLoading.value[sessionID] = true;
  delete historyErrors.value[sessionID];
  try {
    const response = await defAiMessageService.ListAiMessage({ session_id: sessionID });
    if (loadMessagesSeq.get(sessionID) !== requestId) return;
    messages.value[sessionID] = normalizeMessageList(response?.messages);
    const active = response?.messages?.find(message => message.status === AiMessageStatus.AI_MESSAGE_STATUS_GENERATING);
    if (active) void aiStream.recover(sessionID, active.id);
  } catch (error) {
    if (loadMessagesSeq.get(sessionID) === requestId) {
      historyErrors.value[sessionID] = resolveRequestErrorMessage(error, t("system.ai.chat.history.description"));
    }
  } finally {
    if (loadMessagesSeq.get(sessionID) === requestId) delete historyLoading.value[sessionID];
  }
}

/** 从当前历史失败或过期提示重新读取服务端快照。 */
function retryHistory() {
  void loadMessages(activeSessionID.value);
}

/** 按消息编号恢复本轮状态。 */
function recoverReply(item: ChatMessageItem) {
  if (activeSessionID.value && item.recovery === "disconnected") void aiStream.recover(activeSessionID.value, item.id);
}

/** 重命名当前会话。 */
async function handleRenameSession(item: AiSession) {
  const { value } = await ElMessageBox.prompt(
    t("system.ai.chat.dialog.rename_description", { title: item.title }),
    t("system.ai.chat.dialog.rename_title"),
    {
      confirmButtonText: t("common.action.confirm"),
      cancelButtonText: t("common.action.cancel"),
      inputValue: item.title,
      inputPattern: /\S+/,
      inputErrorMessage: t("system.ai.chat.placeholder.conversation_name")
    }
  );

  const response = await defAiSessionService.UpdateAiSession({ id: item.id, title: value.trim() });
  upsertSession(normalizeSession(response.session));
  ElMessage.success(t("system.ai.chat.message.conversation_renamed"));
}

/** 删除当前会话，并自动切换到剩余会话。 */
async function handleDeleteSession(item: AiSession) {
  await confirmAction(
    t("system.ai.chat.dialog.delete_description", { title: item.title }),
    { title: t("system.ai.chat.dialog.delete_title"), confirmButtonText: t("system.ai.chat.action.confirm_delete_conversation") }
  );

  await defAiSessionService.DeleteAiSession({ id: item.id });
  aiStream.cancelSession(item.id);
  sessions.value = sessions.value.filter(session => session.id !== item.id);
  delete messages.value[item.id];
  delete drafts.value[item.id];
  invalidateLoadMessages(item.id);
  delete historyErrors.value[item.id];

  if (activeSessionID.value === item.id) {
    activeSessionID.value = sessions.value.find(session => session.terminal === Terminal.TERMINAL_ADMIN)?.id ?? "";
  }
  const nextSessionID = await ensureActiveSession();
  if (nextSessionID) await loadMessages(nextSessionID);

  ElMessage.success(t("system.ai.chat.message.conversation_deleted"));
}

/** 保证当前存在可用会话；默认续用最近的管理端会话，没有时自动创建首个会话。 */
async function ensureActiveSession() {
  if (activeSessionID.value) return activeSessionID.value;
  // 会话跨端共享，管理端只自动续用管理端会话，避免静默沿用移动端会话的终端工具池
  activeSessionID.value = sessions.value.find(item => item.terminal === Terminal.TERMINAL_ADMIN)?.id ?? (await createSession()) ?? "";
  if (activeSessionID.value && drafts.value[""]) {
    drafts.value[activeSessionID.value] = drafts.value[""];
    delete drafts.value[""];
  }
  return activeSessionID.value;
}

/** 创建新的助手会话，并同步到本地列表。 */
async function createSession(options?: { title?: string }) {
  if (createSessionPromise) return createSessionPromise;
  createSessionPromise = (async () => {
    const response = await defAiSessionService.CreateAiSession({
      title: options?.title || t("system.ai.chat.value.new_conversation"),
      terminal: Terminal.TERMINAL_ADMIN,
      plugins: [{ plugin_id: "1", connection_id: "" }]
    });
    const normalizedSession = normalizeSession(response.session);
    upsertSession(normalizedSession);
    return normalizedSession.id;
  })();
  try {
    return await createSessionPromise;
  } finally {
    createSessionPromise = undefined;
  }
}

/** 使用当前消息内容生成一个易识别的分支会话标题。 */
function buildBranchSessionTitle(item: ChatMessageItem) {
  const content = String(item.input_content?.content || item.content || t("system.ai.chat.value.new_conversation"))
    .replace(/\s+/g, " ")
    .trim();
  return t("system.ai.chat.value.branch_title", {
    title: content.slice(0, 18) || t("system.ai.chat.value.new_conversation")
  });
}

/** 归一化快捷入口，保证空态展示稳定排序。 */
function normalizeStarterShortcuts(list?: AiShortcut[] | null) {
  return [...(list ?? [])]
    .filter(item => Boolean(item?.key && (item.title || item.prompt)))
    .map(item => ({
      ...item,
      title: item.title || item.prompt,
      prompt: item.prompt || item.title,
      required_tools: Array.isArray(item.required_tools) ? item.required_tools : [],
      sort: Number(item.sort || 0),
      group: String((item as AiShortcut & { group?: string }).group ?? "")
    }))
    .sort((left, right) => left.sort - right.sort);
}

/** 按聊天会话或自动化所需的工具能力读取目录与明确账号。 */
async function loadPlugins() {
  if (pluginsLoading.value) return;
  const terminal = pluginTerminal.value;
  pluginsLoading.value = true;
  pluginsError.value = "";
  plugins.value = [];
  try {
    const [catalog, accounts] = await Promise.all([
      defAiPluginService.ListAiPlugin({ keyword: "", terminal }),
      defAiPluginService.ListAiPluginConnection({ plugin_id: "" })
    ]);
    if (terminal !== pluginTerminal.value) return;
    plugins.value = catalog.plugins ?? [];
    connections.value = accounts.connections ?? [];
    pluginCapabilities.value = {
      can_manage_tools: catalog.can_manage_tools,
      can_manage_catalog: catalog.can_manage_catalog,
      can_create_private: catalog.can_create_private
    };
  } catch (error) {
    pluginsError.value = error instanceof Error ? error.message : t("system.ai.workspace.failed");
  } finally {
    pluginsLoading.value = false;
    if (terminal !== pluginTerminal.value) void loadPlugins();
  }
}

watch(pluginTerminal, () => void loadPlugins());

/** 草稿与已上传附件按会话保存，切换功能不会提交输入。 */
function handleDraftChange(draft: SubmitPayload) {
  drafts.value[activeSessionID.value] = draft;
}

/** 保存显式选择，空数组表示关闭所有插件。 */
async function savePluginSelection() {
  if (pluginsError.value || pluginsLoading.value || activeSession.value?.read_only) return;
  savingPlugins.value = true;
  try {
    const id = await ensureActiveSession();
    if (!id) return;
    const response = await defAiSessionService.SetAiSessionPlugins({ id, plugins: pluginSelection.value });
    if (response.session) upsertSession(normalizeSession(response.session));
  } finally {
    savingPlugins.value = false;
  }
}

/** 从插件目录选用确定账号，其他已有选择继续保留。 */
async function addSessionPlugin(selection: AiPluginSelection) {
  if (activeSession.value?.read_only) {
    ElMessage.warning(t("system.ai.workspace.readonly_session"));
    return;
  }
  pluginSelection.value = [...(activeSession.value?.plugins ?? [])];
  if (!pluginSelection.value.some(item => pluginSelectionKey(item) === pluginSelectionKey(selection)))
    pluginSelection.value.push(selection);
  await savePluginSelection();
  assistantView.value = "chat";
}

/** 打开执行结果并保留其他会话的流式任务和草稿。 */
async function openResultSession(id: string) {
  if (!sessions.value.some(item => item.id === id)) await ensureSessionsLoaded(true);
  const session = sessions.value.find(item => item.id === id);
  if (!session) {
    ElMessage.warning(t("system.ai.workspace.result_unavailable"));
    return;
  }
  handleSessionChange(session);
}

/** 从执行结果继续讨论时切换到服务端新建的普通会话。 */
function openDiscussion(session: AiSession) {
  const normalized = normalizeSession(session);
  upsertSession(normalized);
  handleSessionChange(normalized);
}

/** 冻结结果只能通过服务端复制为普通讨论会话。 */
async function continueResult() {
  const session = activeSession.value;
  if (!session?.automation_run_id || continuingResult.value) return;
  continuingResult.value = true;
  try {
    const response = await defAiAutomationService.ContinueAiAutomationRun({ id: session.automation_run_id });
    if (response.session && activeSessionID.value === session.id) openDiscussion(response.session);
  } catch (error) {
    ElMessage.error(resolveRequestErrorMessage(error, t("system.ai.workspace.failed")));
  } finally {
    continuingResult.value = false;
  }
}

/** 通知只提供执行编号，结果会话与归属以服务端查询为准。 */
async function openNotificationResult(value: unknown) {
  if (typeof value !== "string" || !/^[1-9]\d{0,18}$/.test(value)) return;
  try {
    const run = await defAiAutomationService.GetAiAutomationRun({ id: value });
    if (route.query.run_id !== value) return;
    if (!run.session_id || run.session_deleted) {
      ElMessage.warning(t("system.ai.workspace.result_unavailable"));
      return;
    }
    await openResultSession(run.session_id);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : t("system.ai.workspace.result_unavailable"));
  }
}

watch(
  () => route.query.run_id,
  value => void openNotificationResult(value)
);

watch(
  () => [route.query.session_id, route.query.message_id] as const,
  () => void openSourceSessionFromRoute()
);

// 记录当前工作区视图和已确认属于当前账号的会话编号。恢复仍以服务端返回的会话列表为准。
watch([assistantView, activeSessionID], ([view, sessionID]) => {
  try {
    window.sessionStorage.setItem(workspaceKey, JSON.stringify({ view, sessionID }));
  } catch {
    // 禁用存储时仍可使用当前页面。
  }
});

// 切到文件面板时刷新列表，保证刚生成的文件立即可见。
watch(assistantView, view => {
  if (view === "files") filePanelRef.value?.reload();
});

/** 页面加载后主动准备首个会话，避免进入菜单后仍需额外点击。 */
onMounted(async () => {
  void loadPlugins();
  void loadAiShortcuts();
  await ensureSessionsLoaded();
  await openSourceSessionFromRoute();
  await openNotificationResult(route.query.run_id);
});

onBeforeUnmount(() => {
  loadMessagesSeq.clear();
  stopSpeaking();
});
</script>

<style scoped lang="scss">
.ai-page {
  // 以对话面板为基准，让标题、消息和输入框在消息区滚动时仍对齐。
  --agent-reading-width: calc(100cqw - 2 * 20px);

  box-sizing: border-box;
  display: grid;
  grid-template-columns: 320px minmax(0, 1fr);
  height: 100%;
  min-height: 0;
  overflow: hidden;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--admin-page-divider-strong);
  border-radius: var(--admin-page-radius);
  box-shadow: var(--admin-page-shadow);
}
.ai-page.is-session-collapsed {
  grid-template-columns: 44px minmax(0, 1fr);
}
.assistant-plugin-selection {
  width: 100%;
}
.assistant-plugin-selection .el-select {
  width: 100%;
  margin: 10px 0;
}

@media screen and (width <= 1200px) {
  .ai-page {
    grid-template-columns: 264px minmax(0, 1fr);
  }
  .ai-page.is-session-collapsed {
    grid-template-columns: 44px minmax(0, 1fr);
  }
}

@media screen and (width <= 768px) {
  .ai-page {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto minmax(0, 1fr);
    height: 100%;
    min-height: 0;
  }
  .ai-page.is-session-collapsed {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>

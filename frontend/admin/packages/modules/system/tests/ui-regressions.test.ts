import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { test } from "node:test";

/** 以模块目录为基准读取仓库内源码文件，供测试做静态文本断言。 */
function readSource(path: string) {
  return readFile(join(process.cwd(), path), "utf8");
}

test("菜单搜索使用 ProDialog 并保留主题样式", async () => {
  const source = await readSource("../../core/src/layouts/components/Header/components/SearchMenu.vue");

  assert.match(source, /<ProDialog[\s\S]*class="search-dialog"/);
  assert.match(source, /import ProDialog from "@\/components\/Dialog\/ProDialog\.vue"/);
  assert.match(source, /:global\(\.search-dialog\)/);
  assert.match(source, /:global\(\.search-dialog \.el-dialog__header\)/);
  assert.doesNotMatch(source, /:global\(\.search-dialog\)[\s\S]*\.el-dialog__header\s*\{/);
});

test("运行日志自动滚动使用已解包的 wrapRef 并响应重新开启", async () => {
  const source = await readSource("src/views/tool/runtime-log/index.vue");

  assert.match(source, /wrapRef\?: HTMLElement;/);
  assert.match(source, /const wrap = scrollbarRef\.value\?\.wrapRef;/);
  assert.match(source, /setScrollTop\(wrap\.scrollHeight\)/);
  assert.doesNotMatch(source, /wrapRef\?\.value/);
  assert.match(source, /watch\(autoScroll, enabled => \{[\s\S]*?if \(enabled\) scrollToBottom\(\);[\s\S]*?\}\);/);
});

test("AI 欢迎区与普通输入框只显示配置文案，快捷提问保留补充提示", async () => {
  const [fields, page, welcome, chatPanel, sender] = await Promise.all([
    readSource("src/config/ai-assistant.ts"),
    readSource("src/views/ai/config/index.vue"),
    readSource("src/components/ai/AssistantWelcome.vue"),
    readSource("src/views/ai/chat/components/ChatPanel.vue"),
    readSource("src/views/ai/chat/components/ChatComposer.vue")
  ]);

  for (const source of [page, chatPanel]) {
    assert.match(source, /<AssistantWelcome\b[^>]*:message="[^"]*\.welcome_message"/);
    assert.ok(source.includes(".input_placeholder"));
  }
  assert.doesNotMatch(fields + page + chatPanel, /welcome_description|aiAssistantWelcomeDescription/);
  assert.match(welcome, /v-if="message"[^>]*>\{\{ message \}\}/);
  assert.doesNotMatch(welcome, /\bdescription\b/);
  assert.match(chatPanel, /input_placeholder: values\.get\("aiAssistantInputPlaceholder"\)/);
  assert.match(sender, /:placeholder="inputPlaceholder"/);
  assert.match(sender, /draftValue\.value\.shortcut \? t\("system\.ai\.chat\.shortcut\.supplement"\) : props\.placeholder/);
});

test("AI 配置标签及快捷提问沿用 System 多语言资源", async () => {
  const [moduleSource, generatedLocales, hostManifest, bootstrapSource] = await Promise.all([
    readSource("src/module.ts"),
    readSource("src/locales/generated.ts"),
    readSource("../../../apps/admin/src/module-manifest.ts"),
    readSource("../../core/src/bootstrap.ts")
  ]);

  assert.match(moduleSource, /messages: LOCALE_MESSAGES/);
  assert.match(generatedLocales, /from ['"]\.\/zh-CN\.json['"]/);
  assert.match(hostManifest, /systemAdminModule/);
  assert.match(bootstrapSource, /registerLocaleMessages\(modules\)/);

  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const messages = JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>;
    assert.ok(messages["system.ai.config.field.welcome_message"], `missing welcome message label in ${locale}`);
    assert.ok(messages["system.ai.config.field.input_placeholder"], `missing input placeholder label in ${locale}`);
    assert.ok(messages["system.ai.config.instructions_help"], `missing instructions help in ${locale}`);
    assert.ok(messages["system.ai.config.instructions_placeholder"], `missing instructions example in ${locale}`);
    assert.ok(messages["system.ai.chat.label.message_input"], `missing input label in ${locale}`);
    for (const key of ["details", "remove", "supplement"]) {
      assert.ok(messages[`system.ai.chat.shortcut.${key}`], `missing shortcut ${key} in ${locale}`);
    }
  }
});

test("两个 AI 配置入口在图标上传完毕前暂停保存，保存响应不覆盖草稿", async () => {
  const [upload, fields, page, systemDialog] = await Promise.all([
    readSource("../../core/src/components/Upload/Img.vue"),
    readSource("src/config/ai-assistant.ts"),
    readSource("src/views/ai/config/index.vue"),
    readSource("src/views/base/config/index.vue")
  ]);

  assert.match(fields, /field\.prop === "assistant_icon_url"[\s\S]*onUploadingChange/);
  assert.match(upload, /emit\("uploading-change", true\)[\s\S]*emit\("update:imageUrl", data\.url\)[\s\S]*finally[\s\S]*emit\("uploading-change", false\)/);
  assert.match(page, /aiAssistantFields\(uploading => \{\s*iconUploading\.value = uploading/);
  assert.match(page, /if \(saving\.value \|\| iconUploading\.value \|\| !canSave\.value/);
  assert.doesNotMatch(page, /Object\.assign\(form, payload\)/);
  assert.match(systemDialog, /:confirm-loading="saving \|\| assistantIconUploading"/);
  assert.match(systemDialog, /async function handleSubmit\(\) \{\s*if \(saving\.value \|\| assistantIconUploading\.value\) return/);
});

test("AI 助手专页使用通用系统配置的查询、编辑和授权", async () => {
  const page = await readSource("src/views/ai/config/index.vue");
  assert.ok(page.includes('BUTTONS.value["base:config:update"]'));
  assert.ok(page.includes("defBaseConfigService.PageBaseConfig({"));
  assert.ok(page.includes("config.key === aiAssistantConfig.key"));
  assert.ok(page.includes("defBaseConfigService.GetBaseConfig({ id: item.id })"));
  assert.ok(page.includes("defBaseConfigService.UpdateBaseConfig({"));
  assert.ok(page.includes("encryptSecret(JSON.stringify(payload))"));
});

test("AI聊天模型选择器位于输入框操作区，空态和会话态共用", async () => {
  const [chatPanel, sender, selector, styles] = await Promise.all([
    readSource("src/views/ai/chat/components/ChatPanel.vue"),
    readSource("src/views/ai/chat/components/ChatComposer.vue"),
    readSource("src/components/AiModelSelector/index.vue"),
    readSource("src/components/AiModelSelector/styles.scss")
  ]);

  assert.equal((chatPanel.match(/<ChatComposer\b/g) ?? []).length, 1);
  assert.match(chatPanel, /<ChatComposer\b[^>]*:model-providers="modelProviders"/);
  assert.doesNotMatch(chatPanel, /<div class="agent-model-selector">/);
  assert.match(sender, /chat-composer__actions--end[\s\S]*?<AiModelSelector[\s\S]*?@click="toggleRecord"/);
  assert.match(selector, /<el-popover[\s\S]*?ref="modelPopoverRef"[\s\S]*?popper-class="agent-model-popper"/);
  assert.match(
    selector,
    /class="[^"]*\bagent-model-selector\b[^"]*"[\s\S]*?selectedModelDisplayName \|\| t\("system\.ai\.model\.model_placeholder"\)/
  );
  assert.match(sender, /@click="clearText"/);
  assert.match(selector, /displayName: model\.display_name \|\| fallbackModelDisplayName\(model\.model_name\)/);
  assert.match(selector, /@click="handleModelSelect\(provider\.providerId, model\.name\)"/);
  assert.match(selector, /v-else class="agent-model-panel agent-model-panel--empty"/);
  assert.match(selector, /emit\("change", providerId, modelName\);[\s\S]*?modelPopoverRef\.value\?\.hide\(\)/);
  assert.match(selector, /@click="openModelManage"/);
  assert.match(styles, /\.agent-model-selector\s*\{[\s\S]*?height: 34px;[\s\S]*?border: 1px solid var\(--el-border-color\)/);
  assert.match(styles, /\.agent-model-selector\s*\{[\s\S]*?width: clamp\(180px, 18vw, 220px\)/);
  assert.match(styles, /\.agent-model-selector\s*\{[\s\S]*?width: clamp\(128px, calc\(100vw - 220px\), 180px\)/);
  assert.match(styles, /&__label\s*\{[\s\S]*?font-size: 14px;[\s\S]*?font-weight: 500;/);
  assert.match(selector, /function handleModelSelect\(providerId: number, modelName: string\)/);
  assert.match(sender, /"model-change": \[providerId: number, modelName: string\]/);
});

test("AI 聊天仅允许编辑最后一轮普通提问，同样内容也允许重新生成", async () => {
  const chatPanel = await readSource("src/views/ai/chat/components/ChatPanel.vue");

  assert.match(chatPanel, /const latest = props\.messages\.findLast\(item => item\.role === "user" && !item\.localOnly\);\s*return latest\?\.input_content\?\.shortcut_prompt \? undefined : latest;/);
  assert.match(chatPanel, /item\.key !== lastEditableUserMessage\.value\?\.key/);
  assert.doesNotMatch(chatPanel, /if \(editingContent\.value === item\.content\)/);
  assert.match(chatPanel, /emit\("messageEdit", \{ item, content: editingContent\.value \}\);/);
});

test("AI聊天已确认且结果明确时显示重新生成，未知结果继续隐藏", async () => {
  const chatPanel = await readSource("src/views/ai/chat/components/ChatPanel.vue");

  assert.match(chatPanel, /canRegenerate\(item\) && !blockedReason\.value && canRegenerateApprovalOutcome\(item\)/);
  assert.match(chatPanel, /result\.state === "approved" && result\.execution !== "unknown"/);
});

test("AI记忆列表解析 Timestamp 更新时间并同步工作台数量角标", async () => {
  const [memoryPage, memoryPanel, workbench] = await Promise.all([
    readSource("src/views/ai/memory/index.vue"),
    readSource("src/components/ai/workspace/MemoryPanel.vue"),
    readSource("../bi/src/components/BiAssistantWorkbench.vue")
  ]);

  assert.match(memoryPage, /prop: "updated_at"[\s\S]*?render: scope => formatDate\(\(scope\.row as AiMemory\)\.updated_at\)/);
  assert.match(memoryPage, /emit\("total", data\.total \?\? 0\)/);
  assert.match(memoryPanel, /<AiMemoryPage @total="emit\('total', \$event\)" \/>/);
  assert.match(workbench, /class="bi-assistant-workbench__toolbox-badge">\{\{ memoryCount \}\}/);
  assert.match(workbench, /async function loadMemoryCount\(\)/);
  assert.match(workbench, /defAiMemoryService\.PageAiMemory\(/);
});

test("AI记忆审计来源按钮按配置跳转并定位会话消息", async () => {
  const [memoryPage, chatPage, chatPanel, biWorkbench] = await Promise.all([
    readSource("src/views/ai/memory/index.vue"),
    readSource("src/views/ai/chat/index.vue"),
    readSource("src/views/ai/chat/components/ChatPanel.vue"),
    readSource("../bi/src/components/BiAssistantWorkbench.vue")
  ]);

  assert.match(memoryPage, /openSourceSession\(item\.source_session_id\)/);
  assert.match(memoryPage, /openSourceSession\(item\.source_session_id, item\.source_message_id\)/);
  assert.match(memoryPage, /resolveAiAssistantPath\(/);
  assert.match(memoryPage, /navigateTo\(router, aiAssistantPath\.value, query\)/);
  assert.doesNotMatch(memoryPage, /<el-descriptions-item v-if="item\.source_session_id"/);
  assert.match(memoryPage, /AiMarkdown :content="auditContent\(item\.after_json\)"/);
  assert.match(memoryPage, /JSON\.parse\(raw\)/);
  assert.match(chatPage, /route\.query\.session_id/);
  assert.match(chatPage, /focusSourceMessage\(route\.query\.message_id\)/);
  assert.match(biWorkbench, /route\.query\.session_id/);
  assert.match(biWorkbench, /openSourceSessionFromRoute\(\)/);
  assert.match(chatPanel, /is-source-highlight/);
});

test("AI聊天重试清理生成错误与当前草稿", async () => {
  const [message, chat, bi] = await Promise.all([
    readSource("src/views/ai/chat/message.ts"),
    readSource("src/views/ai/chat/index.vue"),
    readSource("../bi/src/components/BiAssistantWorkbench.vue")
  ]);

  assert.match(message, /blocks: item\.blocks\?\.filter\(block => block\.type === "branch_origin"\),[\s\S]*?sendError: undefined,/);
  assert.match(chat, /messages\.value\[sessionID\] = \(messages\.value\[sessionID\] \?\? \[\]\)\.filter\(message => message\.key !== item\.key\);[\s\S]*?delete drafts\.value\[sessionID\];/);
  assert.match(chat, /if \(item\.role === "user"\) delete drafts\.value\[sessionID\];/);
  assert.match(bi, /if \(item\.role === "ai"\) messages\.value\[id\] = markAIMessageRegenerating\(/);
  assert.match(bi, /const updatedUserMessages = \(messages\.value\[id\] \?\? \[\]\)\.map<ChatMessageItem>\([\s\S]*?sendError: undefined[\s\S]*?messages\.value\[id\] = markAIMessageRegenerating\(updatedUserMessages, id, messageID\);/);
  assert.match(bi, /if \(accepted\) \{[\s\S]*?delete drafts\.value\[id\];/);
  assert.match(bi, /if \(succeeded && item\.role === "user"\) delete drafts\.value\[id\];/);
});

test("AI输入框在附件图标旁展示操作提示，包括启用快捷提问时", async () => {
  const sender = await readSource("src/views/ai/chat/components/ChatComposer.vue");

  assert.match(sender, /<slot name="before-attachment"\s*\/>\s*<el-popover[^>]*>[\s\S]*?<Paperclip[^>]*\/>[\s\S]*?<\/el-popover>\s*<span class="chat-composer__action-hint" role="status">\{\{ actionHintText \}\}<\/span>/);
  assert.match(sender, /t\("system\.ai\.chat\.value\.attachments_available"\)/);
});

test("AI附件上传失败时保留后端错误提示", async () => {
  const sender = await readSource("src/views/ai/chat/components/ChatComposer.vue");

  assert.match(sender, /catch \(error\)/);
  assert.match(sender, /resolveRequestErrorMessage\(error/);
});

test("scheduled job failure markers resolve through every registered system locale", async () => {
  const [logPage, persistedMessages] = await Promise.all([
    readSource("src/views/base/job/log.vue"),
    readSource("src/utils/persisted-message.ts")
  ]);

  assert.match(logPage, /resolvePersistedMessage\(detail\.error\)/);
  assert.match(persistedMessages, /PERSISTED_MESSAGE_PREFIX/);
  const keys = [
    "system.base.job.log.error.arguments_invalid",
    "system.base.job.log.error.execution_panic",
    "system.base.job.log.error.running_elsewhere",
    "system.base.job.log.error.target_missing"
  ];
  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const messages = JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>;
    for (const key of keys) assert.ok(messages[key], `missing ${key} in ${locale}`);
  }
});

test("web search tool titles use localized labels across all chat clients", async () => {
  const [adminChat, uniChat, taroChat] = await Promise.all([
    readSource("src/views/ai/chat/components/ChatPanel.vue"),
    readSource("../../../../uni-app/packages/modules/system/src/views/pagesMember/ai/index.uvue"),
    readSource("../../../../taro-app/packages/modules/system/src/views/pagesMember/ai/index.tsx")
  ]);

  assert.match(adminChat, /tool\.name === "web_search"[\s\S]*?system\.ai\.chat\.value\.web_search/);
  assert.match(uniChat, /item\.name === 'web_search'[\s\S]*?system\.ai\.web_search/);
  assert.match(taroChat, /item\.name === 'web_search'[\s\S]*?system\.ai\.web_search/);
  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const [adminMessages, uniMessages, taroMessages] = await Promise.all([
      readSource(`src/locales/${locale}.json`),
      readSource(`../../../../uni-app/packages/modules/system/src/locales/${locale}.json`),
      readSource(`../../../../taro-app/packages/modules/system/src/locales/${locale}.json`)
    ]);
    assert.ok(JSON.parse(adminMessages)["system.ai.chat.value.web_search"], `missing admin web search label in ${locale}`);
    assert.ok(JSON.parse(uniMessages)["system.ai.web_search"], `missing uni-app web search label in ${locale}`);
    assert.ok(JSON.parse(taroMessages)["system.ai.web_search"], `missing Taro web search label in ${locale}`);
  }
});

test("system notification list and detail responses expose only their required fields", async () => {
  const [publisher, adminPage, resolver, notificationProto, adminApi, uniApi, taroApi, notificationRpc, adminNotification, adminInbox, uniPage, taroPage] = await Promise.all([
    readSource("../../../../../backend/internal/biz/system/admin/base_message.go"),
    readSource("src/views/base/message/index.vue"),
    readSource("src/utils/persisted-message.ts"),
    readSource("../../../../../backend/api/proto/base/v1/notification.proto"),
    readSource("src/api/base/v1/notification.ts"),
    readSource("../../../../uni-app/packages/modules/system/src/api/base/v1/notification.ts"),
    readSource("../../../../taro-app/packages/modules/system/src/api/base/v1/notification.ts"),
    readSource("src/rpc/base/v1/notification.ts"),
    readSource("src/components/notification/Notification.vue"),
    readSource("src/views/message/inbox/index.vue"),
    readSource("../../../../uni-app/packages/modules/system/src/views/pagesMember/message/detail.uvue"),
    readSource("../../../../taro-app/packages/modules/system/src/views/pagesMember/message/detail.tsx")
  ]);

  assert.match(publisher, /EncodeMessage\("system\.notification\.sender\.system"/);
  assert.match(adminPage, /resolvePersistedMessage\(detail\.data\.base_message\?\.sender_name\)/);
  assert.match(resolver, /system\.notification\.sender\.system/);
  assert.match(notificationProto, /rpc GetNotification\(GetNotificationRequest\) returns \(NotificationDetail\)/);
  for (const source of [adminApi, uniApi, taroApi]) {
    assert.match(source, /GetNotification\(request: GetNotificationRequest\): Promise<NotificationDetail>/);
  }
  const notificationList = notificationRpc.slice(notificationRpc.indexOf("export interface Notification {"), notificationRpc.indexOf("export interface NotificationDetail"));
  for (const field of ["tenant_id", "message_id", "category_id", "priority", "content", "content_format", "action_type", "sender_name", "expires_at"]) {
    assert.doesNotMatch(notificationList, new RegExp(`\\b${field}:`));
  }
  const notificationDetail = notificationRpc.slice(notificationRpc.indexOf("export interface NotificationDetail"), notificationRpc.indexOf("/** Base站内信通知服务"));
  assert.doesNotMatch(notificationDetail, /sender_name/);
  assert.doesNotMatch(adminInbox, /sender_name/);
  for (const source of [adminNotification, adminInbox, uniPage, taroPage]) {
    assert.doesNotMatch(source, /detail\.sender_name/);
  }
  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const [adminMessages, uniMessages, taroMessages] = await Promise.all([
      readSource(`src/locales/${locale}.json`),
      readSource(`../../../../uni-app/packages/modules/system/src/locales/${locale}.json`),
      readSource(`../../../../taro-app/packages/modules/system/src/locales/${locale}.json`)
    ]);
    assert.ok(JSON.parse(adminMessages)["system.notification.sender.system"], `missing admin system sender in ${locale}`);
    assert.ok(JSON.parse(uniMessages)["system.notification.sender.system"], `missing uni-app system sender in ${locale}`);
    assert.ok(JSON.parse(taroMessages)["system.notification.sender.system"], `missing Taro system sender in ${locale}`);
  }
});

test("workflow notifications use persisted i18n markers across all message clients", async () => {
  const [publisher, adminNotification, adminInbox, adminMessage, uniList, uniDetail, taroList, taroDetail] = await Promise.all([
    readSource("../../../../../backend/internal/biz/system/admin/workflow_instance.go"),
    readSource("src/components/notification/Notification.vue"),
    readSource("src/views/message/inbox/index.vue"),
    readSource("src/views/base/message/index.vue"),
    readSource("../../../../uni-app/packages/modules/system/src/views/pagesMember/message/index.uvue"),
    readSource("../../../../uni-app/packages/modules/system/src/views/pagesMember/message/detail.uvue"),
    readSource("../../../../taro-app/packages/modules/system/src/views/pagesMember/message/index.tsx"),
    readSource("../../../../taro-app/packages/modules/system/src/views/pagesMember/message/detail.tsx")
  ]);

  assert.doesNotMatch(publisher, /"您的申请已通过"/);
	assert.match(publisher, /admini18n\.EncodeMessage\(titleKey/);
	assert.match(publisher, /admini18n\.EncodeMessage\(contentKey/);
	assert.match(publisher, /admini18n\.EncodeMessage\("system\.notification\.sender\.system"/);
  for (const key of [
    "system.workflow.notification.title.approved",
    "system.workflow.notification.content.approved",
    "system.workflow.notification.title.pending",
    "system.workflow.notification.content.pending"
  ]) {
    assert.match(publisher, new RegExp(key.replaceAll(".", "\\.")), `missing workflow marker ${key}`);
  }
  for (const source of [adminNotification, adminInbox, adminMessage, uniList, uniDetail, taroList, taroDetail]) {
    assert.match(source, /resolvePersistedMessage/);
    assert.match(source, /(?:title|content)/);
  }
  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const [adminMessages, uniMessages, taroMessages] = await Promise.all([
      readSource(`src/locales/${locale}.json`),
      readSource(`../../../../uni-app/packages/modules/system/src/locales/${locale}.json`),
      readSource(`../../../../taro-app/packages/modules/system/src/locales/${locale}.json`)
    ]);
    for (const messages of [adminMessages, uniMessages, taroMessages]) {
      const parsed = JSON.parse(messages) as Record<string, string>;
      for (const key of [
        "system.workflow.notification.title.approved",
        "system.workflow.notification.content.approved",
        "system.workflow.notification.title.pending",
        "system.workflow.notification.content.pending"
      ]) {
        assert.ok(parsed[key], `missing ${key} in ${locale}`);
      }
    }
  }
});

test("消息详情页与消息列表使用统一的页面左右边距", async () => {
  const [uniDetail, taroDetail] = await Promise.all([
    readSource("../../../../uni-app/packages/modules/system/src/views/pagesMember/message/detail.uvue"),
    readSource("../../../../taro-app/packages/modules/system/src/views/pagesMember/message/message.scss")
  ]);

  assert.match(uniDetail, /\.detail-page \{[\s\S]*?padding: 0 20rpx/);
  assert.match(taroDetail, /\.detail-page \{[\s\S]*?padding: 0 20px/);
});

test("审批通知点击后直接进入审批页，普通通知仍保留详情抽屉", async () => {
  const [notification, inbox] = await Promise.all([
    readSource("src/components/notification/Notification.vue"),
    readSource("src/views/message/inbox/index.vue")
  ]);
  for (const source of [notification, inbox]) {
    assert.match(source, /resolveNotificationAction\(row\.action_target, row\.action_params\)/);
    assert.match(source, /action\?\.name === "WorkflowApproval"/);
    assert.match(source, /router\.push\(action\)/);
  }
  assert.match(notification, /detailDialogRef\.value\?\.open/);
  assert.match(inbox, /detailDialogRef\.value\?\.open/);
});

test("菜单管理按节点懒加载并在搜索时查询完整树", async () => {
  const source = await readSource("src/views/base/menu/index.vue");

  assert.match(source, /:lazy="true"/);
  assert.match(source, /:load="loadMenuChildren"/);
  assert.match(source, /const request: TreeBaseMenuRequest = hasKeyword \? \{\} : \{ parent_id: 0, lazy: true \};/);
  assert.match(source, /TreeBaseMenu\(\{ parent_id: row\.id, lazy: true \}\)/);
  assert.match(source, /hasKeyword \? filterMenuTree\(data\.base_menus \?\? \[\], keywordMap\) : \(data\.base_menus \?\? \[\]\)/);
});

test("菜单和限流策略共用 API 目录与同行换行的穿梭框", async () => {
  const [menuPage, policyPage, apiTransfer, apiCatalog] = await Promise.all([
    readSource("src/views/base/menu/index.vue"),
    readSource("src/views/base/api-rate-limit-policy/index.vue"),
    readSource("src/components/api/ApiTransfer.vue"),
    readSource("src/components/api/apiTransfer.ts")
  ]);

  assert.match(menuPage, /<ApiTransfer[\s\S]*?v-model="formData\.api"/);
  assert.match(menuPage, /loadApiTransferCatalog\(\)/);
  assert.match(menuPage, /apiOptions\.value = resources\.apiOptions/);
  assert.match(policyPage, /<ApiTransfer[\s\S]*?v-model="form\.operations"/);
  assert.match(policyPage, /loadApiTransferCatalog\(\{ include_public: true \}\)/);
  assert.match(apiTransfer, /display: flex !important/);
  assert.match(apiTransfer, /\.el-checkbox__input[\s\S]*?position: relative/);
  assert.match(apiTransfer, /\.el-checkbox__label[\s\S]*?white-space: normal/);
  assert.match(apiCatalog, /defBaseApiService\.OptionBaseApi\(request\)/);
  assert.match(apiCatalog, /api\.service_desc \|\| api\.service_name/);
  assert.match(apiCatalog, /\$\{api\.method\} \$\{api\.path\}/);

  const fields = policyPage.slice(policyPage.indexOf("const fields ="), policyPage.indexOf("const rules ="));
  assert.ok(fields.indexOf('prop: "parameters"') < fields.indexOf('prop: "operations"'));
  assert.ok(fields.indexOf('prop: "operations"') < fields.indexOf('prop: "status"'));

  const columns = policyPage.slice(policyPage.indexOf("const columns ="), policyPage.indexOf("const headerActions"));
  assert.ok(columns.indexOf('prop: "rule_params"') < columns.indexOf('prop: "apis"'));
  assert.ok(columns.indexOf('prop: "apis"') < columns.indexOf('prop: "status"'));
});

test("登录策略提交前执行表单校验", async () => {
  const source = await readSource("src/views/base/login-policy/index.vue");
  const submitBlock = source.match(/async function handleSubmit\(\) \{[\s\S]*?\n\}/)?.[0];

  assert.ok(submitBlock, "缺少登录策略提交方法");
  assert.match(submitBlock, /const valid = await formDialogRef\.value\?\.validate\(\);/);
  assert.match(submitBlock, /if \(!valid\) return;/);
  assert.ok(submitBlock.indexOf("validate()") < submitBlock.indexOf("const baseLoginPolicy"));
});

test("登录策略弹窗自适应标签并展示初始化密码强度", async () => {
  const source = await readSource("src/views/base/login-policy/index.vue");

  assert.match(source, /<FormDialog[\s\S]*label-width="auto"/);
  assert.match(source, /import PasswordStrength from "@liujitcn\/kratos-admin-core\/components\/PasswordStrength\/index\.vue"/);
  assert.match(source, /<template #initialPasswordStrength>[\s\S]*<PasswordStrength :password="formData\.initial_password" \/>/);
  assert.match(source, /prop: "initialPasswordStrength"[\s\S]*component: "slot"[\s\S]*slotName: "initialPasswordStrength"/);
});

test("登录策略租户和用户未选择时不显示零值", async () => {
  const source = await readSource("src/views/base/login-policy/index.vue");

  assert.match(source, /tenant_id: undefined,[\s\S]*?user_id: undefined/);
  assert.match(source, /formData\.tenant_id = undefined;[\s\S]*?formData\.user_id = undefined;/);
});

test("新增租户成功后三行文本展示一次性随机管理员凭据", async () => {
  const [pageSource, apiSource] = await Promise.all([
    readSource("src/views/base/tenant/index.vue"),
    readSource("src/api/system/admin/v1/base_tenant.ts")
  ]);

  assert.match(apiSource, /CreateBaseTenant\(request: CreateBaseTenantRequest\): Promise<CreateBaseTenantResponse>/);
  assert.match(pageSource, /const response = await defBaseTenantService\.CreateBaseTenant/);
  assert.match(pageSource, /if \(response\.initial_password\)/);
  assert.match(pageSource, /response\.tenant_code/);
  assert.match(pageSource, /tenant-credentials-row[\s\S]*credentialsDialog\.tenant_code[\s\S]*credentialsDialog\.admin_user_name[\s\S]*credentialsDialog\.initial_password/);
  assert.doesNotMatch(pageSource, /<el-form[\s\S]*credentialsDialog\.tenant_code/);
  assert.doesNotMatch(pageSource, /tenant-credentials-toolbar/);
  assert.match(pageSource, /credentialsDialog\.tenant_code[\s\S]*tooltip\.copy_credentials[\s\S]*CopyDocument/);
  assert.match(pageSource, /credentialsDialog\.passwordVisible/);
  assert.match(pageSource, /<View v-if="!credentialsDialog\.passwordVisible" \/>[\s\S]*<Hide v-else \/>/);
  assert.match(pageSource, /CopyDocument/);
  assert.match(pageSource, /copyText\(content\)/);
  assert.match(pageSource, /system\.base\.tenant\.message\.initial_credentials_warning/);
});

test("管理端共享同一套 Vue 运行时并延后初始化页签拖拽", async () => {
  const [workspaceSource, tabsSource, dashboardSource] = await Promise.all([
    readSource("../../../package.json"),
    readSource("../../core/src/layouts/components/Tabs/index.vue"),
    readSource("src/views/base/dashboard/index.vue")
  ]);
  const workspace = JSON.parse(workspaceSource) as {
    pnpm?: { overrides?: Record<string, string> };
  };

  assert.equal(workspace.pnpm?.overrides?.vue, "3.5.42");
  assert.equal(workspace.pnpm?.overrides?.["element-plus"], "2.14.5");
  assert.match(tabsSource, /void nextTick\(tabsDrop\)/);
  assert.match(tabsSource, /const tabsNav = document\.querySelector<HTMLElement>\("\.el-tabs__nav"\);\s*if \(!tabsNav\) return;/);
  assert.match(tabsSource, /onBeforeUnmount\(\(\) => \{\s*tabsSortable\?\.destroy\(\)/);
  assert.match(dashboardSource, /const loading = ref\(true\);/);
});

test("归档和备份恢复按名称选择成功记录，提交时拒绝非正整数编号", async () => {
  for (const kind of ["archive", "backup"]) {
    const source = await readSource(`src/views/base/backup-management/${kind}-restore/index.vue`);
    const field = `${kind}_record_id`;
    assert.ok(source.includes(`BASE_TABLE_${kind.toUpperCase()}_RECORD_STATUS_SUCCESS`));
    assert.match(source, /const label = \[row\.source_name, .*formatDateTime\(row\.started_at\)\]/);
    assert.match(source, /if \(label\) options\.push\(\{ label, value: row\.id \}\)/);
    const selector = source.split(`prop: "${field}"`)[1]?.split("\n  },")[0] ?? "";
    assert.match(selector, /component: "select",\s*options: records\.value/);
    assert.match(selector, /filterable: true, emptyValues: \[0, "", null, undefined\]/);
    const rules = source.split(`${field}: [`)[1]?.split("]")[0] ?? "";
    assert.match(rules, /required: true, message: t\("common\.validation\.required_select"/);
    assert.match(rules, /type: "number", min: 1/);
    assert.ok(source.includes(`!Number.isInteger(formData.${field}) || formData.${field} < 1`));
  }
});

test("状态切换先确认再调用接口", async () => {
  const sources = await Promise.all([
    readSource("src/views/base/message-category/index.vue"),
    readSource("src/views/base/backup-management/archive-config/index.vue"),
    readSource("src/views/base/backup-management/backup-config/index.vue")
  ]);

  for (const source of sources) {
    const statusBlock = source.match(/(?:async function handleSetStatus|async function setStatus)\([\s\S]*?\n\}/)?.[0];
    assert.ok(statusBlock, "缺少状态切换方法");
    assert.match(statusBlock, /confirmAction\(/);
    assert.match(statusBlock, /await defBase.*Status\(/);
    assert.ok(statusBlock.indexOf("confirmAction(") < statusBlock.indexOf("await defBase"));
    if (source.includes("BaseMessageCategory")) assert.doesNotMatch(statusBlock, /getTableList\(/);
  }
});

test("归档配置显示数据表中文名并即时同步状态", async () => {
  const source = await readSource("src/views/base/backup-management/archive-config/index.vue");

  assert.match(source, /width="min\(900px, calc\(100vw - 32px\)\)"/);
  assert.match(source, /:col-span="12"/);
  assert.match(source, /data\.tables \?\? \[\]/);
  assert.match(source, /tableOptionLabel\(item\.name, item\.comment\)/);
  assert.match(source, /row\.status = status/);
});

test("通知组件显式接管并透传顶部工具属性", async () => {
  const source = await readSource("src/components/notification/Notification.vue");

  assert.match(source, /defineOptions\(\{ name: "Notification", inheritAttrs: false \}\)/);
  assert.match(source, /<el-popover[\s\S]*v-bind="\$attrs"/);
});

test("文件资产详情使用可关闭的内容预览抽屉", async () => {
  const source = await readSource("src/views/base/file/index.vue");

  assert.match(source, /<ProDrawer\b[^>]*@closed="resetDetail"/);
  assert.match(source, /GetFileBlob/);
  assert.match(source, /URL\.revokeObjectURL/);
  assert.doesNotMatch(source, /ElMessageBox\.alert/);
});

test("出库脱敏响应字段缺失 ref 时使用空引用", async () => {
  const source = await readSource("src/views/base/redact-output-policy/index.vue");

  assert.match(source, /function normalizeRef\(ref\?: string\)/);
  assert.match(source, /\(ref \?\? ""\)\.split\("\/"\)/);
});

test("脱敏列表和下拉使用中文名称并保持简洁选择器", async () => {
  const [storageSource, outputSource] = await Promise.all([
    readSource("src/views/base/redact-storage-policy/index.vue"),
    readSource("src/views/base/redact-output-policy/index.vue")
  ]);
  const requestApisBlock = outputSource.match(/async function requestApis\(\) \{[\s\S]*?\n\}/)?.[0];

  assert.match(storageSource, /defBaseRedactStoragePolicyService\.ListBaseRedactStorageTable/);
  assert.match(storageSource, /item\.comment/);
  assert.match(storageSource, /table_comment/);
  assert.match(outputSource, /item\.service_desc/);
  assert.match(outputSource, /api\.desc/);
  assert.match(outputSource, /apiLabel/);
  assert.match(outputSource, /isGetApi/);
  assert.match(outputSource, /api\.method\.toUpperCase\(\) === "GET"/);
  assert.match(outputSource, /OptionBaseApi\(\{ include_public: true \}\)/);
  assert.ok(requestApisBlock, "缺少 API 选项请求方法");
  assert.doesNotMatch(requestApisBlock, /requestResponseFields\(api\.id\)/);
  assert.match(outputSource, /mode: BaseRedactOutputPolicyMode\.BASE_REDACT_OUTPUT_POLICY_MODE_FULL/);
  assert.doesNotMatch(outputSource, /apiOptionTooltip|<el-tooltip/);
});

test("消息标题单独打开正文，发送详情只展示投递信息", async () => {
  const source = await readSource("src/views/base/message/index.vue");
  const sendDetailDialog = source.match(/<ProDrawer(?=[^>]*v-model="detail\.visible")[\s\S]*?<\/ProDrawer>/)?.[0];

  assert.match(source, /prop: "title"[\s\S]*?openContent\(row\.id\)/);
  assert.match(source, /system\.base\.message\.content\.title/);
  assert.match(source, /system\.base\.message\.send_detail\.title/);
  assert.match(source, /function openContent\(id: number\)/);
  assert.match(source, /prop: "operation"[\s\S]*?message-operation-column/);
  assert.doesNotMatch(source, /prop: "operation"[\s\S]*?width: 380/);
  assert.match(source, /whiteSpace: "nowrap"[\s\S]*?\n\s*\},\n\s*resolvePersistedMessage\(row\.title\)/);
  assert.ok(sendDetailDialog, "缺少发送详情抽屉");
  assert.doesNotMatch(sendDetailDialog, /message-detail-content|detail\.data\.form\?\.content/);
});

test("消息页面单删和提交都使用正确的表单数据", async () => {
  const source = await readSource("src/views/base/message/index.vue");
  const submitBlock = source.match(/async function handleSubmit\(\) \{[\s\S]*?\n\}/)?.[0];
  const deleteBlock = source.match(/async function handleDelete\([\s\S]*?\n\}/)?.[0];
  assert.ok(submitBlock, "缺少消息提交方法");
  assert.ok(deleteBlock, "缺少消息删除方法");
  assert.match(submitBlock, /const valid = await formDialogRef\.value\?\.validate\(\);/);
  assert.match(deleteBlock, /typeof item === "object" \? item\.id : item/);
});

test("缓存和 API 日志搜索使用后端 keyword 字段", async () => {
  const [cacheSource, apiLogSource] = await Promise.all([
    readSource("src/views/tool/cache/index.vue"),
    readSource("src/views/base/api-log/index.vue")
  ]);
  assert.match(cacheSource, /prop: "key"[\s\S]*search: \{ el: "input", key: "keyword"/);
  assert.match(apiLogSource, /prop: "operation"[\s\S]*search: \{ el: "input", key: "keyword"/);
});

test("入库脱敏策略清空已有规则时提交删除请求", async () => {
  const source = await readSource("src/views/base/redact-storage-policy/index.vue");
  assert.match(source, /const removedIds = form\.column_rows\.filter\(row => row\.id > 0 && !row\.rule_id\)/);
  assert.match(source, /DeleteBaseRedactStoragePolicy\(\{ id: removedIds\.join\(","\) \}\)/);
});

test("入库脱敏策略编辑回填同表全部字段", async () => {
  const source = await readSource("src/views/base/redact-storage-policy/index.vue");
  assert.match(source, /PageBaseRedactStoragePolicy\(\{ table_name: tableName, column_name: "", source_name: sourceName, tenant_id: tenantId/);
  assert.match(source, /for \(const policy of policies\) \{[\s\S]*?applyPolicy\(row, policy\)/);
});

test("脱敏策略列表按表和接口消息分组并批量操作", async () => {
  const [storageSource, outputSource] = await Promise.all([
    readSource("src/views/base/redact-storage-policy/index.vue"),
    readSource("src/views/base/redact-output-policy/index.vue")
  ]);
  assert.match(storageSource, /base_redact_storage_policies \?\? \[\]/);
  assert.match(storageSource, /item\.policies\.map\(policy => policy\.id\)/);
  assert.match(outputSource, /base_redact_output_policies \?\? \[\]/);
  assert.match(outputSource, /item\.policies\.map\(policy => policy\.id\)/);
  assert.match(outputSource, /group\?\.policies/);
});

test("SSE 和资源地址只使用有效的协议与路由格式", async () => {
  const [sseSource, utilsSource] = await Promise.all([
    readSource("src/api/base/v1/sse.ts"),
    readSource("../../core/src/utils/utils.ts")
  ]);
  assert.match(sseSource, /new URL\(`\$\{SSE_URL\}\/\$\{encodeURIComponent\(request\.stream\)\}`/);
  assert.match(sseSource, /url\.searchParams\.set\("channel_id", request\.channel_id\)/);
  assert.ok(utilsSource.includes('if (/^[a-z][a-z0-9+.-]*:/i.test(value)) return "";'));
});

test("用户默认性别为保密且凭据轮换需要确认", async () => {
  const [userSource, oauthSource] = await Promise.all([
    readSource("src/views/base/user/index.vue"),
    readSource("src/views/base/oauth-client/index.vue")
  ]);
  assert.match(userSource, /gender: 1/);
  assert.match(oauthSource, /await confirmAction\(/);
  assert.match(oauthSource, /system\.base\.oauth_client\.confirm\.rotate_credentials/);
});

test("新增回归校验使用的国际化键在四种语言中均存在", async () => {
  const locales = await Promise.all(["zh-CN", "en-US", "ja-JP", "zh-TW"].map(locale => readSource(`src/locales/${locale}.json`)));
  const requiredKeys = [
    "system.base.message_category.resource",
    "system.backup.validation.archive_record_id_positive",
    "system.backup.validation.backup_record_id_positive"
  ];

  for (const source of locales) {
    const messages = JSON.parse(source) as Record<string, string>;
    for (const key of requiredKeys) assert.ok(messages[key], `缺少国际化键: ${key}`);
  }
});

test("项目授权新增弹窗默认使用有效授权类型", async () => {
  const source = await readSource("src/views/base/tenant-project-grant/index.vue");

  assert.match(
    source,
    /const DEFAULT_SUBJECT_TYPE = BaseTenantProjectGrantSubjectType\.BASE_TENANT_PROJECT_GRANT_SUBJECT_TYPE_POST;/
  );
  assert.match(source, /subject_type: DEFAULT_SUBJECT_TYPE/);
  assert.match(source, /formData\.subject_type = DEFAULT_SUBJECT_TYPE;/);
  assert.match(source, /await Promise\.all\(\[loadProjectOptions\(\), loadSubjectOptions\(\)\]\)/);
});

test("切换登录租户时清理共享租户选项缓存", async () => {
  const source = await readSource("../../core/src/stores/modules/user.ts");
  assert.match(source, /import \{ invalidateTenantOptions \} from "@\/utils\/tenant";/);
  const clearAuthBlock = source.match(/clearAuthData\(\) \{[\s\S]*?\n    \},/)?.[0];
  assert.ok(clearAuthBlock, "缺少认证数据清理方法");
  assert.match(clearAuthBlock, /invalidateTenantOptions\(\);/);
});

test("项目授权主体选项遵循当前租户请求范围", async () => {
  const source = await readSource("src/views/base/tenant-project-grant/index.vue");
  const block = source.match(/async function requestSubjectOptions\([\s\S]*?\n\}/)?.[0];

  assert.match(source, /if \(isDefaultTenant\.value\) await loadTenantOptions\(true\);/);
  assert.match(source, /\.\.\.\(isDefaultTenant\.value \? \{ tenant_id: formData\.tenant_id \} : \{\}\)/);
  assert.ok(block, "缺少项目授权主体选项请求方法");
  assert.match(block, /const requestTenantId = toRequestTenantId\(tenantId\);/);
  assert.equal((block.match(/tenant_id: requestTenantId/g) ?? []).length, 4);
  assert.doesNotMatch(block, /tenant_id: tenantId/);
});

test("退出成功后才等待路由跳转到登录页", async () => {
  const source = await readSource("../../core/src/layouts/components/Header/components/Avatar.vue");
  assert.match(source, /const logout = async \(\) =>/);
  assert.match(source, /if \(!await userStore\.logout\(\)\) return;[\s\S]*?await router\.replace\(LOGIN_URL\);/);
});

test("角色权限树默认展开且可切换父子联动", async () => {
  const source = await readSource("src/views/base/role/index.vue");

  assert.match(source, /:default-expand-all="true"/);
  assert.match(source, /<el-checkbox v-model="parentChildLinked"/);
  assert.match(source, /:check-strictly="!parentChildLinked"/);
  assert.match(source, /const parentChildLinked = ref\(false\)/);
  assert.match(source, /handelParentChildLinkedChange/);
  assert.match(source, /checkStrictly: independentMenus.value/);
  assert.match(source, /submitData.menus = roleMenuSelection\(menuPermOptions.value, formData.menus\).menus/);
  assert.match(source, /defaultExpandAll: true/);
  assert.match(source, /menus: \[\]/);
  assert.match(source, /formData\.menus = \[\]/);
});

test("角色表单按目标租户加载菜单权限上限", async () => {
  const [pageSource, protoSource] = await Promise.all([
    readSource("src/views/base/role/index.vue"),
    readSource("../../../../../backend/api/proto/system/admin/v1/base_menu.proto")
  ]);

  assert.match(protoSource, /optional int64 tenant_id = 4[\s\S]*目标租户ID/);
  assert.match(pageSource, /function requestMenuPermOptions\(roleId\?: number, tenantId\?: number\)/);
  assert.match(pageSource, /OptionBaseMenu\(\{[\s\S]*role_id: roleId,[\s\S]*tenant_id: toRequestTenantId\(tenantId\)[\s\S]*\}\)/);
  assert.match(pageSource, /loadMenuPermOptions\(undefined, formData\.tenant_id\)/);
});

test("定时任务操作列使用统一操作按钮配置", async () => {
  const source = await readSource("src/views/base/job/index.vue");

  assert.match(source, /prop: "operation"[\s\S]*?cellType: "actions"[\s\S]*?actions:/);
  assert.doesNotMatch(source, /renderOperationCell|job-operation|job-action/);
});

test("定时任务编辑弹窗使用大尺寸响应式布局", async () => {
  const source = await readSource("src/views/base/job/index.vue");

  assert.match(source, /width="min\(1200px, calc\(100vw - 32px\)\)"/);
  assert.match(source, /top="4vh"/);
});

test("项目授权范围提供开关含义说明", async () => {
  const source = await readSource("src/views/base/tenant-project-grant/index.vue");
  assert.match(source, /labelTooltip: t\("system\.base\.tenant_project_grant\.tooltip\.scope"\)/);

  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const messages = JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>;
    assert.ok(messages["system.base.tenant_project_grant.tooltip.scope"], `缺少 ${locale} 授权范围说明`);
  }
});

test("项目授权列表沿用统一租户列展示规则", async () => {
  const source = await readSource("src/views/base/tenant-project-grant/index.vue");
  const tenantColumn = source.match(/\.\.\.tenantColumns\(\{[^}]+\}\)/)?.[0];

  assert.ok(tenantColumn, "项目授权列表缺少租户列配置");
  assert.doesNotMatch(tenantColumn, /isShow:\s*false/);
  assert.doesNotMatch(tenantColumn, /isSetting:\s*false/);
});

test("文件管理列表使用统一租户列展示规则", async () => {
  const source = await readSource("src/views/base/file/index.vue");

  assert.match(source, /tenantColumns\(\{ label: t\("common\.field\.tenant"\), minWidth: 100 \}\)/);
  assert.doesNotMatch(source, /system\.base\.file\.field\.tenant/);
});

test("携带租户查询的列表统一将租户作为第一业务列和第一个查询字段", async () => {
  const pages = [
    "api-log/index.vue",
    "data-access-log/index.vue",
    "dept/index.vue",
    "file/index.vue",
    "login-log/index.vue",
    "message/index.vue",
    "oauth-client/index.vue",
    "online-session/index.vue",
    "operation-log/index.vue",
    "permission-log/index.vue",
    "policy-evaluation-log/index.vue",
    "post/index.vue",
    "role/index.vue",
    "tenant-project-grant/index.vue",
    "user/index.vue"
  ];

  for (const page of pages) {
    const source = await readSource(`src/views/base/${page}`);
    const columns = source.match(/const columns = computed<ColumnProps\[\]>\(\(\) => \[([\s\S]*?)\n\]\);/)?.[1];
    assert.ok(columns, `${page} 缺少标准列配置`);
    assert.ok(columns.indexOf("tenantColumns(") >= 0, `${page} 缺少统一租户列`);
    assert.ok(columns.indexOf("tenantColumns(") < columns.indexOf('{ prop: "'), `${page} 的租户列不是第一业务列`);
  }

  const tenantSource = await readSource("../../core/src/tenant.ts");
  assert.match(tenantSource, /order: options\.order \?\? 1/);
});

test("租户筛选列表统一归一化普通租户的查询租户", async () => {
  const normalizedPages = [
    "api-log/index.vue",
    "data-access-log/index.vue",
    "login-log/index.vue",
    "message/index.vue",
    "operation-log/index.vue",
    "permission-log/index.vue",
    "policy-evaluation-log/index.vue"
  ];
  for (const page of normalizedPages) {
    const source = await readSource(`src/views/base/${page}`);
    assert.match(source, /toRequestTenantId\(params\.tenant_id\)/, `${page} 未归一化查询租户`);
  }

  const deptSource = await readSource("src/views/base/dept/index.vue");
  assert.match(deptSource, /currentTenantId\.value = toRequestTenantId\(params\.tenant_id\)/);
});

test("日志审计页面统一加载并显示租户名称", async () => {
  const pages = ["api-log", "data-access-log", "login-log", "operation-log", "permission-log", "policy-evaluation-log"];

  for (const page of pages) {
    const source = await readSource(`src/views/base/${page}/index.vue`);
    assert.match(source, /const \{ tenantColumns, loadTenantOptions, resolveTenantLabel(?:, toRequestTenantId)? \} = useTenantScope\(\);/);
    assert.match(source, /onMounted\(\(\) => void loadTenantOptions\(true\)\);/);
    assert.match(
      source,
      /\{ key: "tenant_id", label: t\("common\.field\.tenant"\), format: value => resolveTenantLabel\(\{ tenant_id: value \}\) \}/
    );
    assert.doesNotMatch(source, /\{ key: "tenant_id", label: t\("system\.base\.log\.field\.tenant_id"\) \}/);
  }
});

test("项目授权列表不展示主体编码列且不保留无用翻译", async () => {
  const source = await readSource("src/views/base/tenant-project-grant/index.vue");
  assert.doesNotMatch(source, /prop: "subject_code"[\s\S]*?field\.subject_code/);

  for (const locale of ["zh-CN", "en-US", "ja-JP", "zh-TW"]) {
    const messages = JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>;
    assert.equal(messages["system.base.tenant_project_grant.field.subject_code"], undefined, `仍保留 ${locale} 主体编码翻译`);
  }
});

test("国际化自定义翻译使用响应式语言选项并锁定编辑键和区域", async () => {
  const source = await readSource("src/views/base/i18n-custom/index.vue");

  assert.match(source, /search: \{ el: "select", enum: localeOptions \}/);
  assert.match(source, /async function requestBaseI18nCustomTable[\s\S]*?await loadLanguages\(\);/);
  assert.match(source, /async function handleOpenDialog\(id\?: number\) \{[\s\S]*?await formDialogRef\.value\?\.open\(/);
  assert.match(source, /field: "key"|prop: "key"[\s\S]*?disabled: dialog\.editing/);
  assert.match(source, /prop: "locale"[\s\S]*?disabled: dialog\.editing/);
});

test("基础管理编辑弹窗统一使用通用异步打开控制器", async () => {
  const pages = [
    "area/index.vue",
    "config/index.vue",
    "dept/index.vue",
    "dict/index.vue",
    "dict/item.vue",
    "i18n-custom/index.vue",
    "job/index.vue",
    "language/index.vue",
    "menu/index.vue",
    "oauth-client/index.vue",
    "post/index.vue",
    "role/index.vue",
    "tenant/index.vue",
    "user/index.vue"
  ];
  const sources = await Promise.all(pages.map(page => readSource(`src/views/base/${page}`)));
  for (const source of sources) {
    assert.doesNotMatch(source, /dialogRequestSerial|detailRequestSerial/);
    assert.match(source, /\.value\?\.open\(/);
    assert.match(source, /\.value\?\.close\(/);
  }
});

test("代码生成表弹窗在打开前同步重置且回填后不再清空", async () => {
  const source = await readSource("src/views/tool/code-gen/table/index.vue");
  const openBlock = source.match(/async function handleOpenDialog\(tableId\?: number\) \{[\s\S]*?\n\}/)?.[0];
  const resetBlock = source.match(/function resetForm\(\) \{[\s\S]*?\n\}/)?.[0];

  assert.ok(openBlock, "缺少代码生成表弹窗打开方法");
  assert.ok(resetBlock, "缺少代码生成表弹窗重置方法");
  assert.ok(openBlock.indexOf("resetForm();") < openBlock.indexOf("formDialogRef.value?.open("));
  assert.doesNotMatch(openBlock, /commit:[\s\S]*?resetForm\(\)/);
  assert.doesNotMatch(resetBlock, /nextTick/);
  assert.ok(resetBlock.indexOf("resetFields()") < resetBlock.indexOf("Object.assign(formData"));
});

test("租户项目列表按默认租户展示租户字段并支持扩展列定位", async () => {
  const source = await readSource("src/components/tenant-project/TenantProjectManager.vue");

  assert.match(source, /<FormDialog[\s\S]*?width="min\(640px, calc\(100vw - 32px\)\)"[\s\S]*?label-width="auto"/);
  assert.match(source, /tenantColumns\(\{ label: t\("common\.field\.tenant"\), order: 1 \}\)/);
  assert.match(source, /tenantFormField\(\{ label: t\("common\.field\.tenant"\), disabledOnEdit: true \}\)/);
  assert.match(source, /tenant_id: toRequestTenantId\(params\.tenant_id\)/);
  assert.match(source, /arrangeTenantProjectColumns\(baseColumns, props\.extraColumns/);
  assert.match(source, /prop: "name", label: t\("system\.base\.tenant_project\.field\.name"\),[\s\S]*?search: \{ el: "input" \}/);
  assert.match(source, /prop: "code", label: t\("system\.base\.tenant_project\.field\.code"\),[\s\S]*?search: \{ el: "input" \}/);
  assert.doesNotMatch(source, /TenantProjectText|common\.field\.tenant\} \/ \$\{t\("common\.field\.project"\)\}/);
});

test("项目目录仅允许默认租户执行维护操作", async () => {
  const source = await readSource("src/components/tenant-project/TenantProjectManager.vue");

  assert.match(source, /disabled: \(\) => !isDefaultTenant\.value \|\|[^\n]*base:tenant:project:status/);
  assert.match(source, /hidden: \(\) => !isDefaultTenant\.value \|\|[^\n]*base:tenant:project:update/);
  assert.match(source, /hidden: \(\) => !isDefaultTenant\.value \|\|[^\n]*base:tenant:project:delete/);
  assert.match(source, /hidden: \(\) => !isDefaultTenant\.value \|\|[^\n]*base:tenant:project:create/);
});

test("普通租户管理员在用户列表中不可删除但仍可重置密码", async () => {
  const source = await readSource("src/views/base/user/index.vue");

  assert.match(source, /selectable: row => !isDeleteProtectedManagementUser\(row as BaseUser\)/);
  assert.match(
    source,
    /hidden: scope => isDeleteProtectedManagementUser\(scope\.row as BaseUser\) \|\| !BUTTONS\.value\["base:user:delete"\]/
  );
  assert.match(
    source,
    /hidden: scope => isProtectedManagementUser\(scope\.row as BaseUser\) \|\| !BUTTONS\.value\["base:user:pwd"\]/
  );
  assert.match(source, /updateUndeletableRoleIds\(options\)/);
  assert.match(source, /option\.disabled/);
});

test("限流规则和接口策略列表提供批量选择复选框", async () => {
  const [rulePage, policyPage] = await Promise.all([
    readSource("src/views/base/rate-limit-rule/index.vue"),
    readSource("src/views/base/api-rate-limit-policy/index.vue")
  ]);

  assert.match(rulePage, /const columns = computed<ColumnProps\[]>\(\(\) => \[\s*\{ type: "selection", width: 55 \}/);
  assert.match(policyPage, /const columns = computed<ColumnProps\[]>\(\(\) => \[\s*\{ type: "selection", width: 55 \}/);
});

test("限流算法按类型切换参数并沿用规则默认快照", async () => {
  const [rulePage, policyPage, parameterModel] = await Promise.all([
    readSource("src/views/base/rate-limit-rule/index.vue"),
    readSource("src/views/base/api-rate-limit-policy/index.vue"),
    readSource("src/utils/rateLimit.ts")
  ]);

  assert.match(rulePage, /component: "select", options: algorithmOptions\.value/);
  assert.match(rulePage, /BASE_RATE_LIMIT_ALGORITHM_FIXED_WINDOW/);
  assert.match(rulePage, /BASE_RATE_LIMIT_ALGORITHM_SLIDING_WINDOW_COUNTER/);
  assert.match(rulePage, /BASE_RATE_LIMIT_ALGORITHM_SLIDING_WINDOW_LOG/);
  assert.match(rulePage, /BASE_RATE_LIMIT_ALGORITHM_LEAKY_BUCKET/);
  assert.match(parameterModel, /serializeRateLimitParams/);
  assert.match(policyPage, /parseRateLimitParams\(form\.rule_type, selected\.default_params\)/);
  assert.match(policyPage, /form\.rule_params = JSON\.stringify\(params\)/);
  assert.match(policyPage, /async function submit\(\) \{\s*const valid = await dialogRef\.value\?\.validate\(\);[\s\S]*?if \(!valid \|\| form\.rule_id === undefined\) return;[\s\S]*?const params = serializeRateLimitParams/);
  assert.match(policyPage, /width="min\(1600px, calc\(100vw - 32px\)\)"/);
  assert.match(policyPage, /label-position="left"/);
  assert.match(policyPage, /tooltipFormatter: \(\{ row \}\) =>[\s\S]*?apis\.map\(api => h\("div", \{ class: "api-rate-limit-api-tooltip__item" \}/);
  assert.match(policyPage, /api-rate-limit-api-tooltip__content\s*\{[\s\S]*?flex-direction: column/);
  assert.match(policyPage, /rule_id: undefined/);
  assert.match(policyPage, /placeholder: t\("common\.placeholder\.select"\)/);
  assert.match(policyPage, /\.parameter-grid\s*\{[\s\S]*?width: 100%/);
  assert.match(policyPage, /\.parameter-item :deep\(\.el-input-number\)\s*\{\s*flex: 1;\s*width: 0;/);
});

test("五种限流算法名称和参数摘要在所有系统语言中均已注册", async () => {
  const locales = await Promise.all(
    ["zh-CN", "zh-TW", "en-US", "ja-JP"].map(async locale => JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>)
  );
  const keys = [
    "system.base.rate_limit_rule.algorithm.token_bucket",
    "system.base.rate_limit_rule.algorithm.fixed_window",
    "system.base.rate_limit_rule.algorithm.sliding_window_counter",
    "system.base.rate_limit_rule.algorithm.sliding_window_log",
    "system.base.rate_limit_rule.algorithm.leaky_bucket",
    "system.base.rate_limit_rule.summary.token_bucket",
    "system.base.rate_limit_rule.summary.fixed_window",
    "system.base.rate_limit_rule.summary.sliding_window_counter",
    "system.base.rate_limit_rule.summary.sliding_window_log",
    "system.base.rate_limit_rule.summary.leaky_bucket"
  ];
  for (const locale of locales) {
    for (const key of keys) assert.ok(locale[key], `missing locale key ${key}`);
  }
});

test("AI模型随供应商表单维护，独立模型页已移除", async () => {
  const [providerPage, ...locales] = await Promise.all([
    readSource("src/views/base/ai-provider/index.vue"),
    ...["zh-CN", "zh-TW", "en-US", "ja-JP"].map(async locale =>
      JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>
    )
  ]);
  await assert.rejects(readSource("src/views/base/ai-model/index.vue"));
  await assert.rejects(readSource("src/api/system/admin/v1/ai_model.ts"));

  assert.match(providerPage, /categoryConfigFields: Partial<Record<AiModelCategory, string\[\]>>/);
  assert.match(providerPage, /slotName: "models"/);
  assert.match(providerPage, /for \(const key of categoryConfigFields\[category\] \?\? \[\]\)/);
  assert.match(providerPage, /models: \w+\.models\.map\(model => buildModelPayload\(model\)\)/);
  assert.match(providerPage, /context_window_k/);
  assert.match(providerPage, /max_tokens_k/);
  assert.match(providerPage, /reasoning_effort/);
  assert.match(providerPage, /reasoning_summary/);
  assert.match(providerPage, /web_search_enabled/);
  assert.match(providerPage, /max_input_tokens_k/);
  assert.match(providerPage, /kTokensToTokens/);
  assert.match(providerPage, /tokensToKTokens/);
  assert.doesNotMatch(providerPage, /models_json|parseModelConfigs/);

  const requiredKeys = [
    "system.base.ai.model.field.category",
    "system.base.ai.model.field.context_window_k",
    "system.base.ai.model.field.max_tokens_k",
    "system.base.ai.model.field.context_window_tip",
    "system.base.ai.model.field.max_tokens_tip",
    "system.base.ai.model.field.reasoning_effort",
    "system.base.ai.model.field.reasoning_summary",
    "system.base.ai.model.field.reasoning_effort_tip",
    "system.base.ai.model.field.reasoning_summary_tip",
    "system.base.ai.model.field.temperature_tip",
    "system.base.ai.model.field.web_search_enabled",
    "system.base.ai.model.field.web_search_enabled_tip",
    "system.base.ai.model.field.max_input_tokens_k",
    "system.base.ai.model.field.max_input_tokens_tip",
    "system.base.ai.model.value.auto",
    "system.base.ai.model.reasoning_effort.none",
    "system.base.ai.model.reasoning_effort.minimal",
    "system.base.ai.model.reasoning_effort.low",
    "system.base.ai.model.reasoning_effort.medium",
    "system.base.ai.model.reasoning_effort.high",
    "system.base.ai.model.reasoning_effort.xhigh",
    "system.base.ai.model.reasoning_effort.max",
    "system.base.ai.model.reasoning_summary.off",
    "system.base.ai.model.reasoning_summary.auto",
    "system.base.ai.model.reasoning_summary.concise",
    "system.base.ai.model.reasoning_summary.detailed",
    "system.base.ai.model.category.chat",
    "system.base.ai.model.category.embedding",
    "system.base.ai.model.category.rerank",
    "system.base.ai.model.category.image",
    "system.base.ai.model.category.video",
    "system.base.ai.model.category.audio",
    "system.base.ai_provider.field.models",
    "system.base.ai_provider.model.add",
    "system.base.ai_provider.model.edit",
    "system.base.ai_provider.model.test",
    "system.base.ai_provider.model.validation.duplicate",
    "system.base.ai_provider.model.validation.required"
  ];
  for (const locale of locales) {
    for (const key of requiredKeys) assert.ok(locale[key], `missing locale key ${key}`);
  }
});

test("供应商页支持保存前连通性测试", async () => {
  const [providerPage, providerApi, ...locales] = await Promise.all([
    readSource("src/views/base/ai-provider/index.vue"),
    readSource("src/api/system/admin/v1/ai_provider.ts"),
    ...["zh-CN", "zh-TW", "en-US", "ja-JP"].map(async locale =>
      JSON.parse(await readSource(`src/locales/${locale}.json`)) as Record<string, string>
    )
  ]);

  assert.match(providerPage, /async function testProviderModels\(\)[\s\S]*?TestAiProviderModels\(\{ ai_provider: payload \}\)/);
  assert.match(providerApi, /TestAiProviderModels\(request:/);
  assert.match(providerApi, /url: `\$\{AI_PROVIDER_URL\}\/test-models`, method: "post"/);
  assert.match(providerApi, /ListAiProviderOptions\(request:/);
  assert.match(providerApi, /url: `\$\{AI_PROVIDER_URL\}\/options`, method: "get"/);

  for (const locale of locales) {
    assert.ok(locale["system.base.ai.model.action.test_success"], "missing model test success locale");
    assert.ok(locale["system.base.ai.model.action.test_failed"], "missing model test failure locale");
  }
});

test("快捷指令和动态翻译只在查看时使用抽屉，编辑保留对话框", async () => {
  for (const file of ["views/ai/shortcut/shortcut-dialog", "components/i18n/DynamicI18nEditor"]) {
    const source = await readSource(`src/${file}.vue`);
    assert.match(source, /:is="viewOnly \? ProDrawer : ProDialog"/);
  }
});

test("快捷入口详情可直接切换只读标签，分步校验和保存仅用于新增编辑", async () => {
  const source = await readSource("src/views/ai/shortcut/shortcut-dialog.vue");
  const tabs = source.match(/<el-tabs v-if="viewOnly"[\s\S]*?<\/el-tabs>/)?.[0] ?? "";
  assert.match(tabs, /name="basic"[\s\S]*?<ProForm[^>]* disabled/);
  assert.match(tabs, /name="graph"[^>]* lazy/);
  assert.doesNotMatch(tabs, /:rules=|<el-steps/);
  assert.match(source, /<el-radio-group v-else v-model="useFlow"/);
  assert.match(source, /<template v-else>\s*<el-steps[\s\S]*?:rules="rules"/);
  const footer = source.match(/<template #footer>([\s\S]*?)<\/template>/)?.[1] ?? "";
  const [viewActions, editActions] = footer.split("<div v-else");
  assert.match(viewActions, /v-if="viewOnly"[\s\S]*common\.action\.close/);
  assert.equal(viewActions.match(/<el-button\b/g)?.length, 1);
  assert.match(editActions, /@click="activeStep--"[\s\S]*@click="nextStep"[\s\S]*@click="save"/);
});

test("代码生成进度和命令输出各用一个抽屉，命令输出按文本渲染", async () => {
  const source = await readSource("src/views/tool/code-gen/components/CodeGenProgressDialog.vue");
  assert.equal(source.match(/<ProDrawer\b/g)?.length, 2);
  assert.match(source, /<pre[^>]*>\{\{ output\?\.text \}\}<\/pre>/);
  assert.doesNotMatch(source, /dangerouslyUseHTMLString|v-html/);
});

test("Swagger 仅在 History 模式下启用深链接，避免覆盖 Hash 路由", async () => {
  const source = await readSource("src/views/tool/api-doc/index.vue");
  assert.match(source, /deepLinking: import\.meta\.env\.VITE_ROUTER_MODE === "history"/);
});

test("删除确认单独处理取消和关闭，并向调用方返回异步结果", async () => {
  const pages = ["language", "i18n-custom", "redact-rule", "redact-storage-policy", "redact-output-policy", "script", "oauth-client", "tenant-project-grant"];
  for (const page of pages) {
    const source = await readSource(`src/views/base/${page}/index.vue`);
    const handler = source.match(/function (?:handleDelete|deleteItems)\([\s\S]*?\n\}/)?.[0];
    assert.ok(handler, page);
    assert.match(handler, /return confirmAction\([\s\S]+\.then\([\s\S]+,\s*handleConfirmDismissal\s*\)/, page);
  }
});

test("消息模板和发送渠道固定已有配置键，参数值仍可编辑", async () => {
  const [template, provider, kvList] = await Promise.all([
    readSource("src/views/base/message-template/index.vue"),
    readSource("src/views/base/message-provider/index.vue"),
    readSource("../../core/src/components/ProForm/components/KvList.vue")
  ]);

  assert.match(template, /dialog\.editing && Object\.keys\(formData\.config \?\? \{\}\)\.length > 0/);
  assert.match(template, /keyInputProps: \{ maxlength: 128, disabled: fixedConfigKeys\.value \}/);
  assert.match(provider, /keyInputProps: \{ maxlength: 128, disabled: true \}/);
  assert.match(kvList, /v-if="!fixedKeys"[^>]*@click="handleRemove\(index\)"/);
  assert.match(kvList, /v-if="!fixedKeys"[^>]*@click="handleAdd"/);
  assert.match(kvList, /v-model="item\.value" v-bind="resolvedValueInputProps"/);
});

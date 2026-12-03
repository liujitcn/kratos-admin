<template>
  <el-popover
    v-bind="$attrs"
    v-model:visible="popoverVisible"
    placement="bottom-end"
    width="min(360px, calc(100vw - 24px))"
    trigger="click"
    @show="refresh"
  >
    <template #reference>
      <el-badge class="notification-trigger" :value="badgeValue" :hidden="unreadTotal === 0" :max="99">
        <el-icon :size="24"><Bell /></el-icon>
      </el-badge>
    </template>
    <div class="notification-panel">
      <div class="notification-header">
        <el-text tag="strong">{{ t("system.notification.title") }}</el-text>
        <el-button link type="primary" @click="markAllRead">{{ t("system.notification.action.mark_all_read") }}</el-button>
      </div>
      <div class="notification-list">
        <el-button
          v-for="item in notifications"
          :key="item.id"
          class="admin-custom-button notification-item"
          :class="{ 'is-unread': !item.read_at }"
          native-type="button"
          @click="openNotification(item)"
        >
          <span class="notification-category-icon" :style="{ color: item.category_color || undefined }" aria-hidden="true">
            <component :is="resolveNotificationIcon(item.category_icon)" />
          </span>
          <span class="notification-status" :style="{ backgroundColor: item.category_color || undefined }" aria-hidden="true"></span>
          <span class="notification-title">{{ resolvePersistedMessage(item.title) }}</span>
          <span class="notification-time">{{ formatDateTime(item.received_at) }}</span>
        </el-button>
        <el-empty v-if="notifications.length === 0" :description="t('system.notification.empty')" :image-size="72" />
      </div>
      <el-button class="notification-more" text @click="openInbox">{{ t("system.notification.action.view_all") }}</el-button>
    </div>
  </el-popover>
  <ProDialog
    ref="detailDialogRef"
    v-model="detailVisible"
    :title="resolvePersistedMessage(detail?.title)"
    width="720px"
    destroy-on-close
    :show-footer="false"
  >
    <div v-if="detail" class="notification-detail">
      <div class="notification-detail-meta">
        <span class="notification-detail-category" :style="{ color: detail.category_color || undefined }">
          <component :is="resolveNotificationIcon(detail.category_icon)" />
          <span>{{ detail.category_name }}</span>
        </span>
        <span>{{ formatDateTime(detail.received_at) }}</span>
      </div>
      <RichTextPreview
        v-if="detail.content_format === MessageContentFormat.MESSAGE_CONTENT_FORMAT_RICH_TEXT"
        class="notification-detail-content"
        :model-value="resolvePersistedMessage(detail.content)"
      />
      <pre v-else class="notification-detail-content">{{ resolvePersistedMessage(detail.content) }}</pre>
      <el-button
        v-if="detail.action_type === MessageActionType.MESSAGE_ACTION_TYPE_VIEW_KEY && actionRouteName"
        type="primary"
        @click="openAction"
      >
        {{ t("common.action.view") }}
      </el-button>
    </div>
  </ProDialog>
</template>

<script setup lang="ts">
import { formatDateTime } from "@liujitcn/kratos-admin-core/format";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { t } from "@liujitcn/kratos-admin-core";
import ProDialog from "@liujitcn/kratos-admin-core/components/Dialog/ProDialog.vue";
import RichTextPreview from "@liujitcn/kratos-admin-core/components/RichTextPreview/index.vue";
import { defNotificationService } from "@liujitcn/kratos-admin-system/api/base/v1/notification";
import { subscribeSseEvent, type SseStop } from "@liujitcn/kratos-admin-system/api/base/v1/sse";
import type { Notification, NotificationDetail } from "@liujitcn/kratos-admin-system/rpc/base/v1/notification";
import {
  MessageActionType,
  MessageContentFormat,
  NotificationView
} from "@liujitcn/kratos-admin-system/rpc/base/v1/notification";
import { resolvePersistedMessage } from "../../utils/persisted-message";
import { isNotificationActionRouteAvailable, resolveNotificationAction } from "../../utils/notification-action";

const router = useRouter();
const popoverVisible = ref(false);
const detailDialogRef = ref<InstanceType<typeof ProDialog>>();
const unreadTotal = ref(0);
const latestDeliveryID = ref(0);
const notifications = ref<Notification[]>([]);
const detailVisible = ref(false);
const detail = ref<NotificationDetail>();
let stopSse: SseStop | undefined;

defineOptions({ name: "Notification", inheritAttrs: false });

const badgeValue = computed(() => Math.min(unreadTotal.value, 99));
const actionRoute = computed(() => resolveNotificationAction(detail.value?.action_target, detail.value?.action_params));
const actionRouteName = computed(() => actionRoute.value?.name ?? "");
const notificationIcons = {
  Bell,
  Calendar,
  ChatDotRound,
  CircleCheckFilled,
  CollectionTag,
  DataAnalysis,
  InfoFilled,
  List,
  Lock,
  Message,
  Promotion,
  Setting,
  User,
  WarningFilled
};

onMounted(() => {
  void refresh();
  stopSse = subscribeSseEvent(
    { stream: "base.notification", channel_id: undefined },
    "inbox.changed",
    raw => {
      try {
        return JSON.parse(raw) as Record<string, unknown>;
      } catch {
        return null;
      }
    },
    () => void refresh()
  );
});

onBeforeUnmount(() => stopSse?.());

/** 刷新未读汇总和最近消息。 */
async function refresh() {
  const [summary, page] = await Promise.all([
    defNotificationService.GetNotificationSummary({}),
    defNotificationService.PageNotification({ view: NotificationView.NOTIFICATION_VIEW_UNREAD, category_id: undefined, priority: undefined, cursor_id: 0, page_num: 1, page_size: 5 })
  ]);
  unreadTotal.value = summary.unread_total;
  latestDeliveryID.value = summary.latest_delivery_id;
  notifications.value = page.notifications;
}

/** 标记全部消息为已读。 */
async function markAllRead() {
  if (!latestDeliveryID.value) return;
  await defNotificationService.MarkAllNotificationRead({ before_delivery_id: latestDeliveryID.value });
  await refresh();
}

/** 打开下拉消息详情并标记消息为已读。 */
async function openNotification(row: Notification) {
  popoverVisible.value = false;
  const action = resolveNotificationAction(row.action_target, row.action_params);
  if (action?.name === "WorkflowApproval") {
    if (!isNotificationActionRouteAvailable(router, action)) {
      ElMessage.warning(t("core.auth.no_permission"));
      return;
    }
    if (!row.read_at) {
      await defNotificationService.MarkNotificationRead({ ids: [row.id] });
      unreadTotal.value = Math.max(0, unreadTotal.value - 1);
    }
    notifications.value = notifications.value.filter(item => item.id !== row.id);
    void router.push(action);
    return;
  }
  const wasUnread = !row.read_at;
  await detailDialogRef.value?.open({
    load: async () => {
      const [notification] = await Promise.all([
        defNotificationService.GetNotification({ id: row.id }),
        wasUnread ? defNotificationService.MarkNotificationRead({ ids: [row.id] }) : Promise.resolve()
      ]);
      return notification;
    },
    commit: notification => {
      detail.value = notification;
    }
  });
  notifications.value = notifications.value.filter(item => item.id !== row.id);
  if (wasUnread) unreadTotal.value = Math.max(0, unreadTotal.value - 1);
}

/** 打开完整收件箱。 */
function openInbox() {
  popoverVisible.value = false;
  void router.push({ name: "NotificationInbox" });
}

/** 执行通知携带的稳定 viewKey 动作。 */
function openAction() {
  const route = actionRoute.value;
  if (!route) return;
  if (!isNotificationActionRouteAvailable(router, route)) {
    ElMessage.warning(t("core.auth.no_permission"));
    return;
  }
  detailVisible.value = false;
  void router.push(route);
}

/** 解析收件箱分类图标，未知图标使用默认图标。 */
function resolveNotificationIcon(icon: string) {
  // 使用自有属性判定，避免原型链上的属性（如 constructor）被误判为合法图标键。
  if (!Object.hasOwn(notificationIcons, icon)) return CollectionTag;
  return notificationIcons[icon as keyof typeof notificationIcons];
}
</script>

<style scoped lang="scss">
.notification-trigger {
  display: inline-flex;
  width: 24px;
  height: 24px;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.notification-panel {
  box-sizing: border-box;
  min-width: 0;
  min-height: 160px;
  max-width: 100%;
  overflow-x: hidden;
}

.notification-list {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  max-width: 100%;
  max-height: min(440px, calc(100vh - 240px));
  overflow-x: hidden;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.notification-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.notification-item {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  justify-content: flex-start;
  width: 100%;
  padding: 10px 0;
  border: 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
  background: transparent;
  color: var(--el-text-color-primary);
  cursor: pointer;
  text-align: left;

  & + & {
    margin-left: 0;
  }

  // Element Plus 用 span 包裹默认插槽，标题和时间需要在这一层分配宽度。
  > :deep(span) {
    display: flex;
    flex: 1;
    gap: 8px;
    align-items: center;
    min-width: 0;
  }
}

.notification-status {
  width: 7px;
  height: 7px;
  flex: 0 0 7px;
  border-radius: 50%;
  background: var(--el-color-primary);
  visibility: hidden;
}

.notification-category-icon {
  display: inline-flex;
  flex: 0 0 18px;
  align-items: center;
  justify-content: center;
  font-size: 17px;
}

.notification-item.is-unread .notification-status {
  visibility: visible;
}

.notification-title {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.notification-time {
  flex: none;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.notification-more {
  width: 100%;
  margin-top: 8px;
}

.notification-detail-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  margin-bottom: 18px;
  color: var(--el-text-color-secondary);
}

.notification-detail-category {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  line-height: 18px;
}

.notification-detail-category > svg {
  flex: 0 0 18px;
  width: 18px;
  height: 18px;
}

.notification-detail-content {
  min-height: 180px;
  margin: 0 0 16px;
  color: var(--el-text-color-primary);
  font-family: inherit;
  line-height: 1.7;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.notification-detail-content.core-rich-text-preview {
  white-space: normal;
}
</style>

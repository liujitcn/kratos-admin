import Taro, { useDidShow } from '@tarojs/taro'
import { Button, Text, View } from '@tarojs/components'
import { useRef, useState } from 'react'
import {
  KratosNavBar,
  KratosEmpty,
  navigateAppView,
  useAppNavigation,
  t,
  useThemeStore,
} from '@liujitcn/kratos-taro-app-core'
import { UniIcon } from '@liujitcn/kratos-taro-app-ui'
import { defNotificationService } from '../../../api/base/v1/notification'
import type { Notification, NotificationCategory } from '../../../rpc/base/v1/notification'
import { NotificationView } from '../../../rpc/base/v1/notification'
import { refreshNotificationSummary } from '../../../notification'
import { resolvePersistedMessage } from '../../../utils/persisted-message'
import { resolveMessageCategoryIcon } from './icons'
import './message.scss'

/** MessageInboxPage 展示站内信收件箱，并提供全部已读操作。 */
export default function MessageInboxPage() {
  const buttons = useAppNavigation((state) => state.buttons)
  const canOpenDetail = useAppNavigation((state) => state.menus.some((menu) => menu.viewKey === 'MESSAGE_DETAIL'))
  const themeStore = useThemeStore()
  const [items, setItems] = useState<Notification[]>([])
  const [cursorId, setCursorId] = useState(0)
  const [loading, setLoading] = useState(false)
  const [finished, setFinished] = useState(false)
  const [unreadTotal, setUnreadTotal] = useState(0)
  const [selectedView, setSelectedView] = useState(NotificationView.NOTIFICATION_VIEW_INBOX)
  const [categoryId, setCategoryId] = useState<number>()
  const [categoryOptions, setCategoryOptions] = useState<
    NotificationCategory[]
  >([])
  const requestSeqRef = useRef(0)
  const loadingRef = useRef(false)
  const finishedRef = useRef(false)
  const viewOptions = [
    { value: NotificationView.NOTIFICATION_VIEW_INBOX, key: 'system.notification.view.inbox' },
    { value: NotificationView.NOTIFICATION_VIEW_UNREAD, key: 'system.notification.view.unread' },
    {
      value: NotificationView.NOTIFICATION_VIEW_ARCHIVED,
      key: 'system.notification.view.archived',
    },
  ]

  useDidShow(() => {
    void loadCategories().catch(() => undefined)
    void refresh(selectedView, categoryId).catch(() => undefined)
    void refreshNotificationSummary()
      .then(setUnreadTotal)
      .catch(() => undefined)
  })

  /** 加载管理端维护的消息分类。 */
  async function loadCategories() {
    const result = await defNotificationService.ListNotificationCategories({})
    setCategoryOptions(result.categories ?? [])
  }

  /** 刷新站内信列表。 */
  async function refresh(view: NotificationView, category: number | undefined) {
    const seq = ++requestSeqRef.current
    loadingRef.current = true
    finishedRef.current = false
    setItems([])
    setCursorId(0)
    setFinished(false)
    setLoading(true)
    try {
      const result = await defNotificationService.PageNotification({
        view,
        category_id: category,
        priority: undefined,
        cursor_id: 0,
        page_num: 1,
        page_size: 20,
      })
      if (seq !== requestSeqRef.current) return
      setItems(result.notifications)
      setCursorId(result.next_cursor_id)
      finishedRef.current = !result.has_more
      setFinished(!result.has_more)
    } finally {
      if (seq === requestSeqRef.current) {
        loadingRef.current = false
        setLoading(false)
      }
    }
  }

  /** 加载下一页。 */
  async function loadMore() {
    if (loadingRef.current || finishedRef.current) return
    const seq = requestSeqRef.current
    loadingRef.current = true
    setLoading(true)
    try {
      const result = await defNotificationService.PageNotification({
        view: selectedView,
        category_id: categoryId,
        priority: undefined,
        cursor_id: cursorId,
        page_num: 1,
        page_size: 20,
      })
      if (seq !== requestSeqRef.current) return
      setItems((current) => [...current, ...result.notifications])
      setCursorId(result.next_cursor_id)
      finishedRef.current = !result.has_more
      setFinished(!result.has_more)
    } finally {
      if (seq === requestSeqRef.current) {
        loadingRef.current = false
        setLoading(false)
      }
    }
  }

  /** 切换收件箱视图。 */
  function changeView(view: NotificationView) {
    setSelectedView(view)
    void refresh(view, categoryId).catch(() => undefined)
  }

  /** 切换消息分类。 */
  function changeCategory(id?: number) {
    setCategoryId(id)
    void refresh(selectedView, id).catch(() => undefined)
  }

  /** 按全局投递水位标记全部已读，不受当前分类和分页限制。 */
  async function markAllRead() {
    if (!buttons.has('app:message:readAll')) return
    const summary = await defNotificationService.GetNotificationSummary({})
    if (!summary.latest_delivery_id) return
    await defNotificationService.MarkAllNotificationRead({
      before_delivery_id: summary.latest_delivery_id,
    })
    await refresh(selectedView, categoryId)
    setUnreadTotal(await refreshNotificationSummary())
  }

  /** toggleArchive 确认后归档消息，恢复操作沿用原有流程。 */
  async function toggleArchive(item: Notification) {
    if (!buttons.has(item.archived_at ? 'app:message:restore' : 'app:message:archive')) return
    if (item.archived_at) await defNotificationService.RestoreNotification({ id: item.id })
    else {
      if (!item.allow_archive) return
      const result = await Taro.showModal({
        title: t('system.notification.action.archive'),
        content: t('system.notification.archive_confirm'),
        confirmText: t('system.notification.action.archive'),
        cancelText: t('common.action.cancel'),
        confirmColor: themeStore.colors.primary,
        cancelColor: themeStore.colors.textMuted,
      })
      if (!result.confirm) return
      await defNotificationService.ArchiveNotification({ id: item.id })
    }
    await refresh(selectedView, categoryId)
    setUnreadTotal(await refreshNotificationSummary())
  }

  /** deleteItem 确认后删除消息并刷新列表和未读数。 */
  async function deleteItem(item: Notification) {
    if (!item.allow_delete || !buttons.has('app:message:delete')) return
    const result = await Taro.showModal({
      title: t('system.notification.action.delete'),
      content: t('system.notification.delete_confirm'),
      confirmText: t('system.notification.action.delete'),
      cancelText: t('common.action.cancel'),
      confirmColor: themeStore.colors.danger,
      cancelColor: themeStore.colors.textMuted,
    })
    if (!result.confirm) return
    await defNotificationService.DeleteNotification({ id: item.id })
    await refresh(selectedView, categoryId)
    setUnreadTotal(await refreshNotificationSummary())
  }

  /** 仅在详情页可见时跳转，读取成功后由详情页处理已读状态。 */
  function openDetail(item: Notification) {
    if (!canOpenDetail) return
    navigateAppView('MESSAGE_DETAIL', { id: String(item.id) })
  }

  /** 空态提示语随当前视图切换。 */
  function emptyHintKey() {
    if (selectedView === NotificationView.NOTIFICATION_VIEW_UNREAD)
      return 'system.notification.empty_unread_hint'
    if (selectedView === NotificationView.NOTIFICATION_VIEW_ARCHIVED)
      return 'system.notification.empty_archived_hint'
    return 'system.notification.empty_inbox_hint'
  }

  const showSkeleton = loading && items.length === 0

  return (
    <View
      className={`message-page ${
        themeStore.theme === 'light' ? 'theme-light' : 'theme-dark'
      }`}
    >
      <KratosNavBar
        title={t('system.notification.title')}
        variant='tab'
        action={buttons.has('app:message:readAll') && selectedView !== NotificationView.NOTIFICATION_VIEW_ARCHIVED && unreadTotal > 0
          ? { display: 'text', label: t('system.notification.mark_all_read'), onClick: () => void markAllRead().catch(() => undefined) }
          : undefined}
      />
      {categoryOptions.length > 0 && (
        <View className='k-chips'>
          <View
            className={`k-ch${categoryId === undefined ? ' k-ch--pri' : ''}`}
            onClick={() => changeCategory()}
          >
            {t('system.notification.view.inbox')}
          </View>
          {categoryOptions.map((category) => (
            <View
              key={category.id}
              className={`k-ch${categoryId === category.id ? ' k-ch--pri' : ''}`}
              onClick={() => changeCategory(category.id)}
            >
              <UniIcon
                type={resolveMessageCategoryIcon(category.icon)}
                size={16}
                color={category.color || '#64748b'}
              />
              {category.name}
            </View>
          ))}
        </View>
      )}
      <View className='k-pills message-tabs'>
        {viewOptions.map((option) => (
          <View
            key={option.value}
            className={`k-pills__item message-tab${
              selectedView === option.value ? ' k-pills__item--on' : ''
            }`}
            onClick={() => changeView(option.value)}
          >
            {t(option.key)}
          </View>
        ))}
      </View>
      {showSkeleton ? (
        <View className='k-msg-list' role='status' aria-label={t('core.status.loading')}>
          {[1, 2, 3, 4].map((row) => (
            <View key={row} className='k-msg-item' aria-hidden='true'>
              <View className='k-msg-item__head'>
                <View className='message-skeleton message-skeleton__icon' />
                <View className='message-item__body'>
                  <View className='message-skeleton message-skeleton__title' />
                  <View className='message-skeleton message-skeleton__meta' />
                </View>
              </View>
            </View>
          ))}
        </View>
      ) : (
        <View className='k-msg-list'>
          {items.map((item) => (
            <View
              className={`k-msg-item${item.read_at ? '' : ' k-msg-item--unread'}`}
              key={item.id}
              onClick={canOpenDetail ? () => openDetail(item) : undefined}
            >
              <View className='k-msg-item__head'>
                <View className='k-msg-item__icon'>
                  <UniIcon
                    type={resolveMessageCategoryIcon(item.category_icon)}
                    size={18}
                    color={item.category_color || '#64748b'}
                  />
                </View>
                <View className='message-item__body'>
                  <Text className='k-msg-item__title'>{resolvePersistedMessage(item.title)}</Text>
                  <View className='k-msg-item__foot'>
                    <Text className='k-msg-item__meta'>{item.category_name}</Text>
                    <Text className='k-msg-item__time'>{item.received_at}</Text>
                  </View>
                </View>
              </View>
              {((item.archived_at ? buttons.has('app:message:restore') : item.allow_archive && buttons.has('app:message:archive')) ||
                (item.allow_delete && buttons.has('app:message:delete'))) && (
                <View className='k-msg-item__actions'>
                  {!item.archived_at && item.allow_archive && buttons.has('app:message:archive') && (
                    <Text
                      className='k-msg-item__action'
                      onClick={(event) => {
                        event.stopPropagation()
                        void toggleArchive(item).catch(() => undefined)
                      }}
                    >
                      {t('system.notification.action.archive')}
                    </Text>
                  )}
                  {item.archived_at && buttons.has('app:message:restore') && (
                    <Text
                      className='k-msg-item__action'
                      onClick={(event) => {
                        event.stopPropagation()
                        void toggleArchive(item).catch(() => undefined)
                      }}
                    >
                      {t('system.notification.action.restore')}
                    </Text>
                  )}
                  {item.allow_delete && buttons.has('app:message:delete') && (
                    <Text
                      className='k-msg-item__action'
                      onClick={(event) => {
                        event.stopPropagation()
                        void deleteItem(item).catch(() => undefined)
                      }}
                    >
                      {t('system.notification.action.delete')}
                    </Text>
                  )}
                </View>
              )}
            </View>
          ))}
        </View>
      )}
      {!showSkeleton && !finished && (
        <Button
          className='load-more'
          loading={loading}
          onClick={() => void loadMore().catch(() => undefined)}
        >
          {t('common.action.load_more')}
        </Button>
      )}
      {finished && items.length === 0 && (
        <KratosEmpty
          icon={
            <UniIcon type='notification-filled' size={26} color='var(--kratos-color-primary)' />
          }
          title={t('system.notification.empty')}
          description={t(emptyHintKey())}
        />
      )}
    </View>
  )
}

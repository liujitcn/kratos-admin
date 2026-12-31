import { computed, readonly, ref } from 'vue'
import { defBaseMenuService } from './api/system/app/v1/base_menu'
import type { BaseMenu, ListBaseMenuResponse } from './rpc/system/app/v1/base_menu'
import {
  getRefreshToken,
  getSessionVersion,
  hasValidToken,
  prepareWechatRequest,
} from './utils/auth'
import { redirectToLogin } from './utils/navigation'
import { resolveStaticView } from './module'
import { matchLogicalPath, parseLogicalQuery } from './navigation-pattern.mjs'
import { buildMenuTree, resolveRootMenuId } from './navigation-tree.mjs'
import { getCurrentLocale, t } from './locales'
// #ifndef MP-WEIXIN
import { useSettingStore } from './stores'
// #endif

/** 移动菜单访问模式。 */
export type AppMenuAccess = 'PUBLIC' | 'GUEST_ONLY' | 'AUTHENTICATED'

/** uni-app 运行时使用的扁平菜单。 */
export interface AppMenu {
  id: number
  parentId?: number
  name: string
  path: string
  viewKey: string
  title: string
  access: AppMenuAccess
  inTabBar: boolean
  icon?: string
  selectedIcon?: string
}

/** uni-app 运行时使用的树形菜单节点。 */
export interface AppMenuNode extends AppMenu {
  children: AppMenuNode[]
}

/** 菜单获取适配器。 */
export interface AppNavigationAdapter {
  /** 获取扁平移动菜单配置。 */
  list(): Promise<ListBaseMenuResponse>
}

/** 逻辑路由解析结果。 */
export interface ResolvedAppRoute {
  menu: AppMenu
  physicalRoute: string
  query: Record<string, string>
}

const ANONYMOUS_CACHE_KEY = 'kratos-uni-app:navigation:anonymous'
const AUTHENTICATED_CACHE_KEY = 'kratos-uni-app:navigation:authenticated'
/** 固定移动端菜单根目录编号。 */
export const APP_MENU_ROOT_ID = 99000000
/** 构建内置兜底菜单，远端菜单不可用且无缓存时保证核心页面可达。 */
const createDefaultMenus = (): AppMenu[] => [
  {
    id: 99010000,
    parentId: APP_MENU_ROOT_ID,
    name: 'AppHome',
    path: 'app/home',
    viewKey: 'HOME',
    title: t('core.navigation.home'),
    access: 'PUBLIC',
    inTabBar: true,
    icon: 'HOME_DEFAULT',
    selectedIcon: 'HOME_SELECTED',
  },
  {
    id: 99040000,
    parentId: APP_MENU_ROOT_ID,
    name: 'AppMessage',
    path: 'app/message',
    viewKey: 'MESSAGE_INBOX',
    title: t('core.navigation.message'),
    access: 'AUTHENTICATED',
    inTabBar: true,
    icon: 'MESSAGE_DEFAULT',
    selectedIcon: 'MESSAGE_SELECTED',
  },
  {
    id: 99050100,
    parentId: 99040000,
    name: 'AppMessageDetail',
    path: 'app/message/detail',
    viewKey: 'MESSAGE_DETAIL',
    title: '',
    access: 'AUTHENTICATED',
    inTabBar: false,
  },
  {
    id: 99090000,
    parentId: APP_MENU_ROOT_ID,
    name: 'AppMy',
    path: 'app/my',
    viewKey: 'PROFILE_HOME',
    title: t('core.navigation.my'),
    access: 'PUBLIC',
    inTabBar: true,
    icon: 'USER_DEFAULT',
    selectedIcon: 'USER_SELECTED',
  },
  {
    id: 99010100,
    parentId: 99010000,
    name: 'AppLogin',
    path: 'app/login',
    viewKey: 'LOGIN',
    title: t('common.action.login'),
    access: 'GUEST_ONLY',
    inTabBar: false,
  },
  {
    id: 99010101,
    parentId: 99010100,
    name: 'AppProtocol',
    path: 'app/protocol/:type',
    viewKey: 'PROTOCOL',
    title: t('core.navigation.protocol'),
    access: 'PUBLIC',
    inTabBar: false,
  },
  {
    id: 99090100,
    parentId: 99090000,
    name: 'AppProfile',
    path: 'app/profile',
    viewKey: 'PROFILE',
    title: t('system.profile.title'),
    access: 'AUTHENTICATED',
    inTabBar: false,
  },
  {
    id: 99090400,
    parentId: 99090000,
    name: 'AppPassword',
    path: 'app/password',
    viewKey: 'PASSWORD',
    title: t('system.settings.password_title'),
    access: 'AUTHENTICATED',
    inTabBar: false,
  },
  {
    id: 99090200,
    parentId: 99090000,
    name: 'AppSettings',
    path: 'app/settings',
    viewKey: 'SETTINGS',
    title: t('core.settings.title'),
    access: 'AUTHENTICATED',
    inTabBar: false,
  },
  // #ifndef MP-WEIXIN
  {
    id: 99090300,
    parentId: 99090000,
    name: 'AppAi',
    path: 'app/ai',
    viewKey: 'AI',
    title: t('system.ai.chat_title'),
    access: 'AUTHENTICATED',
    inTabBar: false,
  },
  // #endif
  {
    id: 99010200,
    parentId: 99010000,
    name: 'AppWebView',
    path: 'app/webview',
    viewKey: 'WEBVIEW',
    title: '',
    access: 'PUBLIC',
    inTabBar: false,
  },
]

const menus = ref<AppMenu[]>([])
const ready = ref(false)
const appMenuBadges = ref<Record<string, number>>({})
const isH5Runtime = typeof window !== 'undefined'
let tabNavigationTarget: string | undefined
let navigationRequest = 0
let adapter: AppNavigationAdapter = {
  list: () => defBaseMenuService.ListBaseMenu(),
}

const pageTitleKeys: Record<string, string> = {
  'pages/index/index': 'core.home.main_title',
  'pages/login/login': 'common.action.login',
  'pages/login/protocal': 'core.navigation.protocol',
  'pages/my/my': 'core.navigation.my',
  // #ifndef MP-WEIXIN
  'pagesMember/ai/index': 'system.ai.chat_title',
  // #endif
  'pagesMember/message/detail': 'system.notification.title',
  'pagesMember/message/index': 'system.notification.title',
  'pagesMember/profile/profile': 'system.profile.title',
  'pagesMember/password/password': 'system.settings.password_title',
  'pagesMember/settings/settings': 'core.settings.title',
}

const fallbackMenuTitleKeys: Record<string, string> = {
  HOME: 'core.navigation.home',
  MESSAGE_INBOX: 'core.navigation.message',
  PROFILE_HOME: 'core.navigation.my',
  PASSWORD: 'system.settings.password_title',
}

/** 替换导航远端适配器，供宿主接入自定义契约。 */
export function setAppNavigationAdapter(nextAdapter: AppNavigationAdapter): void {
  adapter = nextAdapter
}

/** 初始化导航，远端失败时保留当前身份最后成功配置。 */
export async function initializeAppNavigation(): Promise<void> {
  const request = ++navigationRequest
  const sessionVersion = getSessionVersion()
  const cacheKey = resolveCacheKey()
  const cached = readCachedMenus(cacheKey)
  menus.value = filterUnavailableMenus(cached ?? createDefaultMenus())
  try {
    const nextMenus = validateMenus(
      filterUnavailableMenus(normalizeMenuResponse(await adapter.list())),
    )
    // 启动时匿名菜单的迟到响应不能盖过静默登录后的菜单。
    if (request !== navigationRequest || sessionVersion !== getSessionVersion()) return
    uni.setStorageSync(cacheKey, nextMenus)
    menus.value = nextMenus
  } catch (error) {
    if (!cached) {
      console.warn('navigation fallback to local defaults', error)
    }
  } finally {
    ready.value = true
  }
}

/** 根据已注册视图和服务端开关过滤 AI 菜单。 */
function filterUnavailableMenus(nextMenus: AppMenu[]): AppMenu[] {
  // #ifndef MP-WEIXIN
  if (!resolveStaticView('AI') || !useSettingStore().aiEnabled)
    return nextMenus.filter((menu) => menu.viewKey !== 'AI')
  // #endif
  return nextMenus
}

/** 使用已经校验的整份配置进行原子切换。 */
export function installAppNavigation(nextMenus: AppMenu[]): void {
  const snapshot = validateMenus(nextMenus).map((menu) => ({ ...menu }))
  uni.setStorageSync(resolveCacheKey(), snapshot)
  menus.value = snapshot
  ready.value = true
}

/** 解析带路径参数和 query 的逻辑路由。 */
export function resolveAppRoute(rawRoute: string): ResolvedAppRoute | undefined {
  const [rawPath, rawQuery = ''] = rawRoute.replace(/^\/+/, '').split('?', 2)
  for (const menu of menus.value) {
    const params = matchLogicalPath(menu.path, rawPath)
    if (!params) continue
    const physicalRoute = resolveStaticView(menu.viewKey)
    if (!physicalRoute) return
    // #ifndef MP-WEIXIN
    if (menu.viewKey === 'AI' && !useSettingStore().aiEnabled) return
    // #endif
    return {
      menu,
      physicalRoute,
      query: { ...params, ...parseLogicalQuery(rawQuery) },
    }
  }
}

/** 跳转逻辑路由，并执行与管理端一致的登录访问控制。 */
export function navigateAppRoute(rawRoute: string, options: { replace?: boolean } = {}): void {
  const resolved = resolveAppRoute(rawRoute)
  if (!resolved) {
    launchAppStatus('NOT_FOUND')
    return
  }
  const preparing =
    resolved.menu.access === 'AUTHENTICATED' ? prepareWechatRequest(true) : undefined
  if (preparing) {
    void preparing
      .then((allowed) => {
        if (allowed) navigateResolvedAppRoute(rawRoute, resolved, options)
      })
      .catch(() => undefined)
    return
  }
  navigateResolvedAppRoute(rawRoute, resolved, options)
}

/** 在认证检查通过后进入目标页面，无需再次触发检查。 */
function navigateResolvedAppRoute(
  rawRoute: string,
  resolved: ResolvedAppRoute,
  options: { replace?: boolean },
): void {
  // 守卫拦截用替换式跳转：登录页顶掉当前页，返回时不再弹回被拦截的页面形成循环。
  // 访问令牌可由业务请求续期，路由守卫只拦截未持有任何可续期凭据的用户。
  if (resolved.menu.access === 'AUTHENTICATED' && !hasValidToken() && !getRefreshToken()) {
    redirectToLogin(`/pages/bootstrap/index?route=${encodeURIComponent(rawRoute)}`)
    return
  }
  if (resolved.menu.access === 'GUEST_ONLY' && hasValidToken()) {
    const home = menus.value.find((menu) => menu.viewKey === 'HOME')
    if (home) navigateAppRoute(home.path, { replace: true })
    return
  }
  const query = Object.entries(resolved.query)
    .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
    .join('&')
  const url = `/${resolved.physicalRoute}${query ? `?${query}` : ''}`
  if (options.replace) {
    uni.reLaunch({ url })
    return
  }
  if (resolved.menu.inTabBar) {
    navigateTabRoute(url)
    return
  }
  uni.navigateTo({ url, fail: () => uni.reLaunch({ url }) })
}

/** 切换自绘 tab：直接替换当前页面，避免微信端页面入栈/出栈动画造成闪烁。 */
function navigateTabRoute(url: string): void {
  const targetRoute = url.slice(1).split('?', 1)[0].replace(/^\/+/, '')
  const pages = getCurrentPages()
  const currentIndex = pages.length - 1
  const currentRoute = pages[currentIndex]?.route?.replace(/^\/+/, '')
  if (currentRoute === targetRoute || tabNavigationTarget === targetRoute) return

  tabNavigationTarget = targetRoute
  const release = () => {
    if (tabNavigationTarget === targetRoute) tabNavigationTarget = undefined
  }
  if (isH5Runtime) {
    uni.redirectTo({
      url,
      success: release,
      fail: release,
    })
    return
  }
  uni.redirectTo({
    url,
    success: release,
    fail: () => navigateTabRouteInStack(url, targetRoute, pages, currentIndex, release),
  })
}

/** 微信端替换路由失败时复用已有页面栈。 */
function navigateTabRouteInStack(
  url: string,
  targetRoute: string,
  pages: ReturnType<typeof getCurrentPages>,
  currentIndex: number,
  release: () => void,
): void {
  const targetIndex = pages.findIndex((page) => page.route?.replace(/^\/+/, '') === targetRoute)
  if (targetIndex >= 0 && targetIndex < currentIndex) {
    uni.navigateBack({
      delta: currentIndex - targetIndex,
      success: release,
      fail: release,
      complete: release,
    })
    return
  }
  uni.navigateTo({
    url,
    success: release,
    fail: () => {
      // 小程序页面栈满时只替换栈顶，保留其他 tab 的已加载页面。
      uni.redirectTo({ url, success: release, fail: release, complete: release })
    },
  })
}

/** 按稳定 viewKey 跳转，并将动作参数作为查询参数传递。 */
export function navigateAppView(viewKey: string, params: Record<string, string> = {}): void {
  const menu = menus.value.find((item) => item.viewKey === viewKey)
  if (!menu) {
    launchAppStatus('NOT_FOUND')
    return
  }
  const remaining = { ...params }
  const path = menu.path.replace(/:([A-Za-z0-9_]+)/g, (placeholder, key: string) => {
    if (!(key in remaining)) return placeholder
    const value = remaining[key]
    delete remaining[key]
    return encodeURIComponent(value)
  })
  const query = Object.entries(remaining)
    .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
    .join('&')
  navigateAppRoute(`${path}${query ? `?${query}` : ''}`)
}

/** 设置移动端菜单 badge 数量，供业务模块注册未读状态。 */
export function setAppMenuBadge(viewKey: string, count: number): void {
  const next = { ...appMenuBadges.value }
  if (count > 0) next[viewKey] = Math.min(Math.floor(count), 99)
  else delete next[viewKey]
  appMenuBadges.value = next
}

/** 读取移动端菜单 badge 数量。 */
export function useAppMenuBadge(viewKey: string) {
  return computed(() => appMenuBadges.value[viewKey] ?? 0)
}

/** 根据物理页面路由更新 H5 和原生导航栏标题。 */
export function setAppPageTitle(route: string): void {
  const titleKey = pageTitleKeys[route]
  const menuTitle = menus.value.find((menu) => resolveStaticView(menu.viewKey) === route)?.title
  const title = titleKey ? t(titleKey) : menuTitle
  if (!title) return
  void uni.setNavigationBarTitle({ title })
}

/** 获取导航响应式状态。 */
export function useAppNavigation() {
  const menuTree = computed<AppMenuNode[]>(() => buildMenuTree(menus.value, APP_MENU_ROOT_ID))
  const tabBar = computed(() => menuTree.value.filter((menu) => menu.inTabBar))
  return {
    menus: readonly(menus),
    menuTree,
    ready: readonly(ready),
    tabBar,
    navigate: navigateAppRoute,
  }
}

/**
 * 判断物理页面路由是否归属于底部导航项。
 * 与 KratosTabBar 的显隐规则保持一致，页面据此决定是否预留底部导航高度。
 */
export function useAppTabBar(route: string) {
  const { menus: appMenus, tabBar } = useAppNavigation()
  return computed(() => {
    const routeMenu = appMenus.value.find((menu) => resolveStaticView(menu.viewKey) === route)
    if (!routeMenu) return false
    const tabMenuId = resolveRootMenuId(appMenus.value, routeMenu.id, APP_MENU_ROOT_ID)
    return tabBar.value.some((menu) => menu.id === tabMenuId)
  })
}

/** 打开可替换的状态视图。 */
export function launchAppStatus(state: import('./module').BootstrapViewKey, detail = ''): void {
  const route = resolveStaticView(state) ?? 'pages/status/index'
  const query = `state=${encodeURIComponent(state)}${detail ? `&detail=${encodeURIComponent(detail)}` : ''}`
  uni.reLaunch({ url: `/${route}?${query}` })
}

/** 菜单缓存按登录身份和语言区分，避免不同身份或语言串用同一份配置。 */
function resolveCacheKey(): string {
  const identity = hasValidToken() ? AUTHENTICATED_CACHE_KEY : ANONYMOUS_CACHE_KEY
  return `${identity}:${getCurrentLocale()}`
}

/** 读取本地缓存的菜单配置，结构损坏时清除缓存返回 undefined。 */
function readCachedMenus(cacheKey: string): AppMenu[] | undefined {
  const cached = uni.getStorageSync(cacheKey) as unknown
  if (!Array.isArray(cached)) return
  try {
    // 缓存标题在保存时已按当时语言翻译，读取时对固定入口按当前语言重译。
    const cachedMenus = (cached as AppMenu[]).map((menu) => ({
      ...menu,
      title:
        menu.viewKey === 'HOME'
          ? t('core.navigation.home')
          : menu.viewKey === 'MESSAGE_INBOX'
            ? t('core.navigation.message')
            : resolveMenuTitle(menu.viewKey, menu.title),
    }))
    return validateMenus(cachedMenus)
  } catch {
    uni.removeStorageSync(cacheKey)
  }
}

/** 将后端菜单响应整表转换为移动端菜单列表。 */
function normalizeMenuResponse(response: ListBaseMenuResponse): AppMenu[] {
  return response.items.map(normalizeMenu)
}

/** 将后端菜单项映射为移动端菜单结构并补齐默认值。 */
function normalizeMenu(item: BaseMenu): AppMenu {
  const meta = item.meta
  const app = meta?.app
  const viewKey = app?.view_key ?? ''
  return {
    id: item.id,
    parentId: item.parent_id,
    name: item.name,
    path: item.path,
    viewKey,
    title: resolveMenuTitle(viewKey, meta?.title ?? ''),
    access: (app?.access ?? 'AUTHENTICATED') as AppMenuAccess,
    inTabBar: app?.in_tab_bar ?? false,
    icon: meta?.icon,
    selectedIcon: app?.selected_icon,
  }
}

/**
 * 菜单标题本地化：后端只下发源语言标题，viewKey 有本地化词条时优先取词条，
 * 语言切换立即生效；无词条的 viewKey（如管理端自定义页面）回退后端标题。
 */
function resolveMenuTitle(viewKey: string, title: string): string {
  const titleKey = fallbackMenuTitleKeys[viewKey]
  if (titleKey) {
    const localized = t(titleKey)
    // 词条缺失时 t() 返回 key 本身，此时退回后端标题而不是展示 key。
    if (localized && localized !== titleKey) return localized
  }
  return title
}

/** 校验整份菜单的编号、命名、访问模式、父子层级与 tab 数量，任一不合法即拒绝整份配置。 */
function validateMenus(nextMenus: AppMenu[]): AppMenu[] {
  // 多端共用后端时菜单可能携带本应用未注册的视图键，过滤跳过而不是让整份菜单失效。
  const knownMenus = nextMenus.filter((menu) => {
    if (resolveStaticView(menu.viewKey)) return true
    console.warn(t('core.navigation.error.view_key', { viewKey: menu.viewKey }))
    return false
  })
  const ids = new Set<number>()
  const names = new Set<string>()
  const paths = new Set<string>()
  for (const menu of knownMenus) {
    if (!Number.isSafeInteger(menu.id) || !menu.name || !menu.path.startsWith('app/')) {
      throw new Error(t('core.navigation.error.identity'))
    }
    if (!menu.name.startsWith('App')) {
      throw new Error(t('core.navigation.error.name_prefix', { name: menu.name }))
    }
    if (!['PUBLIC', 'GUEST_ONLY', 'AUTHENTICATED'].includes(menu.access)) {
      throw new Error(t('core.navigation.error.access', { access: menu.access }))
    }
    if (ids.has(menu.id) || names.has(menu.name) || paths.has(menu.path)) {
      throw new Error(t('core.navigation.error.unique'))
    }
    ids.add(menu.id)
    names.add(menu.name)
    paths.add(menu.path)
  }
  const menuMap = new Map(knownMenus.map((menu) => [menu.id, menu]))
  for (const menu of knownMenus) {
    if (menu.parentId === undefined) {
      throw new Error(t('core.navigation.error.parent_missing', { name: menu.name }))
    }
    if (menu.parentId === APP_MENU_ROOT_ID) {
      if (!menu.inTabBar) throw new Error(t('core.navigation.error.root_tab', { name: menu.name }))
      continue
    }
    if (menu.inTabBar) throw new Error(t('core.navigation.error.child_tab', { name: menu.name }))
    const visited = new Set<number>([menu.id])
    let parentId = menu.parentId
    while (parentId !== APP_MENU_ROOT_ID) {
      if (visited.has(parentId))
        throw new Error(t('core.navigation.error.cycle', { name: menu.name }))
      visited.add(parentId)
      const parent = menuMap.get(parentId)
      if (!parent) throw new Error(t('core.navigation.error.parent_not_found', { name: menu.name }))
      if (parent.parentId === undefined) {
        throw new Error(t('core.navigation.error.parent_invalid', { name: menu.name }))
      }
      parentId = parent.parentId
    }
  }
  const tabCount = knownMenus.filter((menu) => menu.parentId === APP_MENU_ROOT_ID).length
  if (tabCount === 1 || tabCount > 5) throw new Error(t('core.navigation.error.tab_count'))
  return knownMenus
}

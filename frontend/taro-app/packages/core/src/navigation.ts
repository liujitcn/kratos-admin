import Taro, { getCurrentPages } from '@tarojs/taro'
import { create } from 'zustand'
import { defBaseMenuService } from './api/system/app/v1/base_menu'
import type { BaseMenu, ListBaseMenuResponse } from './rpc/system/app/v1/base_menu'
import { resolveStaticView } from './module'
import { matchLogicalPath, parseLogicalQuery } from './navigation-pattern.mjs'
import { buildMenuTree, resolveRootMenuId } from './navigation-tree.mjs'
import { getSessionVersion, hasValidToken, prepareWechatRequest } from './utils/auth'
import { redirectToLogin } from './utils/navigation'
import { t } from './locales'
import { useSettingStore } from './stores'

/** 移动菜单访问模式。 */
export type AppMenuAccess = 'PUBLIC' | 'GUEST_ONLY' | 'AUTHENTICATED'

/** Taro 运行时使用的扁平菜单。 */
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
  /** 当前身份在此页面可用的按钮权限标识。 */
  buttons?: string[]
}

/** Taro 运行时使用的树形菜单节点。 */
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

/** 导航响应式状态。 */
export interface AppNavigationState {
  menus: AppMenu[]
  ready: boolean
  menuTree: AppMenuNode[]
  tabBar: AppMenuNode[]
  /** 当前身份在可见页面上的全部按钮权限。 */
  buttons: Set<string>
}

/** 移动端菜单未读 badge 状态。 */
interface AppMenuBadgeState {
  badges: Record<string, number>
}

/** 移动端菜单 badge 状态容器。 */
export const useAppMenuBadges = create<AppMenuBadgeState>(() => ({ badges: {} }))

/** 设置移动端菜单 badge 数量，供业务模块注册未读状态。 */
export function setAppMenuBadge(viewKey: string, count: number): void {
  useAppMenuBadges.setState((state) => {
    const badges = { ...state.badges }
    if (count > 0) badges[viewKey] = Math.min(Math.floor(count), 99)
    else delete badges[viewKey]
    return { badges }
  })
}

/** 固定移动端菜单根目录编号。 */
export const APP_MENU_ROOT_ID = 99000000
let tabNavigationTarget: string | undefined
let navigationRequest = 0
let pendingNavigation: Promise<void> | undefined

/** 从同一份菜单同时构造路由、底栏和按钮权限。 */
function createNavigationState(menus: AppMenu[], ready: boolean): AppNavigationState {
  const menuTree = buildMenuTree(menus, APP_MENU_ROOT_ID) as AppMenuNode[]
  const buttons = new Set(menus.flatMap((menu) => menu.buttons ?? []))
  return { menus, ready, menuTree, buttons, tabBar: menuTree.filter((menu) => menu.inTabBar) }
}

/** 应用导航 Zustand Store。 */
export const useAppNavigation = create<AppNavigationState>(() =>
  createNavigationState([], false),
)

/**
 * 判断物理页面路由是否归属于底部导航项。
 * 与 KratosTabBar 的显隐规则保持一致，页面据此决定是否预留底部导航高度。
 */
export function useAppTabBarVisible(route: string): boolean {
  const menus = useAppNavigation((state) => state.menus)
  const tabBar = useAppNavigation((state) => state.tabBar)
  const routeMenu = menus.find((menu) => resolveStaticView(menu.viewKey) === route)
  if (!routeMenu) return false
  const tabMenuId = resolveRootMenuId(menus, routeMenu.id, APP_MENU_ROOT_ID)
  return tabBar.some((menu) => menu.id === tabMenuId)
}

let adapter: AppNavigationAdapter = {
  list: () => defBaseMenuService.ListBaseMenu(),
}

/** 替换导航远端适配器，供宿主接入自定义契约。 */
export function setAppNavigationAdapter(nextAdapter: AppNavigationAdapter): void {
  adapter = nextAdapter
}

/** 刷新时先清空旧权限，启动页和登录流程都等待当前会话的菜单。 */
export function initializeAppNavigation(): Promise<void> {
  pendingNavigation = loadAppNavigation(++navigationRequest, getSessionVersion())
  return pendingNavigation
}

/** 旧请求完成时跟随新请求，不能将刷新中的空列表当成最终结果。 */
async function loadAppNavigation(request: number, session: number): Promise<void> {
  useAppNavigation.setState(createNavigationState([], false))
  let nextMenus: AppMenu[] = []
  try {
    const response = await adapter.list()
    if (request === navigationRequest && session === getSessionVersion()) {
      nextMenus = validateMenus(normalizeMenuResponse(response))
    }
  } catch (error) {
    if (request === navigationRequest && session === getSessionVersion()) {
      console.warn('navigation unavailable', error)
    }
  }
  if (request !== navigationRequest) return pendingNavigation
  if (session !== getSessionVersion()) return initializeAppNavigation()
  useAppNavigation.setState(createNavigationState(nextMenus, true))
}

/** 使用已经校验的整份配置进行原子切换。 */
export function installAppNavigation(nextMenus: AppMenu[]): void {
  const snapshot = validateMenus(nextMenus).map((menu) => ({ ...menu }))
  navigationRequest++
  pendingNavigation = undefined
  useAppNavigation.setState(createNavigationState(snapshot, true))
}

/** 解析带路径参数和 query 的逻辑路由。 */
export function resolveAppRoute(rawRoute: string): ResolvedAppRoute | undefined {
  const [rawPath, rawQuery = ''] = rawRoute.replace(/^\/+/, '').split('?', 2)
  for (const menu of useAppNavigation.getState().menus) {
    const params = matchLogicalPath(menu.path, rawPath)
    if (!params) continue
    const physicalRoute = resolveStaticView(menu.viewKey)
    if (!physicalRoute) return
    if (process.env.TARO_ENV !== 'weapp' && menu.viewKey === 'AI' && !useSettingStore.getState().aiEnabled) return
    return {
      menu,
      physicalRoute,
      query: { ...params, ...parseLogicalQuery(rawQuery) },
    }
  }
}

/** 登录后仅恢复新菜单中可达的目标，失效时改用首个可见标签页。 */
export function resolveAppLoginTarget(url: string): string {
  const current = useAppNavigation.getState().menus
  const [path, query = ''] = url.slice(1).split('?', 2)
  if (path === 'pages/bootstrap/index') {
    const target = parseLogicalQuery(query).route
    if (target && resolveAppRoute(target)) return url
  } else if (current.some((menu) => resolveStaticView(menu.viewKey) === path)) {
    return url
  }
  const first = current.find((menu) => menu.inTabBar)
  return first ? `/${resolveStaticView(first.viewKey)}` : '/pages/bootstrap/index'
}

/** 跳转逻辑路由，并执行登录访问控制。 */
export function navigateAppRoute(rawRoute: string, options: { replace?: boolean } = {}): void {
  const resolved = resolveAppRoute(rawRoute)
  if (!resolved) {
    // 游客快照不含受保护的路由，登录后再按新身份解析站内深链接。
    if (
      !hasValidToken() &&
      /^\/?app\/[^?]+/.test(rawRoute) &&
      useAppNavigation.getState().menus.some((menu) => menu.viewKey === 'LOGIN')
    ) {
      redirectToLogin(`/pages/bootstrap/index?route=${encodeURIComponent(rawRoute)}`)
      return
    }
    launchAppStatus('NOT_FOUND')
    return
  }
  // 守卫拦截用替换式跳转：登录页顶掉当前页，返回时不再弹回被拦截的页面形成循环。
  const preparing = resolved.menu.access === 'AUTHENTICATED' ? prepareWechatRequest(true) : undefined
  if (preparing) {
    void preparing.then((allowed) => {
      if (allowed) navigateResolvedAppRoute(rawRoute, resolved, options)
    }).catch(() => undefined)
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
  if (resolved.menu.access === 'AUTHENTICATED' && !hasValidToken()) {
    redirectToLogin(`/pages/bootstrap/index?route=${encodeURIComponent(rawRoute)}`)
    return
  }
  if (resolved.menu.access === 'GUEST_ONLY' && hasValidToken()) {
    const home = useAppNavigation.getState().menus.find((menu) => menu.viewKey === 'HOME')
    if (home) navigateAppRoute(home.path, { replace: true })
    return
  }
  const query = Object.entries(resolved.query)
    .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
    .join('&')
  const url = `/${resolved.physicalRoute}${query ? `?${query}` : ''}`
  if (options.replace) {
    void Taro.reLaunch({ url })
    return
  }
  if (resolved.menu.inTabBar) {
    navigateTabRoute(url)
    return
  }
  void Taro.navigateTo({ url, fail: () => void Taro.reLaunch({ url }) })
}

/** 按稳定 viewKey 跳转，并将动作参数作为查询参数传递。 */
export function navigateAppView(viewKey: string, params: Record<string, string> = {}): void {
  const menu = useAppNavigation.getState().menus.find((item) => item.viewKey === viewKey)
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

/** 切换自绘 tab：直接替换当前页面，避免微信端页面入栈/出栈动画造成闪烁。 */
function navigateTabRoute(url: string): void {
  const targetRoute = url.slice(1).split('?', 1)[0].replace(/^\/+/, '')
  const pages = getCurrentPages()
  const currentIndex = pages.length - 1
  const currentRoute = pages[currentIndex]?.route?.replace(/^\/+/, '')
  if (currentRoute === targetRoute || tabNavigationTarget) return

  tabNavigationTarget = targetRoute
  const release = () => {
    if (tabNavigationTarget === targetRoute) tabNavigationTarget = undefined
  }
  if (process.env.TARO_ENV === 'h5') {
    void Taro.redirectTo({ url }).then(release, release)
    return
  }
  void Taro.redirectTo({ url }).then(release, () => {
    navigateTabRouteInStack(url, pages, currentIndex, release)
  })
}

/** 微信端替换路由失败时复用已有页面栈。 */
function navigateTabRouteInStack(
  url: string,
  pages: ReturnType<typeof getCurrentPages>,
  currentIndex: number,
  release: () => void,
): void {
  const targetRoute = url.slice(1).split('?', 1)[0].replace(/^\/+/, '')
  const targetIndex = pages.findIndex((page) => page.route?.replace(/^\/+/, '') === targetRoute)
  if (targetIndex >= 0 && targetIndex < currentIndex) {
    void Taro.navigateBack({ delta: currentIndex - targetIndex }).then(release, release)
    return
  }
  void Taro.navigateTo({ url }).then(release, () => {
    // 小程序页面栈满时只替换栈顶，保留其他 tab 的已加载页面。
    void Taro.redirectTo({ url }).then(release, release)
  })
}

/** 打开可替换的状态视图。 */
export function launchAppStatus(state: import('./module').BootstrapViewKey, detail = ''): void {
  const route = resolveStaticView(state) ?? 'pages/status/index'
  const query = `state=${encodeURIComponent(state)}${detail ? `&detail=${encodeURIComponent(detail)}` : ''}`
  void Taro.reLaunch({ url: `/${route}?${query}` })
}

/** 将菜单响应转换为客户端导航项。 */
function normalizeMenuResponse(response: ListBaseMenuResponse): AppMenu[] {
  return (response.items ?? []).map(normalizeMenu)
}

/** 保留服务端标题、页面和按钮配置。 */
function normalizeMenu(item: BaseMenu): AppMenu {
  const meta = item.meta
  const app = meta?.app
  return {
    id: item.id,
    parentId: item.parent_id,
    name: item.name,
    path: item.path,
    viewKey: app?.view_key ?? '',
    title: meta?.title || (app?.view_key === 'HOME'
        ? t('core.navigation.home')
        : app?.view_key === 'MESSAGE_INBOX'
          ? t('core.navigation.message')
          : ''),
    access: (app?.access ?? 'AUTHENTICATED') as AppMenuAccess,
    inTabBar: app?.in_tab_bar ?? false,
    icon: meta?.icon,
    selectedIcon: app?.selected_icon,
    buttons: item.buttons ?? [],
  }
}

/** 验证当前身份可见的菜单层级和标签数量。 */
function validateMenus(nextMenus: AppMenu[]): AppMenu[] {
  // 本端未注册或未启用的页面连同后代一起移除，保留对真正缺失父节点的校验。
  const hidden = new Set<number>()
  const children = new Map<number, number[]>()
  for (const menu of nextMenus) {
    if (!resolveStaticView(menu.viewKey)) {
      console.warn(t('core.navigation.error.view_key', { viewKey: menu.viewKey }))
      hidden.add(menu.id)
    }
    if (process.env.TARO_ENV !== 'weapp' && menu.viewKey === 'AI' && !useSettingStore.getState().aiEnabled) {
      hidden.add(menu.id)
    }
    if (menu.parentId !== undefined) {
      const siblings = children.get(menu.parentId) ?? []
      siblings.push(menu.id)
      children.set(menu.parentId, siblings)
    }
  }
  for (const parent of hidden) {
    for (const child of children.get(parent) ?? []) hidden.add(child)
  }
  const knownMenus = nextMenus.filter((menu) => !hidden.has(menu.id))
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
      if (!parent?.parentId)
        throw new Error(t('core.navigation.error.parent_not_found', { name: menu.name }))
      parentId = parent.parentId
    }
  }
  const tabCount = knownMenus.filter((menu) => menu.parentId === APP_MENU_ROOT_ID).length
  if (tabCount > 5) throw new Error(t('core.navigation.error.tab_count'))
  return knownMenus
}

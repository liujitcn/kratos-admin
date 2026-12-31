import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'
import test from 'node:test'
import { build } from 'esbuild'
import { readPagesManifest } from './pages-manifest.mjs'

async function loadNavigationRuntime(state) {
  const manifest = readPagesManifest(state.isH5 ? 'h5' : 'mp-weixin')
  const nativeTabRoutes = new Set(manifest.tabBar?.list.map((item) => `/${item.pagePath}`))
  const root = mkdtempSync(resolve(tmpdir(), 'kratos-uni-tabs-'))
  const output = resolve(root, 'navigation.mjs')
  const originalWindow = globalThis.window
  if (state.isH5) globalThis.window = {}
  else Reflect.deleteProperty(globalThis, 'window')
  globalThis.uni = {
    getStorageSync(key) {
      return key === 'refresh_token' ? state.refreshToken : undefined
    },
    setStorageSync(key, value) {
      if (key === 'lastRoute') state.savedRoute = value
    },
    removeStorageSync() {},
    navigateTo(options) {
      state.navigateCalls.push(options)
      if (state.pages.length >= 10) {
        options.fail?.({ errMsg: 'navigateTo:fail exceed max webview count' })
        return
      }
      if (state.deferNavigation) return
      state.pages.push({ route: options.url.slice(1).split('?', 1)[0] })
      options.success?.({ errMsg: 'navigateTo:ok' })
      options.complete?.({ errMsg: 'navigateTo:ok' })
    },
    redirectTo(options) {
      state.redirectCalls.push(options)
      if (nativeTabRoutes.has(options.url.split('?', 1)[0])) {
        const error = { errMsg: 'redirectTo:fail can not redirectTo a tabbar page' }
        state.navigationErrors.push(error.errMsg)
        options.fail?.(error)
        options.complete?.(error)
        return
      }
      if (state.deferNavigation) return
      state.pages.splice(state.pages.length - 1, 1, {
        route: options.url.slice(1).split('?', 1)[0],
      })
      options.success?.({ errMsg: 'redirectTo:ok' })
      options.complete?.({ errMsg: 'redirectTo:ok' })
    },
    navigateBack(options) {
      state.navigateBackCalls.push(options)
      state.pages.splice(state.pages.length - options.delta)
      options.success?.({ errMsg: 'navigateBack:ok' })
      options.complete?.({ errMsg: 'navigateBack:ok' })
    },
    switchTab(options) {
      state.switchTabCalls.push(options)
      if (!nativeTabRoutes.has(options.url.split('?', 1)[0])) {
        const error = { errMsg: 'switchTab:fail can not switch to no-tabBar page' }
        state.navigationErrors.push(error.errMsg)
        options.fail?.(error)
        options.complete?.(error)
        return
      }
      options.success?.({ errMsg: 'switchTab:ok' })
    },
    reLaunch(options) {
      state.reLaunchCalls.push(options)
      options.success?.({ errMsg: 'reLaunch:ok' })
      options.complete?.({ errMsg: 'reLaunch:ok' })
    },
  }
  globalThis.getCurrentPages = () => state.pages
  globalThis.__menuResponse = state.menuResponse ?? { items: [] }
  await build({
    entryPoints: [resolve(import.meta.dirname, '../src/navigation.ts')],
    bundle: true,
    platform: 'node',
    format: 'esm',
    outfile: output,
    plugins: [
      {
        name: 'uni-tabs-test-runtime',
        setup(buildApi) {
          buildApi.onResolve({ filter: /\/api\/system\/app\/v1\/base_menu(?:\.ts)?$/ }, () => ({
            path: 'menu-test-runtime',
            namespace: 'test',
          }))
          buildApi.onResolve({ filter: /\/module(?:\.ts)?$/ }, () => ({
            path: 'module-test-runtime',
            namespace: 'test',
          }))
          buildApi.onResolve({ filter: /\/locales(?:\/index)?(?:\.ts)?$/ }, () => ({
            path: 'locales-test-runtime',
            namespace: 'test',
          }))
          buildApi.onResolve({ filter: /\/stores(?:\/index)?(?:\.ts)?$/ }, () => ({
            path: 'stores-test-runtime',
            namespace: 'test',
          }))
          buildApi.onResolve({ filter: /^vue$/ }, () => ({
            path: 'vue-test-runtime',
            namespace: 'test',
          }))
          buildApi.onLoad({ filter: /.*/, namespace: 'test' }, (args) => {
            if (args.path === 'vue-test-runtime') {
              return {
                loader: 'js',
                contents: `
                  export function ref(value) { return { value } }
                  export function readonly(value) { return value }
                  export function computed(getter) { return { get value() { return getter() } } }
                `,
              }
            }
            if (args.path === 'stores-test-runtime') {
              return {
                loader: 'js',
                contents: 'export function useSettingStore() { return { aiEnabled: true } }',
              }
            }
            if (args.path === 'menu-test-runtime') {
              return {
                loader: 'js',
                contents:
                  'export const defBaseMenuService = { ListBaseMenu: async () => globalThis.__menuResponse }',
              }
            }
            if (args.path === 'module-test-runtime') {
              return {
                loader: 'js',
                contents: `export function resolveStaticView(key) {
                  return {
                    HOME: 'pages/index/index',
                    SHOP_CATEGORY: 'pages/category/category',
                    MESSAGE_INBOX: 'pagesMember/message/index',
                    PROFILE_HOME: 'pages/my/my',
                    ...${JSON.stringify(state.viewRoutes ?? {})},
                  }[key]
                }`,
              }
            }
            return {
              loader: 'js',
              contents: `const messages = {
                  'core.navigation.home': '首页',
                  'core.navigation.message': '消息',
                  'core.navigation.my': '我的',
                }
                export function getCurrentLocale() { return 'zh-CN' }
                export function t(key) { return messages[key] ?? '' }`,
            }
          })
        },
      },
    ],
  })
  let runtime
  try {
    runtime = await import(`${pathToFileURL(output).href}?test=${Date.now()}`)
  } finally {
    if (originalWindow === undefined) Reflect.deleteProperty(globalThis, 'window')
    else globalThis.window = originalWindow
    rmSync(root, { recursive: true, force: true })
  }
  return runtime
}

function createState(pages) {
  return {
    pages,
    navigateCalls: [],
    redirectCalls: [],
    navigateBackCalls: [],
    switchTabCalls: [],
    reLaunchCalls: [],
    navigationErrors: [],
  }
}

test('H5 自绘 tab 替换当前路由，避免重建应用产生闪烁', async () => {
  const state = { ...createState([{ route: 'pages/index/index' }]), isH5: true }
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/my')

  assert.equal(state.redirectCalls.length, 1)
  assert.equal(state.redirectCalls[0].url, '/pages/my/my')
  assert.deepEqual(state.navigationErrors, [])
  assert.equal(state.reLaunchCalls.length, 0)
  assert.equal(state.switchTabCalls.length, 0)
  assert.equal(state.navigateCalls.length, 0)
  assert.equal(state.navigateBackCalls.length, 0)
})

test('微信端 tab 切换替换当前页面，避免页面入栈动画闪烁', async () => {
  const state = createState([{ route: 'pagesMember/message/index' }])
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/my')

  assert.equal(state.redirectCalls.length, 1)
  assert.equal(state.redirectCalls[0].url, '/pages/my/my')
  assert.equal(state.navigateCalls.length, 0)
  assert.equal(state.navigateBackCalls.length, 0)
  assert.equal(state.pages.length, 1)
  assert.equal(state.pages.at(-1).route, 'pages/my/my')
})

test('自绘 tab 页面不声明缺少 custom-tab-bar 组件的原生 tabBar', () => {
  const manifest = readPagesManifest()

  assert.equal(manifest.tabBar, undefined)
})

test('动态菜单缺失标题时仅按公共 viewKey 回退本地化标题', async () => {
  const rootId = 99000000
  const state = {
    ...createState([{ route: 'pages/index/index' }]),
    menuResponse: {
      items: [
        {
          id: 99010000,
          parent_id: rootId,
          name: 'AppHome',
          path: 'app/home',
          meta: { app: { view_key: 'HOME', access: 'PUBLIC', in_tab_bar: true } },
        },
        {
          id: 99020000,
          parent_id: rootId,
          name: 'AppCategory',
          path: 'app/category',
          meta: { app: { view_key: 'SHOP_CATEGORY', access: 'PUBLIC', in_tab_bar: true } },
        },
        {
          id: 99040000,
          parent_id: rootId,
          name: 'AppMessage',
          path: 'app/message',
          meta: { app: { view_key: 'MESSAGE_INBOX', access: 'PUBLIC', in_tab_bar: true } },
        },
        {
          id: 99090000,
          parent_id: rootId,
          name: 'AppMy',
          path: 'app/my',
          meta: { app: { view_key: 'PROFILE_HOME', access: 'PUBLIC', in_tab_bar: true } },
        },
      ],
    },
  }
  const runtime = await loadNavigationRuntime(state)
  await runtime.initializeAppNavigation()

  assert.deepEqual(
    runtime.useAppNavigation().tabBar.value.map((item) => item.title),
    ['首页', '', '消息', '我的'],
  )
})

test('H5 从消息 tab 切换到我的仍替换当前路由，不触发页面滑动栈', async () => {
  const state = { ...createState([{ route: 'pagesMember/message/index' }]), isH5: true }
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/my')

  assert.equal(state.redirectCalls.length, 1)
  assert.equal(state.redirectCalls[0].url, '/pages/my/my')
  assert.equal(state.navigateCalls.length, 0)
  assert.equal(state.navigateBackCalls.length, 0)
  assert.equal(state.reLaunchCalls.length, 0)
})

const menus = [
  {
    id: 99010000,
    parentId: 99000000,
    name: 'AppHome',
    path: 'app/home',
    viewKey: 'HOME',
    title: 'Home',
    access: 'PUBLIC',
    inTabBar: true,
  },
  {
    id: 99090000,
    parentId: 99000000,
    name: 'AppMy',
    path: 'app/my',
    viewKey: 'PROFILE_HOME',
    title: 'My',
    access: 'PUBLIC',
    inTabBar: true,
  },
  {
    id: 99040000,
    parentId: 99000000,
    name: 'AppMessage',
    path: 'app/message',
    viewKey: 'MESSAGE_INBOX',
    title: 'Messages',
    access: 'PUBLIC',
    inTabBar: true,
  },
]

test('微信端首次切换我的替换当前页面，避免页面入栈动画', async () => {
  const state = createState([{ route: 'pages/index/index' }])
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/my')

  assert.equal(state.redirectCalls.length, 1)
  assert.equal(state.redirectCalls[0].url, '/pages/my/my')
  assert.equal(state.navigateCalls.length, 0)
  assert.equal(state.navigateBackCalls.length, 0)
  assert.equal(state.switchTabCalls.length, 0)
  assert.equal(state.reLaunchCalls.length, 0)
  assert.deepEqual(state.navigationErrors, [])
  assert.equal(state.pages.at(-1).route, 'pages/my/my')
})

test('微信端从子页面切换 tab 仍替换当前页面', async () => {
  const state = createState([
    { route: 'pages/index/index' },
    { route: 'pages/my/my' },
    { route: 'pagesMember/profile/profile' },
  ])
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/my')

  assert.equal(state.switchTabCalls.length, 0)
  assert.equal(state.redirectCalls.length, 1)
  assert.equal(state.redirectCalls[0].url, '/pages/my/my')
  assert.equal(state.navigateCalls.length, 0)
  assert.equal(state.navigateBackCalls.length, 0)
  assert.equal(state.reLaunchCalls.length, 0)
  assert.equal(state.pages.at(-1).route, 'pages/my/my')
})

test('微信端首页、消息、我的反复切换不重建页面栈', async () => {
  const state = createState([{ route: 'pages/index/index' }])
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  for (let index = 0; index < 20; index++) {
    runtime.navigateAppRoute('app/message')
    assert.equal(state.pages.at(-1).route, 'pagesMember/message/index')
    runtime.navigateAppRoute('app/my')
    assert.equal(state.pages.at(-1).route, 'pages/my/my')
    runtime.navigateAppRoute('app/message')
    assert.equal(state.pages.at(-1).route, 'pagesMember/message/index')
    runtime.navigateAppRoute('app/home')
    assert.equal(state.pages.at(-1).route, 'pages/index/index')
  }

  assert.equal(state.pages.length, 1)
  assert.equal(state.reLaunchCalls.length, 0)
  assert.equal(state.switchTabCalls.length, 0)
  assert.equal(state.redirectCalls.length, 80)
  assert.deepEqual(state.navigationErrors, [])
})

test('外部业务模块覆盖首页并扩展到五个 tab 时，两端保持同一导航策略', async () => {
  const businessMenus = [
    ...menus,
    {
      id: 99020000,
      parentId: 99000000,
      name: 'AppAnalytic',
      path: 'app/analytic',
      viewKey: 'APP_ANALYTIC',
      title: 'Analytics',
      access: 'PUBLIC',
      inTabBar: true,
    },
    {
      id: 99030000,
      parentId: 99000000,
      name: 'AppReport',
      path: 'app/report',
      viewKey: 'APP_REPORT',
      title: 'Reports',
      access: 'PUBLIC',
      inTabBar: true,
    },
  ]
  const viewRoutes = {
    HOME: 'pages/workspace/index',
    APP_ANALYTIC: 'pages/analytic/index',
    APP_REPORT: 'pages/report/index',
    MESSAGE_INBOX: 'pagesMember/message/index',
    PROFILE_HOME: 'pages/my/my',
  }

  for (const isH5 of [true, false]) {
    const state = { ...createState([{ route: viewRoutes.HOME }]), isH5, viewRoutes }
    const runtime = await loadNavigationRuntime(state)
    runtime.installAppNavigation(businessMenus)

    for (const menu of businessMenus) {
      runtime.navigateAppRoute(menu.path)
      assert.equal(state.pages.at(-1).route, viewRoutes[menu.viewKey])
    }
    runtime.navigateAppRoute('app/home')

    assert.equal(state.pages.at(-1).route, 'pages/workspace/index')
    assert.equal(state.pages.length, 1)
    assert.equal(state.reLaunchCalls.length, 0)
    assert.equal(state.switchTabCalls.length, 0)
    assert.deepEqual(state.navigationErrors, [])
  }
})

test('微信端页面栈满时替换栈顶，保留之前的页面', async () => {
  const pages = Array.from({ length: 10 }, (_, index) => ({ route: `pages/detail/${index}` }))
  const state = createState([...pages])
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/message')

  assert.equal(state.redirectCalls.length, 1)
  assert.equal(state.redirectCalls[0].url, '/pagesMember/message/index')
  assert.deepEqual(state.pages.slice(0, 9), pages.slice(0, 9))
  assert.equal(state.pages.at(-1).route, 'pagesMember/message/index')
  assert.equal(state.pages.length, 10)
  assert.equal(state.reLaunchCalls.length, 0)
})

test('两端重复点击当前 tab 不发起跳转', async () => {
  for (const isH5 of [true, false]) {
    const state = { ...createState([{ route: 'pages/index/index' }]), isH5 }
    const runtime = await loadNavigationRuntime(state)
    runtime.installAppNavigation(menus)

    runtime.navigateAppRoute('app/home')

    assert.equal(state.redirectCalls.length, 0)
    assert.equal(state.navigateCalls.length, 0)
    assert.equal(state.navigateBackCalls.length, 0)
    assert.equal(state.switchTabCalls.length, 0)
    assert.equal(state.reLaunchCalls.length, 0)
  }
})

test('两端跳转未结束时忽略同一 tab 的重复点击，失败后允许重试', async () => {
  for (const isH5 of [true, false]) {
    const state = {
      ...createState([{ route: 'pages/index/index' }]),
      isH5,
      deferNavigation: true,
    }
    const runtime = await loadNavigationRuntime(state)
    runtime.installAppNavigation(menus)

    runtime.navigateAppRoute('app/my')
    runtime.navigateAppRoute('app/my')

    const calls = state.redirectCalls
    assert.equal(calls.length, 1)
    calls[0].fail({ errMsg: 'navigation:fail' })
    if (!isH5) {
      state.navigateCalls[0].fail({ errMsg: 'navigateTo:fail' })
      state.redirectCalls[1].fail({ errMsg: 'redirectTo:fail' })
    }
    runtime.navigateAppRoute('app/my')

    assert.equal(calls.length, isH5 ? 2 : 3)
    assert.equal(state.reLaunchCalls.length, 0)
  }
})

test('启动或身份变化要求 replace 时保留整栈替换行为', async () => {
  const state = createState([{ route: 'pages/bootstrap/index' }])
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(menus)

  runtime.navigateAppRoute('app/home', { replace: true })

  assert.equal(state.reLaunchCalls.length, 1)
  assert.equal(state.reLaunchCalls[0].url, '/pages/index/index')
})

test('访问令牌过期时保留可续期的业务路由，无刷新令牌时进入登录页', async () => {
  const state = {
    ...createState([{ route: 'pages/index/index' }]),
    refreshToken: 'stored-refresh',
  }
  const runtime = await loadNavigationRuntime(state)
  runtime.installAppNavigation(
    menus.map((menu) =>
      menu.path === 'app/message' ? { ...menu, access: 'AUTHENTICATED' } : menu,
    ),
  )
  runtime.navigateAppRoute('app/message')
  assert.equal(state.redirectCalls[0].url, '/pagesMember/message/index')

  state.refreshToken = ''
  runtime.navigateAppRoute('app/message')
  assert.equal(state.redirectCalls.at(-1).url, '/pages/login/login?redirect=1')
})

test('未注册的父菜单连同后代和按钮一起过滤，保留独立标签页', async () => {
  const runtime = await loadNavigationRuntime(createState([]))
  runtime.installAppNavigation([
    { ...menus[2], parentId: menus[1].id, inTabBar: false, buttons: ['hidden'] },
    { ...menus[1], viewKey: 'OTHER_CLIENT' },
    { ...menus[0], buttons: ['visible'] },
  ])
  const navigation = runtime.useAppNavigation()
  assert.deepEqual(
    navigation.tabBar.value.map((item) => item.path),
    ['app/home'],
  )
  assert.deepEqual([...navigation.buttons.value], ['visible'])
  assert.throws(() =>
    runtime.installAppNavigation([{ ...menus[0], parentId: 123, inTabBar: false }]),
  )
})

test('登录前保存站内深链接，登录后按新菜单校验逻辑和物理回跳地址', async () => {
  const state = {
    ...createState([{ route: 'pages/status/index' }]),
    viewRoutes: {
      LOGIN: 'pages/login/login',
      MESSAGE_DETAIL: 'pagesMember/message/detail',
    },
  }
  const runtime = await loadNavigationRuntime(state)
  const login = {
    id: 99010100,
    parentId: menus[0].id,
    name: 'AppLogin',
    path: 'app/login',
    viewKey: 'LOGIN',
    access: 'GUEST_ONLY',
    inTabBar: false,
  }
  runtime.installAppNavigation([menus[0], login])
  const target = 'app/message/detail?id=42&from=inbox'
  runtime.navigateAppRoute(target, { replace: true })
  assert.equal(state.savedRoute, `/pages/bootstrap/index?route=${encodeURIComponent(target)}`)
  assert.equal(state.reLaunchCalls.length, 0)
  runtime.installAppNavigation([
    menus[2],
    {
      id: 99040100,
      parentId: menus[2].id,
      name: 'AppMessageDetail',
      path: 'app/message/detail',
      viewKey: 'MESSAGE_DETAIL',
      access: 'AUTHENTICATED',
      inTabBar: false,
    },
  ])
  assert.equal(runtime.resolveAppLoginTarget(state.savedRoute), state.savedRoute)
  assert.equal(runtime.resolveAppLoginTarget('/pages/my/my'), '/pagesMember/message/index')
  const allowed = '/pagesMember/message/detail?id=42'
  assert.equal(runtime.resolveAppLoginTarget(allowed), allowed)
  runtime.installAppNavigation([menus[0]])
  assert.equal(runtime.resolveAppLoginTarget(state.savedRoute), '/pages/index/index')
  runtime.navigateAppRoute(target)
  assert.match(state.reLaunchCalls.at(-1).url, /NOT_FOUND/)
})

test('启动请求被新菜单请求替换后等待当前菜单加载完成', async () => {
  const runtime = await loadNavigationRuntime(createState([]))
  const guest = Promise.withResolvers()
  const login = Promise.withResolvers()
  runtime.setAppNavigationAdapter({ list: () => guest.promise })
  let finished = false
  const startup = runtime.initializeAppNavigation().then(() => {
    finished = true
  })
  runtime.setAppNavigationAdapter({ list: () => login.promise })
  const current = runtime.initializeAppNavigation()
  guest.resolve({ items: [] })
  await new Promise((resolve) => setImmediate(resolve))
  assert.equal(finished, false)
  login.resolve({
    items: [
      {
        id: 99100000,
        parent_id: 99000000,
        name: 'AppMy',
        path: 'app/my',
        meta: { app: { view_key: 'PROFILE_HOME', access: 'PUBLIC', in_tab_bar: true } },
      },
    ],
  })
  await Promise.all([startup, current])
  assert.equal(runtime.useAppNavigation().tabBar.value[0].path, 'app/my')
})

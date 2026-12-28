import { readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import uniPlugin from '@dcloudio/vite-plugin-uni'
import { defineConfig, loadEnv } from 'vite'
import type { ConfigEnv, Plugin, UserConfig } from 'vite'
import { viteMessage } from './vite-messages.js'
import { createWeixinPackagePlugin } from './weixin-package.js'

export { defineConfig, loadEnv, viteMessage }
export type { ConfigEnv, UserConfig } from 'vite'

/**
 * 给微信小程序产物里的全部自定义组件注入 styleIsolation。
 *
 * uni-app x 编译后页面内容都位于自定义组件内，微信默认 isolated 隔离会让
 * app.wxss 的全局 .k-* 视觉类和 .theme-* 主题变量无法作用于组件内部，
 * 表现为小程序端整页样式崩坏；apply-shared 与 H5/Taro 端行为对齐。
 */
function createStyleIsolationPlugin(): Plugin | undefined {
  const outDir = process.env.UNI_OUTPUT_DIR
  if (!outDir) return undefined
  const patchJson = (file: string): boolean => {
    let data: Record<string, unknown>
    try {
      data = JSON.parse(readFileSync(file, 'utf8'))
    } catch {
      return false
    }
    if (data.component !== true || data.styleIsolation) {
      return false
    }
    // 保持键顺序：styleIsolation 紧跟 component 声明。
    const ordered: Record<string, unknown> = {}
    for (const [key, value] of Object.entries(data)) {
      ordered[key] = value
      if (key === 'component') {
        ordered.styleIsolation = 'apply-shared'
      }
    }
    writeFileSync(file, `${JSON.stringify(ordered, null, 2)}\n`)
    return true
  }
  const walk = (dir: string, patched: string[]): void => {
    for (const entry of readdirSync(dir)) {
      const full = join(dir, entry)
      if (statSync(full).isDirectory()) {
        walk(full, patched)
      } else if (entry.endsWith('.json') && patchJson(full)) {
        patched.push(full)
      }
    }
  }
  return {
    name: 'kratos-uni-style-isolation',
    apply: 'build',
    closeBundle() {
      const patched: string[] = []
      walk(outDir, patched)
      if (patched.length) {
        console.log(`[kratos-uni-style-isolation] patched ${patched.length} component json files`)
      }
    },
  }
}

/** 创建 uni-app x 官方 Vite 插件。 */
export function createKratosUniPlugin(): Plugin | Plugin[] {
  const createPlugin =
    typeof uniPlugin === 'function'
      ? uniPlugin
      : (uniPlugin as unknown as { default: typeof uniPlugin }).default
  if (process.env.UNI_PLATFORM !== 'mp-weixin') return createPlugin()
  // uni:copy 用绝对路径过滤文件，传入相对目录会漏掉运行时引用的底栏图标。
  const appRoot = resolve(process.env.UNI_INPUT_DIR || '.')
  process.env.UNI_INPUT_DIR = appRoot
  const uni = createPlugin()
  const list = Array.isArray(uni) ? uni : [uni]
  const styleIsolation = createStyleIsolationPlugin()
  if (styleIsolation) list.push(styleIsolation)
  return [createWeixinPackagePlugin(appRoot), ...list]
}

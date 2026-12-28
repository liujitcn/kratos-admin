import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Compiler } from 'webpack'
import type { KratosTaroPageConfig } from './module'
import { corePages } from './pages'

/** 构建期模块描述。 */
export interface KratosTaroBuildModule {
  name: string
  root: string
  pages: Record<string, KratosTaroPageConfig>
}

/** 声明构建期模块描述。 */
export function defineKratosTaroBuildModule<T extends KratosTaroBuildModule>(module: T): T {
  return module
}

const packageRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')

/** core 构建期模块描述。 */
export const buildModule = defineKratosTaroBuildModule({
  name: '@liujitcn/kratos-taro-app-core',
  root: packageRoot,
  pages: corePages,
})

/** 微信 Webpack 构建插件：保留 Taro 分包和资源路径，只处理底座默认资源。 */
export class KratosWeixinPackagePlugin {
  /** 在 Taro 生成配置、Webpack 合并静态导入和复制资源后优化微信产物。 */
  apply(compiler: Compiler): void {
    const name = 'KratosWeixinPackagePlugin'
    const { Compilation, sources } = compiler.webpack
    const defaults = new Set<string>(JSON.parse(process.env.KRATOS_TARO_CORE_STATIC ?? '[]'))
    compiler.hooks.thisCompilation.tap(name, (compilation) => {
      compilation.hooks.processAssets.tap(
        { name, stage: Compilation.PROCESS_ASSETS_STAGE_SUMMARIZE },
        () => {
          const app = compilation.getAsset('app.json')
          if (app) {
            const config = JSON.parse(app.source.source().toString())
            config.lazyCodeLoading ??= 'requiredComponents'
            compilation.updateAsset(app.name, new sources.RawSource(JSON.stringify(config)))
          }
          const textAssets = compilation
            .getAssets()
            .filter((asset) => /\.(js|json|wxml|wxss|wxs)$/.test(asset.name))
          for (const image of [
            'avatar.png',
            'logo_icon.png',
            'center_bg.png',
            'navigator_bg.png',
          ]) {
            const path = `static/images/${image}`
            if (!defaults.has(path)) continue
            const asset = compilation.getAsset(path)
            if (!asset) continue
            const original = readFileSync(resolve(packageRoot, 'src', path))
            if (!asset.source.buffer().equals(original)) continue
            if (image === 'avatar.png' || image === 'logo_icon.png') {
              const file = resolve(packageRoot, 'src/static-weixin/images', image)
              compilation.fileDependencies.add(file)
              compilation.updateAsset(path, new sources.RawSource(readFileSync(file)))
            } else if (
              asset.info.copied &&
              !textAssets.some(({ source }) => source.source().includes(image))
            ) {
              // 仅省略纯复制且无字面引用的默认背景，保留静态导入和业务直接写入的路径。
              compilation.deleteAsset(path)
            }
          }
        },
      )
    })
  }
}

export { runnerMessage } from './runner-messages.js'

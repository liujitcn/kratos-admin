import { copyFileSync, existsSync, readFileSync, unlinkSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { normalizePath, type Plugin } from 'vite'

type Page = { path: string }
type SubPackage = { root: string; pages: Page[] }

const coreSrc = fileURLToPath(new URL('../src/', import.meta.url))

/** createWeixinPackagePlugin 让微信编译器按分包路径处理会员组件，并复用轻量默认图片。 */
export function createWeixinPackagePlugin(appRoot: string): Plugin {
  const pagesId = `${normalizePath(appRoot)}/pages-json-js`
  const memberRoot = `${normalizePath(appRoot)}/pagesMember/`
  const sources = new Map<string, string>()
  const dedupe = [
    '@liujitcn/kratos-uni-app-core',
    '@liujitcn/kratos-uni-app-system',
    '@dcloudio/uni-ui',
  ]
  // pnpm 严格安装时，二维码库可能只安装在 core 内，不能强制从宿主解析。
  if (existsSync(resolve(appRoot, 'node_modules/qrcode-generator'))) dedupe.push('qrcode-generator')

  return {
    name: 'kratos-uni-weixin-package',
    apply: 'build',
    enforce: 'pre',
    config() {
      return {
        define: { __KRATOS_UNI_WEIXIN__: true },
        resolve: { dedupe },
        css: {
          preprocessorOptions: {
            scss: {
              /** 分包内的相对 @use 依然以真实组件目录为基准。 */
              importer(url: string, prev: string) {
                const source = sources.get(normalizePath(prev))
                return source ? { file: resolve(dirname(source), url) } : null
              },
            },
          },
        },
      }
    },
    // 旧宿主直接扫描 system 的全部视图。只改微信编译器的虚拟清单，避免影响并行构建的 H5。
    transform(code, id) {
      if (id.split('?')[0] !== pagesId || !code.includes('ai/index')) return
      // 复用宿主编译器的条件预处理和 JSONC 解析，保留业务页的平台条件。
      const require = createRequire(import.meta.url)
      const compiler = createRequire(require.resolve('@dcloudio/vite-plugin-uni'))
      const { parseJson } = compiler('@dcloudio/uni-cli-shared')
      const manifest: { pages: Page[]; subPackages?: SubPackage[]; subpackages?: SubPackage[] } =
        parseJson(code, true, 'pages.json')
      const key = manifest.subPackages ? 'subPackages' : 'subpackages'
      const groups = manifest[key]
      if (groups) {
        manifest[key] = groups.filter((group) => {
          if (group.root !== 'pagesMember') return true
          group.pages = group.pages.filter((page) => page.path !== 'ai/index')
          return group.pages.length > 0
        })
      }
      manifest.pages = manifest.pages.filter((page) => page.path !== 'pagesMember/ai/index')
      return { code: JSON.stringify(manifest), map: null }
    },
    async resolveId(id, importer) {
      if (sources.has(id)) return id
      if (!importer || id.includes('?')) return
      // 设置页也从 core 入口转导出，两个入口必须指向同一份分包组件。
      if (
        !importer.startsWith(memberRoot) &&
        !importer.endsWith('/kratos-uni-app-core/src/index.ts')
      )
        return
      const source = sources.get(importer.split('?')[0])
      if (!source && !id.endsWith('.uvue')) return
      const resolved = await this.resolve(id, source ?? importer, { skipSelf: true })
      if (!resolved?.id.endsWith('.uvue')) return resolved
      const view = resolved.id.match(/\/kratos-uni-app-system\/src\/views\/pagesMember\/(.+)$/)
      const settings = resolved.id.match(
        /\/kratos-uni-app-core\/src\/components\/((?:KratosSettingsPage|MfaManageDialog)\.uvue)$/,
      )
      const component = view?.[1] ?? settings?.[1]
      if (!component) return resolved
      const virtualId = `${memberRoot}components/${component}`
      sources.set(virtualId, resolved.id)
      return virtualId
    },
    load(id) {
      const source = sources.get(id)
      if (source) {
        this.addWatchFile(source)
        return readFileSync(source, 'utf8')
      }
      const image = id.match(
        /\/kratos-uni-app-core\/src\/static\/images\/(avatar\.png|logo_icon\.png)$/,
      )
      if (!image) return
      const path = `static/images/${image[1]}`
      const hostImage = resolve(appRoot, path)
      // 保持模块导入与静态路径共用一份图片；业务同名覆盖时不能替换模块导入。
      if (existsSync(hostImage) && readFileSync(hostImage).equals(readFileSync(id))) {
        return `export default '/${path}'`
      }
    },
    writeBundle: {
      order: 'post',
      sequential: true,
      /** 等待 uni:copy 完成；只处理与底座原图逐字节相同的副本。 */
      handler({ dir }, bundle) {
        if (!dir) return
        for (const name of ['avatar.png', 'logo_icon.png', 'center_bg.png', 'navigator_bg.png']) {
          const path = `static/images/${name}`
          const output = resolve(dir, path)
          if (
            !existsSync(output) ||
            !readFileSync(output).equals(readFileSync(resolve(coreSrc, path)))
          )
            continue
          if (name === 'avatar.png' || name === 'logo_icon.png') {
            copyFileSync(resolve(coreSrc, 'static-weixin/images', name), output)
            continue
          }
          const referenced = Object.values(bundle).some((file) => {
            const content = file.type === 'chunk' ? file.code : file.source
            return typeof content === 'string' && content.includes(path)
          })
          if (!referenced) unlinkSync(output)
        }
      },
    },
  }
}

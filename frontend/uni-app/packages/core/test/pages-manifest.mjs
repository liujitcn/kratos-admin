import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'

const hostRoot = resolve(import.meta.dirname, '../../../apps/uni-app')
const hostRequire = createRequire(resolve(hostRoot, 'package.json'))
const compilerRequire = createRequire(hostRequire.resolve('@dcloudio/vite-plugin-uni'))
const { initPreContext, preUVueJson } = compilerRequire('@dcloudio/uni-cli-shared')

/** 使用宿主安装的编译器处理 pages.json 的平台条件。 */
export function readPagesManifest(platform = 'h5') {
  const file = resolve(hostRoot, 'pages.json')
  initPreContext(platform, undefined, platform === 'h5' ? 'web' : undefined, true)
  return JSON.parse(preUVueJson(readFileSync(file, 'utf8'), file))
}

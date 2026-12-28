import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { dirname, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const workspaceRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const outputRoot = process.argv[2]
  ? resolve(process.argv[2])
  : resolve(workspaceRoot, 'apps/uni-app', process.env.UNI_OUTPUT_DIR || 'dist/build/mp-weixin')
const app = JSON.parse(readFileSync(resolve(outputRoot, 'app.json'), 'utf8'))
const violations = []
let checked = 0

const memberRoot = resolve(outputRoot, 'pagesMember')
for (const icon of readdirSync(resolve(workspaceRoot, 'packages/core/src/static/tabs'))) {
  if (!existsSync(resolve(outputRoot, 'static/tabs', icon)))
    violations.push(`底栏图标缺失：${icon}`)
}
for (const name of ['avatar.png', 'logo_icon.png']) {
  const file = resolve(outputRoot, 'static/images', name)
  const expected = readFileSync(
    resolve(workspaceRoot, 'packages/core/src/static-weixin/images', name),
  )
  if (!existsSync(file) || !expected.equals(readFileSync(file)))
    violations.push(`微信轻量图缺失：${name}`)
}
for (const templateFile of collectTemplates(outputRoot)) {
  const template = readFileSync(templateFile, 'utf8')
  const tags = new Set([...template.matchAll(/<(kratos-[\w-]+)\b/g)].map((match) => match[1]))
  const configFile = templateFile.replace(/\.wxml$/, '.json')
  if (!existsSync(configFile)) continue
  const config = JSON.parse(readFileSync(configFile, 'utf8'))
  const components = { ...app.usingComponents, ...config.usingComponents }
  const member = !relative(memberRoot, templateFile).startsWith('..')
  for (const tag of new Set([...tags, ...Object.keys(components)])) {
    const target = components[tag]
    if (!target) {
      violations.push(`${relative(outputRoot, templateFile)}: ${tag} 未注册到 usingComponents`)
      continue
    }
    const componentPath = target.startsWith('/')
      ? resolve(outputRoot, target.slice(1))
      : resolve(dirname(templateFile), target)
    const inMember = !relative(memberRoot, componentPath).startsWith('..')
    if (!member && inMember)
      violations.push(`${relative(outputRoot, templateFile)}: 主包不能引用分包组件 ${tag}`)
    if (
      member &&
      !inMember &&
      ['kratos-page', 'kratos-settings-page', 'mfa-manage-dialog'].includes(tag)
    ) {
      violations.push(`${relative(outputRoot, templateFile)}: ${tag} 未进入会员分包`)
    }
    if (!tags.has(tag)) continue
    checked++
    if (
      !componentOutputExists(outputRoot, componentPath, '.wxml') ||
      !componentOutputExists(outputRoot, componentPath, '.json')
    ) {
      violations.push(`${relative(outputRoot, templateFile)}: ${tag} 的组件产物不存在`)
    }
  }
}

if (violations.length) {
  console.error(`微信小程序组件注册检查失败：\n${violations.map((item) => `  ${item}`).join('\n')}`)
  process.exit(1)
}
console.log(`微信小程序组件注册检查通过（${checked} 处组件引用）`)

/** collectTemplates 收集编译产物中的 WXML，用实际调用位置检查小程序组件注册。 */
function collectTemplates(directory) {
  const templates = []
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = resolve(directory, entry.name)
    if (entry.isDirectory()) templates.push(...collectTemplates(path))
    else if (entry.name.endsWith('.wxml')) templates.push(path)
  }
  return templates
}

function componentOutputExists(outputRoot, componentPath, extension) {
  if (existsSync(`${componentPath}${extension}`)) return true
  const marker = `${componentPath.split('/src/').at(-1)}${extension}`
  return collectFiles(outputRoot).some((file) => file.endsWith(marker))
}

function collectFiles(directory) {
  const files = []
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = resolve(directory, entry.name)
    if (entry.isDirectory()) files.push(...collectFiles(path))
    else files.push(path)
  }
  return files
}

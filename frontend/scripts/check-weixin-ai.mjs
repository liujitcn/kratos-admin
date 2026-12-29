import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'

// 校验最终产物，避免仅从页面清单移除了路由，公共包里仍打入助手代码。
const root = resolve(process.argv[2])
const app = JSON.parse(readFileSync(resolve(root, 'app.json'), 'utf8'))
const groups = app.subPackages ?? app.subpackages ?? []
const routes = [
  ...app.pages,
  ...groups.flatMap(({ root, pages }) => pages.map((page) => `${root}/${page}`)),
]
const problems = routes.filter((route) => route === 'pagesMember/ai/index')
const markers =
  /pagesMember\/(?:components\/)?ai\/|app\/ai\b|\/v1\/base\/ai\/|system\.ai\.|system\.settings\.(?:ai_|go_ask)|\bai(?:Enabled|_enabled|Primary|Danger|Violet|Warning|TextMuted|TextDim)\b|\bAppAi\b|["']AI["']|\b(?:k|my)-aix\b|智能助手|智慧助手|AI assistant|スマートアシスタント/g
for (const file of readdirSync(root, { recursive: true })) {
  if (!/\.(?:js|json|wxml|wxss|wxs)$/.test(file)) continue
  const source = readFileSync(resolve(root, file), 'utf8').replace(/\\u([\da-f]{4})/gi, (_, code) =>
    String.fromCharCode(parseInt(code, 16)),
  )
  const found = new Set((file + '\n' + source).match(markers))
  if (found.size) problems.push(`${file}  ${[...found].join(', ')}`)
}
if (problems.length) throw new Error(`微信小程序包含 AI 资源\n${problems.join('\n')}`)
console.log('微信小程序 AI 排除检查通过')

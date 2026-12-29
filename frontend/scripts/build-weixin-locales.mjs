import { mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { basename, join } from 'node:path'

// system 的多端 npm 包保留完整语言资源，微信编译入口只引用精简后的静态数据。
const directory = 'src/locales'
const messages = {}
for (const file of readdirSync(directory)) {
  if (!file.endsWith('.json')) continue
  const entries = JSON.parse(readFileSync(join(directory, file), 'utf8'))
  messages[basename(file, '.json')] = Object.fromEntries(
    Object.entries(entries).filter(
      ([key]) =>
        !key.startsWith('system.ai.') &&
        !key.startsWith('system.settings.ai_') &&
        key !== 'system.settings.go_ask',
    ),
  )
}
mkdirSync('dist', { recursive: true })
writeFileSync('dist/weixin-locales.json', JSON.stringify(messages) + '\n')

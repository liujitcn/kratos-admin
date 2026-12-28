import type { MessageAction } from './messageActions'

/** 消息操作图标。朗读中复用同一按钮停止播放。 */
type Icon = MessageAction | 'stop_speaking'

const paths: Record<Icon, string> = {
  copy: '<rect x="8" y="8" width="13" height="13" rx="2.5"/><path d="M15 5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2"/>',
  edit: '<path d="m15 5 4 4M4 20l4-1L21 6l-4-4L4 15zM13 20h8"/>',
  retry: '<path d="M3 4v6h6M3.5 10a9 9 0 1 1 2 8"/>',
  regenerate: '<path d="M3 4v6h6M3.5 10a9 9 0 0 1 15-4M21 20v-6h-6m5.5 0a9 9 0 0 1-15 4"/>',
  branch:
    '<circle cx="6" cy="5" r="2.5"/><circle cx="18" cy="5" r="2.5"/><circle cx="6" cy="19" r="2.5"/><path d="M6 8v8m12-8c0 8-12 2-12 8"/>',
  speak: '<path d="M3 9h4l5-5v16l-5-5H3zM16 9a5 5 0 0 1 0 6m3-9a9 9 0 0 1 0 12"/>',
  stop_speaking: '<rect x="5" y="5" width="14" height="14" rx="2"/>',
  remember: '<path d="M5 5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16l-7-5-7 5z"/>',
  delete:
    '<path d="M3 6h18M9 6V3h6v3M5 6l1 14a1 1 0 0 0 1 1h10a1 1 0 0 0 1-1l1-14M10 10v7m4-7v7"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.5"/>',
}

const icons = new Map<string, string>()

/** 同一主题下的历史消息共用图标，避免流式刷新时反复编码。 */
export function messageActionIcon(name: Icon, color: string) {
  const key = `${name}:${color}`
  const cached = icons.get(key)
  if (cached) return cached
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="${color}" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${paths[name]}</svg>`
  const url = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  icons.set(key, url)
  return url
}

/** 记忆内容接口上限，和 CreateAiMemoryRequest.content_json 的 Proto 校验保持一致。 */
const MEMORY_CONTENT_JSON_MAX_LENGTH = 16000

/** 将助手回复序列化为长度受控的记忆 JSON。 */
export function serializeRememberedContent(content: string, sourceMessageId: string): string {
  const build = (length: number) =>
    JSON.stringify({ text: content.slice(0, length), source_message_id: sourceMessageId })
  let low = 0
  let high = Math.min(content.length, 15000)
  let result = build(0)
  while (low <= high) {
    const middle = Math.floor((low + high) / 2)
    const candidate = build(middle)
    if (candidate.length <= MEMORY_CONTENT_JSON_MAX_LENGTH) {
      result = candidate
      low = middle + 1
    } else {
      high = middle - 1
    }
  }
  return result
}

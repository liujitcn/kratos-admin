import Taro from '@tarojs/taro'
import { BaseFileAccessMode, type FileInfo, type MultiUploadFileResponse } from '../rpc/base/v1/file'
import { getLocaleRequestHeaders, t } from '../locales'
import { formatSrc } from './index'
import { AuthPromptError, getRequestAccessToken, requestBaseURL, sourceClient } from './http'
import { getSessionVersion, getWechatAgreementRevision, retryAfterWechatAgreement } from './auth'

/** 上传单个文件，协议拦截时确认后在同一会话内重试一次。 */
export async function uploadFile(
  fileType: string,
  filePath: string,
  accessMode = BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED,
): Promise<FileInfo> {
  const send = (token: string) => Taro.uploadFile({
    url: `${requestBaseURL}/v1/base/file`,
    name: 'file',
    filePath,
    formData: { fileType, accessMode: String(accessMode) },
    header: {
      ...getLocaleRequestHeaders(),
      'source-client': sourceClient,
      ...(token ? { Authorization: token } : {}),
    },
  })
  const token = await getRequestAccessToken()
  const session = getSessionVersion()
  const revision = getWechatAgreementRevision()
  let response = await send(token)
  const retry = await retryAfterWechatAgreement(response.statusCode, response.data, session, revision)
  if (retry === false) throw new AuthPromptError()
  if (retry) {
    const nextToken = await getRequestAccessToken()
    if (session !== getSessionVersion()) throw new AuthPromptError()
    response = await send(nextToken)
  }
  if (response.statusCode !== 200) throw new Error(t('core.file.upload_failed'))
  return JSON.parse(response.data) as FileInfo
}

/** 并发上传文件列表。 */
export async function uploadFileList(
  fileType: string,
  filePaths: string[],
  accessMode = BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED,
): Promise<FileInfo[]> {
  const results = await Promise.allSettled(filePaths.map((filePath) => uploadFile(fileType, filePath, accessMode)))
  return results.flatMap((result) => (result.status === 'fulfilled' ? [result.value] : []))
}

/** 使用微信小程序 files 参数上传多个文件。 */
export async function multiUploadFile(
  fileType: string,
  files: Array<{ path: string; name?: string }> = [],
): Promise<FileInfo[]> {
  const uploaded = await uploadFileList(
    fileType,
    files.map((file) => file.path),
  )
  const response: MultiUploadFileResponse = { files: uploaded }
  return response.files
}

/** 从 URL 构建文件元信息。 */
export function getFileInfo(url: string): FileInfo {
  const fullName = url.split(/[\\/]/).pop() || ''
  if (!fullName) return { name: '', extname: '', url }
  const dotIndex = fullName.lastIndexOf('.')
  if (dotIndex > 0) {
    return { name: fullName, extname: fullName.slice(dotIndex), url: formatSrc(url) }
  }
  return { name: fullName, extname: '', url }
}

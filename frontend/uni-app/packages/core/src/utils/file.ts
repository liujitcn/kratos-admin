import {
  BaseFileAccessMode,
  type FileInfo,
  type MultiUploadFileResponse,
} from '../rpc/base/v1/file'
import { formatSrc } from './index'
import { getLocaleRequestHeaders, t } from '../locales'
import { AuthPromptError, getRequestAccessToken, sourceClient } from './http'
import { getSessionVersion, getWechatAgreementRevision, retryAfterWechatAgreement } from './auth'

// 文件上传-兼容小程序端、H5端、App端
export const uploadFile = async (
  fileType: string,
  filePath: string,
  accessMode = BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED,
): Promise<FileInfo> => {
  const res = await uploadWithAgreement({
    url: '/v1/base/file',
    name: 'file',
    filePath: filePath,
    formData: {
      fileType: fileType,
      accessMode: String(accessMode),
    },
  })
  if (res.statusCode === 200) {
    return JSON.parse(res.data) as FileInfo
  } else {
    throw new Error(t('core.file.upload_failed'))
  }
}

// 文件上传-兼容小程序端、H5端、App端
export const uploadFileList = async (
  fileType: string,
  filePaths: string[],
  accessMode = BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED,
): Promise<FileInfo[]> => {
  const results = await Promise.allSettled(
    filePaths.map((filePath) => uploadFile(fileType, filePath, accessMode)),
  )
  return results.flatMap((result) => (result.status === 'fulfilled' ? [result.value] : []))
}

// 多文件上传-兼容小程序端、H5端、App端
export const multiUploadFile = async (
  fileType: string,
  files: any,
  accessMode = BaseFileAccessMode.BASE_FILE_ACCESS_MODE_AUTHORIZED,
): Promise<FileInfo[]> => {
  const res = await uploadWithAgreement({
    url: '/v1/base/file/multi',
    name: 'file',
    filePath: '',
    files: files,
    formData: {
      fileType: fileType,
      accessMode: String(accessMode),
    },
  })
  if (res.statusCode === 200) {
    const data = JSON.parse(res.data) as MultiUploadFileResponse
    return data.files
  } else {
    await uni.showToast({ icon: 'error', title: t('core.file.upload_failed') })
    return []
  }
}

/** 上传被协议校验拦截时，在同一会话内确认后重试一次。 */
async function uploadWithAgreement(options: Parameters<typeof uni.uploadFile>[0]) {
  const send = (token: string) =>
    uni.uploadFile({
      ...options,
      header: { ...getLocaleRequestHeaders(), 'source-client': sourceClient, Authorization: token },
    })
  const token = await getRequestAccessToken()
  const session = getSessionVersion()
  const revision = getWechatAgreementRevision()
  const response = await send(token)
  const retry = await retryAfterWechatAgreement(
    response.statusCode,
    response.data,
    session,
    revision,
  )
  if (retry === false) throw new AuthPromptError()
  if (!retry) return response
  const nextToken = await getRequestAccessToken()
  if (session !== getSessionVersion()) throw new AuthPromptError()
  return send(nextToken)
}

/** 从文件路径解析文件名与扩展名，兼容 Windows/Unix 分隔符与隐藏文件。 */
export const getFileInfo = (url: string): FileInfo => {
  // 处理路径分隔符（兼容Windows和Unix系统）
  const parts = url.split(/[\\/]/)
  // 获取文件名部分（包含扩展名）
  const fullName = parts.pop() || ''

  if (!fullName) return { name: '', extname: '', url: url } // 空文件名处理

  // 查找最后一个点号的位置
  const dotIndex = fullName.lastIndexOf('.')

  // 排除隐藏文件（如.gitignore）和无扩展名情况
  if (dotIndex > 0) {
    return {
      name: fullName,
      extname: fullName.slice(dotIndex),
      url: formatSrc(url),
    }
  }

  // 无合法扩展名时返回完整文件名
  return { name: fullName, extname: '', url: url }
}

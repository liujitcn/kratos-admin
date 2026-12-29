import { existsSync, readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  createKratosUniPlugin,
  defineConfig,
  loadEnv,
  viteMessage,
  type ConfigEnv,
  type UserConfig,
} from '@liujitcn/kratos-uni-app-core/vite'

const workspaceRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..')

/** 解析开发服务器 HTTPS 证书配置；未开启或证书缺失时报错提示路径。 */
function resolveHttpsOptions(env: Record<string, string>, root: string) {
  if (env.VITE_APP_HTTPS !== 'true') return undefined
  const keyPath = resolve(root, env.VITE_APP_HTTPS_KEY || '../../certs/dev-key.pem')
  const certPath = resolve(root, env.VITE_APP_HTTPS_CERT || '../../certs/dev-cert.pem')
  if (!existsSync(keyPath) || !existsSync(certPath)) {
    throw new Error(viteMessage('https_certificate_missing', { keyPath, certPath }))
  }
  return { key: readFileSync(keyPath), cert: readFileSync(certPath) }
}

/** 加载工作区根目录的环境变量；*-h5 模式以对应基础环境打底、模式变量优先覆盖。 */
function resolveEnv(mode: string) {
  const modeEnv = loadEnv(mode, workspaceRoot, '')
  if (mode === 'development-h5') {
    return { ...loadEnv('development', workspaceRoot, ''), ...modeEnv }
  }
  if (mode === 'production-h5') {
    return { ...loadEnv('production', workspaceRoot, ''), ...modeEnv }
  }
  return modeEnv
}

export default defineConfig(({ mode }: ConfigEnv): UserConfig => {
  const env = resolveEnv(mode)
  const devEnv = mode === 'development-h5' ? loadEnv('development', workspaceRoot, '') : env
  const base = env.VITE_APP_BASE_PATH || (mode === 'production-h5' ? '/app/' : '/')
  const httpsOptions = resolveHttpsOptions(env, workspaceRoot)
  return {
    base,
    envDir: workspaceRoot,
    resolve: {
      preserveSymlinks: true,
      dedupe: ['vue', 'pinia', '@liujitcn/kratos-uni-app-core'],
      alias: [
        { find: '@', replacement: resolve(workspaceRoot, 'packages/core/src') },
        { find: '@system', replacement: resolve(workspaceRoot, 'packages/modules/system/src') },
        // H5 开发时从源码注册语言包，让文案和页面同步更新。
        ...(mode === 'development-h5'
          ? [
              {
                find: '@liujitcn/kratos-uni-app-core/module',
                replacement: resolve(workspaceRoot, 'packages/core/src/module.ts'),
              },
              {
                find: '@liujitcn/kratos-uni-app-system/module',
                replacement: resolve(workspaceRoot, 'packages/modules/system/src/module.ts'),
              },
            ]
          : []),
      ],
    },
    define: {
      process: JSON.stringify({ env: {} }),
      global: 'globalThis',
      'import.meta.env.VITE_APP_PORT': JSON.stringify(env.VITE_APP_PORT || ''),
      'import.meta.env.VITE_APP_BASE_PATH': JSON.stringify(base),
      'import.meta.env.VITE_APP_BASE_API': JSON.stringify(env.VITE_APP_BASE_API || ''),
      'import.meta.env.VITE_APP_API_URL': JSON.stringify(env.VITE_APP_API_URL || ''),
      'import.meta.env.VITE_APP_STATIC_API': JSON.stringify(env.VITE_APP_STATIC_API || ''),
      'import.meta.env.VITE_APP_STATIC_URL': JSON.stringify(env.VITE_APP_STATIC_URL || ''),
    },
    optimizeDeps: {
      exclude: ['@liujitcn/kratos-uni-app-core', '@liujitcn/kratos-uni-app-system'],
    },
    server: {
      host: '0.0.0.0',
      open: true,
      port: Number(env.VITE_APP_PORT || 5004),
      https: httpsOptions,
      proxy: {
        [env.VITE_APP_BASE_API || '/api']: {
          changeOrigin: true,
          target: devEnv.VITE_APP_API_URL,
          ...(devEnv.VITE_APP_API_URL?.startsWith('https://') ? { secure: false } : {}),
        },
        '/events': {
          changeOrigin: true,
          target: devEnv.VITE_APP_API_URL,
          ...(devEnv.VITE_APP_API_URL?.startsWith('https://') ? { secure: false } : {}),
        },
        '/data': {
          changeOrigin: true,
          target: devEnv.VITE_APP_API_URL,
          ...(devEnv.VITE_APP_API_URL?.startsWith('https://') ? { secure: false } : {}),
        },
      },
    },
    build: {
      ...(process.env.UNI_OUTPUT_DIR
        ? { outDir: process.env.UNI_OUTPUT_DIR, emptyOutDir: true }
        : {}),
      sourcemap: process.env.NODE_ENV === 'development',
    },
    plugins: [createKratosUniPlugin()],
  }
})

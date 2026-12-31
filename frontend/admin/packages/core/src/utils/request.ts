import { getLoginAgreementHeaders } from "@/utils/loginAgreement";
import { adminAgreement, requiresAdminAgreement } from "@/utils/adminAgreement";
import axios, { type InternalAxiosRequestConfig, type AxiosResponse, type AxiosError, type AxiosRequestConfig } from "axios";
import qs from "qs";
import { reactive } from "vue";
import router from "@/routers";
import { LOGIN_URL } from "@/config";
import pinia from "@/stores";
import { useUserStore } from "@/stores/modules/user";
import { getLocaleRequestHeaders, t } from "@/locales";
import { formatConflictMessage } from "./conflict-message";
import { hasStructuredErrorCode, resolveRequestErrorMessage, resolveStructuredErrorMessage } from "./request-response";

const apiBasePath = import.meta.env.VITE_APP_BASE_API || "";
const apiTargetUrl = import.meta.env.VITE_API_URL || import.meta.env.VITE_APP_API_URL || "";
export const requestBaseURL = `${apiTargetUrl}${apiBasePath}`;
const SESSION_URL = "/v1/base/session";
const TOKEN_URL = "/v1/base/token";
const REFRESH_EXPIRY_COOKIE = "kratos_refresh_exp";
const REFRESH_TOKEN_TRANSPORT_HEADER = "X-Refresh-Token-Transport";
const REFRESH_TOKEN_TRANSPORT_COOKIE = "cookie";
/** 标识使用管理端 Cookie 会话协议的浏览器请求。 */
const adminSessionHeaders = { [REFRESH_TOKEN_TRANSPORT_HEADER]: REFRESH_TOKEN_TRANSPORT_COOKIE };
/** 管理端协议确认接口，必须独立于原请求的重放流程。 */
export const AGREEMENT_CONFIRMATION_URL = "/v1/base/agreement/confirmation";
const PASSWORD_CHANGE_REQUIRED_METADATA_KEY = "password_change_required";
const PASSWORD_CHANGE_STATE_STORAGE_KEY = "admin-password-change-required";
const CAPTCHA_URL = "/v1/base/captcha";
const CAPTCHA_VERIFY_URL = "/v1/base/captcha/verify";
const CONFIG_URL = "/v1/base/config";
const LANGUAGE_URL = "/v1/base/language";
const SECRET_PUBLIC_KEY_URL = "/v1/base/secret-public-key";
const OAUTH_PROVIDER_URL = "/v1/base/oauth/provider";
const OAUTH_AUTHORIZATION_URL = "/v1/base/oauth/authorization";
const OAUTH_TICKET_URL = "/v1/base/oauth/ticket";
const MFA_VERIFY_URL = "/v1/base/mfa/verify";
const MFA_ENROLLMENT_URL = "/v1/base/mfa/enrollment";
const MFA_ENROLLMENT_CONFIRM_URL = "/v1/base/mfa/enrollment/confirm";
// 认证公共接口不携带访问令牌。
const NO_AUTH_URL_SET = new Set([
  SESSION_URL,
  TOKEN_URL,
  CAPTCHA_URL,
  CAPTCHA_VERIFY_URL,
  CONFIG_URL,
  LANGUAGE_URL,
  SECRET_PUBLIC_KEY_URL,
  OAUTH_PROVIDER_URL,
  OAUTH_AUTHORIZATION_URL,
  OAUTH_TICKET_URL,
  MFA_VERIFY_URL,
  MFA_ENROLLMENT_URL,
  MFA_ENROLLMENT_CONFIRM_URL
]);
const AUTH_EXPIRED_EXCLUDED_URL_SET = new Set([
  SESSION_URL,
  TOKEN_URL,
  CAPTCHA_URL,
  CAPTCHA_VERIFY_URL,
  CONFIG_URL,
  LANGUAGE_URL,
  SECRET_PUBLIC_KEY_URL,
  OAUTH_PROVIDER_URL,
  OAUTH_AUTHORIZATION_URL,
  OAUTH_TICKET_URL,
  MFA_VERIFY_URL,
  MFA_ENROLLMENT_URL,
  MFA_ENROLLMENT_CONFIRM_URL
]);

/** 删除查询参数中表示“未选择”的租户项目零值。 */
function compactTenantProjectQueryParams(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(item => compactTenantProjectQueryParams(item));
  if (!value || typeof value !== "object") return value;
  const result: Record<string, unknown> = {};
  for (const [key, nested] of Object.entries(value as Record<string, unknown>)) {
    if (
      (key === "tenant_id" || key === "project_id" || key.endsWith(".tenant_id") || key.endsWith(".project_id")) &&
      nested === 0
    )
      continue;
    result[key] = compactTenantProjectQueryParams(nested);
  }
  return result;
}

/** 支持自动重试的 Axios 请求配置。 */
type RetryableRequestConfig = InternalAxiosRequestConfig & {
  /** 标记当前请求已经因认证失败重试过，避免刷新失败时递归重放。 */
  _authRetried?: boolean;
  _adminAgreementRetried?: boolean;
  _adminAgreementRevision?: number;
  _authVersion?: number;
};

/** 统一的结构化错误响应。 */
type ErrorResponseData = {
  code?: string | number;
  message?: string;
  reason?: string;
  metadata?: Record<string, string>;
};

/** 本地持久化的强制改密状态，仅包含非敏感的显示信息。 */
interface PersistedPasswordChangeState {
  /** 是否需要强制修改密码。 */
  required: boolean;
  /** 后端返回的提示文案。 */
  message: string;
}

/** 读取刷新前保存的强制改密状态。 */
function getPersistedPasswordChangeState(): PersistedPasswordChangeState {
  const emptyState = { required: false, message: "" };
  if (typeof window === "undefined") return emptyState;

  try {
    const value = window.localStorage.getItem(PASSWORD_CHANGE_STATE_STORAGE_KEY);
    if (!value) return emptyState;
    const parsed = JSON.parse(value) as unknown;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return emptyState;
    const persisted = parsed as { message?: unknown };
    return {
      required: true,
      message: typeof persisted.message === "string" ? persisted.message : ""
    };
  } catch {
    return emptyState;
  }
}

/** 强制改密弹窗状态。 */
export const passwordChangeState = reactive(getPersistedPasswordChangeState());

// 创建 axios 实例
const service = axios.create({
  baseURL: requestBaseURL,
  timeout: 50000,
  headers: { "Content-Type": "application/json;charset=utf-8" },
  paramsSerializer: params => qs.stringify(compactTenantProjectQueryParams(params), { arrayFormat: "repeat" }),
  withCredentials: true
});

// 刷新令牌请求使用独立实例，避免与主请求拦截器互相递归。
const refreshService = axios.create({
  baseURL: requestBaseURL,
  // 路由守卫会同步等待刷新结果：超时过长时后端重启窗口内整站黑屏挂起，收敛到 8 秒。
  timeout: 8000,
  headers: { "Content-Type": "application/json;charset=utf-8" },
  withCredentials: true
});

/** 获取用户状态仓库 */
function getUserStore() {
  return useUserStore(pinia);
}

/** 判断当前请求是否用于撤销会话。 */
function isLogoutRequest(config: InternalAxiosRequestConfig) {
  return config.url === SESSION_URL && config.method?.toLowerCase() === "delete";
}

/** 判断当前请求是否需要跳过认证头 */
function shouldSkipAuth(config: InternalAxiosRequestConfig) {
  if (config.headers.Authorization === "no-auth") return true;

  // 登录请求会显式声明 no-auth，登出请求则必须带访问令牌让服务端清理会话和刷新令牌。
  return !isLogoutRequest(config) && NO_AUTH_URL_SET.has(config.url ?? "");
}

/** 判断当前请求是否不应触发登录失效弹窗 */
function shouldSkipAuthExpiredPrompt(config?: InternalAxiosRequestConfig) {
  if (!config) return false;

  const requestUrl = config.url ?? "";
  return AUTH_EXPIRED_EXCLUDED_URL_SET.has(requestUrl);
}

/** 判断当前是否处于退出或认证失效过渡状态。 */
function isAuthTransitioning() {
  const userStore = getUserStore();
  return userStore.isLoggingOut || userStore.authInvalidated;
}

/** 判断响应是否要求用户先修改密码。 */
function isPasswordChangeRequired(data?: ErrorResponseData) {
  return data?.metadata?.[PASSWORD_CHANGE_REQUIRED_METADATA_KEY] === "true";
}

/** 判断最近是否已经处理过强制改密响应。 */
function isPasswordChangeRequiredPromptActive() {
  return passwordChangePromptUntil > Date.now();
}

/** 处理强制改密响应，避免并发请求重复提示并打开全局改密弹窗。 */
export function handlePasswordChangeRequired(message: string) {
  if (isPasswordChangeRequiredPromptActive()) return;
  passwordChangePromptUntil = Date.now() + 10 * 1000;
  passwordChangeState.required = true;
  passwordChangeState.message = message;
  persistPasswordChangeState();
}

/** 清理强制改密弹窗状态。 */
export function clearPasswordChangeRequired() {
  passwordChangeState.required = false;
  passwordChangeState.message = "";
  passwordChangePromptUntil = 0;
  persistPasswordChangeState();
}

/** 持久化或删除强制改密状态，兼容浏览器禁用本地存储的场景。 */
function persistPasswordChangeState() {
  if (typeof window === "undefined") return;

  try {
    if (passwordChangeState.required) {
      window.localStorage.setItem(PASSWORD_CHANGE_STATE_STORAGE_KEY, JSON.stringify({ message: passwordChangeState.message }));
    } else {
      window.localStorage.removeItem(PASSWORD_CHANGE_STATE_STORAGE_KEY);
    }
  } catch {
    // 本地存储不可用时仍保留当前页面内的响应式状态。
  }
}

/** 统一展示请求错误，合并并发请求产生的相同提示。 */
function showRequestError(message: string) {
  ElMessage.error({ message, grouping: true });
}

/** 读取访问令牌过期时间 */
function getTokenExpiresAt() {
  return getUserStore().tokenExpiresAt;
}

/** 判断浏览器是否存在非敏感的刷新令牌过期提示。 */
function hasRefreshCookieHint() {
  if (typeof document === "undefined") return false;
  const item = document.cookie.split(";").find(value => value.trim().startsWith(`${REFRESH_EXPIRY_COOKIE}=`));
  if (!item) return false;
  const expiresAt = Number(item.split("=")[1]);
  return Number.isFinite(expiresAt) && expiresAt * 1000 > Date.now();
}

/** 清除刷新令牌过期提示 Cookie，供会话吊销与刷新失败路径复用，避免守卫误判仍可静默刷新。 */
function clearRefreshExpiryCookie() {
  if (typeof document === "undefined") return;
  document.cookie = `${REFRESH_EXPIRY_COOKIE}=; Max-Age=0; path=/`;
}

/** 判断当前访问令牌是否仍在有效期内。 */
export function hasValidAccessToken() {
  const userStore = getUserStore();
  return Boolean(userStore.token.trim() && userStore.tokenExpiresAt > Date.now());
}

/** 读取最新可用访问令牌，必要时先串行刷新，供 axios、fetch 与 SSE 共用。 */
export async function getRequestAccessToken(): Promise<string> {
  const userStore = getUserStore();
  if (userStore.isLoggingOut) {
    return userStore.token.trim();
  }
  if (userStore.authInvalidated) {
    return "";
  }
  if (!userStore.token && hasRefreshCookieHint()) {
    await handleTokenRefresh();
  }

  const expiresAt = getTokenExpiresAt();
  const remainingTime = expiresAt - Date.now();
  if (expiresAt && remainingTime <= 5 * 60 * 1000) {
    await handleTokenRefresh();
  }

  return getUserStore().token.trim();
}

/** 尝试通过刷新令牌恢复访问令牌，供路由守卫进入页面前调用。 */
export async function ensureAccessToken() {
  const userStore = getUserStore();
  if (userStore.isLoggingOut || userStore.authInvalidated) {
    return false;
  }
  if (hasValidAccessToken()) {
    return true;
  }

  try {
    // 提示 Cookie 可能缺失，启动时由服务端验证实际的 HttpOnly 刷新凭据。
    await handleTokenRefresh();
    return hasValidAccessToken();
  } catch {
    return false;
  }
}

// 防止并发 401 重复弹出认证失效确认框。
let isHandlingAuthExpired = false;
let passwordChangePromptUntil = 0;

/** 统一处理认证失效：会话已不可用时直接清理本地凭据并回到登录页，避免用户停留在全 401 的空壳页面。 */
export function handleAuthExpired() {
  if (isHandlingAuthExpired) {
    return;
  }

  isHandlingAuthExpired = true;
  const userStore = getUserStore();
  const currentRoute = router.currentRoute.value;
  const redirect = currentRoute.path === LOGIN_URL ? undefined : currentRoute.fullPath;
  clearPasswordChangeRequired();
  clearRefreshExpiryCookie();
  userStore.clearAuthData();
  ElMessage.warning(t("core.auth.session_expired"));
  void router
    .replace({
      path: LOGIN_URL,
      query: redirect ? { redirect } : undefined
    })
    .finally(() => {
      isHandlingAuthExpired = false;
    });
}

// 请求拦截器
service.interceptors.request.use(
  async (config: InternalAxiosRequestConfig) => {
    const skipAuth = shouldSkipAuth(config);
    const loggingOut = isLogoutRequest(config);
    if (isAuthTransitioning() && !skipAuth && !loggingOut) {
      throw new axios.CanceledError();
    }

    const requestConfig: RetryableRequestConfig = config;
    requestConfig._authVersion ??= getUserStore().authVersion;
    requestConfig._adminAgreementRevision = adminAgreement.revision;
    if (loggingOut) {
      // 先等本页已发出的刷新落地，退出请求才能用最新访问令牌。
      await refreshPromise?.catch(() => undefined);
    }
    const accessToken = skipAuth ? "" : await getRequestAccessToken();
    if (!skipAuth && !loggingOut && (isAuthTransitioning() || requestConfig._authVersion !== getUserStore().authVersion)) {
      throw new axios.CanceledError();
    }
    Object.assign(config.headers, getLocaleRequestHeaders(), getLoginAgreementHeaders());
    Object.assign(config.headers, adminSessionHeaders);
    // 登录、验证码、刷新令牌接口不携带访问令牌，避免请求头污染。
    if (!skipAuth && accessToken) {
      config.headers.Authorization = accessToken;
    } else {
      delete config.headers.Authorization;
    }
    return config;
  },
  error => Promise.reject(error)
);

// 响应拦截器
service.interceptors.response.use(
  (response: AxiosResponse) => {
    // 如果响应是二进制流，则直接返回，用于下载文件、Excel 导出等
    if (response.config.responseType === "blob") {
      return response;
    }

    const responseData = response.data as ErrorResponseData;
    if (!hasStructuredErrorCode(responseData)) {
      return response.data;
    }

    const message = formatConflictMessage(
      resolveStructuredErrorMessage(responseData, key => t(key)),
      responseData,
      t
    );

    if (isPasswordChangeRequired(responseData)) {
      handlePasswordChangeRequired(message || t("common.message.system_error"));
    } else {
      showRequestError(message || t("common.message.system_error"));
    }
    return Promise.reject(new Error(message || t("common.message.system_error")));
  },
  async (error: AxiosError) => {
    if (axios.isCancel(error)) {
      return Promise.reject(error);
    }

    const status = error.response?.status;
    const data = error.response?.data as ErrorResponseData | undefined;
    const code = data?.code;
    const message = data
      ? formatConflictMessage(
          resolveStructuredErrorMessage(data, key => t(key)),
          data,
          t
        )
      : undefined;
    const displayMessage = resolveRequestErrorMessage(message || t("common.message.system_error"), t("common.message.request_error"));
    error.message = displayMessage;
    const requestConfig = error.config as RetryableRequestConfig | undefined;

    // 退出或认证失效后，页面中的在途请求返回 401 属于预期结果，不再重复刷新令牌、弹窗或提示错误。
    // 登录等公共认证接口不受此限制：用户在登录页主动提交失败时必须给出错误反馈（如用户名或密码错误）。
    if (isAuthTransitioning() && !shouldSkipAuthExpiredPrompt(requestConfig)) {
      return Promise.reject(error);
    }

    if ((status === 409 || status === 400) && requestConfig && await requiresAdminAgreement(data)) {
      if (requestConfig.url === AGREEMENT_CONFIRMATION_URL) return Promise.reject(error);
      if (!shouldSkipAuth(requestConfig) && !requestConfig._adminAgreementRetried) {
        requestConfig._adminAgreementRetried = true;
        if (requestConfig._authVersion !== getUserStore().authVersion || requestConfig.signal?.aborted ||
          !await waitForAdminAgreement(requestConfig._adminAgreementRevision)) {
          return Promise.reject(new axios.CanceledError());
        }
        return service(requestConfig);
      }
    }

    // 业务请求仅在 401 时尝试刷新并重放，公共认证接口的 401 继续展示后端业务错误。
    const isUnauthorized = status === 401 || code === 401;
    if (isUnauthorized && requestConfig && isLogoutRequest(requestConfig) && !requestConfig._authRetried && hasRefreshCookieHint()) {
      // 访问令牌过期或被其他标签页轮换时，继续撤销 Cookie 对应的会话。
      requestConfig._authRetried = true;
      try {
        await handleTokenRefresh(true);
        return service(requestConfig);
      } catch (refreshError) {
        if (isRefreshTokenUnauthorized(refreshError)) clearRefreshExpiryCookie();
      }
    }
    if (isUnauthorized && !shouldSkipAuthExpiredPrompt(requestConfig)) {
      const userStore = getUserStore();
      if (
        requestConfig &&
        !requestConfig._authRetried &&
        !userStore.isLoggingOut &&
        !userStore.authInvalidated &&
        hasRefreshCookieHint()
      ) {
        requestConfig._authRetried = true;
        try {
          await handleTokenRefresh();
          requestConfig.headers.Authorization = getUserStore().token.trim();
          return service(requestConfig);
        } catch (refreshError) {
          console.log("Token refresh failed:", refreshError);
        }
      }
      handleAuthExpired();
    } else if (isPasswordChangeRequired(data)) {
      handlePasswordChangeRequired(displayMessage);
    } else {
      showRequestError(displayMessage);
    }
    return Promise.reject(error);
  }
);

/** 等待管理端协议确认，期间退出或切换会话时取消业务操作。 */
export async function waitForAdminAgreement(requestRevision = adminAgreement.revision) {
  const authVersion = getUserStore().authVersion;
  if (isAuthTransitioning()) return false;
  return await adminAgreement.wait(requestRevision) && !isAuthTransitioning() && getUserStore().authVersion === authVersion;
}

/** 让采用原生 Fetch 的业务请求共享协议确认流程，并保留原始流式响应。 */
export async function fetchWithAdminAgreement(url: string, init: RequestInit): Promise<Response> {
  const authVersion = getUserStore().authVersion;
  const revision = adminAgreement.revision;
  const send = async () => {
    const token = await getRequestAccessToken();
    if (isAuthTransitioning() || getUserStore().authVersion !== authVersion) throw new axios.CanceledError();
    const headers = new Headers(init.headers);
    headers.set(REFRESH_TOKEN_TRANSPORT_HEADER, REFRESH_TOKEN_TRANSPORT_COOKIE);
    if (token) headers.set("Authorization", token);
    return fetch(url, { ...init, headers });
  };
  const response = await send();
  if (response.status !== 409 || !await requiresAdminAgreement(await response.clone().json().catch(() => undefined))) return response;
  if (init.signal?.aborted || authVersion !== getUserStore().authVersion || !await waitForAdminAgreement(revision)) {
    throw new axios.CanceledError();
  }
  return send();
}

/** 以请求体、响应体顺序提供带类型约束的 HTTP 请求函数。 */
function request<Request = unknown, Response = unknown>(config: AxiosRequestConfig<Request>): Promise<Response> {
  return service<Response, Response, Request>(config) as Promise<Response>;
}

export default request;

// 当前页面的并发请求共用一次刷新。
let refreshPromise: Promise<void> | undefined;

/** 判断刷新令牌是否已被服务端判定为失效。 */
function isRefreshTokenUnauthorized(error: unknown) {
  if (!axios.isAxiosError<ErrorResponseData>(error)) return false;

  const status = error.response?.status;
  const code = error.response?.data?.code;
  return status === 401 || code === 401;
}

/** 合并本页刷新，并在同源标签页间串行轮换 Cookie。 */
async function handleTokenRefresh(forLogout = false) {
  if (!refreshPromise) {
    const authVersion = getUserStore().authVersion;
    const refresh = async () => {
      const userStore = getUserStore();
      if (userStore.authInvalidated || userStore.authVersion !== authVersion || (userStore.isLoggingOut && !forLogout)) return;
      try {
        await refreshAccessToken();
      } catch (error) {
        if (isRefreshTokenUnauthorized(error) && !isAuthTransitioning() && getUserStore().authVersion === authVersion) {
          clearRefreshExpiryCookie();
          getUserStore().clearAuthData();
        }
        throw error;
      }
    };
    // shortcut: 不支持 Web Locks 的环境仅合并同页请求，待部署环境支持同源锁后可去掉回退。
    refreshPromise = (navigator.locks ? navigator.locks.request("kratos-admin:refresh-token", refresh) : refresh()).finally(() => {
      refreshPromise = undefined;
    });
  }
  await refreshPromise;
}

/** 调用刷新令牌接口并回写最新认证信息 */
async function refreshAccessToken() {
  const userStore = getUserStore();
  const authVersion = userStore.authVersion;

  const response = await refreshService.post(
    TOKEN_URL,
    {},
    {
      headers: {
        Authorization: "no-auth",
        [REFRESH_TOKEN_TRANSPORT_HEADER]: REFRESH_TOKEN_TRANSPORT_COOKIE,
        ...getLocaleRequestHeaders()
      }
    }
  );
  const data = response.data;
  if (userStore.authVersion !== authVersion || userStore.authInvalidated) {
    return;
  }
  userStore.updateTokenAuth(data.access_token, data.token_type ?? "", data.expires_in);
}

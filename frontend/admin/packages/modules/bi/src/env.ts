/**
 * BI 运行环境注入：主题跟随 + 数据集 resolver + 语言。
 * 缺省零配置：主题自动跟随 html.dark；static 数据集无需 resolver。
 */
import { computed, inject, provide, ref } from "vue";
import type { ComputedRef, InjectionKey } from "vue";
import { resolveTheme, watchDark } from "./bi-core";
import type { BiResolvedTheme } from "./bi-core";

export interface BiEnv {
  /** 宿主主题模式 getter（响应式）；缺省自动跟随 html.dark + 系统偏好 */
  themeMode?: () => "light" | "dark" | "auto";
}

const BI_ENV_KEY: InjectionKey<BiEnv> = Symbol("BI_ENV");

const DEFAULT_ENV: BiEnv = {};

/** 宿主应用向 BI 模块注入运行环境（主题模式等）。 */
export function provideBiEnv(env: BiEnv) {
  provide(BI_ENV_KEY, env);
}

/** 在 BI 模块内读取宿主注入的环境；未注入时返回零配置默认值。 */
export function useBiEnv(): BiEnv {
  return inject(BI_ENV_KEY, DEFAULT_ENV);
}

// ============ 主题：模块级单一响应式源 ============
const darkRef = ref(false);
let bound = false;

/** 确保全局暗色监听只绑定一次，后续组件复用同一响应式源。 */
function ensureDarkBinding() {
  if (bound || typeof document === "undefined") return;
  bound = true;
  watchDark(dark => {
    darkRef.value = dark;
  });
}

/**
 * 当前图表主题（编译期注入 option）。
 * env.themeMode 缺省时跟随 html.dark + 系统偏好；提供时经 computed 追踪其响应式依赖。
 */
export function useBiTheme(): ComputedRef<BiResolvedTheme> {
  const env = useBiEnv();
  ensureDarkBinding();
  return computed(() => {
    const fallback = darkRef.value ? "dark" : "light";
    if (!env.themeMode) return resolveTheme(fallback);
    const mode = env.themeMode();
    return resolveTheme(mode === "auto" ? fallback : mode);
  });
}

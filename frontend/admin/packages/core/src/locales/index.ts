/**
 * 管理端国际化运行时：合并 core 和业务模块语言包，并为 Vue I18n、组件和请求层提供统一入口。
 * 各语言 JSON 由对应模块定义文件导入，不能在 JSON 文件内添加注释。
 */
import dayjs from "dayjs";
import { computed, readonly, ref } from "vue";
import { createI18n } from "vue-i18n";
import type { AdminModule } from "@/modules";
import type { OptionLanguageResponse } from "@/rpc/base/v1/language";
import {
  DAYJS_LOCALE_MAP,
  DEFAULT_LOCALE as GENERATED_DEFAULT_LOCALE,
  SUPPORTED_LOCALES as GENERATED_SUPPORTED_LOCALES,
  type GeneratedLocale
} from "./generated";
import { runtimeMessage } from "../runtime-messages";

/** 管理端已打包的语言区域；运行时可切换列表由 base_language 接口决定。 */
export const SUPPORTED_LOCALES = GENERATED_SUPPORTED_LOCALES;
/** 管理端支持的语言区域类型。 */
export type SupportedLocale = GeneratedLocale;
/** 单个模块的扁平语言包。 */
export type LocaleMessages = Record<string, string>;
/** 翻译插值参数。 */
export type LocaleParams = Record<string, string | number>;

/** 运行时语言选项。 */
export interface LocaleOption {
  /** 标准语言代码。 */
  language_code: SupportedLocale;
  /** 本地语言名称。 */
  native_name: string;
}

/** 默认语言区域，取自生成配置。 */
export const DEFAULT_LOCALE: SupportedLocale = GENERATED_DEFAULT_LOCALE;
/** 语言偏好在 localStorage 的存储键。 */
export const LOCALE_STORAGE_KEY = "kratos-admin:locale";

const mutableLocale = ref<SupportedLocale>(DEFAULT_LOCALE);
const mutableLanguageOptions = ref<LocaleOption[]>([]);
const localeChangeHandlers = new Set<() => void | Promise<void>>();
const defaultLocaleMessages = new Map<SupportedLocale, LocaleMessages>();
const customLocaleMessages = new Map<SupportedLocale, LocaleMessages>();
// 语言包版本号：数据库自定义翻译热应用时递增，让缓存 t() 结果的 computed 依赖失效。
const localeMessagesVersion = ref(0);

/** 管理端 Vue I18n 实例。 */
export const adminI18n = createI18n({
  legacy: false,
  locale: DEFAULT_LOCALE,
  fallbackLocale: DEFAULT_LOCALE,
  messages: {},
  missingWarn: false,
  fallbackWarn: false
});

/** 规范化任意语言输入到管理端白名单。 */
export function normalizeLocale(value?: string): SupportedLocale {
  return parseSupportedLocale(value) ?? DEFAULT_LOCALE;
}

/** 将接口或系统语言代码解析为已打包的语言区域。 */
function parseSupportedLocale(value?: string): SupportedLocale | undefined {
  const normalized = String(value ?? "")
    .replace("_", "-")
    .toLowerCase();
  if (!normalized) return undefined;
  const alias = normalized.startsWith("zh-hk") || normalized.startsWith("zh-mo") ? "zh-tw" : normalized;
  const exact = SUPPORTED_LOCALES.find(locale => locale.toLowerCase() === alias);
  if (exact) return exact;
  const language = alias.split("-", 1)[0];
  return SUPPORTED_LOCALES.find(locale => locale.toLowerCase().split("-", 1)[0] === language);
}

/** 注册模块语言包并校验语言键、占位符和命名空间。 */
export function registerLocaleMessages(modules: AdminModule[]): void {
  const merged = new Map<SupportedLocale, LocaleMessages>(SUPPORTED_LOCALES.map(locale => [locale, {}]));

  modules.forEach(module => {
    if (!module.messages) return;
    const defaultMessages = module.messages[DEFAULT_LOCALE] ?? {};
    const expectedKeys = requiredLocaleKeys(defaultMessages);
    // 语言名称键按设计不参与跨语言一致性校验，但仍需注册，供语言下拉的本地名称回退读取。
    const languageLabelKeys = Object.keys(defaultMessages).filter(key => key.startsWith("common.language."));
    const registrationKeys = [...expectedKeys, ...languageLabelKeys];
    SUPPORTED_LOCALES.forEach(locale => {
      const messages = module.messages?.[locale];
      if (!messages) {
        warnLocaleIssue(`${module.name} 缺少 ${locale} 语言包，已回退到 ${DEFAULT_LOCALE}`);
      }
      const targetMessages = messages ?? {};
      const keys = requiredLocaleKeys(targetMessages);
      if (keys.join("\u0000") !== expectedKeys.join("\u0000")) {
        warnLocaleIssue(`${module.name} 的 ${locale} 语言包键集合不一致，缺失文案已回退到 ${DEFAULT_LOCALE}`);
      }

      const target = merged.get(locale) as LocaleMessages;
      registrationKeys.forEach(key => {
        let message = targetMessages[key] ?? defaultMessages[key];
        assertLocaleKeyNamespace(module.name, key);
        if (Object.prototype.hasOwnProperty.call(target, key)) {
          throw new Error(runtimeMessage("locale_duplicate", { locale, key }));
        }
        if (!hasMatchingLocalePlaceholders(module.name, key, message, defaultMessages[key] ?? "")) {
          message = defaultMessages[key] ?? "";
        }
        target[key] = message;
      });
    });
  });

  SUPPORTED_LOCALES.forEach(locale => {
    const messages = { ...(merged.get(locale) ?? {}) };
    defaultLocaleMessages.set(locale, messages);
    customLocaleMessages.set(locale, messages);
    adminI18n.global.setLocaleMessage(locale, messages);
  });
  localeMessagesVersion.value += 1;
}

/** 应用全部语言的数据库自定义翻译覆盖项。 */
export function applyCustomLocaleMessages(customs: Array<{ locale?: string; key?: string; value?: string }>): void {
  SUPPORTED_LOCALES.forEach(locale => {
    const messages = { ...(defaultLocaleMessages.get(locale) ?? {}) };
    customs.forEach(item => {
      if (!item.locale || normalizeLocale(item.locale) !== locale || !item.key || !item.value || !Object.prototype.hasOwnProperty.call(messages, item.key)) return;
      const sourceMessage = defaultLocaleMessages.get(DEFAULT_LOCALE)?.[item.key] ?? "";
      if (!hasMatchingLocalePlaceholders("custom", item.key, item.value, sourceMessage)) return;
      messages[item.key] = item.value;
    });
    customLocaleMessages.set(locale, messages);
    adminI18n.global.setLocaleMessage(locale, messages);
  });
  localeMessagesVersion.value += 1;
}

/** 初始化持久化语言偏好并同步日期库。 */
export function initializeLocale(): SupportedLocale {
  const stored = window.localStorage.getItem(LOCALE_STORAGE_KEY) ?? "";
  const preferred = stored || window.navigator.languages?.[0] || window.navigator.language;
  applyLocale(normalizeLocale(preferred));
  return mutableLocale.value;
}

/** 应用后端语言配置，并在当前语言不可用时回退到接口第一项。 */
export function applyLanguageConfig(response: OptionLanguageResponse): void {
  const options = response.languages.reduce<LocaleOption[]>((items, item) => {
    const languageCode = parseSupportedLocale(item.language_code);
    if (!languageCode || items.some(option => option.language_code === languageCode)) return items;
    items.push({
      language_code: languageCode,
      native_name: item.native_name || languageCode
    });
    return items;
  }, []);
  mutableLanguageOptions.value = options.length ? options : getFallbackLanguageOptions();
  const availableLocales = getSupportedLocales();
  if (!availableLocales.includes(mutableLocale.value)) {
    const fallback = availableLocales[0] ?? DEFAULT_LOCALE;
    applyLocale(fallback);
    // 当前语言被禁用时同步持久化并通知动态数据刷新，避免界面与偏好长期不一致。
    window.localStorage.setItem(LOCALE_STORAGE_KEY, fallback);
    for (const handler of localeChangeHandlers) {
      void Promise.resolve(handler()).catch(error => console.warn("[i18n] locale refresh failed", error));
    }
  }
}

/** 获取当前接口配置的语言选项。 */
export function getLanguageOptions(): LocaleOption[] {
  return mutableLanguageOptions.value.length ? mutableLanguageOptions.value : getFallbackLanguageOptions();
}

/** 获取当前可切换的语言区域。 */
export function getSupportedLocales(): SupportedLocale[] {
  return getLanguageOptions().map(item => item.language_code);
}

/** 获取当前规范语言区域。 */
export function getCurrentLocale(): SupportedLocale {
  return mutableLocale.value;
}

/** 获取非 Axios 请求统一使用的语言头。 */
export function getLocaleRequestHeaders(): Record<"Accept-Language", SupportedLocale> {
  return { "Accept-Language": getCurrentLocale() };
}

/** 切换语言并刷新动态本地化数据。 */
export async function setCurrentLocale(value: SupportedLocale): Promise<void> {
  const locale = normalizeLocale(value);
  if (!getSupportedLocales().includes(locale)) return;
  if (locale === mutableLocale.value) return;
  applyLocale(locale);
  window.localStorage.setItem(LOCALE_STORAGE_KEY, locale);
  for (const handler of localeChangeHandlers) await handler();
}

/** 注册语言切换后的动态数据刷新处理器。 */
export function registerLocaleChangeHandler(handler: () => void | Promise<void>): () => void {
  localeChangeHandlers.add(handler);
  return () => localeChangeHandlers.delete(handler);
}

/** 在非组件代码中翻译稳定语言键。 */
export function t(key: string, params: LocaleParams = {}): string {
  // 读取版本号建立响应式依赖，自定义翻译热应用后缓存文案的 computed 能自动重算。
  void localeMessagesVersion.value;
  return String(adminI18n.global.t(key, params));
}

/** 从指定语言包读取固定文案，供第三方组件配置和跨语言兼容判断使用。 */
export function getLocaleText(locale: SupportedLocale, key: string): string {
  const messages = adminI18n.global.getLocaleMessage(locale) as LocaleMessages;
  const fallbackMessages = adminI18n.global.getLocaleMessage(DEFAULT_LOCALE) as LocaleMessages;
  return messages[key] ?? fallbackMessages[key] ?? "";
}

/** 从代码语言包读取未应用数据库覆盖的默认文案。 */
export function getDefaultLocaleText(locale: SupportedLocale, key: string): string {
  return defaultLocaleMessages.get(locale)?.[key] ?? defaultLocaleMessages.get(DEFAULT_LOCALE)?.[key] ?? "";
}

/** 管理端响应式语言状态。 */
export function useLocaleStore() {
  return {
    locale: readonly(mutableLocale),
    localeIndex: computed(() => Math.max(0, getSupportedLocales().indexOf(mutableLocale.value))),
    languageOptions: computed(() => getLanguageOptions()),
    supportedLocales: computed(() => getSupportedLocales()),
    setLocale: setCurrentLocale,
    t
  };
}

/** 基于全部已打包语言构建兜底语言选项，接口未返回语言配置时使用。 */
function getFallbackLanguageOptions(): LocaleOption[] {
  return SUPPORTED_LOCALES.map(languageCode => {
    return {
      language_code: languageCode,
      native_name: fallbackNativeLanguageName(languageCode)
    };
  });
}

/** 从该语言自身的语言包读取本地语言名称，读取不到时回退为语言代码。 */
function fallbackNativeLanguageName(languageCode: SupportedLocale): string {
  return getLocaleText(languageCode, `common.language.${languageCode}`) || languageCode;
}

/** 应用语言：重放数据库自定义覆盖、切换 vue-i18n 与 dayjs，并同步 html lang。 */
function applyLocale(locale: SupportedLocale): void {
  adminI18n.global.setLocaleMessage(locale, { ...(customLocaleMessages.get(locale) ?? defaultLocaleMessages.get(locale) ?? {}) });
  mutableLocale.value = locale;
  adminI18n.global.locale.value = locale;
  const dayjsLocale = DAYJS_LOCALE_MAP[locale];
  if (dayjsLocale) dayjs.locale(dayjsLocale);
  document.documentElement.lang = locale;
}

/** 校验语言键归属：core 模块仅允许 common./core. 前缀，业务模块必须使用自身模块名前缀。 */
function assertLocaleKeyNamespace(moduleName: string, key: string): void {
  const valid =
    moduleName === "kratos-admin" ? key.startsWith("common.") || key.startsWith("core.") : key.startsWith(`${moduleName}.`);
  if (!valid) throw new Error(runtimeMessage("locale_namespace_invalid", { module: moduleName, key }));
}

/** 提取参与一致性校验的文案键集合。 */
function requiredLocaleKeys(messages: LocaleMessages): string[] {
  // 语言名称键（common.language.*）是各语言独有的本地名称，不要求跨语言键集合一致，故排除
  return Object.keys(messages)
    .filter(key => !key.startsWith("common.language."))
    .sort();
}

/**
 * 提取文案中的全部占位符。覆盖三种生态形态，规则与 scripts/sync_locales.py 保持一致：
 * Go 模板 {{.Field}}、printf 动词 %d/%s/%w、单花括号 {name}。
 * 先剥离 Go 模板与 printf，避免其内部被单花括号规则误判或重复计数。
 */
function extractLocalePlaceholders(value: string): string[] {
  const goTemplate = value.match(/\{\{\s*\.[A-Za-z0-9_]+\s*\}\}/g) ?? [];
  const withoutGoTemplate = value.replace(/\{\{\s*\.[A-Za-z0-9_]+\s*\}\}/g, "");
  const printf = withoutGoTemplate.match(/%[#0+\- ]*[0-9.]*[bcdoOxXUeEfFgGstvqwp]/g) ?? [];
  const withoutPrintf = withoutGoTemplate.replace(/%[#0+\- ]*[0-9.]*[bcdoOxXUeEfFgGstvqwp]/g, "");
  const simple = withoutPrintf.match(/\{[A-Za-z0-9_]+\}/g) ?? [];
  return [...goTemplate, ...printf, ...simple];
}

/** 校验翻译占位符集合与默认语言一致，不一致时告警并由调用方回退默认文案。 */
function hasMatchingLocalePlaceholders(moduleName: string, key: string, message: string, sourceMessage: string): boolean {
  const placeholders = (value: string) => extractLocalePlaceholders(value).sort();
  // 排序后用不可见分隔符拼接比较，保证占位符顺序无关
  if (placeholders(message).join("\u0000") !== placeholders(sourceMessage).join("\u0000")) {
    warnLocaleIssue(`${moduleName} 的 ${key} 占位符集合不一致，已回退到 ${DEFAULT_LOCALE}`);
    return false;
  }
  return true;
}

/** 记录语言包问题但不阻断应用启动。 */
function warnLocaleIssue(message: string): void {
  console.warn(`[i18n] ${message}`);
}

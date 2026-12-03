import { getEnabledBaseLanguages } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_language";

/** DynamicI18nValue 动态资源单语言翻译编辑状态。 */
export interface DynamicI18nValue {
  /** 语言代码。 */
  locale: string;
  text: string;
  /** 保存前用于区分未编辑和主动清空。 */
  originalText?: string;
  id: number;
}

/** DynamicI18nRecord 描述三类动态资源翻译共有字段。 */
export interface DynamicI18nRecord extends Omit<DynamicI18nValue, "text" | "originalText"> {
  target_key: string;
  target_id: number;
  name: string;
}

/** DynamicLanguageOption 动态翻译编辑器显示的语言选项。 */
export interface DynamicLanguageOption {
  /** 语言代码。 */
  value: string;
  /** 语言显示名称。 */
  label: string;
}

/** 返回语言管理中启用且非主语言的翻译语言选项。 */
export function getEditableLanguageOptions(): DynamicLanguageOption[] {
  return getEnabledBaseLanguages()
    .filter(item => !item.is_primary)
    .map(item => ({ value: item.language_code, label: item.native_name || item.language_name || item.language_code }));
}

/** 返回语言管理中的语言显示名称。 */
export function getLanguageLabel(locale: string): string {
  const language = getEnabledBaseLanguages().find(item => item.language_code === locale);
  return language?.native_name || language?.language_name || locale;
}

/** normalizeDynamicI18ns 将后端翻译记录补齐为全部非主语言编辑状态。 */
export function normalizeDynamicI18ns(
  records: DynamicI18nRecord[] | undefined,
  locales: string[] = getEditableLanguageOptions().map(item => item.value)
): DynamicI18nValue[] {
  const available = new Set([...locales, ...(records?.map(item => item.locale) ?? [])]);
  return Array.from(available, locale => {
    const record = records?.find(item => item.locale === locale);
    return {
      id: record?.id ?? 0,
      locale,
      text: record?.name ?? "",
      originalText: record?.name ?? ""
    };
  });
}

/** 仅提交改动的启用语言，保留显式清空的译文。 */
export function serializeDynamicI18ns(
  values: DynamicI18nValue[],
  targetKey: string,
  targetId: number
): DynamicI18nRecord[] {
  const enabled = new Set(getEditableLanguageOptions().map(item => item.value));
  return values
    .filter(item => enabled.has(item.locale) && item.text !== (item.originalText ?? ""))
    .map(item => ({ id: item.id, target_key: targetKey, target_id: targetId, locale: item.locale, name: item.text }));
}

/** 按当前界面语言显示译文，未翻译时始终使用主语言源文。 */
export function resolveDynamicI18nText(source: string, records: DynamicI18nRecord[] | undefined, locale: string): string {
  return records?.find(item => item.locale === locale)?.name || source;
}

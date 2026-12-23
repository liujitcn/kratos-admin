import { defineStore } from "pinia";
import { defConfigService } from "@/api/base/v1/config";
import { BaseConfigSite } from "@/rpc/base/v1/config";
import type { LoginCaptchaConfig, SiteConfigState, SiteDisplayConfig } from "@/stores/interface";
import defaultLogoUrl from "@/assets/images/logo.svg";
import defaultBackgroundUrl from "@/assets/images/login_left.png";
import { applyCustomLocaleMessages } from "@/locales";
import { multiTenantEnabled } from "@/runtimeConfig";

const CAPTCHA_TYPE_KEY = "captchaType";
const ENABLE_MULTI_TENANT_KEY = "enableMultiTenant";
const I18N_DRAFT_ENABLED_KEY = "i18n.draft.enabled";
const AI_ASSISTANT_PATH_KEY = "aiWorkbenchMode";

const DEFAULT_SITE_DISPLAY_CONFIG: SiteDisplayConfig = {
  sysName: import.meta.env.VITE_GLOB_APP_TITLE,
  icp: "",
  copyright: "2026 © Admin",
  watermark: "Admin",
  adminLogo: defaultLogoUrl,
  background: defaultBackgroundUrl
};

const DEFAULT_LOGIN_CAPTCHA_CONFIG: LoginCaptchaConfig = {
  type: "digit"
};

/**
 * 合并站点展示配置，忽略空字符串配置，避免后端返回空值覆盖默认值。
 */
function mergeSiteDisplayConfig(
  currentDisplayConfig: SiteDisplayConfig,
  nextDisplayConfig: Partial<SiteDisplayConfig>
): SiteDisplayConfig {
  const mergedDisplayConfig = { ...currentDisplayConfig };

  Object.entries(nextDisplayConfig).forEach(([key, value]) => {
    if (typeof value !== "string") return;
    if (!value.trim()) return;
    mergedDisplayConfig[key as keyof SiteDisplayConfig] = value;
  });

  return mergedDisplayConfig;
}

/**
 * 将服务端配置项转换为站点展示配置字段。
 */
function normalizeSiteDisplayConfig(configMap: Record<string, string>) {
  return {
    sysName: configMap.sysName,
    icp: configMap.icp,
    copyright: configMap.copyright,
    watermark: configMap.watermark,
    adminLogo: configMap.adminLogo,
    background: configMap.background
  } satisfies Partial<SiteDisplayConfig>;
}

/**
 * 将服务端配置项转换为登录验证码配置字段。
 */
function normalizeLoginCaptchaConfig(configMap: Record<string, string>) {
  return {
    type: configMap[CAPTCHA_TYPE_KEY]
  } satisfies Partial<LoginCaptchaConfig>;
}

/**
 * 将公共配置列表转换为便于读取的键值映射。
 */
function buildConfigMap(configs: Array<{ key?: string; value?: string }>) {
  const configMap: Record<string, string> = {};
  configs.forEach(configItem => {
    if (!configItem.key) return;
    configMap[configItem.key] = configItem.value ?? "";
  });
  return configMap;
}

export const useConfigStore = defineStore("admin-config", {
  state: (): SiteConfigState => ({
    version: "",
    serviceProtocol: "",
    privacyProtocol: "",
    agreementVersion: "",
    display: { ...DEFAULT_SITE_DISPLAY_CONFIG },
    captcha: { ...DEFAULT_LOGIN_CAPTCHA_CONFIG },
    enableMultiTenant: true,
    i18nDraftEnabled: false,
    aiEnabled: false,
    aiAssistantPath: ""
  }),
  getters: {},
  actions: {
    /**
     * 设置站点展示配置。
     */
    setDisplayConfig(nextDisplayConfig: Partial<SiteDisplayConfig>) {
      this.display = mergeSiteDisplayConfig(this.display, nextDisplayConfig);
    },
    /**
     * 设置登录验证码配置。
     */
    setLoginCaptchaConfig(nextCaptchaConfig: Partial<LoginCaptchaConfig>) {
      this.captcha = {
        ...this.captcha,
        ...Object.fromEntries(Object.entries(nextCaptchaConfig).filter(([, value]) => typeof value === "string" && value))
      };
    },
    /**
     * 重置为默认站点展示配置。
     */
    resetDisplayConfig() {
      this.display = { ...DEFAULT_SITE_DISPLAY_CONFIG };
      this.captcha = { ...DEFAULT_LOGIN_CAPTCHA_CONFIG };
      this.enableMultiTenant = true;
      multiTenantEnabled.value = true;
      this.i18nDraftEnabled = false;
      // 避免登出或切换租户后沿用上一租户的 AI 菜单显隐状态。
      this.aiEnabled = false;
      this.aiAssistantPath = "";
    },
    /**
     * 加载管理端站点配置，并以服务端返回值覆盖本地默认值。
     */
    async loadDisplayConfig() {
      const configResponse = await defConfigService.GetConfig({
        site: BaseConfigSite.BASE_CONFIG_SITE_ADMIN
      });
      const configMap = buildConfigMap(configResponse.configs ?? []);
      this.version = configMap.version ?? "";
      this.serviceProtocol = configMap.serviceProtocol ?? "";
      this.privacyProtocol = configMap.privacyProtocol ?? "";
      this.agreementVersion = configMap.agreementVersion ?? "";

      this.setDisplayConfig(normalizeSiteDisplayConfig(configMap));
      this.setLoginCaptchaConfig(normalizeLoginCaptchaConfig(configMap));
      this.enableMultiTenant = !["false", "0"].includes((configMap[ENABLE_MULTI_TENANT_KEY] ?? "true").toLowerCase());
      multiTenantEnabled.value = this.enableMultiTenant;
      this.i18nDraftEnabled = configMap[I18N_DRAFT_ENABLED_KEY] === "true";
      this.aiEnabled = configResponse.ai_enabled === true;
      this.aiAssistantPath = configMap[AI_ASSISTANT_PATH_KEY] ?? "";
      return this.display;
    },
    /**
     * 登录成功后加载当前租户的自定义国际化覆盖项。
     */
    async loadI18nCustom() {
      const response = await defConfigService.GetI18nCustom({
        site: BaseConfigSite.BASE_CONFIG_SITE_ADMIN
      });
      applyCustomLocaleMessages(response.items ?? []);
    },
    /**
     * 清空租户自定义翻译并恢复本地默认文案。
     */
    resetI18nCustom() {
      applyCustomLocaleMessages([]);
    }
  }
});

/** 刷新当前管理端语言和站点运行配置。 */
export async function refreshAdminRuntimeConfig(): Promise<void> {
  const configStore = useConfigStore();
  await Promise.all([configStore.loadDisplayConfig(), configStore.loadI18nCustom()]);
}

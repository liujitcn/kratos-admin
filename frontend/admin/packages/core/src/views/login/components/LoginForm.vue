<template>
  <el-form ref="loginFormRef" :model="loginForm" :rules="loginRules" size="large" :validate-on-rule-change="false">
    <el-form-item v-if="configStore.enableMultiTenant" prop="tenant_code">
      <el-input v-model="loginForm.tenant_code" :placeholder="t('core.login.tenant_code')">
        <template #prefix>
          <el-icon class="el-input__icon">
            <office-building />
          </el-icon>
        </template>
      </el-input>
    </el-form-item>
    <el-form-item prop="user_name">
      <el-input v-model="loginForm.user_name" :placeholder="t('core.login.user_name')"
        autocomplete="username" :maxlength="50">
        <template #prefix>
          <el-icon class="el-input__icon">
            <user />
          </el-icon>
        </template>
      </el-input>
    </el-form-item>
    <el-form-item prop="password">
      <el-input
        v-model="loginForm.password"
        type="password"
        :placeholder="t('core.login.password')"
        show-password
        autocomplete="new-password"
      >
        <template #prefix>
          <el-icon class="el-input__icon">
            <lock />
          </el-icon>
        </template>
      </el-input>
    </el-form-item>
    <el-form-item v-if="!isBehaviorCaptcha" prop="captcha_code">
      <div class="captcha-row">
        <el-input
          v-model="loginForm.captcha_code"
          :placeholder="t('core.login.captcha')"
          @keyup.enter="handleLogin(loginFormRef)"
        >
          <template #prefix>
            <el-icon class="el-input__icon">
              <Key />
            </el-icon>
          </template>
        </el-input>
        <el-image
          v-if="captcha_base64"
          class="captcha-image"
          :style="{ width: captchaImageWidth }"
          :src="captcha_base64"
          :alt="t('core.login.captcha_alt')"
          fit="contain"
          @load="handleCaptchaImageLoad"
          @click="getCaptcha"
        />
      </div>
    </el-form-item>
  </el-form>
  <div class="login-agreement">
    <el-checkbox v-model="agreementAccepted">{{ t("core.login.agreement_accept") }}</el-checkbox>
    <span class="login-agreement-links">
      <el-link type="primary" @click="openAgreement('service')">{{ t("core.login.service_protocol") }}</el-link>
      <span>{{ t("core.login.agreement_and") }}</span>
      <el-link type="primary" @click="openAgreement('privacy')">{{ t("core.login.privacy_protocol") }}</el-link>
    </span>
  </div>
  <ProDrawer v-model="agreementDialog.visible" :title="agreementDialog.title" size="760px" append-to-body>
    <RichTextPreview :model-value="agreementDialog.content" />
    <template #footer>
      <el-button type="primary" @click="agreementDialog.visible = false">{{ t("common.action.confirm") }}</el-button>
    </template>
  </ProDrawer>
  <div class="login-btn">
    <el-button round size="large" @click="resetForm(loginFormRef)">
      <el-icon><CircleClose /></el-icon>
      {{ t("common.action.reset") }}
    </el-button>
    <el-button round size="large" type="primary" :loading="loading || oauthTicketLoading" @click="handleLogin(loginFormRef)">
      <el-icon><UserFilled /></el-icon>
      {{ t("common.action.login") }}
    </el-button>
  </div>
  <div v-if="oauthProviders.length" class="oauth-login">
    <div class="oauth-divider">
      <span>{{ t("core.login.other_methods") }}</span>
    </div>
    <div class="oauth-provider-list">
      <el-tooltip
        v-for="provider in oauthProviders"
        :key="provider.provider"
        :content="provider.nameKey.includes('.') ? t(provider.nameKey) : provider.nameKey"
        placement="top"
        :trigger="['hover', 'focus']"
      >
        <el-button
          class="admin-custom-button oauth-provider-button"
          native-type="button"
          :aria-label="provider.nameKey.includes('.') ? t(provider.nameKey) : provider.nameKey"
          :title="provider.nameKey.includes('.') ? t(provider.nameKey) : provider.nameKey"
          :disabled="oauthTicketLoading || oauthLoadingProvider === provider.provider"
          @click="handleOauthLogin(provider)"
        >
          <component :is="getOauthProviderIcon(provider)" />
        </el-button>
      </el-tooltip>
    </div>
  </div>
  <ProDialog
    v-model="behaviorDialogVisible"
    width="364px"
    :style="loginDialogStyle"
    :show-close="false"
    :show-footer="false"
    append-to-body
    class="login-verification-dialog behavior-captcha-dialog"
  >
    <div v-loading="behaviorLoading" class="behavior-captcha-body">
      <GoCaptchaSlide
        v-if="currentCaptchaType === 'slide'"
        :key="loginForm.captcha_id"
        :config="slideCaptchaConfig"
        :data="behaviorCaptchaData"
        :events="slideCaptchaEvents"
      />
      <GoCaptchaClick
        v-else-if="currentCaptchaType === 'click'"
        :key="loginForm.captcha_id"
        :config="clickCaptchaConfig"
        :data="behaviorCaptchaData"
        :events="clickCaptchaEvents"
      />
      <GoCaptchaRotate
        v-else-if="currentCaptchaType === 'rotate'"
        :key="loginForm.captcha_id"
        :config="rotateCaptchaConfig"
        :data="behaviorCaptchaData"
        :events="rotateCaptchaEvents"
      />
    </div>
  </ProDialog>
  <ProDialog
    v-model="mfaDialogVisible"
    :title="t('core.login.mfa_title')"
    width="364px"
    :style="loginDialogStyle"
    class="login-verification-dialog"
    append-to-body
    :close-on-click-modal="false"
  >
    <ProForm
      ref="mfaLoginFormRef"
      :model="mfaLoginForm"
      :fields="mfaLoginFormFields"
      :rules="mfaLoginFormRules"
      size="default"
      label-width="auto"
      @keyup.enter.prevent="verifyMfaLogin"
    />
    <el-checkbox v-if="mfaRememberDays > 0" v-model="rememberMfaDevice">
      {{ t("core.login.mfa_remember_device", { days: mfaRememberDays }) }}
    </el-checkbox>
    <template #footer>
      <el-button @click="mfaDialogVisible = false">{{ t("common.action.cancel") }}</el-button>
      <el-button type="primary" :loading="mfaLoading" @click="verifyMfaLogin">
        {{ mfaMethod === "webauthn" ? t("core.login.mfa_webauthn_action") : t("common.action.confirm") }}
      </el-button>
    </template>
  </ProDialog>
  <ProDialog
    v-model="mfaSetupDialogVisible"
    :title="t('core.login.mfa_setup_title')"
    width="520px"
    :style="loginDialogStyle"
    class="login-verification-dialog"
    append-to-body
    :close-on-click-modal="false"
  >
    <template v-if="mfaSetupMethod !== 'webauthn'">
      <MfaSetupPanel :uri="mfaSetupUri" />
      <ProForm
        ref="mfaSetupFormRef"
        :model="mfaSetupForm"
        :fields="mfaSetupFormFields"
        :rules="mfaSetupFormRules"
        size="default"
        label-width="auto"
        @keyup.enter.prevent="confirmMfaSetup"
      />
    </template>
    <template #footer>
      <el-button :disabled="mfaLoading" @click="mfaSetupDialogVisible = false">{{ t("common.action.cancel") }}</el-button>
      <el-button type="primary" :loading="mfaLoading" @click="confirmMfaSetup">
        {{ mfaSetupMethod === "webauthn" ? t("core.login.mfa_webauthn_action") : t("common.action.confirm") }}
      </el-button>
    </template>
  </ProDialog>
  <MfaRecoveryCodesDialog
    v-model="recoveryCodesDialogVisible"
    :codes="recoveryCodes"
    :style="loginDialogStyle"
    class="login-verification-dialog"
    append-to-body
    @confirm="finishMfaEnrollment"
  />
</template>

<script setup lang="ts">
import { computed, ref, reactive, onMounted, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useElementBounding } from "@vueuse/core";
import { HOME_URL } from "@/config";
import { getTimeState } from "@/utils";
import { defLoginService } from "@/api/base/v1/login";
import { defMfaService } from "@/api/base/v1/mfa";
import { defOauthService } from "@/api/base/v1/oauth";
import { createWebAuthnCredential, getWebAuthnAssertion } from "@/security";
import RichTextPreview from "@/components/RichTextPreview/index.vue";
import { acceptLoginAgreement, clearLoginAgreement, getLoginAgreementHeaders } from "@/utils/loginAgreement";
import ProDialog from "@/components/Dialog/ProDialog.vue";
import ProDrawer from "@/components/Dialog/ProDrawer.vue";
import ProForm from "@/components/ProForm/index.vue";
import MfaSetupPanel from "@/components/Mfa/MfaSetupPanel.vue";
import MfaRecoveryCodesDialog from "@/components/Mfa/MfaRecoveryCodesDialog.vue";
import type { ProFormField, ProFormInstance } from "@/components/ProForm/interface";
import { LoginStatus, type LoginRequest, type LoginResponse } from "@/rpc/base/v1/login";
import type { OauthProvider } from "@/rpc/base/v1/oauth";
import { getOauthProviderIcon, withOauthProviderDisplay, type OauthProviderDisplay } from "@/utils/oauthProvider";
import { useUserStore } from "@/stores/modules/user";
import { useDictStore } from "@/stores/modules/dict";
import { useTabsStore } from "@/stores/modules/tabs";
import { useKeepAliveStore } from "@/stores/modules/keepAlive";
import { initDynamicRouter } from "@/routers/modules/dynamicRouter";
import { isUnmatchedRoute, navigateTo, resolveFrontendRouteURL } from "@/utils/router";
import type { ElForm, FormRules } from "element-plus";
import { encryptPassword } from "@/utils/secretCrypto";
import { useConfigStore } from "@/stores/modules/config";
import { Click as GoCaptchaClick, Rotate as GoCaptchaRotate, Slide as GoCaptchaSlide } from "go-captcha-vue";
import "go-captcha-vue/dist/style.css";
import { useLocaleStore } from "@/locales";
import { clearPasswordChangeRequired, handlePasswordChangeRequired } from "@/utils/request";

/** 登录表单属性，验证弹窗以外层登录卡片的中心定位。 */
interface LoginFormProps {
  dialogAnchor?: HTMLElement;
}

const props = defineProps<LoginFormProps>();
const dialogAnchorBounds = useElementBounding(() => props.dialogAnchor);
const loginDialogStyle = computed(() => ({
  "--login-dialog-center-x": `${dialogAnchorBounds.left.value + dialogAnchorBounds.width.value / 2}px`,
  "--login-dialog-center-y": `${dialogAnchorBounds.top.value + dialogAnchorBounds.height.value / 2}px`,
  "--login-dialog-anchor-width": `${dialogAnchorBounds.width.value}px`
}));

const router = useRouter();
const route = useRoute();
const userStore = useUserStore();
const configStore = useConfigStore();
const agreementAccepted = ref(false);
const agreementDialog = reactive({ visible: false, title: "", content: "" });

/** 展示服务端协议正文，复用已有富文本安全预览。 */
function openAgreement(kind: "service" | "privacy") {
  agreementDialog.title = t(kind === "service" ? "core.login.service_protocol" : "core.login.privacy_protocol");
  agreementDialog.content = kind === "service" ? configStore.serviceProtocol : configStore.privacyProtocol;
  agreementDialog.visible = true;
}

/** 只接受本次用户主动勾选，摘要随 OAuth 和 MFA 流程携带到认证审计。 */
function confirmAgreement() {
  if (!agreementAccepted.value || !configStore.agreementVersion) {
    ElMessage.warning(t("core.login.agreement_required"));
    return false;
  }
  acceptLoginAgreement(configStore.agreementVersion);
  return true;
}

const dictStore = useDictStore();
const tabsStore = useTabsStore();
const keepAliveStore = useKeepAliveStore();
const { t } = useLocaleStore();

/** 登录表单实例类型。 */
type FormInstance = InstanceType<typeof ElForm>;
const loginFormRef = ref<FormInstance>();
const captcha_base64 = ref("");
const defaultCaptchaImageWidth = 96;
const captchaImageWidth = ref(`${defaultCaptchaImageWidth}px`);
const behaviorDialogVisible = ref(false);
const behaviorLoading = ref(false);
const loginRules = computed(() => ({
  ...(configStore.enableMultiTenant
    ? { tenant_code: [{ required: true, message: t("core.login.tenant_code"), trigger: "blur" }] }
    : {}),
  user_name: [{ required: true, message: t("core.login.user_name"), trigger: "blur" }],
  password: [{ required: true, message: t("core.login.password"), trigger: "blur" }],
  captcha_code: [{ required: true, message: t("core.login.captcha"), trigger: "blur" }]
}));

const loading = ref(false);
const oauthLoadingProvider = ref("");
const oauthTicketLoading = ref(false);
const mfaDialogVisible = ref(false);
const mfaLoading = ref(false);
const mfaChallengeId = ref("");
const mfaLoginFormRef = ref<ProFormInstance>();
const mfaLoginForm = reactive({ code: "", recoveryCode: "" });
const mfaMethod = ref("totp");
const mfaRememberDays = ref(0);
const rememberMfaDevice = ref(false);
const mfaWebAuthnOptionsJson = ref("");
const mfaSetupDialogVisible = ref(false);
const mfaSetupTicket = ref("");
const mfaSetupUri = ref("");
const mfaSetupFormRef = ref<ProFormInstance>();
const mfaSetupForm = reactive({ code: "" });
const recoveryCodesDialogVisible = ref(false);
const recoveryCodes = ref<string[]>([]);
const mfaSetupMethod = ref("totp");
const mfaSetupWebAuthnOptionsJson = ref("");

/** 登录阶段 MFA 输入字段，验证码和恢复码至少填写其一。 */
const mfaLoginFormFields = computed<ProFormField[]>(() => {
  const recoveryCodeField: ProFormField = {
    prop: "recoveryCode",
    label: t("core.login.mfa_recovery_code"),
    component: "input",
    props: {
      autocomplete: "one-time-code",
      placeholder: t("core.login.mfa_recovery_code")
    }
  };
  if (mfaMethod.value === "webauthn") return [recoveryCodeField];
  return [
    {
      prop: "code",
      label: t("core.login.mfa_code"),
      component: "input",
      props: {
        autocomplete: "one-time-code",
        inputmode: "numeric",
        maxlength: 8,
        placeholder: t("core.login.mfa_code")
      }
    },
    recoveryCodeField
  ];
});

const mfaLoginFormRules = computed<FormRules>(() => {
  if (mfaMethod.value === "webauthn") return {};
  const factorRule = {
    validator: (_rule: unknown, value: string, callback: (error?: Error) => void) => {
      if (value || mfaLoginForm.code || mfaLoginForm.recoveryCode) {
        callback();
        return;
      }
      callback(new Error(t("core.login.mfa_code")));
    },
    trigger: "blur"
  };
  return { code: [factorRule], recoveryCode: [factorRule] };
});

/** 强制绑定 MFA 的 TOTP 输入字段。 */
const mfaSetupFormFields = computed<ProFormField[]>(() => [
  {
    prop: "code",
    label: t("core.login.mfa_code"),
    component: "input",
    props: {
      autocomplete: "one-time-code",
      inputmode: "numeric",
      maxlength: 8,
      placeholder: t("core.login.mfa_code")
    }
  }
]);

const mfaSetupFormRules = computed<FormRules>(() => ({
  code: [{ required: true, message: t("core.login.mfa_code"), trigger: "blur" }]
}));

/** 登录页三方登录展示项。 */
type LoginOauthProvider = OauthProvider & OauthProviderDisplay;

const oauthProviders = ref<LoginOauthProvider[]>([]);

/** 登录表单状态。 */
interface LoginFormState {
  /** 租户编码。 */
  tenant_code: string;
  /** 用户名。 */
  user_name: string;
  /** 密码。 */
  password: string;
  /** 验证码。 */
  captcha_code: string;
  /** 验证码 ID。 */
  captcha_id: string;
}

const loginForm = reactive<LoginFormState>({
  tenant_code: "",
  user_name: "",
  password: "",
  captcha_code: "",
  captcha_id: ""
});

/** 行为验证码类型集合。 */
const behaviorCaptchaTypeSet = new Set(["slide", "click", "rotate"]);

/** 行为验证码服务端返回的图片载荷。 */
interface BehaviorCaptchaPayload {
  type?: string;
  image: string;
  thumb: string;
  width?: number;
  height?: number;
  thumbX?: number;
  thumbY?: number;
  thumbWidth?: number;
  thumbHeight?: number;
  thumbSize?: number;
}

/** 行为验证码组件使用的坐标点。 */
interface CaptchaPoint {
  x: number;
  y: number;
}

/** 点击验证码组件提交的坐标点。 */
interface ClickCaptchaPoint extends CaptchaPoint {
  key?: number;
  index?: number;
}

/** 行为验证码组件数据。 */
interface BehaviorCaptchaData {
  image: string;
  thumb: string;
  thumbX?: number;
  thumbY?: number;
  thumbWidth?: number;
  thumbHeight?: number;
  thumbSize?: number;
  angle?: number;
}

const behaviorCaptchaData = reactive<BehaviorCaptchaData>({
  image: "",
  thumb: ""
});
const configuredCaptchaType = computed(() => configStore.captcha.type || "digit");
const currentCaptchaType = ref(configuredCaptchaType.value);
const isBehaviorCaptcha = computed(() => behaviorCaptchaTypeSet.has(currentCaptchaType.value));
const behaviorCaptchaDisplayWidth = 340;
const rotateCaptchaDisplaySize = 300;
const behaviorCaptchaSource = reactive({
  width: 300,
  height: 220,
  thumbWidth: 60,
  thumbHeight: 60,
  thumbSize: 150
});
const behaviorCaptchaDisplayHeight = computed(() =>
  Math.round((behaviorCaptchaSource.height * behaviorCaptchaDisplayWidth) / behaviorCaptchaSource.width)
);
const behaviorCaptchaScaleX = computed(() => behaviorCaptchaDisplayWidth / behaviorCaptchaSource.width);
const behaviorCaptchaScaleY = computed(() => behaviorCaptchaDisplayHeight.value / behaviorCaptchaSource.height);
const rotateCaptchaScale = computed(() => rotateCaptchaDisplaySize / behaviorCaptchaSource.width);

/** 将服务端原始 X 坐标换算为前端展示坐标。 */
const toDisplayCaptchaX = (value: number) => Math.round(value * behaviorCaptchaScaleX.value);

/** 将服务端原始 Y 坐标换算为前端展示坐标。 */
const toDisplayCaptchaY = (value: number) => Math.round(value * behaviorCaptchaScaleY.value);

/** 将服务端原始旋转内圈尺寸换算为前端展示尺寸。 */
const toDisplayRotateSize = (value: number) => Math.round(value * rotateCaptchaScale.value);

/** 将前端展示 X 坐标换算回服务端原始坐标。 */
const toOriginalCaptchaX = (value: number) =>
  Math.min(behaviorCaptchaSource.width, Math.max(0, Math.round(value / behaviorCaptchaScaleX.value)));

/** 将前端展示 Y 坐标换算回服务端原始坐标。 */
const toOriginalCaptchaY = (value: number) =>
  Math.min(behaviorCaptchaSource.height, Math.max(0, Math.round(value / behaviorCaptchaScaleY.value)));
const slideCaptchaConfig = computed(() => ({
  width: behaviorCaptchaDisplayWidth,
  height: behaviorCaptchaDisplayHeight.value,
  thumbWidth: toDisplayCaptchaX(behaviorCaptchaSource.thumbWidth),
  thumbHeight: toDisplayCaptchaY(behaviorCaptchaSource.thumbHeight),
  showTheme: false,
  verticalPadding: 0,
  horizontalPadding: 0,
  iconSize: 20,
  title: t("core.login.behavior_puzzle")
}));
const clickCaptchaConfig = computed(() => ({
  width: behaviorCaptchaDisplayWidth,
  height: behaviorCaptchaDisplayHeight.value,
  thumbWidth: toDisplayCaptchaX(behaviorCaptchaSource.thumbWidth),
  thumbHeight: toDisplayCaptchaY(behaviorCaptchaSource.thumbHeight),
  showTheme: false,
  verticalPadding: 0,
  horizontalPadding: 0,
  buttonText: t("core.login.behavior_confirm"),
  iconSize: 20,
  dotSize: 20,
  title: t("core.login.behavior_click")
}));
const rotateCaptchaConfig = computed(() => ({
  width: behaviorCaptchaDisplayWidth,
  height: rotateCaptchaDisplaySize,
  size: rotateCaptchaDisplaySize,
  showTheme: false,
  verticalPadding: 0,
  horizontalPadding: 0,
  iconSize: 20,
  title: t("core.login.behavior_rotate")
}));
const slideCaptchaEvents = {
  refresh: () => getCaptcha(),
  close: () => closeBehaviorCaptcha(),
  confirm: (point: CaptchaPoint, reset: () => void) => verifyBehaviorCaptcha(String(toOriginalCaptchaX(point.x)), reset)
};
const clickCaptchaEvents = {
  refresh: () => getCaptcha(),
  close: () => closeBehaviorCaptcha(),
  confirm: (dots: ClickCaptchaPoint[], reset: () => void) =>
    verifyBehaviorCaptcha(
      JSON.stringify(dots.map(dot => ({ x: toOriginalCaptchaX(dot.x), y: toOriginalCaptchaY(dot.y) }))),
      reset
    )
};
const rotateCaptchaEvents = {
  refresh: () => getCaptcha(),
  close: () => closeBehaviorCaptcha(),
  confirm: (angle: number, reset: () => void) => verifyBehaviorCaptcha(String(Math.round(angle)), reset)
};

/** 获取登录后的首个可访问路由 */
const getFirstAccessibleRoutePath = () => {
  // 首页仅在真正完成动态路由注册后才视为可达，避免把全局 404 占位路由误判为首页已加载。
  if (!isUnmatchedRoute(router, HOME_URL)) return HOME_URL;

  const systemRouteSet = new Set(["/", "/layout", "/login", "/403", "/404", "/500"]);
  const firstRoute = router.getRoutes().find(item => {
    if (!item.path || systemRouteSet.has(item.path) || item.path.includes(":pathMatch")) return false;
    return item.meta?.hidden !== true;
  });
  return firstRoute?.path ?? HOME_URL;
};

/** 获取登录成功后的回跳地址，优先使用登录前记录的完整页面地址。 */
const getLoginRedirectPath = () => {
  const redirect = route.query.redirect;
  if (typeof redirect === "string" && redirect && redirect !== HOME_URL) {
    return normalizeFrontendRedirectPath(redirect);
  }
  return getFirstAccessibleRoutePath();
};

/** 将 OAuth 回调带回的同源绝对地址还原为 Vue Router 可识别的站内路径。 */
const normalizeFrontendRedirectPath = (redirect: string) => {
  try {
    const redirectURL = new URL(redirect, window.location.origin);
    if (redirectURL.origin !== window.location.origin) return HOME_URL;
    if (redirectURL.hash.startsWith("#/")) return redirectURL.hash.slice(1);
    return `${redirectURL.pathname}${redirectURL.search}`;
  } catch {
    return HOME_URL;
  }
};

/** 获取 OAuth 登录完成后的前端接收地址，并携带账号登录一致的业务回跳目标。 */
const getOauthLoginRedirectURL = () => {
  const query = { ...route.query };
  delete query.oauth_ticket;
  delete query.oauth_error;
  query.redirect = getLoginRedirectPath();
  return resolveFrontendRouteURL(router, { path: route.path, query });
};

/** 查询配置启用的三方登录方式，空列表字段省略时不展示三方登录。 */
const loadOauthProviders = async () => {
  const result = await defOauthService.ListOauthProvider({});
  oauthProviders.value = (result.providers ?? []).map(withOauthProviderDisplay);
};

/** 发起三方登录授权跳转。 */
const handleOauthLogin = async (provider: LoginOauthProvider) => {
  if (!confirmAgreement()) return;
  // 授权地址创建期间锁定当前按钮，避免同一个 provider 重复创建 state。
  if (oauthLoadingProvider.value) return;
  oauthLoadingProvider.value = provider.provider;
  try {
    const result = await defOauthService.CreateOauthAuthorization({
      provider: provider.provider,
      redirect_url: getOauthLoginRedirectURL()
    });
    if (result.authorization_url) {
      window.location.href = result.authorization_url;
    }
  } finally {
    oauthLoadingProvider.value = "";
  }
};

/** 完成登录后的用户信息、字典与动态路由初始化。 */
const finishLogin = async (mustChangePassword = false) => {
  clearLoginAgreement();
  // 1.获取用户信息
  await userStore.getUserInfo();

  if (!mustChangePassword) {
    // 2.预加载字典缓存，避免页面首次渲染时字典值为空
    await dictStore.loadDictionaries();
  }

  // 3.添加动态路由
  try {
    await initDynamicRouter();
  } catch {
    // 无菜单权限账号保留登录态并引导到 403 页，不再继续欢迎流程。
    await router.replace("/403");
    return;
  }

  // 4.清空 tabs、keepAlive 数据
  tabsStore.setTabs([]);
  keepAliveStore.setKeepAliveName([]);

  // 5.强制改密时只进入允许的密码页，避免目标业务页同时发出被策略拦截的请求。
  // 普通登录继续回到登录前页面，统一走动态路由感知跳转。
  if (mustChangePassword) {
    await navigateTo(router, "/profile", { tab: "password" });
  } else {
    await navigateTo(router, getLoginRedirectPath());
  }
  ElNotification({
    title: getTimeState(),
    message: t("core.login.welcome"),
    type: "success",
    duration: 3000
  });
};

/** 处理密码或 OAuth 返回的 MFA 登录状态。 */
const handleLoginResponse = async (result: LoginResponse) => {
  if (result.status === LoginStatus.LOGIN_STATUS_MFA_REQUIRED) {
    mfaChallengeId.value = result.mfa_challenge_id;
    mfaMethod.value = result.mfa_method || "totp";
    mfaRememberDays.value = result.mfa_remember_days || 0;
    rememberMfaDevice.value = false;
    mfaWebAuthnOptionsJson.value = result.mfa_webauthn_options_json || "";
    mfaLoginForm.code = "";
    mfaLoginForm.recoveryCode = "";
    mfaDialogVisible.value = true;
    return;
  }
  if (result.status === LoginStatus.LOGIN_STATUS_MFA_ENROLLMENT_REQUIRED) {
    mfaSetupTicket.value = result.mfa_setup_ticket;
    mfaSetupMethod.value = result.mfa_method || "totp";
    await beginMfaSetup(result.mfa_setup_ticket);
    return;
  }
  const mustChangePassword = result.status === LoginStatus.LOGIN_STATUS_PASSWORD_CHANGE_REQUIRED;
  if (mustChangePassword) {
    handlePasswordChangeRequired(t("core.layout.password_change_required"));
  } else {
    clearPasswordChangeRequired();
  }
  userStore.updateTokenAuth(result.access_token, result.token_type ?? "", result.expires_in);
  if (!mustChangePassword) {
    try {
      await configStore.loadI18nCustom();
    } catch {
      configStore.resetI18nCustom();
    }
  }
  await finishLogin(mustChangePassword);
};

/** 校验登录阶段 MFA 并完成登录。 */
const verifyMfaLogin = async () => {
  if (mfaLoading.value || !mfaChallengeId.value) return;
  if (mfaMethod.value !== "webauthn" && !(await mfaLoginFormRef.value?.validate())) return;
  mfaLoading.value = true;
  try {
    const useRecoveryCode = Boolean(mfaLoginForm.recoveryCode);
    const webauthnResponseJson =
      mfaMethod.value === "webauthn" && !useRecoveryCode ? await getWebAuthnAssertion(mfaWebAuthnOptionsJson.value) : "";
    if (mfaMethod.value !== "webauthn" && !mfaLoginForm.code && !mfaLoginForm.recoveryCode) return;
    const result = await defMfaService.VerifyMfa({
      challenge_id: mfaChallengeId.value,
      code: useRecoveryCode ? "" : mfaLoginForm.code,
      recovery_code: mfaLoginForm.recoveryCode,
      webauthn_response_json: webauthnResponseJson,
      remember_device: rememberMfaDevice.value
    });
    mfaDialogVisible.value = false;
    await handleLoginResponse(result);
  } finally {
    mfaLoading.value = false;
  }
};

/** 开始强制绑定 MFA。 */
const beginMfaSetup = async (setupTicket: string) => {
  mfaLoading.value = true;
  try {
    const result = await defMfaService.BeginMfaEnrollment({ setup_ticket: setupTicket });
    mfaSetupTicket.value = result.setup_ticket;
    mfaSetupUri.value = result.otpauth_uri;
    mfaSetupMethod.value = result.method || "totp";
    mfaSetupWebAuthnOptionsJson.value = result.webauthn_options_json || "";
    mfaSetupForm.code = "";
    mfaSetupDialogVisible.value = true;
  } finally {
    mfaLoading.value = false;
  }
};

/** 关闭恢复码弹窗并结束强制绑定登录流程。 */
const finishMfaEnrollment = async () => {
  if (!recoveryCodes.value.length) return;
  recoveryCodes.value = [];
  ElMessage.success(t("core.login.mfa_setup_success"));
  await loadPageCaptcha();
};

/** 确认强制绑定 MFA 并要求用户重新登录。 */
const confirmMfaSetup = async () => {
  if (mfaLoading.value || !mfaSetupTicket.value) return;
  if (mfaSetupMethod.value !== "webauthn" && !(await mfaSetupFormRef.value?.validate())) return;
  mfaLoading.value = true;
  try {
    const webauthnResponseJson =
      mfaSetupMethod.value === "webauthn" ? await createWebAuthnCredential(mfaSetupWebAuthnOptionsJson.value) : "";
    const result = await defMfaService.ConfirmMfaEnrollment({
      setup_ticket: mfaSetupTicket.value,
      code: mfaSetupForm.code,
      webauthn_response_json: webauthnResponseJson
    });
    mfaSetupDialogVisible.value = false;
    recoveryCodes.value = result.recovery_codes;
    recoveryCodesDialogVisible.value = true;
  } finally {
    mfaLoading.value = false;
  }
};

/** 消费 OAuth 回调携带的一次性票据。 */
const consumeOauthTicket = async () => {
  const oauthError = route.query.oauth_error;
  if (typeof oauthError === "string" && oauthError) {
    ElMessage.error(oauthError);
    await router.replace({ path: route.path, query: { ...route.query, oauth_error: undefined, oauth_ticket: undefined } });
    return;
  }

  const ticket = route.query.oauth_ticket;
  if (typeof ticket !== "string" || !ticket || !getLoginAgreementHeaders()["X-Agreement-Version"]) return;

  oauthTicketLoading.value = true;
  try {
    const result = await defOauthService.ExchangeOauthTicket({ ticket });
    await handleLoginResponse(result);
  } finally {
    oauthTicketLoading.value = false;
  }
};

/** 获取验证码 */
const getCaptcha = async () => {
  const requestedCaptchaType = configuredCaptchaType.value;
  const data = await defLoginService.Captcha({ type: requestedCaptchaType });
  currentCaptchaType.value = data.type || requestedCaptchaType;
  if (!isBehaviorCaptcha.value) {
    behaviorDialogVisible.value = false;
  }
  loginForm.captcha_id = data.captcha_id;
  loginForm.captcha_code = "";
  captchaImageWidth.value = `${defaultCaptchaImageWidth}px`;
  captcha_base64.value = isBehaviorCaptcha.value ? "" : data.captcha_base64;
  if (isBehaviorCaptcha.value) {
    applyBehaviorCaptchaPayload(data.captcha_base64);
  }
};

/** 页面加载或普通表单刷新验证码，行为验证码延迟到登录弹窗打开时再请求。 */
const loadPageCaptcha = async () => {
  if (isBehaviorCaptcha.value) {
    loginForm.captcha_id = "";
    loginForm.captcha_code = "";
    captcha_base64.value = "";
    return;
  }
  await getCaptcha();
};

/** 解析行为验证码图片载荷并映射为官方组件数据。 */
const applyBehaviorCaptchaPayload = (payloadText: string) => {
  const payload = JSON.parse(payloadText || "{}") as BehaviorCaptchaPayload;
  const payloadType = payload.type || currentCaptchaType.value;
  behaviorCaptchaSource.width = payload.width || 300;
  behaviorCaptchaSource.height = payload.height || (payloadType === "rotate" ? 300 : 220);
  behaviorCaptchaSource.thumbWidth = payload.thumbWidth || (payloadType === "click" ? 180 : 60);
  behaviorCaptchaSource.thumbHeight = payload.thumbHeight || (payloadType === "click" ? 48 : 60);
  behaviorCaptchaSource.thumbSize = payload.thumbSize || 150;
  behaviorCaptchaData.image = payload.image || "";
  behaviorCaptchaData.thumb = payload.thumb || "";
  behaviorCaptchaData.thumbX = toDisplayCaptchaX(payload.thumbX ?? 0);
  behaviorCaptchaData.thumbY = toDisplayCaptchaY(payload.thumbY ?? 0);
  behaviorCaptchaData.thumbWidth = toDisplayCaptchaX(behaviorCaptchaSource.thumbWidth);
  behaviorCaptchaData.thumbHeight = toDisplayCaptchaY(behaviorCaptchaSource.thumbHeight);
  behaviorCaptchaData.thumbSize = toDisplayRotateSize(behaviorCaptchaSource.thumbSize);
  behaviorCaptchaData.angle = 0;
};

/** 根据验证码图片原始比例更新展示宽度。 */
const handleCaptchaImageLoad = (event: Event) => {
  const image = event.target as HTMLImageElement;
  if (!image.naturalWidth || !image.naturalHeight) return;

  // 验证码固定展示高度，宽度按图片比例自适应，避免算术验证码横向内容被裁剪。
  const width = Math.round((40 * image.naturalWidth) / image.naturalHeight);
  captchaImageWidth.value = `${Math.min(Math.max(width, defaultCaptchaImageWidth), 180)}px`;
};

/** 预校验验证码并返回可用于登录的一次性令牌。 */
const verifyCaptchaToken = async (captchaCode: string) => {
  const result = await defLoginService.VerifyCaptcha({
    captcha_id: loginForm.captcha_id,
    captcha_code: captchaCode
  });
  return result.captcha_token;
};

/** 执行真正的账号登录流程。 */
const submitLogin = async (captchaToken: string) => {
  loading.value = true;
  try {
    const password = await encryptPassword(loginForm.password);
    const loginRequest: LoginRequest = {
      tenant_code: configStore.enableMultiTenant ? loginForm.tenant_code : "0000",
      user_name: loginForm.user_name,
      password,
      captcha_code: captchaToken,
      captcha_id: loginForm.captcha_id
    };
    // 1.执行登录接口，挑战态不保存令牌，等待 MFA 完成。
    const result = await userStore.login(loginRequest);
    await handleLoginResponse(result);
  } catch (error) {
    if (error instanceof Error && error.message === t("core.password.crypto_secure_context")) {
      ElMessage.error(error.message);
    }
    await loadPageCaptcha();
  } finally {
    loading.value = false;
  }
};

/** 验证行为验证码并继续登录。 */
const verifyBehaviorCaptcha = async (captchaCode: string, reset: () => void) => {
  if (behaviorLoading.value) return;
  behaviorLoading.value = true;
  try {
    const captchaToken = await verifyCaptchaToken(captchaCode);
    behaviorDialogVisible.value = false;
    await submitLogin(captchaToken);
  } catch (_error) {
    reset();
    await getCaptcha();
  } finally {
    behaviorLoading.value = false;
  }
};

/** 关闭行为验证码弹窗。 */
const closeBehaviorCaptcha = () => {
  behaviorDialogVisible.value = false;
};

/** 打开行为验证码弹窗。 */
const openBehaviorCaptcha = async () => {
  behaviorDialogVisible.value = true;
  behaviorLoading.value = true;
  try {
    await getCaptcha();
  } finally {
    behaviorLoading.value = false;
  }
};

/** 登录 */
const handleLogin = (formEl: FormInstance | undefined) => {
  // 登录请求执行期间直接拦截重复提交，避免回车或连续点击导致重复登录。
  if (!formEl || loading.value) return;
  if (!confirmAgreement()) return;
  if (typeof route.query.oauth_ticket === "string") {
    void consumeOauthTicket();
    return;
  }
  formEl.validate(async valid => {
    if (!valid) return;
    if (isBehaviorCaptcha.value) {
      await openBehaviorCaptcha();
      return;
    }
    try {
      const captchaToken = await verifyCaptchaToken(loginForm.captcha_code);
      await submitLogin(captchaToken);
    } catch (_error) {
      await loadPageCaptcha();
    }
  });
};

/** 重置表单 */
const resetForm = (formEl: FormInstance | undefined) => {
  agreementAccepted.value = false;
  clearLoginAgreement();
  if (!formEl) return;
  formEl.resetFields();
  void loadPageCaptcha();
};

onMounted(() => {
  void loadPageCaptcha();
  void loadOauthProviders();
});

watch(
  () => [route.query.oauth_ticket, route.query.oauth_error],
  () => {
    void consumeOauthTicket();
  },
  { immediate: true }
);
</script>

<style scoped lang="scss">
@use "../index.scss" as *;
.captcha-row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;

  .el-input {
    flex: 1;
    min-width: 0;
  }
}
.captcha-image {
  flex: 0 0 auto;
  height: 40px;
  cursor: pointer;
  border-radius: var(--admin-page-radius);
}
.behavior-captcha-body {
  min-height: 0;
  display: flex;
  align-items: center;
  justify-content: center;
}

.oauth-login {
  margin-top: 22px;
}

.oauth-divider {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
  font-size: 14px;
  font-weight: 700;
  line-height: 1.2;
  color: var(--el-text-color-primary);
  white-space: nowrap;

  &::before,
  &::after {
    flex: 1;
    height: 1px;
    content: "";
    background-color: var(--el-border-color-lighter);
  }
}

.oauth-provider-list {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: flex-start;
  gap: 6px;
  padding-bottom: 4px;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: thin;
}

.oauth-provider-button {
  display: inline-flex;
  flex: 0 0 36px;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  padding: 0;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 50%;
  transition:
    color 0.2s ease,
    transform 0.2s ease,
    background-color 0.2s ease;

  &:hover:not(:disabled) {
    background-color: var(--el-fill-color-light);
    transform: translateY(-1px);
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.55;
  }

  svg,
  img {
    width: 26px;
    height: 26px;
    object-fit: contain;
  }
}

.oauth-provider-fallback {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  font-size: 14px;
  font-weight: 700;
  line-height: 1;
  color: var(--el-color-primary);
}

/* 各验证步骤共用登录卡片中心；靠近视口边缘时限制尺寸，内容在弹窗内滚动。 */
:global(.login-verification-dialog.el-dialog) {
  --login-dialog-width: min(var(--el-dialog-width), var(--login-dialog-anchor-width), calc(100vw - 32px));
  --login-dialog-y: clamp(25dvh, var(--login-dialog-center-y), 75dvh);

  position: fixed;
  top: var(--login-dialog-y);
  left: clamp(
    calc(var(--login-dialog-width) / 2 + 16px),
    var(--login-dialog-center-x),
    calc(100vw - var(--login-dialog-width) / 2 - 16px)
  );
  width: var(--login-dialog-width);
  max-height: calc(min(var(--login-dialog-y), 100dvh - var(--login-dialog-y)) * 2 - 32px);
  margin: 0;
  overflow: auto;
  translate: -50% -50%;
}

:global(.behavior-captcha-dialog) {
  --go-captcha-theme-text-color: var(--el-text-color-primary);
  --go-captcha-theme-bg-color: var(--el-bg-color);
  --go-captcha-theme-btn-bg-color: var(--el-color-primary);
  --go-captcha-theme-btn-border-color: var(--el-color-primary);
  --go-captcha-theme-btn-disabled-color: var(--el-color-primary-light-5);
  --go-captcha-theme-active-color: var(--el-color-primary);
  --go-captcha-theme-border-color: var(--el-border-color-light);
  --go-captcha-theme-icon-color: var(--el-text-color-regular);
  --go-captcha-theme-drag-bar-color: var(--el-fill-color);
  --go-captcha-theme-drag-bg-color: var(--el-color-primary);
  --go-captcha-theme-drag-icon-color: #ffffff;
  --go-captcha-theme-round-color: var(--el-fill-color);
  --go-captcha-theme-loading-icon-color: var(--el-color-primary);
  --go-captcha-theme-body-bg-color: var(--el-fill-color-light);
  --go-captcha-theme-dot-color-color: #ffffff;
  --go-captcha-theme-dot-bg-color: color-mix(in srgb, var(--el-color-primary) 68%, transparent);
  --go-captcha-theme-dot-border-color: var(--el-bg-color);
  border-radius: var(--admin-page-radius);
  box-shadow: rgb(0 0 0 / 10%) 0 2px 10px 2px;
}

:global(.behavior-captcha-dialog .go-captcha.gc-theme) {
  border-radius: var(--admin-page-radius);
}

:global(.behavior-captcha-dialog .el-dialog__header) {
  display: none;
}

:global(.behavior-captcha-dialog.pro-dialog .el-dialog__body) {
  padding: 10px 12px 12px;
}

:global(.behavior-captcha-dialog .go-captcha .gc-header) {
  height: auto;
  min-height: 24px;
  margin-bottom: 6px;
  align-items: flex-start;
}

:global(.behavior-captcha-dialog .go-captcha .gc-header span),
:global(.behavior-captcha-dialog .go-captcha .gc-header .gc-text) {
  min-width: 0;
  font-size: 14px;
  line-height: 22px;
  white-space: normal;
  overflow-wrap: anywhere;
}

:global(.behavior-captcha-dialog .go-captcha .gc-body) {
  margin-top: 0;
  border-radius: var(--admin-page-radius);
}

:global(.behavior-captcha-dialog .go-captcha .gc-button-block button) {
  border-radius: var(--admin-page-radius);
}

:global(.behavior-captcha-dialog .go-captcha .gc-footer) {
  height: 38px;
  padding-top: 8px;
}

:global(.behavior-captcha-dialog .go-captcha .gc-drag-line) {
  height: 12px;
  margin-top: -6px;
  border-radius: var(--admin-page-radius);
}

:global(.behavior-captcha-dialog .go-captcha .gc-drag-block) {
  background: linear-gradient(135deg, var(--el-color-primary-light-3) 0%, var(--el-color-primary) 100%);
  box-shadow: 0 8px 18px color-mix(in srgb, var(--el-color-primary) 28%, transparent);
}

:global(.behavior-captcha-dialog .go-captcha .gc-drag-block.disabled) {
  background: var(--el-color-primary-light-5);
  box-shadow: none;
}

:global(.behavior-captcha-dialog .go-captcha .gc-rotate-picture .gc-round) {
  border-width: 4px;
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--el-bg-color) 80%, transparent);
}

:global(.behavior-captcha-dialog .go-captcha .gc-rotate-thumb-block) {
  overflow: hidden;
  border: 2px solid var(--el-bg-color);
  border-radius: 50%;
  box-shadow:
    0 8px 18px rgb(0 0 0 / 18%),
    0 0 0 1px color-mix(in srgb, var(--el-border-color) 80%, transparent);
}

:global(.behavior-captcha-dialog .go-captcha .gc-rotate-thumb-block img) {
  border-radius: 50%;
}

:global(.behavior-captcha-dialog .go-captcha .gc-dots .gc-dot) {
  font-size: 12px;
  font-weight: 600;
  border-width: 2px;
  box-shadow: 0 3px 9px rgb(0 0 0 / 16%);
}
</style>

<style scoped lang="scss">
.login-agreement {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 4px;
  width: 100%;
  color: var(--el-text-color-regular);

  .el-checkbox {
    min-width: 0;
    min-height: 32px;
    height: auto;
    margin-right: 0;

    :deep(.el-checkbox__label) {
      line-height: 20px;
      white-space: normal;
    }

    :deep(.el-checkbox__input.is-checked .el-checkbox__inner) {
      background-color: var(--el-checkbox-bg-color);
      border-color: var(--el-border-color);
    }

    :deep(.el-checkbox__input.is-checked .el-checkbox__inner::after) {
      border-color: var(--el-text-color-regular);
    }

    :deep(.el-checkbox__input.is-checked + .el-checkbox__label) {
      color: var(--el-text-color-regular);
    }
  }
}
.login-agreement-links {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-start;
  column-gap: 4px;
  line-height: 20px;
}
</style>

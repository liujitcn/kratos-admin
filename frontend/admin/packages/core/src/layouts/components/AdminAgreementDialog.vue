<template>
  <el-dialog
    :model-value="Boolean(pending)"
    :title="t('core.agreement.updated')"
    width="min(760px, 94vw)"
    append-to-body
    :close-on-click-modal="false"
    :close-on-press-escape="!submitting"
    :show-close="!submitting"
    @update:model-value="visible => { if (!visible) pending?.finish(false) }"
  >
    <p>{{ t("core.agreement.review") }}</p>
    <div v-if="loading" v-loading="true" class="agreement-loading" />
    <el-tabs v-else-if="content" v-model="tab" class="agreement-documents">
      <el-tab-pane name="service" :label="t('core.login.service_protocol')">
        <RichTextPreview :model-value="content.service" />
      </el-tab-pane>
      <el-tab-pane name="privacy" :label="t('core.login.privacy_protocol')">
        <RichTextPreview :model-value="content.privacy" />
      </el-tab-pane>
    </el-tabs>
    <el-alert v-else :title="t('core.agreement.unavailable')" type="warning" :closable="false" />
    <template #footer>
      <el-button :disabled="submitting" @click="pending?.finish(false)">{{ t("common.action.cancel") }}</el-button>
      <el-button v-if="!loading && !content" @click="load">{{ t("core.agreement.reload") }}</el-button>
      <el-button v-else type="primary" :disabled="!content" :loading="submitting" @click="confirm">
        {{ t("core.agreement.accept") }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import axios from "axios";
import { ref, watch } from "vue";
import { defConfigService } from "@/api/base/v1/config";
import { useLocaleStore } from "@/locales";
import { BaseConfigSite } from "@/rpc/base/v1/config";
import { useUserStore } from "@/stores/modules/user";
import { adminAgreement, requiresAdminAgreement } from "@/utils/adminAgreement";
import RichTextPreview from "@/components/RichTextPreview/index.vue";

/** 从同一次配置读取取得的正文与协议版本。 */
interface AgreementContent {
  version: string;
  service: string;
  privacy: string;
}

const { t } = useLocaleStore();
const userStore = useUserStore();
const { pending } = adminAgreement;
const content = ref<AgreementContent>();
const loading = ref(false);
const submitting = ref(false);
const tab = ref("service");

watch(pending, prompt => {
  content.value = undefined;
  loading.value = false;
  submitting.value = false;
  tab.value = "service";
  if (prompt) void load();
}, { immediate: true });

watch(() => [userStore.authVersion, userStore.isLoggingOut] as const, () => pending.value?.finish(false), { flush: "sync" });

/** 读取最新管理端正文，只有当前弹窗仍有效时才显示该次读取结果。 */
async function load() {
  const prompt = pending.value;
  if (!prompt || loading.value) return;
  content.value = undefined;
  loading.value = true;
  try {
    const config = await defConfigService.GetConfig({ site: BaseConfigSite.BASE_CONFIG_SITE_ADMIN });
    if (pending.value !== prompt) return;
    const values = new Map(config.configs?.map(item => [item.key, item.value]));
    const version = values.get("agreementVersion");
    const service = values.get("serviceProtocol");
    const privacy = values.get("privacyProtocol");
    if (version && service && privacy) content.value = { version, service, privacy };
  } catch {
    // 保持弹窗，可重试读取或取消当前操作。
  } finally {
    if (pending.value === prompt) loading.value = false;
  }
}

/** 仅在服务端保存成功后放行。查看期间再次发布时，展示最新文本并等待新一次确认。 */
async function confirm() {
  const prompt = pending.value;
  const version = content.value?.version;
  if (!prompt || !version || submitting.value) return;
  submitting.value = true;
  try {
    await defConfigService.ConfirmAgreement({ site: BaseConfigSite.BASE_CONFIG_SITE_ADMIN, agreement_version: version });
    prompt.finish(true);
  } catch (error) {
    if (pending.value === prompt && axios.isAxiosError(error) && await requiresAdminAgreement(error.response?.data)) {
      tab.value = "service";
      await load();
    }
  } finally {
    if (pending.value === prompt) submitting.value = false;
  }
}
</script>

<style scoped>
.agreement-loading {
  min-height: 7rem;
}

.agreement-documents :deep(.el-tabs__content) {
  max-height: 52vh;
  overflow: auto;
}
</style>

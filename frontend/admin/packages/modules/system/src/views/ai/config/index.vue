<template>
  <div v-loading="loading" class="assistant-config">
    <header class="assistant-config__heading">
      <h2>{{ t(aiAssistantConfig.titleKey) }}</h2>
      <p>{{ t(aiAssistantConfig.descriptionKey) }}</p>
    </header>

    <div v-if="configRecord" class="assistant-config__grid">
      <section class="assistant-config__card">
        <ProForm
          ref="formRef"
          :model="form"
          :fields="fields"
          :disabled="saving || !canSave"
          label-position="top"
          scroll-to-error
        />
        <footer class="assistant-config__actions">
          <el-button v-if="canSave" :disabled="saving || iconUploading || !dirty" @click="reset">
            {{ t("system.ai.config.discard") }}
          </el-button>
          <el-button v-if="canSave" type="primary" :disabled="!dirty || iconUploading" :loading="saving" @click="save">
            {{ t("system.ai.config.save") }}
          </el-button>
        </footer>
      </section>

      <aside class="assistant-config__card assistant-config__preview">
        <div class="assistant-config__preview-heading">
          <h3>{{ t("system.ai.config.preview") }}</h3>
          <el-tag v-if="dirty" type="warning" size="small">{{ t("system.ai.config.unsaved") }}</el-tag>
        </div>
        <div class="assistant-config__welcome">
          <el-image v-if="form.assistant_icon_url" :src="formatSrc(form.assistant_icon_url)" class="assistant-config__icon" fit="contain">
            <template #error><el-icon><ChatDotRound /></el-icon></template>
          </el-image>
          <el-icon v-else class="assistant-config__icon"><ChatDotRound /></el-icon>
          <div v-if="form.assistant_name && form.welcome_message.trim()" class="assistant-config__name">{{ form.assistant_name }}</div>
          <strong>{{ welcome }}</strong>
          <p>{{ t("system.ai.chat.welcome_description") }}</p>
        </div>
        <div class="assistant-config__composer" aria-hidden="true">
          {{ t("system.ai.chat.placeholder.input") }}
        </div>
      </aside>
    </div>
    <el-alert v-else-if="!canSave" :title="t('system.ai.config.permission_required')" type="warning" :closable="false" />
    <el-button v-else-if="!loading" @click="load">{{ t("system.ai.config.reload") }}</el-button>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import { t } from "@liujitcn/kratos-admin-core";
import { useAuthButtons } from "@liujitcn/kratos-admin-core/auth";
import ProForm from "@liujitcn/kratos-admin-core/components/ProForm/index.vue";
import type { ProFormInstance } from "@liujitcn/kratos-admin-core/components/ProForm/interface";
import { formatSrc } from "@liujitcn/kratos-admin-core/format";
import { encryptSecret } from "@liujitcn/kratos-admin-core/security";
import { defBaseConfigService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_config";
import { aiAssistantConfig, aiAssistantFields, localizeRuntimeConfigFields } from "@liujitcn/kratos-admin-system/config";
import { BaseConfigSite } from "@liujitcn/kratos-admin-system/rpc/base/v1/config";
import { Status } from "@liujitcn/kratos-admin-system/rpc/common/v1/enum";
import { BaseConfigType, type BaseConfigForm } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_config";
import type { AiAssistantConfig } from "@liujitcn/kratos-admin-system/rpc/system/config/v1/system_config";
import { resolveAssistantWelcome } from "../../../components/ai/assistant-appearance";

defineOptions({ name: "AiAssistantConfig" });

const { BUTTONS } = useAuthButtons();
const canSave = computed(() => Boolean(BUTTONS.value["base:config:update"]));
const iconUploading = ref(false);
const assistantFields = aiAssistantFields(uploading => {
  iconUploading.value = uploading;
});
const fields = computed(() => localizeRuntimeConfigFields(assistantFields));
const formRef = ref<ProFormInstance>();
const form = reactive(aiAssistantConfig.createModel());
const saved = ref(aiAssistantConfig.createModel());
const loading = ref(false);
const configRecord = ref<BaseConfigForm>();
const saving = ref(false);
const dirty = computed(() => JSON.stringify(form) !== JSON.stringify(saved.value));
const welcome = computed(() => resolveAssistantWelcome(form.assistant_name, form.welcome_message));

/** 通过通用配置接口定位表单记录并加载详细值。 */
async function load() {
  if (!canSave.value) return;
  loading.value = true;
  try {
    const page = await defBaseConfigService.PageBaseConfig({
      site: BaseConfigSite.BASE_CONFIG_SITE_SYSTEM,
      type: BaseConfigType.BASE_CONFIG_TYPE_FORM,
      status: Status.STATUS_ENABLE,
      key: aiAssistantConfig.key,
      page_num: 1,
      page_size: 100
    });
    const item = page.base_configs?.find(config => config.key === aiAssistantConfig.key);
    if (!item) {
      ElMessage.error(t("system.ai.config.missing"));
      return;
    }
    const record = await defBaseConfigService.GetBaseConfig({ id: item.id });
    const value = JSON.parse(record.value?.text || "{}") as Partial<AiAssistantConfig>;
    saved.value = { ...aiAssistantConfig.createModel(), ...value };
    Object.assign(form, saved.value);
    configRecord.value = record;
  } catch {
    configRecord.value = undefined;
  } finally {
    loading.value = false;
  }
}

/** 恢复上次保存的值。 */
function reset() {
  if (saving.value || iconUploading.value) return;
  Object.assign(form, saved.value);
  formRef.value?.clearValidate();
}

/** 验证并一起保存四项配置。 */
async function save() {
  if (saving.value || iconUploading.value || !canSave.value || !dirty.value) return;
  const record = configRecord.value;
  if (!record) return;
  saving.value = true;
  try {
    if ((await formRef.value?.validate()) !== true) return;
    const payload = { ...form };
    await defBaseConfigService.UpdateBaseConfig({
      base_config: { ...record, value: await encryptSecret(JSON.stringify(payload)) }
    });
    saved.value = payload;
    ElMessage.success(t("system.ai.config.saved"));
  } finally {
    saving.value = false;
  }
}

onMounted(load);
onBeforeRouteLeave(async () => {
  if (saving.value) return false;
  if (!dirty.value && !iconUploading.value) return true;
  try {
    await ElMessageBox.confirm(t("system.ai.config.leave_confirm"), t("system.ai.config.unsaved"), { type: "warning" });
    return true;
  } catch {
    return false;
  }
});
</script>

<style scoped lang="scss">
.assistant-config {
  min-height: 100%;
  padding: 24px;
  color: var(--el-text-color-primary);
}
.assistant-config__heading,
.assistant-config__preview-heading {
  h2,
  h3 {
    margin: 0;
  }
  p {
    margin: 8px 0 0;
    color: var(--el-text-color-secondary);
  }
}
.assistant-config__grid {
  display: grid;
  grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr);
  gap: 20px;
  align-items: start;
  margin-top: 24px;
}
.assistant-config__card {
  padding: 24px;
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-light);
  border-radius: var(--admin-page-radius);
}
.assistant-config__actions,
.assistant-config__preview-heading {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
}
.assistant-config__actions {
  justify-content: flex-end;
}
.assistant-config__welcome {
  display: grid;
  gap: 8px;
  justify-items: center;
  min-height: 190px;
  padding: 28px 12px 12px;
  text-align: center;
  overflow-wrap: anywhere;
  strong {
    font-size: 22px;
  }
  p,
  .assistant-config__name {
    margin: 0;
    color: var(--el-text-color-secondary);
  }
}
.assistant-config__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  font-size: 22px;
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  border-radius: var(--admin-page-radius);
}
.assistant-config__composer {
  padding: 16px;
  color: var(--el-text-color-secondary);
  border: 1px solid var(--el-border-color);
  border-radius: var(--admin-page-radius);
}

@media (width <= 820px) {
  .assistant-config__grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>

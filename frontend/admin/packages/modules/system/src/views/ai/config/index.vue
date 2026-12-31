<template>
  <div v-loading="loading" class="assistant-config">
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
        <AssistantWelcome
          class="assistant-config__welcome"
          :icon-url="form.assistant_icon_url"
          :name="form.assistant_name"
          :message="form.welcome_message"
        />
        <div class="assistant-config__composer" aria-hidden="true">
          {{ form.input_placeholder }}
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
import { encryptSecret } from "@liujitcn/kratos-admin-core/security";
import { defBaseConfigService } from "@liujitcn/kratos-admin-system/api/system/admin/v1/base_config";
import { aiAssistantConfig, aiAssistantFields, localizeRuntimeConfigFields } from "@liujitcn/kratos-admin-system/config";
import { BaseConfigSite } from "@liujitcn/kratos-admin-system/rpc/base/v1/config";
import { Status } from "@liujitcn/kratos-admin-system/rpc/common/v1/enum";
import { BaseConfigType, type BaseConfigForm } from "@liujitcn/kratos-admin-system/rpc/system/admin/v1/base_config";
import type { AiAssistantConfig } from "@liujitcn/kratos-admin-system/rpc/system/config/v1/system_config";
import AssistantWelcome from "../../../components/ai/AssistantWelcome.vue";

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

/** 保存助手配置，清空指令后回读服务端恢复的默认内容。 */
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
    if (!payload.assistant_instructions && !dirty.value) await load();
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
  color: var(--admin-page-text-primary);
}
.assistant-config__grid {
  display: grid;
  grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr);
  gap: 12px;
  align-items: start;
}
.assistant-config__card {
  min-width: 0;
  padding: 16px;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--admin-page-card-border);
  border-radius: var(--admin-page-radius);
}
.assistant-config__preview-heading h3 {
  margin: 0;
  font-size: 16px;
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
  align-content: center;
  min-height: 190px;
  padding: 24px 0;
}
.assistant-config__composer {
  box-sizing: border-box;
  min-height: 56px;
  padding: 16px;
  font-size: 14px;
  line-height: 1.65;
  overflow-wrap: anywhere;
  color: var(--el-text-color-placeholder);
  border: 1px solid var(--el-border-color);
  border-radius: var(--admin-page-radius);
}

@media (width <= 820px) {
  .assistant-config__grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>

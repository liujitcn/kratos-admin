<template>
  <div v-if="active" class="security-example">
    <template v-if="componentId === 'SecretInput'">
      <SecretInput v-model="password" :placeholder="t('core.demo.example.87c57a143f')" />
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.78e5a1aef6') }}</el-text>
    </template>
    <template v-else-if="componentId === 'PasswordStrength'">
      <el-input v-model="password" type="password" show-password :placeholder="t('core.demo.example.b90014f2ff')" />
      <PasswordStrength :password="password" :tip="t('core.demo.example.f357e48fbf')" />
    </template>
    <template v-else-if="componentId === 'MfaSetupPanel'">
      <MfaSetupPanel :uri="setupUri" />
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.extra003') }}</el-text>
    </template>
    <template v-else>
      <el-button type="primary" @click="visible = true">{{ t('core.demo.example.extra004') }}</el-button>
      <el-text tag="p" class="example-tip" role="status">{{ saved ? t("core.demo.example.4c2564cf40") : t("core.demo.example.b834e11b0f") }}</el-text>
      <MfaRecoveryCodesDialog v-model="visible" :codes="codes" @confirm="saved = true" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { t } from "@/locales";
import { onDeactivated, ref } from "vue";
import SecretInput from "@/components/ProForm/components/SecretInput.vue";
import PasswordStrength from "@/components/PasswordStrength/index.vue";
import MfaSetupPanel from "@/components/Mfa/MfaSetupPanel.vue";
import MfaRecoveryCodesDialog from "@/components/Mfa/MfaRecoveryCodesDialog.vue";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const password = ref("Demo-2026!");
const visible = ref(false);
const saved = ref(false);
const setupUri = "otpauth://totp/Demo:component-docs?secret=JBSWY3DPEHPK3PXP&issuer=Demo";
const codes = ["DEMO-0001-ABCD", "DEMO-0002-EFGH", "DEMO-0003-IJKL", "DEMO-0004-MNOP"];
onDeactivated(() => {
  visible.value = false;
});
</script>

<style scoped lang="scss">
.security-example {
  max-width: 560px;
}
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
</style>

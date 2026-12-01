<template>
  <el-tooltip
    v-if="aiPath"
    effect="dark"
    :content="t('system.ai.chat.title.assistant')"
    placement="bottom"
    :show-after="200"
  >
    <el-button class="admin-custom-button ai" native-type="button" :aria-label="t('system.ai.chat.action.open_assistant')" @click="openAi">
      <el-icon><ChatDotRound /></el-icon>
    </el-button>
  </el-tooltip>
</template>

<script setup lang="ts">
import { ChatDotRound } from "@element-plus/icons-vue";
import { computed } from "vue";
import { useRouter } from "vue-router";
import { t } from "@liujitcn/kratos-admin-core";
import { useAuthStore, useConfigStore } from "@liujitcn/kratos-admin-core/stores/runtime";
import { navigateTo } from "@liujitcn/kratos-admin-core/navigation";
import { resolveAiAssistantPath } from "./assistant-entry";

const router = useRouter();
const authStore = useAuthStore();
const configStore = useConfigStore();
const aiPath = computed(() =>
  resolveAiAssistantPath(authStore.flatMenuListGet, configStore.aiAssistantPath, configStore.aiEnabled)
);

/** 从顶部入口打开配置的 AI 助手页面。 */
async function openAi() {
  if (!aiPath.value) return;
  await navigateTo(router, aiPath.value);
}
</script>

<style scoped lang="scss">
.ai {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  color: inherit;
  cursor: pointer;
  background: transparent;
  border: 0;
  transition:
    color 0.16s ease,
    transform 0.16s ease;
  .el-icon {
    font-size: 24px;
  }
  &:hover {
    color: var(--el-color-primary);
    transform: translateY(-1px);
  }
  &:focus-visible {
    outline: 2px solid var(--el-color-primary-light-5);
    outline-offset: 4px;
    border-radius: var(--admin-page-radius);
  }
}
</style>

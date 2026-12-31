<template>
  <div class="assistant-welcome">
    <el-image v-if="iconUrl" :src="formatSrc(iconUrl)" class="assistant-welcome__icon" fit="contain">
      <template #error><el-icon><ChatDotRound /></el-icon></template>
    </el-image>
    <el-icon v-else class="assistant-welcome__icon"><ChatDotRound /></el-icon>
    <p v-if="name">{{ name }}</p>
    <h2 v-if="message">{{ message }}</h2>
  </div>
</template>

<script setup lang="ts">
import { formatSrc } from "@liujitcn/kratos-admin-core/format";

/** 配置预览与工作台共用的欢迎区，留空的文案不占位。 */
defineProps<{
  iconUrl?: string;
  name?: string;
  message?: string;
}>();
</script>

<style scoped lang="scss">
.assistant-welcome {
  display: grid;
  gap: 8px;
  justify-items: center;
  text-align: center;
  overflow-wrap: anywhere;
  container-type: inline-size;

  h2 {
    margin: 4px 0 0;
    font-size: clamp(20px, 3.4cqw, 26px);
    font-weight: 650;
    line-height: 1.3;
  }

  p {
    margin: 0;
    color: var(--admin-page-text-secondary);
    font-size: 14px;
    line-height: 1.5;
  }
}

.assistant-welcome__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  font-size: 42px;
  color: var(--el-color-primary);
}
</style>

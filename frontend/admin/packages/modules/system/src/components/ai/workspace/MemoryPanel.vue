<template>
  <AiMemoryPage @total="emit('total', $event)" />
</template>

<script setup lang="ts">
import AiMemoryPage from "../../../views/ai/memory/index.vue";

const emit = defineEmits<{
  /** 转发记忆列表数量，供工作台工具箱展示角标。 */
  total: [value: number];
}>();
</script>

<template>
  <ProDrawer v-model="dialogVisible" :title="t('core.layout.info')" size="500px" append-to-body>
    <span>{{ t("core.layout.info_content") }}</span>
    <template #footer>
      <span class="dialog-footer">
        <el-button @click="dialogVisible = false">{{ t("common.action.cancel") }}</el-button>
        <el-button type="primary" @click="dialogVisible = false">{{ t("common.action.confirm") }}</el-button>
      </span>
    </template>
  </ProDrawer>
</template>

<script setup lang="ts">
import { useLocaleStore } from "@/locales";
import ProDrawer from "@/components/Dialog/ProDrawer.vue";

const { t } = useLocaleStore();
import { ref } from "vue";

const dialogVisible = ref(false);
/** 打开个人信息抽屉（由父组件通过 ref 调用）。 */
const openDialog = () => {
  dialogVisible.value = true;
};

defineExpose({ openDialog });
</script>

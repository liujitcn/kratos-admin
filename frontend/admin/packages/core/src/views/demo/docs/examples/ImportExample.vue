<template>
  <div v-if="active">
    <el-button type="primary" @click="openImport">{{ t('core.demo.example.7ef3a90645') }}</el-button>
    <el-text tag="p" class="example-tip">{{ t('core.demo.example.bd0c025a7b') }}</el-text>
    <el-text tag="p" v-if="result" class="example-tip" role="status">{{ result }}</el-text>
    <ImportExcel ref="importRef" />
  </div>
</template>

<script setup lang="ts">
import { t } from "@/locales";
import { ref } from "vue";
import ImportExcel from "@/components/ImportExcel/index.vue";
import { excelTemplate } from "./excelTemplate";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const importRef = ref<InstanceType<typeof ImportExcel>>();
const result = ref("");

/** 使用本地模板和回调打开实际导入组件。 */
function openImport() {
  result.value = "";
  importRef.value?.acceptParams({
    title: t("core.demo.example.22336e6b89"),
    tempApi: async () => excelTemplate,
    importApi: async (form: FormData) => {
      const file = form.get("file") as File;
      result.value = t("core.demo.example.sample.import_result", {
        file: file.name,
        action: form.get("isCover") === "true" ? t("core.demo.example.a26056298a") : t("core.demo.example.d046ac70de")
      });
    }
  });
}
</script>

<style scoped lang="scss">
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
</style>

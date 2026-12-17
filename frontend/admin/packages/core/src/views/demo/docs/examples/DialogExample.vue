<template>
  <div v-if="active">
    <el-button type="primary" @click="openDialog">{{ componentId === "FormDialog" ? t('core.demo.example.sample.open_form_dialog') : t('core.demo.example.sample.open_dialog') }}</el-button>
    <el-text tag="p" class="example-tip" role="status">{{ result || t('core.demo.example.sample.dialog_hint') }}</el-text>
    <FormDialog
      v-if="componentId === 'FormDialog'"
      ref="formRef"
      v-model="visible"
      :title="t('core.demo.example.b18abd2257')"
      :model="model"
      :fields="fields"
      @confirm="saveForm"
      @closed="resetForm"
    />
    <ProDialog v-else v-model="visible" :title="t('core.demo.example.4097f09a83')" @confirm="confirmDialog">
      <el-text tag="p" class="dialog-copy">{{ model.name }}</el-text>
      <el-text tag="p" class="dialog-copy">{{ t('core.demo.example.61789f714a') }}</el-text>
    </ProDialog>
  </div>
</template>

<script setup lang="ts">
import { t, useLocaleStore } from "@/locales";
import { computed, onDeactivated, reactive, ref, watch } from "vue";
import FormDialog from "@/components/Dialog/FormDialog.vue";
import ProDialog from "@/components/Dialog/ProDialog.vue";
import type { ProFormField, ProFormInstance } from "@/components/ProForm/interface";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const visible = ref(false);
const result = ref("");
const formRef = ref<ProFormInstance>();
const { locale } = useLocaleStore();
const model = reactive({ name: t("core.demo.example.sample.smart_campus_platform"), remark: t("core.demo.example.sample.campus_portal") });
let sampleValues = { name: model.name, remark: model.remark };
watch(locale, () => {
  const next = { name: t("core.demo.example.sample.smart_campus_platform"), remark: t("core.demo.example.sample.campus_portal") };
  if (model.name === sampleValues.name) model.name = next.name;
  if (model.remark === sampleValues.remark) model.remark = next.remark;
  sampleValues = next;
});
const fields = computed<ProFormField[]>(() => [
  {
    prop: "name",
    label: t("core.demo.example.3e7255522b"),
    component: "input",
    rules: [{ required: true, message: t("core.demo.example.9695a594d5"), trigger: "blur" }]
  },
  { prop: "remark", label: t("core.demo.example.42b249cd84"), component: "textarea", props: { rows: 3 } }
]);
onDeactivated(() => {
  visible.value = false;
});

/** 打开示例弹窗。 */
function openDialog() {
  visible.value = true;
  result.value = "";
}

/** 接收通过校验后的本地表单。 */
function saveForm() {
  result.value = t('core.demo.example.saved_project', { name: model.name });
  visible.value = false;
}

/** 确认通用弹窗。 */
function confirmDialog() {
  result.value = t("core.demo.example.758888d91b");
  visible.value = false;
}

/** 关闭后重置示例表单与校验。 */
function resetForm() {
  sampleValues = { name: t("core.demo.example.sample.smart_campus_platform"), remark: t("core.demo.example.sample.campus_portal") };
  Object.assign(model, sampleValues);
  formRef.value?.clearValidate();
}
</script>

<style scoped lang="scss">
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
.dialog-copy {
  line-height: 1.7;
  color: var(--admin-page-text-primary);
}
</style>

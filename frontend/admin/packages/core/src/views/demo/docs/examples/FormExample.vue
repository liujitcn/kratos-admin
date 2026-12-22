<template>
  <div v-if="active" class="component-form-example">
    <template v-if="componentId === 'DynamicList'">
      <DynamicList v-model="model.contacts" :input-props="{ placeholder: t('core.demo.example.recipient_placeholder') }" />
      <pre class="example-result">{{ JSON.stringify(model.contacts, null, 2) }}</pre>
    </template>
    <template v-else-if="componentId === 'KvList'">
      <KvList v-model="model.variables" :add-text="t('core.demo.example.5fbfbc6624')" />
      <pre class="example-result">{{ JSON.stringify(model.variables, null, 2) }}</pre>
    </template>
    <template v-else-if="componentId === 'CronExpression'">
      <CronExpression v-model="model.cron" />
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.current_expression', { value: model.cron }) }}</el-text>
    </template>
    <template v-else>
      <ProForm ref="formRef" :model="model" :fields="fields" :col-span="12" label-width="7em" />
      <el-space>
        <el-button type="primary" @click="validateForm">{{ t('core.demo.example.extra009') }}</el-button>
        <el-button @click="resetForm">{{ t('core.demo.example.extra010') }}</el-button>
      </el-space>
      <el-text tag="p" v-if="result" class="example-tip" role="status">{{ result }}</el-text>
      <pre class="example-result">{{ JSON.stringify(model, null, 2) }}</pre>
    </template>
  </div>
</template>

<script setup lang="ts">
import { t, useLocaleStore } from "@/locales";
import { computed, reactive, ref, watch } from "vue";
import ProForm from "@/components/ProForm/index.vue";
import DynamicList from "@/components/ProForm/components/DynamicList.vue";
import KvList from "@/components/ProForm/components/KvList.vue";
import CronExpression from "@/components/CronExpression/index.vue";
import type { ProFormField, ProFormInstance } from "@/components/ProForm/interface";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const formRef = ref<ProFormInstance>();
const result = ref("");
const { locale } = useLocaleStore();
const model = reactive({
  name: t("core.demo.example.sample.smart_campus_platform"),
  enabled: true,
  notify: true,
  channel: "email",
  contacts: ["admin@example.com"],
  variables: [{ key: "ENV", value: "demo" }],
  cron: "0 */5 * * * *"
});
let sampleName = model.name;
watch(locale, () => {
  const next = t("core.demo.example.sample.smart_campus_platform");
  if (model.name === sampleName) model.name = next;
  sampleName = next;
});
const fields = computed<ProFormField[]>(() => [
  {
    prop: "name",
    label: t("core.demo.example.3e7255522b"),
    component: "input",
    rules: [{ required: true, message: t("core.demo.example.9695a594d5"), trigger: "blur" }]
  },
  { prop: "enabled", label: t("core.demo.example.003ba046c5"), component: "switch" },
  { prop: "notify", label: t("core.demo.example.8d99406bb7"), component: "checkbox", checkboxLabel: t("core.demo.example.cb66b92d7e") },
  {
    prop: "channel",
    label: t("core.demo.example.56807dfa08"),
    component: "select",
    visible: value => value.notify,
    options: [
      { label: t("core.demo.example.64b2c1c54c"), value: "email" },
      { label: t("core.demo.example.925f26b9e1"), value: "inbox" }
    ]
  },
  {
    prop: "contacts",
    label: t("core.demo.example.2861bea6cc"),
    component: "dynamic-list",
    visible: value => value.notify && value.channel === "email",
    colSpan: 24,
    props: { inputProps: { placeholder: t("core.demo.example.330ca1be9f") } }
  },
  { prop: "variables", label: t("core.demo.example.8e2ab8db24"), component: "kv-list", colSpan: 24 },
  { prop: "cron", label: t("core.demo.example.491d668880"), component: "cron-expression", colSpan: 24 }
]);

/** 仅校验本地表单并展示结果。 */
async function validateForm() {
  result.value = (await formRef.value?.validate()) ? t("core.demo.example.2ae2b96f9d") : t("core.demo.example.65366c9caa");
}

/** 恢复示例初始数据并清理校验。 */
function resetForm() {
  sampleName = t("core.demo.example.sample.smart_campus_platform");
  Object.assign(model, {
    name: sampleName,
    enabled: true,
    notify: true,
    channel: "email",
    contacts: ["admin@example.com"],
    variables: [{ key: "ENV", value: "demo" }],
    cron: "0 */5 * * * *"
  });
  formRef.value?.clearValidate();
  result.value = "";
}
</script>

<style scoped lang="scss">
.component-form-example {
  max-width: 860px;
}
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
.example-result {
  max-height: 260px;
  padding: 14px;
  margin: 20px 0 0;
  overflow: auto;
  font-size: 12px;
  line-height: 1.6;
  color: var(--admin-page-text-secondary);
  background: var(--admin-page-card-bg-muted);
  border-radius: var(--admin-page-radius);
}
</style>

<template>
  <div>
    <template v-if="componentId === 'TreeFilter'">
      <div class="tree-example">
        <TreeFilter
          :title="t('core.demo.example.9b4201b8df')"
          :data="treeData"
          :multiple="multiple"
          :default-value="selected"
          @change="selected = $event"
        />
        <div class="tree-result">
          <el-switch v-model="multiple" :active-text="t('core.demo.example.83c68005f4')" :inactive-text="t('core.demo.example.3e886a9ca6')" @change="selected = multiple ? [] : ''" />
          <el-text tag="p" class="example-tip">{{ t('core.demo.example.selection_result', { value: JSON.stringify(selected) }) }}</el-text>
          <el-text tag="p" class="example-tip">{{ t('core.demo.example.0305c147e3') }}</el-text>
        </div>
      </div>
    </template>
    <template v-else>
      <SelectFilter :data="filterData" :default-values="filterDefaults" @change="selected = $event" />
      <pre class="example-result">{{ JSON.stringify(selected, null, 2) }}</pre>
    </template>
  </div>
</template>

<script setup lang="ts">
import { t } from "@/locales";
import { computed, ref } from "vue";
import TreeFilter from "@/components/TreeFilter/index.vue";
import SelectFilter from "@/components/SelectFilter/index.vue";

defineProps<{ componentId: string }>();
const multiple = ref(false);
const selected = ref<unknown>("");
const filterDefaults = { status: "", channels: [""] };
const treeData = computed(() => [
  {
    id: "campus",
    label: t("core.demo.example.sample.campus_service"),
    children: [
      { id: "payment", label: t("core.demo.example.sample.campus_payment") },
      { id: "visitor", label: t("core.demo.example.sample.visitor_management") }
    ]
  },
  {
    id: "teaching",
    label: t("core.demo.example.sample.teaching_app"),
    children: [
      { id: "course", label: t("core.demo.example.sample.course_management") },
      { id: "schedule", label: t("core.demo.example.sample.schedule_service") }
    ]
  }
]);
const filterData = computed(() => [
  {
    title: t("core.demo.example.61b3834232"),
    key: "status",
    options: [
      { label: t("core.demo.example.778fc8f994"), value: "" },
      { label: t("core.demo.example.d4e9ca3dd4"), value: "enabled" },
      { label: t("core.demo.example.d989e55188"), value: "disabled" }
    ]
  },
  {
    title: t("core.demo.example.56807dfa08"),
    key: "channels",
    multiple: true,
    options: [
      { label: t("core.demo.example.778fc8f994"), value: "" },
      { label: t("core.demo.example.64b2c1c54c"), value: "email" },
      { label: t("core.demo.example.925f26b9e1"), value: "inbox" }
    ]
  }
]);
</script>

<style scoped lang="scss">
.tree-example {
  display: flex;
  flex-wrap: wrap;
  gap: 24px;
}
.tree-example :deep(.tree-filter) {
  width: 260px;
  min-height: 300px;
  padding: 16px;
  box-shadow: none;
}
.tree-result {
  flex: 1;
  min-width: 180px;
  padding-top: 12px;
}
.example-tip {
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
.example-result {
  padding: 14px;
  margin-top: 20px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--admin-page-text-secondary);
  background: var(--admin-page-card-bg-muted);
  border-radius: var(--admin-page-radius);
}
</style>

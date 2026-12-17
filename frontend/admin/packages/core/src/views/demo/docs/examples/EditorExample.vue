<template>
  <div v-if="active" class="component-editor-example">
    <template v-if="componentId === 'CodeEditor'">
      <CodeEditor v-model="code" language="typescript" height="280px" />
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.8d86dcd82b') }}</el-text>
    </template>
    <YamlEditor v-else-if="componentId === 'YamlEditor'" v-model="yaml" min-height="240px" max-height="360px" />
    <template v-else-if="componentId === 'MarkdownEditor'">
      <MarkdownEditor v-model="markdown" :is-dark="globalStore.isDark" height="340px" :placeholder="t("core.demo.example.e5ede30369")" />
    </template>
    <template v-else-if="componentId === 'WangEditor'">
      <div @drop.capture.prevent>
        <WangEditor v-model:value="html" height="320px" :toolbar-config="richToolbar" :editor-config="richConfig" />
      </div>
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.extra018') }}</el-text>
    </template>
    <MarkdownPreview v-else-if="componentId === 'MarkdownPreview'" :model-value="markdown" :is-dark="globalStore.isDark" />
    <RichTextPreview v-else-if="componentId === 'RichTextPreview'" :model-value="html" />
    <CodeBlock v-else :code="code" language="typescript" max-height="280px" />
  </div>
</template>

<script setup lang="ts">
import { t, useLocaleStore } from "@/locales";
import { computed, defineAsyncComponent, ref, watch } from "vue";
import CodeBlock from "@/components/CodeBlock/index.vue";
import RichTextPreview from "@/components/RichTextPreview/index.vue";
import { useGlobalStore } from "@/stores/modules/global";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const CodeEditor = defineAsyncComponent(() => import("@/components/CodeEditor/index.vue"));
const YamlEditor = defineAsyncComponent(() => import("@/components/YamlEditor/index.vue"));
const MarkdownEditor = defineAsyncComponent(() => import("@/components/MarkdownEditor/index.vue"));
const MarkdownPreview = defineAsyncComponent(() => import("@/components/MarkdownPreview/index.vue"));
const WangEditor = defineAsyncComponent(() => import("@/components/WangEditor/index.vue"));
const globalStore = useGlobalStore();
const { locale } = useLocaleStore();
const initialEditorValues = ref({
  code: t("core.demo.example.sample.code_editor"),
  yaml: t("core.demo.example.sample.yaml_editor"),
  markdown: t("core.demo.example.sample.markdown_editor"),
  html: t("core.demo.example.sample.rich_text")
});
const code = ref(initialEditorValues.value.code);
const yaml = ref(initialEditorValues.value.yaml);
const markdown = ref(initialEditorValues.value.markdown);
const html = ref(initialEditorValues.value.html);
watch(locale, () => {
  const next = {
    code: t("core.demo.example.sample.code_editor"),
    yaml: t("core.demo.example.sample.yaml_editor"),
    markdown: t("core.demo.example.sample.markdown_editor"),
    html: t("core.demo.example.sample.rich_text")
  };
  if (code.value === initialEditorValues.value.code) code.value = next.code;
  if (yaml.value === initialEditorValues.value.yaml) yaml.value = next.yaml;
  if (markdown.value === initialEditorValues.value.markdown) markdown.value = next.markdown;
  if (html.value === initialEditorValues.value.html) html.value = next.html;
  initialEditorValues.value = next;
});
const richToolbar = {
  toolbarKeys: ["headerSelect", "bold", "italic", "underline", "color", "bulletedList", "numberedList", "undo", "redo"]
};
const richConfig = computed(() => ({
  placeholder: t("core.demo.example.9fe063c559"),
  // 阻止粘贴图片触发组件内置的业务上传。
  pasteIgnoreImg: true,
  customPaste: (_editor: unknown, event: ClipboardEvent) => {
    if (!event.clipboardData?.files.length) return true;
    event.preventDefault();
    return false;
  }
}));
</script>

<style scoped lang="scss">
.component-editor-example {
  min-width: 0;
}
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
</style>

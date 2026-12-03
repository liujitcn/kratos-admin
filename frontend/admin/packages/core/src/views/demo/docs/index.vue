<template>
  <div class="component-docs">
    <el-aside class="docs-sidebar" :aria-label="t('core.demo.docs.directory')">
      <el-input v-model="state.query" clearable :placeholder="t('core.demo.docs.search_placeholder')" :aria-label="t('core.demo.docs.search')" />
      <nav :aria-label="t('core.demo.docs.category')">
        <details v-for="group in navigationGroups" :key="group.id" :open="group.open">
          <summary>{{ group.label }}</summary>
          <el-button
            v-for="entry in group.entries"
            :key="entry.id"
            class="admin-custom-button docs-nav-item"
            native-type="button"
            :aria-current="state.id === entry.id ? 'page' : undefined"
            @click="selectDoc(entry.id)"
          >
            {{ entryLabel(entry) }}
          </el-button>
        </details>
      </nav>
      <el-empty v-if="!navigationEntries.length" :description="t('core.demo.docs.no_match')" :image-size="50" />
    </el-aside>

    <div class="docs-mobile-picker">
      <el-input v-model="state.query" clearable :placeholder="t('core.demo.docs.search_placeholder')" :aria-label="t('core.demo.docs.search')" />
      <el-select :model-value="state.id" :aria-label="t('core.demo.docs.select')" @change="selectDoc">
        <el-option-group v-for="group in navigationGroups" :key="group.id" :label="group.label">
          <el-option v-for="entry in group.entries" :key="entry.id" :label="entryLabel(entry)" :value="entry.id" />
        </el-option-group>
      </el-select>
    </div>

    <el-scrollbar ref="documentRef" class="docs-content" :tabindex="0" :aria-label="t('core.demo.docs.description')">
      <el-main v-if="selected" class="docs-document" :aria-label="t('core.demo.docs.description')">
        <el-button v-if="state.history.length" class="docs-back" @click="goBack">{{ t('core.demo.docs.back', { component: backLabel ?? '' }) }}</el-button>
        <el-text tag="h1">
          {{ selected.id }} <span>{{ entryLabel(selected) }}</span>
        </el-text>
        <el-text v-if="locale !== 'zh-CN'" tag="p" type="info">{{ t('core.demo.docs.source_language') }}</el-text>
        <el-text tag="p" class="docs-intro" lang="zh-CN">{{ selected.description }}</el-text>

        <section id="component-docs-basic" class="docs-section">
          <el-text tag="h2">{{ t('core.demo.docs.basic') }}</el-text>
          <div v-show="selected.example" class="docs-example">
            <div class="docs-preview" lang="zh-CN">
              <KeepAlive :max="20">
                <component :is="activeExample" v-if="activeExample" :key="selected.id" :component-id="selected.id" />
              </KeepAlive>
            </div>
            <div class="docs-example-tools">
              <el-tooltip :content="t('core.demo.docs.copy')" placement="bottom">
                <el-button text :icon="Copy" :aria-label="t('core.demo.docs.copy')" @click="copyCode" />
              </el-tooltip>
              <el-tooltip :content="sourceVisible ? t('core.demo.docs.hide_source') : t('core.demo.docs.show_source')" placement="bottom" :tabindex="-1">
                <span class="docs-source-trigger">
                  <el-button
                    text
                    :icon="Code"
                    :aria-label="sourceVisible ? t('core.demo.docs.hide_source') : t('core.demo.docs.show_source')"
                    :aria-expanded="sourceVisible"
                    aria-controls="component-docs-source"
                    @click="sourceVisible = !sourceVisible"
                  />
                </span>
              </el-tooltip>
            </div>
            <CodeBlock v-if="sourceVisible" id="component-docs-source" :code="selected.code" lang="zh-CN" language="html" />
          </div>
          <CodeBlock v-if="!selected.example" :code="selected.code" lang="zh-CN" language="html" />
        </section>

        <section id="component-docs-api" class="docs-section">
          <el-text tag="h2">{{ selected.id }} API</el-text>
          <el-tabs v-model="state.api">
            <el-tab-pane v-for="tab in apiTabs" :key="tab.key" :name="tab.key" :label="tab.label" />
          </el-tabs>
          <el-table v-if="apiEntries.length" :data="api.items" class="docs-api-table">
            <el-table-column :label="t('core.demo.docs.name')" min-width="145">
              <template #default="scope"
                ><code>{{ scope.row.name }}</code
                ><span v-if="scope.row.required" class="docs-required" :aria-label="t('core.demo.docs.required')"> *</span></template
              >
            </el-table-column>
            <el-table-column prop="description" :label="t('core.demo.docs.description')" min-width="175">
              <template #default="scope"><span lang="zh-CN">{{ scope.row.description }}</span></template>
            </el-table-column>
            <el-table-column :label="t('core.demo.docs.type')" min-width="165">
              <template #default="scope"
                ><code>{{ scope.row.type || "—" }}</code></template
              >
            </el-table-column>
            <el-table-column v-if="state.api === 'props'" :label="t('core.demo.docs.default')" min-width="95">
              <template #default="scope"
                ><code>{{ scope.row.default || "—" }}</code></template
              >
            </el-table-column>
          </el-table>
          <el-empty v-else :description="t('core.demo.docs.empty_api')" :image-size="60" />
          <DocsPagination
            v-if="apiEntries.length > 6"
            :page="api.page"
            :page-size="6"
            :total="apiEntries.length"
            @update:page="state.apiPage = $event"
          />
        </section>

        <section id="component-docs-usage" class="docs-section">
          <el-text tag="h2">{{ t('core.demo.docs.usage') }}</el-text>
          <el-text tag="p" class="docs-usage" lang="zh-CN">{{ selected.usage }}</el-text>
          <div v-if="related.length" class="docs-related">
            <el-button v-for="entry in related" :key="entry.id" link type="primary" @click="selectDoc(entry.id)">{{
              entryLabel(entry)
            }}</el-button>
          </div>
        </section>
      </el-main>
      <el-empty v-else :description="t('core.demo.docs.empty')" />
    </el-scrollbar>

    <nav v-if="selected" class="docs-toc" :aria-label="t('core.demo.docs.outline')">
      <el-anchor :key="state.id" :container="documentRef?.wrapRef" :offset="26" select-scroll-top @click.prevent>
        <el-anchor-link href="#component-docs-basic" :title="t('core.demo.docs.basic')" />
        <el-anchor-link href="#component-docs-api" title="API" />
        <el-anchor-link href="#component-docs-usage" :title="t('core.demo.docs.usage')" />
      </el-anchor>
    </nav>
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, reactive, ref, watch, type Component } from "vue";
import type { ScrollbarInstance } from "element-plus";
import { Code, Copy } from "@lucide/vue";
import { t, useLocaleStore } from "@/locales";
import { getAdminComponentDocs, type AdminComponentDoc } from "@/demo";
import CodeBlock from "@/components/CodeBlock/index.vue";
import { copyText } from "@/utils/clipboard";
import DocsPagination from "./DocsPagination.vue";
import {
  createComponentDocsState,
  filterComponentDocs,
  getComponentDocsPage,
  openComponentDoc,
  returnComponentDoc
} from "./navigation";

defineOptions({ name: "DemoComponentDocs" });

const entries = getAdminComponentDocs();
const byId = new Map(entries.map(entry => [entry.id, entry]));
const groups = [...new Set(entries.map(entry => entry.group))];
const groupKeys: Record<string, string> = {
  表格与筛选: "core.demo.docs.group.table",
  表单: "core.demo.docs.group.form",
  弹窗: "core.demo.docs.group.dialog",
  上传与导入: "core.demo.docs.group.upload",
  编辑与预览: "core.demo.docs.group.editor",
  数据选择: "core.demo.docs.group.select",
  数据展示: "core.demo.docs.group.display",
  通用: "core.demo.docs.group.common",
  账号安全: "core.demo.docs.group.security",
  系统组件: "system.demo.docs.group",
  数据分析: "bi.demo.docs.group"
};
const { locale } = useLocaleStore();
const state = reactive(createComponentDocsState(entries[0]?.id ?? ""));
const documentRef = ref<ScrollbarInstance>();
const sourceVisible = ref(false);
const examples = new Map<string, Component>();
const selected = computed(() => byId.get(state.id));
const navigationEntries = computed(() => filterComponentDocs(entries, state.query, entryLabel));
const navigationGroups = computed(() =>
  groups
    .map(id => ({
      id,
      label: groupKeys[id] ? t(groupKeys[id]) : id,
      entries: navigationEntries.value.filter(entry => entry.group === id),
      open: Boolean((state.query && navigationEntries.value.length <= 6) || selected.value?.group === id)
    }))
    .filter(group => group.entries.length)
);
const backLabel = computed(() => {
  const entry = byId.get(state.history.at(-1)?.id ?? "");
  return entry ? entryLabel(entry) : undefined;
});
const apiTabs = computed(() => [
  { key: "props", label: t("core.demo.docs.props") },
  { key: "events", label: t("core.demo.docs.events") },
  { key: "slots", label: t("core.demo.docs.slots") },
  { key: "methods", label: t("core.demo.docs.methods") }
]);
const apiEntries = computed(() => selected.value?.api[state.api] ?? []);
const api = computed(() => getComponentDocsPage(apiEntries.value, state.apiPage, 6));
const related = computed(() =>
  (selected.value?.related ?? []).flatMap(id => {
    const entry = byId.get(id);
    return entry ? [entry] : [];
  })
);
const activeExample = computed(() => {
  const entry = selected.value;
  if (!entry?.example) return undefined;
  if (!examples.has(entry.id)) examples.set(entry.id, defineAsyncComponent(entry.example));
  return examples.get(entry.id);
});

watch(
  () => state.api,
  () => {
    state.apiPage = 1;
  },
  { flush: "sync" }
);
watch(
  () => state.id,
  () => {
    sourceVisible.value = false;
  }
);

/** 切换组件后展示文档页首，使返回入口始终可见。 */
async function selectDoc(id: string) {
  if (!byId.has(id)) return;
  openComponentDoc(state, id);
  await nextTick();
  documentRef.value?.setScrollTop(0);
}

/** 按模块语言包解析目录名称，第三方组件可沿用其自有标签。 */
function entryLabel(entry: AdminComponentDoc) {
  const key = `${entry.owner.toLowerCase()}.demo.docs.entry.${entry.id}`;
  const label = t(key);
  return label === key ? entry.label : label;
}

/** 返回来源组件和原筛选、页码。 */
async function goBack() {
  returnComponentDoc(state);
  await nextTick();
  documentRef.value?.setScrollTop(0);
}

/** 复制当前用法示例，失败时保留可选取的源码。 */
async function copyCode() {
  if (!selected.value) return;
  try {
    await copyText(selected.value.code);
    ElMessage.success(t("core.demo.docs.copied"));
  } catch {
    sourceVisible.value = true;
    ElMessage.warning(t("core.demo.docs.copy_failed"));
  }
}
</script>

<style scoped lang="scss">
.component-docs {
  box-sizing: border-box;
  display: grid;
  flex: 1;
  grid-template-rows: minmax(0, 1fr);
  grid-template-columns: 188px minmax(0, 1fr);
  width: 100%;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  background: var(--admin-page-card-bg);
  border: 1px solid var(--admin-page-card-border-soft);
  border-radius: var(--admin-page-radius);
}
.docs-sidebar {
  --el-aside-width: auto;

  min-width: 0;
  min-height: 0;
  padding: 20px 12px;
  overscroll-behavior: contain;
  border-right: 1px solid var(--admin-page-divider);
  details {
    margin-top: 8px;
  }
  summary {
    padding: 8px 4px;
    font-size: var(--el-font-size-base);
    color: var(--admin-page-text-secondary);
    cursor: pointer;
  }
}
.el-button.docs-nav-item {
  display: block;
  width: 100%;
  padding: 8px 10px;
  margin-bottom: 2px;
  font: inherit;
  font-size: var(--el-font-size-base);
  color: var(--admin-page-text-primary);
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 4px;
  &:hover {
    background: var(--el-fill-color-light);
  }
  &[aria-current="page"] {
    color: var(--el-color-primary);
    background: var(--el-color-primary-light-9);
  }
}
.docs-mobile-picker {
  display: none;
}
.docs-content {
  min-width: 0;
  min-height: 0;
  container-type: size;
  :deep(.el-scrollbar__wrap) {
    overscroll-behavior: contain;
  }
}
.docs-document {
  min-width: 0;
  padding: 26px 28px;
  overflow: visible;
  color: var(--admin-page-text-primary);
  h1 {
    margin: 0;
    font-size: 26px;
    font-weight: 600;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  h1 span {
    font-size: 22px;
  }
  h2 {
    margin: 0 0 12px;
    font-size: 17px;
    font-weight: 500;
  }
}
.docs-back {
  margin-bottom: 14px;
}
.docs-intro,
.docs-usage {
  margin: 12px 0 0;
  font-size: var(--el-font-size-medium);
  line-height: 1.9;
  color: var(--admin-page-text-secondary);
  white-space: pre-line;
}
.docs-section {
  margin-top: 30px;
  &:last-child {
    // 为末节保留可滚动空间，短文档也能定位到顶部并联动目录高亮。
    min-height: calc(100cqh - 52px);
  }
}
.docs-example {
  overflow: hidden;
  border: 1px solid var(--admin-page-card-border);
  border-radius: var(--admin-page-radius);
}
.docs-preview {
  min-width: 0;
  padding: 20px;
  overflow-x: auto;
}
.docs-example-tools {
  display: flex;
  justify-content: flex-end;
  padding: 6px 10px;
  border-top: 1px solid var(--admin-page-divider);
  .docs-source-trigger {
    display: inline-flex;
  }
  .el-button {
    padding: 8px;
    margin-left: 0;
  }
}
.docs-api-table code {
  font-size: var(--el-font-size-base);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.docs-required {
  color: var(--el-color-danger);
}
.docs-related {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: 16px;
  .el-button {
    margin-left: 0;
  }
}
.docs-toc {
  display: none;
  min-height: 0;
  padding: 30px 12px;
  overflow-y: auto;
  font-size: var(--el-font-size-base);
  .el-anchor {
    --el-anchor-bg-color: transparent;
  }
}

@media (width >= 1200px) {
  .component-docs {
    grid-template-columns: 188px minmax(0, 1fr) 140px;
  }
  .docs-toc {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
}

@media (width <= 720px) {
  .component-docs {
    grid-template-rows: auto minmax(0, 1fr);
    grid-template-columns: minmax(0, 1fr);
  }
  .docs-sidebar {
    display: none;
  }
  .docs-mobile-picker {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
    padding: 16px 16px 0;
  }
  .docs-document {
    padding: 20px 16px;
    h1 {
      font-size: 22px;
    }
    h1 span {
      font-size: 18px;
    }
  }
  .docs-preview {
    padding: 12px;
  }
}
</style>

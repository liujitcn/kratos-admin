<template>
  <div v-if="active">
    <template v-if="componentId === 'ECharts'">
      <el-radio-group v-model="chartType" size="small">
        <el-radio-button value="bar">{{ t('core.demo.example.6b30b45238') }}</el-radio-button>
        <el-radio-button value="line">{{ t('core.demo.example.f9d1df16ec') }}</el-radio-button>
      </el-radio-group>
      <div class="chart-example">
        <ECharts
          :key="globalStore.isDark ? 'dark' : 'light'"
          :theme="globalStore.isDark ? 'dark' : undefined"
          :option="option"
          :on-click="event => (selected = t('core.demo.example.sample.chart_selection', { name: String(event.name ?? ''), value: String(event.value ?? '') }))"
        />
      </div>
      <el-text tag="p" class="example-tip" role="status">{{ selected || t('core.demo.example.4cc8c33364') }}</el-text>
    </template>
    <DataPanelCard v-else-if="componentId === 'DataPanelCard'" :title="t('core.demo.example.e11fa29222')" :description="t('core.demo.example.4d5a6a9c83')" primary>
      <template #extra><el-button size="small" @click="visits += 120">{{ t('core.demo.example.extra011') }}</el-button></template>
      <div class="data-number">{{ visits.toLocaleString(getCurrentLocale()) }}<span>{{ t('core.demo.example.extra012') }}</span></div>
      <div class="card-chart">
        <ECharts :key="globalStore.isDark ? 'dark' : 'light'" :theme="globalStore.isDark ? 'dark' : undefined" :option="option" />
      </div>
    </DataPanelCard>
    <template v-else>
      <el-switch v-model="collapsed" :active-text="t('core.demo.example.c9c52ba0d9')" />
      <Grid class="grid-example" :cols="{ xs: 1, sm: 2, md: 2, lg: 3, xl: 3 }" :gap="16" :collapsed="collapsed">
        <GridItem v-for="(item, index) in gridItems" :key="item.title" :index="index" :span="item.span" :xs="{ span: 1 }">
          <div class="grid-cell">
            <el-text tag="strong">{{ item.title }}</el-text>
            <span>{{ item.description }}</span>
          </div>
        </GridItem>
      </Grid>
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.extra013') }}</el-text>
    </template>
  </div>
</template>

<script setup lang="ts">
import { t, useLocaleStore } from "@/locales";
import { computed, defineAsyncComponent, ref, watch } from "vue";
import DataPanelCard from "@/components/Card/DataPanelCard.vue";
import Grid from "@/components/Grid/index.vue";
import GridItem from "@/components/Grid/components/GridItem.vue";
import type { ECOption } from "@/components/ECharts/config";
import { useGlobalStore } from "@/stores/modules/global";
import { getCurrentLocale } from "@/locales";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const ECharts = defineAsyncComponent(() => import("@/components/ECharts/index.vue"));
const globalStore = useGlobalStore();
const chartType = ref<"bar" | "line">("bar");
const selected = ref("");
const { locale } = useLocaleStore();
watch(locale, () => {
  selected.value = "";
});
const visits = ref(12860);
const collapsed = ref(false);
const gridItems = computed(() => [
  { title: t("core.demo.example.4a3b2f039a"), description: t("core.demo.example.8c0fec088b"), span: 1 },
  { title: t("core.demo.example.23f017bf57"), description: t("core.demo.example.8c0fec088b"), span: 1 },
  { title: t("core.demo.example.2a4080ad9f"), description: t("core.demo.example.8c0fec088b"), span: 1 },
  { title: t("core.demo.example.8764fbcf8d"), description: t("core.demo.example.5828e30273"), span: 2 }
]);
const option = computed<ECOption>(() => ({
  backgroundColor: "transparent",
  tooltip: { trigger: "axis" },
  grid: { top: 25, right: 20, bottom: 30, left: 45 },
  xAxis: { type: "category", data: [t("core.demo.example.c01fb6c3d4"), t("core.demo.example.15b500e641"), t("core.demo.example.7f1a6873a1"), t("core.demo.example.6b623dd584")] },
  yAxis: { type: "value" },
  series: [{ type: chartType.value, data: [1860, 2450, 3200, 5350], barMaxWidth: 42 }]
}));
</script>

<style scoped lang="scss">
.chart-example {
  height: 280px;
  margin-top: 16px;
}
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
.data-number {
  display: flex;
  gap: 12px;
  align-items: baseline;
  padding: 12px 0 0;
  font-size: 34px;
  font-weight: 600;
  color: var(--admin-page-text-primary);
}
.data-number span {
  font-size: 13px;
  font-weight: 400;
  color: var(--admin-page-text-secondary);
}
.card-chart {
  height: 280px;
}
.grid-example {
  margin-top: 20px;
}
.grid-cell {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 96px;
  padding: 20px;
  color: var(--admin-page-text-primary);
  background: var(--admin-page-card-bg-muted);
  border: 1px solid var(--admin-page-card-border-soft);
  border-radius: var(--admin-page-radius);
}
.grid-cell span {
  font-size: 12px;
  color: var(--admin-page-text-secondary);
}
</style>

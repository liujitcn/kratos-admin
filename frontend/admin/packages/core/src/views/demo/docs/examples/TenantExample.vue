<template>
  <div v-if="active" class="tenant-example">
    <template v-if="componentId === 'TenantSelect'">
      <TenantSelect v-model="tenantId" :options="options" :placeholder="t('core.demo.example.e8162f1bd7')" clearable style="width: 260px" />
      <el-text tag="p" v-if="!isDefaultTenant" class="example-tip">{{ t('core.demo.example.132b7302ba') }}</el-text>
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.0c0f4b0a03') }}<TenantText :tenant-id="tenantId" :options="options" /></el-text>
    </template>
    <template v-else>
      <el-radio-group v-model="tenantId"
        ><el-radio-button :value="1">{{ t('core.demo.example.extra005') }}</el-radio-button><el-radio-button :value="2">{{ t('core.demo.example.extra006') }}</el-radio-button></el-radio-group
      >
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.extra007') }}<TenantText :tenant-id="tenantId" :options="options" /></el-text>
      <el-text tag="p" class="example-tip">{{ t('core.demo.example.extra008') }}<TenantText :tenant-name="t('core.demo.example.sample.demo_tenant')" /></el-text>
    </template>
  </div>
</template>

<script setup lang="ts">
import { t } from "@/locales";
import { computed, ref } from "vue";
import TenantSelect from "@/components/TenantSelect/index.vue";
import TenantText from "@/components/TenantText/index.vue";
import { useTenantScope } from "@/tenant";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const tenantId = ref<string | number>(1);
const { isDefaultTenant } = useTenantScope();
const options = computed(() => [
  { label: t("core.demo.example.extra005"), value: 1, disabled: false },
  { label: t("core.demo.example.extra006"), value: 2, disabled: false }
]);
</script>

<style scoped lang="scss">
.example-tip {
  margin: 16px 0 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
</style>

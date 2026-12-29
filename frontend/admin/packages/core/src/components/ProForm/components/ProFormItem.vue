<template>
  <SecretInput
    v-if="field.component === 'input' && field.secret"
    :key="secretInputProps.recordId"
    v-model="fieldValue"
    v-bind="secretInputProps"
  />

  <el-input v-else-if="field.component === 'input'" v-model.trim="fieldValue" v-bind="fieldProps">
    <template v-if="field.suffixSlotName" #append>
      <slot :name="field.suffixSlotName" :field="field" :model="model" />
    </template>
  </el-input>

  <el-input
    v-else-if="field.component === 'password'"
    v-model.trim="fieldValue"
    type="password"
    show-password
    autocomplete="new-password"
    v-bind="fieldProps"
  />

  <el-input v-else-if="field.component === 'textarea'" v-model.trim="fieldValue" type="textarea" v-bind="fieldProps" />

  <YamlEditor v-else-if="field.component === 'yaml-editor'" v-model="fieldValue" v-bind="fieldProps" />

  <el-input-number v-else-if="field.component === 'input-number'" v-model="fieldValue" v-bind="fieldProps">
    <template v-if="field.suffixSlotName" #suffix>
      <slot :name="field.suffixSlotName" :field="field" :model="model" />
    </template>
  </el-input-number>

  <el-color-picker v-else-if="field.component === 'color-picker'" v-model="fieldValue" v-bind="fieldProps" />

  <el-segmented v-else-if="field.component === 'segmented'" v-model="fieldValue" :options="fieldOptions" v-bind="fieldProps" />

  <el-checkbox v-else-if="field.component === 'checkbox'" v-model="fieldValue" v-bind="fieldProps">
    {{ field.checkboxLabel ?? field.label }}
  </el-checkbox>

  <el-switch
    v-else-if="field.component === 'switch'"
    v-model="fieldValue"
    :aria-label="field.label"
    v-bind="fieldProps"
  />

  <el-select v-else-if="field.component === 'select'" v-model="fieldValue" v-bind="fieldProps">
    <template v-if="/(^|_)ids?$/.test(field.prop)" #label="{ value }">
      {{ fieldOptions.find(item => item.value === value)?.label || '—' }}
    </template>
    <el-option
      v-for="option in fieldOptions"
      :key="String(option.value)"
      :label="option.label"
      :value="option.value"
      :disabled="option.disabled"
    >
      <span class="pro-form-option">
        <component :is="option.icon" v-if="option.icon" />
        <span>{{ option.label }}</span>
      </span>
    </el-option>
  </el-select>

  <el-cascader v-else-if="field.component === 'cascader'" v-model="fieldValue" :options="fieldOptions" v-bind="fieldProps" />

  <TenantSelect v-else-if="field.component === 'tenant-select'" v-model="fieldValue" v-bind="fieldProps" />

  <el-radio-group v-else-if="field.component === 'radio-group'" v-model="fieldValue" v-bind="fieldProps">
    <el-radio v-for="option in fieldOptions" :key="String(option.value)" :value="option.value" :disabled="option.disabled">
      <span class="pro-form-option">
        <component :is="option.icon" v-if="option.icon" />
        <span>{{ option.label }}</span>
      </span>
    </el-radio>
  </el-radio-group>

  <el-checkbox-group v-else-if="field.component === 'checkbox-group'" v-model="fieldValue" v-bind="fieldProps">
    <el-checkbox v-for="option in fieldOptions" :key="String(option.value)" :value="option.value" :disabled="option.disabled">
      {{ option.label }}
    </el-checkbox>
  </el-checkbox-group>

  <el-tree-select v-else-if="field.component === 'tree-select'" v-model="fieldValue" :data="fieldOptions" v-bind="fieldProps" />

  <el-date-picker v-else-if="field.component === 'date-picker'" v-model="fieldValue" v-bind="fieldProps" />

  <CronExpression v-else-if="field.component === 'cron-expression'" v-model="fieldValue" v-bind="fieldProps" />

  <Dict v-else-if="field.component === 'dict'" v-model="fieldValue" v-bind="fieldProps" />

  <el-transfer
    v-else-if="field.component === 'transfer'"
    v-model="multipleFileValue"
    :data="fieldOptions"
    :props="{ key: 'value', label: 'label', disabled: 'disabled' }"
    v-bind="fieldProps"
  >
    <template v-if="field.slotName" #default="slotScope">
      <slot :name="field.slotName" :field="field" :model="model" v-bind="slotScope" />
    </template>
  </el-transfer>

  <UploadImg v-else-if="field.component === 'image-upload'" v-model:image-url="fieldValue" v-bind="fieldProps" />

  <UploadImgs v-else-if="field.component === 'images-upload'" v-model:file-list="multipleImageFileValue" v-bind="fieldProps" />

  <UploadFile v-else-if="field.component === 'file-upload'" v-model:file-info="fieldValue" v-bind="fieldProps" />

  <UploadFiles v-else-if="field.component === 'files-upload'" v-model:file-list="multipleFileValue" v-bind="fieldProps" />

  <WangEditor v-else-if="field.component === 'rich-text'" v-model:value="fieldValue" v-bind="fieldProps" />

  <DynamicList v-else-if="field.component === 'dynamic-list'" v-model="multipleStringValue" v-bind="fieldProps" />

  <KvList v-else-if="field.component === 'kv-list'" v-model="multipleKvValue" v-bind="fieldProps" />

  <slot v-else :name="field.slotName ?? field.prop" :field="field" :model="model" />
</template>

<script setup lang="ts" name="ProFormItem">
import { computed, defineAsyncComponent } from "vue";
import type { UploadUserFile } from "element-plus";
import type { ProFormField, ProFormOption } from "@/components/ProForm/interface";
import Dict from "@/components/Dict/index.vue";
import TenantSelect from "@/components/TenantSelect/index.vue";
import SecretInput from "@/components/ProForm/components/SecretInput.vue";

// 非基础表单控件按需加载，避免 ProForm 基础包携带上传、富文本、Cron 等重组件。
const CronExpression = defineAsyncComponent(() => import("@/components/CronExpression/index.vue"));
const WangEditor = defineAsyncComponent(() => import("@/components/WangEditor/index.vue"));
const YamlEditor = defineAsyncComponent(() => import("@/components/YamlEditor/index.vue"));
const DynamicList = defineAsyncComponent(() => import("@/components/ProForm/components/DynamicList.vue"));
const KvList = defineAsyncComponent(() => import("@/components/ProForm/components/KvList.vue"));
const UploadFile = defineAsyncComponent(() => import("@/components/Upload/File.vue"));
const UploadFiles = defineAsyncComponent(() => import("@/components/Upload/Files.vue"));
const UploadImg = defineAsyncComponent(() => import("@/components/Upload/Img.vue"));
const UploadImgs = defineAsyncComponent(() => import("@/components/Upload/Imgs.vue"));

/** ProFormItem 组件属性。 */
interface ProFormItemProps {
  field: ProFormField;
  model: Record<string, any>;
}

const props = defineProps<ProFormItemProps>();

/** 解析字段组件参数，支持静态对象和函数。 */
const fieldProps = computed(() => {
  if (!props.field.props) return {};
  return typeof props.field.props === "function" ? props.field.props(props.model) : props.field.props;
});

/** 读取密钥所属记录和配置状态，切换记录时由记录 ID 重置预览。 */
const secretInputProps = computed(() => {
  const config = typeof props.field.secret === "object" ? props.field.secret : null;
  return {
    ...fieldProps.value,
    secret: props.field.secret,
    recordId: config ? Number(props.model[config.idProp ?? "id"] ?? 0) : 0,
    configured: config ? Boolean(props.model[config.configuredProp ?? `${config.field}_configured`]) : false
  };
});

/** 解析字段选项参数，支持静态数组和函数。 */
const fieldOptions = computed<ProFormOption[]>(() => {
  if (!props.field.options) return [];
  return typeof props.field.options === "function" ? props.field.options(props.model) : props.field.options;
});

/** 根据点路径读取字段值。 */
function getFieldValue() {
  return props.field.prop.split(".").reduce<any>((current, key) => current?.[key], props.model);
}

/** 根据点路径写入字段值。 */
function setFieldValue(value: unknown) {
  const pathList = props.field.prop.split(".");
  const lastKey = pathList.pop();
  if (!lastKey) return;

  const target = pathList.reduce<Record<string, any>>((current, key) => {
    if (!current[key] || typeof current[key] !== "object") {
      current[key] = {};
    }
    return current[key];
  }, props.model);

  target[lastKey] = value;
}

/** 统一接管字段值的双向绑定。 */
const fieldValue = computed({
  get: () => getFieldValue(),
  set: value => setFieldValue(value)
});

/** 统一处理数组型上传字段。 */
const multipleFileValue = computed({
  get: () => (Array.isArray(fieldValue.value) ? fieldValue.value : []),
  set: value => setFieldValue(value)
});

/**
 * 将多图上传字段兼容为 UploadImgs 所需的 UploadUserFile[]，
 * 并在回写时根据原始数据结构恢复为 string[] 或 UploadUserFile[]。
 */
const multipleImageFileValue = computed<UploadUserFile[]>({
  get: () => {
    if (!Array.isArray(fieldValue.value)) return [];
    return fieldValue.value.map((item: string | UploadUserFile) => {
      if (typeof item === "string") {
        return {
          name: item.split("/").pop() ?? "image",
          url: item
        };
      }
      return item;
    });
  },
  set: value => {
    const shouldStoreObjectList =
      Array.isArray(fieldValue.value) && fieldValue.value.some(item => typeof item === "object" && item !== null);
    if (shouldStoreObjectList) {
      setFieldValue(value);
      return;
    }
    setFieldValue(value.map(item => item.url ?? "").filter(Boolean));
  }
});

/** 统一处理字符串数组字段。 */
const multipleStringValue = computed({
  get: () => (Array.isArray(fieldValue.value) ? fieldValue.value : []),
  set: value => setFieldValue(value)
});

/** 统一处理键值对数组字段。 */
const multipleKvValue = computed({
  get: () => (Array.isArray(fieldValue.value) ? fieldValue.value : []),
  set: value => setFieldValue(value)
});
</script>

<style scoped lang="scss">
.pro-form-option {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
</style>

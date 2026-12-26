<template>
  <el-input
    v-bind="$attrs"
    :model-value="preview ?? modelValue"
    :type="visible ? 'text' : 'password'"
    :show-password="false"
    autocomplete="new-password"
    @update:model-value="onInput"
  >
    <template #suffix>
      <el-icon v-if="modelValue || revealTarget" class="secret-input__toggle" @click="toggle">
        <Loading v-if="loading" />
        <View v-else-if="visible" />
        <Hide v-else />
      </el-icon>
    </template>
  </el-input>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import { Hide, Loading, View } from "@element-plus/icons-vue";
import type { ProFormSecretConfig } from "@/components/ProForm/interface";
import { revealSecret } from "@/utils/secretCrypto";
import { t } from "@/locales";

// 密钥显隐由本组件控制，避免调用方的密码框属性再次覆盖输入类型。
defineOptions({ inheritAttrs: false });

/** SecretInput 组件属性。 */
interface SecretInputProps {
  /** 字段值。 */
  modelValue?: string;
  /** 查看配置：声明后眼睛点击时按需拉取明文。 */
  secret?: boolean | ProFormSecretConfig;
  /** 记录ID。 */
  recordId?: number;
  /** 是否已配置密钥。 */
  configured?: boolean;
}

const props = defineProps<SecretInputProps>();

const emit = defineEmits<{
  (event: "update:modelValue", value: string): void;
}>();

/** 明文是否可见。 */
const visible = ref(false);
/** 已保存的密钥仅供预览，查看时保持表单原值，避免保存时重写密钥。 */
const preview = ref<string>();
/** 查看请求进行中。 */
const loading = ref(false);
/** 仅已配置密钥的记录支持远端查看。 */
const revealTarget = computed(() => {
  const { secret, recordId = 0, configured } = props;
  if (typeof secret === "object" && configured && recordId > 0) {
    return { resource: secret.resource, id: recordId, field: secret.field };
  }
  return undefined;
});

watch(
  () => props.modelValue,
  value => {
    if (!value) visible.value = false;
  }
);

/** 优先切换本地输入的显隐，编辑时按需查看已配置的密钥。 */
async function toggle() {
  if (loading.value) return;
  if (visible.value) {
    visible.value = false;
    preview.value = undefined;
    return;
  }
  if (props.modelValue) {
    visible.value = true;
    return;
  }
  const target = revealTarget.value;
  if (!target) return;
  loading.value = true;
  try {
    const text = await revealSecret(target.resource, target.id, target.field);
    if (props.modelValue || target !== revealTarget.value) return;
    preview.value = text;
    visible.value = true;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : t("core.password.reveal_failed"));
  } finally {
    loading.value = false;
  }
}

/** 用户开始编辑后，只把实际输入的值写回表单。 */
function onInput(value: string) {
  preview.value = undefined;
  emit("update:modelValue", value);
}
</script>

<style scoped lang="scss">
.secret-input__toggle {
  cursor: pointer;
}
</style>

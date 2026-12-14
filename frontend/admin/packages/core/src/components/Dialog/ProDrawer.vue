<template>
  <el-drawer
    v-model="visible"
    class="pro-drawer"
    :title="title"
    :size="size"
    :direction="direction"
    :destroy-on-close="destroyOnClose"
    @close="handleClose"
    @closed="emit('closed')"
  >
    <template v-if="$slots.header" #header="headerProps">
      <slot name="header" v-bind="headerProps" />
    </template>

    <slot />

    <template v-if="$slots.footer" #footer>
      <slot name="footer" />
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { onBeforeUnmount, watch } from "vue";
import { createDialogRequestController, type DialogOpenOptions } from "./interface";

/** 通用侧滑抽屉属性。 */
interface ProDrawerProps {
  /** 抽屉标题。 */
  title?: string;
  /** 抽屉宽度或高度，取决于打开方向。 */
  size?: string | number;
  /** 抽屉打开方向。 */
  direction?: "rtl" | "ltr" | "ttb" | "btt";
  /** 关闭后是否卸载内容。 */
  destroyOnClose?: boolean;
}

withDefaults(defineProps<ProDrawerProps>(), { direction: "rtl" });

const visible = defineModel<boolean>({ required: true });

const emit = defineEmits<{
  /** 关闭时触发。 */
  close: [];
  /** 关闭动画完成后触发。 */
  closed: [];
}>();

const requests = createDialogRequestController();
watch(visible, value => {
  if (!value) requests.invalidate();
});
onBeforeUnmount(requests.invalidate);

/** 异步加载抽屉数据，仅在最新请求成功提交后显示。 */
async function open<T>(options: DialogOpenOptions<T>) {
  const opened = await requests.open(options);
  if (opened) visible.value = true;
  return opened;
}

/** 主动关闭抽屉，加载未完成时也能取消打开。 */
function close() {
  requests.invalidate();
  visible.value = false;
}

/** 关闭动画开始时立即让在途请求失效，避免等待动画结束时重新打开。 */
function handleClose() {
  requests.invalidate();
  emit("close");
}

defineExpose({ open, close });
</script>

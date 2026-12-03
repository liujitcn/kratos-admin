<template>
  <el-drawer
    v-model="visible"
    :title="title"
    :size="size"
    :direction="direction"
    :destroy-on-close="destroyOnClose"
    @close="emit('close')"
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
</script>

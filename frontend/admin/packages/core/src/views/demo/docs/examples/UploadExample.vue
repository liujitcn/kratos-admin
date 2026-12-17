<template>
  <div v-if="active">
    <el-text tag="p" class="example-tip">{{ t('core.demo.example.514f57245d') }}</el-text>
    <template v-if="componentId === 'UploadImg'">
      <UploadImg v-model:image-url="imageUrl" :api="previewImage" width="180px" height="150px">
        <template #tip>{{ t('core.demo.example.extra001') }}</template>
      </UploadImg>
    </template>
    <UploadImgs v-else v-model:file-list="images" :api="previewImage" :limit="3" width="140px" height="140px">
      <template #tip>{{ t('core.demo.example.extra002') }}</template>
    </UploadImgs>
  </div>
</template>

<script setup lang="ts">
import { t, useLocaleStore } from "@/locales";
import { onBeforeUnmount, onDeactivated, ref, watch } from "vue";
import type { UploadUserFile } from "element-plus";
import UploadImg from "@/components/Upload/Img.vue";
import UploadImgs from "@/components/Upload/Imgs.vue";
import type { FileInfo } from "@/rpc/base/v1/file";
import avatar from "@/assets/images/avatar.png";
import { useDemoActive } from "./useDemoActive";

defineProps<{ componentId: string }>();
const active = useDemoActive();
const imageUrl = ref(avatar);
const images = ref<UploadUserFile[]>([{ name: t("core.demo.example.sample.avatar_filename"), url: avatar }]);
const objectUrls = new Set<string>();
const { locale } = useLocaleStore();
let sampleFilename = images.value[0]?.name ?? "";
watch(locale, () => {
  const next = t("core.demo.example.sample.avatar_filename");
  images.value = images.value.map(file => (file.name === sampleFilename ? { ...file, name: next } : file));
  sampleFilename = next;
});

/** 用浏览器对象地址完成图片选择回填，不发送上传请求。 */
async function previewImage(file: File): Promise<FileInfo> {
  const url = URL.createObjectURL(file);
  objectUrls.add(url);
  return { name: file.name, url, extname: file.name.split(".").at(-1) ?? "" };
}

/** 释放预览占用的浏览器资源。 */
function clearPreviews() {
  objectUrls.forEach(url => URL.revokeObjectURL(url));
  objectUrls.clear();
  imageUrl.value = avatar;
  sampleFilename = t("core.demo.example.sample.avatar_filename");
  images.value = [{ name: sampleFilename, url: avatar }];
}

onDeactivated(clearPreviews);
onBeforeUnmount(clearPreviews);
</script>

<style scoped lang="scss">
.example-tip {
  margin: 0 0 18px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--admin-page-text-secondary);
}
</style>

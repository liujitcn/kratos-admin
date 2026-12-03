<template>
  <!-- 列设置 -->
  <ProDrawer v-model="drawerVisible" :title="t('core.table.column_setting')" size="450px">
    <div class="table-main">
      <el-table :data="colSetting" :border="true" row-key="prop" default-expand-all :tree-props="{ children: '_children' }">
        <el-table-column prop="label" align="left" :label="t('core.table.column_name')" />
        <el-table-column v-slot="scope" prop="isShow" align="center" :label="t('core.table.show')">
          <el-switch v-model="scope.row.isShow"></el-switch>
        </el-table-column>
        <el-table-column v-slot="scope" prop="sortable" align="center" :label="t('core.table.sort')">
          <el-switch v-model="scope.row.sortable"></el-switch>
        </el-table-column>
        <template #empty>
          <div class="table-empty">
            <el-image class="table-empty-img" :src="notDataImg" :alt="t('core.table.no_configurable_columns')" />
            <div>{{ t("core.table.no_configurable_columns") }}</div>
          </div>
        </template>
      </el-table>
    </div>
  </ProDrawer>
</template>

<script setup lang="ts" name="ColSetting">
import ProDrawer from "@/components/Dialog/ProDrawer.vue";
import { ref } from "vue";
import notDataImg from "@/assets/images/notData.png";
import { ColumnProps } from "@/components/ProTable/interface";
import { useLocaleStore } from "@/locales";

defineProps<{ colSetting: ColumnProps[] }>();

const drawerVisible = ref<boolean>(false);
const { t } = useLocaleStore();

/** 打开列设置抽屉（由父组件通过 ref 调用）。 */
const openColSetting = () => {
  drawerVisible.value = true;
};

defineExpose({
  openColSetting
});
</script>

<style scoped lang="scss">
.cursor-move {
  cursor: move;
}
</style>
